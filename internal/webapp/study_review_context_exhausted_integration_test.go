//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enqueuedReviewContextJobs enqueues Review-context preparation and counts the
// jobs it made, then clears them so the next enqueue is not held by uniqueness.
func (s *studyHarness) enqueuedReviewContextJobs() int {
	s.t.Helper()
	require.NoError(s.t, s.planner.EnqueueReviewContextPreparation(s.ctx, s.owner.ID, "de"))
	var n int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_review_context'`).Scan(&n))
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM river_job WHERE kind='study_prepare_review_context'`)
	require.NoError(s.t, err)
	return n
}

func TestStudyReviewContextExhaustedSkipsAWordUntilItsCorpusChangesOrItLapses(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	word := s.matureHaus()
	s.makeReviewDue(word.ID)
	// With the workers stopped, nothing prepares the word behind the test.
	require.NoError(t, s.client.Stop(s.ctx))
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM study_review_context WHERE owner_id=$1`, s.owner.ID)
	require.NoError(t, err)
	s.enqueuedReviewContextJobs()
	require.Equal(t, 1, s.enqueuedReviewContextJobs(), "a word due within the window and with no scan is queued")

	scanned := time.Now().Add(time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	assert.Zero(t, s.enqueuedReviewContextJobs(), "an exhausted word is not queued again")
	assert.Zero(t, s.enqueuedReviewContextJobs(), "nor on any later visit")

	t.Run("a Book added to Reading", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `UPDATE book_membership SET activated_at=$2 WHERE owner_id=$1`, s.owner.ID, scanned.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs(), "a newer scan stands again")

	t.Run("a completed analysis run", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `UPDATE analysis_runs SET completed_at=$2 WHERE owner_id=$1 AND state='completed'`, s.owner.ID, scanned.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs())

	t.Run("a Book removed from Reading", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `UPDATE book_membership SET state='removed', removed_at=$2, activated_at=NULL WHERE owner_id=$1`, s.owner.ID, scanned.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs())

	t.Run("a lapse", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
			SELECT owner_id, id, material_id, 'again', $2::timestamptz, ($2::timestamptz)::date, '{}', '{}' FROM study_progress WHERE owner_id=$1 AND id=$3`,
			s.owner.ID, scanned.Add(time.Minute), word.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs())

	t.Run("a confirmed Lemma correction or Occurrence exclusion", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,excluded,updated_at)
			SELECT cai.owner_id, cai.book_id, cai.corpus_id, cai.analysis_run_id, s.unit_id, t.start_offset, t.end_offset, true, $2
			  FROM current_analysis_identity cai
			  JOIN corpus_tokens t ON t.owner_id=cai.owner_id AND t.corpus_id=cai.corpus_id AND t.analysis_run_id=cai.analysis_run_id
			  JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.corpus_id=t.corpus_id AND s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
			 WHERE cai.owner_id=$1 LIMIT 1`, s.owner.ID, scanned.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs())

	t.Run("a Lemma decision undone, which rebuilds the Book's candidate counts", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `INSERT INTO idiom_candidate_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version,index_version,ready_at)
			SELECT cai.owner_id, cai.book_id, 'de', cai.analysis_run_id, cai.corpus_id, 1, 'x', $2
			  FROM current_analysis_identity cai WHERE cai.owner_id=$1 LIMIT 1
			ON CONFLICT (owner_id, book_id) DO UPDATE SET ready_at=excluded.ready_at`, s.owner.ID, scanned.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})

	scanned = scanned.Add(2 * time.Minute)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner.ID, word.ID, scanned))
	require.Zero(t, s.enqueuedReviewContextJobs())

	t.Run("a word re-introduced after its Lemma correction", func(t *testing.T) {
		_, err := s.store.Pool().Exec(s.ctx, `UPDATE study_progress SET corrected_at=$2 WHERE owner_id=$1 AND id=$3`, s.owner.ID, scanned.Add(time.Minute), word.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, s.enqueuedReviewContextJobs())
	})
}
