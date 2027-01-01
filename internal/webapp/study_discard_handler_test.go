package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// onlyDueStudyWord is the one word the fixture learner has in study after the
// test seeds a review.
func onlyDueStudyWord(t *testing.T, store *fixtures.Store) domain.StudyProgress {
	t.Helper()
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	return progress[0]
}

// discardCardForm is the form a fixture card's Discard control submits.
func discardCardForm(card domain.StudyProgress, csrf string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
	}
}

// A discard of a card that is not the one shown is refused, and nothing is
// recorded: a malformed count, an unknown card, a card answered since it was
// shown and a forged request all leave the learner's discards empty.
func TestStudyDiscardRefusesACardThatIsNotTheOneShown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

	t.Run("a malformed count is a bad request", func(t *testing.T) {
		form := discardCardForm(card, csrf)
		form.Set("reps", "x")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/discards", form, cookies).Code)
	})
	t.Run("a negative count is a bad request", func(t *testing.T) {
		form := discardCardForm(card, csrf)
		form.Set("reps", "-1")
		assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/discards", form, cookies).Code)
	})
	t.Run("an unknown card is not found", func(t *testing.T) {
		form := discardCardForm(card, csrf)
		form.Set("progress", "00000000-0000-4000-8000-000000000001")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/discards", form, cookies).Code)
	})
	t.Run("a card answered since it was shown is not discarded", func(t *testing.T) {
		form := discardCardForm(card, csrf)
		form.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10))
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards", form, cookies).Code)
	})
	t.Run("a forged token is refused", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/discards", discardCardForm(card, "forged"), cookies).Code)
	})

	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, progress, 1, "a refused discard changes nothing")
}

// A second tap after a discard is ignored: the card is held, no longer due, so
// it is not discarded again.
func TestStudyDiscardIsIgnoredOnceTheCardIsHeld(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	form := discardCardForm(card, csrf)

	first := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, first.Header().Get("Location"), "the redirect carries the Undo offer's discard")

	second := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1)
}

// TestStudyDiscardFormWithoutStudyDayFollowsSameDayRules proves a Discard form
// from a page rendered before the upgrade, carrying no study_day, is saved when
// its entry is in the same day's plan and is stale once the Study day changes
// without one.
func TestStudyDiscardFormWithoutStudyDayFollowsSameDayRules(t *testing.T) {
	t.Parallel()

	t.Run("same day with an entry is saved", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
		entry, card := fixtureActiveNewWord(t, store, clock)
		form := discardCardForm(card, csrf)
		for key, values := range fixturePlanFields(entry) {
			form.Set(key, values[0])
		}
		form.Del("study_day")
		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, discards, 1)
		assert.Equal(t, "/de/study?discarded="+discards[0].ID, response.Header().Get("Location"))
		plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
		require.NoError(t, err)
		removed := false
		for _, item := range plan.Items {
			if item.Item == card.StudyItem && item.RemovedReason == domain.StudyDayPlanRemovedDiscarded {
				removed = true
			}
		}
		assert.True(t, removed, "the planned entry leaves discarded")
	})

	t.Run("after the day changes without an entry is stale", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
		entry, card := fixtureActiveNewWord(t, store, clock)
		form := discardCardForm(card, csrf)
		for key, values := range fixturePlanFields(entry) {
			form.Set(key, values[0])
		}
		form.Del("study_day")
		require.NoError(t, store.SetStudyNewWordsPerDay(t.Context(), fixtures.OwnerID, "de", 0, clock.Now()))
		clock.Set(time.Date(2026, 11, 26, 4, 0, 0, 0, time.UTC)) // 05:00 Berlin, the next Study day

		response := readingTestRequest(t, h, "/study/discards", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Empty(t, discards, "the stale form records nothing")
	})
}

// discardRepeatLookupStore counts the Discard list read and write a card
// Discard makes over the fixture store.
type discardRepeatLookupStore struct {
	*fixtures.Store
	listCalls, writeCalls int
}

func (s *discardRepeatLookupStore) ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	s.listCalls++
	return s.Store.ListStudyDiscards(ctx, owner, language)
}

func (s *discardRepeatLookupStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	s.writeCalls++
	return s.Store.DiscardStudyItem(ctx, owner, record)
}

