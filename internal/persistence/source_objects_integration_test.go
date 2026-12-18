//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSourceContentLivesInObjectStorage proves new source rows record the
// bucket key under sources/ and leave the bytea column empty, while callers
// still read the same bytes through the public methods.
func TestSourceContentLivesInObjectStorage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	store := openIntegrationStoreWithObjectStore(t, ctx, integrationDatabase(t, ctx), objects)
	owner, err := store.CreateUser(ctx, "source-objects")
	require.NoError(t, err)

	content := []byte("source material bytes")
	material, err := store.PutSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "material", Title: "Material",
		MediaType: "text/plain", ContentHash: "material-hash", Content: content, FullText: string(content),
	})
	require.NoError(t, err)
	assert.Equal(t, content, material.Content)
	key := sourceContentObjectKey(content)
	var materialKey string
	var materialContentNull bool
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content IS NULL, content_object_key FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, material.ID).Scan(&materialContentNull, &materialKey))
	assert.True(t, materialContentNull, "new rows store only the reference")
	assert.Equal(t, key, materialKey)
	stored, err := objects.Get(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, content, stored)

	extracted := []byte("text")
	revisionMaterial, err := store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "revision", Title: "Revision",
		MediaType: "application/epub+zip", Content: extracted, FullText: "text",
	}, extractedUnitsFixture(), domain.SnapshotStructure{})
	require.NoError(t, err)
	assert.Equal(t, extracted, revisionMaterial.Content)
	revisionKey := sourceContentObjectKey(extracted)
	var revisionContentNull bool
	var revisionKeyStored, revisionDigest string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content IS NULL, content_object_key, content_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`, owner.ID, revisionMaterial.ContentRevisionID).
		Scan(&revisionContentNull, &revisionKeyStored, &revisionDigest))
	assert.True(t, revisionContentNull, "new revisions store only the reference")
	assert.Equal(t, revisionKey, revisionKeyStored)
	sum := sha256.Sum256(extracted)
	assert.Equal(t, "sha256:"+hex.EncodeToString(sum[:]), revisionDigest)
	revisionStored, err := objects.Get(ctx, revisionKey)
	require.NoError(t, err)
	assert.Equal(t, extracted, revisionStored)
	gotRevision, err := store.GetSourceContentRevisionContent(ctx, owner.ID, revisionMaterial.ContentRevisionID)
	require.NoError(t, err)
	assert.Equal(t, extracted, gotRevision)
}

// TestSourceContentWriteRollbackLeavesNoReference drops the snapshot table so
// the write fails after the object is put, and proves the transaction leaves
// no committed row or reference while the object is only an orphan.
func TestSourceContentWriteRollbackLeavesNoReference(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	store := openIntegrationStoreWithObjectStore(t, ctx, integrationDatabase(t, ctx), objects)
	owner, err := store.CreateUser(ctx, "source-rollback")
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `DROP TABLE source_material_unit_snapshots CASCADE`)
	require.NoError(t, err)

	content := []byte("text")
	_, err = store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "rolled-back", Title: "Rolled back",
		MediaType: "application/epub+zip", Content: content, FullText: "text",
	}, extractedUnitsFixture(), domain.SnapshotStructure{})
	require.Error(t, err)

	var materials, revisions, referenced int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_materials WHERE owner_id=$1`, owner.ID).Scan(&materials))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_content_revisions WHERE owner_id=$1`, owner.ID).Scan(&revisions))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT (SELECT count(*) FROM source_materials WHERE owner_id=$1 AND content_object_key IS NOT NULL) + (SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND content_object_key IS NOT NULL)`, owner.ID).Scan(&referenced))
	assert.Zero(t, materials, "the rolled-back write committed no source material")
	assert.Zero(t, revisions, "the rolled-back write committed no content revision")
	assert.Zero(t, referenced, "no row references an object after rollback")
	_, err = objects.Head(ctx, sourceContentObjectKey(content))
	require.NoError(t, err, "the object written before the failed commit may remain for the sweep")
}

