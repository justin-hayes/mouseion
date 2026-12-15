package webapp

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionChoiceFormFor is the form a Production choice control submits for
// one choice and source.
func productionChoiceFormFor(progressID, csrf, choice, source string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {progressID},
		"choice": {choice}, "source": {source},
	}
}

// locationToken parses a redirect's query into the page and its undo token.
func locationToken(t *testing.T, location string) (*url.URL, string) {
	t.Helper()
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	return parsed, parsed.Query().Get(studyProductionChoiceUndoParam)
}

// undoProductionChoiceForm is the form the Undo offer submits.
func undoProductionChoiceForm(csrf, token string) url.Values {
	return url.Values{"csrf_token": {csrf}, "language": {"de"}, "undo_token": {token}}
}

// tamperedSignature flips one significant bit of a token's decoded signature,
// so the Base64 text may change without relying on an unused trailing bit.
func tamperedSignature(t *testing.T, token string) string {
	t.Helper()
	payloadPart, signaturePart, found := strings.Cut(token, ".")
	require.True(t, found)
	signature, err := base64.RawURLEncoding.DecodeString(signaturePart)
	require.NoError(t, err)
	require.NotEmpty(t, signature)
	signature[0] ^= 0x01
	return payloadPart + "." + base64.RawURLEncoding.EncodeToString(signature)
}

// putStudyWordInProductionBand states a German word's Zipf value in the
// Production band on the fixture store, so its recognition card offers Don't
// practise producing.
func putStudyWordInProductionBand(store *fixtures.Store, item domain.StudyItem) {
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language != "de" {
			return domain.StudyFrequencyTableFor(language)
		}
		return domain.StudyFrequencyTable{item.CanonicalLemma: 4.2}
	})
}

// TestStudyProductionUndoTokenRoundTripsAndRejectsTampering checks the signed
// token carries the owner, language, row, exact updated_at and previous choice
// and refuses a modified payload or signature.
func TestStudyProductionUndoTokenRoundTripsAndRejectsTampering(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	updatedAt := time.Date(2026, 11, 25, 9, 0, 0, 123456789, time.UTC)
	chosenAt := updatedAt.Add(-time.Hour)
	change := domain.StudyProductionChoiceChange{
		Current: domain.StudyProductionChoiceRecord{
			ID: "choice-1", OwnerID: "owner-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
			Choice: domain.StudyProductionExclude, UpdatedAt: updatedAt,
		},
		PreviousChoice: domain.StudyProductionInclude, PreviousChosenAt: chosenAt,
	}

	t.Run("signs and verifies a previous choice", func(t *testing.T) {
		t.Parallel()
		token, err := h.signStudyProductionChoiceUndo("owner-1", "DE", change)
		require.NoError(t, err)
		owner, language, receipt, ok := h.verifyStudyProductionChoiceUndoToken(token)
		require.True(t, ok)
		assert.Equal(t, "owner-1", owner)
		assert.Equal(t, "de", language)
		assert.Equal(t, "choice-1", receipt.ID)
		assert.True(t, updatedAt.Equal(receipt.ExpectedUpdatedAt), "the exact updated_at survives")
		assert.Equal(t, domain.StudyProductionInclude, receipt.PreviousChoice)
		assert.True(t, chosenAt.Equal(receipt.PreviousChosenAt), "the exact previous chosen_at survives")
	})
	t.Run("signs a receipt with no previous choice", func(t *testing.T) {
		t.Parallel()
		none := change
		none.PreviousChoice, none.PreviousChosenAt = "", time.Time{}
		token, err := h.signStudyProductionChoiceUndo("owner-1", "de", none)
		require.NoError(t, err)
		_, _, receipt, ok := h.verifyStudyProductionChoiceUndoToken(token)
		require.True(t, ok)
		assert.Empty(t, receipt.PreviousChoice)
		assert.True(t, receipt.PreviousChosenAt.IsZero())
	})
	t.Run("tampering and malformed tokens are refused", func(t *testing.T) {
		t.Parallel()
		token, err := h.signStudyProductionChoiceUndo("owner-1", "de", change)
		require.NoError(t, err)
		for name, bad := range map[string]string{
			"empty":              "",
			"no dot":             "onlypayload",
			"extra dot":          token + ".x",
			"modified payload":   "x" + token,
			"modified signature": tamperedSignature(t, token),
			"bad base64":         "!!!.!!!",
		} {
			_, _, _, ok := h.verifyStudyProductionChoiceUndoToken(bad)
			assert.False(t, ok, name)
		}
		// Another Handler has its own process-local key and refuses the token.
		other := &Handler{}
		_, _, _, ok := other.verifyStudyProductionChoiceUndoToken(token)
		assert.False(t, ok, "a token signed with another key is refused")
	})
}

