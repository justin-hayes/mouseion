package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	productionUnknownMissingID  = "00000000-0000-4000-8000-000000000001"
	productionUnknownOtherOwner = "another-learner"
)

// fixtureOtherLearnerProductionProgress seeds another learner's Mature word in
// the fixture store and returns its Study progress.
func fixtureOtherLearnerProductionProgress(t *testing.T, store *fixtures.Store, now time.Time) domain.StudyProgress {
	t.Helper()
	content := fixtureProductionMaterial()
	content.TargetWord = "Buch"
	content.Sentence = "Hier steht das Buch."
	content.SentenceTranslation = "Here stands the book."
	content.SentenceTranslationTargets = []string{"book"}
	id := store.SeedMatureStudyWord(productionUnknownOtherOwner, domain.WordItem("de", "buch", "NOUN", ""), content, now)
	progress, err := store.ListStudyProgress(t.Context(), productionUnknownOtherOwner, "de")
	require.NoError(t, err)
	for _, row := range progress {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("another learner's seeded progress %s is not listed", id)
	return domain.StudyProgress{}
}

// assertNothingRecordedForProductionCard checks that no Production progress,
// Discard, Study report or review log was written for the owner.
func assertNothingRecordedForProductionCard(t *testing.T, store *fixtures.Store, owner string) {
	t.Helper()
	production, err := store.ListStudyProduction(t.Context(), owner, "de")
	require.NoError(t, err)
	assert.Empty(t, production, "an unknown Production card writes no Production progress")
	discards, err := store.ListStudyDiscards(t.Context(), owner, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "an unknown Production card writes no Discard")
	for _, kind := range []domain.StudyReportKind{domain.StudyReportWrongWord, domain.StudyReportUnsuitableContext} {
		reports, err := store.ListOpenStudyReports(t.Context(), owner, "de", kind)
		require.NoError(t, err)
		assert.Empty(t, reports, "an unknown Production card writes no %s report", kind)
	}
	progress, err := store.ListStudyProgress(t.Context(), owner, "de")
	require.NoError(t, err)
	for _, row := range progress {
		logs, err := store.ListStudyReviewLog(t.Context(), owner, row.ID)
		require.NoError(t, err)
		assert.Empty(t, logs, "an unknown Production card writes no recognition review log")
	}
	for _, row := range production {
		logs, err := store.ListStudyProductionReviewLog(t.Context(), owner, row.ID)
		require.NoError(t, err)
		assert.Empty(t, logs, "an unknown Production card writes no Production review log")
	}
}

// productionDiscardCallStore counts DiscardStudyItem calls over the fixture
// store.
type productionDiscardCallStore struct {
	StudyStore
	discardCalls int
}

func (s *productionDiscardCallStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	s.discardCalls++
	return s.StudyStore.DiscardStudyItem(ctx, owner, record)
}

// TestStudyProductionDiscardOfAWordInAnotherLanguageIsNotFound proves a
// Production Discard form naming the learner's own word in another Study
// language is a 404 and never reaches DiscardStudyItem, which would discard
// that language's word.
func TestStudyProductionDiscardOfAWordInAnotherLanguageIsNotFound(t *testing.T) {
	t.Parallel()
	var wrapper *productionDiscardCallStore
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		wrapper = &productionDiscardCallStore{StudyStore: base}
		services.Store.Study = wrapper
	})
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "it", 1, clock.Now())
	italian, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	require.Len(t, italian, 1)
	card := italian[0]

	response := readingTestRequest(t, h, "/study/discards", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "production_reps": {"0"},
		"material": {card.MaterialID}, "source": {"production"},
		"plan_kind": {string(domain.StudyDayPlanFirstProduction)},
	}, cookies)
	require.Equal(t, http.StatusNotFound, response.Code)
	assert.Zero(t, wrapper.discardCalls, "an unknown card never calls the discard write")
	for _, language := range []string{"de", "it"} {
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, language)
		require.NoError(t, err)
		assert.Empty(t, discards, "the refused form writes no %s Discard", language)
	}
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	require.Len(t, progress, 1, "the other language's word stays in study")
	assert.False(t, progress[0].Held)
}

