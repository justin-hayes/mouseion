// Command fixtureserver serves the deterministic browser-acceptance fixture.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/lemmareview"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/webapp"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

func main() {
	log.Fatal(serveFixture(os.Getenv("MOUSEION_FIXTURE_ADDR"), time.Now()))
}

// serveFixture serves the fixture app on addr, or on the default address when
// addr is empty, until the server fails. storeNow is the server's start time.
func serveFixture(addr string, storeNow time.Time) error {
	if addr == "" {
		addr = "127.0.0.1:8099"
	}
	handler := newFixtureHandler(storeNow)
	log.Print("mouseion fixture server listening")
	return (&http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}).ListenAndServe()
}

// newFixtureHandler seeds the fixture stores and assembles the fixture
// server's routes. storeNow is the server's start time.
func newFixtureHandler(storeNow time.Time) http.Handler {
	// The Activity page and its fixtures agree on midday Berlin time on the
	// server's start day, so their wording does not depend on when the tests
	// run. Every other page keeps the real clock: sessions, cookies and Study
	// due times read it.
	activityNow := activityReference(storeNow)
	store := fixtures.NewStoreAt(storeNow)
	deviceStore := fixtures.NewDeviceStore()
	seedFixtureStores(store, deviceStore)
	h := newFixtureWebapp(store, deviceStore, storeNow, activityNow)
	return fixtureRoutes(store, h)
}

// seedFixtureStores fills the fixture stores with the pages' seed data.
func seedFixtureStores(store *fixtures.Store, deviceStore *fixtures.DeviceStore) {
	store.SeedWithdrawnClassicalBooks()
	// The Books present one German word; Study's browser journey needs a batch
	// of several, so seed more.
	for i, lemma := range []string{"haus", "hund"} {
		// Each has an occurrence in the fixture Book's analysis, so a report of
		// its Study sentence can be found in Lemma review.
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(40 + 10*i), EndOffset: int64(44 + 10*i),
			SentenceOrdinal: int64(2 + i), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + " im Satz.",
		})
		seedStudyCandidate(store, "de", lemma, i)
	}
	seedUnlinkedDocuments(store)
	seedBookLookups(store)
	seedBookHighlights(store)
	seedBookReadingTime(store)
	seedBookReadSpans(store)
	seedBookReadingShare(store)
	seedBookEncounters(store)
	seedStudyEvidence(store)
	seedDeviceCompletion(store)
	seedReadSpanDevices(store, deviceStore)
	seedSeenDevices(deviceStore)
	seedChapterPosition(store)
	seedReadingPositionBook(store)
	seedNeedsTextPosition(store)
	seedDocumentTabsIfRequested(store)
	seedReadingStandInIfRequested(store)
	seedDueReviewsIfRequested(store)
	seedPoetryStudyCardIfRequested(store)
	seedSeparableStudyCardIfRequested(store)
	seedProductionIfRequested(store)
	seedStudySessionIfRequested(store)
	seedProductionChoiceIfRequested(store)
	seedProductionIdiomIfRequested(store)
	seedItalianVerbIfRequested(store)
	seedAncientGreekNounIfRequested(store)
	seedAncientGreekAdjectiveIfRequested(store)
	seedAncientGreekVerbIfRequested(store)
	seedReportStudyWordsIfRequested(store)
	seedWaitingStudyMaterialIfRequested(store)
	seedPrimingIfRequested(store)
	seedScreeningIfRequested(store)
	seedChecklistIfRequested(store)
	clearBooksNeedingActionIfRequested(store)
	removeAllBooksIfRequested(store)
	seedReadingSixBooksIfRequested(store)
	seedUnavailableBookIfRequested(store)
	// New words join today's plan, and the Study tab's due chip makes a missing
	// plan on the first page after sign-in. Prepare the seeded candidates now so
	// that first plan holds the words a spec expects Today to serve.
	// The Checklist and due-chip scenarios test their own word sets and counts
	// without planned new words, so they keep their plans empty.
	if os.Getenv("MOUSEION_FIXTURE_STUDY_CHECKLIST") != "1" &&
		os.Getenv("MOUSEION_FIXTURE_STUDY_DUE") == "" && os.Getenv("MOUSEION_FIXTURE_STUDY_DUE_IT") == "" {
		fixtureStudy := fixtures.Study{Store: store}
		for _, language := range []string{"de", "it", "grc"} {
			if err := fixtureStudy.EnqueueStudyPreparation(context.Background(), fixtures.OwnerID, language); err != nil {
				log.Fatalf("prepare fixture Study material for %s: %v", language, err)
			}
		}
	}
}

// newFixtureWebapp builds the fixture web app on the seeded stores.
func newFixtureWebapp(store *fixtures.Store, deviceStore *fixtures.DeviceStore, storeNow, activityNow time.Time) http.Handler {
	authStore := fixtures.NewAuthStore()
	authService := auth.New(authStore, auth.DefaultSessionLifetime, time.Now)
	authHandler := webauth.New(authService, false, auth.DefaultSessionLifetime)
	classicalCatalog, err := fixtures.NewClassicalCatalog()
	if err != nil {
		log.Fatalf("initialize fixture Classical catalog: %v", err)
	}
	books := fixtureBooksStore{Store: store}
	activityShift := activityNow.Sub(storeNow)
	storeDeps := webapp.StoreDependencies{Shell: store, MyBooks: books, Reading: activityReading{ReadingStore: books, shift: activityShift}, Vocabulary: store, Catalogs: store, CatalogueRead: store, Jobs: activityJobs{JobsStore: store, shift: activityShift}, Study: store, Devices: auth.NewDeviceService(deviceStore, time.Now), DeviceReadSpans: store, UnlinkedDocuments: store, AmbiguousDocuments: store, DocumentUnlinks: store, CalibreLibraries: auth.NewCalibreService(fixtures.NewCalibreLibraryStore(), time.Now), Lookups: store, Highlights: store, ReadingTime: store, ReadSpans: store, ReadingShare: store, Encounters: store, ReadingFeed: store}
	lemmaReview := lemmareview.New(lemmareview.Config{
		Store: books, BrowseCounts: fixtures.Analysis{Store: store},
	})
	preparation, err := readingintent.NewPreparation(readingintent.PreparationConfig{
		Classical:       fixtures.ClassicalPreparation{},
		Analysis:        fixtures.Analysis{Store: store},
		EPUBAcquisition: fixtures.EPUBAcquisition{},
	})
	if err != nil {
		log.Fatalf("initialize fixture reading intent preparation: %v", err)
	}
	readingIntent, err := readingintent.New(readingintent.Config{
		Books:       books,
		Preparation: preparation,
	})
	if err != nil {
		log.Fatalf("initialize fixture reading intent: %v", err)
	}
	h, err := webapp.NewWithError(webapp.Services{
		Auth: authService, WebAuth: authHandler, Store: storeDeps,
		Analysis: fixtures.Analysis{Store: store}, AnalysisInsights: fixtures.ClassicalInsights{},
		Study: fixtures.Study{Store: store}, StudyScheduler: study.NewScheduler(), StudyRecaller: study.NewScheduler(), Capabilities: fixtures.Capabilities{},
		Dictionary:           fixtures.Dictionary{},
		ClassicalPreparation: fixtures.ClassicalPreparation{}, ReadingIntent: readingIntent,
		Classical:     classicalCatalog,
		LemmaReview:   lemmaReview,
		SecureCookies: false, SessionLifetime: auth.DefaultSessionLifetime,
		Clock:         time.Now,
		ActivityClock: func() time.Time { return activityNow.Add(time.Since(storeNow)) },
	})
	if err != nil {
		log.Fatalf("initialize fixture webapp: %v", err)
	}
	return h
}

