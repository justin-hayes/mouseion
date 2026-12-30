package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyProductionChoiceStore is the Production choice surface under test (ADR
// 0192 §3-§5). A choice is keyed by the word's vocabulary identity in one
// study language and owned by one learner; the latest choice wins.
//
// ListStudyProductionChoices is the learner's choices in the language, keyed
// by identity; another learner's or another language's choices are absent.
// SetStudyProductionChoice takes the word's Study progress as the card does:
// a missing, foreign or other-language progress is domain.ErrNotFound, and an
// Idiom or a choice other than include or exclude is
// domain.ErrInvalidStudyProductionChoice. It returns the stored row and the
// choice it replaced, empty when there was none; a same-value repeat is a
// no-op with Changed false, moving no chosen_at or updated_at. Replacing a
// choice keeps the same row and strictly advances updated_at.
//
// StudyProductionChoiceUndoable returns the stored row and whether Undo is
// still offered for the receipt: an exclude row matching the receipt's version
// and previous choice, with no later same-language Study action or Production
// review. A missing, foreign or stale row is not undoable.
// Setting exclude tombstones the word's active incomplete Production entries in
// the current Study day's plan with reason ineligible; a fresh include does not
// restore them. A recognition lapse that ends maturity tombstones them too.
//
// UndoStudyProductionChoice deletes the row when the previous choice was empty,
// or restores the previous choice and chosen_at on the same row keeping
// created_at and strictly advancing updated_at. In the same transaction, when
// now is the same Study day as the exclude, it clears the word's ineligible
// Production tombstones in that day's plan only if the word currently practises
// production with a usable sentence, never clearing another removal reason or
// a later day's plan. A missing or foreign row is domain.ErrNotFound; a stale,
// superseded or replayed receipt is domain.ErrStudyStale. Neither changes Study
// progress or Production progress.
type StudyProductionChoiceStore interface {
	ListStudyProductionChoices(owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
	SetStudyProductionChoice(owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error)
	StudyProductionChoiceUndoable(owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error)
	UndoStudyProductionChoice(owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error
}

func studyProductionChoiceScenarios() []Scenario {
	return []Scenario{
		{Name: "setting a Production choice stores it for the word's identity", Run: productionChoiceSetScenario},
		{Name: "replacing a Production choice keeps the latest and a same-value repeat changes nothing", Run: productionChoiceReplaceScenario},
		{Name: "Production choices belong to their learner and study language", Run: productionChoiceScopeScenario},
		{Name: "Production choices separate identities by part of speech and lexical discriminator", Run: productionChoiceIdentityScenario},
		{Name: "a Production choice refuses an Idiom and an invalid choice", Run: productionChoiceInvalidScenario},
		{Name: "excluding a word deletes its choice on Undo and keeps its Production and Study progress", Run: productionChoiceExcludeUndoDeleteScenario},
		{Name: "excluding an included word restores include on Undo", Run: productionChoiceExcludeUndoRestoreScenario},
		{Name: "Production choice Undo is scoped to its learner, language and word identity", Run: productionChoiceUndoScopeScenario},
		{Name: "a later Production choice supersedes a Production choice Undo receipt", Run: productionChoiceUndoSupersededScenario},
		{Name: "a later Study action closes Production choice Undo", Run: productionChoiceUndoStudyActionScenario},
		{Name: "a later Production grade closes Production choice Undo", Run: productionChoiceUndoProductionGradeScenario},
		{Name: "a Production grade is stale for an excluded word and allowed again once included", Run: productionChoiceGradeExcludedScenario},
	}
}

func productionChoiceSetScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	at := studyReportDay

	change, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	assert.True(t, change.Changed)
	assert.NotEmpty(t, change.Current.ID)
	assert.Equal(t, word.StudyItem, change.Current.StudyItem)
	assert.Equal(t, domain.StudyProductionInclude, change.Current.Choice)
	assert.True(t, at.Equal(change.Current.ChosenAt), "chosen %v, want %v", change.Current.ChosenAt, at)
	assert.False(t, change.Current.CreatedAt.IsZero())
	assert.False(t, change.Current.UpdatedAt.IsZero())
	assert.Empty(t, change.PreviousChoice, "there was no choice before")
	assert.True(t, change.PreviousChosenAt.IsZero())

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[word.StudyItem])

	// The language is normalized on both reads and writes.
	normalized, err := choices.ListStudyProductionChoices(owner, "DE")
	require.NoError(t, err)
	assert.Equal(t, listed, normalized)
}

func productionChoiceReplaceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	firstAt := studyReportDay

	first, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, firstAt)
	require.NoError(t, err)
	require.True(t, first.Changed)

	secondAt := firstAt.Add(time.Hour)
	second, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, secondAt)
	require.NoError(t, err)
	assert.True(t, second.Changed)
	assert.Equal(t, first.Current.ID, second.Current.ID, "the word keeps its one row")
	assert.Equal(t, domain.StudyProductionExclude, second.Current.Choice, "the latest choice wins")
	assert.Equal(t, domain.StudyProductionInclude, second.PreviousChoice)
	assert.True(t, firstAt.Equal(second.PreviousChosenAt))
	assert.True(t, secondAt.Equal(second.Current.ChosenAt))
	assert.True(t, second.Current.UpdatedAt.After(first.Current.UpdatedAt), "an effective change advances updated_at")
	assert.True(t, first.Current.CreatedAt.Equal(second.Current.CreatedAt), "created_at is kept")

	// Repeating the same choice changes nothing, not even its times.
	repeatAt := secondAt.Add(time.Hour)
	repeat, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, repeatAt)
	require.NoError(t, err)
	assert.False(t, repeat.Changed)
	assert.Equal(t, second.Current, repeat.Current, "a same-value repeat changes no time")
	assert.Equal(t, domain.StudyProductionExclude, repeat.PreviousChoice)
	assert.True(t, secondAt.Equal(repeat.PreviousChosenAt))

	// Replacing again returns to include, still on the same row.
	thirdAt := repeatAt.Add(time.Hour)
	third, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, thirdAt)
	require.NoError(t, err)
	assert.True(t, third.Changed)
	assert.Equal(t, first.Current.ID, third.Current.ID)
	assert.Equal(t, domain.StudyProductionInclude, third.Current.Choice)
	assert.Equal(t, domain.StudyProductionExclude, third.PreviousChoice)
	assert.True(t, secondAt.Equal(third.PreviousChosenAt))
	assert.True(t, third.Current.UpdatedAt.After(second.Current.UpdatedAt))

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[word.StudyItem])
}

func productionChoiceScopeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, choices := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))

	_, err := choices.SetStudyProductionChoice(other, Language, word.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "another learner's word is not found")
	_, err = choices.SetStudyProductionChoice(owner, "it", word.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "another language's word is not found")
	_, err = choices.SetStudyProductionChoice(owner, Language, "not-a-uuid", domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = choices.SetStudyProductionChoice(owner, Language, uuid.NewString(), domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrNotFound)

	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, studyReportDay)
	require.NoError(t, err)
	mine, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Len(t, mine, 1)
	theirs, err := choices.ListStudyProductionChoices(other, Language)
	require.NoError(t, err)
	assert.Empty(t, theirs, "another learner reads no choices")
	elsewhere, err := choices.ListStudyProductionChoices(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, elsewhere, "another language reads no choices")
}

func productionChoiceIdentityScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	noun := introducedStudyWord(t, h, owner, studyNoun("haus"))
	verb := introducedStudyWord(t, h, owner, domain.WordItem(Language, "haus", "VERB", ""))
	discriminated := introducedStudyWord(t, h, owner, domain.WordItem(Language, "haus", "NOUN", "source:1"))

	at := studyReportDay
	nounChange, err := choices.SetStudyProductionChoice(owner, Language, noun.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	verbChange, err := choices.SetStudyProductionChoice(owner, Language, verb.ID, domain.StudyProductionExclude, at)
	require.NoError(t, err)
	discriminatedChange, err := choices.SetStudyProductionChoice(owner, Language, discriminated.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	assert.NotEqual(t, nounChange.Current.ID, verbChange.Current.ID, "another part of speech is its own word")
	assert.NotEqual(t, nounChange.Current.ID, discriminatedChange.Current.ID, "another lexical discriminator is its own word")

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 3)
	assert.Equal(t, domain.StudyProductionInclude, listed[noun.StudyItem])
	assert.Equal(t, domain.StudyProductionExclude, listed[verb.StudyItem])
	assert.Equal(t, domain.StudyProductionInclude, listed[discriminated.StudyItem])
}

