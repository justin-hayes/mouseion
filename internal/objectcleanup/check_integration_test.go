//go:build integration

package objectcleanup

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type completeCheckFixture struct {
	*sweepFixture
	materialKey string
	revisionKey string
	libraryKey  string
	coverKey    string
}

// newCompleteCheckFixture builds one referenced object of each kind: a
// Library file, a cover, a source material, and a source revision referenced
// only by its revision row.
func newCompleteCheckFixture(t *testing.T) *completeCheckFixture {
	t.Helper()
	f := newSweepFixture(t)

	materialContent := []byte("check source material")
	material, err := f.store.PutSourceMaterial(f.ctx, domain.SourceMaterial{
		OwnerID: f.ownerID, Language: "de", SourceIdentifier: "check-source", Title: "Check Source",
		MediaType: "text/plain", ContentHash: "check-source-hash",
		Content: materialContent, FullText: string(materialContent),
	})
	require.NoError(t, err)
	materialKey := contentKey(objectstore.PrefixSources, materialContent)

	revisionContent := []byte("check source revision")
	revisionKey := contentKey(objectstore.PrefixSources, revisionContent)
	f.putObject(t, revisionKey, revisionContent)
	_, err = f.store.Pool().Exec(f.ctx, `
		INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
		VALUES($1, $2, 0, 'legacy:check-revision', $3, 'text')`, f.ownerID, material.ID, revisionKey)
	require.NoError(t, err)

	library, err := f.store.CreateCalibreLibrary(f.ctx, f.ownerID, "Check Shelf", "check-shelf", "check-key-hash")
	require.NoError(t, err)
	libraryContent := []byte("check library file")
	libraryKey := contentKey(objectstore.PrefixLibraryFiles, libraryContent)
	f.putObject(t, libraryKey, libraryContent)
	coverContent := []byte("check cover image")
	coverKey := contentKey(objectstore.PrefixCovers, coverContent)
	_, err = f.store.PushCalibreBook(f.ctx, domain.CalibrePushBook{
		OwnerID: f.ownerID, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Check Book", Author: "Author", Language: "de",
		File: domain.LibraryFile{
			SHA256: sha256Hex(libraryContent), DocumentDigest: download.PartialMD5Of(libraryContent),
			Size: int64(len(libraryContent)),
		},
		Cover: &domain.PushedCover{
			MediaType: "image/png", ContentHash: "check-cover-hash", Width: 2, Height: 2, Bytes: coverContent,
		},
	})
	require.NoError(t, err)

	return &completeCheckFixture{
		sweepFixture: f,
		materialKey:  materialKey,
		revisionKey:  revisionKey,
		libraryKey:   libraryKey,
		coverKey:     coverKey,
	}
}

func TestCheckObjectsPassesOnACompleteBucket(t *testing.T) {
	t.Parallel()
	f := newCompleteCheckFixture(t)
	unreferenced := contentKey(objectstore.PrefixLibraryFiles, []byte("unreferenced object"))
	f.putObject(t, unreferenced, []byte("unreferenced object"))

	report, err := CheckObjects(f.ctx, f.objects, f.store)

	require.NoError(t, err)
	assert.Equal(t, 4, report.Checked)
	assert.Empty(t, report.Missing)
	assert.Empty(t, report.Damaged)
	assert.False(t, report.Failed())
	var out bytes.Buffer
	require.NoError(t, WriteCheckReport(&out, report))
	assert.Equal(t, "checked 4 objects: 0 missing, 0 damaged\n", out.String())
}

