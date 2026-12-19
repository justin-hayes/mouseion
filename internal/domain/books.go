package domain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

const (
	MetadataProvenanceCatalogueSync = "catalog_sync"
	MetadataProvenanceAcquisition   = "acquisition"
	AliasStrongBibliographic        = "strong_bibliographic"
	// AliasCalibreBook names a Book by its Calibre book UUID. It belongs to no
	// connection (ADR 0144).
	AliasCalibreBook          = "calibre_book"
	NamespaceSourceIdentifier = "source_identifier"
	NamespaceCalibreUUID      = "calibre_uuid"
	// MetadataProvenanceCalibrePush marks a Book created by a push from Calibre.
	MetadataProvenanceCalibrePush = "calibre_push"
	MetadataProvenanceBackfill    = "source_materials_backfill"
	// MetadataProvenanceOperatorRegistration marks a Book added for a classical
	// Reading unit, whose analysis comes from an import rather than EPUB
	// acquisition. The stored value predates the Classical catalog and is kept
	// for existing rows.
	MetadataProvenanceOperatorRegistration = "operator_registration"
)

type BookEvidenceState string

const (
	BookUnavailable        BookEvidenceState = "unavailable"
	BookNotAcquired        BookEvidenceState = "not_acquired"
	BookAcquiredUnassessed BookEvidenceState = "acquired_unassessed"
	BookAnalyzed           BookEvidenceState = "analyzed"
	BookStale              BookEvidenceState = "stale"
)

// MyBookBucket is the one visible bucket a Book in Reading occupies (ADR
// 0153). It is the projection's answer, not a stored disposition.
type MyBookBucket string

const (
	MyBookBucketNone    MyBookBucket = ""
	MyBookBucketStarted MyBookBucket = "started"
	MyBookBucketOnHold  MyBookBucket = "on_hold"
	MyBookBucketToRead  MyBookBucket = "to_read"
	MyBookBucketRead    MyBookBucket = "read"
)

type ReadingCompletionSource string

const (
	ReadingCompletionPreviouslyRead ReadingCompletionSource = "previously_read_import"
	// ReadingCompletionDevice is a completion a Device's Finished Book status
	// recorded. Only that Device may withdraw it, by taking the status back.
	ReadingCompletionDevice ReadingCompletionSource = "device"
)

type Book struct {
	ID, OwnerID, Title, Author, MetadataProvenance, LanguageTag string
	CreatedAt, UpdatedAt                                        time.Time
}

type BookAlias struct {
	ID, OwnerID, BookID, AliasType, Namespace, Value string
	CreatedAt                                        time.Time
}

// BookCoverState is a Book's cover presentation state. The values are the
// states the Book cover projection reports; they are stored and never
// translated.
type BookCoverState string

const (
	BookCoverNone        BookCoverState = "none"
	BookCoverPending     BookCoverState = "pending"
	BookCoverAvailable   BookCoverState = "available"
	BookCoverUnavailable BookCoverState = "unavailable"
)

// ParseBookCoverState reads a stored cover state. An unrecognised value is an
// error: the cover tables admit only these four states.
func ParseBookCoverState(value string) (BookCoverState, error) {
	switch state := BookCoverState(value); state {
	case BookCoverNone, BookCoverPending, BookCoverAvailable, BookCoverUnavailable:
		return state, nil
	default:
		return "", fmt.Errorf("unknown book cover state %q", value)
	}
}

// BookCover is the byte-free cover projection used by collection views.
type BookCover struct {
	State  BookCoverState
	Width  int
	Height int
}

// BookCoverResource is the owner-scoped stored resource read by the cover
// endpoint. It is deliberately not embedded in MyBook or any collection query.
type BookCoverResource struct {
	OwnerID, BookID, MediaType, ContentHash string
	Bytes                                   []byte
	Width, Height                           int
}

// SortMyBooksLastReadFirst orders a Started section by Last read, most recent
// first, with Books without a Last read after every Book that has one. Books
// with the same Last read keep the caller's order.
func SortMyBooksLastReadFirst(books []MyBook) {
	sort.SliceStable(books, func(i, j int) bool {
		return myBookLastReadBefore(books[i], books[j])
	})
}

// myBookLastReadBefore reports whether left sorts before right: a known Last
// read before an unknown one, and a more recent one first.
func myBookLastReadBefore(left, right MyBook) bool {
	switch {
	case left.LastRead == nil:
		return false
	case right.LastRead == nil:
		return true
	default:
		return left.LastRead.After(*right.LastRead)
	}
}

// SortMyBooksMostReadableFirst orders a browse list for the most-readable
// sort (ADR 0136 §3): the highest share of running words Mature first, then
// title order. A Book without a coverage figure sorts last, after every Book
// whose share is known, because neither share can be compared.
func SortMyBooksMostReadableFirst(books []MyBook) {
	sort.Slice(books, func(i, j int) bool {
		return myBookMostReadableBefore(books[i], books[j])
	})
}