// productionChoiceReceipt is the undo receipt of the change just recorded.
func productionChoiceReceipt(change domain.StudyProductionChoiceChange) domain.StudyProductionChoiceReceipt {
	return domain.StudyProductionChoiceReceipt{
		ID: change.Current.ID, ExpectedUpdatedAt: change.Current.UpdatedAt,
		PreviousChoice: change.PreviousChoice, PreviousChosenAt: change.PreviousChosenAt,
	}
}

// productionChoiceExcludeUndoDeleteScenario excludes a word with no earlier
// choice, checks Undo deletes the row and restores the band-default state, and
// checks neither the exclude nor the Undo touched Study or Production progress.
func productionChoiceExcludeUndoDeleteScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	productionRecord := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: productionAfter(studyReportDay, 1),
	}
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, productionRecord))
	productionBefore, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, productionBefore, 1)
	logsBefore, err := h.StudyProduction().ListStudyProductionReviewLog(owner, productionBefore[0].ID)
	require.NoError(t, err)
	require.Len(t, logsBefore, 1)
	studyBefore, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	studyLogsBefore, err := h.StudyProgress().ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)

	change, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, studyReportDay.Add(time.Hour))
	require.NoError(t, err)
	require.True(t, change.Changed)
	assert.Equal(t, domain.StudyProductionExclude, change.Current.Choice)
	assert.Empty(t, change.PreviousChoice, "the word had no earlier choice")
	receipt := productionChoiceReceipt(change)

	undoable, ok, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	require.True(t, ok, "the exclude has an immediate undo")
	assert.Equal(t, change.Current.ID, undoable.ID)
	assert.Equal(t, domain.StudyProductionExclude, undoable.Choice)

	productionAfterExclude, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, productionBefore, productionAfterExclude, "exclude keeps Production progress")
	logsAfterExclude, err := h.StudyProduction().ListStudyProductionReviewLog(owner, productionBefore[0].ID)
	require.NoError(t, err)
	assert.Equal(t, logsBefore, logsAfterExclude, "exclude keeps the production log")
	assert.Equal(t, studyBefore, mustStudyProgress(t, h, owner), "exclude changes no Study progress")
	assert.Equal(t, studyLogsBefore, mustStudyReviewLog(t, h, owner, word.ID), "exclude writes no review log")

	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay))
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed, "Undo deletes the row when there was no previous choice")
	_, ok, err = choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay), domain.ErrNotFound, "a replayed Undo finds nothing")

	productionAfterUndo, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, productionBefore, productionAfterUndo, "Undo keeps Production progress")
	assert.Equal(t, studyBefore, mustStudyProgress(t, h, owner), "Undo changes no Study progress")
}

// productionChoiceExcludeUndoRestoreScenario excludes an included word and
// checks Undo writes include and its chosen_at back on the same row, keeping
// created_at and strictly advancing updated_at.
func productionChoiceExcludeUndoRestoreScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	firstAt := studyReportDay
	first, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, firstAt)
	require.NoError(t, err)
	require.True(t, first.Changed)

	secondAt := firstAt.Add(time.Hour)
	second, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, secondAt)
	require.NoError(t, err)
	require.True(t, second.Changed)
	assert.Equal(t, first.Current.ID, second.Current.ID)
	assert.Equal(t, domain.StudyProductionInclude, second.PreviousChoice)
	assert.True(t, firstAt.Equal(second.PreviousChosenAt))
	receipt := productionChoiceReceipt(second)

	undoable, ok, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, second.Current.ID, undoable.ID)
	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay))

	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[word.StudyItem], "Undo restores the previous include choice")
	restored, current, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, current, "the restored row is no longer the exclude version")
	assert.Equal(t, domain.StudyProductionInclude, restored.Choice)
	assert.True(t, firstAt.Equal(restored.ChosenAt), "Undo restores the previous chosen_at")
	assert.True(t, first.Current.CreatedAt.Equal(restored.CreatedAt), "Undo keeps created_at")
	assert.True(t, restored.UpdatedAt.After(second.Current.UpdatedAt), "Undo advances updated_at strictly")

	// The restored row keeps its id and created_at, restores chosen_at, and
	// advances updated_at strictly. A new include emits the row; read it back
	// through a fresh exclude to inspect the row version.
	third, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, secondAt.Add(time.Hour))
	require.NoError(t, err)
	require.True(t, third.Changed)
	assert.Equal(t, first.Current.ID, third.Current.ID, "the word keeps its one row")
	assert.True(t, first.Current.CreatedAt.Equal(third.Current.CreatedAt), "created_at is kept across Undo")
	assert.True(t, third.Current.UpdatedAt.After(second.Current.UpdatedAt), "Undo advances updated_at")
	assert.Equal(t, domain.StudyProductionInclude, third.PreviousChoice, "the restored include was the choice excluded again")
	assert.True(t, firstAt.Equal(third.PreviousChosenAt), "the restored chosen_at was kept")

	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay), domain.ErrStudyStale, "an old receipt is stale after another effective change")
}