// TestStudyProductionChoiceExcludeRedirectsAndUndoes drives exclude from a
// recognition card, its undo offer and Undo over HTTP, and checks a same-value
// repeat neither issues a new offer nor consumes the earlier one.
func TestStudyProductionChoiceExcludeRedirectsAndUndoes(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	putStudyWordInProductionBand(store, card.StudyItem)

	response := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	assert.Equal(t, "/de/study", parsed.Path)
	assert.Equal(t, "1", parsed.Query().Get("answer"))
	require.NotEmpty(t, token)
	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, map[domain.StudyItem]domain.StudyProductionChoice{card.StudyItem: domain.StudyProductionExclude}, choices)

	// A same-value repeat changes nothing and carries no new undo offer.
	repeat := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
	require.Equal(t, http.StatusSeeOther, repeat.Code)
	assert.Equal(t, "/de/study?answer=1", repeat.Header().Get("Location"), "a no-op exclude issues no undo token")

	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	require.Contains(t, page, `id="study-production-choice-undo"`)
	require.Contains(t, page, `action="/study/production/choices/undo"`)
	require.Contains(t, page, `name="undo_token" value="`+token+`"`)
	require.Contains(t, page, "Stopped practising producing")
	require.Contains(t, page, `id="study-production-choice-undo-button"`)

	// The earlier offer still works, and Undo deletes the row.
	undo := readingTestRequest(t, h, "/study/production/choices/undo", undoProductionChoiceForm(csrf, token), cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, "/de/study", undo.Header().Get("Location"))
	choices, err = store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, choices, "Undo deletes a choice with no previous choice")
	assert.NotContains(t, getAs(t, h, "/de/study", cookies).Body.String(), `id="study-production-choice-undo"`)
}

