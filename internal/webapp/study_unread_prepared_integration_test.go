//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// materialSuperseded reports whether the material record is kept but no longer
// current, as SupersedeStudyMaterial leaves it for the review log.
func (s *studyHarness) materialSuperseded(materialID string) bool {
	s.t.Helper()
	var superseded bool
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT superseded_at IS NOT NULL FROM study_material WHERE owner_id=$1 AND id=$2`,
		s.owner.ID, materialID).Scan(&superseded))
	return superseded
}

// A word prepared from a Book's Read text keeps its material. Once that
// sentence leaves Read text, the material is superseded and prepared again from
// Read text; meanwhile the batch offers the other ready words and Today says
// the word is being prepared (spec #3261, #3349).
func TestStudyReplacesMaterialPreparedOutsideReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.seedBook("library", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	before := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, before["haus"].State)
	assert.Equal(t, int64(0), before["haus"].SentenceOrdinal, "the Book's Read text may supply any passing sentence")

	// The sentence is Read text, so a plan replaces nothing.
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	assert.Equal(t, before["haus"].ID, s.materialByLemma()["haus"].ID,
		"a sentence in Read text is allowed")

	// The position moves and replaces the Book's Read text: the prepared
	// sentence is now outside it.
	s.seedCurrentReadingPosition(t, reading, 0)

	// Before a plan runs, the batch must not offer the sentence from outside
	// Read text.
	assert.Equal(t, []string{"buch"}, s.nextBatch(t),
		"a ready material outside Read text is not offered, and other ready words fill the batch")

	testutil.Eventually(t, 60*time.Second, "material to settle with haus waiting", s.unreadWaitingSettled)

	after := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialPending, after["haus"].State, "the unread-only word waits")
	assert.NotEqual(t, before["haus"].ID, after["haus"].ID, "the old material was superseded and prepared again")
	assert.True(t, s.materialSuperseded(before["haus"].ID), "the superseded record is kept for the review log")
	assert.Equal(t, domain.StudyMaterialReady, after["buch"].State, "the To Read Book's material is offered meanwhile")

	page := s.page()
	assert.Contains(t, page, "being prepared", "Today says the unread-only word is being prepared")
	assert.Contains(t, page, "study-short-batch", "the batch is short while the word is being prepared")
	assert.Contains(t, page, "1 new word is ready to learn.", "the other ready word is offered")
}

// A To Read Book with no counting Read span has no Read text, so its word waits;
// a new counting span covering its sentence makes the word eligible to try
// again, even though the Book is still To Read (spec #3349).
func TestStudyWaitsForAWordInAToReadBookWithNoReadTextUntilASpanCoversIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedBook("toread", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "the word to wait with no Read text", func() (bool, string) {
		if ok, why := s.jobsSettled(); !ok {
			return false, why
		}
		item, ok := s.materialByLemma()["haus"]
		return ok && item.State == domain.StudyMaterialPending, "haus is not waiting yet"
	})
	waiting := s.materialByLemma()["haus"]
	require.Empty(t, waiting.OmissionReason, "a Book with no Read text does not make the word unpreparable")

	// A counting span covers the sentence. A new span is new reading evidence,
	// so the next plan tries the word again.
	s.readWholeBook(t, book)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "the word to be prepared once its sentence is read", func() (bool, string) {
		item, ok := s.materialByLemma()["haus"]
		return ok && item.State == domain.StudyMaterialReady, "haus is still preparing"
	})
	assert.Equal(t, int64(0), s.materialByLemma()["haus"].SentenceOrdinal)
}

// A word already in study keeps its material even when that sentence is now
// outside Read text: the no-spoiler rule is for new material only (spec #3261,
// #3349).
func TestStudyDoesNotReplaceAnInStudyWordsMaterialOutsideReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	before := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, before["haus"].State)
	s.page()
	s.take()
	require.Len(t, s.progress(), 1, "haus is in study")
	// Let the plan the take queued finish before the Reading position moves, so
	// the direct plan below is the only one running.
	testutil.Eventually(t, 60*time.Second, "the take's plan to settle", func() (bool, string) { return s.settled() })

	s.seedCurrentReadingPosition(t, reading, 0)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))

	after := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, after["haus"].State)
	assert.Equal(t, before["haus"].ID, after["haus"].ID, "an in-study word keeps its material")
	assert.False(t, s.materialSuperseded(before["haus"].ID), "the no-spoiler rule never supersedes in-study material")
}
