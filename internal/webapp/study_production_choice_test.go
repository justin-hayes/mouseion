package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionChoiceForm is the form a recognition card's Practise producing
// control submits.
func productionChoiceForm(progressID, csrf string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID},
		"choice": {"include"}, "source": {"recognition"},
	}
}

// A recognition card offers Practise producing for a word item that does not
// practise production, naming the word and its part of speech; the shared form
// renders Don't practise producing when its choice is exclude. An Idiom or a
// card whose word practises production has no control.
func TestStudyCardRendersTheProductionChoiceControl(t *testing.T) {
	t.Parallel()

	t.Run("Practise producing names the word and posts include", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionInclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-practise-producing"`)
		require.Contains(t, page, `action="/study/production/choices"`)
		require.Contains(t, page, `<input type="hidden" name="choice" value="include">`)
		require.Contains(t, page, `<input type="hidden" name="source" value="recognition">`)
		require.Contains(t, page, `<span>Practise producing <strong lang="de">Krieg</strong> (noun)</span>`)
	})
	t.Run("Don't practise producing posts exclude", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionExclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		require.Contains(t, page, `id="study-dont-practise-producing"`)
		require.Contains(t, page, `<input type="hidden" name="choice" value="exclude">`)
		require.Contains(t, page, `<span>Don't practise producing <strong lang="de">Krieg</strong> (noun)</span>`)
	})
	t.Run("no control when the card has none", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		assert.NotContains(t, page, `id="study-practise-producing"`)
		assert.NotContains(t, page, `id="study-dont-practise-producing"`)
	})
	t.Run("the control shows alone in the secondary actions", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.DiscardLabel, view.Card.DiscardName, view.Card.DiscardPartOfSpeech = "", "", ""
		view.Card.NoReport = true
		view.Card.ProductionChoice = &productionChoiceActionView{
			ProgressID: "p-1", Choice: string(domain.StudyProductionInclude),
			Source: studyProductionChoiceSourceRecognition, Headword: "Krieg", PartOfSpeech: "noun",
		}
		page := renderStudyPage(t, view)
		require.Contains(t, page, `class="study-session__more"`)
		require.Contains(t, page, `id="study-practise-producing"`)
		assert.NotContains(t, page, `class="study-session__separator"`, "no separator stands without a second action")
	})
}

// A malformed or out-of-scope Production choice form records nothing: bad
// fields are a bad request, a forged token is forbidden, and an unknown or
// other-language card is not found.
func TestStudyProductionChoiceRefusesInvalidForms(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

	t.Run("a forged token is refused", func(t *testing.T) {
		form := productionChoiceForm(card.ID, "forged")
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/production/choices", form, cookies).Code)
	})
	for name, mutate := range map[string]func(url.Values){
		"missing progress":        func(f url.Values) { f.Del("progress") },
		"unknown choice":          func(f url.Values) { f.Set("choice", "maybe") },
		"include from Production": func(f url.Values) { f.Set("source", "production") },
		"unknown source":          func(f url.Values) { f.Set("source", "elsewhere") },
		"empty source":            func(f url.Values) { f.Del("source") },
		"exclude from nothing":    func(f url.Values) { f.Set("choice", "exclude"); f.Del("source") },
	} {
		t.Run(name+" is a bad request", func(t *testing.T) {
			form := productionChoiceForm(card.ID, csrf)
			mutate(form)
			assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/production/choices", form, cookies).Code)
		})
	}
	t.Run("another language is not found", func(t *testing.T) {
		form := productionChoiceForm(card.ID, csrf)
		form.Set("language", "it")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/production/choices", form, cookies).Code)
	})
	t.Run("an unknown card is not found", func(t *testing.T) {
		form := productionChoiceForm("00000000-0000-4000-8000-000000000001", csrf)
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/production/choices", form, cookies).Code)
	})

	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, choices, "a refused form records no choice")
}

// An Idiom card gets no Production choice: the handler refuses it and the card
// renders no control.
func TestStudyProductionChoiceRefusesAnIdiom(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	id := store.SeedMatureStudyWord(fixtures.OwnerID, domain.IdiomItem("de", "ins gras"), domain.StudyMaterialReadyContent{
		Sentence: "Er beißt ins gras.", TargetWord: "ins gras", Gloss: "to bite the dust",
		SentenceTranslation: "He bites the dust.", MatchedTokenOrdinals: []int{1, 2},
	}, clock.Now())
	form := productionChoiceForm(id, csrf)
	assert.Equal(t, http.StatusBadRequest, readingTestRequest(t, h, "/study/production/choices", form, cookies).Code)
	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, choices)
}

