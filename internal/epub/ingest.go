package epub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
)

var (
	ErrUnauthenticated             = errors.New("epub: authenticated owner is required")
	ErrBookSourceLookupUnsupported = errors.New("epub: selected acquisition Book source cannot be resolved")
)

type Store interface {
	PutSourceMaterialWithExtractedSnapshot(context.Context, domain.SourceMaterial, ExtractedUnits, domain.SnapshotStructure) (domain.SourceMaterial, error)
	ResolveOrCreateBookForAcquisition(context.Context, string, string, string, string) (string, error)
	LinkSourceToBook(context.Context, string, string, string) error
	GetExtractedUnitSnapshot(context.Context, string, string) (string, domain.ExtractedUnits, error)
	PutProcessingHistory(context.Context, domain.ProcessingHistory) (domain.ProcessingHistory, error)
}

// AcquisitionSourceLookup is the optional owner-scoped lookup used by OPDS
// acquisition to make repeated downloads idempotent without changing the
// behavior of direct EPUB imports.
type AcquisitionSourceLookup interface {
	FindSourceMaterialForAcquisition(context.Context, string, string, string) (domain.SourceMaterial, bool, error)
}

// DocumentDigestFiller is the optional store method that records a file's
// Document digest on an existing content revision, with the digest's origin
// (domain.DocumentDigestOrigin*). It fills an empty digest column without
// overwriting one, and adds the digest to the revision's set.
type DocumentDigestFiller interface {
	FillContentRevisionDocumentDigest(ctx context.Context, owner, revisionID, documentDigest string, origin domain.DocumentDigestOrigin) error
}

type AcquisitionBookResolver interface {
	ResolveOrCreateBookForAcquisitionForBook(context.Context, string, string, string, string, string) (string, error)
}

// AcquisitionBookSourceLookup resolves the current acquired source of an
// explicitly selected Book, so a Book-scoped import attaches to that source
// whatever identifier the file declares.
type AcquisitionBookSourceLookup interface {
	FindAcquiredSourceForBook(context.Context, string, string) (domain.SourceMaterial, bool, error)
}

// SourceStructureCheckEnqueuer schedules an extraction-only structure check for
// a source whose evidence just changed. It is optional so direct EPUB use and
// tests do not depend on River.
type SourceStructureCheckEnqueuer interface {
	EnqueueSourceStructureCheck(context.Context, string, string) error
}

type Service struct {
	store           Store
	now             func() time.Time
	structureChecks SourceStructureCheckEnqueuer
}

