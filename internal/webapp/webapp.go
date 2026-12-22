// Package webapp provides Mouseion's authenticated server-rendered web client.
package webapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmareview"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/studyrules"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

const (
	// csrfCookie is the base name; the active name comes from
	// PublicAddress.CookieName, which adds __Host- under https://.
	csrfCookie     = "mouseion_csrf"
	maxRequestBody = 4 << 20
)

// ShellStore provides the study-language settings and the book cover reads
// shared by the application shell and every learner surface.
type ShellStore interface {
	ListStudyLanguages(context.Context, string) ([]domain.StudyLanguage, error)
	ListStudyProgressLanguages(context.Context, string) ([]domain.StudyLanguage, error)
	GetStoredActiveStudyLanguage(context.Context, string) (string, error)
	SetActiveStudyLanguage(context.Context, string, string) error
	// OnboardingEreaderStepSkipped and SkipOnboardingEreaderStep read and record
	// the learner's skip of the onboarding checklist's e-reader step.
	OnboardingEreaderStepSkipped(context.Context, string) (bool, error)
	SkipOnboardingEreaderStep(context.Context, string, time.Time) error
	MostRecentlyActivatedStudyLanguage(context.Context, string) (string, error)
	GetActiveBookCoverResource(context.Context, string, string) (domain.BookCoverResource, error)
}

// MyBooksStore provides the Reading (/library/**) browse, intent,
// reading-history, and metadata-refresh reads and writes.
type MyBooksStore interface {
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	// GetBookDetailWithChapter is GetBookDetail with the Reading position's
	// chapter, or the reason there is none. Only Book detail and the Current
	// reading ask for it.
	GetBookDetailWithChapter(context.Context, string, string) (domain.MyBook, error)
	ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error)
	ListMyBooksBrowse(context.Context, string, string, string, string, bool, int, int) (domain.MyBooksBrowseResult, error)
	// MarkBookPreviouslyRead records an unstarted To Read Book as Previously
	// read at the caller's completion time in one transition.
	MarkBookPreviouslyRead(context.Context, string, string, time.Time) error
}

// ReadingStore provides the Reading (/reading/**) surface: the owner-scoped
// book reads, the current reading lifecycle, the lemma review seam, and the
// vocabulary browse shown beside the current reading.
type ReadingStore interface {
	GetBook(context.Context, string, string) (domain.Book, error)
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	ListSourceMaterials(context.Context, string) ([]domain.SourceMaterialSummary, error)
	ResolveBookID(context.Context, string, string) (string, bool, error)
	ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error)
	// GetCurrentReadingAcrossLanguages is the one Current reading across every
	// study language, for Reading at /reading.
	GetCurrentReadingAcrossLanguages(context.Context, string) (domain.CurrentReading, error)
	ListVocabularyBrowsePage(context.Context, string, string, domain.VocabularyBrowseQuery) (domain.VocabularyBrowsePage, error)
	// ListVocabularyBrowseBooks returns the learner's Books in one study
	// language for the Vocabulary Book selector, including Books without a
	// current completed analysis, ordered case-insensitively by title and then
	// Book id.
	ListVocabularyBrowseBooks(context.Context, string, string) ([]domain.MyBook, error)
	lemmareview.Store
}

