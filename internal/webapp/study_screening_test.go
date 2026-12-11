package webapp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningFrequencies is a small table the tests state, so the order and the
// floor never depend on the real wordfreq data.
func screeningFrequencies(values map[string]float64) domain.StudyFrequencySource {
	table := domain.StudyFrequencyTable(values)
	return func(string) domain.StudyFrequencyTable { return table }
}

// screeningFixtureSession is a learner whose German Book holds occurrences of
// Haus and Hund, with a stated frequency table.
func screeningFixtureSession(t *testing.T, values map[string]float64) (http.Handler, []*http.Cookie) {
	t.Helper()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(values))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
	})
	return h, cookies
}

// seedScreeningOccurrences gives the fixture Book two occurrences of Haus and
// one of Hund, so the learner has met them in Read text.
func seedScreeningOccurrences(store *fixtures.Store) {
	for i, word := range []string{"haus", "haus", "hund"} {
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(40 + 10*i), EndOffset: int64(44 + 10*i),
			SentenceOrdinal: int64(2 + i), TokenOrdinal: 1, Surface: word, RawLemma: word,
			CanonicalLemma: word, UPOS: "NOUN", SentenceText: "Hier steht " + word + " im Satz.",
		})
	}
}

func TestStudyScreeningPageShowsTheWordsWaitingInFrequencyOrder(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5, "tisch": 3.0})

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	require.Contains(t, page, `id="study-screening-words"`)
	assert.Contains(t, page, `id="study-screening-count">2 words waiting to be screened.`)
	// The German noun carries its article; the word with no dictionary entry
	// stays as written. Both show their part of speech.
	assert.Contains(t, page, `>das Haus<`)
	assert.Contains(t, page, `>Hund<`)
	assert.Regexp(t, `study-screening__headword" lang="de">das Haus</span>\s*<span class="study-screening__pos">Noun</span>`, page)
	assert.Less(t, strings.Index(page, "das Haus"), strings.Index(page, "Hund"),
		"the most common word leads")

	for _, absent := range []string{"study-card__sentence", "study-card__gloss", "study-card__translation", "Meaning"} {
		assert.NotContains(t, page, absent, "a Screening word carries no %q", absent)
	}
}

func TestStudyPageLinksToScreeningWhileWordsWait(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5})

	response := getAs(t, h, "/de/study", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-screening-link"`)
	assert.Contains(t, page, `href="/de/study/screening"`)
	assert.Contains(t, page, `id="study-screening-waiting">2 words waiting`)
}

func TestStudyPageLeavesScreeningOutWhenNoneIsOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status       domain.StudyStatus
		frequencies  map[string]float64
		expectLinked bool
	}{
		"Maintaining":          {status: domain.StudyStatusMaintaining, frequencies: map[string]float64{"haus": 4.0, "hund": 3.5}},
		"Paused":               {status: domain.StudyStatusPaused, frequencies: map[string]float64{"haus": 4.0, "hund": 3.5}},
		"no frequency data":    {status: domain.StudyStatusAcquiring, frequencies: nil},
		"no words waiting":     {status: domain.StudyStatusAcquiring, frequencies: map[string]float64{"tisch": 5.0}},
		"Acquiring with words": {status: domain.StudyStatusAcquiring, frequencies: map[string]float64{"haus": 4.0, "hund": 3.5}, expectLinked: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(tc.frequencies))
			seedScreeningOccurrences(store)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

			page := getAs(t, h, "/de/study", cookies).Body.String()

			if tc.expectLinked {
				assert.Contains(t, page, `id="study-screening-link"`)
				return
			}
			assert.NotContains(t, page, `id="study-screening-link"`)
		})
	}
}

func TestStudyScreeningPageIsTheEmptyStateWithoutEligibleWords(t *testing.T) {
	t.Parallel()
	// The table has data but none of the words the learner has met: both are
	// below the floor, so the page has nothing to screen.
	h, cookies := screeningFixtureSession(t, map[string]float64{"tisch": 5.0})

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, "No words left to screen")
	assert.NotContains(t, page, `id="study-screening-words"`)
	assert.NotContains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-screening-link"`,
		"the Study page gives no link to an empty page")
}

