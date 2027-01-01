package webapp

import (
	"context"
	"errors"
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

// fixtureProductionMaterial is the translated sentence a fixture Production
// word carries so its first Production attempt is planned.
func fixtureProductionMaterial() domain.StudyMaterialReadyContent {
	return domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 1, TokenOrdinal: 1, Sentence: "Hier steht das Haus.", TargetWord: "Haus",
		Gloss: "a building", SentenceTranslation: "Here stands the house.",
		SentenceTranslationTargets: []string{"house"},
	}
}

// fixtureProductionWordSetup seeds a German in-band Mature word with a usable
// Production sentence and no new words planned, so Today serves its first
// Production attempt.
func fixtureProductionWordSetup(t *testing.T, services *Services) *fixtures.Store {
	t.Helper()
	store, ok := services.Store.Study.(*fixtures.Store)
	require.True(t, ok)
	store.WithStudyFrequencies(func(string) domain.StudyFrequencyTable {
		return domain.StudyFrequencyTable{"haus": 4.2, "buch": 4.2}
	})
	require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, services.Clock()))
	store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "haus", "NOUN", ""), fixtureProductionMaterial(), services.Clock())
	return store
}

// fixtureProductionDiscardCard returns the fixture Production card and its
// planned first-production entry after Today has made and served the plan.
func fixtureProductionDiscardCard(t *testing.T, h http.Handler, cookies []*http.Cookie, store *fixtures.Store, now func() time.Time) (domain.StudyProgress, domain.StudyDayPlanItem) {
	t.Helper()
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now()))
	require.NoError(t, err)
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanFirstProduction && item.Item.CanonicalLemma == "haus" {
			return progress[0], item
		}
	}
	t.Fatal("the plan holds no first-production entry for haus")
	return domain.StudyProgress{}, domain.StudyDayPlanItem{}
}

// productionDiscardForm is the form a Production card's Discard control
// submits.
func productionDiscardForm(csrf string, card domain.StudyProgress, entry domain.StudyDayPlanItem) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
		"source": {"production"}, "plan_kind": {string(entry.Kind)}, "production_reps": {"0"},
	}
}

// TestStudyProductionDiscardRecordsTheDiscardAndUndoRestoresThePlan covers the
// fixture store's Production-card Discard: the word is held, its active plan
// entries leave discarded, the next page offers Undo, a repeat writes nothing
// more, and Undo restores the entry in place.
func TestStudyProductionDiscardRecordsTheDiscardAndUndoRestoresThePlan(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		fixtureProductionWordSetup(t, services)
	})
	card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
	form := productionDiscardForm(csrf, card, entry)

	response := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))

	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, plan.Items[0].RemovedReason)
	assert.Equal(t, entry.Position, plan.Items[0].Position)
	assert.Equal(t, 0, plan.Remaining())
	held, err := store.GetStudyProgress(t.Context(), fixtures.OwnerID, card.ID)
	require.NoError(t, err)
	assert.True(t, held.Held, "the discarded word keeps its Study progress and is held")
	assert.Equal(t, card.Memory.Reps, held.Memory.Reps)

	offer := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	require.Contains(t, offer, `id="study-discarded"`)
	require.Contains(t, offer, "Discarded Haus (noun) everywhere.")

	// A repeat after the word is held redirects without a new offer.
	again := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, "/de/study", again.Header().Get("Location"), "a repeat issues no new Undo offer")
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1)

	undo := readingTestRequest(t, h, "/study/discards/"+discards[0].ID+"/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	restored, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	require.Len(t, restored.Items, 1)
	assert.True(t, restored.Items[0].Active(), "same-day Undo restores the plan entry")
	assert.Equal(t, entry.Position, restored.Items[0].Position)
	assert.Equal(t, 1, restored.Remaining())
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
}

