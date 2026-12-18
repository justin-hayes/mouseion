//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/require"
)

const (
	documentDigestStructuralMigration = 84
	documentDigestBackfillMigration   = 85
)

// zipMagicPadded returns n bytes that start with the ZIP magic, so a revision
// of it is an EPUB for the backfill and large enough to span many samples.
func zipMagicPadded(seed, n int) []byte {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte((i*131 + seed*17 + i/251) & 0xff)
	}
	copy(data, []byte{0x50, 0x4b, 0x03, 0x04})
	return data
}

// TestDocumentDigestBackfillFillsOnlyCertainCatalogRevisions seeds every shape
// of existing revision at the structural migration, runs the backfill, and
// proves that a revision holding the Catalog file gets the Go writer's digest
// while slimmed, ambiguous and non-EPUB revisions stay NULL (ADR 0142).
func TestDocumentDigestBackfillFillsOnlyCertainCatalogRevisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresAt(t, ctx, documentDigestStructuralMigration)
	store := openIntegrationStore(t, ctx, databaseURL)
	// The current snapshot writer names the matched convention columns that
	// migration 167 introduces, which this earlier schema does not have yet.
	addMatchedConventionSnapshotColumns(t, ctx, pool)
	owner, err := store.CreateUser(ctx, "document-digest-backfill")
	require.NoError(t, err)

	faust := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	extraction, err := epub.ExtractV2(faust)
	require.NoError(t, err)

	seed := func(identifier, mediaType string, content []byte) domain.SourceMaterial {
		sum := sha256.Sum256(content)
		digest := "sha256:" + hex.EncodeToString(sum[:])
		var sourceID, revision string
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_materials(owner_id,language,source_identifier,title,media_type,content_hash,content,full_text)
			VALUES($1,'de',$2,$2,$3,$4,$5,$6)
			ON CONFLICT(owner_id, source_identifier) DO UPDATE SET
			  language = excluded.language, title = excluded.title, media_type = excluded.media_type
			RETURNING id::text`,
			owner.ID, identifier, mediaType, digest, content, extraction.Book.FullText).Scan(&sourceID))
		require.NoError(t, pool.QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id,source_material_id,digest_version,content_digest,content,full_text)
			VALUES($1,$2,1,$3,$4,$5) RETURNING revision_id::text`,
			owner.ID, sourceID, digest, content, extraction.Book.FullText).Scan(&revision))
		_, err := pool.Exec(ctx, `UPDATE source_materials SET current_content_revision_id=$3 WHERE owner_id=$1 AND id=$2`, owner.ID, sourceID, revision)
		require.NoError(t, err)
		return domain.SourceMaterial{ID: sourceID, OwnerID: owner.ID, Language: "de", SourceIdentifier: identifier, Title: identifier, MediaType: mediaType, ContentHash: digest, Content: content, FullText: extraction.Book.FullText}
	}
	history := func(source domain.SourceMaterial, details map[string]any) {
		details["source_material_id"] = source.ID
		encoded, err := json.Marshal(details)
		require.NoError(t, err)
		_, err = store.PutProcessingHistory(ctx, domain.ProcessingHistory{OwnerID: owner.ID, Operation: "epub.import", Status: "complete", Details: encoded})
		require.NoError(t, err)
	}
	const epubType = "application/epub+zip"

	// Large, so the sample offsets past the first few are exercised.
	large := zipMagicPadded(1, 5<<20)
	short := zipMagicPadded(2, 700)
	preCatalog := seed("pre-0109-large", epubType, large)
	history(preCatalog, map[string]any{})
	directShort := seed("direct-short", epubType, short)
	history(directShort, map[string]any{})
	unslimmedContent := zipMagicPadded(3, 300_000)
	unslimmed := seed("unslimmed", epubType, unslimmedContent)
	history(seed("cut-short", epubType, zipMagicPadded(9, 263_000)), map[string]any{})
	history(seed("on-offset", epubType, zipMagicPadded(10, 4096)), map[string]any{})
	history(unslimmed, map[string]any{"catalog_digest": domain.EPUBContentDigest(unslimmedContent), "removed_items": []any{}})

	slimmedContent := zipMagicPadded(4, 200_000)
	history(seed("slimmed", epubType, slimmedContent), map[string]any{"catalog_digest": domain.EPUBContentDigest(zipMagicPadded(5, 900_000)), "removed_items": []any{map[string]any{"path": "OPS/images/cover.jpg"}}})

	seed("classical", domain.ImportedSourceMediaType, []byte("Unit text, not a ZIP."))
	ambiguous := seed("ambiguous", epubType, zipMagicPadded(6, 5000))
	history(ambiguous, map[string]any{})
	sibling := zipMagicPadded(7, 6000)
	_, err = pool.Exec(ctx, `
		INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
		VALUES ($1, $2, 1, $3, $4, '')`, owner.ID, ambiguous.ID, domain.EPUBContentDigest(sibling), sibling)
	require.NoError(t, err)
	seed("no-history", epubType, zipMagicPadded(8, 4000))

	// A source acquired before ADR 0109 and then re-acquired after it, once the
	// Catalog file had changed: the first revision's history names no
	// catalog_digest, the second's is slimmed. History names a source, not a
	// revision, so neither can be matched with certainty.
	reacquiredFirst := zipMagicPadded(11, 8000)
	reacquiredSecond := zipMagicPadded(12, 7000)
	history(seed("reacquired", epubType, reacquiredFirst), map[string]any{})
	history(seed("reacquired", epubType, reacquiredSecond), map[string]any{"catalog_digest": domain.EPUBContentDigest(zipMagicPadded(13, 9000)), "removed_items": []any{map[string]any{"path": "OPS/images/cover.jpg"}}})

	digests := func() map[string]*string {
		rows, err := pool.Query(ctx, `
			SELECT s.source_identifier, r.document_digest
			FROM source_content_revisions r
			JOIN source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
			WHERE r.owner_id = $1 AND s.source_identifier <> 'reacquired' AND s.source_identifier <> 'ambiguous'`, owner.ID)
		require.NoError(t, err)
		defer rows.Close()
		out := map[string]*string{}
		for rows.Next() {
			var identifier string
			var digest *string
			require.NoError(t, rows.Scan(&identifier, &digest))
			out[identifier] = digest
		}
		require.NoError(t, rows.Err())
		return out
	}
	digestOfContent := func(content []byte) *string {
		var digest *string
		require.NoError(t, pool.QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id = $1 AND content = $2`, owner.ID, content).Scan(&digest))
		return digest
	}
	t.Run("starts with no digest anywhere", func(t *testing.T) {
		for identifier, digest := range digests() {
			require.Nil(t, digest, identifier)
		}
	})

	moveApplicationMigrationsTo(t, databaseURL, documentDigestBackfillMigration)
	got := digests()
	for identifier, content := range map[string][]byte{
		"pre-0109-large": large, "direct-short": short, "unslimmed": unslimmedContent,
		"cut-short": zipMagicPadded(9, 263_000), "on-offset": zipMagicPadded(10, 4096),
	} {
		t.Run("fills "+identifier+" with the Go writer's digest", func(t *testing.T) {
			require.NotNil(t, got[identifier])
			require.Equal(t, download.PartialMD5Of(content), *got[identifier], "the SQL digest differs from the Go writer's")
		})
	}
	for _, identifier := range []string{"slimmed", "classical", "no-history"} {
		t.Run("leaves "+identifier+" without a digest", func(t *testing.T) {
			require.Nil(t, got[identifier])
		})
	}
	t.Run("leaves every revision of a source with two ZIP revisions without a digest", func(t *testing.T) {
		require.Nil(t, digestOfContent(zipMagicPadded(6, 5000)))
		require.Nil(t, digestOfContent(sibling))
	})
	t.Run("leaves a source acquired before ADR 0109 and re-acquired after it without a digest", func(t *testing.T) {
		require.Nil(t, digestOfContent(reacquiredFirst))
		require.Nil(t, digestOfContent(reacquiredSecond))
	})
	t.Run("is idempotent", func(t *testing.T) {
		statement, err := migrations.FS.ReadFile("000085_content_revision_document_digest_backfill.up.sql")
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(statement))
		require.NoError(t, err)
		require.Equal(t, got, digests())
	})
	t.Run("leaves nothing the rule allows still empty", func(t *testing.T) {
		var remaining int
		require.NoError(t, pool.QueryRow(ctx, completionCheck(t)).Scan(&remaining))
		require.Zero(t, remaining)
	})
	t.Run("cannot change a recorded digest afterwards", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE source_content_revisions SET document_digest = $2 WHERE owner_id = $1 AND content = $3`, owner.ID, "00000000000000000000000000000000", short)
		require.Error(t, err, "the trigger forbids changing a recorded digest")
	})
}

// completionCheck extracts the migration header's completion query, so the
// documented check is the one that runs.
func completionCheck(t *testing.T) string {
	t.Helper()
	file, err := migrations.FS.ReadFile("000085_content_revision_document_digest_backfill.up.sql")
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