func NewService(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// WithSourceStructureCheckEnqueuer attaches the source structure check
// scheduler. It returns the same service so callers can chain construction.
func (s *Service) WithSourceStructureCheckEnqueuer(enqueuer SourceStructureCheckEnqueuer) *Service {
	s.structureChecks = enqueuer
	return s
}

type ImportResult struct {
	Source         domain.SourceMaterial
	Book           ExtractedBook
	History        domain.ProcessingHistory
	AlreadyPresent bool
}

// AcquisitionContent is an EPUB downloaded for acquisition, together with the
// Catalog file identity it arrived with and the slimming report that produced
// its retained content.
type AcquisitionContent struct {
	Content       []byte
	CatalogDigest string
	// DocumentDigest is KOReader's partial MD5 of the file: a Catalog file or a
	// Library file (ADR 0142, ADR 0149).
	DocumentDigest string
	// DocumentDigestOrigin is where the file came from (domain.DocumentDigestOrigin*);
	// required when DocumentDigest is set.
	DocumentDigestOrigin domain.DocumentDigestOrigin
	CatalogSize          int64
	SlimmingVersion      int
	Removed              []RemovedResource
}

// validateOrigin requires the origin of a Document digest the acquisition carries.
func (a AcquisitionContent) validateOrigin() error {
	if a.DocumentDigest != "" && a.DocumentDigestOrigin == "" {
		return errors.New("epub: acquisition document digest origin is required")
	}
	return nil
}

func (s *Service) Import(ctx context.Context, ownerID, language string, content []byte) (ImportResult, error) {
	if ownerID == "" {
		return ImportResult{}, ErrUnauthenticated
	}
	if language == "" {
		return ImportResult{}, errors.New("epub: language is required")
	}
	extraction, err := ExtractV2(content)
	if err != nil {
		return ImportResult{}, err
	}
	return s.importBook(ctx, ownerID, language, content, extraction)
}

// ImportForAcquisition validates and imports a pushed EPUB. When the
// owner already has the same source identity or content, it returns that
// source without rewriting its extracted snapshot or processing history.
// Direct imports continue to use Import and retain their existing behavior.
func (s *Service) ImportForAcquisition(ctx context.Context, ownerID, language string, acquisition AcquisitionContent) (ImportResult, error) {
	return s.importForAcquisition(ctx, ownerID, language, "", acquisition)
}

// ImportForAcquisitionForBook is the explicit promotion path from a
// metadata-only My Books identity. The selected Book is owner-validated by
// persistence before source evidence is linked.
func (s *Service) ImportForAcquisitionForBook(ctx context.Context, ownerID, language, bookID string, acquisition AcquisitionContent) (ImportResult, error) {
	if bookID == "" {
		return ImportResult{}, errors.New("epub: acquisition book is required")
	}
	return s.importForAcquisition(ctx, ownerID, language, bookID, acquisition)
}

func (s *Service) importForAcquisition(ctx context.Context, ownerID, language, bookID string, acquisition AcquisitionContent) (ImportResult, error) {
	if ownerID == "" {
		return ImportResult{}, ErrUnauthenticated
	}
	if language == "" {
		return ImportResult{}, errors.New("epub: language is required")
	}
	if err := acquisition.validateOrigin(); err != nil {
		return ImportResult{}, err
	}
	extraction, err := ExtractV2(acquisition.Content)
	if err != nil {
		return ImportResult{}, err
	}
	contentHash := domain.EPUBContentDigest(acquisition.Content)
	if bookID != "" {
		result, handled, err := s.importForBookAcquisition(ctx, ownerID, language, bookID, acquisition, extraction, contentHash)
		if err != nil || handled {
			return result, err
		}
	}
	return s.importForIdentifierAcquisition(ctx, ownerID, language, bookID, acquisition, extraction, contentHash)
}

// importForBookAcquisition attaches an explicitly selected Book's acquisition
// to its current acquired source, whatever identifier the file declares. It
// reports handled=false when the Book has no acquired source yet, so a
// metadata-only promotion keeps the identifier paths.
func (s *Service) importForBookAcquisition(ctx context.Context, ownerID, language, bookID string, acquisition AcquisitionContent, extraction Extraction, contentHash string) (ImportResult, bool, error) {
	current, found, err := s.findAcquiredSourceForBook(ctx, ownerID, bookID)
	if err != nil || !found {
		return ImportResult{}, false, err
	}
	book := extraction.Book
	if sourceHasCurrentContentDigest(current, contentHash) || sourceHasCurrentContentDigest(current, acquisition.CatalogDigest) {
		if err := s.reuseAcquisitionSource(ctx, ownerID, language, bookID, acquisition, book, current, contentHash); err != nil {
			return ImportResult{}, false, err
		}
		return ImportResult{Source: current, Book: book, AlreadyPresent: true}, true, nil
	}
	result, err := s.importBookForBook(ctx, ownerID, language, bookID, acquisition.Content, &acquisition, extraction, current.SourceIdentifier)
	return result, true, err
}

// importForIdentifierAcquisition resolves an acquisition without a Book's
// current source: a direct or owner-scoped download, or the promotion of a
// metadata-only Book, matches by the file's source identifier or digest.
func (s *Service) importForIdentifierAcquisition(ctx context.Context, ownerID, language, bookID string, acquisition AcquisitionContent, extraction Extraction, contentHash string) (ImportResult, error) {
	book := extraction.Book
	existing, found, err := s.findAcquisitionSource(ctx, ownerID, book.SourceIdentifier, contentHash, acquisition.CatalogDigest)
	if err != nil {
		return ImportResult{}, err
	}
	if !found {
		return s.importBookForBook(ctx, ownerID, language, bookID, acquisition.Content, &acquisition, extraction, book.SourceIdentifier)
	}
	if err := s.reuseAcquisitionSource(ctx, ownerID, language, bookID, acquisition, book, existing, contentHash); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Source: existing, Book: book, AlreadyPresent: true}, nil
}

