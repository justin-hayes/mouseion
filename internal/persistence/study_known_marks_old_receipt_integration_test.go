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

// An older mark receipt naming a Production plan entry never reopens that
// Production entry on Undo, while the recognition entry it also names is
// restored (ADR 0207 §§3–4).
func TestOldMarkReceiptNeverReopensProductionEntry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "known-mark-old-receipt")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
	plan, err := store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	reviewEntry := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanReview, reviewEntry.Kind)

	var productionEntryID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator)
VALUES ($1, $2, 1, 'production-review', 'word', 'haus', 'NOUN', '')
RETURNING id::text`, owner.ID, plan.ID).Scan(&productionEntryID))

	actionAt := now.Add(time.Hour)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	batch, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, actionAt)
	require.NoError(t, err)
	require.Equal(t, 1, batch.Count)
	// An older receipt had removed the Production entry too with marked_known
	// and saved its ID in the event.
	require.NoError(t, store.RemoveStudyDayPlanItem(ctx, owner.ID, plan.ID, productionEntryID, domain.StudyDayPlanRemovedMarkedKnown, actionAt))
	tag, err := store.Pool().Exec(ctx, `
UPDATE study_known_mark_event
   SET removed_plan_item_ids = array_append(removed_plan_item_ids, $6::uuid)
 WHERE owner_id = $1::uuid AND batch_id = $2::uuid AND action = 'mark'
   AND language = $3 AND canonical_lemma = $4 AND upos = $5
   AND lexical_discriminator = $7`, owner.ID, batch.ID, "de", haus.CanonicalLemma, string(haus.UPOS), productionEntryID, haus.LexicalDiscriminator)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "the mark event was found for the older receipt")

	require.NoError(t, store.UndoStudyKnownMarkBatch(ctx, owner.ID, batch.ID, actionAt.Add(10*time.Minute)))
	stored, err := store.GetStudyDayPlan(ctx, owner.ID, "de", domain.StudyDay(now))
	require.NoError(t, err)
	restoredReview := persistedPlanItemByID(t, stored, reviewEntry.ID)
	assert.True(t, restoredReview.Active(), "the recognition entry named by the receipt is restored")
	assert.Equal(t, reviewEntry.Position, restoredReview.Position)
	keptProduction := persistedPlanItemByID(t, stored, productionEntryID)
	assert.Equal(t, domain.StudyDayPlanRemovedMarkedKnown, keptProduction.RemovedReason, "the older receipt never reopens a Production entry")
	assert.True(t, actionAt.Equal(keptProduction.RemovedAt), "the removed Production entry keeps its removal time")
	discards, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "the Undo deletes the Marked known row")
}

func persistedPlanItemByID(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no item %s", id)
	return domain.StudyDayPlanItem{}
}