// TestStudyProductionDiscardRefusesInvalidOrStaleForms proves the Production
// branch refuses malformed fields as a bad request, unknown source as a bad
// request, and wrong, stale or unrecognised card state with a redirect that
// writes nothing.
func TestStudyProductionDiscardRefusesInvalidOrStaleForms(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		fixtureProductionWordSetup(t, services)
	})
	card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)

	for name, tc := range map[string]struct {
		mutate func(url.Values)
		want   int
	}{
		"a malformed count is a bad request": {
			mutate: func(f url.Values) { f.Set("reps", "x") }, want: http.StatusBadRequest,
		},
		"a zero count is a bad request": {
			mutate: func(f url.Values) { f.Set("reps", "0") }, want: http.StatusBadRequest,
		},
		"a negative count is a bad request": {
			mutate: func(f url.Values) { f.Set("reps", "-1") }, want: http.StatusBadRequest,
		},
		"a missing progress is a bad request": {
			mutate: func(f url.Values) { f.Del("progress") }, want: http.StatusBadRequest,
		},
		"an empty material is a bad request": {
			mutate: func(f url.Values) { f.Set("material", "") }, want: http.StatusBadRequest,
		},
		"an unknown source is a bad request": {
			mutate: func(f url.Values) { f.Set("source", "elsewhere") }, want: http.StatusBadRequest,
		},
		"a missing plan kind redirects without writing": {
			mutate: func(f url.Values) { f.Del("plan_kind") }, want: http.StatusSeeOther,
		},
		"a non-production plan kind redirects without writing": {
			mutate: func(f url.Values) { f.Set("plan_kind", "review") }, want: http.StatusSeeOther,
		},
		"a mismatched production plan kind redirects without writing": {
			mutate: func(f url.Values) { f.Set("plan_kind", string(domain.StudyDayPlanProductionReview)) }, want: http.StatusSeeOther,
		},
		"a stale count redirects without writing": {
			mutate: func(f url.Values) { f.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10)) }, want: http.StatusSeeOther,
		},
		"a malformed production rep count is a bad request": {
			mutate: func(f url.Values) { f.Set("production_reps", "x") }, want: http.StatusBadRequest,
		},
		"a negative production rep count is a bad request": {
			mutate: func(f url.Values) { f.Set("production_reps", "-1") }, want: http.StatusBadRequest,
		},
		"an empty production rep count is a bad request": {
			mutate: func(f url.Values) { f.Set("production_reps", "") }, want: http.StatusBadRequest,
		},
		"a study day without a production rep count is a bad request": {
			mutate: func(f url.Values) { f.Set("study_day", "2026-11-25"); f.Del("production_reps") }, want: http.StatusBadRequest,
		},
		"a stale production rep count redirects without writing": {
			mutate: func(f url.Values) { f.Set("production_reps", "1") }, want: http.StatusSeeOther,
		},
		"a wrong material redirects without writing": {
			mutate: func(f url.Values) { f.Set("material", "00000000-0000-4000-8000-000000000001") }, want: http.StatusSeeOther,
		},
		"an unknown progress is not found without writing": {
			mutate: func(f url.Values) { f.Set("progress", "00000000-0000-4000-8000-000000000001") }, want: http.StatusNotFound,
		},
	} {
		t.Run(name, func(t *testing.T) {
			form := productionDiscardForm(csrf, card, entry)
			tc.mutate(form)
			response := readingTestRequest(t, h, "/study/discards", form, cookies)
			assert.Equal(t, tc.want, response.Code)
			if tc.want == http.StatusSeeOther {
				assert.Equal(t, "/de/study", response.Header().Get("Location"))
			}
		})
	}
	t.Run("a forged token is refused", func(t *testing.T) {
		form := productionDiscardForm("forged", card, entry)
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/discards", form, cookies).Code)
	})

	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "no refused form writes a discard")
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	assert.True(t, plan.Items[0].Active(), "no refused form removes the plan entry")
}