// reuseAcquisitionSource records the file's Document digest on a matched
// source when its current revision holds those bytes, then links the source to
// the Book.
func (s *Service) reuseAcquisitionSource(ctx context.Context, ownerID, language, bookID string, acquisition AcquisitionContent, book ExtractedBook, existing domain.SourceMaterial, contentHash string) error {
	// The match can come through the source's stale content_hash while its
	// current revision holds other bytes; only a revision whose bytes are
	// the Retained EPUB or the Catalog file may take this file's digest.
	if existing.ContentDigest == contentHash || (acquisition.CatalogDigest != "" && existing.ContentDigest == acquisition.CatalogDigest) {
		if err := s.fillDocumentDigest(ctx, ownerID, existing.ContentRevisionID, acquisition.DocumentDigest, acquisition.DocumentDigestOrigin); err != nil {
			return err
		}
	}
	return s.linkAcquiredSourceForBook(ctx, ownerID, language, bookID, existing, book.Title)
}

// findAcquiredSourceForBook resolves the current acquired source of an
// explicitly selected Book. A store that cannot resolve it refuses the
// Book-scoped import, so it never falls back to matching another identifier's
// source.
func (s *Service) findAcquiredSourceForBook(ctx context.Context, ownerID, bookID string) (domain.SourceMaterial, bool, error) {
	lookup, ok := s.store.(AcquisitionBookSourceLookup)
	if !ok {
		return domain.SourceMaterial{}, false, ErrBookSourceLookupUnsupported
	}
	current, found, err := lookup.FindAcquiredSourceForBook(ctx, ownerID, bookID)
	if err != nil {
		return domain.SourceMaterial{}, false, fmt.Errorf("epub: look up acquired source for book: %w", err)
	}
	return current, found, nil
}

// sourceHasCurrentContentDigest reports whether the source's current revision
// holds the digest. A source without a revision matches no digest; importing it
// records a revision instead.
func sourceHasCurrentContentDigest(source domain.SourceMaterial, digest string) bool {
	return digest != "" && source.ContentRevisionID != "" && source.ContentDigest == digest
}

// fillDocumentDigest records the file's Document digest on a revision
// an acquisition matched, so re-acquiring heals a revision that has none.
func (s *Service) fillDocumentDigest(ctx context.Context, ownerID, revisionID, documentDigest string, origin domain.DocumentDigestOrigin) error {
	filler, ok := s.store.(DocumentDigestFiller)
	if !ok || revisionID == "" || documentDigest == "" {
		return nil
	}
	if err := filler.FillContentRevisionDocumentDigest(ctx, ownerID, revisionID, documentDigest, origin); err != nil {
		return fmt.Errorf("epub: record document digest: %w", err)
	}
	return nil
}

// findAcquisitionSource resolves an existing revision by the Retained EPUB's
// digest first, then by the Catalog file's. A revision stored before slimming
// holds the Catalog file, so its digest is the catalog's, and re-acquiring it
// is not a content change.
func (s *Service) findAcquisitionSource(ctx context.Context, ownerID, sourceIdentifier, contentHash, catalogDigest string) (domain.SourceMaterial, bool, error) {
	lookup, ok := s.store.(AcquisitionSourceLookup)
	if !ok {
		return domain.SourceMaterial{}, false, nil
	}
	digests := []string{contentHash}
	if catalogDigest != "" && catalogDigest != contentHash {
		digests = append(digests, catalogDigest)
	}
	for _, digest := range digests {
		existing, found, err := lookup.FindSourceMaterialForAcquisition(ctx, ownerID, sourceIdentifier, digest)
		if err != nil {
			return domain.SourceMaterial{}, false, fmt.Errorf("epub: look up existing source material: %w", err)
		}
		if found {
			return existing, true, nil
		}
	}
	return domain.SourceMaterial{}, false, nil
}

func (s *Service) importBook(ctx context.Context, ownerID, language string, content []byte, extraction Extraction) (ImportResult, error) {
	return s.importBookForBook(ctx, ownerID, language, "", content, nil, extraction, extraction.Book.SourceIdentifier)
}