// TestStudyProductionChoiceExcludeFromProductionRestoresIncludeOnUndo proves a
// Production card's exclude returns to Keep going with an undo token, restores
// the earlier include, and preserves the card and answer hidden fields on the
// Undo redirect.
func TestStudyProductionChoiceExcludeFromProductionRestoresIncludeOnUndo(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)

	include := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "include", "recognition"), cookies)
	require.Equal(t, http.StatusSeeOther, include.Code)

	form := productionChoiceFormFor(card.ID, csrf, "exclude", "production")
	form.Set("keep-going", "1")
	response := readingTestRequest(t, h, "/study/production/choices", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, token := locationToken(t, response.Header().Get("Location"))
	assert.Equal(t, "/de/study/keep-going", parsed.Path)
	assert.Empty(t, parsed.Query().Get("answer"), "a Production form does not reveal a recognition card")
	require.NotEmpty(t, token)

	undoForm := undoProductionChoiceForm(csrf, token)
	undoForm.Set("keep-going", "1")
	undoForm.Set("answer", "1")
	undoForm.Set("card", card.ID)
	undoForm.Set("production", "1")
	undoForm.Set("context_kind", "review-context")
	undoForm.Set("context_id", "ctx-1")
	undo := readingTestRequest(t, h, "/study/production/choices/undo", undoForm, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	undoURL, err := url.Parse(undo.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/de/study/keep-going", undoURL.Path)
	assert.Equal(t, "1", undoURL.Query().Get("answer"))
	assert.Equal(t, card.ID, undoURL.Query().Get("card"))
	assert.Equal(t, "1", undoURL.Query().Get("production"))
	assert.Equal(t, "review-context", undoURL.Query().Get("context_kind"))
	assert.Equal(t, "ctx-1", undoURL.Query().Get("context_id"))
	choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, map[domain.StudyItem]domain.StudyProductionChoice{card.StudyItem: domain.StudyProductionInclude}, choices, "Undo restores include")
}

// TestStudyProductionChoiceUndoRefusesInvalidRequests checks CSRF, language,
// invalid token, stale token and store errors on the Undo endpoint.
func TestStudyProductionChoiceUndoRefusesInvalidRequests(t *testing.T) {
	t.Parallel()
	t.Run("forged CSRF and missing language", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		putStudyWordInProductionBand(store, card.StudyItem)
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
		_, token := locationToken(t, response.Header().Get("Location"))

		forged := undoProductionChoiceForm("forged", token)
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/production/choices/undo", forged, cookies).Code)

		missingLanguage := undoProductionChoiceForm(csrf, token)
		missingLanguage.Del("language")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/production/choices/undo", missingLanguage, cookies).Code)
	})
	t.Run("invalid and stale tokens redirect without changing the choice", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		putStudyWordInProductionBand(store, card.StudyItem)
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
		_, token := locationToken(t, response.Header().Get("Location"))

		for name, badToken := range map[string]string{
			"empty":    "",
			"invalid":  "not-a-token",
			"tampered": token + "x",
		} {
			form := undoProductionChoiceForm(csrf, badToken)
			reply := readingTestRequest(t, h, "/study/production/choices/undo", form, cookies)
			assert.Equal(t, http.StatusSeeOther, reply.Code, name)
			assert.Equal(t, "/de/study", reply.Header().Get("Location"), name)
		}
		choices, err := store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, domain.StudyProductionExclude, choices[card.StudyItem], "an invalid token changes nothing")

		// A newer effective choice makes the old token stale.
		include := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "include", "recognition"), cookies)
		require.Equal(t, http.StatusSeeOther, include.Code)
		stale := readingTestRequest(t, h, "/study/production/choices/undo", undoProductionChoiceForm(csrf, token), cookies)
		require.Equal(t, http.StatusSeeOther, stale.Code)
		choices, err = store.ListStudyProductionChoices(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		assert.Equal(t, domain.StudyProductionInclude, choices[card.StudyItem], "a stale token leaves the newer choice standing")
	})
	t.Run("a store failure is a server error", func(t *testing.T) {
		t.Parallel()
		var wrapper *productionChoiceUndoErrorStore
		var innerStore *fixtures.Store
		h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			inner, ok := services.Store.Study.(*fixtures.Store)
			require.True(t, ok)
			innerStore = inner
			inner.SeedDueStudyReviews(fixtures.OwnerID, 1, services.Clock())
			card := onlyDueStudyWord(t, inner)
			putStudyWordInProductionBand(inner, card.StudyItem)
			wrapper = &productionChoiceUndoErrorStore{StudyStore: inner}
			services.Store.Study = wrapper
		})
		card := onlyDueStudyWord(t, innerStore)
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
		_, token := locationToken(t, response.Header().Get("Location"))
		wrapper.undoErr = errors.New("database down")
		reply := readingTestRequest(t, h, "/study/production/choices/undo", undoProductionChoiceForm(csrf, token), cookies)
		assert.Equal(t, http.StatusInternalServerError, reply.Code)
	})
}

// productionChoiceUndoErrorStore answers Production choice Undo calls with a
// fixed error, so the handler and offer-load error branches are tested.
type productionChoiceUndoErrorStore struct {
	StudyStore
	undoErr     error
	undoableErr error
}

func (s *productionChoiceUndoErrorStore) StudyProductionChoiceUndoable(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	if s.undoableErr != nil {
		return domain.StudyProductionChoiceRecord{}, false, s.undoableErr
	}
	return s.StudyStore.StudyProductionChoiceUndoable(ctx, owner, language, receipt)
}

