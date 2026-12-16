package main

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/webapp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedReadingPositionBook(t *testing.T) {
	store := fixtures.NewStore()
	seedReadingPositionBook(store)

	detail, err := store.GetBookDetail(t.Context(), fixtures.OwnerID, "fixture-route-tie-a")
	require.NoError(t, err)
	t.Run("the Book has a progress-sync position from Palma", func(t *testing.T) {
		require.NotNil(t, detail.ReadingPosition)
		require.InDelta(t, 0.35, detail.ReadingPosition.Fraction, 1e-9)
		require.Equal(t, domain.PositionSourceProgressSync, detail.ReadingPosition.Source)
		require.Equal(t, "Palma", detail.ReadingPosition.DeviceName)
	})
	t.Run("the Book has the Document link the position came through", func(t *testing.T) {
		require.Len(t, detail.DocumentLinks, 1)
		require.Equal(t, readingPositionDocument, detail.DocumentLinks[0].Digest)
	})
}

func TestSeedDocumentTabsIfRequested(t *testing.T) {
	t.Run("seeds the two ambiguous documents the tab spec acts on", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "1")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		ambiguous, err := store.ListAmbiguousDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Len(t, ambiguous, 2)
		candidates := make([]int, len(ambiguous))
		for i, document := range ambiguous {
			candidates[i] = len(document.Candidates)
		}
		require.Equal(t, []int{2, 2}, candidates, "both Route tie Books carry each digest")
	})

	t.Run("lists no Unlinked documents", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "1")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		unlinked, err := store.ListUnlinkedDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, unlinked, "ambiguous documents do not list as Unlinked")
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		ambiguous, err := store.ListAmbiguousDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, ambiguous)
	})
}

func TestActivityReferenceIsMiddayBerlinOnTheStartDay(t *testing.T) {
	berlin := domain.StudyLocation()
	for _, tt := range []struct {
		name  string
		start time.Time
	}{
		{"just after midnight", time.Date(2026, time.December, 5, 0, 30, 0, 0, berlin)},
		{"late evening", time.Date(2026, time.December, 5, 23, 45, 0, 0, berlin)},
		{"a UTC instant that is the next day in Berlin", time.Date(2026, time.December, 4, 23, 30, 0, 0, time.UTC)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, time.Date(2026, time.December, 5, 12, 0, 0, 0, berlin), activityReference(tt.start))
		})
	}
}

func TestActivityRequestMarksItsContext(t *testing.T) {
	marked := false
	h := activityRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		marked = isActivityRequest(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/activity", nil))
	assert.True(t, marked)
}

func TestActivityStoreAdaptersRebaseOnlyActivityReads(t *testing.T) {
	reference := time.Date(2026, time.December, 5, 0, 5, 0, 0, domain.StudyLocation())
	activityNow := activityReference(reference)
	shift := activityNow.Sub(reference)
	store := fixtures.NewStoreAt(reference)
	jobs := activityJobs{JobsStore: store, shift: shift}
	books := activityReading{ReadingStore: store, shift: shift}
	activityCtx := context.WithValue(t.Context(), activityRequestKey{}, true)

	created := func(t *testing.T, ctx context.Context) time.Time {
		t.Helper()
		rows, err := jobs.ListBookPreparationJobs(ctx, fixtures.OwnerID)
		require.NoError(t, err)
		for _, row := range rows {
			if row.JobID == 59 {
				return row.CreatedAt
			}
		}
		require.FailNow(t, "the running fixture job is missing")
		return time.Time{}
	}
	t.Run("jobs", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			ctx  context.Context
			want time.Time
		}{
			{"other pages keep the real reference", t.Context(), reference.Add(-12 * time.Minute)},
			{"Activity re-bases onto the pinned reference", activityCtx, activityNow.Add(-12 * time.Minute)},
		} {
			t.Run(tt.name, func(t *testing.T) {
				require.Equal(t, tt.want, created(t, tt.ctx))
			})
		}
	})

	runSince := func(t *testing.T, ctx context.Context) time.Time {
		t.Helper()
		list, err := books.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
		require.NoError(t, err)
		for _, book := range list {
			if book.Book.ID == "fixture-running" {
				require.NotNil(t, book.Acquired)
				return book.Acquired.Signals.RunSince
			}
		}
		require.FailNow(t, "the running fixture Book is missing")
		return time.Time{}
	}
	t.Run("Books", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			ctx  context.Context
			want time.Time
		}{
			{"other pages keep the real reference", t.Context(), reference.Add(-12 * time.Minute)},
			{"Activity re-bases onto the pinned reference", activityCtx, activityNow.Add(-12 * time.Minute)},
		} {
			t.Run(tt.name, func(t *testing.T) {
				require.Equal(t, tt.want, runSince(t, tt.ctx))
			})
		}
	})
}

