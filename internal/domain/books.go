package domain

import (
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

const (
	LanguageUnknown                 = "unknown"
	LanguageChosen                  = "chosen"
	MetadataProvenanceCatalogueSync = "catalog_sync"
	MetadataProvenanceAcquisition   = "acquisition"
	AliasCatalogEntry               = "catalog_entry"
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
	BookCoverNone                          = "none"
	BookCoverPending                       = "pending"
	BookCoverAvailable                     = "available"
	BookCoverUnavailable                   = "unavailable"
)

type BookEvidenceState string

const (
	BookUnavailable        BookEvidenceState = "unavailable"
	BookNotAcquired        BookEvidenceState = "not_acquired"
	BookAcquiredUnassessed BookEvidenceState = "acquired_unassessed"
	BookAnalyzed           BookEvidenceState = "analyzed"
	BookStale              BookEvidenceState = "stale"
)

type BookDisposition string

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
	BookDispositionInbox  BookDisposition = "inbox"
	BookDispositionToRead BookDisposition = "to_read"
)

const (
	ReadingCompletionCurrentReading ReadingCompletionSource = "primary_goal"
	ReadingCompletionPreviouslyRead ReadingCompletionSource = "previously_read_import"
	// ReadingCompletionDevice is a completion a Device's Finished Book status
	// recorded. Only that Device may withdraw it, by taking the status back.
	ReadingCompletionDevice ReadingCompletionSource = "device"
)

type Book struct {
	ID, OwnerID, Title, Author, MetadataProvenance, LanguageState, LanguageTag string
	CreatedAt, UpdatedAt                                                       time.Time
}

type BookAlias struct {
	ID, OwnerID, BookID, ConnectionID, AliasType, Namespace, Value string
	CreatedAt                                                      time.Time
}

// BookCover is the byte-free cover projection used by collection views.
type BookCover struct {
	State  string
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
// for metadata-only membership; when present it contains only the current
// owner-scoped acquired source and its derived analysis state.
type MyBook struct {
	Book                 Book
	Cover                BookCover
	ReadingUnit          *BookReadingUnit
	ClassicalPreparation *ClassicalPreparationStatus
	EPUBAcquisition      *EPUBAcquisitionStatus
	Acquired             *SourceMaterialSummary
	// HasPendingLibraryFile reports a pushed Library file waiting to be
	// imported. The Reading browse and the Book detail read carry it.
	HasPendingLibraryFile bool
	Disposition           BookDisposition
	DispositionRevision   int64
	IsToRead              bool
	IsCurrentReading      bool
	// ReadingBucket is the bucket the reading state projection gives the Book.
	// It is empty for a MyBook that was not read through a store projection.
	ReadingBucket          ReadingBucket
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
}

// WorkflowBucket is the Book's visible bucket: the reading state projection's
// answer (ADR 0153). A MyBook a lightweight caller built without a projection
// answer keeps the retired disposition and history derivation so zero-value
// renders still show their rows.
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
	case "":
		return m.legacyWorkflowBucket()
	default:
		return MyBookBucketNone
	}
}

// legacyWorkflowBucket is the pre-projection derivation for a MyBook that was
// not read through a store projection.
func (m MyBook) legacyWorkflowBucket() MyBookBucket {
	if m.IsCurrentReading {
		return MyBookBucketStarted
	}
	disposition := m.Disposition
	if disposition == "" {
		if m.IsToRead {
			disposition = BookDispositionToRead
		} else {
			disposition = BookDispositionInbox
		}
	}
	switch disposition {
	case BookDispositionToRead:
		return MyBookBucketToRead
	case BookDispositionInbox:
		if m.CompletionCount > 0 {
			return MyBookBucketRead
		}
		return MyBookBucketNone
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

// ValidateMembership rejects a Book with active My Books membership that has
// no visible bucket. Every Book in Reading has exactly one.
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
		m.Book.LanguageState == LanguageChosen
}

// MatchesBrowseFilter reports whether a visible bucket belongs in the legacy
// disposition or read-history selection. An empty disposition matches every
// visible bucket.
func (b MyBookBucket) MatchesBrowseFilter(disposition BookDisposition, readHistory bool) bool {
	if readHistory {
		return b == MyBookBucketRead
	}
	if disposition == "" {
		return b != MyBookBucketNone
	}
	switch disposition {
	case BookDispositionToRead:
		return b == MyBookBucketToRead
	default:
		return false
	}
}

// PersistedDisposition reports the underlying disposition for disposition
// buckets. Started, On hold and Read are derived buckets without such a value.
func (b MyBookBucket) PersistedDisposition() (BookDisposition, bool) {
	if b == MyBookBucketToRead {
		return BookDispositionToRead, true
	}
	return "", false
}

// Classification classifies this Book's Analysis evidence with its disposition
// and chosen language, so eligibility reflects the learner's Book. A Book with
// no acquired source has no signals.
func (m MyBook) Classification() BookEvidenceClassification {
	var signals AnalysisSignals
	if m.Acquired != nil {
		signals = m.Acquired.Signals
		signals.PipelineOutdated = m.Acquired.AnalysisUpdate != nil
	}
	signals.CurrentReading = m.IsCurrentReading
	if m.ReadingUnit != nil {
		signals.ClassicalPreparation = ClassicalPreparationSignalFor(m.ClassicalPreparation, m.ReadingUnit)
	}
	if m.EPUBAcquisition != nil {
		signals.EPUBAcquisition = m.EPUBAcquisition
	}
	language := ""
	if m.Book.LanguageState == LanguageChosen {
		language = m.Book.LanguageTag
	}
	return ClassifyBookEvidence(signals, m.Disposition, language)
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

func (d BookDisposition) Validate() error {
	switch d {
	case BookDispositionInbox, BookDispositionToRead:
		return nil
	default:
		return errors.New("domain: invalid book disposition")
	}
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
	case MetadataProvenanceCatalogueSync, MetadataProvenanceAcquisition, MetadataProvenanceBackfill, MetadataProvenanceOperatorRegistration:
	default:
		return errors.New("domain: invalid book metadata provenance")
	}
	switch b.LanguageState {
	case LanguageUnknown:
		if b.LanguageTag != "" {
			return errors.New("domain: unknown book language cannot have a tag")
		}
	case LanguageChosen:
		if strings.TrimSpace(b.LanguageTag) == "" {
			return errors.New("domain: chosen book language requires a tag")
		}
		if b.LanguageTag != canonicalization.NormalizeLanguage(b.LanguageTag) {
			return errors.New("domain: chosen book language must be canonical")
		}
	default:
		return errors.New("domain: invalid book language state")
	}
	return nil
}

func (a BookAlias) Validate() error {
	if strings.TrimSpace(a.OwnerID) == "" || strings.TrimSpace(a.BookID) == "" {
		return errors.New("domain: book alias identity is required")
	}
	if a.AliasType != AliasCatalogEntry && a.AliasType != AliasStrongBibliographic {
		return errors.New("domain: invalid book alias type")
	}
	if strings.TrimSpace(a.Namespace) == "" || strings.TrimSpace(a.Value) == "" {
		return errors.New("domain: book alias namespace and value are required")
	}
	return nil
}
