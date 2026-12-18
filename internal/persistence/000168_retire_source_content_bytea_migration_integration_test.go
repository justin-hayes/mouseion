//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retireSourceContentByteaMigration retires the inline bytea copy of source
// content (ADR 0199 §9, ticket #4217).
const retireSourceContentByteaMigration uint = 168

func sourceContentKey(hexDigit string) string {
	return "sources/" + strings.Repeat(hexDigit, 64)
}

// seedSourceContentByteaRow inserts one source material and its content
// revision at the pre-168 shape. An empty materialKey or revisionKey leaves
// that row's content_object_key NULL; the legacy digest version accepts any
// content_object_key.
func seedSourceContentByteaRow(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, identifier, materialKey, revisionKey string) (materialID, revisionID string) {
	t.Helper()
	content := []byte("legacy source bytes")
	digest := "legacy:" + identifier
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content, content_object_key, full_text)
VALUES ($1, 'de', $2, $2, 'text/plain', $3, $4, NULLIF($5, ''), $6)
RETURNING id::text`, owner, identifier, digest, content, materialKey, string(content)).Scan(&materialID))
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, content_object_key, full_text)
VALUES ($1, $2, 0, $3, $4, NULLIF($5, ''), $6)
RETURNING revision_id::text`, owner, materialID, digest, content, revisionKey, string(content)).Scan(&revisionID))
	return materialID, revisionID
}

func contentColumnPresent(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = 'public' AND table_name = $1 AND column_name = 'content')`, table).Scan(&present))
	return present
}

func columnNullable(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, column string) string {
	t.Helper()
	var nullable string
	require.NoError(t, pool.QueryRow(ctx, `
SELECT is_nullable FROM information_schema.columns
WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, table, column).Scan(&nullable))
	return nullable
}

