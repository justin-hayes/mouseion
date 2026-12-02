//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Fluency job queued before a discard still runs; it prepares nothing for the
// Discarded word, and Study offers it no Fluency card (ADR 0146 §5).
func TestStudyDiscardedMatureWordGetsNoFluency(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.matureHaus()
	// Its review falls due, so its card offers Discard; it stays mature.
	s.clock.Set(s.clock.Now().AddDate(0, 0, 31))
	word := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(word)).Code)
	require.True(t, s.progressByID(word.ID).Held)
	stored, err := s.store.GetStudyProgress(s.ctx, s.owner.ID, word.ID)
	require.NoError(t, err)
	assert.True(t, stored.Held, "the job reads the hold")

	_, err = s.client.Insert(s.ctx, study.PrepareFluencyArgs{OwnerID: s.owner.ID, ProgressID: word.ID}, &river.InsertOpts{Queue: study.Queue})
	require.NoError(t, err)
	testutil.Eventually(t, 60*time.Second, "the Fluency job to finish", func() (bool, string) {
		var open int
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job WHERE kind='study_prepare_fluency' AND state NOT IN ('completed','discarded','cancelled')`).Scan(&open))
		return open == 0, "the Fluency job is still queued"
	})

	assert.Empty(t, s.fluencyContexts(), "nothing is prepared for a Discarded word")
	assert.NotContains(t, getAs(t, s.h, "/de/study", s.cookies).Body.String(), `id="fluency-card-heading"`)
}
