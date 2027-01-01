package webapp

import (
	stdcontext "context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionReportFormFromPage reads the rendered Production report form's
// hidden fields, as the browser would submit them, with Wrong word selected.
func productionReportFormFromPage(t *testing.T, page string) url.Values {
	t.Helper()
	forms := regexp.MustCompile(`(?s)<form[^>]*action="/study/reports"[^>]*>(.*?)</form>`).FindAllStringSubmatch(page, -1)
	require.NotEmpty(t, forms, "the Production card renders its report form")
	inputs := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"\s*/?>`)
	form := url.Values{}
	for _, input := range inputs.FindAllStringSubmatch(forms[0][1], -1) {
		form.Set(input[1], html.UnescapeString(input[2]))
	}
	form.Set("kind", "wrong_word")
	form.Set("note", "")
	return form
}

// fixtureProductionReportPage serves Today, returning the rendered report form
// and the Production card's Study progress and plan entry.
func fixtureProductionReportPage(t *testing.T, h http.Handler, cookies []*http.Cookie, store *fixtures.Store, now func() time.Time) (domain.StudyProgress, domain.StudyDayPlan, domain.StudyDayPlanItem, url.Values) {
	t.Helper()
	page := getAs(t, h, "/de/study", cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionReportFormFromPage(t, page)
	card, entry := fixtureProductionDiscardCard(t, h, cookies, store, now)
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now()))
	require.NoError(t, err)
	return card, plan, entry, form
}

// productionReportStore wraps the fixture store with switches that fail, hide
// or change reads the Production report handler makes, so its error, repeat
// and stale-entry branches are tested. It records the report-read calls in
// order, so a test can pin that the repeat lookup runs before the progress
// read.
type productionReportStore struct {
	*fixtures.Store
	calls           []string
	hideProgress    bool
	otherWordEntry  bool
	failProgress    error
	failMaterial    error
	failListReports error
	failPlan        error
}

func (s *productionReportStore) ListStudyProgress(ctx stdcontext.Context, owner, language string) ([]domain.StudyProgress, error) {
	s.calls = append(s.calls, "progress")
	if s.failProgress != nil {
		return nil, s.failProgress
	}
	if s.hideProgress {
		return nil, nil
	}
	return s.Store.ListStudyProgress(ctx, owner, language)
}

func (s *productionReportStore) GetStudyMaterial(ctx stdcontext.Context, owner, id string) (domain.StudyMaterial, error) {
	s.calls = append(s.calls, "material")
	if s.failMaterial != nil {
		return domain.StudyMaterial{}, s.failMaterial
	}
	return s.Store.GetStudyMaterial(ctx, owner, id)
}

func (s *productionReportStore) ListOpenStudyReports(ctx stdcontext.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error) {
	s.calls = append(s.calls, "open-reports")
	if s.failListReports != nil {
		return nil, s.failListReports
	}
	return s.Store.ListOpenStudyReports(ctx, owner, language, kind)
}

func (s *productionReportStore) GetOpenStudyReportOfMaterial(ctx stdcontext.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	s.calls = append(s.calls, "open-report-of-material")
	return s.Store.GetOpenStudyReportOfMaterial(ctx, owner, materialID, kind)
}

func (s *productionReportStore) EnsureStudyDayPlan(ctx stdcontext.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	if s.failPlan != nil {
		return domain.StudyDayPlan{}, s.failPlan
	}
	plan, err := s.Store.EnsureStudyDayPlan(ctx, owner, language, now)
	if err == nil && s.otherWordEntry {
		for i := range plan.Items {
			if plan.Items[i].Kind == domain.StudyDayPlanFirstProduction || plan.Items[i].Kind == domain.StudyDayPlanProductionReview {
				plan.Items[i].Item = domain.WordItem("de", "buch", "NOUN", "")
			}
		}
	}
	return plan, err
}

// productionTestProductionProgress builds a Production memory after one grade
// at now, for a fixture Production grade.
func productionTestProductionProgress(now time.Time, reps int64) domain.StudyMemory {
	return domain.StudyMemory{
		State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now), Stability: 5,
		Difficulty: 5, ScheduledDays: 30, Reps: reps, LastReview: now,
	}
}

