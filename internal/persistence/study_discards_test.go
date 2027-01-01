package persistence

import (
	"errors"
	"testing"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestDiscardStudyItemReportsAFailedMaterialRead holds that a store failure
// while reading the material facts a card discard checks is returned, never a
// stale card or a saved discard.
func TestDiscardStudyItemReportsAFailedMaterialRead(t *testing.T) {
	t.Parallel()
	progress := sqlcgen.StudyProgress{
		ID: "00000000-0000-4000-8000-000000000001", OwnerID: "owner", Language: "de",
		CanonicalLemma: "haus", Upos: "NOUN",
		MaterialID: "00000000-0000-4000-8000-000000000002",
		State:      string(domain.StudyStateReview), Reps: 1,
		ItemKind: domain.StudyItemWord.String(),
	}
	discardedAt := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	t.Run("the same-word material read fails", func(t *testing.T) {
		t.Parallel()
		db := markedCardDB{row: progress, err: errors.New("material unavailable")}
		_, err := discardStudyItem(t.Context(), sqlcgen.New(db), "owner", domain.StudyDiscardRecord{
			ProgressID: progress.ID,
			MaterialID: "00000000-0000-4000-8000-000000000003", ExpectedReps: 1, DiscardedAt: discardedAt,
		})
		require.ErrorContains(t, err, "material unavailable")
	})
	t.Run("the current-material read fails", func(t *testing.T) {
		t.Parallel()
		db := markedCardDB{row: progress, err: errors.New("material unavailable")}
		_, err := discardStudyItem(t.Context(), sqlcgen.New(db), "owner", domain.StudyDiscardRecord{
			ProgressID: progress.ID,
			MaterialID: progress.MaterialID, ExpectedReps: 1, DiscardedAt: discardedAt,
		})
		require.ErrorContains(t, err, "material unavailable")
	})
}
