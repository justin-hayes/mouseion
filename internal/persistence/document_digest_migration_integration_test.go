//go:build integration

package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/migrations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	documentDigestStructuralMigration = 84
	documentDigestBackfillMigration   = 85
)

// migrateApplicationTo builds a database at the structural migration, before
// the backfill under test.
func migrateApplicationTo(databaseURL string, version uint) (err error) {
	source, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return err
	}
	m, err := migrate.NewWithSourceInstance("iofs", source, databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		sourceErr, databaseErr := m.Close()
		err = errors.Join(err, sourceErr, databaseErr)
	}()
	return m.Migrate(version)
}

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
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, func(url string) error {
		return migrateApplicationTo(url, documentDigestStructuralMigration)
	})
	store := openIntegrationStore(t, ctx, databaseURL)
	owner, err := store.CreateUser(ctx, "document-digest-backfill", false)
	require.NoError(t, err)

	faust := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	extraction, err := epub.ExtractV2(faust)
	require.NoError(t, err)

	seed := func(identifier, mediaType string, content []byte) domain.SourceMaterial {
		source, err := store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
			OwnerID: owner.ID, Language: "de", SourceIdentifier: identifier, Title: identifier,
			MediaType: mediaType, Content: content, FullText: extraction.Book.FullText,
		}, extraction.Book.ExtractedUnits, extraction.Structure)
		require.NoError(t, err)
		return source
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

	digests := func() map[string]*string {
		rows, err := pool.Query(ctx, `
			SELECT s.source_identifier, r.document_digest
			FROM source_content_revisions r
			JOIN source_materials s ON s.owner_id = r.owner_id AND s.id = r.source_material_id
			WHERE r.owner_id = $1 `, owner.ID)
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
	for identifier, digest := range digests() {
		require.Nil(t, digest, identifier)
	}

	moveApplicationMigrationsTo(t, databaseURL, documentDigestBackfillMigration)
	got := digests()
	for identifier, content := range map[string][]byte{
		"pre-0109-large": large, "direct-short": short, "unslimmed": unslimmedContent,
		"cut-short": zipMagicPadded(9, 263_000), "on-offset": zipMagicPadded(10, 4096),
	} {
		require.NotNil(t, got[identifier], identifier)
		assert.Equal(t, download.PartialMD5Of(content), *got[identifier], "the SQL digest of %s differs from the Go writer's", identifier)
	}
	var siblingDigest *string
	require.NoError(t, pool.QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id = $1 AND content = $2`, owner.ID, sibling).Scan(&siblingDigest))
	assert.Nil(t, siblingDigest, "a source with two ZIP revisions is ambiguous")
	for _, identifier := range []string{"slimmed", "classical", "ambiguous", "no-history"} {
		assert.Nil(t, got[identifier], "%s must stay without a digest", identifier)
	}

	// The backfill is idempotent: running its statement again changes nothing.
	statement, err := migrations.FS.ReadFile("000085_content_revision_document_digest_backfill.up.sql")
	require.NoError(t, err)
	_, err = pool.Exec(ctx, string(statement))
	require.NoError(t, err)
	assert.Equal(t, got, digests())

	// A recorded digest cannot be changed afterwards (the 000084 trigger).
	_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET document_digest = $2 WHERE owner_id = $1 AND content = $3`, owner.ID, "00000000000000000000000000000000", short)
	require.Error(t, err, "the trigger forbids changing a recorded digest")
}
