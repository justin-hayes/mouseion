package epub

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memoryStore struct {
	source    domain.SourceMaterial
	history   domain.ProcessingHistory
	units     ExtractedUnits
	puts      int
	histories int
	bookID    string
	resolved  int
	linked    int
}

func (m *memoryStore) ResolveOrCreateBookForAcquisition(_ context.Context, _, _, _, _ string) (string, error) {
	m.resolved++
	if m.bookID == "" {
		m.bookID = "book-id"
	}
	return m.bookID, nil
}

func (m *memoryStore) LinkSourceToBook(_ context.Context, _, _, _ string) error {
	m.linked++
	return nil
}

func (m *memoryStore) GetExtractedUnitSnapshot(_ context.Context, _, _ string) (string, domain.ExtractedUnits, error) {
	return "snapshot:test", m.units, nil
}

func (m *memoryStore) PutSourceMaterialWithExtractedSnapshot(_ context.Context, v domain.SourceMaterial, units ExtractedUnits, _ domain.SnapshotStructure) (domain.SourceMaterial, error) {
	m.puts++
	v.ID = "source-id"
	m.source = v
	m.units = units
	return v, nil
}

func (m *memoryStore) PutProcessingHistory(_ context.Context, v domain.ProcessingHistory) (domain.ProcessingHistory, error) {
	m.histories++
	v.ID = "history-id"
	m.history = v
	return v, nil
}

type acquisitionMemoryStore struct {
	memoryStore
	existing domain.SourceMaterial
}

func (m *acquisitionMemoryStore) FindSourceMaterialForAcquisition(context.Context, string, string, string) (domain.SourceMaterial, bool, error) {
	return m.existing, true, nil
}

func TestImportForAcquisitionForBookRequiresTheSourceLookup(t *testing.T) {
	store := &memoryStore{}

	_, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{Content: fixture(t)})

	t.Run("the unsupported store is refused", func(t *testing.T) {
		require.ErrorIs(t, err, ErrBookSourceLookupUnsupported)
	})
	t.Run("nothing is persisted", func(t *testing.T) {
		require.Zero(t, store.puts)
	})
}

// bookSourceAcquisitionStore is an owner-scoped acquisition store whose Book
// has a current acquired source. Its broad digest lookup would match another
// identifier's source if a Book-scoped import ran that lookup.
type bookSourceAcquisitionStore struct {
	memoryStore
	current       domain.SourceMaterial
	hasCurrent    bool
	currentErr    error
	currentCalls  int
	findCalls     int
	otherSource   domain.SourceMaterial
	otherFound    bool
	fills         [][3]string
	fillErr       error
	resolvedIDs   []string
	resolvedBooks []string
}

func (s *bookSourceAcquisitionStore) FindAcquiredSourceForBook(_ context.Context, _, _ string) (domain.SourceMaterial, bool, error) {
	s.currentCalls++
	if s.currentErr != nil {
		return domain.SourceMaterial{}, false, s.currentErr
	}
	return s.current, s.hasCurrent, nil
}

func (s *bookSourceAcquisitionStore) FindSourceMaterialForAcquisition(_ context.Context, _, sourceIdentifier, _ string) (domain.SourceMaterial, bool, error) {
	s.findCalls++
	s.resolvedIDs = append(s.resolvedIDs, sourceIdentifier)
	return s.otherSource, s.otherFound, nil
}

func (s *bookSourceAcquisitionStore) FillContentRevisionDocumentDigest(_ context.Context, owner, revisionID, documentDigest string, _ domain.DocumentDigestOrigin) error {
	s.fills = append(s.fills, [3]string{owner, revisionID, documentDigest})
	return s.fillErr
}

func (s *bookSourceAcquisitionStore) ResolveOrCreateBookForAcquisitionForBook(_ context.Context, _, bookID, sourceIdentifier, _, _ string) (string, error) {
	s.resolvedBooks = append(s.resolvedBooks, bookID+":"+sourceIdentifier)
	return bookID, nil
}