// VocabularyStore provides the Corpus (/corpus/**) concordance and
// sentence study reads.
type VocabularyStore interface {
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	// GetCurrentReadingAcrossLanguages is the one Current reading across every
	// study language, which a fresh concordance lookup prefers when it is in the
	// page's language.
	GetCurrentReadingAcrossLanguages(context.Context, string) (domain.CurrentReading, error)
	ListVocabularyConcordance(context.Context, string, string, domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	GetVocabularySentenceStudy(context.Context, string, string, string, string, string, int64, int64, string) (domain.SentenceStudy, error)
}

// CatalogsStore provides the Catalog's owner-scoped reads and Classical adds.
type CatalogsStore interface {
	// The built-in Classical catalog is read from the release and writes only
	// Books in Reading: Add creates one To Read Book per Reading unit, or
	// returns the existing one. Legacy rows are checked installation-wide before
	// any write.
	ListLegacyLanguageRows(context.Context, string) ([]domain.LegacyLanguageRows, error)
	ListOwnedClassicalReadingUnits(context.Context, string) ([]classical.OwnedReadingUnit, error)
	AddClassicalReadingUnits(context.Context, string, []string) (classical.AddReport, error)
}

// CatalogueReadStore records a Classical Reading unit as Previously read at
// the caller's completion time, creating its Book as Read or recording the
// completion on the existing one without acquiring or preparing anything.
type CatalogueReadStore interface {
	MarkClassicalReadingUnitPreviouslyRead(context.Context, string, string, time.Time) (domain.CatalogueReadResult, error)
}

// DevicesStore issues and lists the learner's Devices; *auth.DeviceService
// satisfies it.
type DevicesStore interface {
	IssueDevice(context.Context, string, string) (auth.DeviceCredential, error)
	ListDevices(context.Context, string) ([]domain.Device, error)
	RevokeDevice(context.Context, string, string) error
}

// DeviceReadSpanStore reports which of the learner's Devices sent Page visits
// but no Read spans in a window, so the Devices page can ask to update the
// plugin on them. A nil store shows no notice.
type DeviceReadSpanStore interface {
	DevicesWithoutReadSpans(context.Context, string, time.Time) ([]string, error)
}

// CalibreLibrariesStore issues and lists the learner's Calibre libraries;
// *auth.CalibreService satisfies it.
type CalibreLibrariesStore interface {
	IssueCalibreLibrary(context.Context, string, string) (auth.CalibreCredential, error)
	ListCalibreLibraries(context.Context, string) ([]domain.CalibreLibrary, error)
	RevokeCalibreLibrary(context.Context, string, string) error
}

// BookPushProvenanceStore reads which Calibre library pushed a Book. A nil
// store leaves Book detail without the Pushed from line.
type BookPushProvenanceStore interface {
	BookPushProvenance(ctx context.Context, owner, bookID string) (domain.BookPushProvenance, bool, error)
}

// JobsStore provides the one Book preparation list Activity shows, and the
// Books in preparation the header's activity pill counts.
type JobsStore interface {
	ListBookPreparationJobs(context.Context, string) ([]domain.BookPreparationJob, error)
	// BooksInPreparation is the ids of the learner's Books with a queued or
	// running preparation, acquisition or analysis job, in id order.
	BooksInPreparation(context.Context, string) ([]string, error)
}

// BookSnapshotConventionStore reads a Book's current snapshot schema version
// and matched Markup convention for Book detail. A nil store shows no
// Markup convention row.
type BookSnapshotConventionStore interface {
	CurrentSnapshotConvention(ctx context.Context, owner, sourceID string) (domain.SnapshotConvention, error)
}

// BookSnapshotTextStore reads the selected (Main text) unit texts of one exact
// snapshot for Book detail's Unmatched verse layout diagnostic. A nil store
// leaves the Book unjudged.
type BookSnapshotTextStore interface {
	SnapshotSelectedUnitTexts(ctx context.Context, owner, sourceID, snapshotID string) ([]string, error)
}

// StoreDependencies groups the persistence capabilities consumed by the web
// application, one interface per learner surface. Production supplies one
// persistence store to every field; overlapping method sets are intentional.
type StoreDependencies struct {
	Shell         ShellStore
	MyBooks       MyBooksStore
	Reading       ReadingStore
	Vocabulary    VocabularyStore
	Catalogs      CatalogsStore
	CatalogueRead CatalogueReadStore
	Jobs          JobsStore
	Study         StudyStore
	Devices       DevicesStore
	// DeviceReadSpans tells which Devices read without sending Read spans, so
	// the Devices page can ask to update the plugin on them.
	DeviceReadSpans DeviceReadSpanStore
	// UnlinkedDocuments lists and links the Documents Devices pushed that no
	// Book is linked to.
	UnlinkedDocuments UnlinkedDocumentStore
	// AmbiguousDocuments lists and resolves the pushed Documents that several
	// Books carry.
	AmbiguousDocuments AmbiguousDocumentStore
	// DocumentUnlinks lists the confirmed Document links and unlinks one.
	DocumentUnlinks  DocumentUnlinkStore
	CalibreLibraries CalibreLibrariesStore
	PushProvenance   BookPushProvenanceStore
	// AnalysisExport streams a Book's published analysis as CoNLL-U.
	AnalysisExport BookAnalysisExportStore
	// Lookups lists the Lookups of a Book's linked digests on Book detail.
	Lookups BookLookupsStore
	// Highlights lists the Highlights of a Book's linked digests on Book detail.
	Highlights BookHighlightsStore
	// ReadingTime reads a Book's Reading time from its linked digests' Page
	// visits on Book detail.
	ReadingTime BookReadingTimeStore
	// ReadSpans reads the Book's Read spans that could not be placed in its
	// current analysis, by reason, on Book detail.
	ReadSpans BookReadSpansStore
	// OlderCopyDevices reads the Devices reading an older copy of the Book, on
	// Book detail.
	OlderCopyDevices BookOlderCopyDevicesStore
	// ReadingShare reads what the learner read of the Book's selected units, on
	// Book detail.
	ReadingShare BookReadingShareStore
	// Encounters reads how many times the learner met each word while reading
	// the Book, from its linked Read spans.
	Encounters BookEncountersStore
	// ReadingFeed tells whether the Reading feed serves a Book, for Book
	// detail's KOReader hint.
	ReadingFeed BookReadingFeedStore
	// SnapshotConvention reads a Book's current snapshot schema version and
	// matched Markup convention, on Book detail.
	SnapshotConvention BookSnapshotConventionStore
	// SnapshotText reads the selected unit texts of a Book's current snapshot,
	// on Book detail.
	SnapshotText BookSnapshotTextStore
}

// BookAnalysisExportStore streams a Book's published analysis for its CoNLL-U
// download. A nil store offers no download.
type BookAnalysisExportStore interface {
	ExportBookAnalysis(ctx context.Context, owner, bookID string, sink domain.AnalysisExportSink) error
}

type (
	csrfFailureContextKey struct{}
	Analysis              interface {
		SubmitReadingBookAnalysis(context.Context, string, string, string) (domain.AnalysisJobHandle, error)
		Get(context.Context, string, int64) (domain.AnalysisJobStatus, error)
		Reconcile(context.Context, string, int64) (domain.AnalysisJobStatus, error)
		Retry(context.Context, string, int64) (domain.AnalysisJobHandle, error)
		// RetryClassicalGeneration re-enqueues a failed device-file generation.
		RetryClassicalGeneration(context.Context, string, string) (domain.ClassicalGenerationHandle, error)
		Cancel(context.Context, string, int64) (domain.AnalysisJobStatus, error)
		EnqueueBrowseCountRebuild(context.Context, string, string) error
		GetCompletedAnalysis(context.Context, string, string, string) (domain.CompletedAnalysis, error)
	}
)

// ClassicalPreparation is the To Read preparation seam for a classical Book.
// A nil seam leaves Reading changes working without a preparation job.
type ClassicalPreparation interface {
	SubmitClassicalPreparation(context.Context, string, string) (domain.ClassicalPreparationHandle, error)
}

// EPUBAcquisition enqueues the durable acquisition job a Catalog Book needs
// before its analysis can start.
type EPUBAcquisition interface {
	SubmitEPUBAcquisition(context.Context, string, string) (domain.EPUBAcquisitionHandle, error)
}

// AnalysisUpdates offers and submits learner-confirmed Analysis updates
// (ADR 0107). A nil seam offers nothing, as when the current Analysis
// pipeline identity is unknown.
type AnalysisUpdates interface {
	AnalysisUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.AnalysisUpdateCandidate, error)
	SubmitAnalysisUpdate(ctx context.Context, owner, bookID, sourceID, expectedRunID, expectedTarget string) (domain.AnalysisJobHandle, error)
}

