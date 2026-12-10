//go:build integration

package persistence

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyReviewContextScansRecordExhaustionAndTheLastLapse holds that a
// recorded scan reads back with the word's last "again" review, the two times
// the planner compares with a Corpus change (ADR 0157 §9).
func TestStudyReviewContextScansRecordExhaustionAndTheLastLapse(t *testing.T) {
	t.Parallel()
	s := newReviewContextIdentitySeed(t, "review-context-scans")
	scanned := time.Now().UTC().Truncate(time.Second)
	require.NoError(t, s.store.RecordStudyReviewContextExhausted(s.ctx, s.owner, s.progressID, scanned))

	scans, err := s.store.ListStudyReviewContextScans(s.ctx, s.owner, "de")
	require.NoError(t, err)
	require.Len(t, scans, 1)
	assert.Equal(t, s.progressID, scans[0].ProgressID)
	assert.True(t, scans[0].ExhaustedAt.Equal(scanned))
	assert.True(t, scans[0].LastLapseAt.IsZero(), "a word that never lapsed has no lapse time")

	lapsed := scanned.Add(time.Hour)
	_, err = s.store.Pool().Exec(s.ctx, `INSERT INTO study_review_log
		(owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
		VALUES ($1, $2, $3, 'again', $4::timestamptz, $4::date, '{"state":"review"}'::jsonb, '{"state":"review"}'::jsonb)`,
		s.owner, s.progressID, s.materialID, lapsed)
	require.NoError(t, err)

	scans, err = s.store.ListStudyReviewContextScans(s.ctx, s.owner, "de")
	require.NoError(t, err)
	require.Len(t, scans, 1)
	assert.True(t, scans[0].LastLapseAt.Equal(lapsed), "the newest again review is the last lapse")
}
