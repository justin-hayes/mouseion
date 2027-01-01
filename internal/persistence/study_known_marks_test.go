package persistence

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// markedCardDB answers the progress lock with row and every other read with
// err, so a failed material read is returned, never a stale card.
type markedCardDB struct {
	sqlcgen.DBTX
	row sqlcgen.StudyProgress
	err error
}

func (db markedCardDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if strings.Contains(sql, "LockStudyProgress") {
		return studyProgressScanRow{row: db.row}
	}
	return failingRow{err: db.err}
}

// studyProgressScanRow fills every destination from the matching column of a
// generated StudyProgress in SELECT order.
type studyProgressScanRow struct{ row sqlcgen.StudyProgress }

func (r studyProgressScanRow) Scan(dest ...any) error {
	value := reflect.ValueOf(r.row)
	for index := range dest {
		reflect.ValueOf(dest[index]).Elem().Set(value.Field(index))
	}
	return nil
}

// TestMarkStudyCardKnownReportsAFailedMaterialRead holds that a store failure
// while reading the material facts a card mark checks is returned, never a
// stale card or a successful mark.
func TestMarkStudyCardKnownReportsAFailedMaterialRead(t *testing.T) {
	t.Parallel()
	progress := sqlcgen.StudyProgress{
		ID: "00000000-0000-4000-8000-000000000001", OwnerID: "owner", Language: "de",
		CanonicalLemma: "haus", Upos: "NOUN",
		MaterialID: "00000000-0000-4000-8000-000000000002",
		State:      string(domain.StudyStateReview), Reps: 1,
		ItemKind: domain.StudyItemWord.String(),
	}
	markedAt := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	t.Run("the same-word material read fails", func(t *testing.T) {
		t.Parallel()
		db := markedCardDB{row: progress, err: errors.New("material unavailable")}
		_, err := markStudyCardKnown(t.Context(), sqlcgen.New(db), "owner", domain.StudyKnownMarkRecord{
			Language: "de", ProgressID: progress.ID,
			MaterialID: "00000000-0000-4000-8000-000000000003", ExpectedReps: 1, MarkedAt: markedAt,
		})
		require.ErrorContains(t, err, "material unavailable")
	})
	t.Run("the current-material read fails", func(t *testing.T) {
		t.Parallel()
		db := markedCardDB{row: progress, err: errors.New("material unavailable")}
		_, err := markStudyCardKnown(t.Context(), sqlcgen.New(db), "owner", domain.StudyKnownMarkRecord{
			Language: "de", ProgressID: progress.ID,
			MaterialID: progress.MaterialID, ExpectedReps: 1, MarkedAt: markedAt,
		})
		require.ErrorContains(t, err, "material unavailable")
	})
}