// TestStudyProductionReportCreatesReportsFromTheProductionCard covers both
// report kinds from a Production card showing the word's Study material, with
// the form the card rendered.
func TestStudyProductionReportCreatesReportsFromTheProductionCard(t *testing.T) {
	t.Parallel()

	t.Run("Wrong word holds the word and removes its Production entry as held", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, plan, entry, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		assert.Equal(t, "production", form.Get("source"))
		assert.Equal(t, card.ID, form.Get("progress"))
		assert.Equal(t, strconv.FormatInt(card.Memory.Reps, 10), form.Get("reps"))
		assert.Equal(t, domain.StudyDay(clock.Now()), form.Get("study_day"))
		assert.NotEmpty(t, form.Get("cue_token"))

		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		require.Len(t, reports, 1)
		assert.Equal(t, card.ID, reports[0].ProgressID)
		assert.Equal(t, card.MaterialID, reports[0].MaterialID)
		assert.Equal(t, "Hier steht das Haus.", reports[0].Sentence)
		held, err := store.GetStudyProgress(t.Context(), fixtures.OwnerID, card.ID)
		require.NoError(t, err)
		assert.True(t, held.Held, "the word is held")
		assert.Equal(t, card.Memory.Reps, held.Memory.Reps, "the report grades nothing")
		stored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.NoError(t, err)
		removed := planEntryByIDFixture(t, stored, entry.ID)
		assert.Equal(t, domain.StudyDayPlanRemovedHeld, removed.RemovedReason)
		assert.True(t, removed.CompletedAt.IsZero(), "a report fakes no grade")
		assert.Equal(t, plan.ID, stored.ID)

		// The Reported words list names the held word.
		assert.Contains(t, getAs(t, h, "/de/study/reports", cookies).Body.String(), "Haus")

		// A double tap returns the same report and writes nothing more.
		again := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, again.Code)
		assert.Equal(t, "/study?finished=today&language=de", again.Header().Get("Location"))
		reports, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Len(t, reports, 1)
	})

	t.Run("Unsuitable context re-introduces the word and offers Undo", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, entry, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		form.Set("kind", "unsuitable_context")
		form.Set("note", "wrong sense")

		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		assert.True(t, strings.HasPrefix(location, "/de/study?reported="), location)
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
		require.NoError(t, err)
		require.Len(t, reports, 1)
		assert.Equal(t, "wrong sense", reports[0].Note)
		assert.Equal(t, card.MaterialID, reports[0].MaterialID)
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		assert.True(t, progress[0].Reintroducing, "the material is replaced")
		assert.False(t, progress[0].Held)
		assert.Equal(t, card.Memory.Reps, progress[0].Memory.Reps, "the report grades nothing")
		stored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.NoError(t, err)
		assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, planEntryByIDFixture(t, stored, entry.ID).RemovedReason)

		// A double tap returns the same report and Undo offer; an open report on
		// the same material with a different cue is a conflict that changes
		// nothing.
		again := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, again.Code)
		assert.Equal(t, location, again.Header().Get("Location"), "an exact repeat returns the same Undo offer")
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
			"cue_token": {conflictToken}, "kind": {"unsuitable_context"}, "note": {""},
		}
		conflictResponse := readingTestRequest(t, h, "/study/reports", conflict, cookies)
		require.Equal(t, http.StatusSeeOther, conflictResponse.Code)
		assert.Equal(t, "/de/study", conflictResponse.Header().Get("Location"), "a different cue is a conflict, not a repeat")
		reports, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
		require.NoError(t, err)
		require.Len(t, reports, 1, "the conflict wrote no report")

		// The reported card is shown once more with Undo; Undo restores the word.
		shown := getAs(t, h, location, cookies).Body.String()
		assert.Contains(t, shown, `id="study-reported"`)
		assert.Contains(t, shown, `id="study-reported-undo"`)
		undo := readingTestRequest(t, h, "/study/reports/"+reports[0].ID+"/undo", url.Values{
			"csrf_token": {csrf}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, undo.Code)
		assert.Equal(t, "/de/study?answer=1", undo.Header().Get("Location"))
		ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, reports[0].ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
		restored, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, restored, 1)
		assert.False(t, restored[0].Reintroducing)
	})

	t.Run("Unsuitable context on a used Review context retires it", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, _, _ := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		// A used Review context of the same word, with a Production card showing
		// it: use the context, then serve the Production card again.
		context := fixtureUsedProductionReviewContext(t, store, card, clock.Now())
		form := productionReviewContextReportForm(t, h, cookies, store, clock.Now, context)
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study?reported="), response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
		require.NoError(t, err)
		require.Len(t, reports, 1)
		assert.Equal(t, card.MaterialID, reports[0].MaterialID, "the report still names the word's material")
		require.NotEmpty(t, context.ID)
		contexts, err := store.ListStudyReviewContexts(t.Context(), fixtures.OwnerID, "de", "")
		require.NoError(t, err)
		require.Len(t, contexts, 1)
		assert.True(t, contexts[0].Retired, "the Review context is retired")
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		assert.Equal(t, card.MaterialID, progress[0].MaterialID, "the material is unaffected")
		assert.False(t, progress[0].Reintroducing)
	})
}