func TestImportForAcquisitionForBookAttachesToTheBooksCurrentSource(t *testing.T) {
	content := fixture(t)
	store := &bookSourceAcquisitionStore{
		current: domain.SourceMaterial{
			ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "urn:old", Title: "Existing",
			ContentHash: "sha256:old", ContentDigest: "sha256:old", ContentRevisionID: "old-revision",
		},
		hasCurrent:  true,
		otherSource: domain.SourceMaterial{ID: "other-source", OwnerID: "owner-id", SourceIdentifier: "urn:other", Title: "Other"},
		otherFound:  true,
	}

	result, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{Content: content})
	require.NoError(t, err)

	t.Run("the changed file is imported as a new revision", func(t *testing.T) {
		require.False(t, result.AlreadyPresent)
		require.Equal(t, 1, store.puts)
	})
	t.Run("the upsert attaches to the Book's current source", func(t *testing.T) {
		require.Equal(t, "urn:old", store.source.SourceIdentifier)
		require.Equal(t, domain.EPUBContentDigest(content), store.source.ContentHash)
	})
	t.Run("the lookup does not branch on another identifier's source", func(t *testing.T) {
		require.Zero(t, store.findCalls)
	})
	t.Run("the source resolver names the Book and its current identifier", func(t *testing.T) {
		require.Equal(t, []string{"book-id:urn:old"}, store.resolvedBooks)
	})
}

func TestImportForAcquisitionForBookReusesTheBooksCurrentSourceForUnchangedBytes(t *testing.T) {
	content := fixture(t)
	digest := domain.EPUBContentDigest(content)
	store := &bookSourceAcquisitionStore{
		current: domain.SourceMaterial{
			ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "urn:old", Title: "Existing",
			ContentHash: digest, ContentDigest: digest, ContentRevisionID: "revision-1",
		},
		hasCurrent:  true,
		otherSource: domain.SourceMaterial{ID: "other-source", OwnerID: "owner-id", SourceIdentifier: "urn:other", Title: "Other"},
		otherFound:  true,
	}

	result, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{
		Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3", DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile,
	})
	require.NoError(t, err)

	t.Run("the existing source revision is returned", func(t *testing.T) {
		require.True(t, result.AlreadyPresent)
		require.Equal(t, "existing-source", result.Source.ID)
		require.Equal(t, "revision-1", result.Source.ContentRevisionID)
	})
	t.Run("nothing is rewritten or matched through another identifier", func(t *testing.T) {
		require.Zero(t, store.puts)
		require.Zero(t, store.findCalls)
	})
	t.Run("the Document digest is recorded on the matched revision", func(t *testing.T) {
		require.Equal(t, [][3]string{{"owner-id", "revision-1", "59d481d168cca6267322f150c5f6a2a3"}}, store.fills)
	})
}

func TestImportForAcquisitionForBookKeepsTheExistingPathWithoutACurrentSource(t *testing.T) {
	content := fixture(t)
	extracted, err := ExtractV2(content)
	require.NoError(t, err)
	store := &bookSourceAcquisitionStore{
		otherSource: domain.SourceMaterial{ID: "promoted-source", OwnerID: "owner-id", SourceIdentifier: "urn:other", Title: "Promoted"},
		otherFound:  true,
	}

	result, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{Content: content})
	require.NoError(t, err)

	t.Run("the identifier lookup promotes the matched source", func(t *testing.T) {
		require.True(t, result.AlreadyPresent)
		require.Equal(t, "promoted-source", result.Source.ID)
		require.Equal(t, 1, store.currentCalls)
		require.Equal(t, []string{extracted.Book.SourceIdentifier}, store.resolvedIDs)
	})
	t.Run("no new source material is written", func(t *testing.T) {
		require.Zero(t, store.puts)
	})
}

func TestImportForAcquisitionForBookReportsAReuseFailure(t *testing.T) {
	content := fixture(t)
	digest := domain.EPUBContentDigest(content)
	store := &bookSourceAcquisitionStore{
		current: domain.SourceMaterial{
			ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "urn:old", Title: "Existing",
			ContentHash: digest, ContentDigest: digest, ContentRevisionID: "revision-1",
		},
		hasCurrent: true,
		fillErr:    errors.New("digest set unavailable"),
	}

	_, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{
		Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3", DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile,
	})

	t.Run("the reuse failure is reported", func(t *testing.T) {
		require.ErrorContains(t, err, "digest set unavailable")
	})
	t.Run("nothing is persisted", func(t *testing.T) {
		require.Zero(t, store.puts)
	})
}

