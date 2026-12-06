// Package fixtures provides the deterministic, infrastructure-free data set
// used by the browser acceptance harness.
package fixtures

// Contract status: illustrative. Shared canned state for the browser
// acceptance harness; each feature file states its own status.

import (
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
)

const (
	OwnerID                = "fixture-learner"
	Username               = "fixture-learner"
	Password               = "fixture-password"
	BookID                 = "fixture-book"
	ItalianGoalBookID      = "fixture-italian-goal"
	LemmaFlagBookID        = "fixture-lemma-flag-book"
	SourceID               = "fixture-source"
	ResultRunID            = "fixture-run"
	BrowserSyncBookID      = "fixture-browser-sync-book"
	catalogueRestoreBookID = "fixture-catalogue-restore"
	catalogueRestoreSecond = "fixture-catalogue-restore-second"
	routeMatchBookID       = "fixture-route-match"
	routeDiffersBookID     = "fixture-route-differs"
	routeTieABookID        = "fixture-route-tie-a"
	routeTieBBookID        = "fixture-route-tie-b"
	routeUnavailableBookID = "fixture-route-unavailable"
)

const edgeBookID = "fixture-edge-content"

const italianRouteBookID = "fixture-italian-route"

var errNotFound = domain.ErrNotFound

var fixtureJourneyTime = time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)

func fixtureGoalKey(owner, language string) string {
	return fixtureLanguageKey(owner, language)
}

// fixtureReadingHistoryKey names the next Finish completion. Every Finish is a
// new row, so the key is a sequence number, never a Book or snapshot identity.
func fixtureReadingHistoryKey(owner, language string, sequence int) string {
	return fixtureGoalKey(owner, language) + "\x00" + strconv.Itoa(sequence)
}

