//go:build integration

package persistence

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withdrawalReviews records the checks of withdrawn words a store queued, and
// fails the next one with err.
type withdrawalReviews struct {
	queued []string
	err    error
}

func (r *withdrawalReviews) enqueue(_ context.Context, _ pgx.Tx, owner, language string) error {
	if r.err != nil {
		return r.err
	}
	r.queued = append(r.queued, owner+":"+language)
	return nil
}

// TestWithdrawingAStudyWordQueuesTheWithdrawnWordCheck holds that each write
// that withdraws a word in study queues the check of the learner's withdrawn
// words in its transaction, and that a write that withdraws nothing, or
// returns a word, queues none.
func TestWithdrawingAStudyWordQueuesTheWithdrawnWordCheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-withdrawal-review")
	require.NoError(t, err)
	reviews := &withdrawalReviews{}
	store.SetStudyWithdrawalReviewEnqueuer(reviews.enqueue)
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, domain.StudyLocation())
	haus, _ := seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", now, &now)

	t.Run("a correction's withdrawal", func(t *testing.T) {
		require.NoError(t, store.SetStudyWordWithdrawn(ctx, owner.ID, haus, true, now))
		require.NoError(t, store.SetStudyWordWithdrawn(ctx, owner.ID, haus, true, now))
		require.NoError(t, store.SetStudyWordWithdrawn(ctx, owner.ID, haus, false, now))
		assert.Equal(t, []string{owner.ID + ":de"}, reviews.queued, "only the write that withdrew the word queues the check")
	})

	t.Run("a failed enqueue leaves the word in study", func(t *testing.T) {
		reviews.err = errors.New("queue down")
		t.Cleanup(func() { reviews.err = nil })
		require.ErrorIs(t, store.SetStudyWordWithdrawn(ctx, owner.ID, haus, true, now), reviews.err)
		progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		assert.False(t, progress[0].Withdrawn, "the withdrawal rolls back with its check")
	})

	t.Run("an unpreparable re-introduction's withdrawal", func(t *testing.T) {
		reviews.queued = nil
		tisch, tischMaterial := seedStudyDueWord(t, ctx, store, owner.ID, "de", "tisch", "word", "review", now, &now)
		_, err := store.Pool().Exec(ctx, `UPDATE study_material SET superseded_at=now() WHERE owner_id=$1 AND id=$2`, owner.ID, tischMaterial)
		require.NoError(t, err)
		_, err = store.Pool().Exec(ctx, `
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state, omission_reason)
VALUES ($1, 'word', 'de', 'tisch', 'NOUN', '', 'unpreparable', 'sentence-quality')`, owner.ID)
		require.NoError(t, err)

		require.NoError(t, store.CompleteStudyReintroductions(ctx, owner.ID, "de", now))
		require.NoError(t, store.CompleteStudyReintroductions(ctx, owner.ID, "de", now))

		assert.Equal(t, []string{owner.ID + ":de"}, reviews.queued, "only the completion that withdrew the word queues the check")
		progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
		require.NoError(t, err)
		for _, word := range progress {
			if word.ID == tisch {
				assert.True(t, word.Withdrawn)
			}
		}
	})
}