func (s *productionChoiceUndoErrorStore) UndoStudyProductionChoice(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error {
	if s.undoErr != nil {
		return s.undoErr
	}
	return s.StudyStore.UndoStudyProductionChoice(ctx, owner, language, receipt, now)
}

// TestStudyProductionChoiceUndoOfferLoadsAndRefuses checks the Undo offer names
// the word, matches the learner and language, and returns store errors.
func TestStudyProductionChoiceUndoOfferLoadsAndRefuses(t *testing.T) {
	t.Parallel()
	updatedAt := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	record := domain.StudyProductionChoiceRecord{
		ID: "choice-1", OwnerID: "owner", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Choice: domain.StudyProductionExclude, UpdatedAt: updatedAt,
	}
	sign := func(t *testing.T, h *Handler) string {
		t.Helper()
		token, err := h.signStudyProductionChoiceUndo("owner", "de", domain.StudyProductionChoiceChange{Current: record})
		require.NoError(t, err)
		return token
	}

	t.Run("no token", func(t *testing.T) {
		t.Parallel()
		view := &studyPageView{Language: "de"}
		h := &Handler{}
		require.NoError(t, h.loadStudyProductionChoiceUndo(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), "owner", view))
		assert.Nil(t, view.ProductionChoiceUndo)
	})
	t.Run("invalid token", func(t *testing.T) {
		t.Parallel()
		view := &studyPageView{Language: "de"}
		h := &Handler{}
		require.NoError(t, h.loadStudyProductionChoiceUndo(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?production-undo=bad", nil), "owner", view))
		assert.Nil(t, view.ProductionChoiceUndo)
	})
	t.Run("another learner or language", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: undoOfferStore{record: record, undoable: true}}}}
		token := sign(t, h)
		for name, tc := range map[string]struct {
			target, owner, language string
		}{
			"learner":  {"/de/study?production-undo=" + token, "other", "de"},
			"language": {"/it/study?production-undo=" + token, "owner", "it"},
		} {
			view := &studyPageView{Language: tc.language}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.target, nil)
			require.NoError(t, h.loadStudyProductionChoiceUndo(r, tc.owner, view))
			assert.Nil(t, view.ProductionChoiceUndo, name)
		}
	})
	t.Run("an undoable offer names the word and preserves the rendered card", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: undoOfferStore{record: record, undoable: true}}}}
		token := sign(t, h)
		view := &studyPageView{
			Language: "de", KeepGoing: true,
			Card: &studyCardView{ProgressID: "p-1"},
		}
		view.Card.ShowAnswer = true
		// The incoming URL named another card and answer: the rendered card wins.
		target := "/de/study/keep-going?card=stale&production=1&context_kind=review-context&context_id=ctx-1&production-undo=" + token
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, h.loadStudyProductionChoiceUndo(r, "owner", view))
		require.NotNil(t, view.ProductionChoiceUndo)
		assert.Equal(t, token, view.ProductionChoiceUndo.Token)
		assert.Equal(t, "Haus (noun)", view.ProductionChoiceUndo.Name)
		assert.True(t, view.ProductionChoiceUndo.Answer)
		assert.Equal(t, "p-1", view.ProductionChoiceUndo.Card)
		assert.False(t, view.ProductionChoiceUndo.Production)
		assert.Empty(t, view.ProductionChoiceUndo.ContextKind)
		assert.Empty(t, view.ProductionChoiceUndo.ContextID)
	})
	t.Run("a rendered Production card preserves its sentence", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: undoOfferStore{record: record, undoable: true}}}}
		token := sign(t, h)
		view := &studyPageView{
			Language: "de", KeepGoing: true,
			Production: &studyProductionCardView{
				ProgressID:  "p-2",
				ContextKind: "review-context", ContextID: "ctx-2",
			},
		}
		view.Production.ShowAnswer = true
		target := "/de/study/keep-going?card=stale&production-undo=" + token
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, h.loadStudyProductionChoiceUndo(r, "owner", view))
		require.NotNil(t, view.ProductionChoiceUndo)
		assert.True(t, view.ProductionChoiceUndo.Answer)
		assert.Equal(t, "p-2", view.ProductionChoiceUndo.Card)
		assert.True(t, view.ProductionChoiceUndo.Production)
		assert.Equal(t, "review-context", view.ProductionChoiceUndo.ContextKind)
		assert.Equal(t, "ctx-2", view.ProductionChoiceUndo.ContextID)
	})
	t.Run("Today preserves the rendered card's answer", func(t *testing.T) {
		t.Parallel()
		h := &Handler{services: Services{Store: StoreDependencies{Study: undoOfferStore{record: record, undoable: true}}}}
		token := sign(t, h)
		view := &studyPageView{
			Language: "de",
			Card:     &studyCardView{ProgressID: "p-3"},
		}
		view.Card.ShowAnswer = true
		target := "/de/study?answer=0&production-undo=" + token
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, h.loadStudyProductionChoiceUndo(r, "owner", view))
		require.NotNil(t, view.ProductionChoiceUndo)
		assert.True(t, view.ProductionChoiceUndo.Answer)
		assert.Empty(t, view.ProductionChoiceUndo.Card)
	})
	t.Run("not undoable or another language", func(t *testing.T) {
		t.Parallel()
		for name, store := range map[string]undoOfferStore{
			"not undoable": {record: record, undoable: false},
			"other language": {record: func() domain.StudyProductionChoiceRecord {
				other := record
				other.Language = "it"
				return other
			}(), undoable: true},
		} {
			h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
			token := sign(t, h)
			view := &studyPageView{Language: "de"}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?production-undo="+token, nil)
			require.NoError(t, h.loadStudyProductionChoiceUndo(r, "owner", view))
			assert.Nil(t, view.ProductionChoiceUndo, name)
		}
	})
	t.Run("a failed read is returned", func(t *testing.T) {
		t.Parallel()
		failure := errors.New("database down")
		h := &Handler{services: Services{Store: StoreDependencies{Study: undoOfferStore{err: failure}}}}
		token := sign(t, h)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?production-undo="+token, nil)
		err := h.loadStudyProductionChoiceUndo(r, "owner", &studyPageView{Language: "de"})
		require.ErrorIs(t, err, failure)
	})
}