type Store struct {
	mu    sync.Mutex
	books []domain.SourceMaterialSummary
	jobs  []domain.AnalysisJob
	// preparationJobs are the canned EPUB acquisition rows Activity lists
	// beside the analysis jobs.
	preparationJobs []domain.BookPreparationJob
	supported       []domain.SupportedLanguage
	aliases         []domain.BookAlias
	myBooks         []domain.MyBook
	// unchosen holds legacy active members with no chosen workflow role, keyed
	// by fixtureBookKey. My Books neither lists nor counts them.
	unchosen map[string]bool
	// epubAcquisitionFailures is the latest failed EPUB acquisition per Book,
	// keyed by fixtureBookKey. A successful acquisition deletes the row.
	epubAcquisitionFailures map[string]domain.EPUBAcquisitionFailureRecord
	// removedBooks holds the Books whose My Books membership is inactive. The
	// Book and its evidence stay so a later Add can restore them.
	removedBooks map[string]struct{}
	// positionReports are the recorded Position reports in insertion order.
	positionReports []fixturePositionReport
	// kosyncProgress is the last kosync push per owner and Document digest.
	kosyncProgress map[kosyncKey]fixtureKosyncDocument
	// documentLinks are the Document links, bookDocumentDigests the digests the
	// owners' Books carry (every revision, current or superseded) and
	// deviceNames the Device names a report shows, keyed by Device ID.
	documentLinks []fixtureDocumentLink
	// lookups is the Lookup log in order of arrival.
	lookups []fixtureLookup
	// highlights are the Highlights, one per owner, digest and key.
	highlights []fixtureHighlight
	// pageVisits are the Page visits in order of arrival; statisticsDocuments
	// what statistics know of each document.
	pageVisits          []fixturePageVisit
	statisticsDocuments []fixtureStatisticsDocument
	// readSpans are the Read spans in order of arrival, and
	// readSpanPlacements where each was placed or why it could not be.
	readSpans          []fixtureReadSpan
	readSpanPlacements []fixtureReadSpanPlacement
	// encounters are the Encounters the Books' reading gives, keyed by Book
	// and effective vocabulary identity.
	encounters []fixtureEncounter
	// concordanceLookups are the Lookup totals the Concordance summary shows,
	// seeded per identity because the fixture store resolves no Lookups.
	concordanceLookups []fixtureConcordanceLookup
	// readingShares are what each Book's reading covered, seeded per Book
	// because the fixture store has no analysed text to measure.
	readingShares []fixtureReadingShare
	// bookStatusReports are the Book status reports in order of arrival.
	bookStatusReports []fixtureBookStatusReport
	// appliedBookStatusReports are the reports the server applied to a linked
	// Book, whether they recorded a completion, withdrew one or had nothing to
	// change. A report is applied at most once, so a later link never replays it.
	appliedBookStatusReports map[string]bool
	// completionReports names the Book status report that produced each Device
	// Reading completion, so a withdrawal can compare their dates as the
	// Postgres join does. Keyed like readingHistory.
	completionReports map[string]string
	// reanalyses counts, per owner and Book, the analyses published after the first.
	reanalyses          map[string]int
	bookDocumentDigests []fixtureBookDigest
	// bookTexts are the Books' analysed texts, for the chapter a Device position
	// points into.
	bookTexts            []fixtureBookText
	deviceNames          map[string]string
	readingHistory       map[string]domain.ReadingCompletion
	importedHistory      map[string]domain.ReadingCompletion
	storedActiveLanguage *string
	// ereaderStepSkipped is whether the owner skipped the onboarding
	// checklist's e-reader step.
	ereaderStepSkipped bool
	mostRecentLanguage string
	lemmaCorrections   map[string]string
	lemmaExclusions    map[string]bool
	// lemmaOccurrences are the occurrences each Book's analysis contributes to
	// lemma review, keyed by lemmaOccurrenceKey. Decisions validate
	// against them.
	lemmaOccurrences map[string][]domain.LemmaReviewOccurrence
	// studyLocatorAliases keeps the locator of an occurrence an Analysis
	// update moved to another run, keyed by studyLocatorKey. The fixture keeps
	// only the current run's occurrences, but a stored Study material or
	// Fluency context still names the run it was prepared in.
	studyLocatorAliases map[string]domain.StudyOccurrenceRef
	browseScenario      string
	// studyMaterial is every Study material record, current and superseded,
	// keyed by owner and record ID order of creation.
	studyMaterial []domain.StudyMaterial
	// studyProgress is every word in study, studyReviewLog the append-only log
	// of its graded reviews and studyLedger the batches answered per owner,
	// language and Study day.
	studyProgress []domain.StudyProgress
	// studyCandidates are extra Study candidates a browser fixture seeds
	// without an analyzed Book behind them.
	studyCandidates []seededStudyCandidate
	studyReviewLog  []domain.StudyReviewLog
	// studyAlreadyKnown is the Already-known events, never grades.
	studyAlreadyKnown []domain.StudyAlreadyKnownEvent
	studyLedger       map[string]domain.StudyBatchLedger
	// studyReports is every Study report, open and ended. studyActions lists
	// Study actions and studyReportSeq records how many there were when each
	// report was made, so Undo can tell whether another action followed.
	studyReports   []domain.StudyReport
	studyActions   []studyAction
	studyReportSeq map[string]int
	// studyDiscards is every item the learner discarded and has not restored.
	studyDiscards []domain.StudyDiscard
	// studyDiscardSeq records how many Study actions there were when each
	// discard was made, so Undo can tell whether another action followed.
	studyDiscardSeq map[string]int
	// studyProgressSeq numbers Study progress IDs, which are never reused.
	studyProgressSeq int
	// studySuperseded holds the IDs of Study material a correction replaced.
	studySuperseded map[string]bool
	// studyStatuses is the Study status chosen per owner and language.
	studyStatuses map[string]map[string]domain.StudyStatus
	// studyPriorities is the Study priority position per owner and language.
	studyPriorities map[string]map[string]int
	// studyFluencyContexts are the Fluency contexts of mature words and
	// studyFluencyResponses the append-only answers to them.
	studyFluencyContexts  []domain.FluencyContext
	studyFluencyResponses []StudyFluencyResponse
	// studyReviewContexts are the Review contexts of mature words.
	studyReviewContexts []domain.ReviewContext
	// studyEvidence is the canned Study evidence a browser scenario seeds: the
	// fixture store has no analysed reading to derive Encounters or Lookups
	// from.
	studyEvidence []fixtureStudyEvidence
	// studyFrequencies supplies the Study frequency tables; nil reads the
	// committed, embedded ones. A test sets a small table so its fixtures state
	// their own numbers (spec #3375 Testing Decisions).
	studyFrequencies domain.StudyFrequencySource
	// classicalDefinitions is the release the fixture's Add resolves Reading
	// units from. Tests may install the shared contract's release.
	classicalDefinitions map[string]classical.Definition
	// readingHistorySeq numbers Reading completion keys. A withdrawal deletes a
	// completion, so the map length is not a usable sequence: a key is never
	// reused.
	readingHistorySeq int
}