func TestActivityStoreAdaptersKeepZeroMomentsZero(t *testing.T) {
	shift := 4 * time.Hour
	for _, tt := range []struct {
		name string
		at   time.Time
		want time.Time
	}{
		{"a zero moment stays zero", time.Time{}, time.Time{}},
		{"a real moment moves by the shift", time.Date(2026, time.December, 5, 0, 5, 0, 0, time.UTC), time.Date(2026, time.December, 5, 4, 5, 0, 0, time.UTC)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, shiftActivity(tt.at, shift))
		})
	}
}

// readingStub serves one fixed Book list and leaves the rest of the interface
// to the embedded nil value, which the adapter never calls.
type readingStub struct {
	webapp.ReadingStore
	books []domain.MyBook
}

func (s readingStub) ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error) {
	return s.books, nil
}

func TestActivityStoreAdaptersShiftAcquisitionAndListPreparing(t *testing.T) {
	reference := time.Date(2026, time.December, 5, 0, 5, 0, 0, domain.StudyLocation())
	shift := 4 * time.Hour
	activityCtx := context.WithValue(t.Context(), activityRequestKey{}, true)

	t.Run("an acquisition running since a moment ago is re-based", func(t *testing.T) {
		acquisition := domain.EPUBAcquisitionStatus{Since: reference.Add(-time.Hour)}
		reading := activityReading{
			ReadingStore: readingStub{books: []domain.MyBook{{
				Book:            domain.Book{ID: "fixture-acquiring"},
				EPUBAcquisition: &acquisition,
			}}},
			shift: shift,
		}
		books, err := reading.ListMyBooksWithEvidence(activityCtx, fixtures.OwnerID)
		require.NoError(t, err)
		require.NotNil(t, books[0].EPUBAcquisition)
		require.Equal(t, acquisition.Since.Add(shift), books[0].EPUBAcquisition.Since)
	})

	t.Run("the preparing list passes through", func(t *testing.T) {
		jobs := activityJobs{JobsStore: fixtures.NewStoreAt(reference), shift: shift}
		preparing, err := jobs.BooksInPreparation(activityCtx, fixtures.OwnerID)
		require.NoError(t, err)
		require.Contains(t, preparing, "fixture-running")
	})
}

func TestSeedDueReviewsIfRequested(t *testing.T) {
	now := time.Now()
	t.Run("seeds the number of reviews the browser spec asks for", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "3")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Equal(t, 3, due)
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Zero(t, due)
	})
}

