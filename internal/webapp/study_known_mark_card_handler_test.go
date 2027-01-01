package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixtureKnownMarks is every Marked known or Unmarked event the fixture store
// recorded in the language's Study evidence.
func fixtureKnownMarks(t *testing.T, store *fixtures.Store) []domain.StudyEvidenceKnownMark {
	t.Helper()
	facts, err := store.StudyEvidence(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var marks []domain.StudyEvidenceKnownMark
	for _, history := range facts.Histories {
		marks = append(marks, history.KnownMarks...)
	}
	return marks
}

// knownCardMarkForm is the form a fixture card's Mark as known control
// submits for a word recognition card served as a review.
func knownCardMarkForm(card domain.StudyProgress, csrf string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
		"plan_kind": {string(domain.StudyDayPlanReview)},
	}
}

// showStudyReview marks the review's entry in today's plan shown, as Today
// does when it serves the card.
func showStudyReview(t *testing.T, store *fixtures.Store, card domain.StudyProgress, now time.Time) {
	t.Helper()
	plan, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanReview && item.Item.CanonicalLemma == card.CanonicalLemma && item.Item.UPOS == card.UPOS {
			require.NoError(t, store.ShowStudyDayPlanItem(t.Context(), fixtures.OwnerID, plan.ID, item.ID, now))
			return
		}
	}
	require.Failf(t, "review not planned", "no review entry for %s", card.CanonicalLemma)
}

// A Mark as known of a card that is not the one shown is ignored or refused
// and writes nothing: a malformed count, an unknown card, a card Today has not
// shown, a card answered since it was shown and a forged request all leave the
// learner's marks empty.
func TestStudyKnownMarkCardRefusesACardThatIsNotTheOneShown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

	t.Run("a malformed count is a bad request", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("reps", "x")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
	})
	t.Run("a negative count is a bad request", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("reps", "-1")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
	})
	t.Run("an unknown source is a bad request", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("source", "elsewhere")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
	})
	t.Run("an unknown card is not found", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("progress", "00000000-0000-4000-8000-000000000001")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
	})
	t.Run("a stale Production-origin form with its original card fields is ignored", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("source", "production")
		form.Set("plan_kind", string(domain.StudyDayPlanProductionReview))
		form.Set("production_reps", "0")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"), "a stale Production-origin form redirects to Today with no Undo batch")
	})
	t.Run("a malformed stale Production-origin form is ignored", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("source", "production")
		form.Set("plan_kind", "not-production")
		form.Set("reps", "0")
		form.Set("material", "")
		form.Del("production_reps")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"), "a malformed stale Production-origin form redirects to Today with no Undo batch")
	})
	t.Run("a due card Today has not shown is ignored", func(t *testing.T) {
		response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})
	t.Run("a card not due is ignored", func(t *testing.T) {
		futureH, futureCookies, futureCSRF, futureStore, futureClock := studyFixtureSession(t)
		futureStore.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "baum", "NOUN", ""), domain.StudyMaterialReadyContent{
			Sentence: "Der Baum steht hier.", TargetWord: "Baum", Gloss: "a tree",
			SentenceTranslation: "The tree stands here.", SentenceTranslationTargets: []string{"tree"},
		}, futureClock.Now())
		progress, err := futureStore.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 1)
		response := readingTestRequest(t, futureH, "/study/known-marks/card", knownCardMarkForm(progress[0], futureCSRF), futureCookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, fixtureKnownMarks(t, futureStore), "a refused mark writes no mark")
	})
	t.Run("a card answered since it was shown is ignored", func(t *testing.T) {
		showStudyReview(t, store, card, clock.Now())
		form := knownCardMarkForm(card, csrf)
		form.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10))
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})
	t.Run("a forged token is refused", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, "forged"), cookies).Code)
	})

	assert.Empty(t, fixtureKnownMarks(t, store), "a refused mark writes no mark")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "a refused mark changes nothing")
	assert.False(t, progress[0].Held, "a refused mark leaves the word unheld")
}

// A Mark as known names the card Today showed: another due card in today's
// plan that was not shown is ignored and writes nothing, while the shown card
// is marked (ADR 0206 §10).
func TestStudyKnownMarkCardRefusesASecondDueCardThatWasNotShown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, clock.Now())
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2)
	shown, unshown := progress[0], progress[1]
	showStudyReview(t, store, shown, clock.Now())

	ignored := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(unshown, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, ignored.Code)
	assert.Equal(t, "/de/study", ignored.Header().Get("Location"), "no Undo batch for an unshown card")
	assert.Empty(t, fixtureKnownMarks(t, store), "an unshown card writes no mark")

	marked := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(shown, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, marked.Code)
	location, err := url.Parse(marked.Header().Get("Location"))
	require.NoError(t, err)
	assert.NotEmpty(t, location.Query().Get("known_batch"))
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, shown.StudyItem, discards[0].StudyItem)
}