// fixtureRoutes assembles the fixture server's routes around the web app h.
func fixtureRoutes(store *fixtures.Store, h http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fmt.Fprintln(w, "ok"); err != nil {
			log.Printf("write health response: %v", err)
		}
	})
	handleFixtureScenarios(mux, store)
	mux.Handle("/static/", webapp.StaticHandler())
	// Activity words its fixture moments at the pinned reference; only this
	// route marks its reads for the re-basing store adapters.
	mux.Handle("GET /activity", activityRequest(h))
	mux.Handle("/", h)
	return mux
}

// activityReference is the Activity page's pinned "now": midday Berlin time on
// the day the fixture server starts, whatever the hour of the start. Activity
// reads its fixture moments from it, so the wording tests see the same today,
// yesterday and older moments at any time of day.
func activityReference(start time.Time) time.Time {
	day := start.In(domain.StudyLocation())
	return time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, domain.StudyLocation())
}

// activityRequestKey marks the Activity page's store reads.
type activityRequestKey struct{}

// activityRequest serves h with its reads marked as Activity's, so the store
// adapters re-base the fixture moments onto the pinned Activity reference.
func activityRequest(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), activityRequestKey{}, true)))
	})
}

// isActivityRequest reports whether a store read belongs to the Activity page.
func isActivityRequest(ctx context.Context) bool {
	marked, ok := ctx.Value(activityRequestKey{}).(bool)
	return ok && marked
}

// shiftActivity keeps a zero moment zero and otherwise moves it by shift.
func shiftActivity(t time.Time, shift time.Duration) time.Time {
	if t.IsZero() {
		return t
	}
	return t.Add(shift)
}

// activityJobs re-bases the fixture jobs Activity reads from the store's real
// reference onto the pinned Activity reference. Every other page reads the
// jobs untouched.
type activityJobs struct {
	webapp.JobsStore
	shift time.Duration
}

func (j activityJobs) ListBookPreparationJobs(ctx context.Context, owner string) ([]domain.BookPreparationJob, error) {
	jobs, err := j.JobsStore.ListBookPreparationJobs(ctx, owner)
	if err != nil || !isActivityRequest(ctx) {
		return jobs, err
	}
	for i := range jobs {
		jobs[i].CreatedAt = shiftActivity(jobs[i].CreatedAt, j.shift)
		if jobs[i].FinishedAt != nil {
			finished := shiftActivity(*jobs[i].FinishedAt, j.shift)
			jobs[i].FinishedAt = &finished
		}
	}
	return jobs, nil
}

// activityReading re-bases the fixture Book evidence Activity reads from the
// store's real reference onto the pinned Activity reference. Every other page
// reads the Books untouched.
type activityReading struct {
	webapp.ReadingStore
	shift time.Duration
}

func (r activityReading) ListMyBooksWithEvidence(ctx context.Context, owner string) ([]domain.MyBook, error) {
	books, err := r.ReadingStore.ListMyBooksWithEvidence(ctx, owner)
	if err != nil || !isActivityRequest(ctx) {
		return books, err
	}
	for i := range books {
		if acquired := books[i].Acquired; acquired != nil {
			shifted := *acquired
			shifted.Signals.RunSince = shiftActivity(shifted.Signals.RunSince, r.shift)
			books[i].Acquired = &shifted
		}
		if acquisition := books[i].EPUBAcquisition; acquisition != nil && !acquisition.Since.IsZero() {
			shifted := *acquisition
			shifted.Since = shiftActivity(shifted.Since, r.shift)
			books[i].EPUBAcquisition = &shifted
		}
	}
	return books, nil
}

// readSpanFixtureDocument is the Document digest the Read span Device fixtures
// read.
const readSpanFixtureDocument = "99999999999999999999999999999999"

// seedSeenDevices gives the Devices page two Devices last seen at fixed UTC
// times, one in winter and one in summer, when the browser spec asks, so it can
// check the Europe/Berlin offset in both seasons.
func seedSeenDevices(devices *fixtures.DeviceStore) {
	if os.Getenv("MOUSEION_FIXTURE_DEVICE_SEEN") != "1" {
		return
	}
	for username, seen := range map[string]time.Time{
		"fixture-seen-winter": time.Date(2026, time.January, 15, 18, 30, 0, 0, time.UTC),
		"fixture-seen-summer": time.Date(2026, time.July, 15, 18, 30, 0, 0, time.UTC),
	} {
		device, err := devices.CreateDevice(context.Background(), fixtures.OwnerID, username, username, "fixture-seen-key")
		if err != nil {
			log.Fatalf("seed seen Device %q: %v", username, err)
		}
		devices.SeedLastSeen(device.ID, seen)
	}
}