// SourceStructureUpdates offers and submits learner-confirmed Source structure
// updates (ADR 0103). A nil seam offers nothing.
type SourceStructureUpdates interface {
	SourceStructureUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.SourceStructureUpdateCandidate, error)
	SubmitSourceStructureUpdate(ctx context.Context, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation) (domain.AnalysisJobHandle, error)
}

type AnalysisInsights interface {
	Coverage(context.Context, string, string) (domain.AnalysisCoverage, error)
}

// Services keeps UI dependencies explicit and makes web-level tests independent of infrastructure.
type Services struct {
	Auth             *auth.Service
	WebAuth          *webauth.Handler
	Store            StoreDependencies
	Analysis         Analysis
	AnalysisUpdates  AnalysisUpdates
	SourceStructures SourceStructureUpdates
	// ClassicalPreparation prepares a classical Book when it moves to To Read.
	ClassicalPreparation ClassicalPreparation
	// EPUBAcquisition enqueues the durable download and import an EPUB Book
	// needs before analysis.
	EPUBAcquisition EPUBAcquisition
	// ReadingIntent carries out a Book's reading intent: the To Read
	// Reading transition, the route to Classical preparation or EPUB
	// analysis, and the operator log line. A nil module composes one from the
	// handler's live services, so a test that replaces one service before a
	// move is observed.
	ReadingIntent    *readingintent.Module
	AnalysisInsights AnalysisInsights
	// Study enqueues Study material preparation. It may be nil, in which case
	// the Study page only reports what is ready.
	Study Study
	// StudyScheduler computes a word's next state when a Study card is graded.
	// It is required for grading; the FSRS adapter in internal/studyrules is
	// the implementation.
	StudyScheduler domain.StudyScheduler
	// StudyRecaller reports a word's predicted recall for Study scheduling and
	// previews. The FSRS adapter in internal/studyrules implements it alongside
	// StudyScheduler.
	StudyRecaller domain.StudyRecaller
	// Dictionary is the imported dictionary a source-evidence word's Study card
	// reads its cited entries from. It may be nil, in which case the card shows
	// no dictionary outline.
	Dictionary   enrichment.LexicalProvider
	Capabilities analyzer.CapabilityProvider
	// LemmaReview is the lemma review workflow. NewWithError derives one from
	// the Reading store and Analysis when it is nil.
	LemmaReview *lemmareview.Service
	// Classical is the built-in, read-only Classical catalog from the release's
	// embedded manifest. NewWithError loads the embedded one when nil.
	Classical *classical.Catalog
	// PublicAddress is the address Mouseion is reached at, built from
	// MOUSEION_PUBLIC_URL (ADR 0201 §4). Its zero value falls back to the
	// request's host and scheme.
	PublicAddress   webauth.PublicAddress
	SessionLifetime time.Duration
	// InteractiveReadTimeout bounds Browse and Concordance reads; zero uses
	// defaultInteractiveReadTimeout.
	InteractiveReadTimeout time.Duration
	// Clock reports the current time for time-dependent behaviour such as the
	// Study day. It is required: NewWithError fails when it is nil, so the web
	// app never silently falls back to the wall clock. It is a plain function
	// so a test can pass a controllable clock whose state the handler shares.
	Clock func() time.Time
	// ActivityClock reports the current time the Activity page words its
	// moments at. NewWithError uses Clock when it is nil, so the production
	// server reads one clock; the fixture server pins it to a deterministic
	// reference while the rest of the app keeps the real clock.
	ActivityClock func() time.Time
	// StudyAvailable reports whether Study serves a study language.
	// NewWithError uses studyrules.Available when it is nil. It is passed in rather
	// than read from the card policy so handlers built side by side (parallel
	// tests) need no process-wide state.
	StudyAvailable func(language string) bool
}