func TestImportForAcquisitionForBookReportsACurrentSourceLookupFailure(t *testing.T) {
	store := &bookSourceAcquisitionStore{currentErr: errors.New("database unavailable")}

	_, err := NewService(store, time.Now).ImportForAcquisitionForBook(context.Background(), "owner-id", "de", "book-id", AcquisitionContent{Content: fixture(t)})

	t.Run("the lookup failure is reported", func(t *testing.T) {
		require.ErrorContains(t, err, "database unavailable")
	})
	t.Run("nothing is persisted", func(t *testing.T) {
		require.Zero(t, store.puts)
	})
}

// catalogDigestStore records every digest the acquisition lookup tries and
// resolves only the configured one, as a revision stored before slimming would.
type catalogDigestStore struct {
	memoryStore
	existing  domain.SourceMaterial
	foundHash string
	lookupErr error
	linkErr   error
	fillErr   error
	fills     [][3]string
	requested []string
}

func (m *catalogDigestStore) FindSourceMaterialForAcquisition(_ context.Context, _, _, contentHash string) (domain.SourceMaterial, bool, error) {
	m.requested = append(m.requested, contentHash)
	if m.lookupErr != nil {
		return domain.SourceMaterial{}, false, m.lookupErr
	}
	if contentHash == m.foundHash {
		return m.existing, true, nil
	}
	return domain.SourceMaterial{}, false, nil
}

func (m *catalogDigestStore) FillContentRevisionDocumentDigest(_ context.Context, owner, revisionID, documentDigest string, _ domain.DocumentDigestOrigin) error {
	m.fills = append(m.fills, [3]string{owner, revisionID, documentDigest})
	return m.fillErr
}

func (m *catalogDigestStore) LinkSourceToBook(_ context.Context, _, _, _ string) error {
	if m.linkErr != nil {
		return m.linkErr
	}
	m.linked++
	return nil
}

type recordingStructureChecks struct {
	calls [][2]string
	err   error
}

func (r *recordingStructureChecks) EnqueueSourceStructureCheck(_ context.Context, ownerID, sourceMaterialID string) error {
	r.calls = append(r.calls, [2]string{ownerID, sourceMaterialID})
	return r.err
}

func TestImportPersistsOwnerScopedArtifactsAndHistory(t *testing.T) {
	store := &memoryStore{}
	completed := time.Date(2026, 8, 24, 9, 30, 0, 0, time.UTC)
	result, err := NewService(store, testutil.NewManualClock(completed).Func()).Import(context.Background(), "owner-id", "de", fixture(t))
	require.NoError(t, err)
	assert.Equal(t, "owner-id", result.Source.OwnerID)
	assert.Equal(t, "owner-id", result.History.OwnerID)
	assert.Equal(t, 1, store.resolved)
	assert.Equal(t, 1, store.linked)
	assert.Equal(t, MediaType(), result.Source.MediaType)
	assert.NotEmpty(t, result.Source.Content)
	assert.NotEmpty(t, result.Source.FullText)
	require.NoError(t, store.units.ValidateOffsets(result.Source.FullText))
	assert.Equal(t, "epub.import", result.History.Operation)
	assert.Equal(t, "complete", result.History.Status)
	assert.NotEmpty(t, result.History.Details)
	require.NotNil(t, result.History.CompletedAt)
	assert.True(t, result.History.CompletedAt.Equal(completed), "completed at the injected clock's time, got %v want %v", result.History.CompletedAt, completed)
	assert.Equal(t, domain.EPUBContentDigest(fixture(t)), result.Source.ContentHash)
}

func TestImportRequiresAuthenticatedOwner(t *testing.T) {
	_, err := NewService(&memoryStore{}, time.Now).Import(context.Background(), "", "de", fixture(t))
	assert.ErrorIs(t, err, ErrUnauthenticated)
}

