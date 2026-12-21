package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// knownCardMarkForm is the form a fixture card's Mark as known control
// submits for a word recognition card.
func knownCardMarkForm(card domain.StudyProgress, csrf string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
	}
}

// A Mark as known of a card that is not the one shown is ignored or refused
// and writes nothing: a malformed count, an unknown card, a card answered
// since it was shown and a forged request all leave the learner's marks empty.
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
	t.Run("production fields without reps or material are bad requests", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("source", "production")
		form.Set("plan_kind", string(domain.StudyDayPlanProductionReview))
		form.Set("reps", "0")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
		form.Set("reps", strconv.FormatInt(card.Memory.Reps, 10))
		form.Set("material", "")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/known-marks/card", form, cookies).Code)
	})
	t.Run("a production mark with another plan kind is ignored", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("source", "production")
		form.Set("plan_kind", "not-production")
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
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
		discards, err := futureStore.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, discards)
	})
	t.Run("a card answered since it was shown is ignored", func(t *testing.T) {
		form := knownCardMarkForm(card, csrf)
		form.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10))
		response := readingTestRequest(t, h, "/study/known-marks/card", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})
	t.Run("a forged token is refused", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, "forged"), cookies).Code)
	})

	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, progress, 1, "a refused mark changes nothing")
}

// A second tap after a Mark as known is ignored: the card is held, so it is
// not marked again and offers no new Undo batch.
func TestStudyKnownMarkCardIsIgnoredOnceTheCardIsHeld(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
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
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "an Idiom cannot be marked known")
}

// Marking a due word known from a fixture card offers Undo on the next Today
// with its headword and posts the batch Undo back to the Study page.
func TestStudyKnownMarkCardOffersUndoOnTodayAndUndoesToStudy(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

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

	response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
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
		response := readingTestRequest(t, h, "/study/known-marks/card", knownCardMarkForm(card, csrf), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, discards)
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