// productionChoiceUndoScopeScenario checks Undo belongs to the learner,
// study language and word identity the receipt names.
func productionChoiceUndoScopeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, choices := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyProductionChoices()
	noun := introducedStudyWord(t, h, owner, studyNoun("haus"))
	verb := introducedStudyWord(t, h, owner, domain.WordItem(Language, "haus", "VERB", ""))

	nounChange, err := choices.SetStudyProductionChoice(owner, Language, noun.ID, domain.StudyProductionInclude, studyReportDay)
	require.NoError(t, err)
	verbChange, err := choices.SetStudyProductionChoice(owner, Language, verb.ID, domain.StudyProductionExclude, studyReportDay)
	require.NoError(t, err)
	nounReceipt, verbReceipt := productionChoiceReceipt(nounChange), productionChoiceReceipt(verbChange)

	// Another learner and another language can neither see nor undo it.
	_, ok, err := choices.StudyProductionChoiceUndoable(other, Language, verbReceipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(other, Language, verbReceipt, studyReportDay), domain.ErrNotFound)
	_, ok, err = choices.StudyProductionChoiceUndoable(owner, "it", verbReceipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, "it", verbReceipt, studyReportDay), domain.ErrNotFound)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, domain.StudyProductionChoiceReceipt{ID: "not-a-uuid", ExpectedUpdatedAt: verbReceipt.ExpectedUpdatedAt}, studyReportDay), domain.ErrNotFound)

	// Undoing one part of speech's exclude leaves the word's other identity
	// alone, and a receipt for the include row cannot undo an exclude.
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, nounReceipt, studyReportDay), domain.ErrStudyStale)
	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, verbReceipt, studyReportDay))
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[noun.StudyItem], "the other identity keeps its choice")

	// An unknown id is not found.
	unknown := verbReceipt
	unknown.ID = newStoreID()
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, unknown, studyReportDay), domain.ErrNotFound)
}

// productionChoiceUndoSupersededScenario checks a later effective choice makes
// the older undo receipt stale.
func productionChoiceUndoSupersededScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	_, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, studyReportDay)
	require.NoError(t, err)
	second, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, studyReportDay.Add(time.Hour))
	require.NoError(t, err)
	receipt := productionChoiceReceipt(second)
	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, studyReportDay.Add(2*time.Hour))
	require.NoError(t, err)
	_, ok, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay), domain.ErrStudyStale)
}

// productionChoiceUndoStudyActionScenario checks another Study action in the
// language closes the undo window.
func productionChoiceUndoStudyActionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	excluded := introducedStudyWord(t, h, owner, studyNoun("hund"))
	change, err := choices.SetStudyProductionChoice(owner, Language, excluded.ID, domain.StudyProductionExclude, studyReportDay)
	require.NoError(t, err)
	receipt := productionChoiceReceipt(change)
	other := introducedStudyWord(t, h, owner, studyNoun("baum"))
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: other.ID, ExpectedReps: other.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay.Add(2 * time.Hour), StudyDay: "2026-11-25", After: other.Memory,
	}))
	_, ok, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay), domain.ErrStudyStale)
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionExclude, listed[excluded.StudyItem], "the exclude stands")
}