// productionDiscardFailureStore answers one Production discard read or write
// with a fixed error, so the handler's error branches are tested.
type productionDiscardFailureStore struct {
	StudyStore
	failListProgress error
	failDiscardList  error
	failEligibility  error
	failPlan         error
	failDiscard      error
}

func (s productionDiscardFailureStore) ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	if s.failDiscardList != nil {
		return nil, s.failDiscardList
	}
	return s.StudyStore.ListStudyDiscards(ctx, owner, language)
}

func (s productionDiscardFailureStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.failListProgress != nil {
		return nil, s.failListProgress
	}
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

func (s productionDiscardFailureStore) ListStudyProductionChoices(ctx context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	if s.failEligibility != nil {
		return nil, s.failEligibility
	}
	return s.StudyStore.ListStudyProductionChoices(ctx, owner, language)
}

func (s productionDiscardFailureStore) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	if s.failPlan != nil {
		return domain.StudyDayPlan{}, s.failPlan
	}
	ensurer, ok := s.StudyStore.(studyDayPlanEnsurer)
	if !ok {
		return domain.StudyDayPlan{}, errors.New("study store cannot ensure the day plan")
	}
	return ensurer.EnsureStudyDayPlan(ctx, owner, language, now)
}

func (s productionDiscardFailureStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	if s.failDiscard != nil {
		return domain.StudyDiscard{}, s.failDiscard
	}
	return s.StudyStore.DiscardStudyItem(ctx, owner, record)
}

// productionDiscardRecordStore captures the discard records the handler hands
// the store.
type productionDiscardRecordStore struct {
	StudyStore
	records []domain.StudyDiscardRecord
}

func (s *productionDiscardRecordStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	s.records = append(s.records, record)
	return s.StudyStore.DiscardStudyItem(ctx, owner, record)
}

// TestStudyProductionDiscardPassesTheShownProductionRepCount proves the
// handler names the Production rep count the form carried on the discard
// record, and leaves it unset for a pre-upgrade form carrying neither field.
func TestStudyProductionDiscardPassesTheShownProductionRepCount(t *testing.T) {
	t.Parallel()
	t.Run("a form carrying production_reps names it", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionDiscardRecordStore
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionDiscardRecordStore{StudyStore: base}
			services.Store.Study = wrapper
		})
		card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
		response := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, card, entry), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Len(t, wrapper.records, 1)
		require.NotNil(t, wrapper.records[0].ExpectedProductionReps)
		assert.EqualValues(t, 0, *wrapper.records[0].ExpectedProductionReps)
	})
	t.Run("a pre-upgrade form names no count", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionDiscardRecordStore
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionDiscardRecordStore{StudyStore: base}
			services.Store.Study = wrapper
		})
		card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
		form := productionDiscardForm(csrf, card, entry)
		form.Del("production_reps")
		form.Del("study_day")
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		require.Len(t, wrapper.records, 1)
		assert.Nil(t, wrapper.records[0].ExpectedProductionReps)
	})
}

// TestStudyProductionDiscardReportsStoreFailures proves each failing store
// read or write in the Production discard branch answers a server error.
func TestStudyProductionDiscardReportsStoreFailures(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")
	for name, apply := range map[string]func(*productionDiscardFailureStore){
		"progress read":    func(s *productionDiscardFailureStore) { s.failListProgress = failure },
		"eligibility read": func(s *productionDiscardFailureStore) { s.failEligibility = failure },
		"plan make":        func(s *productionDiscardFailureStore) { s.failPlan = failure },
		"discard write":    func(s *productionDiscardFailureStore) { s.failDiscard = failure },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var base *fixtures.Store
			var wrapper *productionDiscardFailureStore
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base = fixtureProductionWordSetup(t, services)
				wrapper = &productionDiscardFailureStore{StudyStore: base}
				services.Store.Study = wrapper
				services.Study = nil
			})
			card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
			apply(wrapper)
			response := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, card, entry), cookies)
			assert.Equal(t, http.StatusInternalServerError, response.Code)
			discards, err := base.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, discards)
		})
	}
}

