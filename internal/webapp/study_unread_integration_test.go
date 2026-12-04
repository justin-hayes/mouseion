//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// materialByLemma is each current material of the German learner, by lemma.
func (s *studyHarness) materialByLemma() map[string]domain.StudyMaterial {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	byLemma := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		byLemma[item.CanonicalLemma] = item
	}
	return byLemma
}

// liveMaterialJobs is the number of preparation jobs River has not finished.
func (s *studyHarness) liveMaterialJobs() int {
	s.t.Helper()
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','retryable','scheduled','running')`,
		(study.PrepareMaterialArgs{}).Kind()).Scan(&n))
	return n
}

// unreadWaitingSettled reports that every job is done while a word is
// deliberately left pending because its only passing sentences are unread.
func (s *studyHarness) unreadWaitingSettled() (bool, string) {
	if s.planJobs() > 0 || s.liveMaterialJobs() > 0 {
		return false, "jobs remain"
	}
	counts := s.counts()
	return counts.Ready > 0 && counts.Preparing > 0, "material has not settled"
}

// moveCurrentReadingPosition moves the Book's Reading position to the sentence,
// as a later progress_sync report and its anchor would.
func (s *studyHarness) moveCurrentReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	var unitID string
	var sentenceStart int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT cs.unit_id, cs.start_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id
   AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND cs.sentence_ordinal=$3`,
		s.owner.ID, book.ID, sentence).Scan(&unitID, &sentenceStart))
	_, err := s.store.Pool().Exec(s.ctx, `
UPDATE reading_position_anchors a
   SET unit_id=$3, unit_offset=$4, sentence_ordinal=$5, precision='exact', resolved_at=now()
  FROM reading_position_reports r
 WHERE r.id=a.report_id AND r.owner_id=$1 AND r.book_id=$2`,
		s.owner.ID, book.ID, unitID, sentenceStart, sentence)
	require.NoError(t, err)
}

// A word is introduced from the read part of a Started Book, never from its
// unread part. A word whose only passing sentences are unread waits, and is
// prepared once the Reading position moves past a passing sentence (spec #3261).
func TestStudyNeverIntroducesAWordFromTheUnreadPartOfAStartedBook(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	reading := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},    // sentences 0, 1, 2
		testutil.CorpusWord{Lemma: "zukunft", UPOS: "NOUN", Occurrences: 1}, // sentence 3
		testutil.CorpusWord{Lemma: "spaeter", UPOS: "NOUN", Occurrences: 1}, // sentence 4
	)
	// Read: sentence 0. Unread: sentence 1 onward.
	s.seedCurrentReadingPosition(t, reading, 1)

	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle with an unread word waiting", s.unreadWaitingSettled)

	material := s.materialByLemma()
	require.Equal(t, domain.StudyMaterialReady, material["haus"].State)
	assert.Equal(t, int64(0), material["haus"].SentenceOrdinal, "the read sentence is used, never an unread one")
	require.Equal(t, domain.StudyMaterialPending, material["zukunft"].State, "an unread-only word waits")
	assert.Empty(t, material["zukunft"].OmissionReason, "an unread-only word is not recorded unpreparable")
	require.Equal(t, domain.StudyMaterialPending, material["spaeter"].State)

	// Move the Reading position past zukunft's sentence, and plan again.
	s.moveCurrentReadingPosition(t, reading, 4)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "the word to be prepared once its sentence is read", func() (bool, string) {
		item, ok := s.materialByLemma()["zukunft"]
		return ok && item.State == domain.StudyMaterialReady, "zukunft is still preparing"
	})
	assert.Equal(t, int64(3), s.materialByLemma()["zukunft"].SentenceOrdinal,
		"the passing sentence is used once the position has moved")

	// Today says the still-unread word is being prepared, not skipped.
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "being prepared", "a waiting word is being prepared, not skipped")
}