// TestSourceReadsReportMissingObject removes a referenced object and proves
// every persistence read returns the object-store error, never empty bytes.
func TestSourceReadsReportMissingObject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	store := openIntegrationStoreWithObjectStore(t, ctx, integrationDatabase(t, ctx), objects)
	owner, err := store.CreateUser(ctx, "source-missing-object")
	require.NoError(t, err)
	content := []byte("epub bytes")
	source, err := store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "de", SourceIdentifier: "missing-object", Title: "Missing object",
		MediaType: "application/epub+zip", Content: content, FullText: "text",
	}, extractedUnitsFixture(), domain.SnapshotStructure{})
	require.NoError(t, err)
	key := sourceContentObjectKey(content)
	require.NoError(t, objects.Delete(ctx, key))

	t.Run("GetSourceMaterial", func(t *testing.T) {
		_, err := store.GetSourceMaterial(ctx, owner.ID, source.ID)
		require.Error(t, err)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})
	t.Run("FindSourceMaterialForAcquisition", func(t *testing.T) {
		_, found, err := store.FindSourceMaterialForAcquisition(ctx, owner.ID, source.SourceIdentifier, source.ContentHash)
		require.Error(t, err)
		assert.False(t, found)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})
	t.Run("GetSourceContentRevisionContent", func(t *testing.T) {
		_, err := store.GetSourceContentRevisionContent(ctx, owner.ID, source.ContentRevisionID)
		require.Error(t, err)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})
	t.Run("SourceStructureAdoptionSource", func(t *testing.T) {
		_, err := store.SourceStructureAdoptionSource(ctx, owner.ID, source.ID)
		require.Error(t, err)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})
}

// failPutStore fails Put calls after a limit, so a backfill test can stop
// part-way through and rerun.
type failPutStore struct {
	objectstore.Store
	failAfter int
	puts      int
}

func (s *failPutStore) Put(ctx context.Context, key string, data []byte) error {
	s.puts++
	if s.failAfter > 0 && s.puts > s.failAfter {
		return errors.New("injected object store failure")
	}
	return s.Store.Put(ctx, key, data)
}

// TestSourceContentObjectKeyMigrationReversesCleanly runs the 000165 down and
// up scripts against an empty schema, so the down migration stays a development
// convenience that restores the 000164 shape and the up migration reapplies.
func TestSourceContentObjectKeyMigrationReversesCleanly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := postgresAt(t, ctx, 165)

	objectKeyColumns := func() int {
		t.Helper()
		var count int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name IN ('source_materials', 'source_content_revisions') AND column_name='content_object_key'`).Scan(&count))
		return count
	}
	contentNullable := func(table string) string {
		t.Helper()
		var nullable string
		require.NoError(t, pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns WHERE table_schema='public' AND table_name=$1 AND column_name='content'`, table).Scan(&nullable))
		return nullable
	}
	require.Equal(t, 2, objectKeyColumns())
	require.Equal(t, "YES", contentNullable("source_materials"))
	require.Equal(t, "YES", contentNullable("source_content_revisions"))

	moveApplicationMigrationsTo(t, url, 164)
	assert.Zero(t, objectKeyColumns(), "the down migration drops the reference columns")
	assert.Equal(t, "NO", contentNullable("source_materials"), "the down migration restores NOT NULL")
	assert.Equal(t, "NO", contentNullable("source_content_revisions"))

	moveApplicationMigrationsTo(t, url, 165)
	assert.Equal(t, 2, objectKeyColumns(), "the up migration restores the reference columns")
	assert.Equal(t, "YES", contentNullable("source_materials"))
	assert.Equal(t, "YES", contentNullable("source_content_revisions"))
}