// seedReadSpanDevices gives the Devices page one Device that reads without
// sending Read spans and one that sends both, when the browser spec asks, so
// every other spec still starts with no Devices.
func seedReadSpanDevices(store *fixtures.Store, devices *fixtures.DeviceStore) {
	if os.Getenv("MOUSEION_FIXTURE_READ_SPANS") != "1" {
		return
	}
	ctx := context.Background()
	now := time.Now().UTC()
	withPageVisit := func(username, name string, page int) domain.Device {
		device, err := devices.CreateDevice(ctx, fixtures.OwnerID, name, username, "fixture-read-span-key")
		if err != nil {
			log.Fatalf("seed Read span Device %q: %v", name, err)
		}
		_, err = store.RecordPageVisits(ctx, fixtures.OwnerID, device.ID, domain.PageVisitBatch{Visits: []domain.PageVisit{{
			Digest: readSpanFixtureDocument, Page: page, TotalPages: 10, Start: now.Add(-time.Hour), Duration: 60,
		}}}, now)
		if err != nil {
			log.Fatalf("seed Page visit for Device %q: %v", name, err)
		}
		return device
	}
	withPageVisit("fixture-kobo-old-plugin", "Kobo", 1)
	current := withPageVisit("fixture-palma-current-plugin", "Palma", 2)
	if _, err := store.RecordReadSpans(ctx, fixtures.OwnerID, current.ID, domain.ReadSpanBatch{Spans: []domain.ReadSpan{{
		Digest: readSpanFixtureDocument, StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
		EndXPointer: "/body/DocFragment[1]/body/p[1]/text().10", Start: now.Add(-30 * time.Minute), Duration: 30,
	}}}, now); err != nil {
		log.Fatalf("seed Read span for Device %q: %v", current.Name, err)
	}
}

// fixtureBooksStore exposes one deterministic real handler failure for browser
// acceptance of enhanced My Books error responses.
type fixtureBooksStore struct{ *fixtures.Store }

func (s fixtureBooksStore) ListMyBooksBrowse(ctx context.Context, owner, query, language, disposition string, history bool, offset, limit int) (domain.MyBooksBrowseResult, error) {
	if query == "fixture-handler-error" {
		return domain.MyBooksBrowseResult{}, errors.New("fixture My Books read failure")
	}
	return s.Store.ListMyBooksBrowse(ctx, owner, query, language, disposition, history, offset, limit)
}

// seedReadingStandInIfRequested gives the browser spec a Started Book whose only
// Page visit is under five minutes when it asks, so Reading can show a stand-in
// Current reading. Every other spec keeps its usual Current readings.
func seedReadingStandInIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_READING_STANDIN") == "1" {
		store.SeedReadingStandIn(fixtures.OwnerID)
	}
}

// seedReadingSixBooksIfRequested replaces the shelf with six Started Books in
// four languages when the browser spec asks, so Reading shows one hero, three
// Also reading cards and the two-Book summary row. Every other spec keeps its
// usual shelf.
func seedReadingSixBooksIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_READING_SIX_BOOKS") == "1" {
		store.SeedReadingSixBooks(fixtures.OwnerID)
	}
}

// seedUnavailableBookIfRequested adds one French Book whose analysis failed
// because the fixture server does not report its language ready, so the
// browser spec sees the Unavailable notice and a Book that never needs action.
// Every other spec keeps its usual shelf.
func seedUnavailableBookIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_UNAVAILABLE_BOOK") == "1" {
		store.SeedUnavailableBook(fixtures.OwnerID)
	}
}

// seedDueReviewsIfRequested seeds reviews that are due today when the browser
// spec asks for them (MOUSEION_FIXTURE_STUDY_DUE German ones and
// MOUSEION_FIXTURE_STUDY_DUE_IT Italian ones, each a number), so every other
// spec keeps its usual Study state and an empty due chip.
func seedDueReviewsIfRequested(store *fixtures.Store) {
	for variable, language := range map[string]string{"MOUSEION_FIXTURE_STUDY_DUE": "de", "MOUSEION_FIXTURE_STUDY_DUE_IT": "it"} {
		if count, err := strconv.Atoi(os.Getenv(variable)); err == nil {
			store.SeedDueStudyReviewsIn(fixtures.OwnerID, language, count, time.Now())
		}
	}
}

// seedPoetryStudyCardIfRequested seeds a review due now whose sentence has
// authorial breaks when the browser spec asks for it, so every other spec keeps
// its usual Study state.
func seedPoetryStudyCardIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_POETRY") == "1" {
		store.SeedPoetryStudyCard(fixtures.OwnerID, time.Now())
	}
}

// seedSeparableStudyCardIfRequested seeds a review due now for a separable verb
// whose verb and particle stand apart, when the browser spec asks for it
// (MOUSEION_FIXTURE_STUDY_SEPARABLE), so every other spec keeps its usual
// Study state.
func seedSeparableStudyCardIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_SEPARABLE") == "1" {
		store.SeedSeparableStudyCard(fixtures.OwnerID, time.Now())
	}
}

// withGermanStudyFrequencies states the given German lemmas' Zipf values on top
// of the embedded German table, so a Production browser spec's words sit where
// its band expects them (ADR 0192 §2). Every other language keeps its embedded
// table.
func withGermanStudyFrequencies(store *fixtures.Store, frequencies map[string]float64) {
	german := domain.StudyFrequencyTableFor("de")
	table := make(domain.StudyFrequencyTable, len(german)+len(frequencies))
	maps.Copy(table, german)
	maps.Copy(table, frequencies)
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if canonicalization.NormalizeLanguage(language) != "de" {
			return domain.StudyFrequencyTableFor(language)
		}
		return table
	})
}

// seedProductionIfRequested gives German two in-band Mature words with
// readable Production sentences and no Production progress when the Production
// browser spec asks for it (MOUSEION_FIXTURE_STUDY_PRODUCTION), so Today's plan
// serves two first Production attempts. The embedded German table puts both
// words outside the Production band, so it states them at Zipf 4.2, in band
// (ADR 0192 §2), and plans no new words so the Production cards lead Today.
// Every other spec keeps its usual Study state.
func seedProductionIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_PRODUCTION") != "1" {
		return
	}
	withGermanStudyFrequencies(store, map[string]float64{"haus": 4.2, "wald": 4.2})
	now := time.Now()
	if err := store.SetStudyNewWordsPerDay(context.Background(), fixtures.OwnerID, "de", 0, now); err != nil {
		log.Fatalf("disable fixture new words for the Production spec: %v", err)
	}
	store.SeedMatureStudyWord(fixtures.OwnerID, domain.StudyItem{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}, domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 1, TokenOrdinal: 1, Sentence: "Hier steht das Haus im Satz.", TargetWord: "Haus",
		Gloss: "a building", SentenceTranslation: "Here stands the house in the sentence.",
		SentenceTranslationTargets: []string{"house"},
	}, now)
	store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "wald", "NOUN", ""), domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 2, TokenOrdinal: 2, Sentence: "Der Wald ist ruhig.", TargetWord: "Wald",
		Gloss: "forest", SentenceTranslation: "The forest is quiet.",
		SentenceTranslationTargets: []string{"forest"},
	}, now)
}