// A successful Practise producing stores include and returns to the card it came
// from, revealed: Today with answer=1, or Keep going with its marker and card.
func TestStudyProductionChoiceStoresIncludeAndReturnsToTheCard(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

	response := readingTestRequest(t, h, "/study/production/choices", productionChoiceForm(card.ID, csrf), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study?answer=1", response.Header().Get("Location"))
	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, map[domain.StudyItem]domain.StudyProductionChoice{card.StudyItem: domain.StudyProductionInclude}, choices)

	keepGoing := productionChoiceForm(card.ID, csrf)
	keepGoing.Set("keep-going", "1")
	response = readingTestRequest(t, h, "/study/production/choices", keepGoing, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/keep-going?answer=1&card="+card.ID+"&keep-going=1", response.Header().Get("Location"))
}

// A Production choice is refused when its card is not due or no longer offers
// that control for its source, changing nothing.
func TestStudyProductionChoiceRefusesACardNoLongerOffered(t *testing.T) {
	t.Parallel()
	t.Run("a card not due is ignored", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		id := store.SeedMatureStudyWord(fixtures.OwnerID, domain.WordItem("de", "haus", "NOUN", ""), domain.StudyMaterialReadyContent{
			Sentence: "Hier steht das Haus.", TargetWord: "Haus", Gloss: "a building", SentenceTranslation: "Here stands the house.",
		}, clock.Now())
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceForm(id, csrf), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, choicesIn(t, store))
	})
	t.Run("include is not offered on an in-band recognition card", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		putStudyWordInProductionBand(store, card.StudyItem)
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceForm(card.ID, csrf), cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, choicesIn(t, store))
	})
	t.Run("exclude is not offered on an out-of-band recognition card", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		form := productionChoiceFormFor(card.ID, csrf, "exclude", "recognition")
		response := readingTestRequest(t, h, "/study/production/choices", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, choicesIn(t, store))
	})
	t.Run("exclude is not offered on an out-of-band Production card", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		form := productionChoiceFormFor(card.ID, csrf, "exclude", "production")
		form.Set("keep-going", "1")
		response := readingTestRequest(t, h, "/study/production/choices", form, cookies)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, choicesIn(t, store))
	})
}

// choicesIn reads the learner's Production choices in German.
func choicesIn(t *testing.T, store *fixtures.Store) map[domain.StudyItem]domain.StudyProductionChoice {
	t.Helper()
	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	return choices
}

// productionChoiceErrorStore answers SetStudyProductionChoice with a fixed
// error, so the handler's error branches are tested.
type productionChoiceErrorStore struct {
	StudyStore
	err error
}

func (s productionChoiceErrorStore) SetStudyProductionChoice(context.Context, string, string, string, domain.StudyProductionChoice, time.Time) (domain.StudyProductionChoiceChange, error) {
	return domain.StudyProductionChoiceChange{}, s.err
}

// A store refusal is answered as the handler's contract says: an invalid choice
// is a bad request, a missing progress is not found, and any other failure is a
// server error.
func TestStudyProductionChoiceReportsStoreErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"invalid choice", domain.ErrInvalidStudyProductionChoice, http.StatusBadRequest},
		{"not found", domain.ErrNotFound, http.StatusNotFound},
		{"failure", errors.New("database down"), http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var progressID string
			h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
				inner, ok := services.Store.Study.(*fixtures.Store)
				require.True(t, ok)
				inner.SeedDueStudyReviews(fixtures.OwnerID, 1, services.Clock())
				progressID = onlyDueStudyWord(t, inner).ID
				services.Store.Study = productionChoiceErrorStore{StudyStore: inner, err: tc.err}
			})
			response := readingTestRequest(t, h, "/study/production/choices", productionChoiceForm(progressID, csrf), cookies)
			assert.Equal(t, tc.want, response.Code)
		})
	}
}

// A failed choices read is returned, and the choice cache reads the language's
// choices once for the request.
type choiceListStore struct {
	calls int
	err   error
}

func (s *choiceListStore) ListStudyProductionChoices(context.Context, string, string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return map[domain.StudyItem]domain.StudyProductionChoice{
		domain.WordItem("de", "haus", "NOUN", ""): domain.StudyProductionInclude,
	}, nil
}

func TestStudyProductionChoicesSharesOneRequestRead(t *testing.T) {
	t.Parallel()
	store := &choiceListStore{}
	h := &Handler{}
	ctx := withStudyProductionChoicesRead(t.Context(), "owner", "de")
	for range 2 {
		choices, err := h.studyProductionChoices(ctx, store, "owner", "de")
		require.NoError(t, err)
		assert.Equal(t, domain.StudyProductionInclude, choices[domain.WordItem("de", "haus", "NOUN", "")])
	}
	assert.Equal(t, 1, store.calls, "the request reads the language's choices once")

	// Another learner or language, or no cache at all, reads directly.
	_, err := h.studyProductionChoices(ctx, store, "other", "de")
	require.NoError(t, err)
	_, err = h.studyProductionChoices(ctx, store, "owner", "it")
	require.NoError(t, err)
	_, err = h.studyProductionChoices(t.Context(), store, "owner", "de")
	require.NoError(t, err)
	assert.Equal(t, 4, store.calls)

	failing := &choiceListStore{err: errors.New("database down")}
	_, err = h.studyProductionChoices(withStudyProductionChoicesRead(t.Context(), "owner", "de"), failing, "owner", "de")
	require.Error(t, err)
}
