package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyKnownMarkExactUndoScenarios pin that a Mark or Unmark's Undo reverses
// exactly that action (ADR 0206 §6, §8): only the plan entries it removed, in
// place; the row an Unmark deleted with its own times and saved progress; an
// undone action no longer closing an earlier Undo; a bulk Mark skipping even a
// lone Discarded word; a card of another language; and a Restore that finds
// the Discard replaced by a mark.
func studyKnownMarkExactUndoScenarios() []Scenario {
	return []Scenario{
		{Name: "undoing a later mark restores no plan entry an earlier mark removed", Run: studyKnownMarkUndoRestoresOnlyItsOwnEntriesScenario},
		{Name: "undoing a mark restores its entry in place while another entry shown since keeps its place", Run: studyKnownMarkUndoInPlaceAfterAShownEntryScenario},
		{Name: "undoing an unmark puts the mark back with its own times and saved introduction progress", Run: studyKnownMarkUndoUnmarkRestoresTheRowScenario},
		{Name: "undoing a later action reopens an earlier Undo", Run: studyKnownMarkUndoneActionReopensEarlierUndoScenario},
		{Name: "a page's bulk mark skips a lone Discarded word and records no batch", Run: studyKnownMarkBulkSkipsALoneDiscardScenario},
		{Name: "marking a card of another language changes nothing", Run: studyKnownMarkCardOfAnotherLanguageScenario},
		{Name: "restoring a Discard a mark replaced finds nothing and keeps the mark", Run: studyKnownMarkRestoreAfterMarkScenario},
	}
}

func studyKnownMarkUndoRestoresOnlyItsOwnEntriesScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan()
	now := studyReportDay
	word := dueReviewProgress(t, h, owner, now, "haus")[0]
	_, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)

	first, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, now.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, first.Count)
	unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{word.StudyItem}, now.Add(2*time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, unmarked.Count)
	removed := planEntry(t, mustStudyDayPlan(t, planStore, owner, now), "haus")
	require.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason, "an Unmark leaves the first mark's tombstone")

	second, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, now.Add(3*time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, second.Count)
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, second.ID, now.Add(4*time.Hour)))

	after := planEntry(t, mustStudyDayPlan(t, planStore, owner, now), "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, after.RemovedReason, "the second mark removed nothing, so its Undo restores nothing")
	assert.True(t, removed.RemovedAt.Equal(after.RemovedAt))
}

func studyKnownMarkUndoInPlaceAfterAShownEntryScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan()
	now := studyReportDay
	require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
	dueReviewProgress(t, h, owner, now, "haus", "hund")
	for _, lemma := range []string{"buch", "tisch", "stuhl"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	newWords := planNewWordEntries(plan)
	require.NotEmpty(t, newWords)
	target := newWords[0]
	targetWord := domain.WordItem(Language, target.Item.CanonicalLemma, target.Item.UPOS, target.Item.LexicalDiscriminator)
	before := map[string]domain.StudyDayPlanItem{}
	for _, item := range plan.Items {
		before[item.ID] = item
	}

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{targetWord}, domain.StudyKnownMarkRow, now.Add(time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)
	// Another card is shown before Undo; showing is not a Study action.
	shown := planEntry(t, mustStudyDayPlan(t, planStore, owner, now), "hund")
	require.NoError(t, planStore.ShowStudyDayPlanItem(owner, plan.ID, shown.ID, now.Add(2*time.Hour)))
	afterMark := mustStudyDayPlan(t, planStore, owner, now)

	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, batch.ID, now.Add(3*time.Hour)))
	restored := mustStudyDayPlan(t, planStore, owner, now)
	entry := planEntryByID(t, restored, target.ID)
	assert.True(t, entry.Active(), "the mark's own entry is restored")
	assert.Equal(t, before[target.ID].Position, entry.Position, "in the place it held")
	for _, item := range afterMark.Items {
		if item.ID == target.ID {
			continue
		}
		got := planEntryByID(t, restored, item.ID)
		assert.Equal(t, item.Position, got.Position, "Undo moves no other entry (%s)", item.Item.CanonicalLemma)
		assert.Equal(t, item.ShownAt.IsZero(), got.ShownAt.IsZero(), "the entry shown since stays shown")
	}
}