// TestBackfillSourceContent seeds bytea-only source rows, interrupts the
// backfill after the first object, then completes it and proves a rerun changes
// nothing while the bytea content stays untouched.
func TestBackfillSourceContent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	objects := testutil.Garage(t, ctx).Store(t)
	wrapped := &failPutStore{Store: objects, failAfter: 1}
	store := openIntegrationStoreWithObjectStore(t, ctx, integrationDatabase(t, ctx), wrapped)
	owner, err := store.CreateUser(ctx, "source-backfill")
	require.NoError(t, err)

	materials := [][]byte{[]byte("first material"), []byte("second material")}
	revisionContent := map[string][]byte{
		"v1":     []byte("revision one bytes"),
		"legacy": []byte("legacy revision bytes"),
	}
	insertMaterial := func(identifier string, content []byte) string {
		t.Helper()
		var id string
		require.NoError(t, store.Pool().QueryRow(ctx, `INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content, full_text)
			VALUES ($1, 'de', $2, $2, 'text/plain', $3, $4, $5) RETURNING id::text`,
			owner.ID, identifier, "legacy:"+identifier, content, string(content)).Scan(&id))
		return id
	}
	materialIDs := []string{
		insertMaterial("backfill-a", materials[0]),
		insertMaterial("backfill-b", materials[1]),
	}
	var revisionV1, revisionLegacy string
	sum := sha256.Sum256(revisionContent["v1"])
	v1Digest := "sha256:" + hex.EncodeToString(sum[:])
	require.NoError(t, store.Pool().QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
		VALUES ($1, $2, 1, $3, $4, 'revision one') RETURNING revision_id::text`,
		owner.ID, materialIDs[0], v1Digest, revisionContent["v1"]).Scan(&revisionV1))
	require.NoError(t, store.Pool().QueryRow(ctx, `INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
		VALUES ($1, $2, 0, 'legacy:old', $3, 'legacy revision') RETURNING revision_id::text`,
		owner.ID, materialIDs[1], revisionContent["legacy"]).Scan(&revisionLegacy))

	// The first run stops on the second material after the first material was
	// copied and referenced.
	report, err := store.BackfillSourceContent(ctx)
	require.ErrorContains(t, err, "injected object store failure")
	assert.Equal(t, 1, report.SourceMaterialsCopied)
	assert.Zero(t, report.ContentRevisionsCopied)
	var referencedMaterials, referencedRevisions int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_materials WHERE owner_id=$1 AND content_object_key IS NOT NULL`, owner.ID).Scan(&referencedMaterials))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_content_revisions WHERE owner_id=$1 AND content_object_key IS NOT NULL`, owner.ID).Scan(&referencedRevisions))
	assert.Equal(t, 1, referencedMaterials)
	assert.Zero(t, referencedRevisions)

	// A second run resumes the remaining rows and completes.
	wrapped.failAfter = 0
	report, err = store.BackfillSourceContent(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, report.SourceMaterialsCopied)
	assert.Equal(t, 2, report.ContentRevisionsCopied)
	putsAfterComplete := wrapped.puts

	var materialStoredKey string
	var materialContent []byte
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content, content_object_key FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, materialIDs[0]).Scan(&materialContent, &materialStoredKey))
	assert.Equal(t, sourceContentObjectKey(materials[0]), materialStoredKey)
	assert.Equal(t, materials[0], materialContent, "backfill leaves the bytea content untouched")
	got, err := objects.Get(ctx, materialStoredKey)
	require.NoError(t, err)
	assert.Equal(t, materials[0], got)

	var revisionStoredKey, revisionDigest string
	var revisionStoredContent []byte
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content, content_object_key, content_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`, owner.ID, revisionV1).
		Scan(&revisionStoredContent, &revisionStoredKey, &revisionDigest))
	assert.Equal(t, revisionContent["v1"], revisionStoredContent, "backfill leaves the bytea content untouched")
	assert.Equal(t, "sources/"+strings.TrimPrefix(revisionDigest, "sha256:"), revisionStoredKey, "the object digest matches content_digest")
	gotRevision, err := objects.Get(ctx, revisionStoredKey)
	require.NoError(t, err)
	assert.Equal(t, revisionContent["v1"], gotRevision)

	var legacyStoredKey string
	var legacyStoredContent []byte
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content, content_object_key FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`, owner.ID, revisionLegacy).
		Scan(&legacyStoredContent, &legacyStoredKey))
	assert.Equal(t, revisionContent["legacy"], legacyStoredContent)
	assert.Equal(t, sourceContentObjectKey(revisionContent["legacy"]), legacyStoredKey)
	gotLegacy, err := objects.Get(ctx, legacyStoredKey)
	require.NoError(t, err)
	assert.Equal(t, revisionContent["legacy"], gotLegacy)

	// A completed run changes nothing and puts no object again.
	report, err = store.BackfillSourceContent(ctx)
	require.NoError(t, err)
	assert.Zero(t, report.SourceMaterialsCopied)
	assert.Zero(t, report.ContentRevisionsCopied)
	assert.Equal(t, putsAfterComplete, wrapped.puts)
}
