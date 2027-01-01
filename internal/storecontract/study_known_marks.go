package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyKnownMarkStore is the Marked known word surface under test (ADR 0206).
// MarkStudyWordsKnown takes a batch of word identities in one study language
// and, for each word with no held row, inserts a Marked known row, removes the
// word's active entries from today's Daily plan with reason marked_known, and
// records one mark event under a fresh batch ID. A single word whose held row is
// a Discard replaces it, keeping the hold start and saved progress (ADR 0206
// §6); a word with any other held row (already Marked known, or Discarded in a
// batch of more than one word) is skipped. An Idiom is skipped too, as Idioms
// cannot be marked. A word in study keeps its progress and is held. Count is
// the number of words marked, Items names the words marked in order, and
// SkippedDiscarded counts the posted Discarded words a batch of more than one
// word skipped; a single Discarded word replaces its Discard instead.
//
// MarkStudyCardKnown marks the word whose card, an introduction or a review,
// the learner was shown (ADR 0206 §10). A card answered or replaced since is
// domain.ErrStudyStale and an unknown card is domain.ErrNotFound; a word
// already held is ignored with no row written. When the card is the word's
// introduction, its never-graded progress is removed and its material and
// introduced time are saved on the Marked known row so Undo restores them; a
// word with graded reviews keeps its progress and is held. Today's active plan
// entries leave with reason marked_known and one mark event is recorded under a
// fresh batch ID.
//
// UnmarkStudyWords takes a batch of word identities in one study language and,
// for each word with a Marked known row, deletes it, moves a word in study's
// due date later by the time it was held, and records one unmark event under a
// fresh batch ID with the held-since time and the due shift applied. A word
// without a Marked known row is skipped, a Discard row is never deleted, and a
// word that removed its never-graded progress gains no progress back. Count is
// the number of words unmarked.
//
// StudyKnownMarkBatchUndoable returns a batch and whether Undo is still
// offered: its events exist for the learner and no Study action followed the
// batch in its language, ignoring the batch itself. UndoStudyKnownMarkBatch
// reverses exactly the batch in one transaction: a mark deletes its Marked
// known row or puts a replaced Discard back, an unmark re-holds the word and
// moves its due date back by the recorded shift, today's plan entries are
// restored or removed with reason marked_known on the same Study day only,
// and the batch's events are deleted. It is domain.ErrStudyStale once another
// Study action followed the batch, and domain.ErrNotFound when the batch is
// missing or another learner's.
type StudyKnownMarkStore interface {
	MarkStudyWordsKnown(owner, language string, words []domain.StudyItem, scope domain.StudyKnownMarkScope, now time.Time) (domain.StudyKnownMarkBatch, error)
	MarkStudyCardKnown(owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error)
	UnmarkStudyWords(owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error)
	StudyKnownMarkBatchUndoable(owner, batchID string) (domain.StudyKnownMarkBatch, bool, error)
	UndoStudyKnownMarkBatch(owner, batchID string, now time.Time) error
}

// StudyKnownMarkEvent is one recorded mark or unmark event as the store
// contract observes it (ADR 0206 §11). DueShift is nil when the event applied
// no due-date shift.
type StudyKnownMarkEvent struct {
	BatchID, Language string
	StudyItem         domain.StudyItem
	Action            string
	ReplacedDiscard   bool
	HeldSince         time.Time
	DueShift          *time.Duration
	OccurredAt        time.Time
}