// signedUnknownProductionReportForm builds a validly signed Production report
// form naming the given progress and material.
func signedUnknownProductionReportForm(t *testing.T, h http.Handler, csrf, progressID, materialID string) url.Values {
	t.Helper()
	handler, ok := h.(*Handler)
	require.True(t, ok)
	view := studyPageView{
		Language: "de",
		Production: &studyProductionCardView{
			ProgressID: progressID, MaterialID: materialID, StudyReps: 1, Reps: 0,
			ContextKind: string(domain.ReviewContextIntroducing),
			PlanKind:    string(domain.StudyDayPlanFirstProduction),
		},
	}
	sentence := domain.StudyProductionSentence{
		ContextKind:     domain.ReviewContextIntroducing,
		BookID:          fixtures.BookID,
		CorpusID:        "fixture-corpus",
		SentenceOrdinal: 1,
		TokenOrdinal:    1,
	}
	token, err := handler.signStudyProductionReportCue(fixtures.OwnerID, view, sentence)
	require.NoError(t, err)
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "source": {"production"},
		"progress": {progressID}, "reps": {"1"}, "production_reps": {"0"},
		"material": {materialID}, "context_kind": {"introducing"},
		"plan_kind": {string(domain.StudyDayPlanFirstProduction)},
		"cue_token": {token}, "kind": {"wrong_word"}, "note": {},
	}
}

// TestStudyProductionUnknownCardIsNotFound proves every Production card action
// answers 404 for a card that does not exist or belongs to another learner,
// writing no Production progress, Discard, report or review log.
func TestStudyProductionUnknownCardIsNotFound(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		other bool
	}{
		{name: "an ID that does not exist"},
		{name: "another learner's ID", other: true},
	}

	t.Run("grade", func(t *testing.T) {
		t.Parallel()
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
					fixtureProductionWordSetup(t, services)
				})
				progressID, material := productionUnknownMissingID, "missing-material"
				if tc.other {
					other := fixtureOtherLearnerProductionProgress(t, store, clock.Now())
					progressID, material = other.ID, other.MaterialID
				}
				response := readingTestRequest(t, h, "/study/production/grades", url.Values{
					"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID},
					"reps": {"0"}, "material": {material}, "grade": {"got-it"},
					"context_kind": {"introducing"},
				}, cookies)
				require.Equal(t, http.StatusNotFound, response.Code)
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner)
				}
			})
		}
	})

	t.Run("discard", func(t *testing.T) {
		t.Parallel()
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
					fixtureProductionWordSetup(t, services)
				})
				progressID, material := productionUnknownMissingID, "missing-material"
				if tc.other {
					other := fixtureOtherLearnerProductionProgress(t, store, clock.Now())
					progressID, material = other.ID, other.MaterialID
				}
				response := readingTestRequest(t, h, "/study/discards", url.Values{
					"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID},
					"reps": {"1"}, "material": {material}, "source": {"production"},
					"plan_kind": {string(domain.StudyDayPlanReview)},
				}, cookies)
				require.Equal(t, http.StatusNotFound, response.Code)
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner)
				}
			})
		}
	})

	t.Run("report", func(t *testing.T) {
		t.Parallel()
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
					fixtureProductionWordSetup(t, services)
				})
				progressID, material := productionUnknownMissingID, "missing-material"
				if tc.other {
					other := fixtureOtherLearnerProductionProgress(t, store, clock.Now())
					progressID, material = other.ID, other.MaterialID
				}
				form := signedUnknownProductionReportForm(t, h, csrf, progressID, material)
				response := readingTestRequest(t, h, "/study/reports", form, cookies)
				require.Equal(t, http.StatusNotFound, response.Code)
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner)
				}
			})
		}
	})
}