// seedStudySessionIfRequested gives German a blended Today session when the
// Study session browser specs ask for it (MOUSEION_FIXTURE_STUDY_SESSION): one
// due recognition review (buch), the default planned new words (haus and hund)
// and one in-band Mature first Production attempt (wald). The embedded German
// table puts buch above the Production band, so buch is only a review; wald is
// stated in band (ADR 0192 §2). Every other spec keeps its usual Study state.
func seedStudySessionIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_SESSION") != "1" {
		return
	}
	withGermanStudyFrequencies(store, map[string]float64{"buch": 6.0, "wald": 4.2})
	now := time.Now()
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 300, EndOffset: 304,
		SentenceOrdinal: 5, TokenOrdinal: 1, Surface: "Buch", RawLemma: "Buch",
		CanonicalLemma: "buch", UPOS: "NOUN", SentenceText: "Das Buch liegt auf dem Tisch.",
	})
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 320, EndOffset: 324,
		SentenceOrdinal: 2, TokenOrdinal: 2, Surface: "Wald", RawLemma: "Wald",
		CanonicalLemma: "wald", UPOS: "NOUN", SentenceText: "Der Wald ist ruhig.",
	})
	store.SeedDueRecognitionCard(fixtures.OwnerID, domain.WordItem("de", "buch", "NOUN", ""), domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 5, TokenOrdinal: 1, Sentence: "Das Buch liegt auf dem Tisch.", TargetWord: "Buch",
		Gloss: "a book", SentenceTranslation: "The book lies on the table.",
		SentenceTranslationTargets: []string{"book"},
	}, now)
	store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "wald", "NOUN", ""), domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 2, TokenOrdinal: 2, Sentence: "Der Wald ist ruhig.", TargetWord: "Wald",
		Gloss: "forest", SentenceTranslation: "The forest is quiet.",
		SentenceTranslationTargets: []string{"forest"},
	}, now)
}

// seedProductionChoiceIfRequested gives German one in-band Mature word whose
// recognition review is due now when the Production choice browser spec asks
// for it (MOUSEION_FIXTURE_STUDY_PRODUCTION_CHOICE), so the spec can see an
// in-band recognition card offering Don't practise producing. The embedded
// German table puts buch above the Production band, so it states buch at Zipf
// 4.2, in band (ADR 0192 §2). Every other spec keeps its usual Study state.
func seedProductionChoiceIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_CHOICE") != "1" {
		return
	}
	withGermanStudyFrequencies(store, map[string]float64{"buch": 4.2})
	now := time.Now()
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 300, EndOffset: 304,
		SentenceOrdinal: 5, TokenOrdinal: 1, Surface: "Buch", RawLemma: "buch",
		CanonicalLemma: "buch", UPOS: "NOUN", SentenceText: "Das Buch liegt auf dem Tisch.",
	})
	store.SeedDueRecognitionCard(fixtures.OwnerID, domain.WordItem("de", "buch", "NOUN", ""), domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 5, TokenOrdinal: 1, Sentence: "Das Buch liegt auf dem Tisch.", TargetWord: "Buch",
		Gloss: "a book", SentenceTranslation: "The book lies on the table.",
		SentenceTranslationTargets: []string{"book"},
	}, now)
}

// seedProductionIdiomIfRequested gives German one Mature Idiom whose review is
// due now when the Production idiom browser spec asks for it
// (MOUSEION_FIXTURE_STUDY_PRODUCTION_IDIOM), so the spec can see an Idiom
// recognition card offered no Production choice. Every other spec keeps its
// usual Study state.
func seedProductionIdiomIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_IDIOM") == "1" {
		store.SeedProductionIdiomRecognitionCard(fixtures.OwnerID, time.Now())
	}
}

// seedStudyCandidate gives the language one new word, ranked by its position in
// the fixture's word list.
func seedStudyCandidate(store *fixtures.Store, language, lemma string, rank int) {
	seedStudyCandidateAs(store, language, lemma, "NOUN", rank)
}

// seedStudyCandidateAs is seedStudyCandidate for a word of the given part of
// speech.
func seedStudyCandidateAs(store *fixtures.Store, language, lemma string, upos domain.UPOS, rank int) {
	store.SeedStudyLanguageBook(fixtures.OwnerID, language)
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{
		Language: language, CanonicalLemma: lemma, UPOS: upos,
		Occurrences: int64(10 - rank),
	})
}

// seedItalianVerbIfRequested gives Italian one new verb, andare, when the Study
// forms spec asks for it (MOUSEION_FIXTURE_STUDY_IT_VERB), so every other spec
// keeps Italian with no work left.
func seedItalianVerbIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_IT_VERB") == "1" {
		seedStudyCandidateAs(store, "it", "andare", "VERB", 0)
	}
}

// seedAncientGreekNounIfRequested gives Ancient Greek one new noun, λόγος, when
// the Study forms spec asks for it (MOUSEION_FIXTURE_STUDY_GRC_NOUN), so every
// other spec keeps Ancient Greek with no work left.
func seedAncientGreekNounIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_GRC_NOUN") == "1" {
		seedStudyCandidate(store, "grc", "λόγος", 0)
	}
}

// seedAncientGreekAdjectiveIfRequested gives Ancient Greek one new adjective,
// ἀγαθός, when the Study forms spec asks for it
// (MOUSEION_FIXTURE_STUDY_GRC_ADJ), so every other spec keeps Ancient Greek with
// no work left.
func seedAncientGreekAdjectiveIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_GRC_ADJ") == "1" {
		seedStudyCandidateAs(store, "grc", "ἀγαθός", "ADJ", 0)
	}
}

// seedAncientGreekVerbIfRequested gives Ancient Greek one new verb, λύω, when
// the Study forms spec asks for it (MOUSEION_FIXTURE_STUDY_GRC_VERB), so every
// other spec keeps Ancient Greek with no work left.
func seedAncientGreekVerbIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_GRC_VERB") == "1" {
		seedStudyCandidateAs(store, "grc", "λύω", "VERB", 0)
	}
}