func TestSeedProductionIfRequested(t *testing.T) {
	t.Run("seeds haus and wald in the Production band as Today's first attempts", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION", "1")
		store := fixtures.NewStore()
		now := time.Now()
		seedProductionIfRequested(store)
		table := store.StudyFrequencyTable("de")
		require.InDelta(t, 4.2, table["haus"], 1e-9)
		require.InDelta(t, 4.2, table["wald"], 1e-9)
		for _, lemma := range []string{"haus", "wald"} {
			mass := domain.StudyFrequencyTotal(domain.WordItem("de", lemma, "NOUN", ""), nil, table)
			assert.GreaterOrEqual(t, mass, math.Pow(10, domain.ProductionBandLow), "%s clears the band's low edge", lemma)
			assert.Less(t, mass, math.Pow(10, domain.ProductionBandHigh), "%s stays below the band's high edge", lemma)
		}
		require.InDelta(t, domain.StudyFrequencyTableFor("de")["buch"], table["buch"], 1e-9, "the rest of the German table is kept")
		require.Equal(t, domain.StudyFrequencyTableFor("it"), store.StudyFrequencyTable("it"), "another language keeps its own table")

		setting, err := store.StudyNewWordsPerDay(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Zero(t, setting, "the Production spec keeps new words out of today's plan")

		progress, err := store.ListStudyProgress(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		for _, lemma := range []string{"haus", "wald"} {
			found := false
			for _, item := range progress {
				if item.CanonicalLemma == lemma {
					found = true
					assert.True(t, domain.IsStudyMature(item), "%s is Mature", lemma)
					assert.True(t, item.Memory.Due.After(now), "%s is not due for recognition in Today", lemma)
				}
			}
			require.True(t, found, "%s is in study", lemma)
		}
		production, err := store.ListStudyProduction(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, production, "both words are first attempts")
		plan, err := store.EnsureStudyDayPlan(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		first := make([]string, 0, len(plan.Items))
		for _, item := range plan.Items {
			assert.Equal(t, domain.StudyDayPlanFirstProduction, item.Kind, "Today plans only the two Production attempts")
			first = append(first, item.Item.CanonicalLemma)
		}
		assert.Equal(t, []string{"haus", "wald"}, first)
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION", "")
		store := fixtures.NewStore()
		seedProductionIfRequested(store)
		require.Equal(t, domain.StudyFrequencyTableFor("de"), store.StudyFrequencyTable("de"))
	})
}

func TestSeedStudySessionIfRequested(t *testing.T) {
	t.Run("seeds a blended review, new words and first Production attempt", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SESSION", "1")
		store := fixtures.NewStore()
		now := time.Now()
		seedStudySessionIfRequested(store)
		progress, err := store.ListStudyProgress(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		byLemma := map[string]domain.StudyProgress{}
		for _, word := range progress {
			byLemma[word.CanonicalLemma] = word
		}
		require.Contains(t, byLemma, "buch")
		assert.True(t, byLemma["buch"].Memory.Due.Before(now), "buch is a due recognition review")
		assert.True(t, domain.IsStudyMature(byLemma["buch"]), "buch is Mature")
		require.Contains(t, byLemma, "wald")
		assert.True(t, domain.IsStudyMature(byLemma["wald"]), "wald is Mature")
		assert.False(t, byLemma["wald"].Memory.Due.Before(now), "wald is not a due recognition review")
		table := store.StudyFrequencyTable("de")
		assert.GreaterOrEqual(t, domain.StudyFrequencyTotal(byLemma["wald"].StudyItem, nil, table), math.Pow(10, domain.ProductionBandLow))
		assert.Less(t, domain.StudyFrequencyTotal(byLemma["wald"].StudyItem, nil, table), math.Pow(10, domain.ProductionBandHigh), "wald is in the Production band")
		assert.GreaterOrEqual(t, domain.StudyFrequencyTotal(byLemma["buch"].StudyItem, nil, table), math.Pow(10, domain.ProductionBandHigh), "buch is outside the Production band")
		for _, lemma := range []string{"haus", "hund"} {
			seedStudyCandidate(store, "de", lemma, 0)
		}
		fixtureStudy := fixtures.Study{Store: store}
		require.NoError(t, fixtureStudy.EnqueueStudyPreparation(context.Background(), fixtures.OwnerID, "de"))
		plan, err := store.EnsureStudyDayPlan(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		kinds := map[domain.StudyDayPlanItemKind][]string{}
		for _, item := range plan.Items {
			kinds[item.Kind] = append(kinds[item.Kind], item.Item.CanonicalLemma)
		}
		assert.Contains(t, kinds[domain.StudyDayPlanReview], "buch")
		assert.NotEmpty(t, kinds[domain.StudyDayPlanNewWord])
		assert.Equal(t, []string{"wald"}, kinds[domain.StudyDayPlanFirstProduction])
	})
	t.Run("survives the full fixture seed as a blended plan", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SESSION", "1")
		store := fixtures.NewStore()
		seedFixtureStores(store, fixtures.NewDeviceStore())
		progress, err := store.ListStudyProgress(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		for _, word := range progress {
			t.Logf("progress %s withdrawn=%v due=%v material=%s reintroducing=%v", word.CanonicalLemma, word.Withdrawn, word.Memory.Due, word.MaterialID, word.Reintroducing)
		}
		plan, err := store.EnsureStudyDayPlan(context.Background(), fixtures.OwnerID, "de", time.Now())
		require.NoError(t, err)
		kinds := map[domain.StudyDayPlanItemKind][]string{}
		for _, item := range plan.Items {
			kinds[item.Kind] = append(kinds[item.Kind], item.Item.CanonicalLemma)
		}
		t.Logf("kinds %#v", kinds)
		assert.NotEmpty(t, kinds[domain.StudyDayPlanReview])
		assert.NotEmpty(t, kinds[domain.StudyDayPlanNewWord])
		assert.NotEmpty(t, kinds[domain.StudyDayPlanFirstProduction])
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SESSION", "")
		store := fixtures.NewStore()
		seedStudySessionIfRequested(store)
		progress, err := store.ListStudyProgress(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, progress)
	})
}

func TestSeedProductionChoiceIfRequested(t *testing.T) {
	t.Run("seeds buch in the Production band as a recognition card due now", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_CHOICE", "1")
		store := fixtures.NewStore()
		now := time.Now()
		seedProductionChoiceIfRequested(store)
		table := store.StudyFrequencyTable("de")
		require.InDelta(t, 4.2, table["buch"], 1e-9)
		mass := domain.StudyFrequencyTotal(domain.WordItem("de", "buch", "NOUN", ""), nil, table)
		assert.GreaterOrEqual(t, mass, math.Pow(10, domain.ProductionBandLow), "buch clears the band's low edge")
		assert.Less(t, mass, math.Pow(10, domain.ProductionBandHigh), "buch stays below the band's high edge")
		require.InDelta(t, domain.StudyFrequencyTableFor("de")["haus"], table["haus"], 1e-9, "the rest of the German table is kept")
		require.Equal(t, domain.StudyFrequencyTableFor("it"), store.StudyFrequencyTable("it"), "another language keeps its own table")

		card, err := store.NextStudyCard(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Equal(t, "buch", card.Progress.CanonicalLemma)
		assert.True(t, domain.IsStudyMature(card.Progress), "the recognition card word is Mature")
		assert.True(t, card.Progress.Memory.Due.Before(now), "the recognition card word is due in Today")
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_CHOICE", "")
		store := fixtures.NewStore()
		seedProductionChoiceIfRequested(store)
		require.Equal(t, domain.StudyFrequencyTableFor("de"), store.StudyFrequencyTable("de"))
		_, err := store.NextStudyCard(context.Background(), fixtures.OwnerID, "de", time.Now())
		require.ErrorIs(t, err, domain.ErrNotFound, "no recognition card is seeded")
	})
}

func TestSeedProductionIdiomIfRequested(t *testing.T) {
	t.Run("seeds a Mature Idiom recognition card due now", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_IDIOM", "1")
		store := fixtures.NewStore()
		now := time.Now()
		seedProductionIdiomIfRequested(store)
		card, err := store.NextStudyCard(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		require.True(t, card.Progress.IsIdiom(), "the due card is the Idiom")
		assert.Equal(t, "ins Gras beißen", card.Progress.CanonicalLemma)
		assert.True(t, domain.IsStudyMature(card.Progress), "the Idiom card is Mature")
		assert.True(t, card.Progress.Memory.Due.Before(now), "the Idiom card is due in Today")
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_PRODUCTION_IDIOM", "")
		store := fixtures.NewStore()
		seedProductionIdiomIfRequested(store)
		_, err := store.NextStudyCard(context.Background(), fixtures.OwnerID, "de", time.Now())
		require.ErrorIs(t, err, domain.ErrNotFound, "no Idiom card is seeded")
	})
}

func TestSeedScreeningIfRequested(t *testing.T) {
	t.Run("seeds words met in Read text with a stated frequency table", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SCREENING", "1")
		store := fixtures.NewStore()
		seedScreeningIfRequested(store)
		candidates, err := store.ListStudyScreeningCandidates(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		lemmas := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			lemmas = append(lemmas, candidate.CanonicalLemma)
			require.True(t, candidate.InReadText)
		}
		require.Subset(t, lemmas, []string{"tisch", "fenster"})
		require.GreaterOrEqual(t, len(candidates), domain.ScreeningPageSize,
			"the page is full; the server's own Haus and Hund fill the next")
		require.InDelta(t, 4.5, store.StudyFrequencyTable("de")["tisch"], 1e-9, "the spec states its own order")
		require.Equal(t, domain.StudyFrequencyTableFor("it"), store.StudyFrequencyTable("it"), "another language keeps its own table")
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SCREENING", "")
		store := fixtures.NewStore()
		seedScreeningIfRequested(store)
		candidates, err := store.ListStudyScreeningCandidates(context.Background(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		for _, candidate := range candidates {
			require.NotContains(t, []string{"tisch", "fenster"}, candidate.CanonicalLemma)
		}
	})
}

func TestSeedChecklistIfRequested(t *testing.T) {
	t.Run("seeds both Checklist sources with disjoint words", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_CHECKLIST", "1")
		store := fixtures.NewStore()
		seedChecklistIfRequested(store)
		candidates, err := store.ListStudyScreeningCandidates(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		lemmas := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			lemmas = append(lemmas, candidate.CanonicalLemma)
		}
		require.Subset(t, lemmas, []string{"tisch", "fenster"})
		signals, err := store.StudyPrimerSignals(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		require.NotEmpty(t, signals.Words)
		assert.InDelta(t, 3.4, store.StudyFrequencyTable("de")["garten"], 1e-9, "one table covers both sets")
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_CHECKLIST", "")
		store := fixtures.NewStore()
		seedChecklistIfRequested(store)
		signals, err := store.StudyPrimerSignals(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		assert.Empty(t, signals.Words)
	})
}

func TestSeedStudyEvidence(t *testing.T) {
	store := fixtures.NewStore()
	seedStudyEvidence(store)
	facts, err := store.StudyEvidence(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.True(t, facts.HasData())

	tallies := facts.Tallies()
	t.Run("the rows are the five of the evidence table", func(t *testing.T) {
		rows := make([]domain.StudyEvidenceRow, 0, len(tallies))
		for row := range tallies {
			rows = append(rows, row)
		}
		require.ElementsMatch(t, domain.StudyEvidenceRows(), rows)
	})
	t.Run("one word of each state keeps the rows meaningful", func(t *testing.T) {
		require.Equal(t, domain.StudyEvidenceTally{Encounters: 6, Lookups: 2}, tallies[domain.StudyEvidenceRowNotInStudy])
		require.Equal(t, domain.StudyEvidenceTally{Encounters: 3, Lookups: 1}, tallies[domain.StudyEvidenceRowInStudy])
	})
	t.Run("the Mature word is split by whether its form was shown", func(t *testing.T) {
		require.Equal(t, domain.StudyEvidenceTally{Encounters: 4}, tallies[domain.StudyEvidenceRowMatureShown])
	})
	t.Run("a Distinct unshown form counts its Encounters and Lookups", func(t *testing.T) {
		require.Equal(t, domain.StudyEvidenceTally{Encounters: 2, Lookups: 1}, tallies[domain.StudyEvidenceRowMatureDistinctNotShown])
	})
	t.Run("another unshown form counts only its Encounters", func(t *testing.T) {
		require.Equal(t, domain.StudyEvidenceTally{Encounters: 1}, tallies[domain.StudyEvidenceRowMatureOtherNotShown])
	})
	t.Run("two words wait for a read sentence", func(t *testing.T) {
		require.Equal(t, 2, facts.WaitingWords)
	})
}

func TestSeedStudyCandidate(t *testing.T) {
	store := fixtures.NewStore()
	seedStudyCandidate(store, "it", "casa", 0)

	candidates, err := store.ListStudyCandidates(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	require.Equal(t, []domain.StudyCandidate{{
		StudyItem:   domain.WordItem("it", "casa", "NOUN", ""),
		Occurrences: 10,
	}}, candidates)
}

func TestSeedPoetryStudyCardIfRequested(t *testing.T) {
	t.Run("seeds a review due now", func(t *testing.T) {
		progress, _ := seedPoetryStudyCard(t)
		require.Len(t, progress, 1)
		require.False(t, progress[0].Memory.Due.After(time.Now()), "the card is due")
	})

	t.Run("the seeded card's sentence carries an authorial break", func(t *testing.T) {
		_, material := seedPoetryStudyCard(t)
		require.Contains(t, material.Sentence, "\n", "the card's sentence carries an authorial break")
	})

	t.Run("the seeded card's target is Geist", func(t *testing.T) {
		_, material := seedPoetryStudyCard(t)
		require.Equal(t, "Geist", material.TargetWord)
	})

	t.Run("seeds nothing without the request", func(t *testing.T) {
		store := fixtures.NewStore()

		seedPoetryStudyCardIfRequested(store)

		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Empty(t, progress)
	})
}

// seedPoetryStudyCard seeds the requested poetry card and returns its only
// progress and material.
func seedPoetryStudyCard(t *testing.T) ([]domain.StudyProgress, domain.StudyMaterial) {
	t.Helper()
	t.Setenv("MOUSEION_FIXTURE_STUDY_POETRY", "1")
	store := fixtures.NewStore()

	seedPoetryStudyCardIfRequested(store)

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, progress[0].MaterialID)
	require.NoError(t, err)
	return progress, material
}

func TestSeedSeparableStudyCardIfRequested(t *testing.T) {
	t.Run("seeds a due review whose material stores the verb and particle", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_SEPARABLE", "1")
		store := fixtures.NewStore()

		seedSeparableStudyCardIfRequested(store)

		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		require.False(t, progress[0].Memory.Due.After(time.Now()), "the card is due")
		material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, progress[0].MaterialID)
		require.NoError(t, err)
		require.Equal(t, []int{2, 4}, material.MatchedTokenOrdinals)
		sentences, err := store.ListCorpusSentences(t.Context(), fixtures.OwnerID, material.CorpusID, []int64{material.SentenceOrdinal})
		require.NoError(t, err)
		require.Equal(t, "auf", sentences[material.SentenceOrdinal].Tokens[4].Surface)
	})

	t.Run("seeds nothing without the request", func(t *testing.T) {
		store := fixtures.NewStore()

		seedSeparableStudyCardIfRequested(store)

		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Empty(t, progress)
	})
}

func TestSeedDeviceCompletion(t *testing.T) {
	t.Run("seeds a Device completion for a To Read Book", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "1")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		require.Equal(t, 1, book.CompletionCount)
		assert.Equal(t, domain.ReadingCompletionDevice, book.LatestCompletionSource)
		assert.Equal(t, "Palma", book.LatestCompletionDeviceName)
		assert.Equal(t, domain.MyBookBucketRead, book.WorkflowBucket())
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		assert.Zero(t, book.CompletionCount)
	})
}

func TestSeedBookReadSpans(t *testing.T) {
	store := fixtures.NewStore()

	seedBookReadSpans(store)

	spans, err := store.BookReadSpans(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
	require.NoError(t, err)
	require.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanAnotherFile, Count: 8},
		{Reason: domain.ReadSpanTooCoarse, Count: 4},
	}, spans.Unplaced, "the pending span is not counted")
}