// defaultInteractiveReadTimeout stays below the 9s htmx request timeout so the
// server's recoverable timeout page wins over the browser-side one.
const defaultInteractiveReadTimeout = 8 * time.Second

type Handler struct {
	services Services
	mux      *http.ServeMux
	// languagePages are the per-language routes served under /{language}/.
	languagePages map[string]languagePrefixed
	// productionChoiceUndoOnce and productionChoiceUndoKey hold the
	// process-local key that signs Production choice undo tokens.
	productionChoiceUndoOnce sync.Once
	productionChoiceUndoKey  []byte
	productionChoiceUndoErr  error
	// productionReportCueOnce and productionReportCueKey hold the process-local
	// key that signs a Production card's report cue tokens.
	productionReportCueOnce sync.Once
	productionReportCueKey  []byte
	productionReportCueErr  error
}

// now returns the current time from the injected clock.
func (h *Handler) now() time.Time { return h.services.Clock() }

// activityNow returns the current time the Activity page words its moments at.
func (h *Handler) activityNow() time.Time { return h.services.ActivityClock() }

func (h *Handler) interactiveReadTimeout() time.Duration {
	if h.services.InteractiveReadTimeout > 0 {
		return h.services.InteractiveReadTimeout
	}
	return defaultInteractiveReadTimeout
}

// NewWithError builds the handler, filling in services the caller may leave
// unset and registering every route.
func NewWithError(s Services) (*Handler, error) {
	s, err := withDefaults(s)
	if err != nil {
		return nil, err
	}
	h := &Handler{services: s, mux: http.NewServeMux()}
	h.registerRoutes()
	return h, nil
}

// loadClassicalCatalog loads the release's embedded Classical catalog. A test
// replaces it to reach the constructor's failed-load path, which the embedded
// manifest never takes.
var loadClassicalCatalog = classical.LoadCatalog