func studyKnownMarkUndoUnmarkRestoresTheRowScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
	now := studyReportDay

	// An introduction mark's saved progress survives an Unmark and its Undo.
	require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
	introduced := studyNoun("haus")
	readyNewWordCandidate(t, h, owner, introduced)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	card, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, planEntry(t, plan, "haus").ID, now.Add(time.Minute))
	require.NoError(t, err)
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		ProgressID: card.Progress.ID, Language: Language, MaterialID: card.Progress.MaterialID,
		ExpectedReps: card.Progress.Memory.Reps, MarkedAt: now.Add(time.Hour),
	})
	require.NoError(t, err)

	// A Discard replaced by a mark keeps its hold start, while the mark has its
	// own disposition time.
	discardedWord := introducedStudyWord(t, h, owner, studyNoun("buch"))
	record := discardRecord(discardedWord)
	record.DiscardedAt = now.Add(-time.Hour)
	_, err = discards.DiscardStudyItem(owner, record)
	require.NoError(t, err)
	_, err = marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{discardedWord.StudyItem}, domain.StudyKnownMarkRow, now.Add(2*time.Hour))
	require.NoError(t, err)

	marked, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, marked, 2)
	byItem := map[domain.StudyItem]domain.StudyDiscard{}
	for _, row := range marked {
		require.Equal(t, domain.StudyDiscardMarkedKnown, row.Disposition)
		byItem[row.StudyItem] = row
	}
	require.NotEmpty(t, byItem[introduced].MaterialID, "the introduction mark saved its progress")

	unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{introduced, discardedWord.StudyItem}, now.Add(3*time.Hour))
	require.NoError(t, err)
	require.Equal(t, 2, unmarked.Count)
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, unmarked.ID, now.Add(4*time.Hour)))

	restored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, restored, 2)
	for _, row := range restored {
		want := byItem[row.StudyItem]
		assert.Equal(t, domain.StudyDiscardMarkedKnown, row.Disposition)
		assert.True(t, want.DiscardedAt.Equal(row.DiscardedAt), "%s keeps its hold start", row.CanonicalLemma)
		assert.True(t, want.DispositionAt.Equal(row.DispositionAt), "%s keeps the mark's own disposition time", row.CanonicalLemma)
		assert.Equal(t, want.MaterialID, row.MaterialID, "%s keeps its saved material", row.CanonicalLemma)
		assert.True(t, want.IntroducedAt.Equal(row.IntroducedAt), "%s keeps its saved introduced time", row.CanonicalLemma)
	}
	buch := byItem[discardedWord.StudyItem]
	assert.True(t, buch.DispositionAt.After(buch.DiscardedAt), "the mark's time is not the Discard's hold start")
}

func studyKnownMarkUndoneActionReopensEarlierUndoScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	first := introducedStudyWord(t, h, owner, studyNoun("haus"))
	second := introducedStudyWord(t, h, owner, studyNoun("buch"))
	other := introducedStudyWord(t, h, owner, studyNoun("hund"))

	earlier, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{first.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(time.Hour))
	require.NoError(t, err)
	later, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{second.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(2*time.Hour))
	require.NoError(t, err)
	_, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, earlier.ID)
	require.NoError(t, err)
	require.False(t, undoable, "the later mark closes the earlier Undo")
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, later.ID, studyReportDay.Add(3*time.Hour)))
	_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, earlier.ID)
	require.NoError(t, err)
	assert.True(t, undoable, "an undone mark no longer counts as a later action")

	record := discardRecord(other)
	record.DiscardedAt = studyReportDay.Add(4 * time.Hour)
	discard, err := discards.DiscardStudyItem(owner, record)
	require.NoError(t, err)
	_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, earlier.ID)
	require.NoError(t, err)
	require.False(t, undoable, "a discard closes the earlier Undo")
	require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, studyReportDay.Add(5*time.Hour)))
	_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, earlier.ID)
	require.NoError(t, err)
	assert.True(t, undoable, "an undone discard no longer counts as a later action")
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, earlier.ID, studyReportDay.Add(6*time.Hour)))
}

func studyKnownMarkBulkSkipsALoneDiscardScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
	require.NoError(t, err)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkPage, discard.DiscardedAt.Add(time.Hour))
	require.NoError(t, err)
	assert.Zero(t, batch.Count)
	assert.Equal(t, 1, batch.SkippedDiscarded, "the lone Discarded word is skipped and counted")
	assert.Empty(t, batch.Items)
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardDiscarded, stored[0].Disposition, "the Discard stands")
	events, err := h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "a mark that applied to nothing records no event")
	_, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, batch.ID)
	require.NoError(t, err)
	assert.False(t, undoable, "and offers no Undo")
}

func studyKnownMarkCardOfAnotherLanguageScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	_, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		ProgressID: word.ID, Language: "it", MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, MarkedAt: studyReportDay.Add(time.Hour),
	})
	require.ErrorIs(t, err, domain.ErrNotFound, "progress of another language is not the card shown")
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stored)
}

func studyKnownMarkRestoreAfterMarkScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
	require.NoError(t, err)
	_, err = marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(time.Hour))
	require.NoError(t, err)

	require.ErrorIs(t, discards.RestoreStudyDiscard(owner, discard.ID, studyReportDay.Add(2*time.Hour)), domain.ErrNotFound)
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition, "the mark stands")
	listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	requireSameMemory(t, word.Memory, listed[0].Memory)
}