func TestImportForAcquisitionReturnsExistingSourceWithoutRewritingIt(t *testing.T) {
	store := &acquisitionMemoryStore{existing: domain.SourceMaterial{ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "existing-source", Title: "Existing"}}
	result, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: fixture(t)})
	require.NoError(t, err)
	assert.True(t, result.AlreadyPresent)
	assert.Equal(t, "existing-source", result.Source.ID)
	assert.Equal(t, 0, store.puts)
	assert.Equal(t, 0, store.histories)
	assert.Equal(t, 1, store.resolved)
	assert.Equal(t, 1, store.linked)
}

func TestImportForAcquisitionMatchesEitherTheRetainedOrCatalogDigest(t *testing.T) {
	content := fixture(t)
	catalogDigest := domain.EPUBContentDigest([]byte("catalog file before slimming"))
	store := &catalogDigestStore{
		existing:  domain.SourceMaterial{ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "existing-source", Title: "Existing"},
		foundHash: catalogDigest,
	}
	result, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, CatalogDigest: catalogDigest})
	require.NoError(t, err)
	assert.True(t, result.AlreadyPresent)
	assert.Equal(t, "existing-source", result.Source.ID)
	assert.Equal(t, []string{domain.EPUBContentDigest(content), catalogDigest}, store.requested, "the lookup must try the Retained EPUB digest before the Catalog file digest")
	assert.Zero(t, store.puts, "the existing content revision was duplicated")
}

func TestImportForAcquisitionFillsTheDocumentDigestOnAMatchedRevision(t *testing.T) {
	content := fixture(t)
	store := &catalogDigestStore{
		existing:  domain.SourceMaterial{ID: "existing-source", OwnerID: "owner-id", ContentRevisionID: "revision-1", ContentDigest: domain.EPUBContentDigest(content), SourceIdentifier: "existing-source", Title: "Existing"},
		foundHash: domain.EPUBContentDigest(content),
	}
	t.Run("records the digest on the matched revision", func(t *testing.T) {
		_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3", DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile})
		require.NoError(t, err)
		assert.Equal(t, [][3]string{{"owner-id", "revision-1", "59d481d168cca6267322f150c5f6a2a3"}}, store.fills)
		assert.Zero(t, store.puts)
	})
	t.Run("has nothing to record without a digest", func(t *testing.T) {
		store.fills = nil
		_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content})
		require.NoError(t, err)
		assert.Empty(t, store.fills)
	})
	t.Run("leaves a revision holding other bytes alone", func(t *testing.T) {
		store.fills = nil
		other := *store
		other.existing.ContentDigest = domain.EPUBContentDigest([]byte("another revision"))
		other.fillErr = nil
		_, err := NewService(&other, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3", DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile})
		require.NoError(t, err)
		assert.Empty(t, other.fills)
	})
	t.Run("reports a failed fill", func(t *testing.T) {
		store.fillErr = errors.New("fill failed")
		_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3", DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile})
		require.ErrorIs(t, err, store.fillErr)
	})
}

func TestImportForAcquisitionLooksUpAnIdenticalCatalogDigestOnce(t *testing.T) {
	content := fixture(t)
	digest := domain.EPUBContentDigest(content)
	store := &catalogDigestStore{foundHash: "never"}
	_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, CatalogDigest: digest})
	require.NoError(t, err)
	assert.Equal(t, []string{digest}, store.requested)
}

func TestImportForAcquisitionPropagatesLookupAndLinkFailures(t *testing.T) {
	content := fixture(t)
	t.Run("lookup failure", func(t *testing.T) {
		store := &catalogDigestStore{lookupErr: errors.New("database unavailable")}
		_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content})
		require.ErrorContains(t, err, "look up existing source material")
		assert.Zero(t, store.puts, "a failed idempotency lookup was ignored")
	})
	t.Run("link failure", func(t *testing.T) {
		store := &catalogDigestStore{
			foundHash: domain.EPUBContentDigest(content),
			existing:  domain.SourceMaterial{ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "existing-source", Title: "Existing"},
			linkErr:   errors.New("link failed"),
		}
		_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content})
		require.ErrorContains(t, err, "link source existing-source to book")
		assert.Zero(t, store.puts, "reused content was imported again after a link failure")
	})
}