func TestSeedBookReadingShare(t *testing.T) {
	store := fixtures.NewStore()

	seedBookReadingShare(store)

	share, err := store.BookReadingShare(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
	require.NoError(t, err)
	require.Len(t, share.Units, 3)

	t.Run("the Book total is the seeded share", func(t *testing.T) {
		require.Equal(t, 58, share.Total)
	})
	t.Run("the units are titled and shared in reading order", func(t *testing.T) {
		require.Equal(t, []string{"Kapitel Eins", "Kapitel Zwei", "Kapitel Drei"}, []string{
			share.Units[0].Title, share.Units[1].Title, share.Units[2].Title,
		})
		require.Equal(t, []int{100, 75, 0}, []int{share.Units[0].Share, share.Units[1].Share, share.Units[2].Share})
	})
	t.Run("a read unit has a last read time and a skipped unit has none", func(t *testing.T) {
		require.False(t, share.Units[0].LastRead.IsZero())
		require.True(t, share.Units[2].LastRead.IsZero())
	})
}

func TestSeedBookEncounters(t *testing.T) {
	store := fixtures.NewStore()

	seedBookEncounters(store)

	page, err := store.ListVocabularyBrowsePage(t.Context(), fixtures.OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: fixtures.BookID, Page: 1})
	require.NoError(t, err)
	met := map[string]int64{}
	for _, row := range page.Rows {
		met[row.CanonicalLemma] = row.EncounterCount
	}
	assert.Equal(t, map[string]int64{"gehen": 0, "haus": 2, "lesen": 5}, met)

	stats, err := store.IdentityEncounters(t.Context(), fixtures.OwnerID, []domain.LookupIdentity{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}})
	require.NoError(t, err)
	stat, ok := stats[domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}]
	require.True(t, ok)
	assert.Equal(t, int64(3), stat.Count)
	assert.Equal(t, 2, stat.BookCount, "the Concordance summary crosses Books")
	assert.NotZero(t, stat.Last, "the Study card can say when the word was last met")

	// The Concordance lemma result carries the summary and the occurrence marker.
	concordance, err := store.ListVocabularyConcordance(t.Context(), fixtures.OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Page: 1})
	require.NoError(t, err)
	require.Len(t, concordance.EncounterSummaries, 1)
	assert.Equal(t, int64(3), concordance.EncounterSummaries[0].Count)
	assert.Equal(t, int64(2), concordance.EncounterSummaries[0].Lookups)
	var haus domain.ConcordanceResultOccurrence
	for _, occurrence := range concordance.Occurrences {
		if occurrence.EffectiveLemma == "haus" {
			haus = occurrence
			break
		}
	}
	assert.False(t, haus.LastMet.IsZero(), "the met occurrence shows when it was last met")
}