// TestStudyProductionReportUnknownCardIsNotFoundBeforeAConflict proves a
// validly signed Production report form for a card whose progress is gone is a
// 404 even when another open report on its material conflicts, and writes
// nothing.
func TestStudyProductionReportUnknownCardIsNotFoundBeforeAConflict(t *testing.T) {
	t.Parallel()
	for _, kind := range []domain.StudyReportKind{domain.StudyReportWrongWord, domain.StudyReportUnsuitableContext} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			var wrapper *productionReportStore
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base := fixtureProductionWordSetup(t, services)
				wrapper = &productionReportStore{Store: base}
				services.Store.Study = wrapper
			})
			card, _, entry, first := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
			first.Set("kind", string(kind))
			first.Set("note", "")
			opened := readingTestRequest(t, h, "/study/reports", first, cookies)
			require.Equal(t, http.StatusSeeOther, opened.Code)
			assert.NotEqual(t, "/de/study", opened.Header().Get("Location"), "the first report opens")
			reportsBefore, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			require.Len(t, reportsBefore, 1)
			progressBefore, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			planBefore, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
			require.NoError(t, err)

			// A validly signed form for the card with another sentence cue on
			// the same material conflicts with the open report. The card's
			// progress is gone, so the unknown card must be a 404.
			handler, ok := h.(*Handler)
			require.True(t, ok)
			conflictView := studyPageView{
				Language: "de", StudyDay: domain.StudyDay(clock.Now()),
				Production: &studyProductionCardView{
					ProgressID: card.ID, MaterialID: card.MaterialID, StudyReps: card.Memory.Reps,
					Reps: 0, ContextKind: string(domain.ReviewContextIntroducing),
					PlanKind: string(entry.Kind),
				},
			}
			conflictSentence := productionMaterialSentence()
			conflictSentence.BookID, conflictSentence.CorpusID = fixtures.BookID, "fixture-corpus"
			conflictSentence.SentenceOrdinal, conflictSentence.TokenOrdinal = 7, 1
			conflictToken, err := handler.signStudyProductionReportCue(fixtures.OwnerID, conflictView, conflictSentence)
			require.NoError(t, err)
			conflict := url.Values{
				"csrf_token": {csrf}, "language": {"de"}, "study_day": {domain.StudyDay(clock.Now())},
				"progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)},
				"material": {card.MaterialID}, "context_kind": {"introducing"},
				"plan_kind": {string(entry.Kind)}, "production_reps": {"0"}, "source": {"production"},
				"cue_token": {conflictToken}, "kind": {string(kind)}, "note": {""},
			}
			wrapper.hideProgress = true
			response := readingTestRequest(t, h, "/study/reports", conflict, cookies)
			require.Equal(t, http.StatusNotFound, response.Code)
			reportsAfter, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			assert.Equal(t, reportsBefore, reportsAfter, "the refused conflict writes no report")
			progressAfter, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Equal(t, progressBefore, progressAfter, "the refused conflict writes no progress")
			planAfter, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
			require.NoError(t, err)
			assert.Equal(t, planBefore, planAfter, "the refused conflict changes no plan")
			discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, discards)
		})
	}
}

// TestStudyProductionUnknownCardDiscardIsNotFound proves an unknown Production
// Discard is a 404 without calling the store, even when a standing Discard
// names the same material, and writes nothing.
func TestStudyProductionUnknownCardDiscardIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	entry, card := fixtureActiveNewWord(t, store, clock)
	discardResponse := readingTestRequest(t, h, "/study/discards", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {"0"}, "material": {card.MaterialID}, "plan_kind": {string(entry.Kind)},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, discardResponse.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	require.Equal(t, card.MaterialID, discards[0].MaterialID)

	repeat := readingTestRequest(t, h, "/study/discards", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {productionUnknownMissingID},
		"reps": {"1"}, "material": {card.MaterialID}, "source": {"production"},
		"plan_kind": {string(domain.StudyDayPlanReview)},
	}, cookies)
	require.Equal(t, http.StatusNotFound, repeat.Code)
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1, "the unknown card writes no Discard")
}
