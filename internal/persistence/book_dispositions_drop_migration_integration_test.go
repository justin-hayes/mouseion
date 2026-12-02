//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

// TestBookDispositionAndPrimaryGoalDropMigration pins ADR 0153's retirement of
// the stored disposition and Current reading role: migration 123 drops both
// tables, every other learner fact survives, and the down script restores the
// empty tables.
func TestBookDispositionAndPrimaryGoalDropMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, 122)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "disposition-drop", false)
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Retained Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "de",
	})
	require.NoError(t, err)
	completion, err := store.ImportPreviouslyRead(ctx, owner.ID, book.ID)
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Retained Device", "disposition-drop-device", "disposition-drop-key")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO study_boost(owner_id, language, book_id, created_at) VALUES($1, 'de', $2, now())`, owner.ID, book.ID)
	require.NoError(t, err)

	// Device facts keep the Book's reading state after the drop: a status
	// report, its Device completion, and a Page visit.
	var statusReportID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO book_status_reports (owner_id, device_id, document_digest, status, status_date, observed_at)
		VALUES($1, $2, 'retainedstatus', 'complete', '2026-01-10', now())
		RETURNING id`, owner.ID, device.ID).Scan(&statusReportID))
	_, err = pool.Exec(ctx, `
		INSERT INTO reading_history (owner_id, language, book_id, completed_at, completion_source, device_id, document_digest, status_report_id)
		VALUES($1, 'de', $2, now(), 'device', $3, 'retainedstatus', $4)`, owner.ID, book.ID, device.ID, statusReportID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO page_visits (owner_id, document_digest, device_id, page, total_pages, started_at, duration_seconds)
		VALUES($1, 'retainedstatus', $2, 1, 100, now(), 600)`, owner.ID, device.ID)
	require.NoError(t, err)

	// The pre-drop schema still has the stored disposition and role rows.
	_, err = pool.Exec(ctx, `INSERT INTO book_dispositions(owner_id, book_id, disposition) VALUES($1, $2, 'to_read')`, owner.ID, book.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO primary_goals(owner_id, language, book_id) VALUES($1, 'de', $2)`, owner.ID, book.ID)
	require.NoError(t, err)

	migrateApplicationMigrationsToLatest(t, databaseURL)

	t.Run("the retired tables are dropped", func(t *testing.T) {
		for _, table := range []string{"book_dispositions", "primary_goals"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.False(t, present, "%s is dropped", table)
		}
	})
	t.Run("the Previously read completion survives", func(t *testing.T) {
		var completions int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2 AND completion_source='previously_read_import'`, owner.ID, book.ID).Scan(&completions))
		require.Equal(t, 1, completions)
		require.Equal(t, domain.ReadingCompletionPreviouslyRead, completion.Source)
	})
	t.Run("Reading membership survives", func(t *testing.T) {
		var memberships int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_membership WHERE owner_id=$1 AND book_id=$2 AND state='active'`, owner.ID, book.ID).Scan(&memberships))
		require.Equal(t, 1, memberships)
	})
	t.Run("the Boost survives", func(t *testing.T) {
		var boosts int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM study_boost WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.ID).Scan(&boosts))
		require.Equal(t, 1, boosts)
	})
	t.Run("the Device survives", func(t *testing.T) {
		var devices int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM devices WHERE owner_id=$1`, owner.ID).Scan(&devices))
		require.Equal(t, 1, devices)
	})
	t.Run("the Book status report survives", func(t *testing.T) {
		var reports int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM book_status_reports WHERE owner_id=$1 AND device_id=$2`, owner.ID, device.ID).Scan(&reports))
		require.Equal(t, 1, reports)
	})
	t.Run("the Page visit survives", func(t *testing.T) {
		var visits int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM page_visits WHERE owner_id=$1 AND document_digest='retainedstatus'`, owner.ID).Scan(&visits))
		require.Equal(t, 1, visits)
	})
	t.Run("the Device completion survives", func(t *testing.T) {
		var completions int
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT count(*) FROM reading_history
			 WHERE owner_id=$1 AND book_id=$2 AND completion_source='device' AND status_report_id=$3`,
			owner.ID, book.ID, statusReportID).Scan(&completions))
		require.Equal(t, 1, completions)
	})
	t.Run("the down script restores the empty tables", func(t *testing.T) {
		down, err := migrations.FS.ReadFile("000123_drop_book_dispositions_and_primary_goals.down.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(down))
		require.NoError(t, err)
		for _, table := range []string{"book_dispositions", "primary_goals"} {
			var present bool
			require.NoError(t, pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&present))
			require.True(t, present, "the down script restores %s empty", table)
		}
	})
}
