//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// Clearing a pending material's reading evidence marks its retry as in progress,
// so it counts in the preparation window until the job records a new outcome
// (issue #3315).
func TestClearStudyMaterialReadingEvidenceMarksARetryInProgress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-reading-evidence-clear", false)
	require.NoError(t, err)
	id, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "wartet", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.SetStudyMaterialReadingEvidence(ctx, owner.ID, id, "evidence-1"))

	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, store.ClearStudyMaterialReadingEvidenceTx(ctx, tx, owner.ID, id))
	require.NoError(t, tx.Commit(ctx))

	var fingerprint string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT COALESCE(reading_evidence_fingerprint, '')
  FROM study_material
 WHERE owner_id = $1 AND id = $2`, owner.ID, id).Scan(&fingerprint))
	require.Empty(t, fingerprint, "a queued retry is in progress, not waiting")
}

// A missing material is not an attempt to mark in progress, so the caller learns
// the record is gone instead of treating it as waiting (issue #3315).
func TestClearStudyMaterialReadingEvidenceRefusesAMissingMaterial(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.ErrorIs(t, store.ClearStudyMaterialReadingEvidenceTx(ctx, tx, uuid.NewString(), uuid.NewString()), ErrNotFound)
	require.NoError(t, tx.Rollback(ctx))
}

// A database failure while clearing is reported, never mistaken for the record
// already being in progress or absent (issue #3315).
func TestClearStudyMaterialReadingEvidenceReportsADatabaseError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, store.ClearStudyMaterialReadingEvidenceTx(cancelled, tx, uuid.NewString(), uuid.NewString()))
	require.NoError(t, tx.Rollback(ctx))
}