// fixtureUsedProductionReviewContext stores a used Review context on the
// fixture word and marks it used by a graded review.
func fixtureUsedProductionReviewContext(t *testing.T, store *fixtures.Store, card domain.StudyProgress, now time.Time) domain.ReviewContext {
	t.Helper()
	store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
		SourceDocumentID: "fixture-unit", StartOffset: 500, EndOffset: 504,
		SentenceOrdinal: 7, TokenOrdinal: 1, Surface: "Haus", RawLemma: "haus",
		CanonicalLemma: "haus", UPOS: "NOUN", SentenceText: "Ein Haus steht am Fluss.",
	})
	require.NoError(t, store.RecordStudyReviewContext(t.Context(), fixtures.OwnerID, domain.ReviewContextRecord{
		ProgressID: card.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 7, TokenOrdinal: 1, Sentence: "Ein Haus steht am Fluss.", TargetWord: "Haus",
		Gloss: "a house", SentenceTranslation: "A house stands by the river.", SentenceTranslationTargets: []string{"house"},
		Form: domain.StudyContextForm{Surface: "Haus"}, RankingStep: 3,
	}))
	contexts, err := store.ListStudyReviewContexts(t.Context(), fixtures.OwnerID, "de", card.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	context := contexts[0]
	after := card.Memory
	after.Reps++
	after.LastReview = now
	require.NoError(t, store.RecordStudyGrade(t.Context(), fixtures.OwnerID, domain.StudyGradeRecord{
		ProgressID: card.ID, ExpectedReps: card.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now, StudyDay: domain.StudyDay(now), After: after,
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
	}))
	return context
}

