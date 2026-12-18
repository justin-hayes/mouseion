//go:build integration

package objectcleanup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func contentKey(prefix string, data []byte) string {
	sum := sha256.Sum256(data)
	return prefix + hex.EncodeToString(sum[:])
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type sweepFixture struct {
	ctx     context.Context
	store   *persistence.PostgresStore
	objects objectstore.Store
	ownerID string
}

func newSweepFixture(t *testing.T) *sweepFixture {
	t.Helper()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	objects := testutil.Garage(t, ctx).Store(t)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(objects))
	require.NoError(t, err)
	testutil.Cleanup(t, "sweep store", store.Close)
	owner, err := store.CreateUser(ctx, "sweep-owner")
	require.NoError(t, err)
	return &sweepFixture{ctx: ctx, store: store, objects: objects, ownerID: owner.ID}
}

func (f *sweepFixture) putObject(t *testing.T, key string, data []byte) {
	t.Helper()
	require.NoError(t, f.objects.Put(f.ctx, key, data))
}

func (f *sweepFixture) requireObject(t *testing.T, key string) {
	t.Helper()
	_, err := f.objects.Head(f.ctx, key)
	require.NoError(t, err, "object %s is kept", key)
}

func (f *sweepFixture) requireGone(t *testing.T, key string) {
	t.Helper()
	_, err := f.objects.Head(f.ctx, key)
	require.ErrorIs(t, err, objectstore.ErrNotFound, "object %s is deleted", key)
}

func TestSweepRemovesUnreferencedObjectsPastGraceAndKeepsReferencedAndYoungOnes(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	ctx := f.ctx

	// A referenced source material and a referenced content revision.
	materialContent := []byte("referenced source material")
	material, err := f.store.PutSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: f.ownerID, Language: "de", SourceIdentifier: "sweep-source", Title: "Sweep Source",
		MediaType: "text/plain", ContentHash: "sweep-source-hash", Content: materialContent, FullText: string(materialContent),
	})
	require.NoError(t, err)
	sourceMaterialKey := contentKey(objectstore.PrefixSources, materialContent)
	revisionContent := []byte("referenced source revision")
	revisionKey := contentKey(objectstore.PrefixSources, revisionContent)
	f.putObject(t, revisionKey, revisionContent)
	_, err = f.store.Pool().Exec(ctx, `
		INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
		VALUES($1, $2, 0, 'legacy:sweep-revision', $3, 'text')`, f.ownerID, material.ID, revisionKey)
	require.NoError(t, err)

	// A pushed Book with cover one and file one, then a second push with cover
	// two and file two: the first push's file and cover become unreferenced.
	library, err := f.store.CreateCalibreLibrary(ctx, f.ownerID, "Sweep Shelf", "sweep-shelf", "sweep-key-hash")
	require.NoError(t, err)
	firstFile := []byte("first library file")
	secondFile := []byte("second library file")
	firstFileKey := contentKey(objectstore.PrefixLibraryFiles, firstFile)
	secondFileKey := contentKey(objectstore.PrefixLibraryFiles, secondFile)
	f.putObject(t, firstFileKey, firstFile)
	coverOne, coverTwo := []byte("first cover image"), []byte("second cover image")
	coverOneKey := contentKey(objectstore.PrefixCovers, coverOne)
	coverTwoKey := contentKey(objectstore.PrefixCovers, coverTwo)
	firstPush := domain.CalibrePushBook{
		OwnerID: f.ownerID, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Sweep Book", Author: "Author", Language: "de",
		File: domain.LibraryFile{
			SHA256: sha256Hex(firstFile), DocumentDigest: download.PartialMD5Of(firstFile), Size: int64(len(firstFile)),
		},
		Cover: &domain.PushedCover{MediaType: "image/png", ContentHash: "cover-one-hash", Width: 2, Height: 2, Bytes: coverOne},
	}
	result, err := f.store.PushCalibreBook(ctx, firstPush)
	require.NoError(t, err)
	f.putObject(t, secondFileKey, secondFile)
	secondPush := firstPush
	secondPush.File = domain.LibraryFile{
		SHA256: sha256Hex(secondFile), DocumentDigest: download.PartialMD5Of(secondFile), Size: int64(len(secondFile)),
	}
	secondPush.Cover = &domain.PushedCover{MediaType: "image/png", ContentHash: "cover-two-hash", Width: 3, Height: 3, Bytes: coverTwo}
	second, err := f.store.PushCalibreBook(ctx, secondPush)
	require.NoError(t, err)
	assert.Equal(t, result.BookID, second.BookID)
	assert.Equal(t, domain.CalibrePushNewFile, second.Outcome)
	assert.Equal(t, sha256Hex(firstFile), second.SupersededSHA256)

	// Raw old unreferenced objects under all three prefixes.
	oldContents := map[string][]byte{
		objectstore.PrefixLibraryFiles: []byte("orphan library file"),
		objectstore.PrefixSources:      []byte("orphan source"),
		objectstore.PrefixCovers:       []byte("orphan cover"),
	}
	oldUnreferenced := make([]string, 0, len(sweepPrefixes))
	for _, prefix := range sweepPrefixes {
		key := contentKey(prefix, oldContents[prefix])
		f.putObject(t, key, oldContents[prefix])
		oldUnreferenced = append(oldUnreferenced, key)
	}

	// All objects written above are older than the grace period when the
	// clock is advanced by the grace period plus a minute.
	worker := &SweepWorker{
		Objects: f.objects, References: f.store,
		Clock: func() time.Time { return time.Now().Add(SweepGracePeriod + time.Minute) },
	}
	require.NoError(t, worker.Work(ctx, &river.Job[SweepArgs]{}))

	for _, key := range oldUnreferenced {
		f.requireGone(t, key)
	}
	f.requireGone(t, firstFileKey)
	f.requireGone(t, coverOneKey)
	f.requireObject(t, sourceMaterialKey)
	f.requireObject(t, revisionKey)
	f.requireObject(t, secondFileKey)
	f.requireObject(t, coverTwoKey)

	// Objects written now are younger than the grace period under the real
	// clock and stay even though no row references them.
	youngContents := map[string][]byte{
		objectstore.PrefixLibraryFiles: []byte("young orphan library file"),
		objectstore.PrefixSources:      []byte("young orphan source"),
		objectstore.PrefixCovers:       []byte("young orphan cover"),
	}
	young := make([]string, 0, len(sweepPrefixes))
	for _, prefix := range sweepPrefixes {
		key := contentKey(prefix, youngContents[prefix])
		f.putObject(t, key, youngContents[prefix])
		young = append(young, key)
	}
	require.NoError(t, sweep(ctx, f.objects, f.store, time.Now()))
	for _, key := range young {
		f.requireObject(t, key)
	}
	for _, key := range []string{sourceMaterialKey, revisionKey, secondFileKey, coverTwoKey} {
		f.requireObject(t, key)
	}
}

