//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestThePositionReportSchemaAllowsOnlyDeviceSources proves migration 119: a
// manual report is refused, the printed-page columns and their CHECK are gone,
// and a progress sync and a statistics report still insert and read back.
func TestThePositionReportSchemaAllowsOnlyDeviceSources(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "position-source-owner", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Narrowed Position", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "position-source-palma", "hash")
	require.NoError(t, err)

	const (
		digest   = "0123456789abcdef0123456789abcdef"
		progress = "/body/DocFragment[1]/body/p[1]/text().0"
	)
	at := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)

	t.Run("a manual report fails the source CHECK", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at)
			VALUES ($1, $2, 'manual', 0.25, $3)`, owner.ID, book.ID, at)
		require.Error(t, err)
		require.Contains(t, err.Error(), "reading_position_reports_source_check")
	})

	t.Run("the page columns are gone", func(t *testing.T) {
		var columns int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'reading_position_reports'
			  AND column_name IN ('page', 'page_count')`).Scan(&columns))
		require.Zero(t, columns, "page and page_count must be dropped")
	})

	t.Run("the page CHECK is gone", func(t *testing.T) {
		var pageCheck bool
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM pg_constraint
				WHERE conrelid = to_regclass('public.reading_position_reports')
				  AND conname = 'reading_position_reports_page_check'
			)`).Scan(&pageCheck))
		require.False(t, pageCheck, "the page CHECK must be dropped")
	})

	t.Run("an insert naming page fails", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, page)
			VALUES ($1, $2, 'progress_sync', 0.4, $3, 120)`, owner.ID, book.ID, at)
		require.Error(t, err, "an insert naming page must fail")
	})

	t.Run("a progress sync report inserts and reads back", func(t *testing.T) {
		var fraction float64
		var deviceID, documentDigest, storedProgress string
		var readingDay *time.Time
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
			VALUES ($1, $2, 'progress_sync', 0.4, $3, $4, $5, $6)
			RETURNING fraction::float8, device_id::text, document_digest, progress, reading_day`,
			owner.ID, book.ID, at, device.ID, digest, progress).Scan(&fraction, &deviceID, &documentDigest, &storedProgress, &readingDay))
		require.InDelta(t, 0.4, fraction, 1e-6)
		require.Equal(t, device.ID, deviceID)
		require.Equal(t, digest, documentDigest)
		require.Equal(t, progress, storedProgress)
		require.Nil(t, readingDay)
	})

	t.Run("a statistics report inserts with its Reading day", func(t *testing.T) {
		var fraction float64
		var storedProgress *string
		var readingDay time.Time
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, reading_day)
			VALUES ($1, $2, 'statistics', 0.5, $3, $4, $5, '2026-11-20')
			RETURNING fraction::float8, progress, reading_day`,
			owner.ID, book.ID, at.Add(time.Minute), device.ID, digest).Scan(&fraction, &storedProgress, &readingDay))
		require.InDelta(t, 0.5, fraction, 1e-6)
		require.Nil(t, storedProgress)
		require.Equal(t, "2026-11-20", readingDay.Format("2006-01-02"))
	})
}
