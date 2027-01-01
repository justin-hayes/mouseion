package webapp

import (
	"net/http"
	"net/url"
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
func assertNothingRecordedForProductionCard(t *testing.T, store *fixtures.Store, owner, progressID string) {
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
	logs, err := store.ListStudyReviewLog(t.Context(), owner, progressID)
	require.NoError(t, err)
	assert.Empty(t, logs, "an unknown Production card writes no review log")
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
			PlanID:      "missing-plan", PlanItemID: "missing-entry",
			PlanKind: string(domain.StudyDayPlanFirstProduction),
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
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID, progressID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner, progressID)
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
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID, progressID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner, progressID)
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
				assertNothingRecordedForProductionCard(t, store, fixtures.OwnerID, progressID)
				if tc.other {
					assertNothingRecordedForProductionCard(t, store, productionUnknownOtherOwner, progressID)
				}
			})
		}
	})
}
