//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

const (
	documentDigestSetStructuralMigration = 108
	documentDigestSetBackfillMigration   = 109
	documentDigestSetBackfillFile        = "000109_content_revision_document_digest_set_backfill.up.sql"
)

// TestDocumentDigestSetBackfillFillsTheSetFromRevisionsAndLibraryFiles seeds
// every shape of revision and Library file at the structural migration, runs the
// data-only backfill, and proves which set rows it writes and that it touches
// nothing else (ADR 0149).
func TestDocumentDigestSetBackfillFillsTheSetFromRevisionsAndLibraryFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, documentDigestSetStructuralMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	// The current snapshot writer names the matched convention columns that
	// migration 167 introduces, which this earlier schema does not have yet.
	addMatchedConventionSnapshotColumns(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "document-digest-set-backfill")
	require.NoError(t, err)

	extraction, err := epub.ExtractV2(testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt")))
	require.NoError(t, err)

	var libraryID string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO calibre_libraries(owner_id, name, username, key_hash) VALUES ($1, 'Shelf', 'shelf-1', 'hash') RETURNING id::text`, owner.ID).Scan(&libraryID))

	const (
		catalogOnly   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		sameAsLibrary = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		differing     = "cccccccccccccccccccccccccccccccc"
		libraryOwn    = "dddddddddddddddddddddddddddddddd"
		pendingOnly   = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
		noRevisionHas = "ffffffffffffffffffffffffffffffff"
		pendingSame   = "99999999999999999999999999999999"
	)
	type seeded struct{ revision, book string }
	// seed makes a Book, its source material and one revision. revisionDigest
	// "" leaves the revision without a digest; libraryDigest "" adds no
	// Library file; state is the Library file's state.
	seed := func(ownerID, identifier, revisionDigest, libraryDigest, state string) seeded {
		var book string
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO books(owner_id, title, metadata_provenance, language_state, language_tag)
			VALUES ($1, $2, 'catalog_sync', 'chosen', 'de') RETURNING id::text`, ownerID, identifier).Scan(&book))
		content := zipMagicPadded(len(identifier), 4000)
		sum := sha256.Sum256(content)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		var sourceID, revision string
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content, full_text)
			VALUES ($1, 'de', $2, $2, 'application/epub+zip', $3, $4, $5) RETURNING id::text`,
			ownerID, identifier, digest, content, extraction.Book.FullText).Scan(&sourceID))
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
			VALUES ($1, $2, 1, $3, $4, $5) RETURNING revision_id::text`,
			ownerID, sourceID, digest, content, extraction.Book.FullText).Scan(&revision))
		_, err := pool.Exec(ctx, `UPDATE source_materials SET book_id = $3, current_content_revision_id = $4 WHERE owner_id = $1 AND id = $2`, ownerID, sourceID, book, revision)
		require.NoError(t, err)
		if revisionDigest != "" {
			_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET document_digest = $3 WHERE owner_id = $1 AND revision_id = $2`, ownerID, revision, revisionDigest)
			require.NoError(t, err)
		}
		if libraryDigest != "" {
			linked := any(revision)
			if state == "pending" {
				linked = nil
			}
			_, err = pool.Exec(ctx, `INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id)
				VALUES ($1, $2, $3, repeat('a', 64), $4, 10, $5, $6)`, ownerID, book, state, libraryDigest, libraryID, linked)
			require.NoError(t, err)
		}
		return seeded{revision: revision, book: book}
	}
	catalog := seed(owner.ID, "catalog", catalogOnly, "", "")
	none := seed(owner.ID, "none", "", "", "")
	same := seed(owner.ID, "same", sameAsLibrary, sameAsLibrary, "current")
	differs := seed(owner.ID, "differs", differing, libraryOwn, "current")
	pending := seed(owner.ID, "pending", "", pendingOnly, "pending")
	pendingSameFile := seed(owner.ID, "pending-same", pendingSame, pendingSame, "pending")
	libraryOnly := seed(owner.ID, "library-only", "", noRevisionHas, "current")

	// A second owner with a revision of the same digest as owner one's Library
	// file, and no Library file of their own.
	other, err := store.CreateUser(ctx, "document-digest-set-other")
	require.NoError(t, err)
	otherOwner := seed(other.ID, "other-owner", sameAsLibrary, "", "")

	// Rows the backfill must leave alone.
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "palma-set", "hash")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO document_links(owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'automatic')`, owner.ID, catalogOnly, catalog.book)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
		VALUES ($1, $2, 'progress_sync', 0.2, now(), $3, $4, '/body/DocFragment[1]/body/p[1]/text().0')`, owner.ID, catalog.book, device.ID, catalogOnly)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO kosync_documents(owner_id, document_digest, progress, percentage, device, device_id, device_ref, pushed_at)
		VALUES ($1, $2, 'p', 0.5, 'Palma', 'palma', $3, now())`, owner.ID, catalogOnly, device.ID)
	require.NoError(t, err)

	// snapshot renders every row of the tables the backfill must not touch.
	snapshot := func() string {
		var out string
		require.NoError(t, pool.QueryRow(ctx, `SELECT concat_ws('|',
			(SELECT COALESCE(string_agg(l::text, ',' ORDER BY l::text), '') FROM document_links l),
			(SELECT COALESCE(string_agg(p::text, ',' ORDER BY p::text), '') FROM reading_position_reports p),
			(SELECT COALESCE(string_agg(a::text, ',' ORDER BY a::text), '') FROM reading_position_anchors a),
			(SELECT COALESCE(string_agg(k::text, ',' ORDER BY k::text), '') FROM kosync_documents k),
			(SELECT COALESCE(string_agg(r.revision_id::text || coalesce(r.document_digest, '-'), ',' ORDER BY r.revision_id), '') FROM source_content_revisions r))`).Scan(&out))
		return out
	}
	set := func() map[string]string {
		rows, err := pool.Query(ctx, `SELECT revision_id::text || ':' || document_digest, origin FROM source_content_revision_document_digests WHERE owner_id = $1`, owner.ID)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var key, origin string
			require.NoError(t, rows.Scan(&key, &origin))
			out[key] = origin
		}
		require.NoError(t, rows.Err())
		return out
	}
	before := snapshot()
	require.Empty(t, set())

	moveApplicationMigrationsTo(t, databaseURL, documentDigestSetBackfillMigration)
	got := set()

	t.Run("a revision with a digest gets one catalog_file row", func(t *testing.T) {
		require.Equal(t, "catalog_file", got[catalog.revision+":"+catalogOnly])
	})
	t.Run("a revision without a digest gets no row", func(t *testing.T) {
		for key := range got {
			require.False(t, strings.HasPrefix(key, none.revision+":"), key)
		}
	})
	t.Run("a revision whose digest a Library file of the Book records gets a library_file row", func(t *testing.T) {
		require.Equal(t, "library_file", got[same.revision+":"+sameAsLibrary])
	})
	t.Run("a current Library file with a different digest adds a second library_file row", func(t *testing.T) {
		require.Equal(t, "catalog_file", got[differs.revision+":"+differing])
		require.Equal(t, "library_file", got[differs.revision+":"+libraryOwn])
	})
	t.Run("a current Library file on a revision without a digest adds its own row", func(t *testing.T) {
		require.Equal(t, "library_file", got[libraryOnly.revision+":"+noRevisionHas])
	})
	t.Run("a pending Library file recording the revision's digest makes it library_file", func(t *testing.T) {
		require.Equal(t, "library_file", got[pendingSameFile.revision+":"+pendingSame])
	})
	t.Run("another owner's Library file does not make a revision library_file", func(t *testing.T) {
		var origin string
		require.NoError(t, pool.QueryRow(ctx, `SELECT origin FROM source_content_revision_document_digests WHERE owner_id = $1 AND revision_id = $2`, other.ID, otherOwner.revision).Scan(&origin))
		require.Equal(t, "catalog_file", origin)
	})
	t.Run("a pending Library file adds no row of its own", func(t *testing.T) {
		for key := range got {
			require.False(t, strings.HasPrefix(key, pending.revision+":"), key)
		}
	})
	t.Run("writes exactly those rows", func(t *testing.T) {
		require.Len(t, got, 6)
	})
	t.Run("running it again changes nothing", func(t *testing.T) {
		statement, err := migrations.FS.ReadFile(documentDigestSetBackfillFile)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(statement))
		require.NoError(t, err)
		require.Equal(t, got, set())
	})
	t.Run("leaves links, reports, anchors, kosync documents and revisions unchanged", func(t *testing.T) {
		require.Equal(t, before, snapshot())
	})
	t.Run("leaves nothing the rule wants still missing", func(t *testing.T) {
		var missing int
		require.NoError(t, pool.QueryRow(ctx, setBackfillCompletionCheck(t)).Scan(&missing))
		require.Zero(t, missing)
	})
}

// setBackfillCompletionCheck extracts the migration header's completion query,
// so the documented check is the one that runs.
func setBackfillCompletionCheck(t *testing.T) string {
	t.Helper()
	file, err := migrations.FS.ReadFile(documentDigestSetBackfillFile)
	require.NoError(t, err)
	var query []string
	capture := false
	for line := range strings.SplitSeq(string(file), "\n") {
		if strings.HasPrefix(line, "-- Completion check") {
			capture = true
			continue
		}
		if capture && strings.HasPrefix(line, "--   ") {
			query = append(query, strings.TrimPrefix(line, "--   "))
		}
	}
	require.NotEmpty(t, query, "the header has no completion check")
	return strings.Join(query, "\n")
}
