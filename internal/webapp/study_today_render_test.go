package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

// Today no longer shows Boosts (spec #3274): no Boost list, progress or Remove
// control, and no Waiting line, whatever the language's Study status.
func TestStudyTodayShowsNoBoostsWhateverTheStudyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Status: status})
			require.NotContains(t, page, `id="study-boosts"`)
			require.NotContains(t, page, `data-study-boost`)
			require.NotContains(t, page, "Waiting:")
			require.NotContains(t, page, "Boost removed.")
			require.NotContains(t, page, "Learn these words", "the batch offer is retired")
		})
	}
}

// New words a day moved off Today to the language's Study details page: no
// Today state renders the form.
func TestStudyTodayDoesNotShowTheNewWordsPerDayForm(t *testing.T) {
	t.Parallel()
	for _, status := range domain.StudyStatuses() {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{
				Language: "de", LanguageLabel: "German", Available: true,
				Status: status,
			})
			require.NotContains(t, page, `action="/study/new-words-per-day"`)
			require.NotContains(t, page, `name="new_words_per_day"`)
			require.NotContains(t, page, `id="study-new-words-per-day-heading"`)
		})
	}
}

// The idle Today page keeps the reviews waiting for a new sentence after a
// correction; only the focused Study session drops that line.
func TestStudyTodayShowsReviewsWaitingAfterACorrection(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Reintroducing: 1,
	})
	require.Contains(t, page, `id="study-reintroducing"`)
	require.Contains(t, page, "1 review is waiting for a new sentence after a correction.")
}

// seedForecastDueReview seeds one mature word due today whose introducing
// occurrence is present, so the handler's correction check leaves it in Today
// and tomorrow's forecast.
func seedForecastDueReview(t *testing.T, store *fixtures.Store, lemma string, now time.Time) {
	t.Helper()
	identity := domain.WordItem("de", lemma, "NOUN", "")
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 4, EndOffset: 7,
		SentenceOrdinal: 1, TokenOrdinal: 3,
		Surface: lemma, RawLemma: lemma, CanonicalLemma: lemma, UPOS: "NOUN",
		SentenceText: "Der Weg führt zum Haus.",
	})
	store.SeedDueRecognitionCard(fixtures.OwnerID, identity, domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 1, TokenOrdinal: 3, Sentence: "Der Weg führt zum Haus.", TargetWord: lemma,
		Gloss: "the meaning", SentenceTranslation: "The way leads home.", SentenceTranslationTargets: []string{"way"},
	}, now)
}

// The session header and the idle Today page render through the handler with
// tomorrow's forecast line and the reviews left today, without the retired No
// new words today control or its Undo (ADR 0204 §2, §3).
func TestStudyHandlerPagesShowForecastAndReviewsLeftWithoutIntakeControl(t *testing.T) {
	t.Parallel()
	t.Run("session header", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSession(t)
		now := clock.Now()
		require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, now))
		seedForecastDueReview(t, store, "wiese", now)
		seedForecastDueReview(t, store, "wolke", now)
		response := getAs(t, h, "/de/study", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		require.Contains(t, page, `class="study-session-header"`)
		require.Contains(t, page, `id="study-forecast"`)
		require.Contains(t, page, "About 2 reviews tomorrow")
		require.Contains(t, page, "2 reviews left today.")
		require.NotContains(t, page, "No new words today")
		require.NotContains(t, page, "Undo No new words today")
	})
	t.Run("idle Today page", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSession(t)
		now := clock.Now()
		require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, now))
		seedForecastDueReview(t, store, "wiese", now)
		first := getAs(t, h, "/de/study", cookies)
		require.Equal(t, http.StatusOK, first.Code)
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		require.NoError(t, store.SupersedeStudyMaterial(t.Context(), fixtures.OwnerID, progress[0].MaterialID))
		// Reviews seeded after the plan was made are not in today's plan but
		// count in tomorrow's forecast.
		seedForecastDueReview(t, store, "wolke", now)
		seedForecastDueReview(t, store, "sonne", now)

		response := getAs(t, h, "/de/study", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		require.Contains(t, page, `id="study-today-heading"`, "the ordinary idle Today page renders")
		require.Contains(t, page, `id="study-remaining"`)
		require.Contains(t, page, "1 review left today.")
		require.Contains(t, page, `id="study-forecast"`)
		require.Contains(t, page, "About 2 reviews tomorrow")
		require.NotContains(t, page, "No new words today")
		require.NotContains(t, page, "Undo No new words today")
	})
}

// The idle Today page still shows reviews waiting for their first sentence:
// only the focused Study session drops that count.
func TestStudyTodayStillShowsReviewsWaitingForTheirFirstSentence(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, FirstMaterial: 1,
	})
	require.Contains(t, page, `id="study-preparing"`)
	require.Contains(t, page, "1 review is waiting for its sentence to be prepared.")
}