func TestSeedReadSpanDevices(t *testing.T) {
	t.Run("seeds an outdated and a current reading Device", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "1")
		store := fixtures.NewStore()
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(store, devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		ids, err := store.DevicesWithoutReadSpans(context.Background(), fixtures.OwnerID, time.Now().Add(-7*24*time.Hour))
		require.NoError(t, err)
		for _, device := range list {
			if device.Username == "fixture-kobo-old-plugin" {
				require.Contains(t, ids, device.ID)
			}
		}
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "")
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(fixtures.NewStore(), devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}

func TestFixtureScenarioRoutes(t *testing.T) {
	store := fixtures.NewStore()
	mux := http.NewServeMux()
	handleFixtureScenarios(mux, store)
	post := func(path, body string) int {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code
	}
	t.Run("finishing the running analysis publishes it once", func(t *testing.T) {
		require.Equal(t, http.StatusNoContent, post("/fixture/finish-preparation", "book_id=fixture-running"))
		require.Equal(t, http.StatusNotFound, post("/fixture/finish-preparation", "book_id=fixture-running"))
	})
	t.Run("a malformed form is refused", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, post("/fixture/finish-preparation", "%zz"))
		require.Equal(t, http.StatusBadRequest, post("/fixture/vocabulary-browse-scenario", "%zz"))
	})
	t.Run("a browse scenario is selected or refused", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, post("/fixture/vocabulary-browse-scenario", "scenario=no-such-scenario"))
		require.Equal(t, http.StatusNoContent, post("/fixture/vocabulary-browse-scenario", "scenario="))
	})
}