// seedReportStudyWordsIfRequested gives the Study reports spec extra planned
// new words when it asks for them (MOUSEION_FIXTURE_STUDY_REPORTS), so its
// tests can each report a word without using up another's card.
func seedReportStudyWordsIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_REPORTS") != "1" {
		return
	}
	for i, lemma := range []string{"katze", "lamm", "maus"} {
		surface := strings.ToUpper(lemma[:1]) + lemma[1:]
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(60 + 10*i), EndOffset: int64(60 + 10*i + len(lemma)),
			SentenceOrdinal: int64(4 + i), TokenOrdinal: 1, Surface: surface, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + surface + " im Satz.",
		})
	}
}

// seedWaitingStudyMaterialIfRequested gives German more ready new words than
// today's batches take when the Study overview spec asks for them
// (MOUSEION_FIXTURE_STUDY_WAITING), so every other spec keeps its usual Study
// state.
func seedWaitingStudyMaterialIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_WAITING") == "1" {
		if err := store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 40); err != nil {
			log.Fatalf("seed ready Study material: %v", err)
		}
	}
}

// seedPrimingIfRequested gives German twelve ready Primer words when a fixture
// asks for it (MOUSEION_FIXTURE_STUDY_PRIMING), so a Coming-up Checklist
// session serves the words it holds. Every other spec keeps its usual Study
// state.
func seedPrimingIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_PRIMING") != "1" {
		return
	}
	if err := store.SeedPrimingScenario(fixtures.OwnerID); err != nil {
		log.Fatalf("seed Priming scenario: %v", err)
	}
}

// seedScreeningIfRequested gives German four words the learner has met, with a
// stated frequency table, when a fixture asks for it
// (MOUSEION_FIXTURE_STUDY_SCREENING), so the Most-common Checklist page's
// words and order are the spec's own. Every other spec keeps its usual Study
// state.
func seedScreeningIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_SCREENING") != "1" {
		return
	}
	store.SeedScreeningScenario(fixtures.OwnerID)
}

// seedChecklistIfRequested gives German both Checklist sources at once when the
// Checklist browser spec asks for it (MOUSEION_FIXTURE_STUDY_CHECKLIST), so its
// Most-common and Coming-up journeys use disjoint words and one frequency table
// and stay independent of each other. Every other spec keeps its usual Study
// state.
func seedChecklistIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_STUDY_CHECKLIST") != "1" {
		return
	}
	if err := store.SeedChecklistScenario(fixtures.OwnerID); err != nil {
		log.Fatalf("seed Checklist scenario: %v", err)
	}
	// The Checklist scenario expects today's plan to be empty, so Today shows
	// its Done page with the Checklist links rather than new-word cards.
	if err := store.SetStudyNewWordsPerDay(context.Background(), fixtures.OwnerID, "de", 0, time.Now()); err != nil {
		log.Fatalf("keep the Checklist scenario's plan free of new words: %v", err)
	}
}

// seedUnlinkedDocuments gives the Devices page three Unlinked documents: one a
// browser journey links to a Book, one with a title matching a Book, and one
// that stays, with no metadata, so the list is never empty.
func seedUnlinkedDocuments(store *fixtures.Store) {
	pushedAt := time.Now().UTC().Add(-3 * time.Hour)
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Fixture Kobo", domain.KosyncPush{
		Document: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Progress: "/body/DocFragment[4]", Percentage: 0.42,
		Device: "Kobo Libra", DeviceID: "kobo-1",
		Metadata: domain.KosyncMetadata{Title: "Una storia da collegare", Authors: "Elena Riva", Filename: "storia.epub"},
	}, pushedAt)
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Fixture Kobo", domain.KosyncPush{
		Document: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Progress: "/body/DocFragment[1]", Percentage: 0.07,
		Device: "Kobo Libra", DeviceID: "kobo-1",
	}, pushedAt.Add(-24*time.Hour))
	// Its title matches the fixture Book "Route differs: new German", so the
	// row suggests that Book.
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Fixture Kobo", domain.KosyncPush{
		Document: "cccccccccccccccccccccccccccccccc", Progress: "/body/DocFragment[9]", Percentage: 0.64,
		Device: "Kobo Libra", DeviceID: "kobo-1",
		Metadata: domain.KosyncMetadata{Title: "ROUTE DIFFERS (German Edition)", Filename: "differs.epub"},
	}, pushedAt.Add(-2*time.Hour))
}

// The two ambiguous documents the document-tab browser specs work through,
// one to link and one to dismiss. Each is carried by both Route tie Books, so
// neither links automatically and both list the two Books as candidates.
const (
	ambiguousLinkDocument    = "abababababababababababababababab"
	ambiguousDismissDocument = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"
)

// seedDocumentTabsIfRequested adds two ambiguous documents when a browser spec
// covers acting from each worklist tab, so every other spec keeps its usual
// empty Several matches tab.
func seedDocumentTabsIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_DOCUMENT_TABS") != "1" {
		return
	}
	for _, digest := range []string{ambiguousLinkDocument, ambiguousDismissDocument} {
		store.SeedBookText(fixtures.OwnerID, "fixture-route-tie-a", digest, nil)
		store.SeedBookText(fixtures.OwnerID, "fixture-route-tie-b", digest, nil)
	}
	pushedAt := time.Now().UTC().Add(-90 * time.Minute)
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Fixture Kobo", domain.KosyncPush{
		Document: ambiguousLinkDocument, Progress: "/body/DocFragment[2]", Percentage: 0.31,
		Device: "Kobo Libra", DeviceID: "kobo-1",
		Metadata: domain.KosyncMetadata{Title: "Ein Dokument für zwei Bücher", Filename: "zwei-buecher.epub"},
	}, pushedAt)
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Fixture Kobo", domain.KosyncPush{
		Document: ambiguousDismissDocument, Progress: "/body/DocFragment[5]", Percentage: 0.58,
		Device: "Kobo Libra", DeviceID: "kobo-1",
		Metadata: domain.KosyncMetadata{Title: "Noch ein geteiltes Dokument", Filename: "geteilt.epub"},
	}, pushedAt.Add(-30*time.Minute))
}

