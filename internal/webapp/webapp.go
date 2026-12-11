// Package webapp provides Mouseion's authenticated server-rendered web client.
package webapp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmareview"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

const (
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
	// read in one transition.
	MarkBookPreviouslyRead(context.Context, string, string) error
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

// CatalogueReadStore records a Classical Reading unit as Previously read,
// creating its Book as Read or recording the completion on the existing one
// without acquiring or preparing anything.
type CatalogueReadStore interface {
	MarkClassicalReadingUnitPreviouslyRead(context.Context, string, string) (domain.CatalogueReadResult, error)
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
	// ReadingShare reads what the learner read of the Book's selected units, on
	// Book detail.
	ReadingShare BookReadingShareStore
	// Encounters reads how many times the learner met each word while reading
	// the Book, from its linked Read spans.
	Encounters BookEncountersStore
	// ReadingFeed tells whether the Reading feed serves a Book, for Book
	// detail's KOReader hint.
	ReadingFeed BookReadingFeedStore
}

// BookAnalysisExportStore streams a Book's published analysis for its CoNLL-U
// download. A nil store offers no download.
type BookAnalysisExportStore interface {
	ExportBookAnalysis(ctx context.Context, owner, bookID string, sink domain.AnalysisExportSink) error
}

type (
	csrfFailureContextKey struct{}
	Analysis              interface {
		SubmitReadingBookAnalysis(context.Context, string, string, string) (analysis.Handle, error)
		Get(context.Context, string, int64) (analysis.Status, error)
		Reconcile(context.Context, string, int64) (analysis.Status, error)
		Retry(context.Context, string, int64) (analysis.Handle, error)
		// RetryClassicalGeneration re-enqueues a failed device-file generation.
		RetryClassicalGeneration(context.Context, string, string) (analysis.ClassicalGenerationHandle, error)
		Cancel(context.Context, string, int64) (analysis.Status, error)
		EnqueueBrowseCountRebuild(context.Context, string, string) error
		GetCompletedAnalysis(context.Context, string, string, string) (analysis.CompletedAnalysis, error)
	}
)

// ClassicalPreparation is the To Read preparation seam for a classical Book.
// A nil seam leaves Reading changes working without a preparation job.
type ClassicalPreparation interface {
	SubmitClassicalPreparation(context.Context, string, string) (analysis.ClassicalPreparationHandle, error)
}

// EPUBAcquisition enqueues the durable acquisition job a Catalog Book needs
// before its analysis can start.
type EPUBAcquisition interface {
	SubmitEPUBAcquisition(context.Context, string, string) (analysis.EPUBAcquisitionHandle, error)
}

// AnalysisUpdates offers and submits learner-confirmed Analysis updates
// (ADR 0107). A nil seam offers nothing, as when the current Analysis
// pipeline identity is unknown.
type AnalysisUpdates interface {
	AnalysisUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.AnalysisUpdateCandidate, error)
	SubmitAnalysisUpdate(ctx context.Context, owner, bookID, sourceID, expectedRunID, expectedTarget string) (analysis.Handle, error)
}

// SourceStructureUpdates offers and submits learner-confirmed Source structure
// updates (ADR 0103). A nil seam offers nothing.
type SourceStructureUpdates interface {
	SourceStructureUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.SourceStructureUpdateCandidate, error)
	SubmitSourceStructureUpdate(ctx context.Context, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation) (analysis.Handle, error)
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
	// It is required for grading; the FSRS adapter in internal/study is the
	// implementation.
	StudyScheduler domain.StudyScheduler
	// StudyRecaller reports a word's predicted recall, which Keep going reads to
	// pick the Early review most worth the learner's time. The FSRS adapter in
	// internal/study implements it alongside StudyScheduler.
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
	Classical       *classical.Catalog
	SecureCookies   bool
	SessionLifetime time.Duration
	// InteractiveReadTimeout bounds Browse and Concordance reads; zero uses
	// defaultInteractiveReadTimeout.
	InteractiveReadTimeout time.Duration
	// Clock reports the current time for time-dependent behaviour such as the
	// Study day. NewWithError uses time.Now when it is nil. It is a plain
	// function so a test can pass a controllable clock whose state the handler
	// shares.
	Clock func() time.Time
	// ActivityClock reports the current time the Activity page words its
	// moments at. NewWithError uses Clock when it is nil, so the production
	// server reads one clock; the fixture server pins it to a deterministic
	// reference while the rest of the app keeps the real clock.
	ActivityClock func() time.Time
	// StudyAvailable reports whether Study serves a study language.
	// NewWithError uses study.Available when it is nil. It is passed in rather
	// than read from the card policy so handlers built side by side (parallel
	// tests) need no process-wide state.
	StudyAvailable func(language string) bool
}