func (s *Service) importBookForBook(ctx context.Context, ownerID, language, bookID string, content []byte, acquisition *AcquisitionContent, extraction Extraction, sourceIdentifier string) (ImportResult, error) {
	book := extraction.Book
	contentHash := domain.EPUBContentDigest(content)
	material := domain.SourceMaterial{OwnerID: ownerID, Language: language, SourceIdentifier: sourceIdentifier, Title: book.Title, MediaType: MediaType(), ContentHash: contentHash, Content: content, FullText: book.FullText}
	// An acquisition records the Catalog file's digest. A direct import has no
	// other file than the bytes it stores, so it records theirs (ADR 0142).
	material.DocumentDigest = download.PartialMD5Of(content)
	material.DocumentDigestOrigin = domain.DocumentDigestOriginCatalogFile
	if acquisition != nil {
		material.DocumentDigest = acquisition.DocumentDigest
		material.DocumentDigestOrigin = acquisition.DocumentDigestOrigin
	}
	source, err := s.store.PutSourceMaterialWithExtractedSnapshot(ctx, material, book.ExtractedUnits, extraction.Structure)
	if err != nil {
		return ImportResult{}, fmt.Errorf("epub: persist private source material: %w", err)
	}
	if err = s.linkAcquiredSourceForBook(ctx, ownerID, language, bookID, source, book.Title); err != nil {
		return ImportResult{}, fmt.Errorf("epub: link source material to My Books: %w", err)
	}
	s.enqueueSourceStructureCheck(ctx, ownerID, source.ID)
	details, err := importHistoryDetails(source, book, acquisition)
	if err != nil {
		return ImportResult{}, err
	}
	completed := s.now().UTC()
	history, err := s.store.PutProcessingHistory(ctx, domain.ProcessingHistory{OwnerID: ownerID, Operation: "epub.import", Status: "complete", Details: details, CompletedAt: &completed})
	if err != nil {
		return ImportResult{}, fmt.Errorf("epub: record processing history: %w", err)
	}
	return ImportResult{Source: source, Book: book, History: history}, nil
}

// importHistoryDetails encodes the locations that identify this import. An
// acquisition additionally records the Catalog file identity, the Retained
// EPUB's size and the slimming report, without changing direct imports.
func importHistoryDetails(source domain.SourceMaterial, book ExtractedBook, acquisition *AcquisitionContent) ([]byte, error) {
	details := struct {
		SourceMaterialID string             `json:"source_material_id"`
		SourceIdentifier string             `json:"source_identifier"`
		Chapters         []Chapter          `json:"chapters"`
		CatalogDigest    string             `json:"catalog_digest,omitempty"`
		DocumentDigest   string             `json:"document_digest,omitempty"`
		CatalogSize      int64              `json:"catalog_size,omitempty"`
		RetainedSize     int64              `json:"retained_size,omitempty"`
		SlimmingVersion  int                `json:"slimming_version,omitempty"`
		RemovedItems     *[]RemovedResource `json:"removed_items,omitempty"`
	}{SourceMaterialID: source.ID, SourceIdentifier: book.SourceIdentifier, Chapters: book.Chapters}
	if acquisition != nil {
		details.CatalogDigest = acquisition.CatalogDigest
		details.DocumentDigest = acquisition.DocumentDigest
		details.CatalogSize = acquisition.CatalogSize
		details.RetainedSize = int64(len(acquisition.Content))
		details.SlimmingVersion = acquisition.SlimmingVersion
		removed := acquisition.Removed
		if removed == nil {
			removed = []RemovedResource{}
		}
		details.RemovedItems = &removed
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return nil, fmt.Errorf("epub: encode source locations: %w", err)
	}
	return encoded, nil
}

// enqueueSourceStructureCheck reports a scheduling failure without failing the
// already-committed import; the bounded startup scan retries the exact key.
func (s *Service) enqueueSourceStructureCheck(ctx context.Context, ownerID, sourceMaterialID string) {
	if s.structureChecks == nil {
		return
	}
	if err := s.structureChecks.EnqueueSourceStructureCheck(ctx, ownerID, sourceMaterialID); err != nil {
		log.Printf("mouseion: could not enqueue source structure check for %s: %v", sourceMaterialID, err)
	}
}

func (s *Service) linkAcquiredSourceForBook(ctx context.Context, ownerID, language, requestedBookID string, source domain.SourceMaterial, fallbackTitle string) error {
	title := source.Title
	if title == "" {
		title = fallbackTitle
	}
	bookID := requestedBookID
	var err error
	if bookID != "" {
		resolver, ok := s.store.(AcquisitionBookResolver)
		if !ok {
			return errors.New("epub: selected acquisition book cannot be promoted")
		}
		bookID, err = resolver.ResolveOrCreateBookForAcquisitionForBook(ctx, ownerID, bookID, source.SourceIdentifier, language, title)
	} else {
		bookID, err = s.store.ResolveOrCreateBookForAcquisition(ctx, ownerID, source.SourceIdentifier, language, title)
	}
	if err != nil {
		return fmt.Errorf("resolve acquisition book: %w", err)
	}
	if err = s.store.LinkSourceToBook(ctx, ownerID, bookID, source.ID); err != nil {
		return fmt.Errorf("link source %s to book %s: %w", source.ID, bookID, err)
	}
	return nil
}
