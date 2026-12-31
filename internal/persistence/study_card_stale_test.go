package persistence

import (
	"errors"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestStudyGradeMaterialFactsReportsAFailedRead holds that a store failure
// while reading either fact a grade supplies to the shared staleness rule is
// returned, never a stale card.
func TestStudyGradeMaterialFactsReportsAFailedRead(t *testing.T) {
	t.Parallel()
	word := domain.StudyProgress{
		ID:         "00000000-0000-4000-8000-000000000001",
		MaterialID: "00000000-0000-4000-8000-000000000002",
		Memory:     domain.StudyMemory{Reps: 1},
	}
	t.Run("the same-word material read fails", func(t *testing.T) {
		t.Parallel()
		db := failingQueryRowDB{match: "GetStudyMaterial", err: errors.New("material unavailable")}
		_, _, err := studyGradeMaterialFacts(t.Context(), sqlcgen.New(db), "owner", word, "00000000-0000-4000-8000-000000000003")
		require.ErrorContains(t, err, "material unavailable")
	})
	t.Run("the current-material read fails", func(t *testing.T) {
		t.Parallel()
		db := failingQueryRowDB{match: "StudyMaterialIsSuperseded", err: errors.New("material unavailable")}
		_, _, err := studyGradeMaterialFacts(t.Context(), sqlcgen.New(db), "owner", word, "")
		require.ErrorContains(t, err, "material unavailable")
	})
}
