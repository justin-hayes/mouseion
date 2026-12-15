package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyDiscardStore is the Study discard surface under test (ADR 0146). A
// discard is keyed by the item's identity like Study progress and is never
// offered by Study again.
//
// DiscardStudyItem takes the word's lock as a grade does: a card answered or
// replaced since it was shown is domain.ErrStudyStale. A word with no graded
// review has its Study progress removed and the discard keeps the material and
// time it was introduced with; a repeat of that discard returns it. A word with
// graded reviews keeps its progress. A word that is not the learner's is
// domain.ErrNotFound. ListStudyDiscards is the language's discards, oldest
// first, for the learner alone.
//
// UndoStudyDiscard deletes the discard and puts a word whose never-graded
// progress it removed back into its batch, new and introduced as it was; it is
// domain.ErrStudyStale once another Study action of the learner in the language
// followed the discard, and a discard that is missing or foreign is
// domain.ErrNotFound. StudyDiscardUndoable returns the discard and whether Undo
// is still offered. RestoreStudyDiscard deletes the discard: an item that kept
// its Study progress has its due time moved later by the time it was discarded,
// and a discard that is missing, foreign or restored is domain.ErrNotFound.
//
// DiscardStudyPrimerCard is the same answer by vocabulary identity from a Primer
// card (ADR 0178 §5): priming writes no Study progress, so the discard removes
// none, Undo only lifts it, and the card returns to its batch. A card that is
// not the learner's or is not in the language is domain.ErrNotFound, and a
// completed card is domain.ErrStudyStale. A repeat returns the same discard.
type StudyDiscardStore interface {
	DiscardStudyItem(owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error)
	DiscardStudyPrimerCard(owner, language, cardID string, now time.Time) (domain.StudyDiscard, error)
	ListStudyDiscards(owner, language string) ([]domain.StudyDiscard, error)
	UndoStudyDiscard(owner, id string, now time.Time) error
	StudyDiscardUndoable(owner, id string) (domain.StudyDiscard, bool, error)
	RestoreStudyDiscard(owner, id string, now time.Time) error
}

func discardRecord(word domain.StudyProgress) domain.StudyDiscardRecord {
	return domain.StudyDiscardRecord{ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: studyReportDay.Add(time.Hour)}
}