// productionReviewContextReportForm serves Today's Production card showing the
// used Review context and reads its report form.
func productionReviewContextReportForm(t *testing.T, h http.Handler, cookies []*http.Cookie, store *fixtures.Store, now func() time.Time, context domain.ReviewContext) url.Values {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	// Use the material as a Production sentence so the unused-for-production
	// Review context is the least recent sentence and gets served.
	require.NoError(t, store.RecordStudyProductionGrade(t.Context(), fixtures.OwnerID, domain.StudyProductionGradeRecord{
		ProgressID: progress[0].ID, ExpectedReps: 0, MaterialID: progress[0].MaterialID,
		Grade: domain.StudyGradeAgain, ReviewedAt: now(), StudyDay: domain.StudyDay(now()),
		After: productionTestProductionProgress(now(), 1),
	}))
	page := getAs(t, h, "/de/study", cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionReportFormFromPage(t, page)
	require.Equal(t, "review-context", form.Get("context_kind"))
	require.Equal(t, context.ID, form.Get("context_id"))
	form.Set("kind", "unsuitable_context")
	return form
}

// planEntryByIDFixture finds a plan entry by ID.
func planEntryByIDFixture(t *testing.T, plan domain.StudyDayPlan, id string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("plan has no entry %s", id)
	return domain.StudyDayPlanItem{}
}

// TestStudyProductionReportRefusesInvalidTamperedAndStaleForms proves the
// route refuses malformed fields, a missing or tampered cue token and fields
// that disagree with the token as a bad request, and stale state with a
// redirect that writes nothing.
func TestStudyProductionReportRefusesInvalidTamperedAndStaleForms(t *testing.T) {
	t.Parallel()

	t.Run("malformed, tampered and mismatched forms are bad requests and write nothing", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, _, base := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		cases := map[string]struct {
			mutate func(url.Values)
			want   int
		}{
			"unknown source":           {func(f url.Values) { f.Set("source", "elsewhere") }, http.StatusBadRequest},
			"missing token":            {func(f url.Values) { f.Del("cue_token") }, http.StatusBadRequest},
			"tampered token":           {func(f url.Values) { f.Set("cue_token", tamperedSignature(t, f.Get("cue_token"))) }, http.StatusBadRequest},
			"malformed token":          {func(f url.Values) { f.Set("cue_token", "not-a-token") }, http.StatusBadRequest},
			"mismatched study day":     {func(f url.Values) { f.Set("study_day", "2026-11-24") }, http.StatusBadRequest},
			"missing study day":        {func(f url.Values) { f.Del("study_day") }, http.StatusBadRequest},
			"mismatched reps":          {func(f url.Values) { f.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10)) }, http.StatusBadRequest},
			"mismatched material":      {func(f url.Values) { f.Set("material", "00000000-0000-4000-8000-000000000001") }, http.StatusBadRequest},
			"mismatched context kind":  {func(f url.Values) { f.Set("context_kind", "review-context"); f.Set("context_id", "context-other") }, http.StatusBadRequest},
			"empty material":           {func(f url.Values) { f.Set("material", "") }, http.StatusBadRequest},
			"zero reps":                {func(f url.Values) { f.Set("reps", "0") }, http.StatusBadRequest},
			"negative production reps": {func(f url.Values) { f.Set("production_reps", "-1") }, http.StatusBadRequest},
			"non-production plan kind": {func(f url.Values) { f.Set("plan_kind", "review") }, http.StatusBadRequest},
			"unknown kind":             {func(f url.Values) { f.Set("kind", "elsewhere") }, http.StatusBadRequest},
			"note too long":            {func(f url.Values) { f.Set("note", strings.Repeat("x", domain.StudyReportNoteMax+1)) }, http.StatusBadRequest},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				form := url.Values{}
				for key, values := range base {
					form[key] = append([]string(nil), values...)
				}
				tc.mutate(form)
				response := readingTestRequest(t, h, "/study/reports", form, cookies)
				assert.Equal(t, tc.want, response.Code)
			})
		}
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports, "no refused form writes a report")
		other, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
		require.NoError(t, err)
		assert.Empty(t, other)
	})

	t.Run("an ineligible word redirects without writing", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		store.WithStudyFrequencies(func(string) domain.StudyFrequencyTable {
			return domain.StudyFrequencyTable{"haus": 5.0}
		})
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})

	for _, tc := range []struct {
		name  string
		grade domain.StudyGrade
	}{
		{name: "a stale Production Again makes the rendered form stale", grade: domain.StudyGradeAgain},
		{name: "a completed plan entry makes the rendered form stale", grade: domain.StudyGradeGotIt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				fixtureProductionWordSetup(t, services)
			})
			card, plan, entry, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
			require.NoError(t, store.RecordStudyProductionGrade(t.Context(), fixtures.OwnerID, domain.StudyProductionGradeRecord{
				ProgressID: card.ID, ExpectedReps: 0, MaterialID: card.MaterialID, Grade: tc.grade,
				ReviewedAt: clock.Now(), StudyDay: domain.StudyDay(clock.Now()), After: productionTestProductionProgress(clock.Now(), 1),
				PlanID: plan.ID, PlanItemID: entry.ID, PlanItemKind: entry.Kind,
			}))
			response := readingTestRequest(t, h, "/study/reports", form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
			reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, reports)
		})
	}

	t.Run("an intervening Discard removes the plan entry and makes the form stale", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, entry, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		discard := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, card, entry), cookies)
		require.Equal(t, http.StatusSeeOther, discard.Code)
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})

	t.Run("a validly signed form naming another cue changes nothing", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, entry, _ := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		handler, ok := h.(*Handler)
		require.True(t, ok)
		view := studyPageView{
			Language: "de", StudyDay: domain.StudyDay(clock.Now()),
			Production: &studyProductionCardView{
				ProgressID: card.ID, MaterialID: card.MaterialID, StudyReps: card.Memory.Reps,
				Reps: 0, ContextKind: string(domain.ReviewContextReview), ContextID: "context-other",
				PlanKind: string(entry.Kind),
			},
		}
		sentence := domain.StudyProductionSentence{
			ContextKind: domain.ReviewContextReview, ReviewContextID: "context-other",
			BookID: fixtures.BookID, CorpusID: "fixture-corpus", SentenceOrdinal: 1, TokenOrdinal: 1,
		}
		token, err := handler.signStudyProductionReportCue(fixtures.OwnerID, view, sentence)
		require.NoError(t, err)
		form := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "study_day": {domain.StudyDay(clock.Now())},
			"progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)},
			"material": {card.MaterialID}, "context_kind": {"review-context"}, "context_id": {"context-other"},
			"plan_kind": {string(entry.Kind)}, "production_reps": {"0"}, "source": {"production"},
			"cue_token": {token}, "kind": {"unsuitable_context"}, "note": {""},
		}
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})
}