// A refused Discard of a held card still looks for a repeat of the Discard,
// and answers Today as before without calling the write.
func TestStudyDiscardLooksForARepeatBeforeRefusingAHeldCard(t *testing.T) {
	t.Parallel()
	var wrapper *discardRepeatLookupStore
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		wrapper = &discardRepeatLookupStore{Store: base}
		services.Store.Study = wrapper
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	form := discardCardForm(card, csrf)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards", form, cookies).Code)

	wrapper.listCalls, wrapper.writeCalls = 0, 0
	second := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/de/study", second.Header().Get("Location"))
	assert.Equal(t, 1, wrapper.listCalls, "the repeat lookup reads the discards")
	assert.Zero(t, wrapper.writeCalls, "a refused Discard does not call the write")
}

// A repeated Discard of a new word whose first Discard removed its Study
// progress still returns the standing Discard instead of not found.
func TestStudyDiscardOfANewWordRepeatReturnsTheStandingDiscard(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	entry, card := fixtureActiveNewWord(t, store, clock)
	form := discardCardForm(card, csrf)
	for key, values := range fixturePlanFields(entry) {
		form.Set(key, values[0])
	}

	first := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, first.Header().Get("Location"))
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "the new word's Study progress is removed")

	second := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, second.Header().Get("Location"), "a repeat returns the standing Discard")
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1, "a repeat writes nothing more")
	progress, err = store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress)
}

// A double tap of a never-graded word whose material was refreshed while its
// card was open answers the standing Discard on the second tap, found by the
// word the posted material names even though the Discard stores the refreshed
// material.
func TestStudyDiscardOfARefreshedNewWordDoubleTapReturnsTheStandingDiscard(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	entry, card := fixtureActiveNewWord(t, store, clock)
	shownMaterial := card.MaterialID
	refreshID, created, err := store.ReserveStudyRefresh(t.Context(), fixtures.OwnerID, card.StudyItem, shownMaterial,
		domain.StudyOccurrenceRef{BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus", SentenceOrdinal: 2, TokenOrdinal: 1})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(t.Context(), fixtures.OwnerID, refreshID, fixtureProductionMaterial()))
	require.NoError(t, store.CompleteStudyRefreshes(t.Context(), fixtures.OwnerID, "de", clock.Now()))

	form := discardCardForm(card, csrf)
	for key, values := range fixturePlanFields(entry) {
		form.Set(key, values[0])
	}
	first := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, refreshID, discards[0].MaterialID, "the Discard stores the refreshed material")
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, first.Header().Get("Location"))
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "the new word's Study progress is removed")

	second := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, second.Header().Get("Location"), "the double tap returns the standing Discard")
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, discards, 1, "the double tap writes no second Discard")
}

// hiddenMaterialDiscardStore fails the material read while forwarding every
// other Study call, so the material-ID branch of a repeated Discard's lookup
// is tested on its own.
type hiddenMaterialDiscardStore struct {
	*fixtures.Store
	hideMaterial bool
}

func (s *hiddenMaterialDiscardStore) GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error) {
	if s.hideMaterial {
		return domain.StudyMaterial{}, domain.ErrNotFound
	}
	return s.Store.GetStudyMaterial(ctx, owner, id)
}

// A repeated Discard of a new word whose material the posted form names is
// answered by that material without needing to read the material to learn its
// word.
func TestStudyDiscardRepeatAnswersByMaterialWithoutReadingIt(t *testing.T) {
	t.Parallel()
	var wrapper *hiddenMaterialDiscardStore
	h, cookies, csrf, _, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		wrapper = &hiddenMaterialDiscardStore{Store: base}
		services.Store.Study = wrapper
	})
	store := wrapper.Store
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	entry, card := fixtureActiveNewWord(t, store, clock)
	form := discardCardForm(card, csrf)
	for key, values := range fixturePlanFields(entry) {
		form.Set(key, values[0])
	}
	first := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)

	wrapper.hideMaterial = true
	again := readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, "/de/study?discarded="+discards[0].ID, again.Header().Get("Location"), "the repeat is found by its material")
}

// A Marked known row of the same material does not answer a repeated Discard:
// an unknown recognition Discard is a 404.
func TestStudyDiscardOfAMarkedKnownMaterialIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Equal(t, http.StatusOK, getAs(t, h, "/de/study", cookies).Code)
	entry, card := fixtureActiveNewWord(t, store, clock)
	mark := knownCardMarkForm(card, csrf)
	mark.Set("plan_kind", string(entry.Kind))
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/known-marks/card", mark, cookies).Code)

	response := readingTestRequest(t, h, "/study/discards", discardCardForm(card, csrf), cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)
	rows, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, rows, 1, "the Marked known row is unchanged and no Discard is written")
	assert.Equal(t, domain.StudyDiscardMarkedKnown, rows[0].Disposition)
}