func TestImportForAcquisitionRecordsCatalogAndSlimmingProvenance(t *testing.T) {
	store := &memoryStore{}
	removed := []RemovedResource{{ID: "cover", Href: "images/cover.jpg", MediaType: "image/jpeg", Size: 42}}
	result, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{
		Content:              fixture(t),
		CatalogDigest:        "sha256:catalog",
		DocumentDigest:       "59d481d168cca6267322f150c5f6a2a3",
		DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile,
		CatalogSize:          900,
		SlimmingVersion:      RetainedSlimmingVersion,
		Removed:              removed,
	})
	require.NoError(t, err)
	var details struct {
		CatalogDigest   string             `json:"catalog_digest"`
		DocumentDigest  string             `json:"document_digest"`
		CatalogSize     int64              `json:"catalog_size"`
		RetainedSize    int64              `json:"retained_size"`
		SlimmingVersion int                `json:"slimming_version"`
		RemovedItems    *[]RemovedResource `json:"removed_items"`
	}
	require.NoError(t, json.Unmarshal(result.History.Details, &details))
	t.Run("records the Catalog file identity", func(t *testing.T) {
		require.Equal(t, "sha256:catalog", details.CatalogDigest)
		require.Equal(t, int64(900), details.CatalogSize)
		require.Equal(t, "59d481d168cca6267322f150c5f6a2a3", details.DocumentDigest)
	})
	t.Run("records the Retained EPUB size", func(t *testing.T) {
		require.Equal(t, int64(len(fixture(t))), details.RetainedSize)
	})
	t.Run("records the slimming version", func(t *testing.T) {
		require.Equal(t, RetainedSlimmingVersion, details.SlimmingVersion)
	})
	t.Run("records the removal report", func(t *testing.T) {
		require.NotNil(t, details.RemovedItems)
		require.Equal(t, removed, *details.RemovedItems)
	})
}

func TestImportForAcquisitionWithoutARevisionLookupImportsNormally(t *testing.T) {
	store := &memoryStore{}
	result, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: fixture(t)})
	require.NoError(t, err)
	assert.False(t, result.AlreadyPresent)
	assert.Equal(t, 1, store.puts)
}

func TestImportEnqueuesSourceStructureCheckAfterEvidenceChange(t *testing.T) {
	store := &memoryStore{}
	checks := &recordingStructureChecks{}
	result, err := NewService(store, time.Now).WithSourceStructureCheckEnqueuer(checks).Import(context.Background(), "owner-id", "de", fixture(t))
	require.NoError(t, err)
	require.Len(t, checks.calls, 1)
	assert.Equal(t, [2]string{"owner-id", result.Source.ID}, checks.calls[0])
}

func TestImportSucceedsWhenStructureCheckSchedulingFails(t *testing.T) {
	store := &memoryStore{}
	checks := &recordingStructureChecks{err: errors.New("river unavailable")}
	result, err := NewService(store, time.Now).WithSourceStructureCheckEnqueuer(checks).Import(context.Background(), "owner-id", "de", fixture(t))
	require.NoError(t, err, "an already-committed import must not fail because check scheduling failed")
	assert.NotEmpty(t, result.Source.ID)
	assert.Len(t, checks.calls, 1)
}

func TestAcquisitionReuseDoesNotEnqueueAnotherStructureCheck(t *testing.T) {
	store := &acquisitionMemoryStore{existing: domain.SourceMaterial{ID: "existing-source", OwnerID: "owner-id", SourceIdentifier: "existing-source", Title: "Existing"}}
	checks := &recordingStructureChecks{}
	_, err := NewService(store, time.Now).WithSourceStructureCheckEnqueuer(checks).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: fixture(t)})
	require.NoError(t, err)
	assert.Empty(t, checks.calls, "reusing unchanged evidence is not a source-evidence change")
}

func TestImportForAcquisitionRequiresTheOriginOfADocumentDigest(t *testing.T) {
	content := fixture(t)
	store := &catalogDigestStore{}
	_, err := NewService(store, time.Now).ImportForAcquisition(context.Background(), "owner-id", "de", AcquisitionContent{Content: content, DocumentDigest: "59d481d168cca6267322f150c5f6a2a3"})
	require.ErrorContains(t, err, "origin is required")
	assert.Zero(t, store.puts, "nothing was stored")
}