func TestStudyScreeningGoesBackToStudyWhenTheLanguageOffersNone(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status      domain.StudyStatus
		frequencies map[string]float64
	}{
		"Maintaining":       {status: domain.StudyStatusMaintaining, frequencies: map[string]float64{"haus": 4.0}},
		"Paused":            {status: domain.StudyStatusPaused, frequencies: map[string]float64{"haus": 4.0}},
		"no frequency data": {status: domain.StudyStatusAcquiring, frequencies: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(tc.frequencies))
			seedScreeningOccurrences(store)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

			response := getAs(t, h, "/de/study/screening", cookies)

			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
		})
	}
}

func TestStudyScreeningPageCountsAWordWithoutAPartOfSpeech(t *testing.T) {
	t.Parallel()
	primer := newPrimerTestHandler(&primerStudyStore{}, nil)

	assert.Equal(t, "1 word waiting to be screened.", screeningWordsText(1, 1))
	assert.Equal(t, "2 words waiting to be screened.", screeningWordsText(2, 2))
	assert.Equal(t, "Showing 40 of 41 words waiting to be screened.", screeningWordsText(40, 41))
	assert.Equal(t, "1 word waiting", screeningWaitingText(1))
	assert.Equal(t, "2 words waiting", screeningWaitingText(2))

	word := primer.studyScreeningWordView(t.Context(), "de", domain.WordItem("de", "haus", "", ""))
	assert.Equal(t, "haus", word.Headword, "a word with no part of speech has no capitalised noun form")
	assert.Empty(t, word.PartOfSpeech, "a word with no part of speech shows none")
}

// screeningReadFailure is a Study store whose Screening read fails.
type screeningReadFailure struct{ StudyStore }

func (screeningReadFailure) ListStudyScreeningCandidates(context.Context, string, string) ([]domain.StudyScreeningCandidate, error) {
	return nil, errors.New("screening unavailable")
}

// screeningProgressFailure is a Study store whose progress read fails.
type screeningProgressFailure struct{ StudyStore }

func (screeningProgressFailure) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return nil, errors.New("progress unavailable")
}

// screeningReportsFailure is a Study store whose open-report read fails.
type screeningReportsFailure struct{ StudyStore }

func (screeningReportsFailure) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, errors.New("reports unavailable")
}

// screeningStatusFailure is a Study store whose status read fails.
type screeningStatusFailure struct{ StudyStore }

func (screeningStatusFailure) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return nil, errors.New("statuses unavailable")
}

// screeningStoreWith is a fixture store with occurrences and one failing read.
func screeningStoreWith(t *testing.T, wrap func(StudyStore) StudyStore) (http.Handler, []*http.Cookie) {
	t.Helper()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = wrap(services.Store.Study)
	})
	return h, cookies
}

func TestStudyScreeningPageFailsWhenItsReadFails(t *testing.T) {
	t.Parallel()
	base := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(base)
	h, cookies, _, _ := fixtureSessionWithStore(t, base, func(services *Services) {
		services.Store.Study = screeningReadFailure{StudyStore: services.Store.Study}
	})

	response := getAs(t, h, "/de/study/screening", cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code, "a failed Screening read leaves Today standing")
	assert.NotContains(t, page.Body.String(), `id="study-screening-link"`)
}

func TestStudyScreeningPageFailsWhenALearnerStateReadFails(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"progress": func(store StudyStore) StudyStore { return screeningProgressFailure{StudyStore: store} },
		"reports":  func(store StudyStore) StudyStore { return screeningReportsFailure{StudyStore: store} },
		"statuses": func(store StudyStore) StudyStore { return screeningStatusFailure{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies := screeningStoreWith(t, wrap)
			response := getAs(t, h, "/de/study/screening", cookies)
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study", cookies).Code,
				"the Study page fails the same way")
		})
	}
}

func TestStudyScreeningGoesBackToStudyWhenStudyDoesNotServeTheLanguage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.StudyAvailable = func(string) bool { return false }
	})

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
}

func TestStudyScreeningPageShowsAtMostOnePage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	values := make(map[string]float64, domain.ScreeningPageSize+1)
	for i := 0; i <= domain.ScreeningPageSize; i++ {
		lemma := fmt.Sprintf("wort%02d", i)
		values[lemma] = 4.0 + float64(i)/1000
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(i * 10), EndOffset: int64(i*10 + 5),
			SentenceOrdinal: int64(i + 1), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + ".",
		})
	}
	store.WithStudyFrequencies(screeningFrequencies(values))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Equal(t, domain.ScreeningPageSize, strings.Count(page, `class="study-screening__word"`))
	assert.Contains(t, page, `id="study-screening-count">Showing 40 of 41 words waiting to be screened.`)
}