// TestStudyProductionReportRefusesUnknownStaleAndWrongPlanForms covers the
// Production report cases of a missing progress, changed Study reps, a
// different material or plan kind, and a plan made by the report: each acts
// as described and a refused form writes nothing.
func TestStudyProductionReportRefusesUnknownStaleAndWrongPlanForms(t *testing.T) {
	t.Parallel()

	signedForm := func(t *testing.T, h http.Handler, base url.Values, card domain.StudyProgress, mutate func(*studyProductionCardView, url.Values)) url.Values {
		t.Helper()
		handler, ok := h.(*Handler)
		require.True(t, ok)
		form := url.Values{}
		for key, values := range base {
			form[key] = append([]string(nil), values...)
		}
		view := studyProductionCardView{
			ProgressID: card.ID, MaterialID: card.MaterialID, StudyReps: card.Memory.Reps,
			Reps: 0, ContextKind: string(domain.ReviewContextIntroducing),
			PlanKind: form.Get("plan_kind"),
		}
		if mutate != nil {
			mutate(&view, form)
		}
		sentence := domain.StudyProductionSentence{
			ContextKind: domain.ReviewContextIntroducing,
			BookID:      fixtures.BookID, CorpusID: "fixture-corpus", SentenceOrdinal: 1, TokenOrdinal: 1,
		}
		token, err := handler.signStudyProductionReportCue(fixtures.OwnerID, studyPageView{
			Language: "de", StudyDay: form.Get("study_day"), Production: &view,
		}, sentence)
		require.NoError(t, err)
		form.Set("cue_token", token)
		return form
	}

	t.Run("changed Study reps redirect without writing", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		after := card.Memory
		after.Reps++
		after.LastReview = clock.Now()
		require.NoError(t, store.RecordStudyGrade(t.Context(), fixtures.OwnerID, domain.StudyGradeRecord{
			ProgressID: card.ID, ExpectedReps: card.Memory.Reps, Grade: domain.StudyGradeGotIt,
			ReviewedAt: clock.Now(), StudyDay: domain.StudyDay(clock.Now()), After: after,
			MaterialID: card.MaterialID,
		}))
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})

	for name, tc := range map[string]struct {
		mutate func(*studyProductionCardView, url.Values)
		want   int
	}{
		"an unknown progress is not found without writing": {
			mutate: func(view *studyProductionCardView, form url.Values) {
				view.ProgressID = "missing-progress"
				form.Set("progress", "missing-progress")
			},
			want: http.StatusNotFound,
		},
		"a different material redirects without writing": {
			mutate: func(view *studyProductionCardView, form url.Values) {
				view.MaterialID = "other-material"
				form.Set("material", "other-material")
			},
			want: http.StatusSeeOther,
		},
		"a different plan kind redirects without writing": {
			mutate: func(view *studyProductionCardView, form url.Values) {
				view.PlanKind = string(domain.StudyDayPlanProductionReview)
				form.Set("plan_kind", string(domain.StudyDayPlanProductionReview))
			},
			want: http.StatusSeeOther,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				fixtureProductionWordSetup(t, services)
			})
			card, _, _, base := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
			form := signedForm(t, h, base, card, tc.mutate)
			response := readingTestRequest(t, h, "/study/reports", form, cookies)
			assert.Equal(t, tc.want, response.Code)
			if tc.want == http.StatusSeeOther {
				assert.Equal(t, "/de/study", response.Header().Get("Location"))
			}
			reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, reports)
		})
	}

	t.Run("no plan made yet makes the plan and saves the report", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		card := progress[0]
		_, err = store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.ErrorIs(t, err, domain.ErrNotFound, "no plan is made yet")
		base := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "source": {"production"},
			"study_day": {domain.StudyDay(clock.Now())}, "progress": {card.ID},
			"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "production_reps": {"0"},
			"material": {card.MaterialID}, "context_kind": {"introducing"},
			"plan_kind": {string(domain.StudyDayPlanFirstProduction)},
			"kind":      {"wrong_word"}, "note": {""},
		}
		form := signedForm(t, h, base, card, nil)
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		require.Len(t, reports, 1, "the report is saved against the plan it made")
		plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.NoError(t, err, "the report made the day's plan")
		removed := planEntryByIDFixture(t, plan, plan.Items[0].ID)
		assert.Equal(t, domain.StudyDayPlanRemovedHeld, removed.RemovedReason)
	})

	t.Run("a plan entry for another word redirects without writing", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionReportStore
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionReportStore{Store: base}
			services.Store.Study = wrapper
			services.Study = nil
		})
		_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		wrapper.otherWordEntry = true
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})
}