// seedBookHighlights gives the lemma-flag fixture Book 22 Highlights from a
// linked Document, so Book detail shows a first page, a second page, a note, a
// Highlight with no chapter, and an unbroken run of text that must wrap. The
// times are fixed, so the canned state is deterministic (ADR 0033).
func seedBookHighlights(store *fixtures.Store) {
	now := time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)
	highlights := make([]domain.Highlight, 0, 22)
	for i := range 22 {
		at := now.Add(time.Duration(i) * time.Hour) // later ones were marked later
		highlights = append(highlights, domain.Highlight{
			Key:       fmt.Sprintf("highlight-%02d", i),
			CreatedAt: at, UpdatedAt: at,
			Pos0:    fmt.Sprintf("/body/DocFragment[%d]/body/p[1]/text().0", i+1),
			Pos1:    fmt.Sprintf("/body/DocFragment[%d]/body/p[1]/text().20", i+1),
			Text:    fmt.Sprintf("Habe nun, ach! Philosophie %02d", i),
			Chapter: "Nacht",
		})
	}
	highlights[0].Note = "Der berühmte Anfang"
	highlights[1].Chapter = ""
	highlights[2].Text = strings.Repeat("Donaudampfschifffahrt", 20)
	const digest = "33333333333333333333333333333333"
	store.SeedBookHighlights(fixtures.OwnerID, fixtures.LemmaFlagBookID, digest, "Fixture Boox", highlights)
	// Three were tried and none found, for different reasons; the rest wait to be
	// matched to the Book's text. None is resolved, so the order stays by time.
	for i, reason := range map[int]domain.HighlightUnresolvedReason{
		3: domain.HighlightNotFound, 4: domain.HighlightTextEdited, 5: domain.HighlightAmbiguous,
	} {
		store.SeedHighlightResolution(fixtures.OwnerID, digest, highlights[i].Key, domain.HighlightResolution{Tried: true, Reason: reason})
	}
	// One was found in the sentence "Das Haus sieht gut aus.", over "Haus sieht",
	// so Book detail offers to study it with both words emphasised.
	store.SeedHighlightResolution(fixtures.OwnerID, digest, highlights[0].Key, domain.HighlightResolution{
		Tried: true, Resolved: true, AnalysisRunID: "fixture-lemma-flag-run", CorpusID: "fixture-lemma-flag-corpus",
		Unit: "fixture-concordance-unit", Span: domain.LookupSpan{Start: 4, End: 14}, Sentences: []int64{3},
	})
}

// seedBookLookups gives the lemma-flag fixture Book 23 Lookups from a linked
// Document, one of which names no word and so is not listed, so Book detail
// shows a first page, a second page and the selection emphasised in its context.
// The last is a rare word, for the "Too rare to study" badge. Only the
// Previously read Book without text has Lookups too (seedNeedsTextPosition).
func seedBookLookups(store *fixtures.Store) {
	now := time.Now().UTC().Truncate(time.Second)
	lookups := make([]domain.Lookup, 0, 23)
	for i := range 23 {
		lookups = append(lookups, domain.Lookup{
			Word:          fmt.Sprintf("Wort%02d", i),
			Selection:     fmt.Sprintf("Wörter%02d", i),
			ContextBefore: "Habe nun, ach! Philosophie, Juristerei und Medizin, und leider auch Theologie durchaus studiert, mit heißem Bemühn und",
			ContextAfter:  "und bin so klug als wie zuvor.",
			LookedUpAt:    now.Add(-time.Duration(i) * time.Hour),
		})
	}
	// One Lookup with no selection shows its word in the context.
	lookups[0].Selection = ""
	lookups[0].Word = "Gelehrte"
	// One Lookup's context is a single unbroken run, which must wrap.
	lookups[1].ContextBefore = strings.Repeat("Donaudampfschifffahrt", 20)
	// The oldest Lookup is a word below the Study frequency floor, so the
	// second page shows the "Too rare to study" badge (ADR 0160).
	lookups[22].Word = "Ablaßhändler"
	lookups[22].Selection = "Ablaßhändler"
	const digest = "11111111111111111111111111111111"
	store.SeedBookLookups(fixtures.OwnerID, fixtures.LemmaFlagBookID, digest, "Fixture Boox", lookups)
	// They were tried: one resolved to a common word, one to an occurrence that
	// names no word (so it is not listed), one that could not be found, one
	// tried before the Book had text (which now reads as waiting for the Book's
	// analysis), and the oldest to a rare word.
	resolutions := map[int]domain.LookupResolution{
		2: {Tried: true, Resolved: true, Sentence: domain.LookupSentence{
			Before:  "Habe nun, ach! Philosophie, Juristerei und Medizin, und leider auch ",
			Surface: "Theologie",
			After:   " durchaus studiert, mit heißem Bemühn und bin so klug als wie zuvor.",
		}, Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "theologie", UPOS: "NOUN"}},
		3: {Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Da steh ich nun, ich armer Tor, in ", Surface: "Wittenberg", After: " und bin so klug als wie zuvor."}},
		4: {Tried: true, Reason: domain.LookupNotFound},
		5: {Tried: true, Reason: domain.LookupNoText},
		22: {Tried: true, Resolved: true, Sentence: domain.LookupSentence{
			Before: "Er las über ", Surface: "Ablaßhändler", After: ".",
		}, Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"}},
	}
	for i, resolution := range resolutions {
		store.SeedLookupResolution(fixtures.OwnerID, digest, lookups[i].Word, lookups[i].LookedUpAt, resolution)
	}
}

// chapterDocument is the Document digest of the analysed file of the fixture
// Book that shows a chapter on Book detail.
const chapterDocument = "dddddddddddddddddddddddddddddddd"

// seedChapterPosition gives a fixture Book an analysed text with a titled
// chapter, an untitled one and a gap for a spine item with no unit, and a
// Device position pushed from the file in its third spine item, so Book detail
// shows "in Zweites Kapitel".
func seedChapterPosition(store *fixtures.Store) {
	unit := func(order, spine uint64, title string) domain.ExtractedUnit {
		return domain.ExtractedUnit{ID: domain.EPUBUnitID(spine, title), Order: order, SpineIndex: spine, Title: title, TitleSource: domain.UnitTitleHeading}
	}
	store.SeedBookText(fixtures.OwnerID, "fixture-route-match", chapterDocument, []domain.ExtractedUnit{unit(0, 0, "Vorwort"), unit(1, 2, "Zweites Kapitel")})
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Palma", domain.KosyncPush{
		Document: chapterDocument, Progress: "/body/DocFragment[3]/body/p[2]/text().0", Percentage: 0.43,
		Device: "Palma", DeviceID: "palma-1",
	}, time.Now().UTC().Add(-2*time.Hour))
	store.SeedPositionSentence(fixtures.OwnerID, "fixture-route-match", domain.PositionSentence{Text: positionSentence, Ordinal: 12, Precision: domain.PositionPrecisionExact})
	// The Italian Current reading, which no other browser spec reads, gets a
	// chapter heading that is one long unbroken word, as an EPUB can leave it,
	// so the layout checks prove a long heading wraps.
	store.SeedBookText(fixtures.OwnerID, fixtures.ItalianGoalBookID, longChapterDocument, []domain.ExtractedUnit{unit(0, 0, longChapterTitle)})
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Palma", domain.KosyncPush{
		Document: longChapterDocument, Progress: "/body/DocFragment[1]/body/p[1]/text().0", Percentage: 0.21,
		Device: "Palma", DeviceID: "palma-1",
	}, time.Now().UTC().Add(-3*time.Hour))
	store.SeedPositionSentence(fixtures.OwnerID, fixtures.ItalianGoalBookID, domain.PositionSentence{Text: "Entrò nel capitolo «" + longChapterTitle + "» e non uscì più.", Ordinal: 0, Precision: domain.PositionPrecisionExact})
}