// failingDictionary is a dictionary index whose lookup fails.
type failingDictionary struct{}

func (failingDictionary) Name() string    { return "failing" }
func (failingDictionary) Version() string { return "1" }
func (failingDictionary) Lookup(context.Context, enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	return enrichment.LexicalEntry{}, false, errors.New("dictionary unavailable")
}

func TestStudyScreeningPageShowsTheBareHeadwordWhenTheDictionaryFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = failingDictionary{}
	})

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `lang="de">Haus<`, "a failed lookup leaves the bare headword")
	assert.NotContains(t, page, `>das Haus<`)
}

// screeningHeldStore holds Hund with an open Wrong-word report.
type screeningHeldStore struct{ StudyStore }

func (screeningHeldStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return []domain.StudyReport{{
		StudyItem: domain.WordItem("de", "hund", "NOUN", ""), Kind: domain.StudyReportWrongWord,
	}}, nil
}

// screeningWithdrawnStore reports Hund's only progress as withdrawn.
type screeningWithdrawnStore struct{ StudyStore }

func (screeningWithdrawnStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return []domain.StudyProgress{{
		StudyItem: domain.WordItem("de", "hund", "NOUN", ""), Withdrawn: true,
	}}, nil
}

func TestStudyScreeningPageLeavesOutAWordHeldOrWithdrawn(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"held by a Wrong-word report": func(store StudyStore) StudyStore { return screeningHeldStore{StudyStore: store} },
		"withdrawn from study":        func(store StudyStore) StudyStore { return screeningWithdrawnStore{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies := screeningStoreWith(t, wrap)
			page := getAs(t, h, "/de/study/screening", cookies).Body.String()
			assert.Contains(t, page, `>das Haus<`)
			assert.NotContains(t, page, `>Hund<`)
			assert.Contains(t, page, `id="study-screening-count">1 word waiting to be screened.`)
		})
	}
}

func TestStudyScreeningPageLeavesOutAWordBelowTheFloorOrNeverMet(t *testing.T) {
	t.Parallel()
	t.Run("below the floor", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0}))
		seedScreeningOccurrences(store)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		page := getAs(t, h, "/de/study/screening", cookies).Body.String()
		assert.Contains(t, page, `>Haus<`, "the word above the floor stays")
		assert.NotContains(t, page, `>Hund<`, "a word with no frequency evidence is below the floor")
	})
	t.Run("never met in Read text", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: 10, EndOffset: 14,
			SentenceOrdinal: 2, TokenOrdinal: 1, Surface: "haus", RawLemma: "haus",
			CanonicalLemma: "haus", UPOS: "NOUN", SentenceText: "Hier steht haus.",
		})
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		page := getAs(t, h, "/de/study/screening", cookies).Body.String()
		assert.Contains(t, page, `>Haus<`)
		assert.NotContains(t, page, `>Hund<`, "a word with no occurrence is not met in Read text")
	})
}

// screeningConfirmSession is a signed-in learner with German Screening words
// and a stated frequency table, whose clock the test controls.
func screeningConfirmSession(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store, *testutil.ManualClock) {
	t.Helper()
	return studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store.WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5, "tisch": 3.0}))
		seedScreeningOccurrences(store)
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: 80, EndOffset: 85,
			SentenceOrdinal: 6, TokenOrdinal: 1, Surface: "tisch", RawLemma: "tisch",
			CanonicalLemma: "tisch", UPOS: "NOUN", SentenceText: "Hier steht tisch im Satz.",
		})
		services.Dictionary = fixtures.Dictionary{}
	})
}

var screeningFormWord = regexp.MustCompile(`name="word" value="([^"]+)"`)

// screeningFormWords reads the identities a rendered Screening page posts.
func screeningFormWords(t *testing.T, page string) []string {
	t.Helper()
	matches := screeningFormWord.FindAllStringSubmatch(page, -1)
	require.NotEmpty(t, matches, "the page posts its words")
	values := make([]string, 0, len(matches))
	for _, match := range matches {
		values = append(values, match[1])
	}
	return values
}

var screeningFormDiscard = regexp.MustCompile(`name="discard" value="([^"]+)"`)

// screeningFormDiscards reads the identities a rendered Screening page's
// Discard answers name.
func screeningFormDiscards(t *testing.T, page string) []string {
	t.Helper()
	matches := screeningFormDiscard.FindAllStringSubmatch(page, -1)
	values := make([]string, 0, len(matches))
	for _, match := range matches {
		values = append(values, match[1])
	}
	return values
}