// TestStudyProductionReportReportsStoreFailures proves each new store read
// failure on the Production report path answers a server error, and a missing
// material matches no open report and redirects without writing.
func TestStudyProductionReportReportsStoreFailures(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")
	for name, apply := range map[string]func(*productionReportStore){
		"progress read":    func(s *productionReportStore) { s.failProgress = failure },
		"material read":    func(s *productionReportStore) { s.failMaterial = failure },
		"open report read": func(s *productionReportStore) { s.failListReports = failure },
		"plan make":        func(s *productionReportStore) { s.failPlan = failure },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var wrapper *productionReportStore
			h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base := fixtureProductionWordSetup(t, services)
				wrapper = &productionReportStore{Store: base}
				services.Store.Study = wrapper
				services.Study = nil
			})
			_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
			apply(wrapper)
			response := readingTestRequest(t, h, "/study/reports", form, cookies)
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, reports)
		})
	}

	t.Run("a missing material redirects without writing", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionReportStore
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionReportStore{Store: base}
			services.Store.Study = wrapper
			services.Study = nil
		})
		_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		wrapper.failMaterial = domain.ErrNotFound
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})
}

// TestStudyProductionReportRecognisesARepeatWhenProgressIsGone proves the
// repeat lookup still runs before the progress read for both report kinds, and
// a repeat is answered as that report even when the progress row is gone.
func TestStudyProductionReportRecognisesARepeatWhenProgressIsGone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		kind        domain.StudyReportKind
		firstLookup string
	}{
		{name: "Wrong word", kind: domain.StudyReportWrongWord, firstLookup: "material"},
		{name: "Unsuitable context", kind: domain.StudyReportUnsuitableContext, firstLookup: "open-report-of-material"},
	} {
		t.Run(tc.name+" recognises the repeat after looking for it", func(t *testing.T) {
			t.Parallel()
			var wrapper *productionReportStore
			h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base := fixtureProductionWordSetup(t, services)
				wrapper = &productionReportStore{Store: base}
				services.Store.Study = wrapper
				services.Study = nil
			})
			_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
			form.Set("kind", string(tc.kind))
			form.Set("note", "")
			first := readingTestRequest(t, h, "/study/reports", form, cookies)
			require.Equal(t, http.StatusSeeOther, first.Code)
			assert.NotEqual(t, "/de/study", first.Header().Get("Location"), "the first report issues its offer")
			wrapper.hideProgress = true
			wrapper.calls = nil
			again := readingTestRequest(t, h, "/study/reports", form, cookies)
			require.Equal(t, http.StatusSeeOther, again.Code)
			assert.Equal(t, first.Header().Get("Location"), again.Header().Get("Location"), "the repeat is answered as the report")
			require.NotEmpty(t, wrapper.calls)
			assert.Equal(t, tc.firstLookup, wrapper.calls[0], "the repeat lookup runs before the progress read")
			reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", tc.kind)
			require.NoError(t, err)
			assert.Len(t, reports, 1)
		})
	}
}