// readingPositionDocument is the Document digest of the fixture Book whose
// Reading position a browser spec reads.
const readingPositionDocument = "77777777777777777777777777777777"

// seedReadingPositionBook gives one fixture Book, which no other browser spec
// reads, a Device position, so Book detail and the Reading list show a stored
// position without a form to enter one.
func seedReadingPositionBook(store *fixtures.Store) {
	store.SeedBookText(fixtures.OwnerID, "fixture-route-tie-a", readingPositionDocument, nil)
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Palma", domain.KosyncPush{
		Document: readingPositionDocument, Progress: "/body/DocFragment[1]/body/p[1]/text().0", Percentage: 0.35,
		Device: "Palma", DeviceID: "palma-1",
	}, time.Now().UTC().Add(-time.Hour))
}

// positionSentence is the analysed sentence the fixture Device position is
// anchored to, longer than Book detail quotes in full.
const positionSentence = "Mein Vater, mein Vater, und siehst du nicht dort Erlkönigs Töchter am düstern Ort? " +
	"Mein Sohn, mein Sohn, ich seh’ es genau: Es scheinen die alten Weiden so grau, und der Nebel zieht über das Moor."

// longChapterDocument is the Document digest of the analysed file of the fixture
// Book whose only chapter has a long unbroken heading.
const longChapterDocument = "ffffffffffffffffffffffffffffffff"

// longChapterTitle is a heading with no break opportunity, wider than any phone.
const longChapterTitle = "Donaudampfschifffahrtsgesellschaftskapitaensmuetzenfabrikationsvorschriftenzusammenfassung"

// needsTextDocument is the Document digest of a file the learner read on a
// Device and linked to a Previously read Book that has no text.
const needsTextDocument = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

// seedNeedsTextPosition gives the Previously read fixture Book, which has no
// text, a Device position and one Lookup and one Highlight tried against it, so
// Book detail says in each place that it needs its text.
func seedNeedsTextPosition(store *fixtures.Store) {
	store.SeedUnlinkedDocument(fixtures.OwnerID, "Palma", domain.KosyncPush{
		Document: needsTextDocument, Progress: "/body/DocFragment[2]/body/p[1]/text().0", Percentage: 0.64,
		Device: "Palma", DeviceID: "palma-1",
	}, time.Now().UTC().Add(-5*time.Hour))
	if err := store.LinkUnlinkedDocument(context.Background(), fixtures.OwnerID, needsTextDocument, "fixture-read-history"); err != nil {
		log.Fatalf("link the needs-text document: %v", err)
	}
	lookup := domain.Lookup{
		Word: "Sommer", ContextBefore: "Es war ein langer", ContextAfter: "am See.",
		LookedUpAt: time.Now().UTC().Truncate(time.Second).Add(-4 * time.Hour),
	}
	store.SeedBookLookups(fixtures.OwnerID, "fixture-read-history", needsTextDocument, "Palma", []domain.Lookup{lookup})
	store.SeedLookupResolution(fixtures.OwnerID, needsTextDocument, lookup.Word, lookup.LookedUpAt, domain.LookupResolution{Tried: true, Reason: domain.LookupNoText})
	at := time.Now().UTC().Truncate(time.Second).Add(-4 * time.Hour)
	store.SeedBookHighlights(fixtures.OwnerID, "fixture-read-history", needsTextDocument, "Palma", []domain.Highlight{{
		Key: "needs-text", CreatedAt: at, UpdatedAt: at, Text: "ein langer Sommer",
		Pos0: "/body/DocFragment[2]/body/p[1]/text().0", Pos1: "/body/DocFragment[2]/body/p[1]/text().17",
	}})
	store.SeedHighlightResolution(fixtures.OwnerID, needsTextDocument, "needs-text", domain.HighlightResolution{Tried: true, Reason: domain.HighlightNoText})
}

// seedBookReadingTime gives a fixture Book Page visits from a linked Document,
// so Book detail shows its Reading time as hours and minutes. It is the Book
// that has the Lookups, so the sections are seen together.
func seedBookReadingTime(store *fixtures.Store) {
	// Fixed days, so the Reading days list reads the same on every run: 1 March
	// before 05:00 Berlin time counts for 28 February.
	starts := []time.Time{
		time.Date(2026, time.March, 1, 3, 30, 0, 0, time.UTC),
		time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC),
		time.Date(2026, time.March, 2, 18, 0, 0, 0, time.UTC),
	}
	visits := make([]domain.PageVisit, 0, len(starts))
	for i, seconds := range []int{3000, 1800, 900} {
		visits = append(visits, domain.PageVisit{Page: i + 1, TotalPages: 300, Start: starts[i], Duration: seconds})
	}
	store.SeedBookPageVisits(fixtures.OwnerID, fixtures.LemmaFlagBookID, "22222222222222222222222222222222", "Fixture Boox", visits)
}

// deviceCompletionDocument is the Document digest the Device completion
// fixture links to its Book.
const deviceCompletionDocument = "33333333333333333333333333333333"

// deviceCompletionDate is the status date the seeded Device completion reports,
// fixed so the Read history reads the same on every run.
const deviceCompletionDate = "2026-01-15"

// seedDeviceCompletion records a Finished Book status from a Device named Palma
// for a To Read Book, so Read history shows a Device completion, when the
// browser spec asks. Every other spec starts with no Device completion.
func seedDeviceCompletion(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_DEVICE_COMPLETION") != "1" {
		return
	}
	store.SeedBookDeviceCompletion(
		fixtures.OwnerID, fixtures.LemmaFlagBookID, deviceCompletionDocument,
		"fixture-device-completion", "Palma", deviceCompletionDate,
		time.Date(2026, time.January, 15, 18, 0, 0, 0, time.UTC),
	)
}

