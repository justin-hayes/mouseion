package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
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

// screeningConfirmSession is a signed-in learner with German Most-common words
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

// screeningFormWords reads the identities a rendered Screening-style page posts.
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

// screeningFormDiscards reads the identities a rendered Screening-style page's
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

// failingDictionary is a dictionary index whose lookup fails.
type failingDictionary struct{}

func (failingDictionary) Name() string    { return "failing" }
func (failingDictionary) Version() string { return "1" }
func (failingDictionary) Lookup(context.Context, enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	return enrichment.LexicalEntry{}, false, errors.New("dictionary unavailable")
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

// screeningCountFailure is a Study store whose checked-word count fails.
type screeningCountFailure struct{ StudyStore }

func (screeningCountFailure) CountStudyScreenedWords(context.Context, string, string) (int, error) {
	return 0, errors.New("count unavailable")
}

// screeningWriteFailure is a Study store whose page confirmation fails.
type screeningWriteFailure struct{ StudyStore }

func (screeningWriteFailure) RecordStudyScreeningPage(context.Context, string, string, domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	return nil, errors.New("screening unavailable")
}

// TestStudyScreeningPageStillWorksOnItsOldAddress is the small compatibility
// cover for the old Screening page and confirm form until #4091 retires them.
// Substantive coverage lives on the Checklist routes.
func TestStudyScreeningPageStillWorksOnItsOldAddress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/screening", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="study-screening-words"`)
	assert.Contains(t, body, `id="study-screening-count">3 words waiting to be screened.`)
	values := screeningFormWords(t, body)
	require.Len(t, values, 3)

	response := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values[:2],
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/screening", response.Header().Get("Location"))

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2)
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

func TestStudyScreeningPageCountsAWordWithoutAPartOfSpeech(t *testing.T) {
	t.Parallel()
	primer := newPrimerTestHandler(nil)

	assert.Equal(t, "1 word waiting to be screened.", screeningWordsText(1, 1))
	assert.Equal(t, "2 words waiting to be screened.", screeningWordsText(2, 2))
	assert.Equal(t, "Showing 40 of 41 words waiting to be screened.", screeningWordsText(40, 41))
	assert.Equal(t, "1 word waiting", screeningWaitingText(1))
	assert.Equal(t, "2 words waiting", screeningWaitingText(2))
	assert.Equal(t, "1 word screened", screeningScreenedText(1))
	assert.Equal(t, "2 words screened", screeningScreenedText(2))
	assert.Equal(t, "1 word was no longer available to screen and was left untouched.", screeningSkippedText(1))
	assert.Equal(t, "2 words were no longer available to screen and were left untouched.", screeningSkippedText(2))

	word := primer.studyScreeningWordView(t.Context(), "de", domain.WordItem("de", "haus", "", ""))
	assert.Equal(t, "haus", word.Headword, "a word with no part of speech has no capitalised noun form")
	assert.Empty(t, word.PartOfSpeech, "a word with no part of speech shows none")
}
