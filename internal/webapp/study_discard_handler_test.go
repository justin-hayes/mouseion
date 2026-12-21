package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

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
	study := discardListStore{discards: []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "haus", "NOUN", "")},
		{ID: "d-2", StudyItem: domain.IdiomItem("de", "ins gras beissen")},
	}}
	h := &Handler{services: Services{Store: StoreDependencies{Study: study}}}

	rows, err := h.studyDiscardRows(t.Context(), "owner", "de")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, studyDiscardRow{ID: "d-1", Headword: lemmadisplay.Format("de", "haus", "NOUN"), PartOfSpeech: "noun", RestoreLabel: "Restore " + lemmadisplay.Format("de", "haus", "NOUN") + " (noun)"}, rows[0])
	assert.Equal(t, studyDiscardRow{ID: "d-2", Headword: "ins gras beissen", PartOfSpeech: "idiom", RestoreLabel: "Restore ins gras beissen (idiom)"}, rows[1])

	t.Run("an empty list has no rows", func(t *testing.T) {
		empty := &Handler{services: Services{Store: StoreDependencies{Study: discardListStore{}}}}
		rows, err := empty.studyDiscardRows(t.Context(), "owner", "de")
		require.NoError(t, err)
		assert.Empty(t, rows)
	})
	t.Run("a failed read", func(t *testing.T) {
		failure := errors.New("database unavailable")
		failed := &Handler{services: Services{Store: StoreDependencies{Study: discardListStore{err: failure}}}}
		_, err := failed.studyDiscardRows(t.Context(), "owner", "de")
		require.ErrorIs(t, err, failure)
	})
}

// A Marked known row is not a Discarded item: the Corpus list skips it
// (ADR 0206 §11).
func TestStudyDiscardRowsSkipMarkedKnownRows(t *testing.T) {
	t.Parallel()
	study := discardListStore{discards: []domain.StudyDiscard{
		{ID: "d-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Disposition: domain.StudyDiscardDiscarded},
		{ID: "m-1", StudyItem: domain.WordItem("de", "buch", "NOUN", ""), Disposition: domain.StudyDiscardMarkedKnown},
	}}
	h := &Handler{services: Services{Store: StoreDependencies{Study: study}}}

	rows, err := h.studyDiscardRows(t.Context(), "owner", "de")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "d-1", rows[0].ID)
}