// TestStudyProductionReportAnswersARepeatBeforeAdmission proves a repeat is
// answered as its report even when admission's progress read would fail.
func TestStudyProductionReportAnswersARepeatBeforeAdmission(t *testing.T) {
	t.Parallel()
	t.Run("Wrong word", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionReportStore
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionReportStore{Store: base}
			services.Store.Study = wrapper
			services.Study = nil
		})
		_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		first := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, first.Code)

		wrapper.failProgress = errors.New("database down")
		again := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, again.Code)
		assert.Equal(t, first.Header().Get("Location"), again.Header().Get("Location"), "the repeat is answered before admission")
	})
	t.Run("Unsuitable context", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionReportStore
		h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionReportStore{Store: base}
			services.Store.Study = wrapper
			services.Study = nil
		})
		_, _, _, form := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
		form.Set("kind", string(domain.StudyReportUnsuitableContext))
		form.Set("note", "")
		first := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, first.Code)

		wrapper.failProgress = errors.New("database down")
		again := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, again.Code)
		assert.Equal(t, first.Header().Get("Location"), again.Header().Get("Location"), "the repeat is answered before admission")
	})
}

// TestStudyProductionReportCueTokenRoundTripsAndRejectsTampering checks the
// signed cue token binds the card's state and sentence and refuses tampering.
func TestStudyProductionReportCueTokenRoundTripsAndRejectsTampering(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	progress := productionCardWord()
	progress.MaterialID = "material-1"
	progress.Memory.Reps = 6
	sentence := productionMaterialSentence()
	sentence.BookID, sentence.CorpusID, sentence.SentenceOrdinal, sentence.TokenOrdinal = "book-1", "corpus-1", 4, 2
	view := productionCardView(progress, sentence, true)
	view.StudyDay = "2026-11-25"
	view.Production.PlanKind = string(domain.StudyDayPlanFirstProduction)
	token, err := h.signStudyProductionReportCue("owner-1", view, sentence)
	require.NoError(t, err)
	cue, ok := h.verifyStudyProductionReportCueToken(token)
	require.True(t, ok)
	assert.Equal(t, "owner-1", cue.Owner)
	assert.Equal(t, "de", cue.Language)
	assert.Equal(t, progress.ID, cue.ProgressID)
	assert.EqualValues(t, 6, cue.StudyReps)
	assert.EqualValues(t, 2, cue.ProductionReps)
	assert.Equal(t, "material-1", cue.MaterialID)
	assert.Equal(t, sentence.BookID, cue.BookID)
	assert.Equal(t, sentence.CorpusID, cue.CorpusID)
	assert.Equal(t, sentence.SentenceOrdinal, cue.SentenceOrdinal)
	assert.Equal(t, sentence.TokenOrdinal, cue.TokenOrdinal)
	assert.Equal(t, "2026-11-25", cue.StudyDayShown, "the Study day shown round-trips")

	noDayView := view
	noDayView.StudyDay = ""
	noDayToken, err := h.signStudyProductionReportCue("owner-1", noDayView, sentence)
	require.NoError(t, err)
	noDayCue, ok := h.verifyStudyProductionReportCueToken(noDayToken)
	require.True(t, ok, "a token without a Study day is valid for the same-day rules")
	assert.Empty(t, noDayCue.StudyDayShown)

	signCue := func(owner string, mutate func(*studyPageView, *domain.StudyProductionSentence)) string {
		v := productionCardView(progress, sentence, true)
		v.StudyDay = "2026-11-25"
		v.Production.PlanKind = string(domain.StudyDayPlanFirstProduction)
		sent := sentence
		if mutate != nil {
			mutate(&v, &sent)
		}
		tok, err := h.signStudyProductionReportCue(owner, v, sent)
		require.NoError(t, err)
		return tok
	}
	for name, bad := range map[string]string{
		"empty owner":              signCue("", nil),
		"empty language":           signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Language = "" }),
		"empty progress":           signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Production.ProgressID = "" }),
		"zero study reps":          signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Production.StudyReps = 0 }),
		"negative production reps": signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Production.Reps = -1 }),
		"empty material":           signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Production.MaterialID = "" }),
		"empty book":               signCue("owner-1", func(_ *studyPageView, s *domain.StudyProductionSentence) { s.BookID = "" }),
		"empty corpus":             signCue("owner-1", func(_ *studyPageView, s *domain.StudyProductionSentence) { s.CorpusID = "" }),
		"unknown context kind":     signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) { v.Production.ContextKind = "elsewhere" }),
		"recognition plan kind": signCue("owner-1", func(v *studyPageView, _ *domain.StudyProductionSentence) {
			v.Production.PlanKind = string(domain.StudyDayPlanReview)
		}),
	} {
		_, ok := h.verifyStudyProductionReportCueToken(bad)
		assert.False(t, ok, name)
	}

	for name, bad := range map[string]string{
		"empty":              "",
		"no dot":             "onlypayload",
		"extra dot":          token + ".x",
		"modified payload":   "x" + token,
		"modified signature": tamperedSignature(t, token),
		"bad base64":         "!!!.!!!",
	} {
		_, ok := h.verifyStudyProductionReportCueToken(bad)
		assert.False(t, ok, name)
	}
	other := &Handler{}
	_, ok = other.verifyStudyProductionReportCueToken(token)
	assert.False(t, ok, "a token signed with another key is refused")
}

