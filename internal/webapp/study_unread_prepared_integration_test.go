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

// A word prepared from a To Read Book keeps its material while the Book is To
// Read. Once the Book is Started with its Reading position before that sentence,
// the material is superseded and prepared again from read text; meanwhile the
// batch offers the other ready words and Today says the word is being prepared
// (spec #3261).
func TestStudyReplacesMaterialPreparedBeforeItsBookWasStarted(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3})
	s.seedBook("library", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })

	before := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, before["haus"].State)
	assert.Equal(t, int64(0), before["haus"].SentenceOrdinal, "the To Read Book may supply any passing sentence")

	// A To Read Book has no unread part, so a plan replaces nothing.
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	assert.Equal(t, before["haus"].ID, s.materialByLemma()["haus"].ID,
		"a To Read Book's sentence is allowed")

	// The Book is Started now, with its Reading position at the start: the
	// prepared sentence is in the unread part.
	s.seedCurrentReadingPosition(t, reading, 0)

	// Before a plan runs, the batch must not offer the sentence from unread text.
	assert.Equal(t, []string{"buch"}, s.nextBatch(t),
		"a ready material in the unread part is not offered, and other ready words fill the batch")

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

// A word already in study keeps its material even when that sentence is now in
// a Started Book's unread part: the no-spoiler rule is for new material only
// (spec #3261).
func TestStudyDoesNotReplaceAnInStudyWordsMaterialForAnUnreadPart(t *testing.T) {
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