func TestStudyScreeningConfirmAnswersThePageAndShowsTheScreenedCount(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 3)

	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values[:2],
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/screening", response.Header().Get("Location"))

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2)
	due := domain.NextStudyDayStart(clock.Now())
	for _, word := range progress {
		assert.True(t, word.Screened)
		assert.True(t, domain.IsStudyMature(word))
		assert.True(t, due.Equal(word.Memory.Due))
	}

	// One word waits, so the Study link shows both counts. Opening Study offers
	// a batch; declining it shows Today's details, the link among them.
	first := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, first.Code)
	decline := readingTestRequest(t, h, "/study/batches/decline", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "offer": {"1"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, decline.Code)
	studyPage := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, studyPage, `id="study-screening-waiting">1 word waiting`)
	assert.Contains(t, studyPage, `id="study-screening-screened">2 words screened`)
	// The next page holds the word that did not confirm.
	assert.Contains(t, getAs(t, h, "/de/study/screening", cookies).Body.String(), `id="study-screening-words"`)
}

func TestStudyScreeningConfirmLeavesStaleWordsUntouchedAndSaysSo(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies).Body.String()
	values := screeningFormWords(t, page)
	stale := screeningWordValue(domain.WordItem("de", "wiese", "NOUN", ""))
	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": append(values[:1], stale),
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "skipped=1")

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "the stale word is left untouched")
	assert.NotEqual(t, "wiese", progress[0].CanonicalLemma)

	next := getAs(t, h, "/de/study/screening?skipped=1", cookies).Body.String()
	assert.Contains(t, next, `id="study-screening-skipped"`)
	assert.Contains(t, next, "1 word was no longer available to screen and was left untouched.")
}

func TestStudyScreeningConfirmRejectsAWordThePageCouldNotWrite(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := screeningConfirmSession(t)

	haus := screeningWordValue(domain.WordItem("de", "haus", "NOUN", ""))
	notJSON := base64.RawURLEncoding.EncodeToString([]byte("x"))
	missingFields := base64.RawURLEncoding.EncodeToString([]byte("{}"))
	tooMany := make([]string, 0, domain.ScreeningPageSize+1)
	for i := 0; i <= domain.ScreeningPageSize; i++ {
		tooMany = append(tooMany, screeningWordValue(domain.WordItem("de", fmt.Sprintf("wort%02d", i), "NOUN", "")))
	}
	for name, tc := range map[string]struct {
		values url.Values
		want   int
	}{
		"no word":          {values: url.Values{"csrf_token": {csrf}, "language": {"de"}}, want: http.StatusBadRequest},
		"not base64":       {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {"!"}}, want: http.StatusBadRequest},
		"not JSON":         {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {notJSON}}, want: http.StatusBadRequest},
		"missing fields":   {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {missingFields}}, want: http.StatusBadRequest},
		"repeated word":    {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus, haus}}, want: http.StatusBadRequest},
		"more than a page": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": tooMany}, want: http.StatusBadRequest},
		"Not yet for a word not on the page": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
			"not_yet": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))}}, want: http.StatusBadRequest},
		"repeated Not yet": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus, screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))},
			"not_yet": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", "")), screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))}}, want: http.StatusBadRequest},
		"malformed Not yet": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus}, "not_yet": {"!"}}, want: http.StatusBadRequest},
		"Discard for a word not on the page": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
			"discard": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))}}, want: http.StatusBadRequest},
		"malformed Discard": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus}, "discard": {"!"}}, want: http.StatusBadRequest},
		"both Not yet and Discard": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
			"not_yet": {haus}, "discard": {haus}}, want: http.StatusBadRequest},
		"missing CSRF": {values: url.Values{"language": {"de"}, "word": {haus}}, want: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response := readingTestRequest(t, h, "/study/screening", tc.values, cookies)
			assert.Equal(t, tc.want, response.Code)
		})
	}
}