// myBookMostReadableBefore reports whether left sorts before right: a known
// coverage figure before an unknown one, a higher Mature share before a lower
// one, then the browse tab's own lowercased title order.
func myBookMostReadableBefore(left, right MyBook) bool {
	leftKnown := left.CoverageTotalTokens > 0
	rightKnown := right.CoverageTotalTokens > 0
	if leftKnown != rightKnown {
		return leftKnown
	}
	if leftKnown {
		leftShare := float64(max(min(left.CoverageMatureTokens, left.CoverageTotalTokens), 0)) / float64(left.CoverageTotalTokens)
		rightShare := float64(max(min(right.CoverageMatureTokens, right.CoverageTotalTokens), 0)) / float64(right.CoverageTotalTokens)
		if leftShare != rightShare {
			return leftShare > rightShare
		}
	}
	leftTitle, rightTitle := strings.ToLower(left.Book.Title), strings.ToLower(right.Book.Title)
	if leftTitle != rightTitle {
		return leftTitle < rightTitle
	}
	if left.Book.Title != right.Book.Title {
		return left.Book.Title < right.Book.Title
	}
	return left.Book.ID < right.Book.ID
}

// MyBook is the complete learner-facing My Books read model. Acquired is nil
// for a metadata-only Book; when present it contains only the current
// owner-scoped acquired source and its derived analysis state.
type MyBook struct {
	Book                 Book
	Cover                BookCover
	ReadingUnit          *BookReadingUnit
	ClassicalPreparation *ClassicalPreparationStatus
	EPUBAcquisition      *EPUBAcquisitionStatus
	// ClassicalGeneration is the latest failed device-file generation, nil when
	// none failed or a newer generation has not settled. Only the Book detail
	// read carries it.
	ClassicalGeneration *ClassicalGenerationFailure
	Acquired            *SourceMaterialSummary
	// HasPendingLibraryFile reports a pushed Library file waiting to be
	// imported. The Reading browse and the Book detail read carry it.
	HasPendingLibraryFile bool
	// DeviceFileReplaced reports that the Book's current generated Library file
	// replaced an earlier generated one after a confirmed Analysis update, so
	// Book detail tells the learner the Device will offer the replacement
	// (spec #3392, ticket #3413). Only the Book detail read carries it.
	DeviceFileReplaced bool
	IsCurrentReading   bool
	// ReadingBucket is the bucket the reading state projection gives the Book.
	// It is empty for a MyBook that was not read through a store projection.
	ReadingBucket ReadingBucket
	// LastRead is the end of the Book's latest Page visit, nil when it has none.
	LastRead               *time.Time
	CompletionCount        int
	LatestCompletionAt     *time.Time
	LatestCompletionSource ReadingCompletionSource
	// LatestCompletionDeviceName names the Device whose Finished Book status
	// recorded the latest completion, when that completion came from a Device.
	LatestCompletionDeviceName string
	CoverageMatureTokens       int64
	CoverageInStudyTokens      int64
	CoverageTotalTokens        int64
	// ReadingPosition is the Book's latest Position report, nil when none was
	// recorded.
	ReadingPosition *ReadingPosition
	// DocumentLinks are the Document digests linked to the Book. Only the Book
	// detail read carries them.
	DocumentLinks []BookDocumentLink
	// SnapshotConvention is the current snapshot's schema version and matched
	// Markup convention, nil when the Book has no current snapshot. Only the
	// Book detail read carries it.
	SnapshotConvention *SnapshotConvention
	// UnmatchedVerseLayout is the Unmatched verse layout diagnostic for the
	// Book's current text, nil when the Book was not judged. Only the Book detail
	// read carries it; it is computed on every render and never stored.
	UnmatchedVerseLayout *UnmatchedVerseLayoutResult
}

// WorkflowBucket is the Book's visible bucket: the reading state projection's
// answer (ADR 0153). A MyBook a caller built without a projection answer has
// no bucket.
func (m MyBook) WorkflowBucket() MyBookBucket {
	switch m.ReadingBucket {
	case ReadingBucketStarted:
		return MyBookBucketStarted
	case ReadingBucketOnHold:
		return MyBookBucketOnHold
	case ReadingBucketRead:
		return MyBookBucketRead
	case ReadingBucketToRead:
		return MyBookBucketToRead
	default:
		return MyBookBucketNone
	}
}

// ChosenBucket reports the Book's visible bucket and whether it has one. Every
// Book in Reading has exactly one; a Book with no projection answer has none.
func (m MyBook) ChosenBucket() (MyBookBucket, bool) {
	bucket := m.WorkflowBucket()
	return bucket, bucket != MyBookBucketNone
}

