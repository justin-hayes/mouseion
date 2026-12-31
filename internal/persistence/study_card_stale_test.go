package persistence

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// scriptedQueryRowDB returns each query's row error by matching its SQL, and
// fails an unexpected query.
type scriptedQueryRowDB struct {
	sqlcgen.DBTX
	queries []scriptedQueryRow
}

type scriptedQueryRow struct {
	match string
	err   error
}

func (db scriptedQueryRowDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	for _, query := range db.queries {
		if strings.Contains(sql, query.match) {
			return failingRow{err: query.err}
		}
	}
	return failingRow{err: errors.New("unexpected query")}
}

// TestStudyGradeMaterialFactsReportsAFailedRead holds that a store failure
// while reading a fact that matters is returned, never a stale card.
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
	t.Run("a corrected word skips the current-material read", func(t *testing.T) {
		t.Parallel()
		corrected := word
		corrected.CorrectedAt = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		db := failingQueryRowDB{match: "StudyMaterialIsSuperseded", err: errors.New("material unavailable")}
		sameWord, replaced, err := studyGradeMaterialFacts(t.Context(), sqlcgen.New(db), "owner", corrected, "00000000-0000-4000-8000-000000000003")
		require.NoError(t, err)
		require.False(t, sameWord)
		require.False(t, replaced)
	})
	t.Run("another word's material skips the current-material read", func(t *testing.T) {
		t.Parallel()
		db := scriptedQueryRowDB{queries: []scriptedQueryRow{
			{match: "GetStudyMaterial", err: pgx.ErrNoRows},
			{match: "StudyMaterialIsSuperseded", err: errors.New("material unavailable")},
		}}
		sameWord, replaced, err := studyGradeMaterialFacts(t.Context(), sqlcgen.New(db), "owner", word, "00000000-0000-4000-8000-000000000003")
		require.NoError(t, err)
		require.False(t, sameWord)
		require.False(t, replaced)
	})
}

// TestRefuseStaleStudyGradeSkipsMaterialReadsForAStaleCard holds that a
// withdrawn word or a changed rep count is refused stale before any material
// read, so a failing read cannot turn the stale result into a store error.
func TestRefuseStaleStudyGradeSkipsMaterialReadsForAStaleCard(t *testing.T) {
	t.Parallel()
	word := domain.StudyProgress{
		ID:         "00000000-0000-4000-8000-000000000001",
		MaterialID: "00000000-0000-4000-8000-000000000002",
		Memory:     domain.StudyMemory{Reps: 1},
	}
	withdrawn := word
	withdrawn.Withdrawn = true
	db := failingQueryRowDB{match: "", err: errors.New("database unavailable")}
	q := sqlcgen.New(db)
	t.Run("a withdrawn card is stale", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, refuseStaleStudyGrade(t.Context(), q, "owner", withdrawn, 1, "00000000-0000-4000-8000-000000000003"), domain.ErrStudyStale)
	})
	t.Run("a changed rep count is stale", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, refuseStaleStudyGrade(t.Context(), q, "owner", word, 2, "00000000-0000-4000-8000-000000000003"), domain.ErrStudyStale)
	})
}
