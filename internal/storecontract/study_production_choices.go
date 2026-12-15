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
// UndoStudyProductionChoice deletes the row when the previous choice was empty,
// or restores the previous choice and chosen_at on the same row keeping
// created_at and strictly advancing updated_at. A missing or foreign row is
// domain.ErrNotFound; a stale, superseded or replayed receipt is
// domain.ErrStudyStale. Neither changes Study progress or Production progress.
type StudyProductionChoiceStore interface {
	ListStudyProductionChoices(owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
	SetStudyProductionChoice(owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error)
	StudyProductionChoiceUndoable(owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error)
	UndoStudyProductionChoice(owner, language string, receipt domain.StudyProductionChoiceReceipt) error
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

	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, receipt))
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed, "Undo deletes the row when there was no previous choice")
	_, ok, err = choices.StudyProductionChoiceUndoable(owner, Language, receipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt), domain.ErrNotFound, "a replayed Undo finds nothing")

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
	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, receipt))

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

	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt), domain.ErrStudyStale, "an old receipt is stale after another effective change")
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
	require.ErrorIs(t, choices.UndoStudyProductionChoice(other, Language, verbReceipt), domain.ErrNotFound)
	_, ok, err = choices.StudyProductionChoiceUndoable(owner, "it", verbReceipt)
	require.NoError(t, err)
	assert.False(t, ok)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, "it", verbReceipt), domain.ErrNotFound)
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, domain.StudyProductionChoiceReceipt{ID: "not-a-uuid", ExpectedUpdatedAt: verbReceipt.ExpectedUpdatedAt}), domain.ErrNotFound)

	// Undoing one part of speech's exclude leaves the word's other identity
	// alone, and a receipt for the include row cannot undo an exclude.
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, nounReceipt), domain.ErrStudyStale)
	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, verbReceipt))
	listed, err := choices.ListStudyProductionChoices(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, domain.StudyProductionInclude, listed[noun.StudyItem], "the other identity keeps its choice")

	// An unknown id is not found.
	unknown := verbReceipt
	unknown.ID = newStoreID()
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, unknown), domain.ErrNotFound)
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
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt), domain.ErrStudyStale)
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
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt), domain.ErrStudyStale)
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
	require.ErrorIs(t, choices.UndoStudyProductionChoice(owner, Language, receipt), domain.ErrStudyStale)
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
