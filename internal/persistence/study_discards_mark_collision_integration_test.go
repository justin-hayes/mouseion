//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A later Discard that replaced a mark and removed no active entry must not
// restore an earlier Discard's tombstones when the earlier Discard and the
// replacement mark share an action timestamp (ADR 0207 §3).
func TestLaterDiscardReplacingMarkRestoresNoCollidingEarlierTombstone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "discard-mark-collision")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	progressID, materialID := seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
	plan, err := store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	entry := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanReview, entry.Kind)

	sharedAt := now.Add(time.Hour)
	first, err := store.DiscardStudyItem(ctx, owner.ID, domain.StudyDiscardRecord{
		ProgressID: progressID, MaterialID: materialID, ExpectedReps: 1, DiscardedAt: sharedAt,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, first.Disposition)
	removed := mustPersistedPlanEntry(t, ctx, store, owner.ID, "de", entry.ID)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
	assert.True(t, sharedAt.Equal(removed.RemovedAt))

	haus := domain.WordItem("de", "haus", "NOUN", "")
	marked, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, sharedAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	secondAt := sharedAt.Add(time.Hour)
	second, err := store.DiscardStudyItem(ctx, owner.ID, domain.StudyDiscardRecord{
		ProgressID: progressID, MaterialID: materialID, ExpectedReps: 1, DiscardedAt: secondAt,
	})
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, domain.StudyDiscardDiscarded, second.Disposition)

	require.NoError(t, store.UndoStudyDiscard(ctx, owner.ID, second.ID, secondAt.Add(10*time.Minute)))
	stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition, "the second Discard's Undo restores the mark")
	kept := mustPersistedPlanEntry(t, ctx, store, owner.ID, "de", entry.ID)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, kept.RemovedReason, "the earlier Discard's tombstone stays removed")
	assert.True(t, sharedAt.Equal(kept.RemovedAt))
	assert.True(t, kept.RemovedAt.Equal(removed.RemovedAt))
}

func mustPersistedPlanEntry(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, itemID string) domain.StudyDayPlanItem {
	t.Helper()
	plan, err := store.GetStudyDayPlan(ctx, owner, language, domain.StudyDay(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)))
	require.NoError(t, err)
	for _, item := range plan.Items {
		if item.ID == itemID {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", itemID)
	return domain.StudyDayPlanItem{}
}