// withDefaults fills the services a handler cannot run without: the clocks,
// Study availability, the Study service, and the Classical catalog
// loaded from the embedded manifest.
func withDefaults(s Services) (Services, error) {
	if s.Clock == nil {
		return Services{}, errors.New("webapp: Clock is required")
	}
	if s.ActivityClock == nil {
		s.ActivityClock = s.Clock
	}
	if s.StudyAvailable == nil {
		s.StudyAvailable = studyrules.Available
	}
	if s.LemmaReview == nil {
		s.LemmaReview = lemmareview.New(lemmareview.Config{Store: s.Store.Reading, BrowseCounts: s.Analysis})
	}
	if s.Classical == nil {
		catalog, err := loadClassicalCatalog(classical.ManifestJSONL)
		if err != nil {
			return Services{}, fmt.Errorf("webapp: load Classical catalog manifest: %w", err)
		}
		s.Classical = catalog
	}
	return s, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	r = h.withTheme(r)
	if next, ok := h.matchLanguagePage(r); ok {
		next.ServeHTTP(w, r)
		return
	}
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) user(next http.Handler) http.Handler {
	return h.services.WebAuth.RequireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := user(r)
		view, err := h.loadShellView(r.Context(), u.ID)
		if err != nil {
			fail(w, err)
			return
		}
		if view != nil {
			view.due = dueRead{load: h.studyDueLoader(view, u.ID), now: h.now()}
			view.status = statusRead{load: studyStatusLoader(h.services.Store.Study, u.ID)}
			books := h.headerBooksLoader(u.ID)
			view.activity = activityRead{preparing: h.booksInPreparationLoader(u.ID), attention: h.booksNeedingAttentionLoader(books, h.now), popover: h.activityPopoverLoader(u.ID, books)}
			r = r.WithContext(context.WithValue(r.Context(), shellViewContextKey{}, view))
		}
		next.ServeHTTP(w, r)
	}))
}

func render(w http.ResponseWriter, r *http.Request, component interface {
	Render(context.Context, io.Writer) error
},
) {
	if _, failed := r.Context().Value(csrfFailureContextKey{}).(error); failed {
		return
	}
	var body bytes.Buffer
	if err := component.Render(r.Context(), &body); err != nil {
		http.Error(w, "unable to render page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := body.WriteTo(w); err != nil {
		return
	}
}

func (h *Handler) csrf(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(h.services.PublicAddress.CookieName(csrfCookie)); err == nil && len(c.Value) >= 32 {
		return c.Value
	}
	token := h.rotateCSRF(w, r)
	if token == "" {
		return ""
	}
	return token
}

func (h *Handler) rotateCSRF(w http.ResponseWriter, r *http.Request) string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Printf("generate CSRF token: %v", err)
		*r = *r.WithContext(context.WithValue(r.Context(), csrfFailureContextKey{}, err))
		http.Error(w, "unable to establish CSRF protection", http.StatusInternalServerError)
		return ""
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	name := h.services.PublicAddress.CookieName(csrfCookie)
	http.SetCookie(w, webauth.NewCookie(name, token, h.services.PublicAddress, int(h.services.SessionLifetime.Seconds())))
	return token
}

// checkCSRF authorizes a mutation. The URL, or the Book a Book-addressed action
// names, carries the language (ADR 0131); the token is the bare secret.
func (h *Handler) checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie(h.services.PublicAddress.CookieName(csrfCookie))
	token := r.FormValue("csrf_token")
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(token)) != 1 {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

func (h *Handler) setSession(w http.ResponseWriter, token string) {
	name := h.services.PublicAddress.CookieName(webauth.CookieName)
	http.SetCookie(w, webauth.NewCookie(name, token, h.services.PublicAddress, int(h.services.SessionLifetime.Seconds())))
}

func (h *Handler) clearSession(w http.ResponseWriter) {
	name := h.services.PublicAddress.CookieName(webauth.CookieName)
	http.SetCookie(w, webauth.NewCookie(name, "", h.services.PublicAddress, -1))
}

func (h *Handler) clearCSRF(w http.ResponseWriter) {
	name := h.services.PublicAddress.CookieName(csrfCookie)
	http.SetCookie(w, webauth.NewCookie(name, "", h.services.PublicAddress, -1))
}

func redirect(w http.ResponseWriter, r *http.Request, path string) {
	// SafeReturnPath preserves local navigation while rejecting absolute and
	// scheme-relative destinations supplied through request parameters.
	http.Redirect(w, r, webauth.SafeReturnPath(path), http.StatusSeeOther) // #nosec G710 -- SafeReturnPath rejects external redirect destinations.
}
func user(r *http.Request) domain.User { u, _ := webauth.UserFromContext(r.Context()); return u }
func isPartialHTMXRequest(r *http.Request) bool {
	return r.Header.Get("Hx-Request-Type") == "partial"
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("mouseion: %v", err)
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func renderStatus(w http.ResponseWriter, r *http.Request, status int, component interface {
	Render(context.Context, io.Writer) error
},
) {
	if _, failed := r.Context().Value(csrfFailureContextKey{}).(error); failed {
		return
	}
	var body bytes.Buffer
	if err := component.Render(r.Context(), &body); err != nil {
		http.Error(w, "unable to render page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := body.WriteTo(w); err != nil {
		return
	}
}