func TestSeedSeenDevices(t *testing.T) {
	t.Run("seeds a winter and a summer Device with fixed last-seen times", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_SEEN", "1")
		devices := fixtures.NewDeviceStore()

		seedSeenDevices(devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		seen := map[string]time.Time{}
		for _, device := range list {
			require.NotNil(t, device.LastSeenAt)
			seen[device.Username] = *device.LastSeenAt
		}
		require.Equal(t, map[string]time.Time{
			"fixture-seen-winter": time.Date(2026, time.January, 15, 18, 30, 0, 0, time.UTC),
			"fixture-seen-summer": time.Date(2026, time.July, 15, 18, 30, 0, 0, time.UTC),
		}, seen)
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_SEEN", "")
		devices := fixtures.NewDeviceStore()

		seedSeenDevices(devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}

func TestRemoveAllBooksIfRequested(t *testing.T) {
	listed := func(store *fixtures.Store) int {
		books, err := store.ListMyBooksWithEvidence(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		return len(books)
	}
	t.Run("leaves the learner with no Book when the browser spec asks", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "1")
		store := fixtures.NewStore()
		require.NotZero(t, listed(store))

		removeAllBooksIfRequested(store)

		assert.Zero(t, listed(store))
	})
	t.Run("leaves one To Read Book when asked", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "to-read")
		store := fixtures.NewStore()

		removeAllBooksIfRequested(store)

		assert.Equal(t, 1, listed(store))
	})
	t.Run("keeps the Books otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "")
		store := fixtures.NewStore()
		before := listed(store)

		removeAllBooksIfRequested(store)

		assert.Equal(t, before, listed(store))
	})
}