// ValidateMembership rejects a Book in Reading that has no visible bucket.
// Every Book in Reading has exactly one.
func (m MyBook) ValidateMembership() error {
	if _, ok := m.ChosenBucket(); !ok {
		return ErrBookNotChosen
	}
	return nil
}

// CanMarkPreviouslyRead reports whether My Books offers the "Mark as previously
// read" action. Only a To Read Book qualifies: marking a Started, On hold or
// Read Book would rewrite a reading the learner already recorded.
func (m MyBook) CanMarkPreviouslyRead() bool {
	return m.WorkflowBucket() == MyBookBucketToRead &&
		strings.TrimSpace(m.Book.LanguageTag) != ""
}

// ErrInvalidBrowseFilter refuses a My Books bucket filter other than the empty
// filter or To Read. It lives in domain so callers can tell a bad request from
// a read failure.
var ErrInvalidBrowseFilter = errors.New("invalid My Books bucket filter")

// MatchesBrowseFilter reports whether a visible bucket belongs in the legacy
// bucket or read-history selection. An empty filter matches every visible
// bucket.
func (b MyBookBucket) MatchesBrowseFilter(disposition string, readHistory bool) bool {
	if readHistory {
		return b == MyBookBucketRead
	}
	if disposition == "" {
		return b != MyBookBucketNone
	}
	switch disposition {
	case string(MyBookBucketToRead):
		return b == MyBookBucketToRead
	default:
		return false
	}
}

// AcceptsAnalysisChange reports whether an Analysis update or source structure
// update may be offered: the Book is in Reading and is not Read.
func (m MyBook) AcceptsAnalysisChange() bool {
	bucket := m.WorkflowBucket()
	return bucket != MyBookBucketNone && bucket != MyBookBucketRead
}

// Classification classifies this Book's Analysis evidence with its bucket and
// language, so eligibility reflects the learner's Book. A Book with no
// acquired source has no signals.
func (m MyBook) Classification() BookEvidenceClassification {
	var signals AnalysisSignals
	if m.Acquired != nil {
		signals = m.Acquired.Signals
		signals.PipelineOutdated = m.Acquired.AnalysisUpdate != nil
	}
	if m.ReadingUnit != nil {
		signals.ClassicalPreparation = ClassicalPreparationSignalFor(m.ClassicalPreparation, m.ReadingUnit)
	}
	if m.EPUBAcquisition != nil {
		signals.EPUBAcquisition = m.EPUBAcquisition
	}
	return ClassifyBookEvidence(signals, m.AcceptsAnalysisChange(), m.Book.LanguageTag)
}

// EvidenceState classifies the acquired evidence shown in My Books.
func (m MyBook) EvidenceState() BookEvidenceState {
	return m.Classification().Evidence
}

// AwaitingPreparation reports a classical Book whose imported analysis is not
// yet in effect. Ordinary catalogue and acquisition Books are never awaiting
// preparation, and a classical Book stops awaiting preparation once its
// current analysis is published.
func (m MyBook) AwaitingPreparation() bool {
	return m.ReadingUnit != nil && !m.Classification().AnalysisInEffect()
}

func (b Book) Validate() error {
	if strings.TrimSpace(b.OwnerID) == "" {
		return errors.New("domain: book owner is required")
	}
	if strings.TrimSpace(b.Title) == "" {
		return errors.New("domain: book title is required")
	}
	if strings.TrimSpace(b.MetadataProvenance) == "" {
		return errors.New("domain: book metadata provenance is required")
	}
	switch b.MetadataProvenance {
	// catalog_sync is kept only for Books added before ADR 0147 retired the
	// Catalog; nothing writes it now.
	case MetadataProvenanceCatalogueSync, MetadataProvenanceAcquisition, MetadataProvenanceBackfill, MetadataProvenanceOperatorRegistration:
	default:
		return errors.New("domain: invalid book metadata provenance")
	}
	if strings.TrimSpace(b.LanguageTag) == "" {
		return errors.New("domain: book language is required")
	}
	if b.LanguageTag != canonicalization.NormalizeLanguage(b.LanguageTag) {
		return errors.New("domain: book language must be canonical")
	}
	return nil
}

func (a BookAlias) Validate() error {
	if strings.TrimSpace(a.OwnerID) == "" || strings.TrimSpace(a.BookID) == "" {
		return errors.New("domain: book alias identity is required")
	}
	if a.AliasType != AliasStrongBibliographic {
		return errors.New("domain: invalid book alias type")
	}
	if strings.TrimSpace(a.Namespace) == "" || strings.TrimSpace(a.Value) == "" {
		return errors.New("domain: book alias namespace and value are required")
	}
	return nil
}