// TestStudyProductionDiscardReportsAFailedRepeatLookupRead proves a stale
// Production Discard reads the discards for a repeat of a valid Production
// kind and returns a failed read as a server error, while an invalid plan
// kind is refused before any repeat lookup.
func TestStudyProductionDiscardReportsAFailedRepeatLookupRead(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")

	setup := func(t *testing.T) (http.Handler, []*http.Cookie, string, domain.StudyProgress, domain.StudyDayPlanItem) {
		t.Helper()
		var wrapper *productionDiscardFailureStore
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			base := fixtureProductionWordSetup(t, services)
			wrapper = &productionDiscardFailureStore{StudyStore: base}
			services.Store.Study = wrapper
		})
		card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
		wrapper.failDiscardList = failure
		return h, cookies, csrf, card, entry
	}

	t.Run("a stale FirstProduction card returns the read failure", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, card, entry := setup(t)
		form := productionDiscardForm(csrf, card, entry)
		form.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10))
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
	})

	t.Run("a stale ProductionReview card returns the read failure", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, card, entry := setup(t)
		form := productionDiscardForm(csrf, card, entry)
		form.Set("plan_kind", string(domain.StudyDayPlanProductionReview))
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
	})

	t.Run("an invalid plan kind does not look up a repeat", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, card, entry := setup(t)
		form := productionDiscardForm(csrf, card, entry)
		form.Del("plan_kind")
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})
}

// TestStudyProductionDiscardTreatsAStaleOrGoneStoreWriteAsARedirect proves a
// store refusal of the Production discard (stale or gone) returns to Today
// without writing anything.
func TestStudyProductionDiscardTreatsAStaleOrGoneStoreWriteAsARedirect(t *testing.T) {
	t.Parallel()
	for name, failure := range map[string]error{
		"a stale write": domain.ErrStudyStale,
		"a gone write":  domain.ErrNotFound,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var base *fixtures.Store
			var wrapper *productionDiscardFailureStore
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base = fixtureProductionWordSetup(t, services)
				wrapper = &productionDiscardFailureStore{StudyStore: base}
				services.Store.Study = wrapper
			})
			card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
			wrapper.failDiscard = failure
			response := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, card, entry), cookies)
			assert.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
			discards, err := base.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, discards)
		})
	}
}

// TestStudyProductionDiscardRefusesIneligibleWordOrMissingPlan proves a
// Production discard writes nothing once the word is no longer Production
// eligible, and that when today's plan has not been made the plan is made,
// holds the word and the Discard is saved.
func TestStudyProductionDiscardRefusesIneligibleWordOrMissingPlan(t *testing.T) {
	t.Parallel()

	t.Run("a word that left the Production band", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		card, entry := fixtureProductionDiscardCard(t, h, cookies, store, clock.Now)
		store.WithStudyFrequencies(func(string) domain.StudyFrequencyTable {
			return domain.StudyFrequencyTable{"haus": 5.0, "buch": 4.2}
		})
		response := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, card, entry), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, discards)
	})

	t.Run("no plan made yet", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			fixtureProductionWordSetup(t, services)
		})
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		entry := domain.StudyDayPlanItem{Kind: domain.StudyDayPlanFirstProduction}
		response := readingTestRequest(t, h, "/study/discards", productionDiscardForm(csrf, progress[0], entry), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, discards, 1)
		assert.Equal(t, progress[0].StudyItem, discards[0].StudyItem)
		assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))

		plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.NoError(t, err)
		require.Len(t, plan.Items, 1)
		assert.Equal(t, "haus", plan.Items[0].Item.CanonicalLemma)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, plan.Items[0].RemovedReason)
		held, err := store.GetStudyProgress(t.Context(), fixtures.OwnerID, progress[0].ID)
		require.NoError(t, err)
		assert.True(t, held.Held, "the discarded word is held")
	})
}