func TestClearBooksNeedingActionIfRequested(t *testing.T) {
	ctx := context.Background()
	capabilities, err := fixtures.Capabilities{}.GetCapabilities(ctx)
	require.NoError(t, err)
	ready := domain.NewReadyLanguages(capabilities.ReadyLanguages())
	needingAction := func(t *testing.T, store *fixtures.Store) []string {
		t.Helper()
		books, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
		require.NoError(t, err)
		var ids []string
		for _, book := range books {
			if domain.ClassifyBookState(book, time.Now(), ready).NeedsAction() {
				ids = append(ids, book.Book.ID)
			}
		}
		return ids
	}
	t.Run("deletes the Books that need action when the browser spec asks", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION", "1")
		store := fixtures.NewStore()
		before := needingAction(t, store)
		require.NotEmpty(t, before)
		listedBefore, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
		require.NoError(t, err)

		clearBooksNeedingActionIfRequested(store)

		assert.Empty(t, needingAction(t, store), "no Book needs action any more")
		listedAfter, err := store.ListMyBooksWithEvidence(ctx, fixtures.OwnerID)
		require.NoError(t, err)
		assert.Len(t, listedAfter, len(listedBefore)-len(before), "only the Books that needed action are gone")
		_, err = store.GetBookDetail(ctx, fixtures.OwnerID, fixtures.BookID)
		require.NoError(t, err, "a Book that did not need action stays")
	})
	t.Run("keeps them otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION", "")
		store := fixtures.NewStore()
		before := needingAction(t, store)
		require.NotEmpty(t, before)

		clearBooksNeedingActionIfRequested(store)

		assert.Equal(t, before, needingAction(t, store))
	})
}

func TestNewFixtureHandlerServesTheFixtureApp(t *testing.T) {
	handler := newFixtureHandler(time.Now())

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/healthz", nil))
	assert.Equal(t, http.StatusOK, health.Code)
	assert.Equal(t, "ok\n", health.Body.String())

	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))
	assert.Less(t, page.Code, http.StatusInternalServerError, "the web app answers")
}

func TestServeFixtureReportsAListenFailure(t *testing.T) {
	err := serveFixture("127.0.0.1:-1", time.Now())

	require.ErrorContains(t, err, "invalid port")
}