func TestSweepStoreErrorFailsTheJobWithoutDeletingReferencedObjects(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	ctx := f.ctx

	content := []byte("referenced source material")
	_, err := f.store.PutSourceMaterial(ctx, domain.SourceMaterial{
		OwnerID: f.ownerID, Language: "de", SourceIdentifier: "sweep-error-source", Title: "Sweep Error Source",
		MediaType: "text/plain", ContentHash: "sweep-error-hash", Content: content, FullText: string(content),
	})
	require.NoError(t, err)
	referencedKey := contentKey(objectstore.PrefixSources, content)
	oldKey := contentKey(objectstore.PrefixLibraryFiles, []byte("old orphan"))
	f.putObject(t, oldKey, []byte("old orphan"))

	listFailure := errors.New("list failed")
	worker := &SweepWorker{
		Objects:    &failingStore{Store: f.objects, listErrPrefix: objectstore.PrefixSources, listErr: listFailure},
		References: f.store,
		Clock:      func() time.Time { return time.Now().Add(SweepGracePeriod + time.Minute) },
	}

	err = worker.Work(ctx, &river.Job[SweepArgs]{})
	require.Error(t, err)
	require.ErrorIs(t, err, listFailure)
	f.requireObject(t, referencedKey)
	f.requireObject(t, oldKey)
}

// TestSweepRemovesALibraryFileSupersededByClassicalRegenerationPastGrace proves
// the sweep removes a Library file replaced by a classical regeneration (not
// only by a Calibre Push) once it is older than the grace period, while the
// current regenerated file stays.
func TestSweepRemovesALibraryFileSupersededByClassicalRegenerationPastGrace(t *testing.T) {
	t.Parallel()
	f := newSweepFixture(t)
	ctx := f.ctx

	book, err := f.store.CreateBook(ctx, domain.Book{
		OwnerID: f.ownerID, Title: "Regenerated Classical Book",
		MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de",
	})
	require.NoError(t, err)
	unit := domain.ExtractedUnit{
		ID: domain.EPUBUnitID(0, "item"), Order: 0, SpineIndex: 0, ManifestID: "item",
		Text: "Hallo", EndOffset: 5, MediaType: "application/xhtml+xml", Linear: true,
	}
	source, err := f.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: f.ownerID, Language: "de", SourceIdentifier: "sweep-classical-regeneration",
		Title: "Regenerated Classical Book", MediaType: "application/epub+zip",
		Content: []byte("classical source"), FullText: "Hallo",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{unit}})
	require.NoError(t, err)
	require.NoError(t, f.store.LinkSourceToBook(ctx, f.ownerID, book.ID, source.ID))

	files := libraryfile.NewStore(f.objects)
	firstData := []byte("first generated classical file")
	firstSHA, err := files.Put(ctx, firstData)
	require.NoError(t, err)
	firstKey := objectstore.PrefixLibraryFiles + firstSHA
	write, err := f.store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: f.ownerID, BookID: book.ID, SHA256: firstSHA,
		DocumentDigest: download.PartialMD5Of(firstData), Size: int64(len(firstData)),
		ContentRevisionID: source.ContentRevisionID, GeneratorVersion: "classical-epub/1",
	})
	require.NoError(t, err)
	assert.Empty(t, write.SupersededSHA)

	secondData := []byte("regenerated classical file")
	secondSHA, err := files.Put(ctx, secondData)
	require.NoError(t, err)
	secondKey := objectstore.PrefixLibraryFiles + secondSHA
	write, err = f.store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: f.ownerID, BookID: book.ID, SHA256: secondSHA,
		DocumentDigest: download.PartialMD5Of(secondData), Size: int64(len(secondData)),
		ContentRevisionID: source.ContentRevisionID, GeneratorVersion: "classical-epub/1",
	})
	require.NoError(t, err)
	assert.Equal(t, firstSHA, write.SupersededSHA, "the regeneration superseded the first generated file")

	worker := &SweepWorker{
		Objects: f.objects, References: f.store,
		Clock: func() time.Time { return time.Now().Add(SweepGracePeriod + time.Minute) },
	}
	require.NoError(t, worker.Work(ctx, &river.Job[SweepArgs]{}))

	f.requireGone(t, firstKey)
	f.requireObject(t, secondKey)
}