// TestStudyProductionReportTokenWithoutStudyDayFollowsSameDayRules proves a
// validly signed token without a Study day, posted with a form without
// study_day, is accepted and follows the same-day entry rule.
func TestStudyProductionReportTokenWithoutStudyDayFollowsSameDayRules(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		fixtureProductionWordSetup(t, services)
	})
	card, _, entry, base := fixtureProductionReportPage(t, h, cookies, store, clock.Now)
	handler, ok := h.(*Handler)
	require.True(t, ok)
	sentence := domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextIntroducing,
		BookID:      fixtures.BookID, CorpusID: "fixture-corpus", SentenceOrdinal: 1, TokenOrdinal: 1,
	}
	token, err := handler.signStudyProductionReportCue(fixtures.OwnerID, studyPageView{
		Language: "de",
		Production: &studyProductionCardView{
			ProgressID: card.ID, MaterialID: card.MaterialID, StudyReps: card.Memory.Reps,
			Reps: 0, ContextKind: string(domain.ReviewContextIntroducing), PlanKind: string(entry.Kind),
		},
	}, sentence)
	require.NoError(t, err)
	base.Del("study_day")
	base.Set("cue_token", token)
	response := readingTestRequest(t, h, "/study/reports", base, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1, "the same-day report is saved")
}