// newTwoPerKindFixture creates two referenced objects for each of the four
// owning columns, so one can go missing and one can be damaged per kind.
func newTwoPerKindFixture(t *testing.T) (*sweepFixture, map[string][]string) {
	t.Helper()
	f := newSweepFixture(t)
	keys := map[string][]string{}
	materialIDs := make([]string, 0, 2)
	for i := range 2 {
		content := []byte(fmt.Sprintf("check source material %d", i))
		material, err := f.store.PutSourceMaterial(f.ctx, domain.SourceMaterial{
			OwnerID: f.ownerID, Language: "de",
			SourceIdentifier: fmt.Sprintf("check-source-%d", i), Title: fmt.Sprintf("Check Source %d", i),
			MediaType: "text/plain", ContentHash: fmt.Sprintf("check-source-hash-%d", i),
			Content: content, FullText: string(content),
		})
		require.NoError(t, err)
		materialIDs = append(materialIDs, material.ID)
		keys["material"] = append(keys["material"], contentKey(objectstore.PrefixSources, content))
	}
	for i := range 2 {
		content := []byte(fmt.Sprintf("check source revision %d", i))
		key := contentKey(objectstore.PrefixSources, content)
		f.putObject(t, key, content)
		_, err := f.store.Pool().Exec(f.ctx, `
			INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
			VALUES($1, $2, 0, $3, $4, 'text')`,
			f.ownerID, materialIDs[0], fmt.Sprintf("legacy:check-revision-%d", i), key)
		require.NoError(t, err)
		keys["revision"] = append(keys["revision"], key)
	}

	library, err := f.store.CreateCalibreLibrary(f.ctx, f.ownerID, "Check Shelf", "check-shelf", "check-key-hash")
	require.NoError(t, err)
	for i := range 2 {
		libraryContent := []byte(fmt.Sprintf("check library file %d", i))
		libraryKey := contentKey(objectstore.PrefixLibraryFiles, libraryContent)
		f.putObject(t, libraryKey, libraryContent)
		coverContent := []byte(fmt.Sprintf("check cover image %d", i))
		coverKey := contentKey(objectstore.PrefixCovers, coverContent)
		_, err := f.store.PushCalibreBook(f.ctx, domain.CalibrePushBook{
			OwnerID: f.ownerID, CalibreLibraryID: library.ID,
			CalibreUUID: fmt.Sprintf("11111111-2222-3333-4444-55555555555%d", i),
			Title:       fmt.Sprintf("Check Book %d", i), Author: "Author", Language: "de",
			File: domain.LibraryFile{
				SHA256: sha256Hex(libraryContent), DocumentDigest: download.PartialMD5Of(libraryContent),
				Size: int64(len(libraryContent)),
			},
			Cover: &domain.PushedCover{
				MediaType: "image/png", ContentHash: fmt.Sprintf("check-cover-hash-%d", i),
				Width: 2 + i, Height: 2 + i, Bytes: coverContent,
			},
		})
		require.NoError(t, err)
		keys["library"] = append(keys["library"], libraryKey)
		keys["cover"] = append(keys["cover"], coverKey)
	}
	return f, keys
}

func TestCheckObjectsReportsEachKindOfFile(t *testing.T) {
	t.Parallel()
	f, keys := newTwoPerKindFixture(t)
	var missing, damaged []string
	for _, kind := range []string{"library", "material", "revision", "cover"} {
		require.Len(t, keys[kind], 2, kind)
		missingKey, damagedKey := keys[kind][0], keys[kind][1]
		require.NoError(t, f.objects.Delete(f.ctx, missingKey))
		require.NoError(t, f.objects.Put(f.ctx, damagedKey, []byte("altered bytes for "+damagedKey)))
		missing = append(missing, missingKey)
		damaged = append(damaged, damagedKey)
	}

	report, err := CheckObjects(f.ctx, f.objects, f.store)

	require.NoError(t, err)
	assert.Equal(t, 8, report.Checked)
	assert.ElementsMatch(t, missing, report.Missing)
	assert.ElementsMatch(t, damaged, report.Damaged)
	assert.True(t, report.Failed())
	var out bytes.Buffer
	require.NoError(t, WriteCheckReport(&out, report))
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	assert.Len(t, lines, 9)
	for _, key := range missing {
		assert.Contains(t, lines, "missing "+key)
	}
	for _, key := range damaged {
		assert.Contains(t, lines, "damaged "+key)
	}
	assert.Contains(t, lines, "checked 8 objects: 4 missing, 4 damaged")
}

func TestReferencedKeysAgreeWithTheSweep(t *testing.T) {
	t.Parallel()
	f := newCompleteCheckFixture(t)
	unreferenced := contentKey(objectstore.PrefixCovers, []byte("unreferenced cover"))
	f.putObject(t, unreferenced, []byte("unreferenced cover"))

	keys, err := f.store.ReferencedObjectKeys(f.ctx)

	require.NoError(t, err)
	expected := []string{f.libraryKey, f.materialKey, f.revisionKey, f.coverKey}
	assert.ElementsMatch(t, expected, keys)
	for _, key := range keys {
		referenced, err := f.store.ObjectReferenced(f.ctx, key)
		require.NoError(t, err)
		assert.True(t, referenced, "listed key %s is referenced", key)
	}
	for _, key := range expected {
		assert.Contains(t, keys, key, "referenced fixture object %s is listed", key)
	}
	assert.NotContains(t, keys, unreferenced)
	referenced, err := f.store.ObjectReferenced(f.ctx, unreferenced)
	require.NoError(t, err)
	assert.False(t, referenced)
}