// nextReadingHistoryKeyLocked names a new Reading completion. A withdrawal can
// delete one, so the map length is not a usable sequence; keys come from a
// counter that never goes back. Callers hold s.mu.
func (s *Store) nextReadingHistoryKeyLocked(owner, language string) string {
	s.readingHistorySeq++
	return fixtureReadingHistoryKey(owner, language, s.readingHistorySeq)
}

// Fixture Books state the typed analysis evidence they present. Eligibility is
// always derived by the domain classifier, never restated here.
var (
	analyzedSignals    = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCompleted}
	notAnalyzedSignals = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunNone}
	failedSignals      = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunFailed}
	runningSignals     = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunRunning}
	noContentSignals   = domain.AnalysisSignals{Content: domain.ContentNoCurrentRevision, Published: domain.PublishedNone, LatestRun: domain.RunNone}
	// The five Analysis evidence situations SQL can produce beyond the above.
	staleSignals              = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedStale, LatestRun: domain.RunCompleted}
	cancelledSignals          = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunCancelled}
	publicationPendingSignals = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunPublicationPending}
	reAnalysisRunningSignals  = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunRunning}
	reAnalysisFailedSignals   = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunFailed}
	// An analysis run that says it is running while its River work is gone.
	orphanedSignals = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunRunning, RunWorkGone: true}
	// A completed run awaiting publication whose River work is gone.
	publicationFailedSignals = domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedNone, LatestRun: domain.RunPublicationPending, RunWorkGone: true}
)

// Fixture Books for the Analysis evidence situations that browser acceptance
// checks in My Books and the Reading chooser.
const (
	staleBookID              = "fixture-stale"
	cancelledBookID          = "fixture-cancelled"
	publicationPendingBookID = "fixture-publication-pending"
	reAnalysisRunningBookID  = "fixture-reanalysis-running"
	reAnalysisFailedBookID   = "fixture-reanalysis-failed"
	orphanedBookID           = "fixture-orphaned"
	publicationFailedBookID  = "fixture-publication-failed"
	// unusableFileBookID is the Dead end Book: its pushed file is not a usable
	// EPUB.
	unusableFileBookID = "fixture-unusable-file"
)

// startRunningFixtureJobs dates the running fixture analyses from the server's
// start, so Reading shows how long each has run: the first-time analysis well
// under its threshold, the re-analysis past it.
func (s *Store) startRunningFixtureJobs(now time.Time) {
	since := map[string]time.Time{
		"fixture-running":       now.Add(-12 * time.Minute),
		reAnalysisRunningBookID: now.Add(-25 * time.Minute),
		orphanedBookID:          now.Add(-40 * time.Minute),
	}
	for i := range s.books {
		if at, ok := since[s.books[i].Source.ID]; ok {
			s.books[i].Signals.RunSince = at
		}
	}
}

// NewStore builds the fixture store with its time-relative Activity fixtures
// stamped from the wall clock.
func NewStore() *Store { return NewStoreAt(time.Now()) }