// A recognition Discard form naming the learner's word in another Study
// language is a 404 and discards nothing there.
func TestStudyDiscardOfAWordInAnotherLanguageIsNotFound(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "it", 1, clock.Now())
	italian, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	require.Len(t, italian, 1)
	card := italian[0]

	response := readingTestRequest(t, h, "/study/discards", discardCardForm(card, csrf), cookies)
	require.Equal(t, http.StatusNotFound, response.Code)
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

// discardNotFoundStore fails the discard write as if the card was removed
// between admission and the store's lock.
type discardNotFoundStore struct {
	*fixtures.Store
}

func (s discardNotFoundStore) DiscardStudyItem(context.Context, string, domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	return domain.StudyDiscard{}, domain.ErrNotFound
}

// A store refusal of a recognition discard (gone since admission) returns to
// Today rather than reporting the card unknown.
func TestStudyDiscardTreatsAStoreGoneWriteAsARedirect(t *testing.T) {
	t.Parallel()
	var base *fixtures.Store
	h, cookies, csrf, _, clock := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		base = store
		services.Store.Study = discardNotFoundStore{Store: store}
	})
	base.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, base)
	response := readingTestRequest(t, h, "/study/discards", discardCardForm(card, csrf), cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	discards, err := base.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
}

// A successful Undo of a review discard returns to Today and lifts the hold.
func TestStudyUndoOfAReviewDiscardLiftsTheHold(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards", discardCardForm(card, csrf), cookies).Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)

	response := readingTestRequest(t, h, "/study/discards/"+discards[0].ID+"/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	stored, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, stored, "the discard is gone")
	word := onlyDueStudyWord(t, store)
	assert.False(t, word.Held, "the word is back in study")
}

// Undo is refused for a discard that is unknown or that another Study action
// followed; a refused Undo changes nothing.
func TestStudyUndoRefusesAnOfferThatIsGone(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, clock.Now())
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2)
	discarded, other := progress[0], progress[1]

	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards", discardCardForm(discarded, csrf), cookies).Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	undo := url.Values{"csrf_token": {csrf}, "language": {"de"}}

	t.Run("an unknown discard", func(t *testing.T) {
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards/not-a-uuid/undo", undo, cookies).Code)
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards/00000000-0000-4000-8000-000000000001/undo", undo, cookies).Code)
	})
	t.Run("another Study action ends the offer", func(t *testing.T) {
		grade := url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "progress": {other.ID},
			"reps": {strconv.FormatInt(other.Memory.Reps, 10)}, "material": {other.MaterialID}, "grade": {"got-it"},
		}
		require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/grades", grade, cookies).Code)
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards/"+discards[0].ID+"/undo", undo, cookies).Code)
	})

	stored, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, stored, 1, "the discard stands")
	assert.Equal(t, discards[0].ID, stored[0].ID)
}

// Restore refuses a forged, other-language or unknown request and keeps the
// discard.
func TestStudyRestoreRefusesAForgedOrUnknownRequest(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/discards", discardCardForm(card, csrf), cookies).Code)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	path := "/study/discards/" + discards[0].ID + "/restore"

	t.Run("a forged token", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, path, url.Values{"csrf_token": {"forged"}, "language": {"de"}}, cookies).Code)
	})
	t.Run("another language", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}, "language": {"it"}}, cookies).Code)
	})
	t.Run("an unknown discard", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/discards/00000000-0000-4000-8000-000000000001/restore", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies).Code)
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/discards/not-a-uuid/restore", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies).Code)
	})

	stored, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, stored, 1, "nothing was restored")
}

// undoableDiscardStore answers the one read loadDiscardedOffer makes.
type undoableDiscardStore struct {
	StudyStore
	discard  domain.StudyDiscard
	undoable bool
	err      error
}

func (s undoableDiscardStore) StudyDiscardUndoable(context.Context, string, string) (domain.StudyDiscard, bool, error) {
	return s.discard, s.undoable, s.err
}

func discardedOffer(t *testing.T, store undoableDiscardStore, address string) (*studyPageView, error) {
	t.Helper()
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	view := &studyPageView{Language: "de"}
	return view, h.loadDiscardedOffer(httptest.NewRequestWithContext(t.Context(), http.MethodGet, address, nil), "owner", view)
}