// productionChoiceUndoProductionGradeScenario checks a later Production grade
// in the language closes the undo window.
func productionChoiceUndoProductionGradeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	// Prepare the other word first, so only its Production grade follows the
	// exclude, not any Study action.
	other := matureReviewContextWord(t, h, owner, studyNoun("berg"))
	excluded := introducedStudyWord(t, h, owner, studyNoun("katze"))
	change, err := choices.SetStudyProductionChoice(owner, Language, excluded.ID, domain.StudyProductionExclude, studyReportDay)
	require.NoError(t, err)
	receipt := productionChoiceReceipt(change)
	gradedAt := studyReportDay.Add(2 * time.Hour)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: other.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: gradedAt, StudyDay: "2026-11-25", After: productionAfter(gradedAt, 1),
	}))
	_, ok, err := choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay), domain.ErrStudyStale)
}

// productionChoiceGradeExcludedScenario checks the Production-grade transaction
// refuses an excluded word as stale and grades it again once included.
func productionChoiceGradeExcludedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	_, err := choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionExclude, studyReportDay)
	require.NoError(t, err)
	grade := domain.StudyProductionGradeRecord{
		ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay.Add(time.Hour), StudyDay: "2026-11-25", After: productionAfter(studyReportDay.Add(time.Hour), 1),
	}
	require.ErrorIs(t, h.StudyProduction().RecordStudyProductionGrade(owner, grade), domain.ErrStudyStale, "an excluded word's Production card is stale")
	rows, err := h.StudyProduction().ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, rows, "the refused grade writes no Production progress")

	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, studyReportDay.Add(2*time.Hour))
	require.NoError(t, err)
	require.NoError(t, h.StudyProduction().RecordStudyProductionGrade(owner, grade), "including the word allows its Production card to grade again")
}

// mustStudyProgress reads the learner's Study progress, failing the test on a
// store error.
func mustStudyProgress(t *testing.T, h Harness, owner string) []domain.StudyProgress {
	t.Helper()
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	return progress
}

// mustStudyReviewLog reads a word's Study review log, failing the test on a
// store error.
func mustStudyReviewLog(t *testing.T, h Harness, owner, progressID string) []domain.StudyReviewLog {
	t.Helper()
	logs, err := h.StudyProgress().ListStudyReviewLog(owner, progressID)
	require.NoError(t, err)
	return logs
}

// newStoreID returns a UUID spelling neither store can hold a row for.
func newStoreID() string { return uuid.NewString() }

func productionChoiceInvalidScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, choices := h.Seeds().Owner(), h.StudyProductionChoices()
	idiom := introducedStudyWord(t, h, owner, domain.IdiomItem(Language, "haus"))
	word := introducedStudyWord(t, h, owner, studyNoun("baum"))

	_, err := choices.SetStudyProductionChoice(owner, Language, idiom.ID, domain.StudyProductionInclude, studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "an Idiom gets no Production choice")
	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionChoice("maybe"), studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "a choice other than include or exclude is refused")
	_, err = choices.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionChoice(""), studyReportDay)
	require.ErrorIs(t, err, domain.ErrInvalidStudyProductionChoice, "the empty choice is not a stored choice")
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed)
}

// matureProductionPlanWord seeds one lemma in a Book with Read text, gives it a
// translated blankable Study material, introduces it and grades it Mature.
// It is a Production-plan candidate for the Study day at studyReportDay.
func matureProductionPlanWord(t *testing.T, h Harness, owner, lemma string) domain.StudyProgress {
	t.Helper()
	identity := studyNoun(lemma)
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: lemma, Lemma: lemma, UPOS: "NOUN"}}})
	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, occurrences[0])
	require.NoError(t, err)
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, domain.StudyMaterialReadyContent{
		BookID: occurrences[0].BookID, AnalysisRunID: occurrences[0].AnalysisRunID, CorpusID: occurrences[0].CorpusID,
		SentenceOrdinal: occurrences[0].SentenceOrdinal, TokenOrdinal: occurrences[0].TokenOrdinal,
		Sentence: sentence.Text, TargetWord: lemma, Gloss: "a " + lemma, SentenceTranslation: "The " + lemma + ".",
	}))
	introduced := seedIntroducedStudyWord(t, h, owner, identity, materialID, studyReportDay)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: studyReportDay.Add(30 * 24 * time.Hour),
		Stability: 30, Difficulty: 5.1, ScheduledDays: 30, Reps: 1, LastReview: studyReportDay,
	}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: introduced.ID, ExpectedReps: introduced.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
	}))
	introduced.Memory = after
	return introduced
}