// A Mark as known of another material than the card's, or of a reviewed word
// whose form carries no plan kind, still binds to the shown review entry: a
// wrong material is ignored, while a shown review entry is marked without a
// plan kind and an unshown one is ignored.
func TestStudyKnownMarkCardRefusesAnotherMaterialAndBindsWithoutPlanKind(t *testing.T) {
	t.Parallel()
	t.Run("another material is ignored", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		showStudyReview(t, store, card, clock.Now())
		form := knownCardMarkForm(card, csrf)
		form.Set("material", "another-material")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, fixtureKnownMarks(t, store), "a refused mark writes no mark")
	})
	t.Run("a shown review is marked without a plan kind", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		showStudyReview(t, store, card, clock.Now())
		form := knownCardMarkForm(card, csrf)
		form.Del("plan_kind")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location, err := url.Parse(response.Header().Get("Location"))
		require.NoError(t, err)
		assert.NotEmpty(t, location.Query().Get("known_batch"))
	})
	t.Run("an unshown review without a plan kind is ignored", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 2, clock.Now())
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 2)
		shown, unshown := progress[0], progress[1]
		showStudyReview(t, store, shown, clock.Now())
		form := knownCardMarkForm(unshown, csrf)
		form.Del("plan_kind")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, fixtureKnownMarks(t, store), "an unshown card writes no mark")
	})
}

// crossingStudyDayStore flips crossed when admission reads Study progress, so
// a test clock can cross 05:00 between the handler's action time and its plan
// step.
type crossingStudyDayStore struct {
	StudyStore
	crossed *atomic.Bool
}

func (s crossingStudyDayStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	s.crossed.Store(true)
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

// The card handler captures one action time for admission, the day's plan and
// the mark: a clock that crosses 05:00 after admission starts still marks the
// card on the Study day of the action, leaving the new day's plan untouched.
func TestStudyKnownMarkCardUsesOneClockForAdmissionPlanAndMark(t *testing.T) {
	t.Parallel()
	before := time.Date(2026, 11, 27, 3, 59, 0, 0, time.UTC) // 04:59 Berlin, 26 November Study day
	after := time.Date(2026, 11, 27, 4, 0, 0, 0, time.UTC)   // 05:00 Berlin, 27 November Study day
	var crossed atomic.Bool
	h, cookies, csrf, store, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.Clock = func() time.Time {
			if crossed.Load() {
				return after
			}
			return before
		}
		services.Store.Study = crossingStudyDayStore{StudyStore: services.Store.Study, crossed: &crossed}
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, before)
	card := onlyDueStudyWord(t, store)
	showStudyReview(t, store, card, before)

	response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	assert.NotEmpty(t, location.Query().Get("known_batch"), "the mark is saved for the card's Study day")
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)

	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(before))
	require.NoError(t, err)
	var removed bool
	for _, item := range plan.Items {
		if item.Item == card.StudyItem && item.RemovedReason == domain.StudyDayPlanRemovedMarkedKnown && item.RemovedAt.Equal(before) {
			removed = true
		}
	}
	assert.True(t, removed, "the mark removes the entry from the Study day of the action")
}

// A second tap after a Mark as known is ignored: the card is held, so it is
// not marked again and offers no new Undo batch.
func TestStudyKnownMarkCardIsIgnoredOnceTheCardIsHeld(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	showStudyReview(t, store, card, clock.Now())
	form := knownCardMarkForm(card, csrf)

	first := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	location, err := url.Parse(first.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", location.Path)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID, "the redirect names the Undo batch")
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)

	second := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/de/study", second.Header().Get("Location"), "a held card is ignored with no new Undo batch")
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1)
}