func studyDiscardScenarios() []Scenario {
	return []Scenario{
		{Name: "discarding a word with no graded review removes its Study progress and keeps what Undo needs", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			kept := gradedStudyWord(t, h, owner, studyNoun("baum"))

			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			assert.NotEmpty(t, discard.ID)
			assert.Equal(t, word.StudyItem, discard.StudyItem)
			assert.True(t, discard.RemovedProgress())
			assert.Equal(t, word.MaterialID, discard.MaterialID)
			assert.True(t, word.IntroducedAt.Equal(discard.IntroducedAt), "introduced %v, want %v", discard.IntroducedAt, word.IntroducedAt)
			assert.True(t, studyReportDay.Add(time.Hour).Equal(discard.DiscardedAt))

			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1, "the discarded word is no longer in study")
			assert.Equal(t, kept.ID, listed[0].ID)
			ledger, err := h.StudyProgress().StudyBatchLedger(owner, Language, "2026-11-25")
			require.NoError(t, err)
			assert.Equal(t, 2, ledger.Taken, "discarding takes no batch from the day's cap and gives none back")

			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1)
			assert.Equal(t, discard.ID, stored[0].ID)
		}},
		{Name: "discarding a Primer card takes its word out of priming by identity and Undo lifts it", Run: func(t *testing.T, h Harness) {
			owner, store, discards, progress := h.Seeds().Owner(), h.Study(), h.StudyDiscards(), h.StudyProgress()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			hausMaterial, hundMaterial := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			now := studyReportDay
			session, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
				{StudyItem: haus, MaterialID: hausMaterial}, {StudyItem: hund, MaterialID: hundMaterial},
			})
			require.NoError(t, err)
			cards, err := progress.StudyPrimerSessionCards(owner, Language, session.ID)
			require.NoError(t, err)
			require.Len(t, cards, 2)

			discard, err := discards.DiscardStudyPrimerCard(owner, Language, cards[0].ID, now.Add(time.Minute))
			require.NoError(t, err)
			assert.Equal(t, haus, discard.StudyItem)
			assert.False(t, discard.RemovedProgress(), "priming writes no Study progress to remove")
			again, err := discards.DiscardStudyPrimerCard(owner, Language, cards[0].ID, now.Add(2*time.Minute))
			require.NoError(t, err)
			assert.Equal(t, discard.ID, again.ID, "a repeat is the same discard")

			_, undoable, err := discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			assert.True(t, undoable)
			require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored, "Undo lifts the discard, so the card returns to its session")
			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, listed, "priming creates no Study progress")

			_, err = discards.DiscardStudyPrimerCard(h.Seeds().OtherOwner(), Language, cards[1].ID, now)
			require.ErrorIs(t, err, domain.ErrNotFound, "another learner's card is not found")
			_, err = discards.DiscardStudyPrimerCard(owner, "it", cards[1].ID, now)
			require.ErrorIs(t, err, domain.ErrNotFound, "a card of another language is not found")
			_, err = discards.DiscardStudyPrimerCard(owner, Language, "00000000-0000-4000-8000-000000000001", now)
			require.ErrorIs(t, err, domain.ErrNotFound)
			_, err = discards.DiscardStudyPrimerCard(owner, Language, "not-a-uuid", now)
			require.ErrorIs(t, err, domain.ErrNotFound)

			require.NoError(t, progress.AnswerStudyPrimerCard(owner, Language, cards[1].ID, domain.StudyGradeGotIt, now.Add(3*time.Minute)))
			_, err = discards.DiscardStudyPrimerCard(owner, Language, cards[1].ID, now.Add(4*time.Minute))
			require.ErrorIs(t, err, domain.ErrStudyStale, "a completed card is not discarded")
		}},
		{Name: "discarding a word with graded reviews keeps its Study progress", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))

			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			assert.False(t, discard.RemovedProgress())
			assert.Equal(t, word.StudyItem, discard.StudyItem)

			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			requireSameMemory(t, word.Memory, listed[0].Memory)
			assert.Equal(t, word.MaterialID, listed[0].MaterialID)
			assert.Equal(t, word.LearnedMeaning, listed[0].LearnedMeaning, "the Learned meaning is kept")
			logs, err := h.StudyProgress().ListStudyReviewLog(owner, word.ID)
			require.NoError(t, err)
			assert.Len(t, logs, 1, "a discard writes no review-log row")
		}},
		{Name: "a discarded word in study is held: no grade, and Undo or Restore resume it", Run: func(t *testing.T, h Harness) {
			owner, discards, progress := h.Seeds().Owner(), h.StudyDiscards(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.True(t, listed[0].Held, "a discarded word is held")
			err = progress.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: word.Memory})
			require.ErrorIs(t, err, domain.ErrStudyStale, "a held word is not graded")

			// Undo just lifts the hold: the word keeps its progress and due time.
			require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt))
			listed, err = progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.False(t, listed[0].Held)
			requireSameMemory(t, word.Memory, listed[0].Memory)

			// Restore after a longer hold moves the due time later by that time.
			discard, err = discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			require.NoError(t, discards.RestoreStudyDiscard(owner, discard.ID, discard.DiscardedAt.Add(30*time.Hour)))
			listed, err = progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.False(t, listed[0].Held)
			assert.True(t, word.Memory.Due.Add(30*time.Hour).Equal(listed[0].Memory.Due), "due %v, want %v", listed[0].Memory.Due, word.Memory.Due.Add(30*time.Hour))
		}},
		{Name: "a discarded word is never introduced again, and another part of speech still is", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			verb := domain.StudyItem{Language: Language, CanonicalLemma: "haus", UPOS: "VERB"}
			verbMaterial := readyStudyWord(t, h.Study(), owner, verb)
			_, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			_, err = h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", studyReportDay, 3, []domain.StudyBatchItem{{StudyItem: word.StudyItem, MaterialID: word.MaterialID}})
			require.ErrorIs(t, err, domain.ErrNotFound, "a discarded word is not introduced")
			introduced, err := h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", studyReportDay, 3, []domain.StudyBatchItem{{StudyItem: verb, MaterialID: verbMaterial}})
			require.NoError(t, err)
			require.Len(t, introduced, 1)
			assert.Equal(t, verb, introduced[0].StudyItem)
		}},
		{Name: "a discard of a card answered or replaced since it was shown is stale", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))

			stale := discardRecord(word)
			stale.ExpectedReps = 3
			_, err := discards.DiscardStudyItem(owner, stale)
			require.ErrorIs(t, err, domain.ErrStudyStale)
			stale = discardRecord(word)
			stale.MaterialID = "00000000-0000-4000-8000-000000000001"
			_, err = discards.DiscardStudyItem(owner, stale)
			require.ErrorIs(t, err, domain.ErrStudyStale)

			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored)
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, listed, 1, "a stale discard changes nothing")
		}},
		{Name: "a discard of a word a correction withdrew is stale", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			require.NoError(t, h.StudyCorrections().SetStudyWordWithdrawn(owner, word.ID, true, studyReportDay))

			_, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.ErrorIs(t, err, domain.ErrStudyStale, "a withdrawn word is not a card to discard")
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored)
		}},
		{Name: "discarding the same card twice is one discard", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))

			first, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			again, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			assert.Equal(t, first.ID, again.ID)
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stored, 1)
		}},
		{Name: "discards belong to their learner and study language", Run: func(t *testing.T, h Harness) {
			owner, other, discards := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))

			_, err := discards.DiscardStudyItem(other, discardRecord(word))
			require.ErrorIs(t, err, domain.ErrNotFound, "another learner's word is not found")
			_, err = discards.DiscardStudyItem(owner, domain.StudyDiscardRecord{ProgressID: "not-a-uuid"})
			require.ErrorIs(t, err, domain.ErrNotFound)
			_, err = discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			mine, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Len(t, mine, 1)
			theirs, err := discards.ListStudyDiscards(other, Language)
			require.NoError(t, err)
			assert.Empty(t, theirs)
			elsewhere, err := discards.ListStudyDiscards(owner, "it")
			require.NoError(t, err)
			assert.Empty(t, elsewhere)
		}},
		{Name: "a correction toward a discarded identity is still offered nowhere", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			bookID := seedReviewBook(t, h)
			pfad := studyNoun("pfad")
			word := introducedStudyWord(t, h, owner, pfad)
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			before, err := h.StudyCorrections().ListStudyOccurrences(owner, pfad)
			require.NoError(t, err)
			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			after, err := h.StudyCorrections().ListStudyOccurrences(owner, pfad)
			require.NoError(t, err)
			assert.Len(t, after, len(before)+1, "the correction moves a weg occurrence onto the discarded identity")

			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, stored, 1)
			assert.Equal(t, discard.ID, stored[0].ID)
			stream, err := h.Study().GetStudyStream(owner, Language)
			require.NoError(t, err)
			for _, offered := range domain.WithoutStudyProgress(stream.Ordered(nil), nil, domain.StudyUnofferedIdentities(nil, stored)) {
				assert.NotEqual(t, pfad, offered.StudyItem, "the corrected occurrence is Discarded, so it is not offered")
			}
		}},
		{Name: "the language's discards list oldest first", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			older := introducedStudyWord(t, h, owner, studyNoun("haus"))
			newer := introducedStudyWord(t, h, owner, studyNoun("baum"))
			first, err := discards.DiscardStudyItem(owner, discardRecord(older))
			require.NoError(t, err)
			newerRecord := discardRecord(newer)
			newerRecord.DiscardedAt = first.DiscardedAt.Add(time.Hour)
			second, err := discards.DiscardStudyItem(owner, newerRecord)
			require.NoError(t, err)

			listed, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 2)
			assert.Equal(t, first.ID, listed[0].ID)
			assert.Equal(t, second.ID, listed[1].ID)
		}},
		{Name: "Undo of a discard puts a new word back into its batch as it was introduced", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)
			_, undoable, err := discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			assert.True(t, undoable)

			require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored, "the discard is gone")
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1, "the word is back in study")
			assert.Equal(t, word.StudyItem, listed[0].StudyItem)
			assert.Equal(t, word.MaterialID, listed[0].MaterialID)
			assert.True(t, word.IntroducedAt.Equal(listed[0].IntroducedAt), "introduced %v, want %v", listed[0].IntroducedAt, word.IntroducedAt)
			requireSameMemory(t, word.Memory, listed[0].Memory)
			ledger, err := h.StudyProgress().StudyBatchLedger(owner, Language, "2026-11-25")
			require.NoError(t, err)
			assert.Equal(t, 1, ledger.Taken, "Undo takes no batch from the day's cap")

			require.ErrorIs(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt), domain.ErrNotFound, "a second Undo finds nothing")
			require.ErrorIs(t, discards.UndoStudyDiscard(h.Seeds().OtherOwner(), discard.ID, discard.DiscardedAt), domain.ErrNotFound)
			_, undoable, err = discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			assert.False(t, undoable)
		}},
		{Name: "Undo of a discard that kept the word's progress only lifts the discard", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored)
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			requireSameMemory(t, word.Memory, listed[0].Memory)
		}},
		{Name: "Undo of a discard is refused once another Study action followed it", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			first := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(first))
			require.NoError(t, err)
			other := introducedStudyWord(t, h, owner, studyNoun("hund"))
			grade := domain.StudyGradeRecord{ProgressID: other.ID, ExpectedReps: other.Memory.Reps, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay.Add(2 * time.Hour), StudyDay: "2026-11-25", After: other.Memory}
			require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, grade))
			require.ErrorIs(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt), domain.ErrStudyStale, "another word was taken and graded since")
			_, undoable, err := discards.StudyDiscardUndoable(owner, discard.ID)
			require.NoError(t, err)
			assert.False(t, undoable)
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stored, 1, "the discard stands")

			later := introducedStudyWord(t, h, owner, studyNoun("katze"))
			second, err := discards.DiscardStudyItem(owner, discardRecord(later))
			require.NoError(t, err)
			_, err = discards.DiscardStudyItem(owner, discardRecord(other))
			require.NoError(t, err)
			require.ErrorIs(t, discards.UndoStudyDiscard(owner, second.ID, second.DiscardedAt), domain.ErrStudyStale, "another discard followed")
		}},
		{Name: "restoring a discard of a word never graded makes it a candidate for a batch again", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			require.NoError(t, discards.RestoreStudyDiscard(owner, discard.ID, studyReportDay.Add(2*time.Hour)))
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, stored)
			introduced, err := h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", studyReportDay, 3, []domain.StudyBatchItem{{StudyItem: word.StudyItem, MaterialID: word.MaterialID}})
			require.NoError(t, err)
			require.Len(t, introduced, 1, "the restored word is introduced again")
			assert.Equal(t, word.StudyItem, introduced[0].StudyItem)
			require.ErrorIs(t, discards.RestoreStudyDiscard(owner, discard.ID, studyReportDay), domain.ErrNotFound, "a second restore finds nothing")
		}},
		{Name: "restoring a discard of a word in study moves its due time later by the time it was discarded", Run: func(t *testing.T, h Harness) {
			owner, discards := h.Seeds().Owner(), h.StudyDiscards()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			require.NoError(t, discards.RestoreStudyDiscard(owner, discard.ID, discard.DiscardedAt.Add(5*time.Hour)))
			listed, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			want := word.Memory
			want.Due = word.Memory.Due.Add(5 * time.Hour)
			requireSameMemory(t, want, listed[0].Memory)
		}},
		{Name: "another learner cannot restore a discard, and an unknown discard is not found", Run: func(t *testing.T, h Harness) {
			owner, other, discards := h.Seeds().Owner(), h.Seeds().OtherOwner(), h.StudyDiscards()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(word))
			require.NoError(t, err)

			require.ErrorIs(t, discards.RestoreStudyDiscard(other, discard.ID, studyReportDay), domain.ErrNotFound)
			require.ErrorIs(t, discards.RestoreStudyDiscard(owner, "not-a-uuid", studyReportDay), domain.ErrNotFound)
			require.ErrorIs(t, discards.RestoreStudyDiscard(owner, "00000000-0000-4000-8000-000000000001", studyReportDay), domain.ErrNotFound)
			stored, err := discards.ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stored, 1)
		}},
		{Name: "an Idiom is discarded by its headword, apart from a word spelled like it", Run: func(t *testing.T, h Harness) {
			owner, discards, progress := h.Seeds().Owner(), h.StudyDiscards(), h.StudyProgress()
			idiom := introducedStudyWord(t, h, owner, domain.IdiomItem(Language, "haus"))
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))

			discard, err := discards.DiscardStudyItem(owner, discardRecord(idiom))
			require.NoError(t, err)
			assert.True(t, discard.IsIdiom())
			assert.Equal(t, idiom.StudyItem, discard.StudyItem)
			assert.True(t, discard.RemovedProgress(), "an Idiom never graded leaves its batch")
			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, word.ID, listed[0].ID, "the word of the same spelling stays in study")
			assert.False(t, listed[0].Held, "discarding an Idiom does not hold a word")

			// Undo puts the Idiom back into its batch beside the word.
			require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, discard.DiscardedAt))
			listed, err = progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 2)
			idiom = listed[0]
			if !idiom.IsIdiom() {
				idiom = listed[1]
			}
			require.True(t, idiom.IsIdiom())
			assert.False(t, idiom.Held)
		}},
		{Name: "a discarded Idiom in study is held and Restore moves its due time later", Run: func(t *testing.T, h Harness) {
			owner, discards, progress := h.Seeds().Owner(), h.StudyDiscards(), h.StudyProgress()
			idiom := gradedStudyWord(t, h, owner, domain.IdiomItem(Language, "haus"))
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			discard, err := discards.DiscardStudyItem(owner, discardRecord(idiom))
			require.NoError(t, err)
			assert.False(t, discard.RemovedProgress())

			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 2)
			for _, item := range listed {
				assert.Equal(t, item.ID == idiom.ID, item.Held, "only the Idiom is held")
			}
			_, err = progress.TakeStudyBatch(owner, Language, "2026-11-25", studyReportDay, 3, []domain.StudyBatchItem{{StudyItem: idiom.StudyItem, MaterialID: idiom.MaterialID}})
			require.ErrorIs(t, err, domain.ErrNotFound, "a discarded Idiom is not introduced")

			require.NoError(t, discards.RestoreStudyDiscard(owner, discard.ID, discard.DiscardedAt.Add(30*time.Hour)))
			listed, err = progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 2)
			for _, item := range listed {
				assert.False(t, item.Held)
				want := word.Memory.Due
				if item.ID == idiom.ID {
					want = idiom.Memory.Due.Add(30 * time.Hour)
				}
				assert.True(t, want.Equal(item.Memory.Due), "due %v, want %v", item.Memory.Due, want)
			}
		}},
	}
}
