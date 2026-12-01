//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const deleteManualPositionReportsMigration = 114

// TestDeleteManualPositionReportsMigrationDeletesOnlyManualReports seeds one
// report of each source and an anchor on the device report, runs migration 114,
// and proves it deletes the manual report alone, keeps the anchor, and changes
// nothing when its statement runs again.
func TestDeleteManualPositionReportsMigrationDeletesOnlyManualReports(t *testing.T) {
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationBefore(url, deleteManualPositionReportsMigration)
	})

	var owner, device, book string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO users(username) VALUES ('manual-report-migration-owner') RETURNING id::text`).Scan(&owner))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO devices(owner_id, name, username, key_hash) VALUES ($1, 'Palma', 'manual-migration-palma', 'hash') RETURNING id::text`, owner).Scan(&device))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag) VALUES ($1, 'Contract Book', 'catalogue_sync', 'chosen', 'de') RETURNING id::text`, owner).Scan(&book))

	const digest = "0123456789abcdef0123456789abcdef"
	at := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	var manualID, deviceID int64
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, page, page_count)
		VALUES ($1, $2, 'manual', 0.25, $3, 120, 340) RETURNING id`, owner, book, at).Scan(&manualID))
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
		VALUES ($1, $2, 'progress_sync', 0.4, $3, $4, $5, '/body/DocFragment[1]/body/p[1]/text().0') RETURNING id`,
		owner, book, at.Add(time.Minute), device, digest).Scan(&deviceID))
	_, err := pool.Exec(ctx, `
		INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, reading_day)
		VALUES ($1, $2, 'statistics', 0.5, $3, $4, $5, '2026-11-20')`,
		owner, book, at.Add(2*time.Minute), device, digest)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO reading_position_anchors(report_id, owner_id, analysis_run_id, corpus_id, unit_id, precision, resolved_at)
		VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'unit-1', 'unit', $3)`, deviceID, owner, at)
	require.NoError(t, err)

	moveApplicationMigrationsTo(t, databaseURL, deleteManualPositionReportsMigration)

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		require.NoError(t, pool.QueryRow(ctx, query, args...).Scan(&n))
		return n
	}
	manualReports := func() int {
		return count(`SELECT count(*) FROM reading_position_reports WHERE source = 'manual'`)
	}
	reportsBySource := func(source string) int {
		return count(`SELECT count(*) FROM reading_position_reports WHERE owner_id = $1 AND book_id = $2 AND source = $3`, owner, book, source)
	}
	anchors := func() int {
		return count(`SELECT count(*) FROM reading_position_anchors a JOIN reading_position_reports r ON r.id = a.report_id WHERE r.source = 'progress_sync'`)
	}

	assert.Zero(t, manualReports(), "the manual report must be deleted")
	assert.Zero(t, reportsBySource("manual"), "the manual report must be deleted")
	assert.Equal(t, 1, reportsBySource("progress_sync"), "a device report must stay")
	assert.Equal(t, 1, reportsBySource("statistics"), "a statistics report must stay")
	assert.Equal(t, 1, anchors(), "the device report's anchor must stay")

	t.Run("a rerun changes nothing", func(t *testing.T) {
		up, err := migrations.FS.ReadFile("000114_delete_manual_position_reports.up.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(up))
		require.NoError(t, err)
		assert.Zero(t, manualReports())
		assert.Equal(t, 1, reportsBySource("progress_sync"))
		assert.Equal(t, 1, reportsBySource("statistics"))
		assert.Equal(t, 1, anchors())
	})
}
