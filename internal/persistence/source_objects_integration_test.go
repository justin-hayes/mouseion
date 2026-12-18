//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSourceContentLivesInObjectStorage proves new source rows record the
// bucket key under sources/, while callers still read the same bytes through
// the public methods.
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
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content_object_key FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, material.ID).Scan(&materialKey))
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
	var revisionKeyStored, revisionDigest string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content_object_key, content_digest FROM source_content_revisions WHERE owner_id=$1 AND revision_id=$2`, owner.ID, revisionMaterial.ContentRevisionID).
		Scan(&revisionKeyStored, &revisionDigest))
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