func TestStudyScreeningPageRendersTheNotYetToggle(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5})

	response := getAs(t, h, "/de/study/screening", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-screening-hint"`, "the page says Already known is the default")
	assert.Equal(t, 2, strings.Count(page, `class="study-screening__answer-input" type="checkbox" name="not_yet"`),
		"every word has its own answer control")
	assert.NotRegexp(t, `name="not_yet" value="[^"]*" checked`, page, "every word starts Already known")
	assert.Equal(t, 2, strings.Count(page, `>Not yet<`), "each control names the answer it gives")
	assert.Equal(t, 2, strings.Count(page, `class="study-screening__discard-input" type="checkbox" name="discard"`),
		"every word offers its own Discard answer")
	assert.NotRegexp(t, `name="discard" value="[^"]*" checked`, page, "no word starts Discarded")
	assert.ElementsMatch(t, screeningFormWords(t, page), screeningFormDiscards(t, page),
		"a Discard answer names its own word")
	assert.Equal(t, 2, strings.Count(page, `>Discard<span class="sr-only">`), "each Discard control names the word")
}

func TestStudyScreeningConfirmAnswersAWordNotYet(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	hund := screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))

	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": {hund}, "not_yet": {hund},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/screening", response.Header().Get("Location"))

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "Not yet claims nothing: no Study progress")
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "Not yet is not an Already-known answer")

	next := getAs(t, h, "/de/study/screening", cookies).Body.String()
	assert.NotContains(t, next, `>Hund<`, "a word answered Not yet never returns to Screening")
	assert.Contains(t, next, `>das Haus<`, "the rest of the page still waits")
	assert.Contains(t, next, `>der Tisch<`)
}

func TestStudyScreeningConfirmDiscardsAWordAndAnswersTheRestAlreadyKnown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies).Body.String()
	values, discards := screeningFormWords(t, page), screeningFormDiscards(t, page)
	require.Len(t, values, 3)
	require.Len(t, discards, 3)

	// Hund is the second word in the stated order; its Discard answer is the
	// second value.
	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values, "discard": {discards[1]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/screening", response.Header().Get("Location"))

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2, "two words answer Already known")
	for _, word := range progress {
		assert.NotEqual(t, "hund", word.CanonicalLemma, "the discarded word claims no progress")
		assert.True(t, word.Screened)
		assert.True(t, domain.IsStudyMature(word))
		assert.True(t, domain.NextStudyDayStart(clock.Now()).Equal(word.Memory.Due))
	}
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, events, 2)

	discarded, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discarded, 1)
	assert.Equal(t, domain.WordItem("de", "hund", "NOUN", ""), discarded[0].StudyItem)
	assert.False(t, discarded[0].RemovedProgress(), "a Screening word has no Study progress to remove")

	// The discarded word leaves Screening with the two it was confirmed with.
	next := getAs(t, h, "/de/study/screening", cookies).Body.String()
	assert.Contains(t, next, "No words left to screen")
}

func TestStudyScreeningConfirmSkipsAStaleDiscard(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies).Body.String()
	values, discards := screeningFormWords(t, page), screeningFormDiscards(t, page)
	require.Len(t, discards, 3)
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": values, "discard": {discards[1]}}
	first := readingTestRequest(t, h, "/study/screening", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)

	// The same answered page posted again skips every word, including the
	// discard that already stands, rather than failing.
	again := readingTestRequest(t, h, "/study/screening", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Contains(t, again.Header().Get("Location"), "skipped=3")
	discarded, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discarded, 1, "a repeat keeps the standing discard")
}

func TestStudyScreeningConfirmTreatsAnAbsentAnswerAsAlreadyKnown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies)
	values := screeningFormWords(t, page.Body.String())
	require.NotEmpty(t, values)
	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values[:1],
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "a word with no answer posted is Already known")
	assert.True(t, progress[0].Screened)
}

// screeningCountFailure is a Study store whose screened-word count fails.
type screeningCountFailure struct{ StudyStore }

func (screeningCountFailure) CountStudyScreenedWords(context.Context, string, string) (int, error) {
	return 0, errors.New("count unavailable")
}

func TestStudyScreeningLinkSurvivesAFailedScreenedCount(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = screeningCountFailure{StudyStore: services.Store.Study}
	})

	page := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `id="study-screening-link"`, "a failed count leaves the link to the words waiting")
	assert.NotContains(t, page.Body.String(), `id="study-screening-screened"`)
}

// screeningWriteFailure is a Study store whose Screening confirmation fails.
type screeningWriteFailure struct{ StudyStore }

func (screeningWriteFailure) RecordStudyScreeningPage(context.Context, string, string, domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	return nil, errors.New("screening unavailable")
}

func TestStudyScreeningConfirmFailsWhenTheWriteFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = screeningWriteFailure{StudyStore: services.Store.Study}
	})
	values := screeningFormWords(t, getAs(t, h, "/de/study/screening", cookies).Body.String())

	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values,
	}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}