// The Undo offer is only for the learner's own discard, in the page's
// language, while no other Study action followed it; the offer names the item.
func TestStudyDiscardedOfferIsOnlyForAnUndoableDiscard(t *testing.T) {
	t.Parallel()
	discard := domain.StudyDiscard{ID: "d-1", StudyItem: domain.WordItem("de", "haus", "NOUN", "")}

	t.Run("no discard named", func(t *testing.T) {
		view, err := discardedOffer(t, undoableDiscardStore{undoable: true, discard: discard}, "/de/study")
		require.NoError(t, err)
		assert.Nil(t, view.Discarded)
	})
	t.Run("not undoable", func(t *testing.T) {
		view, err := discardedOffer(t, undoableDiscardStore{discard: discard}, "/de/study?discarded=d-1")
		require.NoError(t, err)
		assert.Nil(t, view.Discarded, "an Undo another action ended is not offered")
	})
	t.Run("another language", func(t *testing.T) {
		italian := discard
		italian.Language = "it"
		view, err := discardedOffer(t, undoableDiscardStore{undoable: true, discard: italian}, "/de/study?discarded=d-1")
		require.NoError(t, err)
		assert.Nil(t, view.Discarded)
	})
	t.Run("a word names its headword and part of speech", func(t *testing.T) {
		view, err := discardedOffer(t, undoableDiscardStore{undoable: true, discard: discard}, "/de/study?discarded=d-1")
		require.NoError(t, err)
		require.NotNil(t, view.Discarded)
		assert.Equal(t, "d-1", view.Discarded.DiscardID)
		assert.Equal(t, lemmadisplay.Format("de", "haus", "NOUN")+" (noun)", view.Discarded.Name)
	})
	t.Run("an Idiom is named by its headword", func(t *testing.T) {
		idiom := domain.StudyDiscard{ID: "d-2", StudyItem: domain.IdiomItem("de", "ins gras beissen")}
		view, err := discardedOffer(t, undoableDiscardStore{undoable: true, discard: idiom}, "/de/study?discarded=d-2")
		require.NoError(t, err)
		require.NotNil(t, view.Discarded)
		assert.Equal(t, "ins gras beissen (idiom)", view.Discarded.Name)
	})
	t.Run("a failed read", func(t *testing.T) {
		failure := errors.New("database unavailable")
		_, err := discardedOffer(t, undoableDiscardStore{err: failure}, "/de/study?discarded=d-1")
		require.ErrorIs(t, err, failure)
	})
}

// discardListStore answers the one read studyDiscardRows makes.
type discardListStore struct {
	StudyStore
	discards []domain.StudyDiscard
	err      error
}

func (s discardListStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return s.discards, s.err
}

// The Corpus page's rows name each Discarded item and its Restore control.
func TestStudyDiscardRowsNameEachDiscardedItem(t *testing.T) {
	t.Parallel()
	rows := studyDiscardRows("de", []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "haus", "NOUN", "")},
		{ID: "d-2", StudyItem: domain.IdiomItem("de", "ins gras beissen")},
	})
	require.Len(t, rows, 2)
	assert.Equal(t, studyDiscardRow{ID: "d-1", Headword: lemmadisplay.Format("de", "haus", "NOUN"), PartOfSpeech: "noun", RestoreLabel: "Restore " + lemmadisplay.Format("de", "haus", "NOUN") + " (noun)"}, rows[0])
	assert.Equal(t, studyDiscardRow{ID: "d-2", Headword: "ins gras beissen", PartOfSpeech: "idiom", RestoreLabel: "Restore ins gras beissen (idiom)"}, rows[1])

	assert.Empty(t, studyDiscardRows("de", nil), "an empty list has no rows")
}

// A Marked known row is not a Discarded item: the Corpus list skips it
// (ADR 0206 §11).
func TestStudyDiscardRowsSkipMarkedKnownRows(t *testing.T) {
	t.Parallel()
	rows := studyDiscardRows("de", []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Disposition: domain.StudyDiscardDiscarded},
		{ID: "m-1", StudyItem: domain.WordItem("de", "buch", "NOUN", ""), Disposition: domain.StudyDiscardMarkedKnown},
	})
	require.Len(t, rows, 1)
	assert.Equal(t, "d-1", rows[0].ID)
}