// undoOfferStore answers StudyProductionChoiceUndoable for the undo offer's
// load test.
type undoOfferStore struct {
	StudyStore
	record   domain.StudyProductionChoiceRecord
	undoable bool
	err      error
}

func (s undoOfferStore) StudyProductionChoiceUndoable(context.Context, string, string, domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	if s.err != nil {
		return domain.StudyProductionChoiceRecord{}, false, s.err
	}
	return s.record, s.undoable, nil
}

// TestStudyProductionChoiceUndoRendersOnEveryPageFlow checks the Undo offer's
// markup and that Today ordinary, Today focused, Keep going session and Keep
// going Done all show it.
func TestStudyProductionChoiceUndoRendersOnEveryPageFlow(t *testing.T) {
	t.Parallel()
	undo := &studyProductionChoiceUndoView{
		Token: "token-1", Name: "Krieg (noun)", Answer: true,
		Card: "p-1", Production: true, ContextKind: "review-context", ContextID: "ctx-1",
	}
	assertUndoForm := func(t *testing.T, page string, keepGoing bool) {
		t.Helper()
		require.Contains(t, page, `id="study-production-choice-undo"`)
		require.Contains(t, page, `class="study-status"`)
		require.Contains(t, page, `role="status"`)
		require.Contains(t, page, `action="/study/production/choices/undo"`)
		require.Contains(t, page, `name="csrf_token" value="csrf"`)
		require.Contains(t, page, `name="language" value="de"`)
		require.Contains(t, page, `name="undo_token" value="token-1"`)
		require.Contains(t, page, `name="answer" value="1"`)
		require.Contains(t, page, "Stopped practising producing Krieg (noun).")
		require.Contains(t, page, `id="study-production-choice-undo-button"`)
		require.Contains(t, page, `class="button button--outline"`)
		require.Contains(t, page, ">Undo</button>")
		if keepGoing {
			require.Contains(t, page, `name="keep-going" value="1"`)
			require.Contains(t, page, `name="card" value="p-1"`)
			require.Contains(t, page, `name="production" value="1"`)
			require.Contains(t, page, `name="context_kind" value="review-context"`)
			require.Contains(t, page, `name="context_id" value="ctx-1"`)
		}
	}

	t.Run("Today ordinary", func(t *testing.T) {
		t.Parallel()
		view := studyPageView{
			Language: "de", LanguageLabel: "German", Available: true, Finished: true,
			ProductionChoiceUndo: undo,
		}
		page := renderStudyPage(t, view)
		assertUndoForm(t, page, false)
		require.NotContains(t, page, `name="keep-going"`, "Today carries no Keep going marker")
	})
	t.Run("Today focused", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.ProductionChoiceUndo = undo
		page := renderStudyPage(t, view)
		assertUndoForm(t, page, false)
	})
	t.Run("Keep going session", func(t *testing.T) {
		t.Parallel()
		view := studyPageView{
			Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true,
			Card:                 &studyCardView{ProgressID: "p-1", MaterialID: "m-1"},
			ProductionChoiceUndo: undo,
		}
		view.Card.Headword, view.Card.Gloss = "Krieg", "war"
		page := renderStudyKeepGoingPage(t, view)
		assertUndoForm(t, page, true)
	})
	t.Run("Keep going Done", func(t *testing.T) {
		t.Parallel()
		view := studyPageView{
			Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true,
			ProductionChoiceUndo: undo,
		}
		page := renderStudyKeepGoingPage(t, view)
		assertUndoForm(t, page, true)
		require.Contains(t, page, "Nothing worth studying now")
	})
}