// studyDayPlanProductionIneligibleScenario checks the Production plan
// tombstones a choice exclude or recognition lapse writes: an exclude leaves
// the active entry ineligible and a same-day undo restores it in the same
// operation, fresh include does not restore it, another reason stays, a lapsed
// word leaves its tombstone on undo, a next-day undo leaves the old plan as it
// stands, and Production progress and completed entries are untouched.
func studyDayPlanProductionIneligibleScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	at := studyReportDay.Add(time.Hour)
	planStore, choiceStore := h.StudyDayPlan(), h.StudyProductionChoices()
	progressStore, productionStore := h.StudyProgress(), h.StudyProduction()
	weg := matureProductionPlanWord(t, h, owner, "weg")
	haus := matureProductionPlanWord(t, h, owner, "haus")
	buch := matureProductionPlanWord(t, h, owner, "buch")
	tisch := matureProductionPlanWord(t, h, owner, "tisch")
	extra := matureProductionPlanWord(t, h, owner, "extra")

	for _, word := range []domain.StudyProgress{weg, haus, buch, tisch, extra} {
		change, err := choiceStore.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
		require.NoError(t, err)
		require.True(t, change.Changed)
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	require.Len(t, plan.Items, 5)
	positions := map[string]int64{}
	itemIDs := map[string]string{}
	for _, item := range plan.Items {
		assert.Equal(t, domain.StudyDayPlanFirstProduction, item.Kind)
		positions[item.Item.CanonicalLemma] = item.Position
		itemIDs[item.Item.CanonicalLemma] = item.ID
	}
	shownAt := at.Add(time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, itemIDs["weg"], shownAt))

	// Complete haus's first attempt: its completed entry and Production
	// progress must survive every later removal, undo and lapse. A grade naming
	// an unknown or another word's material is stale first; one naming haus's
	// earlier material after a real refresh counts and logs the material shown.
	prodAt := at.Add(2 * time.Minute)
	stale := domain.StudyProductionGradeRecord{
		ProgressID: haus.ID, ExpectedReps: 0, MaterialID: "00000000-0000-4000-8000-0000000000aa",
		Grade: domain.StudyGradeGotIt, ReviewedAt: prodAt, StudyDay: "2026-11-25", After: productionAfter(prodAt, 1),
		PlanID: plan.ID, PlanItemID: itemIDs["haus"], PlanItemKind: domain.StudyDayPlanFirstProduction,
	}
	require.ErrorIs(t, productionStore.RecordStudyProductionGrade(owner, stale), domain.ErrStudyStale)
	anotherWord := stale
	anotherWord.MaterialID = weg.MaterialID
	require.ErrorIs(t, productionStore.RecordStudyProductionGrade(owner, anotherWord), domain.ErrStudyStale)
	storedStale, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, 0, storedStale.AnswerCount, "an unknown or another word's material Production grade counts no answer")
	assert.True(t, planEntry(t, storedStale, "haus").Active())

	shownMaterial := haus.MaterialID
	refs, err := h.StudyCorrections().ListStudyOccurrences(owner, haus.StudyItem)
	require.NoError(t, err)
	require.NotEmpty(t, refs, "haus has an occurrence to refresh from")
	refresh, created, err := h.StudyCorrections().ReserveStudyRefresh(owner, haus.StudyItem, shownMaterial, refs[0])
	require.NoError(t, err)
	require.True(t, created)
	refreshContent := studyReadyContent()
	refreshContent.BookID, refreshContent.AnalysisRunID, refreshContent.CorpusID = refs[0].BookID, refs[0].AnalysisRunID, refs[0].CorpusID
	refreshContent.SentenceOrdinal, refreshContent.TokenOrdinal = refs[0].SentenceOrdinal, refs[0].TokenOrdinal
	refreshContent.TargetWord, refreshContent.Gloss = haus.CanonicalLemma, "a house"
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, refresh, refreshContent))
	require.NoError(t, h.StudyCorrections().CompleteStudyRefreshes(owner, Language, at))
	listed, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	var moved domain.StudyProgress
	for _, item := range listed {
		if item.ID == haus.ID {
			moved = item
		}
	}
	require.NotEqual(t, shownMaterial, moved.MaterialID, "haus moved onto refreshed material before the answer")
	require.False(t, moved.Corrected(), "a refresh is not a correction")
	require.NoError(t, productionStore.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: haus.ID, ExpectedReps: 0, MaterialID: shownMaterial, Grade: domain.StudyGradeGotIt,
		ReviewedAt: prodAt, StudyDay: "2026-11-25", After: productionAfter(prodAt, 1),
		PlanID: plan.ID, PlanItemID: itemIDs["haus"], PlanItemKind: domain.StudyDayPlanFirstProduction,
	}))
	productionBefore, err := productionStore.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, productionBefore, 1)
	logsBefore, err := productionStore.ListStudyProductionReviewLog(owner, productionBefore[0].ID)
	require.NoError(t, err)
	require.Len(t, logsBefore, 1)
	assert.Equal(t, shownMaterial, logsBefore[0].MaterialID, "the production log names the material shown")
	require.Len(t, productionBefore, 1)

	// Exclude weg: its shown entry leaves with reason ineligible, keeping its
	// position, shown mark and history.
	excludeAt := at.Add(3 * time.Minute)
	exclude, err := choiceStore.SetStudyProductionChoice(owner, Language, weg.ID, domain.StudyProductionExclude, excludeAt)
	require.NoError(t, err)
	require.True(t, exclude.Changed)
	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	excluded := planEntry(t, stored, "weg")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, excluded.RemovedReason)
	assert.True(t, excludeAt.Equal(excluded.RemovedAt))
	assert.Equal(t, positions["weg"], excluded.Position)
	assert.True(t, excluded.CompletedAt.IsZero(), "exclude fakes no grade")
	assert.True(t, shownAt.Equal(excluded.ShownAt), "exclude keeps the shown mark")
	assert.Equal(t, 3, stored.Remaining(), "a removed entry no longer counts; the completed entry counts as finished")
	progressAfterExclude, err := productionStore.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, productionBefore, progressAfterExclude, "exclude keeps Production progress")

	// Same-day undo clears the ineligible tombstone in the same operation as
	// the choice undo and restores the entry in its place.
	require.NoError(t, choiceStore.UndoStudyProductionChoice(owner, Language, productionChoiceReceipt(exclude), excludeAt.Add(time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	restored := planEntry(t, stored, "weg")
	assert.True(t, restored.Active())
	assert.Empty(t, restored.RemovedReason)
	assert.Equal(t, positions["weg"], restored.Position)
	assert.True(t, shownAt.Equal(restored.ShownAt))
	assert.Equal(t, 4, stored.Remaining(), "the restored entry counts again")
	choices, err := choiceStore.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[weg.StudyItem], "undo restores the previous include")

	// A fresh include mid-day is not an undo: the tombstone stays.
	excludeAgainAt := excludeAt.Add(2 * time.Minute)
	excludeAgain, err := choiceStore.SetStudyProductionChoice(owner, Language, weg.ID, domain.StudyProductionExclude, excludeAgainAt)
	require.NoError(t, err)
	require.True(t, excludeAgain.Changed)
	_, err = choiceStore.SetStudyProductionChoice(owner, Language, weg.ID, domain.StudyProductionInclude, excludeAgainAt.Add(time.Minute))
	require.NoError(t, err)
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	stillRemoved := planEntry(t, stored, "weg")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, stillRemoved.RemovedReason, "a fresh include does not restore a tombstone")
	assert.Equal(t, 3, stored.Remaining())
	showAt := excludeAgainAt.Add(time.Minute)
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, itemIDs["buch"], showAt))
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, itemIDs["tisch"], showAt))

	// Another removal reason stays on a choice undo, even though the restored
	// include makes extra eligible again. Pausing removes extra (unshown)
	// while buch and tisch are shown and stay active.
	pauseAt := excludeAgainAt.Add(2 * time.Minute)
	require.NoError(t, h.StudyLanguageSettings().SetStudyLanguageStatus(owner, Language, domain.StudyStatusPaused, pauseAt))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "extra").RemovedReason)
	assert.True(t, planEntry(t, stored, "buch").Active(), "a shown Production entry stays")
	assert.True(t, planEntry(t, stored, "tisch").Active(), "a shown Production entry stays")
	extraExclude, err := choiceStore.SetStudyProductionChoice(owner, Language, extra.ID, domain.StudyProductionExclude, pauseAt.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, extraExclude.Changed)
	require.NoError(t, choiceStore.UndoStudyProductionChoice(owner, Language, productionChoiceReceipt(extraExclude), pauseAt.Add(2*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "extra").RemovedReason, "undo never clears another removal reason")
	require.NoError(t, h.StudyLanguageSettings().SetStudyLanguageStatus(owner, Language, domain.StudyStatusMaintaining, pauseAt.Add(3*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedStatus, planEntry(t, stored, "extra").RemovedReason, "returning from Paused leaves its status entry removed")

	// A recognition lapse tombstones the active Production entry ineligible in
	// the grade's transaction, and an undo while the word is not Mature leaves
	// the tombstone.
	lapseAt := pauseAt.Add(4 * time.Minute)
	require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: tisch.ID, ExpectedReps: tisch.Memory.Reps, Grade: domain.StudyGradeAgain,
		ReviewedAt: lapseAt, StudyDay: "2026-11-25",
		After: domain.StudyMemory{
			State: domain.StudyStateRelearning, Due: lapseAt.Add(10 * time.Minute), Stability: 1,
			Difficulty: 5, ScheduledDays: 1, Reps: tisch.Memory.Reps + 1, Lapses: 1, LastReview: lapseAt,
		},
	}))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	lapsed := planEntry(t, stored, "tisch")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, lapsed.RemovedReason)
	assert.True(t, lapseAt.Equal(lapsed.RemovedAt))
	lapseExclude, err := choiceStore.SetStudyProductionChoice(owner, Language, tisch.ID, domain.StudyProductionExclude, lapseAt.Add(time.Minute))
	require.NoError(t, err)
	require.True(t, lapseExclude.Changed)
	require.NoError(t, choiceStore.UndoStudyProductionChoice(owner, Language, productionChoiceReceipt(lapseExclude), lapseAt.Add(2*time.Minute)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, planEntry(t, stored, "tisch").RemovedReason, "undo leaves the tombstone when the word lapsed")
	choices, err = choiceStore.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[tisch.StudyItem], "the choice undo itself still restores include")

	// A next-day undo restores the choice but leaves the old plan as it stands.
	buchExcludeAt := lapseAt.Add(10 * time.Minute)
	buchExclude, err := choiceStore.SetStudyProductionChoice(owner, Language, buch.ID, domain.StudyProductionExclude, buchExcludeAt)
	require.NoError(t, err)
	require.True(t, buchExclude.Changed)
	require.NoError(t, choiceStore.UndoStudyProductionChoice(owner, Language, productionChoiceReceipt(buchExclude), buchExcludeAt.Add(24*time.Hour)))
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	oldBuch := planEntry(t, stored, "buch")
	assert.Equal(t, domain.StudyDayPlanRemovedIneligible, oldBuch.RemovedReason, "a next-day undo leaves the old plan untouched")
	assert.True(t, buchExcludeAt.Equal(oldBuch.RemovedAt))
	choices, err = choiceStore.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyProductionInclude, choices[buch.StudyItem], "the next-day undo still restores the choice")

	// Completed entries and Production progress stay untouched throughout.
	stored, err = planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	completed := planEntry(t, stored, "haus")
	assert.True(t, prodAt.Equal(completed.CompletedAt))
	assert.True(t, completed.RemovedAt.IsZero())
	assert.Equal(t, positions["haus"], completed.Position)
	productionAfterAll, err := productionStore.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, productionBefore, productionAfterAll, "choices, undo and lapse keep Production progress")
	logsAfterAll, err := productionStore.ListStudyProductionReviewLog(owner, productionBefore[0].ID)
	require.NoError(t, err)
	assert.Equal(t, logsBefore, logsAfterAll, "choices, undo and lapse keep the Production log")
}