func migrationConstraintExists(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, name string) bool {
	t.Helper()
	var exists bool
	require.NoError(t, pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conrelid = $1::regclass AND conname = $2)`, "public."+table, name).Scan(&exists))
	return exists
}

// TestRetireSourceContentByteaMigrationRefusesMissingReferences proves the
// guard rejects each table while a row has no content_object_key, naming the
// table and the missing count without changing the schema.
func TestRetireSourceContentByteaMigrationRefusesMissingReferences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("source_materials", func(t *testing.T) {
		databaseURL, pool := postgresBefore(t, ctx, retireSourceContentByteaMigration)
		owner := insertMigrationUser(t, ctx, pool, "retire-source-material-guard-owner")
		seedSourceContentByteaRow(t, ctx, pool, owner, "missing-material-a", "", sourceContentKey("a"))
		seedSourceContentByteaRow(t, ctx, pool, owner, "missing-material-b", "", sourceContentKey("b"))

		err := migrateApplicationTo(databaseURL, retireSourceContentByteaMigration)
		require.Error(t, err)
		require.ErrorContains(t, err, "source_materials.content_object_key 2 row(s)")
		require.ErrorContains(t, err, "source_content_revisions.content_object_key 0 row(s)")
		require.ErrorContains(t, err, "book_covers.bytes_object_key 0 row(s)")

		assert.True(t, contentColumnPresent(t, ctx, pool, "source_materials"), "the failed migration changes nothing")
		assert.True(t, contentColumnPresent(t, ctx, pool, "source_content_revisions"))
		assert.Equal(t, "YES", columnNullable(t, ctx, pool, "source_materials", "content_object_key"))
	})

	t.Run("source_content_revisions", func(t *testing.T) {
		databaseURL, pool := postgresBefore(t, ctx, retireSourceContentByteaMigration)
		owner := insertMigrationUser(t, ctx, pool, "retire-content-revision-guard-owner")
		seedSourceContentByteaRow(t, ctx, pool, owner, "missing-revision", sourceContentKey("a"), "")

		err := migrateApplicationTo(databaseURL, retireSourceContentByteaMigration)
		require.Error(t, err)
		require.ErrorContains(t, err, "source_materials.content_object_key 0 row(s)")
		require.ErrorContains(t, err, "source_content_revisions.content_object_key 1 row(s)")

		assert.True(t, contentColumnPresent(t, ctx, pool, "source_content_revisions"), "the failed migration changes nothing")
		assert.Equal(t, "YES", columnNullable(t, ctx, pool, "source_content_revisions", "content_object_key"))
	})

	t.Run("book_covers", func(t *testing.T) {
		databaseURL, pool := postgresBefore(t, ctx, retireSourceContentByteaMigration)
		store := openIntegrationStore(t, ctx, databaseURL)
		owner, err := store.CreateUser(ctx, "retire-source-cover-guard-owner")
		require.NoError(t, err)
		seedSourceContentByteaRow(t, ctx, pool, owner.ID, "referenced-source", sourceContentKey("a"), sourceContentKey("b"))
		bookID := seedCoverMigrationBook(t, ctx, store, owner.ID, "Cover without a reference")
		_, err = pool.Exec(ctx, `
INSERT INTO book_covers(owner_id, book_id, media_type, width, height, content_hash, bytes)
VALUES ($1, $2, 'image/png', 4, 6, 'cover-hash', $3)`, owner.ID, bookID, []byte("image"))
		require.NoError(t, err)

		err = migrateApplicationTo(databaseURL, retireSourceContentByteaMigration)
		require.Error(t, err, "a cover row without a reference refuses 168 before any source column is dropped")
		require.ErrorContains(t, err, "book_covers.bytes_object_key 1 row(s)")
		require.ErrorContains(t, err, "source_materials.content_object_key 0 row(s)")

		assert.True(t, contentColumnPresent(t, ctx, pool, "source_materials"), "the failed migration changes nothing")
		assert.True(t, contentColumnPresent(t, ctx, pool, "source_content_revisions"))
		assert.Equal(t, "YES", columnNullable(t, ctx, pool, "source_materials", "content_object_key"))
	})
}

// TestRetireSourceContentByteaMigrationRetiresColumnsAndReverses proves that
// once every row has a reference the migration applies, retires both bytea
// columns, keeps the references and rewrites checks and triggers, and that its
// down migration restores the nullable 167 columns and checks without
// recovering the dropped bytes.
func TestRetireSourceContentByteaMigrationRetiresColumnsAndReverses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := postgresBefore(t, ctx, retireSourceContentByteaMigration)
	owner := insertMigrationUser(t, ctx, pool, "retire-source-content-owner")
	materialID, revisionID := seedSourceContentByteaRow(t, ctx, pool, owner, "retired-source", "", "")

	err := migrateApplicationTo(databaseURL, retireSourceContentByteaMigration)
	require.Error(t, err, "the migration refuses while both rows lack a reference")
	require.ErrorContains(t, err, "source_materials")
	require.True(t, contentColumnPresent(t, ctx, pool, "source_materials"), "the refusal applies no DDL")

	materialKey, revisionKey := sourceContentKey("a"), sourceContentKey("b")
	_, err = pool.Exec(ctx, `UPDATE source_materials SET content_object_key = $3 WHERE owner_id = $1 AND id = $2`, owner, materialID, materialKey)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET content_object_key = $3 WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID, revisionKey)
	require.NoError(t, err)

	// The failed run left golang-migrate dirty at 168; clear it back to 167 and
	// run the migration again now that every row has a reference.
	forceApplicationMigration(t, databaseURL, int(retireSourceContentByteaMigration-1))
	moveApplicationMigrationsTo(t, databaseURL, retireSourceContentByteaMigration)

	t.Run("both bytea content columns are gone and the references are required", func(t *testing.T) {
		for _, table := range []string{"source_materials", "source_content_revisions"} {
			assert.False(t, contentColumnPresent(t, ctx, pool, table), table)
			assert.Equal(t, "NO", columnNullable(t, ctx, pool, table, "content_object_key"), table)
		}
		var gotMaterialKey, gotRevisionKey string
		require.NoError(t, pool.QueryRow(ctx, `SELECT content_object_key FROM source_materials WHERE owner_id = $1 AND id = $2`, owner, materialID).Scan(&gotMaterialKey))
		require.NoError(t, pool.QueryRow(ctx, `SELECT content_object_key FROM source_content_revisions WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID).Scan(&gotRevisionKey))
		assert.Equal(t, materialKey, gotMaterialKey)
		assert.Equal(t, revisionKey, gotRevisionKey)
	})

	t.Run("the content-presence checks are dropped and the digest check reads the object key", func(t *testing.T) {
		assert.False(t, migrationConstraintExists(t, ctx, pool, "source_materials", "source_materials_content_present_check"))
		assert.False(t, migrationConstraintExists(t, ctx, pool, "source_content_revisions", "source_content_revisions_content_present_check"))
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_content_revisions", "source_content_revisions_check"))

		validKey := sourceContentKey("c")
		_, err := pool.Exec(ctx, `
INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
VALUES ($1, $2, 1, $3, $4, 'valid version one')`, owner, materialID, "sha256:"+strings.Repeat("c", 64), validKey)
		require.NoError(t, err, "a version 1 digest matching the object key is accepted")

		_, err = pool.Exec(ctx, `
INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
VALUES ($1, $2, 1, $3, $4, 'mismatched version one')`, owner, materialID, "sha256:"+strings.Repeat("d", 64), validKey)
		require.ErrorContains(t, err, "source_content_revisions_check")
	})

	t.Run("both triggers are valid without the dropped content column", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE source_materials SET full_text = 'changed' WHERE owner_id = $1 AND id = $2`, owner, materialID)
		require.ErrorContains(t, err, "immutable")
		_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET full_text = 'changed' WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID)
		require.ErrorContains(t, err, "immutable")
	})

	t.Run("neither object reference can be replaced", func(t *testing.T) {
		otherKey := sourceContentKey("e")
		_, err := pool.Exec(ctx, `UPDATE source_materials SET content_object_key = $3 WHERE owner_id = $1 AND id = $2`, owner, materialID, otherKey)
		require.ErrorContains(t, err, "immutable")
		_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET content_object_key = $3 WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID, otherKey)
		require.ErrorContains(t, err, "immutable")
	})

	t.Run("permitted updates still apply", func(t *testing.T) {
		_, err := pool.Exec(ctx, `UPDATE source_materials SET title = 'Renamed' WHERE owner_id = $1 AND id = $2`, owner, materialID)
		require.NoError(t, err, "metadata outside the content stays editable")
		_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET document_digest = $3 WHERE owner_id = $1 AND revision_id = $2 AND document_digest IS NULL`, owner, revisionID, strings.Repeat("f", 32))
		require.NoError(t, err, "an empty document_digest can still be filled")
		var digest string
		require.NoError(t, pool.QueryRow(ctx, `SELECT document_digest FROM source_content_revisions WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID).Scan(&digest))
		assert.Equal(t, strings.Repeat("f", 32), digest)
	})

	t.Run("the down migration restores nullable columns and checks without data", func(t *testing.T) {
		moveApplicationMigrationsTo(t, databaseURL, retireSourceContentByteaMigration-1)
		for _, table := range []string{"source_materials", "source_content_revisions"} {
			assert.True(t, contentColumnPresent(t, ctx, pool, table), table)
			assert.Equal(t, "YES", columnNullable(t, ctx, pool, table, "content"), table)
			assert.Equal(t, "YES", columnNullable(t, ctx, pool, table, "content_object_key"), table)
		}
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_materials", "source_materials_content_present_check"))
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_materials", "source_materials_content_object_key_check"))
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_content_revisions", "source_content_revisions_content_present_check"))
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_content_revisions", "source_content_revisions_content_object_key_check"))
		assert.True(t, migrationConstraintExists(t, ctx, pool, "source_content_revisions", "source_content_revisions_check"))

		var materialKeyAfter, revisionKeyAfter string
		var materialContentNull, revisionContentNull bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT content_object_key, content IS NULL FROM source_materials WHERE owner_id = $1 AND id = $2`, owner, materialID).Scan(&materialKeyAfter, &materialContentNull))
		require.NoError(t, pool.QueryRow(ctx, `SELECT content_object_key, content IS NULL FROM source_content_revisions WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID).Scan(&revisionKeyAfter, &revisionContentNull))
		assert.Equal(t, materialKey, materialKeyAfter, "the references are preserved")
		assert.Equal(t, revisionKey, revisionKeyAfter)
		assert.True(t, materialContentNull, "the down migration cannot restore dropped bytes")
		assert.True(t, revisionContentNull)

		_, err := pool.Exec(ctx, `UPDATE source_materials SET content = 'restored bytes' WHERE owner_id = $1 AND id = $2`, owner, materialID)
		require.ErrorContains(t, err, "immutable", "the restored trigger compares content again")
		_, err = pool.Exec(ctx, `UPDATE source_content_revisions SET content = 'restored bytes' WHERE owner_id = $1 AND revision_id = $2`, owner, revisionID)
		require.ErrorContains(t, err, "immutable")
	})
}