// An Idiom recognition card offers no Mark as known item, and a direct post
// for the Idiom's progress writes nothing.
func TestStudyIdiomCardOffersNoMarkAsKnown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedProductionIdiomRecognitionCard(fixtures.OwnerID, clock.Now())
	progress := onlyDueStudyWord(t, store)
	require.True(t, progress.IsIdiom())

	page := getAs(t, h, "/de/study?answer=1", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	require.Contains(t, body, `id="study-discard"`)
	assert.NotContains(t, body, `id="study-mark-known"`)
	assert.NotContains(t, body, `action="/study/known-marks/card"`)

	response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(progress, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	assert.Empty(t, fixtureKnownMarks(t, store), "an Idiom cannot be marked known")
}

// Marking a due word known from a fixture card offers Undo on the next Today
// with its headword and posts the batch Undo back to the Study page.
func TestStudyKnownMarkCardOffersUndoOnTodayAndUndoesToStudy(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	seedFixtureDueReviewOccurrence(store, "fixture-due-0")
	card := onlyDueStudyWord(t, store)
	showStudyReview(t, store, card, clock.Now())

	response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	batchID := location.Query().Get("known_batch")
	require.NotEmpty(t, batchID)

	page := getAs(t, h, location.RequestURI(), cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	require.Contains(t, body, `id="study-known-mark"`)
	require.Contains(t, body, `action="/study/known-marks/batches/`+batchID+`/undo"`)
	require.Contains(t, body, `name="back" value="/de/study"`)
	require.Contains(t, body, `id="study-known-mark-undo"`)
	require.Contains(t, body, `known.`)

	undo := readingTestRequest(t, h, "/study/known-marks/batches/"+batchID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "back": {"/de/study"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	undoLocation, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study", undoLocation.Path)
	assert.Equal(t, "Undone.", undoLocation.Query().Get("message"))
	today := getAs(t, h, undoLocation.RequestURI(), cookies)
	require.Equal(t, http.StatusOK, today.Code)
	assert.Contains(t, today.Body.String(), `<p id="study-notice" class="study-status" role="status">Undone.</p>`, "Today shows the Undo's notice")
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "Undo deletes the marked known row")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var restored *domain.StudyProgress
	for i := range progress {
		if progress[i].ID == card.ID {
			restored = &progress[i]
		}
	}
	require.NotNil(t, restored, "Undo lifts the hold on the word")
	assert.False(t, restored.Held, "Undo lifts the hold")
}

// A failed card mark is a server error and writes nothing.
func TestStudyKnownMarkCardReportsStoreFailures(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = knownMarkErrorStore{StudyStore: services.Store.Study, err: errors.New("database down")}
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	showStudyReview(t, store, card, clock.Now())

	response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.Empty(t, fixtureKnownMarks(t, store), "a failed mark writes no mark")
}

// emptyCardMarkStore answers the card mark with no batch, so the handler
// ignores the card as the store's held check would.
type emptyCardMarkStore struct {
	StudyStore
}

func (s emptyCardMarkStore) MarkStudyCardKnown(context.Context, string, domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	return domain.StudyKnownMarkBatch{}, nil
}

// failingProgressStore fails the card state's progress read.
type failingProgressStore struct {
	StudyStore
	err error
}

func (s failingProgressStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return nil, s.err
}

// An empty mark answer is an ignored card, and a progress read failure is a
// server error; neither writes a mark.
func TestStudyKnownMarkCardHandlesSkippedMarksAndProgressReadFailures(t *testing.T) {
	t.Parallel()
	t.Run("an empty batch is ignored", func(t *testing.T) {
		h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = emptyCardMarkStore{StudyStore: services.Store.Study}
		})
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		showStudyReview(t, store, card, clock.Now())
		response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.Empty(t, fixtureKnownMarks(t, store), "an ignored mark writes no mark")
	})
	t.Run("a progress read failure is a server error", func(t *testing.T) {
		h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = failingProgressStore{StudyStore: services.Store.Study, err: errors.New("database down")}
		})
		response := readingTestRequest(t, h, "/study/known-marks/card", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {"p-1"}, "reps": {"6"}, "material": {"m-1"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
}

// The Study page's Mark as known offer names a single headword or a count of
// words, hides an unusable or unmark batch, and reports a failed read.
func TestStudyKnownMarkOfferOnStudyPage(t *testing.T) {
	t.Parallel()
	t.Run("a multi-word mark names its count", func(t *testing.T) {
		batch := domain.StudyKnownMarkBatch{
			ID: "batch-1", Language: "de", Action: domain.StudyKnownMarkActionMark, Count: 2,
			Items: []domain.StudyItem{domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "buch", "NOUN", "")},
		}
		h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, batch: batch, undoable: true}
		})
		page := getAs(t, h, "/de/study?known_batch=batch-1", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), `id="study-known-mark"`)
		require.Contains(t, page.Body.String(), `Marked <strong lang="de">2 words</strong> known.`)
	})
	t.Run("an unmark batch, an empty batch and a stale batch offer none", func(t *testing.T) {
		cases := []struct {
			name     string
			batch    domain.StudyKnownMarkBatch
			undoable bool
		}{
			{name: "unmark", batch: domain.StudyKnownMarkBatch{
				ID: "batch-1", Language: "de", Action: domain.StudyKnownMarkActionUnmark, Count: 1,
			}, undoable: true},
			{name: "empty mark", batch: domain.StudyKnownMarkBatch{
				ID: "batch-1", Language: "de", Action: domain.StudyKnownMarkActionMark,
			}, undoable: true},
			{name: "stale", batch: domain.StudyKnownMarkBatch{
				ID: "batch-1", Language: "de", Action: domain.StudyKnownMarkActionMark, Count: 1,
				Items: []domain.StudyItem{domain.WordItem("de", "haus", "NOUN", "")},
			}, undoable: false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
					services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, batch: tc.batch, undoable: tc.undoable}
				})
				page := getAs(t, h, "/de/study?known_batch=batch-1", cookies)
				assert.NotContains(t, page.Body.String(), `id="study-known-mark"`)
			})
		}
	})
	t.Run("a failed offer read is a server error", func(t *testing.T) {
		h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = knownMarkUndoStore{StudyStore: services.Store.Study, undoableErr: errors.New("database down")}
		})
		response := getAs(t, h, "/de/study?known_batch=batch-1", cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
}