// NewStoreAt builds the fixture store with its time-relative Activity fixtures
// (the running analyses and the preparation and acquisition jobs) placed
// relative to now, so Activity wording can be fixed to one reference time.
func NewStoreAt(now time.Time) *Store {
	initialActiveLanguage := "de"
	store := &Store{
		books: []domain.SourceMaterialSummary{
			{Source: domain.SourceMaterial{ID: SourceID, OwnerID: OwnerID, Language: "de", Title: "Der lange Weg nach Hause", MediaType: "application/epub+zip", SourceIdentifier: "fixture-de", ContentRevisionID: "fixture-revision", ContentSnapshotID: "fixture-snapshot", FullText: "Haus. Ein kurzer deutscher Satz.\n\n" + "Ein sehr langer Beispielsatz mit vielen Wörtern für die Anzeige von realistischem Randinhalt im Browser."}, BookID: BookID, BookAuthor: "Mara Weiss, Herausgeberin der langen deutschen Ausgabe", Signals: analyzedSignals, AnalysisRunID: ResultRunID, CorpusID: "fixture-corpus", AnalysisJobID: 42},
			{Source: domain.SourceMaterial{ID: "fixture-empty", OwnerID: OwnerID, Language: "it", Title: "Empty chapter", MediaType: "application/epub+zip", ContentRevisionID: "fixture-empty-revision", ContentSnapshotID: "fixture-empty-snapshot"}, Signals: notAnalyzedSignals},
			{Source: domain.SourceMaterial{ID: ItalianGoalBookID, OwnerID: OwnerID, Language: "it", Title: "Una meta italiana", MediaType: "application/epub+zip", ContentRevisionID: "fixture-italian-goal-revision", ContentSnapshotID: "fixture-italian-goal-snapshot"}, BookAuthor: "Giulia Conti", Signals: analyzedSignals, AnalysisRunID: "fixture-italian-goal-run", CorpusID: "fixture-italian-goal-corpus"},
			{Source: domain.SourceMaterial{ID: "fixture-failed", OwnerID: OwnerID, Language: "de", Title: "Fehlgeschlagene Analyse", MediaType: "application/epub+zip", ContentRevisionID: "fixture-failed-revision", ContentSnapshotID: "fixture-failed-snapshot"}, BookAuthor: "Jonas Keller", Signals: failedSignals, AnalysisJobID: 43},
			{Source: domain.SourceMaterial{ID: "fixture-running", OwnerID: OwnerID, Language: "de", Title: "Analyse läuft", MediaType: "application/epub+zip", ContentRevisionID: "fixture-running-revision", ContentSnapshotID: "fixture-running-snapshot"}, BookAuthor: "Nina Weber", Signals: runningSignals, AnalysisJobID: 44},
			{Source: domain.SourceMaterial{ID: "fixture-not-analyzed", OwnerID: OwnerID, Language: "de", Title: "Noch nicht analysiert", MediaType: "application/epub+zip", ContentRevisionID: "fixture-not-analyzed-revision", ContentSnapshotID: "fixture-not-analyzed-snapshot"}, BookAuthor: "Mila Braun", Signals: notAnalyzedSignals},
			{Source: domain.SourceMaterial{ID: routeMatchBookID, OwnerID: OwnerID, Language: "de", Title: "Route match: familiar German", MediaType: "application/epub+zip", ContentRevisionID: "fixture-route-match-revision", ContentSnapshotID: "fixture-route-match-snapshot"}, BookAuthor: "Anja Roth", Signals: analyzedSignals, AnalysisRunID: "fixture-route-match-run", CorpusID: "fixture-route-match-corpus"},
			{Source: domain.SourceMaterial{ID: LemmaFlagBookID, OwnerID: OwnerID, Language: "de", Title: "Flagged lemma review fixture", MediaType: "application/epub+zip", ContentRevisionID: "fixture-lemma-flag-revision", ContentSnapshotID: "fixture-lemma-flag-snapshot"}, BookAuthor: "Fixture Learner", Signals: analyzedSignals, AnalysisRunID: "fixture-lemma-flag-run", CorpusID: "fixture-lemma-flag-corpus"},
			{Source: domain.SourceMaterial{ID: routeDiffersBookID, OwnerID: OwnerID, Language: "de", Title: "Route differs: new German", MediaType: "application/epub+zip", ContentRevisionID: "fixture-route-differs-revision", ContentSnapshotID: "fixture-route-differs-snapshot"}, BookAuthor: "Paul Stein", Signals: analyzedSignals, AnalysisRunID: "fixture-route-differs-run", CorpusID: "fixture-route-differs-corpus"},
			{Source: domain.SourceMaterial{ID: routeTieABookID, OwnerID: OwnerID, Language: "de", Title: "Route tie A", MediaType: "application/epub+zip", ContentRevisionID: "fixture-route-tie-a-revision", ContentSnapshotID: "fixture-route-tie-a-snapshot"}, Signals: analyzedSignals, AnalysisRunID: "fixture-route-tie-a-run", CorpusID: "fixture-route-tie-a-corpus"},
			{Source: domain.SourceMaterial{ID: routeTieBBookID, OwnerID: OwnerID, Language: "de", Title: "Route tie B", MediaType: "application/epub+zip", ContentRevisionID: "fixture-route-tie-b-revision", ContentSnapshotID: "fixture-route-tie-b-snapshot"}, Signals: analyzedSignals, AnalysisRunID: "fixture-route-tie-b-run", CorpusID: "fixture-route-tie-b-corpus"},
			{Source: domain.SourceMaterial{ID: routeUnavailableBookID, OwnerID: OwnerID, Language: "de", Title: "Route evidence pending", MediaType: "application/epub+zip"}, Signals: noContentSignals},
			{Source: domain.SourceMaterial{ID: edgeBookID, OwnerID: OwnerID, Title: "Donaudampfschifffahrtsgesellschaftskapitänsmütze: Eine Geschichte der deutschen Wörter, langen Reisen und unerwarteten Begegnungen am Fluss", Language: "it", FullText: "La biblioteca conserva una storia italiana con molte parole e una descrizione volutamente assente."}, Signals: noContentSignals},
			{Source: domain.SourceMaterial{ID: italianRouteBookID, OwnerID: OwnerID, Language: "it", Title: "Italian route baseline", MediaType: "application/epub+zip", ContentRevisionID: "fixture-italian-route-revision", ContentSnapshotID: "fixture-italian-route-snapshot"}, BookAuthor: "Luca Bianchi", Signals: analyzedSignals, AnalysisRunID: "fixture-italian-route-run", CorpusID: "fixture-italian-route-corpus"},
			{Source: domain.SourceMaterial{ID: staleBookID, OwnerID: OwnerID, Language: "de", Title: "Veraltete Analyse", MediaType: "application/epub+zip", ContentRevisionID: "fixture-stale-revision", ContentSnapshotID: "fixture-stale-snapshot"}, BookAuthor: "Ruth Koch", Signals: staleSignals, AnalysisRunID: "fixture-stale-run", CorpusID: "fixture-stale-corpus"},
			{Source: domain.SourceMaterial{ID: cancelledBookID, OwnerID: OwnerID, Language: "de", Title: "Abgebrochene Analyse", MediaType: "application/epub+zip", ContentRevisionID: "fixture-cancelled-revision", ContentSnapshotID: "fixture-cancelled-snapshot"}, BookAuthor: "Tim Lang", Signals: cancelledSignals},
			{Source: domain.SourceMaterial{ID: publicationPendingBookID, OwnerID: OwnerID, Language: "de", Title: "Veröffentlichung ausstehend", MediaType: "application/epub+zip", ContentRevisionID: "fixture-publication-pending-revision", ContentSnapshotID: "fixture-publication-pending-snapshot"}, BookAuthor: "Lea Hahn", Signals: publicationPendingSignals},
			{Source: domain.SourceMaterial{ID: reAnalysisRunningBookID, OwnerID: OwnerID, Language: "de", Title: "Neue Analyse läuft", MediaType: "application/epub+zip", ContentRevisionID: "fixture-reanalysis-running-revision", ContentSnapshotID: "fixture-reanalysis-running-snapshot"}, BookAuthor: "Oskar Ruhl", Signals: reAnalysisRunningSignals, AnalysisRunID: "fixture-reanalysis-running-run", CorpusID: "fixture-reanalysis-running-corpus"},
			{Source: domain.SourceMaterial{ID: reAnalysisFailedBookID, OwnerID: OwnerID, Language: "de", Title: "Neue Analyse fehlgeschlagen", MediaType: "application/epub+zip", ContentRevisionID: "fixture-reanalysis-failed-revision", ContentSnapshotID: "fixture-reanalysis-failed-snapshot"}, BookAuthor: "Clara Vogt", Signals: reAnalysisFailedSignals, AnalysisRunID: "fixture-reanalysis-failed-run", CorpusID: "fixture-reanalysis-failed-corpus"},
			{Source: domain.SourceMaterial{ID: orphanedBookID, OwnerID: OwnerID, Language: "de", Title: "Verwaiste Analyse", MediaType: "application/epub+zip", ContentRevisionID: "fixture-orphaned-revision", ContentSnapshotID: "fixture-orphaned-snapshot"}, BookAuthor: "Ida Brandt", Signals: orphanedSignals},
			{Source: domain.SourceMaterial{ID: publicationFailedBookID, OwnerID: OwnerID, Language: "de", Title: "Gescheiterte Veröffentlichung", MediaType: "application/epub+zip", ContentRevisionID: "fixture-publication-failed-revision", ContentSnapshotID: "fixture-publication-failed-snapshot"}, BookAuthor: "Lena Fuchs", Signals: publicationFailedSignals},
		},
		jobs:      fixtureJobs(),
		supported: []domain.SupportedLanguage{{Language: "de", DisplayName: "German"}, {Language: "it", DisplayName: "Italian"}},
		// French has Study progress and no Book, so the language stays
		// selectable as "(no books)".
		studyProgress: []domain.StudyProgress{{
			ID: "fixture-study-progress-fr-bonjour", OwnerID: OwnerID, StudyItem: domain.WordItem("fr", "bonjour", "NOUN", ""),
			IntroducedAt: fixtureJourneyTime, Memory: domain.NewStudyMemory(fixtureJourneyTime), CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime,
		}},
		myBooks: []domain.MyBook{{
			Book: domain.Book{ID: "fixture-metadata-only", OwnerID: OwnerID, Title: "Metadata-only migration book", Author: "Fixture Catalogue Author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime}, CompletionCount: 1,
		}, {
			Book: domain.Book{ID: BrowserSyncBookID, OwnerID: OwnerID, Title: "Browser sync metadata book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime}, CompletionCount: 1,
		}, {
			// These acquired German Books have left My Books, so the Catalog
			// offers Add for their entries and browser acceptance can exercise
			// the restore path without a fixture acquisition transition.
			Book:     domain.Book{ID: catalogueRestoreBookID, OwnerID: OwnerID, Title: "Ein kurzer Sommer", Author: "Bernd Alt", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime},
			Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "fixture-catalogue-restore-source", OwnerID: OwnerID, Language: "de", Title: "Ein kurzer Sommer", MediaType: "application/epub+zip", ContentRevisionID: "fixture-catalogue-restore-revision", ContentSnapshotID: "fixture-catalogue-restore-snapshot"}, BookID: catalogueRestoreBookID, BookTitle: "Ein kurzer Sommer", BookAuthor: "Bernd Alt", Signals: analyzedSignals, AnalysisRunID: "fixture-catalogue-restore-run", CorpusID: "fixture-catalogue-restore-corpus"},
		}, {
			Book:     domain.Book{ID: catalogueRestoreSecond, OwnerID: OwnerID, Title: "Gedichte aus dem Norden", Author: "Klara Frost", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime},
			Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "fixture-catalogue-restore-second-source", OwnerID: OwnerID, Language: "de", Title: "Gedichte aus dem Norden", MediaType: "application/epub+zip", ContentRevisionID: "fixture-catalogue-restore-second-revision", ContentSnapshotID: "fixture-catalogue-restore-second-snapshot"}, BookID: catalogueRestoreSecond, BookTitle: "Gedichte aus dem Norden", BookAuthor: "Klara Frost", Signals: analyzedSignals, AnalysisRunID: "fixture-catalogue-restore-second-run", CorpusID: "fixture-catalogue-restore-second-corpus"},
		}, {
			Book:            domain.Book{ID: "fixture-read-history", OwnerID: OwnerID, Title: "Previously finished fixture", Author: "Elise Sommer", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime},
			CompletionCount: 1, LatestCompletionAt: new(fixtureJourneyTime.AddDate(0, 0, -12)), LatestCompletionSource: domain.ReadingCompletionPreviouslyRead,
		}, {
			Book: domain.Book{ID: "fixture-acquisition-failed", OwnerID: OwnerID, Title: "Nicht herunterladbar", Author: "Hanna Voss", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime},
		}, {
			// A dead end: the pushed file is not a usable EPUB, and only a new
			// push from Calibre helps.
			Book: domain.Book{ID: unusableFileBookID, OwnerID: OwnerID, Title: "Unbrauchbare Datei", Author: "Felix Graf", MetadataProvenance: domain.MetadataProvenanceAcquisition, LanguageState: domain.LanguageChosen, LanguageTag: "de", CreatedAt: fixtureJourneyTime, UpdatedAt: fixtureJourneyTime},
		}},
		epubAcquisitionFailures: map[string]domain.EPUBAcquisitionFailureRecord{
			fixtureBookKey(OwnerID, "fixture-acquisition-failed"): {
				OwnerID: OwnerID, BookID: "fixture-acquisition-failed",
				Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed,
			},
			fixtureBookKey(OwnerID, unusableFileBookID): {
				OwnerID: OwnerID, BookID: unusableFileBookID,
				Stage: domain.BookPreparationStageSource, Code: domain.BookPreparationCodeSourceFormatUnknown,
			},
		},
		unchosen:                 make(map[string]bool),
		removedBooks:             make(map[string]struct{}),
		importedHistory:          make(map[string]domain.ReadingCompletion),
		readingHistory:           make(map[string]domain.ReadingCompletion),
		appliedBookStatusReports: make(map[string]bool),
		completionReports:        make(map[string]string),
		storedActiveLanguage:     &initialActiveLanguage,
		mostRecentLanguage:       "it",
		lemmaCorrections:         make(map[string]string),
		lemmaExclusions:          make(map[string]bool),
		lemmaOccurrences:         fixtureCannedLemmaOccurrences(),
		classicalDefinitions:     fixtureClassicalDefinitionsByKey(),
	}
	store.startRunningFixtureJobs(now)
	store.stampFixtureJobs(now)
	// Their entries stay browsable and offer Add.
	store.removedBooks[fixtureBookKey(OwnerID, catalogueRestoreBookID)] = struct{}{}
	store.removedBooks[fixtureBookKey(OwnerID, catalogueRestoreSecond)] = struct{}{}
	// The reading state projection needs stored facts, so the fixture seeds one
	// Book in each bucket and a Current reading in each study language:
	// Der lange Weg nach Hause is Started and current, Route match is Started,
	// Route differs is On hold, and a Previously read completion makes the Read
	// Book Read.
	store.importedHistory[fixtureBookKey(OwnerID, "fixture-read-history")] = domain.ReadingCompletion{
		OwnerID: OwnerID, Language: "de", BookID: "fixture-read-history",
		CompletedAt: fixtureJourneyTime.AddDate(0, 0, -12), Source: domain.ReadingCompletionPreviouslyRead,
	}
	currentStart := time.Date(2026, time.January, 1, 10, 0, 0, 0, time.UTC)
	store.SeedBookStatus(OwnerID, BookID, "fixture-current-de", "fixture-current-device-de", "2026-01-01", domain.BookStatusReading, currentStart)
	store.SeedBookPageVisits(OwnerID, BookID, "fixture-current-de", "Fixture Boox", []domain.PageVisit{
		{Page: 1, TotalPages: 300, Start: currentStart.Add(10 * time.Minute), Duration: 360},
	})
	store.SeedBookStatus(OwnerID, ItalianGoalBookID, "fixture-current-it", "fixture-current-device-it", "2026-01-01", domain.BookStatusReading, currentStart)
	store.SeedBookPageVisits(OwnerID, ItalianGoalBookID, "fixture-current-it", "Fixture Boox", []domain.PageVisit{
		{Page: 1, TotalPages: 300, Start: currentStart.Add(10 * time.Minute), Duration: 360},
	})
	store.SeedBookStatus(OwnerID, routeMatchBookID, "fixture-started-de", "fixture-current-device-de", "2026-01-02", domain.BookStatusReading, currentStart.Add(24*time.Hour))
	store.SeedBookStatus(OwnerID, routeDiffersBookID, "fixture-on-hold-de", "fixture-current-device-de", "2026-01-03", domain.BookStatusAbandoned, currentStart.Add(48*time.Hour))
	// The seeded Reading days give the hero its Current reading, but the fixture
	// Books have no Device position: drop the statistics positions the visits
	// would otherwise derive, so "no position yet" stays the deterministic state.
	store.positionReports = slices.DeleteFunc(store.positionReports, func(report fixturePositionReport) bool {
		return report.owner == OwnerID && (report.bookID == BookID || report.bookID == ItalianGoalBookID)
	})
	return store
}