// defaultInteractiveReadTimeout stays below the 9s htmx request timeout so the
// server's recoverable timeout page wins over the browser-side one.
const defaultInteractiveReadTimeout = 8 * time.Second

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

type Handler struct {
	services Services
	mux      *http.ServeMux
	// languagePages are the per-language routes served under /{language}/.
	languagePages map[string]languagePrefixed
}

func NewWithError(s Services) (*Handler, error) {
	if s.Clock == nil {
		s.Clock = time.Now
	}
	if s.ActivityClock == nil {
		s.ActivityClock = s.Clock
	}
	if s.StudyAvailable == nil {
		s.StudyAvailable = study.Available
	}
	if s.LemmaReview == nil {
		s.LemmaReview = lemmareview.New(lemmareview.Config{Store: s.Store.Reading, BrowseCounts: s.Analysis})
	}
	if s.Classical == nil {
		catalog, err := classical.LoadCatalog(classical.ManifestJSONL)
		if err != nil {
			return nil, fmt.Errorf("webapp: load Classical catalog manifest: %w", err)
		}
		s.Classical = catalog
	}
	h := &Handler{services: s, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /login", h.loginPage)
	h.mux.HandleFunc("POST /login", h.login)
	h.mux.HandleFunc("POST /onboarding", h.onboard)
	h.mux.Handle("POST /logout-all", h.user(http.HandlerFunc(h.logoutAll)))
	h.mux.Handle("GET /{$}", h.user(http.HandlerFunc(h.redirectRootToReading)))
	// Reading is one page at /reading (ADR 0155 §1). Its retired prefixed
	// addresses redirect there permanently, handled in matchLanguagePage.
	h.mux.Handle("GET /reading", h.user(http.HandlerFunc(h.library)))
	h.mux.Handle("GET /library", h.user(http.HandlerFunc(retiredLibraryRedirect)))
	h.mux.Handle("GET /reading/switch", h.user(http.HandlerFunc(h.switchReadingPage)))
	h.perLanguagePrefixedOnly(pageKindStudy, h.study)
	h.perLanguagePrefixedOnly(pageKindStudyKeepGoing, h.studyKeepGoing)
	h.mux.Handle("GET /study", h.user(http.HandlerFunc(h.studyOverview)))
	h.perLanguage(pageKindStudyReports, h.studyReports)
	h.perLanguage(pageKindStudyEvidence, h.studyEvidence)
	h.perLanguage(pageKindStudyScreening, h.studyScreening)
	h.mux.Handle("POST /onboarding/ereader/skip", h.user(http.HandlerFunc(h.skipOnboardingEreader)))
	h.mux.Handle("POST /study/status", h.user(http.HandlerFunc(h.setStudyStatus)))
	h.mux.Handle("POST /study/run", h.user(http.HandlerFunc(h.retiredStudyRunRedirect)))
	h.mux.Handle("GET /study/run/continue", h.user(http.HandlerFunc(retiredStudyRunPageRedirect)))
	h.mux.Handle("GET /study/run/done", h.user(http.HandlerFunc(retiredStudyRunPageRedirect)))
	h.mux.Handle("POST /study/priority", h.user(http.HandlerFunc(h.setStudyPriority)))
	h.mux.Handle("POST /study/batches/take", h.user(http.HandlerFunc(h.takeStudyBatch)))
	h.mux.Handle("POST /study/batches/decline", h.user(http.HandlerFunc(h.declineStudyBatch)))
	h.mux.Handle("POST /study/primer/batches/take", h.user(http.HandlerFunc(h.takePrimerBatch)))
	h.mux.Handle("POST /study/primer/batches/decline", h.user(http.HandlerFunc(h.declinePrimerBatch)))
	h.mux.Handle("POST /study/primer/grades", h.user(http.HandlerFunc(h.answerPrimerCard)))
	h.mux.Handle("POST /study/primer/discards", h.user(http.HandlerFunc(h.discardStudyPrimerCard)))
	h.mux.Handle("POST /study/grades", h.user(http.HandlerFunc(h.gradeStudyCard)))
	h.mux.Handle("POST /study/production/grades", h.user(http.HandlerFunc(h.gradeStudyProductionCard)))
	h.mux.Handle("POST /study/already-known", h.user(http.HandlerFunc(h.alreadyKnownStudyCard)))
	h.mux.Handle("POST /study/screening", h.user(http.HandlerFunc(h.confirmStudyScreening)))
	h.mux.Handle("POST /study/reports", h.user(http.HandlerFunc(h.reportStudyCard)))
	h.mux.Handle("POST /study/reports/{id}/dismiss", h.user(http.HandlerFunc(h.dismissStudyReport)))
	h.mux.Handle("GET /study/reports/{id}/remediation", h.user(http.HandlerFunc(h.studyRemediation)))
	h.mux.Handle("POST /study/reports/{id}/remediation", h.user(http.HandlerFunc(h.decideStudyRemediation)))
	h.mux.Handle("POST /study/reports/{id}/undo", h.user(http.HandlerFunc(h.undoStudyReport)))
	h.mux.Handle("POST /study/reports/{id}/next", h.user(http.HandlerFunc(h.nextAfterStudyReport)))
	h.mux.Handle("POST /study/discards", h.user(http.HandlerFunc(h.discardStudyCard)))
	h.mux.Handle("POST /study/discards/{id}/restore", h.user(http.HandlerFunc(h.restoreStudyDiscard)))
	h.mux.Handle("POST /study/discards/{id}/undo", h.user(http.HandlerFunc(h.undoStudyDiscard)))
	h.mux.Handle("POST /reading/books/{id}/reanalyze", h.user(http.HandlerFunc(h.reanalyzeToReadBook)))
	h.mux.Handle("POST /reading/books/{id}/retry-device-file", h.user(http.HandlerFunc(h.retryDeviceFile)))
	h.mux.Handle("POST /reading/books/{id}/analysis-update", h.user(http.HandlerFunc(h.updateToReadBookAnalysis)))
	h.mux.Handle("POST /reading/books/{id}/source-structure-update", h.user(http.HandlerFunc(h.updateBookSourceStructure)))
	h.mux.Handle("GET /books/{id}", h.user(http.HandlerFunc(h.bookDetailPage)))
	h.mux.Handle("GET /books/{id}/cover", h.user(http.HandlerFunc(h.bookCover)))
	h.mux.Handle("GET /books/{id}/analysis.conllu", h.user(http.HandlerFunc(h.bookAnalysisExport)))
	h.mux.Handle("POST /library/books/{id}/previously-read", h.user(http.HandlerFunc(h.markBookPreviouslyRead)))
	h.mux.Handle("GET /books/{id}/analyses/{runID}", h.user(http.HandlerFunc(h.analysisResult)))
	h.mux.Handle("POST /appearance", h.user(http.HandlerFunc(h.setAppearance)))
	h.mux.Handle("POST /logout", h.user(http.HandlerFunc(h.logout)))
	h.mux.Handle("GET /settings", h.user(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirect(w, r, "/reading")
	})))
	h.mux.Handle("GET /devices", h.user(http.HandlerFunc(h.devices)))
	h.mux.Handle("POST /devices", h.user(http.HandlerFunc(h.addDevice)))
	h.mux.Handle("POST /devices/{id}/revoke", h.user(http.HandlerFunc(h.revokeDevice)))
	h.mux.Handle("GET /devices/calibre-plugin.zip", h.user(http.HandlerFunc(h.calibrePluginZip)))
	h.mux.Handle("GET /devices/koreader-plugin.zip", h.user(http.HandlerFunc(h.koreaderPluginZip)))
	h.mux.Handle("POST /devices/calibre-libraries", h.user(http.HandlerFunc(h.addCalibreLibrary)))
	h.mux.Handle("POST /devices/calibre-libraries/{id}/revoke", h.user(http.HandlerFunc(h.revokeCalibreLibrary)))
	h.mux.Handle("POST /devices/documents/{digest}/link", h.user(http.HandlerFunc(h.linkUnlinkedDocument)))
	h.mux.Handle("POST /devices/documents/{digest}/resolve", h.user(http.HandlerFunc(h.resolveAmbiguousDocument)))
	h.mux.Handle("POST /library/books/{id}/links/{digest}/unlink", h.user(http.HandlerFunc(h.unlinkDocument)))
	h.mux.Handle("POST /devices/documents/{digest}/dismiss", h.user(http.HandlerFunc(h.dismissUnlinkedDocument)))
	h.mux.Handle("GET /catalogs", h.user(http.HandlerFunc(h.connections)))
	h.mux.Handle("GET /catalogs/sources", h.user(http.HandlerFunc(redirectToCalibreSettings)))
	h.mux.Handle("GET /catalogs/classical", h.user(http.HandlerFunc(h.classicalAuthorIndex)))
	h.mux.Handle("GET /catalogs/classical/authors/{author}", h.user(http.HandlerFunc(h.classicalAuthor)))
	h.mux.Handle("GET /catalogs/classical/works/{workKey}", h.user(http.HandlerFunc(h.classicalWork)))
	h.mux.Handle("POST /catalogs/classical/units/{unitKey}/add", h.user(http.HandlerFunc(h.addClassicalUnit)))
	h.mux.Handle("POST /catalogs/classical/units/{unitKey}/previously-read", h.user(http.HandlerFunc(h.markClassicalUnitPreviouslyRead)))
	h.mux.Handle("GET /catalogs/classical/books/{bookID}/in-my-books", h.user(http.HandlerFunc(h.classicalBookInMyBooks)))
	h.mux.Handle("GET /catalogs/books/{bookID}/in-my-books", h.user(http.HandlerFunc(h.catalogBookInMyBooks)))
	h.mux.Handle("GET /connections", h.user(http.HandlerFunc(redirectToCalibreSettings)))
	h.mux.Handle("GET "+activityPath, h.user(http.HandlerFunc(h.activity)))
	// /jobs and /jobs/{id} are Activity's former addresses; the status
	// fragment is the poll of a job page opened before Activity replaced it.
	h.mux.Handle("GET /jobs", h.user(http.HandlerFunc(redirectJobsToActivity)))
	h.mux.Handle("GET /jobs/{id}", h.user(http.HandlerFunc(h.redirectJobToActivity)))
	h.mux.Handle("GET /jobs/{id}/status", h.services.WebAuth.RequireUser(http.HandlerFunc(h.redirectJobToActivity)))
	// The activity pill's poll reads only its count, not the shell view.
	h.mux.Handle("GET "+activityIndicatorPath, h.services.WebAuth.RequireUser(http.HandlerFunc(h.activityIndicator)))
	h.mux.Handle("POST /jobs/{id}/retry", h.user(http.HandlerFunc(h.retryJob)))
	h.mux.Handle("POST /jobs/{id}/cancel", h.user(http.HandlerFunc(h.cancelJob)))
	h.perLanguage(pageKindCorpus, h.corpusConcordancePage)
	h.perLanguage(pageKindConcordance, h.corpusConcordancePage)
	h.perLanguage(pageKindSentenceStudy, h.corpusSentenceStudyPage)
	for path, successor := range legacyLanguagePages {
		h.legacyLanguage(path, successor)
	}
	h.mux.Handle("GET /study-language", h.user(http.HandlerFunc(h.studyLanguageSwitch)))
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
	r = withTheme(r)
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
			view.due = dueRead{load: h.studyDueLoader(u.ID), now: h.now()}
			view.status = statusRead{load: h.studyStatusLoader(u.ID)}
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
	if c, err := r.Cookie(csrfCookie); err == nil && len(c.Value) >= 32 {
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
	http.SetCookie(w, webauth.NewCookie(csrfCookie, token, h.services.SecureCookies, int(h.services.SessionLifetime.Seconds())))
	return token
}

// checkCSRF authorizes a mutation. The URL, or the Book a Book-addressed action
// names, carries the language (ADR 0131); the token is the bare secret.
func (h *Handler) checkCSRF(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie(csrfCookie)
	token := r.FormValue("csrf_token")
	if err != nil || token == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(token)) != 1 {
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return false
	}
	return true
}

func (h *Handler) setSession(w http.ResponseWriter, token string) {
	http.SetCookie(w, webauth.NewCookie(webauth.CookieName, token, h.services.SecureCookies, int(h.services.SessionLifetime.Seconds())))
}

func (h *Handler) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, webauth.NewCookie(webauth.CookieName, "", h.services.SecureCookies, -1))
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