func studyKnownMarkScenarios() []Scenario {
	return []Scenario{
		{Name: "marking a word in study known holds it and keeps its progress", Run: studyKnownMarkInStudyScenario},
		{Name: "marking a planned new word known removes today's entry with marked_known and never offers it", Run: studyKnownMarkPlannedNewWordScenario},
		{Name: "marking the same word known twice changes nothing the second time", Run: studyKnownMarkTwiceScenario},
		{Name: "marks belong to their learner and study language", Run: studyKnownMarkOwnerAndLanguageScenario},
		{Name: "marking a single Discarded word known replaces its Discard and keeps its hold start", Run: studyKnownMarkReplacesDiscardScenario},
		{Name: "a mark of several words skips a Discarded word", Run: studyKnownMarkBatchSkipsDiscardScenario},
		{Name: "discarding a Marked known word replaces its mark, and the Discard's Undo turns it back", Run: studyKnownMarkDiscardReplacesMarkScenario},
		{Name: "marking an introduction card known removes its progress and today's entry, and undo restores them in place", Run: studyKnownMarkCardIntroductionScenario},
		{Name: "marking a card known after its material is refreshed saves it", Run: studyKnownMarkCardRefreshedMaterialScenario},
		{Name: "marking a card known naming another word's, unknown or replaced material is stale", Run: studyKnownMarkCardStaleMaterialScenario},
		{Name: "marking a stale, unknown, Idiom or held card changes nothing", Run: studyKnownMarkCardRefusalsScenario},
		{Name: "unmarking a word in study moves its due date later by the time held and lifts the hold", Run: func(t *testing.T, h Harness) {
			owner, marks, progress := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			markedAt := studyReportDay.Add(time.Hour)
			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markedAt)
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)

			unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{word.StudyItem}, markedAt.Add(30*time.Hour))
			require.NoError(t, err)
			assert.NotEmpty(t, unmarked.ID)
			assert.NotEqual(t, marked.ID, unmarked.ID)
			assert.Equal(t, Language, unmarked.Language)
			assert.Equal(t, domain.StudyKnownMarkActionUnmark, unmarked.Action)
			assert.Equal(t, 1, unmarked.Count)
			assert.Equal(t, []domain.StudyItem{word.StudyItem}, unmarked.Items)
			assert.Zero(t, unmarked.SkippedDiscarded)
			assert.False(t, unmarked.RecordedAt.IsZero())

			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.False(t, listed[0].Held, "unmarking lifts the hold")
			assert.Equal(t, word.MaterialID, listed[0].MaterialID, "the material is kept")
			assert.Equal(t, word.LearnedMeaning, listed[0].LearnedMeaning, "the Learned meaning is kept")
			wantDue := word.Memory.Due.Add(30 * time.Hour)
			assert.True(t, wantDue.Equal(listed[0].Memory.Due), "due %v, want %v", listed[0].Memory.Due, wantDue)
			wantMemory := word.Memory
			wantMemory.Due = wantDue
			requireSameMemory(t, wantMemory, listed[0].Memory)
			stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored, "the Marked known row is deleted")
		}},
		{Name: "unmarking a never-introduced word makes it a candidate again", Run: func(t *testing.T, h Harness) {
			owner, marks, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan()
			word := studyNoun("haus")
			now := studyReportDay
			require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
			readyNewWordCandidate(t, h, owner, word)
			plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
			require.NoError(t, err)
			require.Len(t, planNewWordEntries(plan), 1)

			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word}, domain.StudyKnownMarkRow, now.Add(time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)
			unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{word}, now.Add(2*time.Hour))
			require.NoError(t, err)
			assert.Equal(t, 1, unmarked.Count)

			stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored, "the Marked known row is deleted")
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, listed, "a never-introduced word gains no progress")
			next, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(24*time.Hour))
			require.NoError(t, err)
			entries := planNewWordEntries(next)
			require.Len(t, entries, 1, "the word is a new-word candidate again")
			assert.Equal(t, word, entries[0].Item)
		}},
		{Name: "unmarking a word that is not marked is a no-op", Run: func(t *testing.T, h Harness) {
			owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
			unmarked := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discardedWord := introducedStudyWord(t, h, owner, studyNoun("buch"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(discardedWord))
			require.NoError(t, err)

			batch, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{
				unmarked.StudyItem, discardedWord.StudyItem, domain.IdiomItem(Language, "ins gras beissen"),
			}, studyReportDay.Add(2*time.Hour))
			require.NoError(t, err)
			assert.Zero(t, batch.Count)
			assert.Equal(t, domain.StudyKnownMarkActionUnmark, batch.Action)
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1)
			assert.Equal(t, discard.ID, stored[0].ID)
			assert.Equal(t, domain.StudyDiscardDiscarded, stored[0].Disposition, "a Discard row is never deleted")
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, events, "a skipped word writes no event")
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.False(t, listed[0].Held)
			assert.True(t, unmarked.Memory.Due.Equal(listed[0].Memory.Due), "an unmarked word keeps its due date")
		}},
		{Name: "undoing a mark restores the prior state, today's plan entry in place, and deletes its events", Run: func(t *testing.T, h Harness) {
			owner, other, marks, planStore := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyKnownMarks(), h.StudyDayPlan()
			now := studyReportDay
			progress := dueReviewProgress(t, h, owner, now, "haus")
			require.Len(t, progress, 1)
			word := progress[0]
			plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
			require.NoError(t, err)
			require.Len(t, plan.Items, 1)
			original := planEntry(t, plan, "haus")
			actionAt := now.Add(time.Hour)

			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)
			stored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(now))
			require.NoError(t, err)
			removed := planEntry(t, stored, "haus")
			assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
			assert.Equal(t, original.Position, removed.Position)
			assert.Equal(t, 0, stored.Remaining())

			batch, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			assert.True(t, undoable)
			assert.Equal(t, marked.ID, batch.ID)
			assert.Equal(t, Language, batch.Language)
			assert.Equal(t, domain.StudyKnownMarkActionMark, batch.Action)
			assert.Equal(t, 1, batch.Count)
			assert.False(t, batch.RecordedAt.IsZero())

			foreign, undoable, err := marks.StudyKnownMarkBatchUndoable(other, marked.ID)
			require.NoError(t, err)
			assert.False(t, undoable)
			assert.Empty(t, foreign.ID)
			unknown, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, "00000000-0000-4000-8000-000000000001")
			require.NoError(t, err)
			assert.False(t, undoable)
			assert.Empty(t, unknown.ID)
			require.ErrorIs(t, marks.UndoStudyKnownMarkBatch(other, marked.ID, actionAt.Add(time.Minute)), domain.ErrNotFound)
			require.ErrorIs(t, marks.UndoStudyKnownMarkBatch(owner, "not-a-uuid", actionAt.Add(time.Minute)), domain.ErrNotFound)

			require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, actionAt.Add(time.Minute)))
			restored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(now))
			require.NoError(t, err)
			entry := planEntry(t, restored, "haus")
			assert.True(t, entry.RemovedAt.IsZero(), "same-day undo clears removed_at")
			assert.Empty(t, entry.RemovedReason)
			assert.True(t, entry.Active())
			assert.Equal(t, original.Position, entry.Position, "the entry is restored in its place")
			assert.Equal(t, 1, restored.Remaining())
			discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, discards, "the Marked known row is deleted")
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.False(t, listed[0].Held, "undoing the mark lifts the hold")
			requireSameMemory(t, word.Memory, listed[0].Memory)
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, events, "Undo deletes the batch's events")
			_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			assert.False(t, undoable)
			assert.ErrorIs(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, actionAt.Add(2*time.Minute)), domain.ErrNotFound, "a second Undo finds nothing")
		}},
		{Name: "undoing a mark that replaced a Discard restores the Discard with its hold start", Run: func(t *testing.T, h Harness) {
			owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			actionAt := discard.DiscardedAt.Add(5 * time.Hour)

			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)
			batch, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			assert.True(t, undoable)
			assert.Equal(t, marked.ID, batch.ID)
			assert.Equal(t, domain.StudyKnownMarkActionMark, batch.Action)

			require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, actionAt.Add(time.Minute)))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1)
			assert.Equal(t, discard.ID, stored[0].ID, "the Discard row is restored in place")
			assert.Equal(t, domain.StudyDiscardDiscarded, stored[0].Disposition)
			assert.True(t, discard.DiscardedAt.Equal(stored[0].DiscardedAt), "the hold start is kept")
			assert.True(t, discard.DispositionAt.Equal(stored[0].DispositionAt), "the restored Discard keeps its own disposition time")
			assert.Equal(t, discard.MaterialID, stored[0].MaterialID, "saved progress material is kept")
			assert.True(t, discard.IntroducedAt.Equal(stored[0].IntroducedAt), "saved introduced time is kept")
			assert.Len(t, domain.StudyDiscardsOnly(stored), 1)
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, listed, "the Discard's removed progress stays removed")
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, events)
		}},
		{Name: "undoing an unmark re-holds the word, restores its due date, and removes today's active plan entry", Run: func(t *testing.T, h Harness) {
			owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
			now := studyReportDay
			require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
			studied := gradedStudyWord(t, h, owner, studyNoun("haus"))
			candidate := studyNoun("buch")
			readyNewWordCandidate(t, h, owner, candidate)
			markedAt := now.Add(time.Hour)
			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{studied.StudyItem, candidate}, domain.StudyKnownMarkPage, markedAt)
			require.NoError(t, err)
			require.Equal(t, 2, marked.Count)

			markedRows, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			markedAtOf := map[domain.StudyItem]time.Time{}
			for _, row := range markedRows {
				markedAtOf[row.StudyItem] = row.DispositionAt
			}
			unmarkedAt := markedAt.Add(30 * time.Hour)
			unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{studied.StudyItem, candidate}, unmarkedAt)
			require.NoError(t, err)
			require.Equal(t, 2, unmarked.Count)
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1, "the never-introduced word gains no progress")
			assert.True(t, studied.Memory.Due.Add(30*time.Hour).Equal(listed[0].Memory.Due), "unmark moved the due date later")

			plan, err := planStore.EnsureStudyDayPlan(owner, Language, unmarkedAt)
			require.NoError(t, err)
			planned := planNewWordEntries(plan)
			require.Len(t, planned, 1)
			assert.Equal(t, candidate, planned[0].Item)
			undoAt := unmarkedAt.Add(time.Minute)

			batch, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, unmarked.ID)
			require.NoError(t, err)
			assert.True(t, undoable)
			assert.Equal(t, unmarked.ID, batch.ID)
			assert.Equal(t, domain.StudyKnownMarkActionUnmark, batch.Action)
			assert.Equal(t, 2, batch.Count)
			assert.False(t, batch.RecordedAt.IsZero())

			require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, unmarked.ID, undoAt))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 2, "both words are re-held")
			byItem := map[domain.StudyItem]domain.StudyDiscard{}
			for _, row := range stored {
				byItem[row.StudyItem] = row
			}
			for _, identity := range []domain.StudyItem{studied.StudyItem, candidate} {
				row, ok := byItem[identity]
				require.True(t, ok, "the word is re-held")
				assert.Equal(t, domain.StudyDiscardMarkedKnown, row.Disposition)
				assert.True(t, markedAt.Equal(row.DiscardedAt), "held since %v, want %v", row.DiscardedAt, markedAt)
				assert.True(t, markedAtOf[identity].Equal(row.DispositionAt), "the mark keeps its own disposition time")
			}
			listed, err = h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.True(t, listed[0].Held, "undoing the unmark re-holds the studied word")
			requireSameMemory(t, studied.Memory, listed[0].Memory)
			restored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(unmarkedAt))
			require.NoError(t, err)
			removed := planEntry(t, restored, candidate.CanonicalLemma)
			assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
			assert.True(t, undoAt.Equal(removed.RemovedAt))
			assert.Equal(t, planned[0].Position, removed.Position)
			assert.Equal(t, 0, restored.Remaining(), "the active entry is removed")
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			require.Len(t, events, 2, "the unmark batch's events are deleted; the mark's remain")
			for _, event := range events {
				assert.Equal(t, marked.ID, event.BatchID)
				assert.Equal(t, domain.StudyKnownMarkActionMark, event.Action)
			}
		}},
		{Name: "a graded review after a mark makes the batch not undoable", Run: func(t *testing.T, h Harness) {
			owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			other := introducedStudyWord(t, h, owner, studyNoun("hund"))
			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)
			_, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			require.True(t, undoable)

			require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
				ProgressID: other.ID, ExpectedReps: other.Memory.Reps, Grade: domain.StudyGradeGotIt,
				ReviewedAt: studyReportDay.Add(2 * time.Hour), StudyDay: "2026-11-25", After: other.Memory,
			}))
			_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			assert.False(t, undoable, "a graded review closes the Undo window")
			require.ErrorIs(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, studyReportDay.Add(3*time.Hour)), domain.ErrStudyStale)
			stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1, "the mark stands")
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			assert.Len(t, events, 1, "a refused Undo keeps the batch's events")
		}},
		{Name: "a discard after a mark makes the batch not undoable", Run: func(t *testing.T, h Harness) {
			owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
			markedWord := introducedStudyWord(t, h, owner, studyNoun("haus"))
			other := introducedStudyWord(t, h, owner, studyNoun("hund"))
			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{markedWord.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)

			record := discardRecord(other)
			record.DiscardedAt = studyReportDay.Add(2 * time.Hour)
			_, err = discards.DiscardStudyItem(owner, record)
			require.NoError(t, err)
			_, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
			require.NoError(t, err)
			assert.False(t, undoable, "a discard closes the Undo window")
			require.ErrorIs(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, studyReportDay.Add(3*time.Hour)), domain.ErrStudyStale)
		}},
		{Name: "another mark after a batch makes only the earlier batch not undoable", Run: func(t *testing.T, h Harness) {
			owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
			firstWord := introducedStudyWord(t, h, owner, studyNoun("haus"))
			secondWord := introducedStudyWord(t, h, owner, studyNoun("buch"))
			first, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{firstWord.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, first.Count)
			second, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{secondWord.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(2*time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, second.Count)

			_, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, first.ID)
			require.NoError(t, err)
			assert.False(t, undoable, "the earlier batch is closed by the later mark")
			_, undoable, err = marks.StudyKnownMarkBatchUndoable(owner, second.ID)
			require.NoError(t, err)
			assert.True(t, undoable, "the later batch is not closed by itself")
			require.ErrorIs(t, marks.UndoStudyKnownMarkBatch(owner, first.ID, studyReportDay.Add(3*time.Hour)), domain.ErrStudyStale)
			require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, second.ID, studyReportDay.Add(3*time.Hour)))
			stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1)
			assert.Equal(t, firstWord.StudyItem, stored[0].StudyItem)
		}},
		{Name: "a mark after a discard closes the discard's Undo", Run: func(t *testing.T, h Harness) {
			owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
			discardedWord := introducedStudyWord(t, h, owner, studyNoun("haus"))
			other := introducedStudyWord(t, h, owner, studyNoun("buch"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(discardedWord))
			require.NoError(t, err)
			_, undoable, err := discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			require.True(t, undoable)

			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{other.StudyItem}, domain.StudyKnownMarkRow, studyReportDay.Add(2*time.Hour))
			require.NoError(t, err)
			require.Equal(t, 1, marked.Count)
			_, undoable, err = discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			assert.False(t, undoable, "a mark closes the discard's Undo window")
			require.ErrorIs(t, discards.UndoStudyDiscard(owner, discard.ID, studyReportDay.Add(3*time.Hour)), domain.ErrStudyStale)
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 2, "the Discard and the Mark stand")
		}},
		{Name: "an unmark event records held_since and due_shift", Run: func(t *testing.T, h Harness) {
			owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
			studied := gradedStudyWord(t, h, owner, studyNoun("haus"))
			candidate := studyNoun("buch")
			readyNewWordCandidate(t, h, owner, candidate)
			markedAt := studyReportDay.Add(time.Hour)
			marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{studied.StudyItem, candidate}, domain.StudyKnownMarkPage, markedAt)
			require.NoError(t, err)
			require.Equal(t, 2, marked.Count)

			unmarkedAt := markedAt.Add(30 * time.Hour)
			unmarked, err := marks.UnmarkStudyWords(owner, Language, []domain.StudyItem{studied.StudyItem, candidate}, unmarkedAt)
			require.NoError(t, err)
			require.Equal(t, 2, unmarked.Count)
			events, err := h.StudyKnownMarkEvents(owner, Language)
			require.NoError(t, err)
			byItem := map[domain.StudyItem]StudyKnownMarkEvent{}
			for _, event := range events {
				if event.Action != domain.StudyKnownMarkActionUnmark {
					continue
				}
				byItem[event.StudyItem] = event
				assert.Equal(t, unmarked.ID, event.BatchID, "events share the batch ID")
				assert.Equal(t, Language, event.Language)
				assert.False(t, event.ReplacedDiscard)
				assert.True(t, markedAt.Equal(event.HeldSince), "held since %v, want %v", event.HeldSince, markedAt)
				assert.True(t, unmarkedAt.Equal(event.OccurredAt), "occurred at %v, want %v", event.OccurredAt, unmarkedAt)
			}
			require.Len(t, byItem, 2)
			studiedEvent, ok := byItem[studied.StudyItem]
			require.True(t, ok)
			require.NotNil(t, studiedEvent.DueShift, "a studied word's unmark records the shift applied")
			assert.Equal(t, 30*time.Hour, *studiedEvent.DueShift)
			candidateEvent, ok := byItem[candidate]
			require.True(t, ok)
			assert.Nil(t, candidateEvent.DueShift, "a word with no progress records no shift")
		}},
	}
}

func studyKnownMarkInStudyScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, progress := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyProgress()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	actionAt := studyReportDay.Add(time.Hour)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.NotEmpty(t, batch.ID)
	assert.Equal(t, Language, batch.Language)
	assert.Equal(t, domain.StudyKnownMarkActionMark, batch.Action)
	assert.Equal(t, 1, batch.Count)
	assert.False(t, batch.RecordedAt.IsZero())

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Held, "a Marked known word is held")
	assert.Equal(t, word.StudyItem, listed[0].StudyItem)
	assert.Equal(t, word.MaterialID, listed[0].MaterialID, "the material is kept")
	assert.Equal(t, word.LearnedMeaning, listed[0].LearnedMeaning, "the Learned meaning is kept")
	assert.True(t, word.IntroducedAt.Equal(listed[0].IntroducedAt))
	requireSameMemory(t, word.Memory, listed[0].Memory)
	err = progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: actionAt, StudyDay: "2026-11-25", After: word.Memory,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "a held word is not graded")
	logs, err := progress.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1, "a mark writes no review-log row")

	stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.Equal(t, word.StudyItem, stored[0].StudyItem)
}

func studyKnownMarkPlannedNewWordScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan()
	now := studyReportDay
	require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
	for _, lemma := range []string{"haus", "buch", "tisch", "kind", "hund", "katze"} {
		readyNewWordCandidate(t, h, owner, studyNoun(lemma))
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	planned := planNewWordEntries(plan)
	require.Len(t, planned, 5)
	marked := planned[0].Item
	actionAt := now.Add(time.Hour)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{marked}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.Equal(t, 1, batch.Count)

	stored, err := planStore.GetStudyDayPlan(owner, Language, "2026-11-25")
	require.NoError(t, err)
	removed := planEntry(t, stored, marked.CanonicalLemma)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.True(t, actionAt.Equal(removed.RemovedAt))
	assert.Equal(t, planned[0].Position, removed.Position, "the removed entry keeps its position")
	assert.Equal(t, len(planned)-1, stored.Remaining())
	assert.Len(t, planNewWordEntries(stored), len(planned), "nothing replaces the entry")

	fixed, err := planStore.EnsureStudyDayPlan(owner, Language, actionAt.Add(time.Minute))
	require.NoError(t, err)
	require.Len(t, planNewWordEntries(fixed), len(planned), "a held plan adds no replacement")
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, planEntry(t, fixed, marked.CanonicalLemma).RemovedReason)

	nextPlan, err := planStore.EnsureStudyDayPlan(owner, Language, now.Add(24*time.Hour))
	require.NoError(t, err)
	for _, item := range nextPlan.Items {
		assert.NotEqual(t, marked, item.Item, "a Marked known word is never planned again")
	}
	discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	for _, offered := range domain.WithoutStudyProgress(stream.Ordered(nil), nil, domain.StudyUnofferedIdentities(nil, discards)) {
		assert.NotEqual(t, marked, offered.StudyItem, "a Marked known word is never offered")
	}
}

func studyKnownMarkTwiceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	actionAt := studyReportDay.Add(time.Hour)

	first, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.Equal(t, 1, first.Count)
	stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)

	second, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt.Add(time.Minute))
	require.NoError(t, err)
	assert.Zero(t, second.Count)
	assert.Empty(t, second.Items)
	assert.Zero(t, second.SkippedDiscarded)
	again, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, again, 1)
	assert.Equal(t, stored[0].ID, again[0].ID)
	assert.True(t, stored[0].DiscardedAt.Equal(again[0].DiscardedAt))
	assert.True(t, stored[0].DispositionAt.Equal(again[0].DispositionAt))
}

func studyKnownMarkOwnerAndLanguageScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, other, marks, discards := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	actionAt := studyReportDay.Add(time.Hour)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.Equal(t, 1, batch.Count)

	mine, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, mine, 1)
	assert.Equal(t, owner, mine[0].OwnerID)
	theirs, err := discards.ListStudyDiscards(other, Language)
	require.NoError(t, err)
	assert.Empty(t, theirs, "another learner is unaffected")
	theirProgress, err := h.StudyProgress().ListStudyProgress(other, Language)
	require.NoError(t, err)
	assert.Empty(t, theirProgress)
	elsewhere, err := discards.ListStudyDiscards(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, elsewhere, "marks are scoped to their study language")

	otherBatch, err := marks.MarkStudyWordsKnown(other, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 1, otherBatch.Count)
	theirs, err = discards.ListStudyDiscards(other, Language)
	require.NoError(t, err)
	require.Len(t, theirs, 1)
	assert.Equal(t, other, theirs[0].OwnerID)
}

func studyKnownMarkReplacesDiscardScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	actionAt := discard.DiscardedAt.Add(5 * time.Hour)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.Equal(t, 1, batch.Count)
	assert.Equal(t, []domain.StudyItem{word.StudyItem}, batch.Items)
	assert.Zero(t, batch.SkippedDiscarded, "a single Discarded word is replaced, not skipped")

	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, discard.ID, stored[0].ID, "the Discard row is replaced in place")
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.True(t, discard.DiscardedAt.Equal(stored[0].DiscardedAt), "the hold starts at the Discard")
	assert.False(t, stored[0].DispositionAt.Before(discard.DispositionAt), "the row takes its new disposition after the Discard's")
	assert.Equal(t, word.StudyItem, stored[0].StudyItem)
	assert.True(t, discard.RemovedProgress())
	assert.Equal(t, discard.MaterialID, stored[0].MaterialID, "the saved progress material stays")
	assert.True(t, discard.IntroducedAt.Equal(stored[0].IntroducedAt), "the saved progress time stays")
	assert.Empty(t, domain.StudyDiscardsOnly(stored), "the replaced Discard is not in a Discarded list or count")

	idiomBatch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{domain.IdiomItem(Language, "ins gras beissen")}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	assert.Zero(t, idiomBatch.Count, "an Idiom cannot be marked")
	afterIdiom, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Len(t, afterIdiom, 1, "an Idiom adds no row")
}

func studyKnownMarkBatchSkipsDiscardScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	discardedWord := introducedStudyWord(t, h, owner, studyNoun("haus"))
	eligible := introducedStudyWord(t, h, owner, studyNoun("buch"))
	discard, err := discards.DiscardStudyItem(owner, discardRecord(discardedWord))
	require.NoError(t, err)

	batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{discardedWord.StudyItem, eligible.StudyItem}, domain.StudyKnownMarkPage, discard.DiscardedAt.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, batch.Count, "only the eligible word is marked")
	assert.Equal(t, []domain.StudyItem{eligible.StudyItem}, batch.Items)
	assert.Equal(t, 1, batch.SkippedDiscarded, "the posted Discarded word is counted as skipped")

	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 2)
	byItem := map[domain.StudyItem]domain.StudyDiscard{}
	for _, row := range stored {
		byItem[row.StudyItem] = row
	}
	kept := byItem[discardedWord.StudyItem]
	assert.Equal(t, discard.ID, kept.ID)
	assert.Equal(t, domain.StudyDiscardDiscarded, kept.Disposition, "a Discarded word in a batch stays Discarded")
	assert.True(t, discard.DiscardedAt.Equal(kept.DiscardedAt))
	assert.True(t, discard.DispositionAt.Equal(kept.DispositionAt))
	assert.Equal(t, discard.MaterialID, kept.MaterialID)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, byItem[eligible.StudyItem].Disposition)
}

func studyKnownMarkCardIntroductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, planStore, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDayPlan(), h.StudyDiscards()
	now := studyReportDay
	require.NoError(t, h.StudyLanguageSettings().SetStudyNewWordsPerDay(owner, Language, 5, now))
	word := studyNoun("haus")
	readyNewWordCandidate(t, h, owner, word)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	original := plan.Items[0]
	card, err := planStore.PresentStudyDayPlanNewWord(owner, plan.ID, original.ID, now.Add(time.Minute))
	require.NoError(t, err)
	progress := card.Progress
	require.Equal(t, int64(0), progress.Memory.Reps, "an introduction is never-graded progress")

	markedAt := now.Add(time.Hour)
	marked, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: progress.ID, MaterialID: progress.MaterialID, ExpectedReps: progress.Memory.Reps, MarkedAt: markedAt,
	})
	require.NoError(t, err)
	assert.NotEmpty(t, marked.ID)
	assert.Equal(t, domain.StudyKnownMarkActionMark, marked.Action)
	assert.Equal(t, 1, marked.Count)
	assert.Equal(t, Language, marked.Language)
	assert.Equal(t, []domain.StudyItem{word}, marked.Items)
	assert.False(t, marked.RecordedAt.IsZero())

	listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed, "the introduction's never-graded progress is removed")
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.Equal(t, word, stored[0].StudyItem)
	assert.Equal(t, progress.MaterialID, stored[0].MaterialID, "the removed progress's material is saved for Undo")
	assert.True(t, progress.IntroducedAt.Equal(stored[0].IntroducedAt), "the introduced time is saved for Undo")
	assert.True(t, markedAt.Equal(stored[0].DiscardedAt))
	assert.False(t, stored[0].DispositionAt.IsZero(), "the row records when it took its disposition")
	removed := planEntry(t, mustStudyDayPlan(t, planStore, owner, now), "haus")
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, removed.RemovedReason)
	assert.True(t, markedAt.Equal(removed.RemovedAt))
	assert.Equal(t, original.Position, removed.Position)
	events, err := h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, marked.ID, events[0].BatchID)
	assert.Equal(t, word, events[0].StudyItem)
	assert.Equal(t, domain.StudyKnownMarkActionMark, events[0].Action)

	batch, undoable, err := marks.StudyKnownMarkBatchUndoable(owner, marked.ID)
	require.NoError(t, err)
	assert.True(t, undoable)
	assert.Equal(t, []domain.StudyItem{word}, batch.Items)
	require.NoError(t, marks.UndoStudyKnownMarkBatch(owner, marked.ID, markedAt.Add(time.Minute)))

	listed, err = h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1, "Undo restores the removed introduction progress")
	assert.Equal(t, progress.StudyItem, listed[0].StudyItem)
	assert.Equal(t, progress.MaterialID, listed[0].MaterialID)
	assert.Equal(t, progress.LearnedMeaning, listed[0].LearnedMeaning)
	assert.True(t, progress.IntroducedAt.Equal(listed[0].IntroducedAt), "introduced %v, want %v", listed[0].IntroducedAt, progress.IntroducedAt)
	assert.Equal(t, domain.StudyStateNew, listed[0].Memory.State)
	assert.Equal(t, int64(0), listed[0].Memory.Reps)
	assert.False(t, listed[0].Held)
	stored, err = discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stored, "Undo deletes the Marked known row")
	restored := planEntry(t, mustStudyDayPlan(t, planStore, owner, now), "haus")
	assert.True(t, restored.RemovedAt.IsZero(), "same-day Undo clears removed_at")
	assert.Empty(t, restored.RemovedReason)
	assert.True(t, restored.Active())
	assert.Equal(t, original.Position, restored.Position, "the entry is restored in its place")
	events, err = h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "Undo deletes the batch's events")
}

func studyKnownMarkCardRefreshedMaterialScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
	progressStore, discards, corrections := h.StudyProgress(), h.StudyDiscards(), h.StudyCorrections()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	shownMaterial := word.MaterialID
	ref := newWordCandidateRef(t, h, owner, word.StudyItem)
	refresh, created, err := corrections.ReserveStudyRefresh(owner, word.StudyItem, shownMaterial, ref)
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = ref.BookID, ref.AnalysisRunID, ref.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
	content.TargetWord, content.Gloss = word.CanonicalLemma, "a home"
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, refresh, content))
	require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, studyReportDay))
	listed, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	var moved domain.StudyProgress
	for _, item := range listed {
		if item.ID == word.ID {
			moved = item
		}
	}
	require.NotEqual(t, shownMaterial, moved.MaterialID, "the word moved onto refreshed material before the mark")
	require.False(t, moved.Corrected(), "a refresh is not a correction")

	markedAt := studyReportDay.Add(time.Hour)
	batch, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language: Language, ProgressID: word.ID, MaterialID: shownMaterial,
		ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.NoError(t, err, "a mark naming refreshed material of the same word is saved")
	assert.NotEmpty(t, batch.ID)
	assert.Equal(t, domain.StudyKnownMarkActionMark, batch.Action)
	assert.Equal(t, 1, batch.Count)
	assert.Equal(t, []domain.StudyItem{word.StudyItem}, batch.Items)

	listed, err = progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Held, "the marked word is held")
	assert.Equal(t, moved.MaterialID, listed[0].MaterialID, "the refreshed material stays")
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	assert.Equal(t, word.StudyItem, stored[0].StudyItem)
}

func studyKnownMarkCardStaleMaterialScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks := h.Seeds().Owner(), h.StudyKnownMarks()
	corrections := h.StudyCorrections()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	other := introducedStudyWord(t, h, owner, studyNoun("buch"))
	superseded := introducedStudyWord(t, h, owner, studyNoun("tisch"))
	corrected := introducedStudyWord(t, h, owner, studyNoun("kind"))
	markedAt := studyReportDay.Add(time.Hour)

	_, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language: Language, ProgressID: word.ID, MaterialID: other.MaterialID,
		ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "another word's material is stale")
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language: Language, ProgressID: word.ID, MaterialID: "00000000-0000-4000-8000-0000000000aa",
		ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "an unknown material is stale")

	require.NoError(t, corrections.SupersedeStudyMaterial(owner, superseded.MaterialID))
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language: Language, ProgressID: superseded.ID, MaterialID: superseded.MaterialID,
		ExpectedReps: superseded.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "material superseded by a report or correction is stale")

	require.NoError(t, corrections.SupersedeStudyMaterial(owner, corrected.MaterialID))
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, corrected.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, markedAt))
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language: Language, ProgressID: corrected.ID, MaterialID: corrected.MaterialID,
		ExpectedReps: corrected.Memory.Reps, MarkedAt: markedAt.Add(time.Minute),
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "material a correction replaced is stale")

	stored, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stored, "a refused mark writes nothing")
	listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Len(t, listed, 4, "refused cards keep their progress")
}

func studyKnownMarkCardRefusalsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	word := introducedStudyWord(t, h, owner, studyNoun("haus"))
	idiom := introducedStudyWord(t, h, owner, domain.IdiomItem(Language, "ins gras beissen"))
	markedAt := studyReportDay.Add(time.Hour)

	_, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps + 1, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "a card answered since it was shown is stale")
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: word.ID, MaterialID: "another-material", ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "an unknown material is stale")
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: "not-a-uuid", MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: "00000000-0000-4000-8000-000000000001", MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrNotFound, "an unknown card is not found")
	_, err = marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: idiom.ID, MaterialID: idiom.MaterialID, ExpectedReps: idiom.Memory.Reps, MarkedAt: markedAt,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "an Idiom card offers no mark")
	stored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stored, "a refused card writes nothing")
	listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Len(t, listed, 2, "refused cards keep their progress")

	marked, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markedAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)
	stored, err = discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	heldID := stored[0].ID
	held, err := marks.MarkStudyCardKnown(owner, domain.StudyKnownMarkRecord{
		Language:   Language,
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, MarkedAt: markedAt.Add(time.Minute),
	})
	require.NoError(t, err)
	assert.Empty(t, held.ID, "a held card is ignored")
	assert.Zero(t, held.Count)
	stored, err = discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, heldID, stored[0].ID, "the held row stands")
	events, err := h.StudyKnownMarkEvents(owner, Language)
	require.NoError(t, err)
	require.Len(t, events, 1, "a skipped card writes no event")
}

func mustStudyDayPlan(t *testing.T, store StudyDayPlanStore, owner string, now time.Time) domain.StudyDayPlan {
	t.Helper()
	plan, err := store.GetStudyDayPlan(owner, Language, domain.StudyDay(now))
	require.NoError(t, err)
	return plan
}

// studyKnownMarkDiscardReplacesMarkScenario pins ADR 0206 §6: discarding a
// Marked known word replaces its mark in place, the word staying held from
// when its hold began with its progress untouched, and the Discard's Undo
// turns the row back to Marked known with the mark's own times.
//
//nolint:gocognit // one scenario exercises Discard replacing a mark and its Undo for fresh and graded words.
func studyKnownMarkDiscardReplacesMarkScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, marks, discards := h.Seeds().Owner(), h.StudyKnownMarks(), h.StudyDiscards()
	fresh := introducedStudyWord(t, h, owner, studyNoun("haus"))
	graded := gradedStudyWord(t, h, owner, studyNoun("buch"))
	markedAt := studyReportDay.Add(time.Hour)
	for _, word := range []domain.StudyProgress{fresh, graded} {
		batch, err := marks.MarkStudyWordsKnown(owner, Language, []domain.StudyItem{word.StudyItem}, domain.StudyKnownMarkRow, markedAt)
		require.NoError(t, err)
		require.Equal(t, 1, batch.Count)
	}
	before, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, before, 2)
	beforeByID := map[string]domain.StudyDiscard{}
	for _, row := range before {
		beforeByID[row.ID] = row
	}
	progressBefore, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progressBefore, 2)

	for _, word := range []domain.StudyProgress{fresh, graded} {
		record := discardRecord(word)
		record.DiscardedAt = markedAt.Add(time.Hour)
		discard, err := discards.DiscardStudyItem(owner, record)
		require.NoError(t, err)
		prior, ok := beforeByID[discard.ID]
		require.True(t, ok, "the Marked known row is replaced in place, not a new row")
		assert.Equal(t, word.StudyItem, discard.StudyItem)
		assert.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition, "the Discard replaces the mark")
		assert.True(t, prior.DiscardedAt.Equal(discard.DiscardedAt), "the word stays held from when its hold began")

		repeat, err := discards.DiscardStudyItem(owner, record)
		require.NoError(t, err)
		assert.Equal(t, discard.ID, repeat.ID, "a repeat Discard is the Discard that stands")
		assert.Equal(t, domain.StudyDiscardDiscarded, repeat.Disposition)
	}
	after, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, after, 2)
	for _, row := range after {
		assert.Equal(t, domain.StudyDiscardDiscarded, row.Disposition)
	}
	progressAfter, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progressAfter, 2, "replacing a mark keeps the word's progress as the mark left it")
	for _, want := range progressBefore {
		var got domain.StudyProgress
		for _, candidate := range progressAfter {
			if candidate.ID == want.ID {
				got = candidate
			}
		}
		require.NotEmpty(t, got.ID, "progress %s stays", want.ID)
		assert.True(t, got.Held)
		requireSameMemory(t, want.Memory, got.Memory)
	}

	// The last Discard is still undoable, and its Undo turns the row back to
	// Marked known with the mark's own times.
	last := beforeByID[after[0].ID]
	for _, row := range after {
		if row.StudyItem == graded.StudyItem {
			last = beforeByID[row.ID]
		}
	}
	_, undoable, err := discards.StudyDiscardUndoable(owner, last.ID)
	require.NoError(t, err)
	require.True(t, undoable)
	require.NoError(t, discards.UndoStudyDiscard(owner, last.ID, markedAt.Add(2*time.Hour)))
	restored, err := discards.ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, restored, 2)
	for _, row := range restored {
		if row.ID != last.ID {
			continue
		}
		assert.Equal(t, domain.StudyDiscardMarkedKnown, row.Disposition, "the Discard's Undo turns it back to Marked known")
		assert.True(t, last.DiscardedAt.Equal(row.DiscardedAt))
		assert.True(t, last.DispositionAt.Equal(row.DispositionAt), "the mark keeps its own disposition time")
	}
}