// seedBookReadSpans gives a fixture Book Read spans its current analysis cannot
// place, so Book detail explains them: eight are another file and four are
// position too coarse. One more is still waiting for placement and is not
// counted. It is the Book that has the Reading time, so the sections are seen
// together.
func seedBookReadSpans(store *fixtures.Store) {
	start := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	spans := make([]fixtures.SeededReadSpan, 0, 13)
	for i := range 8 {
		spans = append(spans, fixtures.SeededReadSpan{Span: fixtureReadSpan(start, i), Reason: domain.ReadSpanAnotherFile})
	}
	for i := 8; i < 12; i++ {
		spans = append(spans, fixtures.SeededReadSpan{Span: fixtureReadSpan(start, i), Reason: domain.ReadSpanTooCoarse})
	}
	spans = append(spans, fixtures.SeededReadSpan{Span: fixtureReadSpan(start, 12), Pending: true})
	store.SeedBookReadSpans(fixtures.OwnerID, fixtures.LemmaFlagBookID, "22222222222222222222222222222222", "Fixture Boox", spans)
}

// seedBookReadingShare gives the Book that has the Reading time and Read spans
// what it says the learner read: three selected units with their shares and last
// read times, and a Book total. A unit the learner skipped shows 0%. The second
// Book seeded with no reading shows no section.
func seedBookReadingShare(store *fixtures.Store) {
	now := time.Now().UTC().Truncate(time.Second)
	store.SeedBookReadingShare(fixtures.OwnerID, fixtures.LemmaFlagBookID, 58, []fixtures.SeededReadingShareUnit{
		{UnitID: "fixture-share-one", Title: "Kapitel Eins", Share: 100, LastRead: now.Add(-2 * time.Hour)},
		{UnitID: "fixture-share-two", Title: "Kapitel Zwei", Share: 75, LastRead: now.Add(-26 * time.Hour)},
		{UnitID: "fixture-share-three", Title: "Kapitel Drei", Share: 0},
	})
}

// seedBookEncounters gives the fixture Book's word list the words the learner
// met while reading it, so browser acceptance sees "met N×" beside "looked up
// N×". It also gives the Concordance lemma a history across two Books and a
// seeded Lookup total, with the occurrence the fixture sentence shows. It is the
// Book whose word list renders, not the one seeded with Read spans.
func seedBookEncounters(store *fixtures.Store) {
	last := time.Now().UTC().Add(-50 * time.Hour)
	first := last.Add(-8 * 24 * time.Hour)
	// The Read by you scenario's 30 occurrences include three never read, so the
	// filter both narrows the page and still needs a second one.
	readByYou := fixtures.ReadByYouFixtureEncounter(last)
	readByYou.First = first
	store.SeedBookEncounters(fixtures.OwnerID, fixtures.BookID, "de", []fixtures.SeededEncounter{
		{CanonicalLemma: "haus", UPOS: "NOUN", Count: 2, First: first, Last: last, Occurrences: []fixtures.SeededEncounterOccurrence{
			{UnitID: "fixture-concordance-unit", Start: 4, End: 8, Last: last},
		}},
		{CanonicalLemma: "lesen", UPOS: "VERB", Count: 5, First: first, Last: last},
		readByYou,
	})
	// A second Book makes the Haus summary cross Books, as the Concordance line
	// reads Encounters across every Book.
	store.SeedBookEncounters(fixtures.OwnerID, "fixture-kwic-two", "de", []fixtures.SeededEncounter{
		{CanonicalLemma: "haus", UPOS: "NOUN", Count: 1, First: first, Last: last},
	})
	store.SeedConcordanceLookups(fixtures.OwnerID, "de", []fixtures.SeededLookupTotal{
		{CanonicalLemma: "haus", UPOS: "NOUN", Count: 2},
	})
}

// fixtureReadSpan is one Read span of the seeded batch, each with its own place
// in the probe chapter.
func fixtureReadSpan(start time.Time, i int) domain.ReadSpan {
	return domain.ReadSpan{
		StartXPointer: fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", i+1),
		EndXPointer:   fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().40", i+1),
		Start:         start.Add(time.Duration(i) * time.Minute),
		Duration:      30,
	}
}

// clearBooksNeedingActionIfRequested deletes every Book that needs action
// when the browser spec asks, so the header shows its running pill instead of
// its attention pill. Every other spec keeps the full set of Book states.
func clearBooksNeedingActionIfRequested(store *fixtures.Store) {
	if os.Getenv("MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION") != "1" {
		return
	}
	ctx := context.Background()
	books, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
	if err != nil {
		log.Fatalf("list Books needing action: %v", err)
	}
	capabilities, err := fixtures.Capabilities{}.GetCapabilities(ctx)
	if err != nil {
		log.Fatalf("read fixture capabilities: %v", err)
	}
	ready := domain.NewReadyLanguages(capabilities.ReadyLanguages())
	now := time.Now()
	var needingAction []string
	for _, book := range books {
		if domain.ClassifyBookState(book, now, ready).NeedsAction() {
			needingAction = append(needingAction, book.Book.ID)
		}
	}
	store.DeleteBooks(needingAction...)
}

// removeAllBooksIfRequested leaves the learner with no Book, job or word in
// study when the browser spec asks (MOUSEION_FIXTURE_EMPTY_LEARNER=1), so the
// new-user checklist and the empty states can be seen; "to-read" leaves one
// unstarted To Read Book, so the checklist can be seen beside a Book. Every
// other spec keeps the seeded Books.
func removeAllBooksIfRequested(store *fixtures.Store) {
	switch os.Getenv("MOUSEION_FIXTURE_EMPTY_LEARNER") {
	case "1":
		store.StartAsNewLearner()
	case "to-read":
		store.StartAsLearnerWithAToReadBook()
	}
}

// handleFixtureScenarios adds the routes browser acceptance drives the fixture
// with; they exist only in the fixture server.
func handleFixtureScenarios(mux *http.ServeMux, store *fixtures.Store) {
	// Browser acceptance selects the Working desk's degraded states here; the
	// route exists only in the fixture server.
	mux.HandleFunc("POST /fixture/vocabulary-browse-scenario", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := store.SetVocabularyBrowseScenario(r.PostForm.Get("scenario")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Browser acceptance finishes the running analysis here, so the header's
	// poll can show the ready notice; the route exists only in the fixture
	// server.
	mux.HandleFunc("POST /fixture/finish-preparation", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !store.FinishFixturePreparation(r.PostForm.Get("book_id"), time.Now()) {
			http.Error(w, "no running analysis", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
