package webapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudySessionHelpersNameTheirParts(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Noun", capitalized("noun"))
	assert.Empty(t, capitalized(""))
	assert.Equal(t, "The highlighted word isn't Krieg", studyReportWordLabel("Krieg"))
	assert.Equal(t, "The highlighted word is a different word here", studyReportWordLabel(" "))
}

func renderStudyPage(t *testing.T, view studyPageView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyPage(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	return body.String()
}

func studySessionCardView() studyPageView {
	return studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Card: &studyCardView{
			Before: "Die Männer fielen im ", Target: "Krieg", After: ".", Marked: true,
			ShowAnswer: true, Headword: "Krieg", Gloss: "war", Translation: "The men fell in the war.", PartOfSpeech: "Noun",
			ProgressID: "p-1", MaterialID: "m-1", Introduction: true,
			DiscardLabel: "Discard Krieg (noun) everywhere", DiscardName: "Krieg", DiscardPartOfSpeech: "noun",
			MarkKnownLabel: "Mark Krieg (noun) as known for recognition everywhere", MarkKnownName: "Krieg", MarkKnownPartOfSpeech: "noun",
		},
	}
}

// A Study session no longer shows the reviews waiting for a new sentence after
// a correction above the card; the Study details page carries that line.
func TestStudySessionOmitsTheReintroducingLineAboveTheCard(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Reintroducing = 1
	view.Remaining = 1
	view.Forecast = 2
	var body bytes.Buffer
	require.NoError(t, StudySession("csrf", view).Render(t.Context(), &body))
	page := body.String()

	t.Run("the reintroducing line is absent", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "study-reintroducing")
		require.NotContains(t, page, "waiting for a new sentence after a correction")
	})
	t.Run("the reviews left and the forecast stay in the header", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "1 review left today.")
		require.Contains(t, page, "About 2 reviews tomorrow")
	})
}

func TestStudyQuestionPageRendersTheAnswerSideHidden(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Card.ShowAnswer = false
	view.Card.EncounterLine = "Met 3× in your reading · last 2 days ago"
	view.Card.FromTitle = "Study reading"
	view.Card.FromLanguage = "de"
	page := renderStudyPage(t, view)

	t.Run("the card's back is rendered hidden", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-card__back" data-study-answer hidden>`)
	})
	t.Run("the answer-side actions are rendered hidden", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
	})
	t.Run("the encounter line is rendered hidden", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `data-study-encounters>Met 3× in your reading · last 2 days ago`)
	})
	t.Run("the source Book line is rendered hidden", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `data-study-context-source>From <em lang="de">Study reading</em>`)
	})
	t.Run("the reveal form is marked for the script", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `data-study-reveal-form`)
	})
	t.Run("the reveal form requests the answer side", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `name="answer" value="1"`)
	})
	t.Run("the reveal form offers Show answer", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "Show answer")
	})
}

func TestStudyAnswerPageRevealsTheSameAnswerSideWithoutTheRevealForm(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())

	t.Run("the card's back is revealed", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-card__back" data-study-answer>`)
	})
	t.Run("the answer-side actions are revealed", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer>`)
	})
	t.Run("no answer region stays hidden", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "data-study-answer hidden")
	})
	t.Run("there is no reveal form", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "data-study-reveal-form")
	})
	t.Run("no Show answer form is offered", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Show answer")
	})
}

func TestStudyCardShowsASourceLineOnlyWhenTheBookIsKnown(t *testing.T) {
	t.Parallel()
	t.Run("a card without a source Book shows no From line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		require.NotContains(t, page, "data-study-context-source")
	})
	t.Run("a word card names its Book", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.FromTitle = "Study reading"
		view.Card.FromLanguage = "de"
		page := renderStudyPage(t, view)
		require.Contains(t, page, `data-study-context-source>From <em lang="de">Study reading</em>`)
	})
	t.Run("an Idiom card names its Book", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.Idiom = true
		view.Card.FromTitle = "Study reading"
		view.Card.FromLanguage = "de"
		page := renderStudyPage(t, view)
		require.Contains(t, page, `data-study-context-source>From <em lang="de">Study reading</em>`)
	})
}

func TestLoadCardSourceLeavesAnUnknownBookNameless(t *testing.T) {
	t.Parallel()
	t.Run("a card with no Book has no source", func(t *testing.T) {
		t.Parallel()
		face := cardFace{}
		h := &Handler{services: Services{Store: StoreDependencies{MyBooks: fixtures.NewStore()}}}
		h.loadCardSource(t.Context(), fixtures.OwnerID, "de", "", &face)
		require.Empty(t, face.FromTitle)
	})
	t.Run("a Book no longer in Reading has no source", func(t *testing.T) {
		t.Parallel()
		face := cardFace{}
		h := &Handler{services: Services{Store: StoreDependencies{MyBooks: fixtures.NewStore()}}}
		h.loadCardSource(t.Context(), fixtures.OwnerID, "de", "missing-book", &face)
		require.Empty(t, face.FromTitle)
	})
	t.Run("a failed Book read leaves the card nameless", func(t *testing.T) {
		t.Parallel()
		face := cardFace{}
		h := &Handler{services: Services{Store: StoreDependencies{MyBooks: stubBookDetailStore{err: errors.New("database down")}}}}
		h.loadCardSource(t.Context(), fixtures.OwnerID, "de", fixtures.BookID, &face)
		require.Empty(t, face.FromTitle)
	})
	t.Run("a Book with no language falls back to the Study language", func(t *testing.T) {
		t.Parallel()
		face := cardFace{}
		h := &Handler{services: Services{Store: StoreDependencies{MyBooks: stubBookDetailStore{
			detail: domain.MyBook{Book: domain.Book{Title: "Untitled"}},
		}}}}
		h.loadCardSource(t.Context(), fixtures.OwnerID, "de", fixtures.BookID, &face)
		require.Equal(t, "Untitled", face.FromTitle)
		require.Equal(t, "de", face.FromLanguage)
	})
}

// stubBookDetailStore answers loadCardSource's Book read, keeping every other
// MyBooks method from the embedded interface unused.
type stubBookDetailStore struct {
	MyBooksStore
	detail domain.MyBook
	err    error
}

func (s stubBookDetailStore) GetBookDetail(context.Context, string, string) (domain.MyBook, error) {
	return s.detail, s.err
}

func TestStudyIntroductionCardOffersOnlyAgainAndGotIt(t *testing.T) {
	t.Parallel()
	for name, idiom := range map[string]bool{"word": false, "idiom": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := studySessionCardView()
			view.Card.Idiom = idiom
			page := renderStudyPage(t, view)
			assert.Contains(t, page, `class="study-grade study-grade--again"`)
			assert.Contains(t, page, `class="study-grade study-grade--got-it"`)
			assert.Equal(t, 2, strings.Count(page, `<button class="study-grade `), "the revealed introduction offers exactly Again and Got it")
			assert.NotContains(t, page, "Already known")
			assert.NotContains(t, page, `action="/study/already-known"`)
			assert.NotContains(t, page, `data-study-key="3"`)
		})
	}
}

// The Study session shows only the card and actionable receipts: reviews
// waiting for their first sentence no longer sit above the card, while the
// header keeps reviews left today and tomorrow's forecast.
func TestStudySessionDropsReviewsWaitingForTheirFirstSentence(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.FirstMaterial = 9
	view.Remaining = 2
	view.Forecast = 3
	page := renderStudyPage(t, view)

	t.Run("the first-material line is gone", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `study-preparing`)
		require.NotContains(t, page, "waiting for their sentences to be prepared")
	})
	t.Run("reviews left today and the forecast stay in the header", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, studyRemainingText(2))
		require.Contains(t, page, studyForecastText(3))
	})
}

func TestStudySessionIsAFocusLayoutWithTwoGrades(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())

	assert.NotContains(t, page, `aria-label="Primary navigation"`, "the card flow has no main navigation")
	assert.Contains(t, page, `class="skip-link" href="#main-content"`)
	assert.Contains(t, page, `<main id="main-content" class="study-session"`)
	assert.Contains(t, page, `href="/study">`, "End session goes back to Study")
	assert.Contains(t, page, `<div class="study-session-header__spacer" aria-hidden="true"></div>`, "the header keeps its flexible spacer before the right-side controls")
	assert.Contains(t, page, "End session")
	assert.NotContains(t, page, `role="progressbar"`, "a Today card has no batch progress")
	assert.NotContains(t, page, "Already known", "Already known is retired")
	assert.NotContains(t, page, `data-study-key="3"`, "no third grade key is rendered")

	assert.Contains(t, page, `Die Männer fielen im <mark class="study-card__target">Krieg</mark>.</p>`, "no space is added around the marked word")
	assert.Contains(t, page, `role="group" aria-label="How did it go?"`)
	for key, label := range map[string]string{"1": "Again", "2": "Got it"} {
		assert.Contains(t, page, `data-study-key="`+key+`"`)
		assert.Contains(t, page, `<kbd class="study-key">`+key+`</kbd>`)
		assert.Contains(t, page, label)
	}
	assert.Contains(t, page, `<span>Never study <strong lang="de">Krieg</strong> (noun)<span class="sr-only"> everywhere</span>`)
	assert.Contains(t, page, `<details class="study-more" id="study-more" data-study-more>`)
	assert.Contains(t, page, `<summary class="study-more__summary" data-study-key="m">More <kbd class="study-key">M</kbd></summary>`)
	assert.Contains(t, page, `<summary class="study-quiet">Report Krieg (noun)</summary>`)
	assert.Contains(t, page, "The highlighted word isn&#39;t Krieg")
	assert.Contains(t, page, `data-study-report-cancel hidden`, "Cancel needs the script, so it starts hidden")
	assert.Contains(t, page, `<dd class="study-card__pos">Noun</dd>`)
	assert.Contains(t, page, `src="/static/study.js"`)
}

func TestStudyWordCardShowsItsSentenceAsSourceLines(t *testing.T) {
	t.Parallel()
	for _, showAnswer := range []bool{false, true} {
		t.Run(fmt.Sprintf("show answer %t", showAnswer), func(t *testing.T) {
			t.Parallel()

			t.Run("one block per source line", func(t *testing.T) {
				t.Parallel()
				page := studyWordCardPage(t, "Der Geist\nist leicht.", "Geist", showAnswer)
				require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`), "one block per source line")
			})

			t.Run("the target keeps its own source line", func(t *testing.T) {
				t.Parallel()
				page := studyWordCardPage(t, "Der Geist\nist leicht.", "Geist", showAnswer)
				require.Contains(t, page, `<span class="study-card__source-line">Der <mark class="study-card__target">Geist</mark></span>`)
				require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
				require.Equal(t, 1, strings.Count(page, `<mark class="study-card__target">Geist</mark>`), "one highlighted target on the correct line")
			})
		})
	}

	t.Run("an unmarked multi-line card renders its whole sentence as source lines", func(t *testing.T) {
		t.Parallel()
		page := studyWordCardPage(t, "Der Geist\nist leicht.", "", true)

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`))
		require.Contains(t, page, `<span class="study-card__source-line">Der Geist</span>`)
		require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
		require.NotContains(t, page, `class="study-card__target"`)
	})

	t.Run("a no-break card with a target keeps the shipped inline markup exactly", func(t *testing.T) {
		t.Parallel()
		page := studyWordCardPage(t, "Die Männer fielen im Krieg.", "Krieg", true)

		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Die Männer fielen im <mark class="study-card__target">Krieg</mark>.</p>`)
		require.NotContains(t, page, `class="study-card__source-line"`)
	})

	t.Run("a no-break card without a target keeps the shipped inline markup exactly", func(t *testing.T) {
		t.Parallel()
		page := studyWordCardPage(t, "Die Männer fielen im Krieg.", "", true)

		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Die Männer fielen im Krieg.</p>`)
		require.NotContains(t, page, `class="study-card__source-line"`)
	})
}

// studyWordCardPage renders Today's word card with the given sentence and
// target.
func studyWordCardPage(t *testing.T, sentence, target string, showAnswer bool) string {
	t.Helper()
	view := studySessionCardView()
	view.Card.Before, view.Card.Target, view.Card.After, view.Card.Marked = markTarget(sentence, target)
	view.Card.ShowAnswer = showAnswer
	return renderStudyPage(t, view)
}

// requireSentenceMarkup requires the page's first card sentence paragraph to
// equal want exactly, so leading whitespace inside the element cannot pass.
func requireSentenceMarkup(t *testing.T, page, want string) {
	t.Helper()
	const open = `<p class="study-card__sentence"`
	start := strings.Index(page, open)
	require.GreaterOrEqual(t, start, 0, "the card sentence paragraph is present")
	end := strings.Index(page[start:], "</p>")
	require.GreaterOrEqual(t, end, 0, "the card sentence paragraph is closed")
	require.Equal(t, want, page[start:start+end+len("</p>")])
}

func TestStudySessionShowsTheRemainingReviewsOnAReview(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Remaining = 7
	view.Card.Introduction, view.Card.ShowAnswer = false, false
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `role="progressbar"`)
	assert.Contains(t, page, `<span id="study-remaining">7 reviews left today.</span>`)
	assert.Contains(t, page, `data-study-key="Space"`)
	assert.Contains(t, page, "Show answer")
	assert.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.Contains(t, page, `data-study-key="1"`, "the grades are rendered hidden until Show answer")
}

// A focused Study session shows the card without a held-words line; the count
// lives on the Study details page (ADR 0195 §2).
func TestStudySessionDoesNotShowHeldWords(t *testing.T) {
	t.Parallel()
	view := studySessionCardView()
	view.Remaining = 3
	view.Forecast = 2
	view.Held = 2
	var body bytes.Buffer
	require.NoError(t, StudySession("csrf", view).Render(t.Context(), &body))
	page := body.String()

	t.Run("the held line is absent", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `id="study-held"`)
		require.NotContains(t, page, "held because you reported")
	})
	t.Run("reviews left today and the forecast stay in the header", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<span id="study-remaining">`+studyRemainingText(3)+`</span>`)
		require.Contains(t, page, `id="study-forecast"`)
		require.Contains(t, page, studyForecastText(2))
	})
}

// A focused session shows only the card and its actionable receipts in the
// focus layout header; the first-material, reintroducing and held lines stay
// off it and idle Today keeps all three (spec #4279).
func TestStudySessionOverTheFixtureStoreShowsOnlyHeaderAndReceipts(t *testing.T) {
	t.Parallel()

	t.Run("a focused session drops the waiting and held status lines", func(t *testing.T) {
		t.Parallel()
		h, cookies, store, now := studyWaitingAndHeldFixture(t, domain.StudyStatusAcquiring)
		response := getAs(t, h, "/de/study", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		require.Contains(t, page, `<main id="main-content" class="study-session"`, "the card flow is the focus layout")
		plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
		require.NoError(t, err)
		require.Positive(t, plan.Remaining(), "a card is planned")
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		require.Len(t, reports, 1, "the held report stays open")
		forecast, err := store.StudyReviewForecast(t.Context(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)

		for _, line := range []struct{ name, id, text string }{
			{"the first-material line is absent", `id="study-preparing"`, studyFirstMaterialText(1)},
			{"the reintroducing line is absent", `id="study-reintroducing"`, studyReintroducingText(1)},
			{"the held line is absent", `id="study-held"`, studyHeldText(1)},
		} {
			t.Run(line.name, func(t *testing.T) {
				t.Parallel()
				require.NotContains(t, page, line.id)
				require.NotContains(t, page, line.text)
			})
		}
		t.Run("reviews left today stay in the header", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, `<span id="study-remaining">`+studyRemainingText(plan.Remaining())+`</span>`)
		})
		t.Run("tomorrow's forecast stays in the header", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, `id="study-forecast"`)
			require.Contains(t, page, studyForecastText(forecast))
		})
	})

	t.Run("an idle Today page keeps the three status lines", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := studyWaitingAndHeldFixture(t, domain.StudyStatusMaintaining)
		response := getAs(t, h, "/de/study", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		require.NotContains(t, page, `id="study-card-heading"`, "no card keeps the ordinary page")
		for _, line := range []struct{ name, want string }{
			{"reviews waiting for their first sentence", `<p id="study-preparing" class="study-status">` + studyFirstMaterialText(1) + `</p>`},
			{"reviews waiting after a correction", `<p id="study-reintroducing" class="study-status">` + studyReintroducingText(1) + `</p>`},
			{"held words", `<p id="study-held" class="study-status">` + studyHeldText(1) + `</p>`},
		} {
			t.Run(line.name, func(t *testing.T) {
				t.Parallel()
				require.Contains(t, page, line.want)
			})
		}
	})

	t.Run("a focused session keeps a discard's Undo receipt", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 2, clock.Now())
		seedFixtureDueReviewOccurrence(store, "fixture-due-1")
		progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		require.Len(t, progress, 2)
		response := readingTestRequest(t, h, "/study/discards", discardCardForm(progress[0], csrf), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		require.Contains(t, location, "/de/study?discarded=")
		page := getAs(t, h, location, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		require.Contains(t, body, `<main id="main-content" class="study-session"`, "a card remains in the focus layout")
		require.Contains(t, body, `id="study-discarded"`)
		require.Contains(t, body, `id="study-discarded-undo"`)
	})

	t.Run("a focused session keeps the Production-choice Undo receipt", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedPoetryStudyCard(fixtures.OwnerID, clock.Now())
		card := onlyDueStudyWord(t, store)
		putStudyWordInProductionBand(store, card.StudyItem)
		response := readingTestRequest(t, h, "/study/production/choices", productionChoiceFormFor(card.ID, csrf, "exclude", "recognition"), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		location := response.Header().Get("Location")
		_, token := locationToken(t, location)
		require.NotEmpty(t, token)
		page := getAs(t, h, location, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		require.Contains(t, body, `<main id="main-content" class="study-session"`, "the card remains in the focus layout")
		require.Contains(t, body, `id="study-production-choice-undo"`)
		require.Contains(t, body, `name="undo_token" value="`+token+`"`)
	})
}

// studyWaitingAndHeldFixture builds a fixture session whose German progress
// has one due review awaiting its first material, one due review awaiting a
// new sentence after a correction, and one word held by an open Wrong-word
// report.
func studyWaitingAndHeldFixture(t *testing.T, status domain.StudyStatus) (http.Handler, []*http.Cookie, *fixtures.Store, time.Time) {
	t.Helper()
	var store *fixtures.Store
	h, cookies, _, _, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store = base
		if status != domain.StudyStatusAcquiring {
			require.NoError(t, base.SetStudyStatusAndReplan(t.Context(), fixtures.OwnerID, "de", status, services.Clock()))
			// The status change makes no plan by itself; seed an empty plan
			// under that status before the cards arrive so Today stays idle.
			_, err := base.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", services.Clock())
			require.NoError(t, err)
		}
		firstID := base.SeedDueRecognitionCard(fixtures.OwnerID, domain.WordItem("de", "buch", "NOUN", ""), studyReviewMaterial("buch", "Buch"), services.Clock())
		secondID := base.SeedDueRecognitionCard(fixtures.OwnerID, domain.WordItem("de", "tisch", "NOUN", ""), studyReviewMaterial("tisch", "Tisch"), services.Clock())
		base.SeedPoetryStudyCard(fixtures.OwnerID, services.Clock())
		progress, err := base.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
		require.NoError(t, err)
		superseded := map[string]bool{}
		for _, word := range progress {
			if word.ID == firstID || word.ID == secondID {
				superseded[word.MaterialID] = true
			}
		}
		require.Len(t, superseded, 2, "both seeded reviews have material")
		for materialID := range superseded {
			require.NoError(t, base.SupersedeStudyMaterial(t.Context(), fixtures.OwnerID, materialID))
		}
		services.Store.Study = awaitingFirstMaterialStore{StudyStore: base, progressID: firstID}
	})
	require.NotNil(t, store)
	seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	return h, cookies, store, clock.Now()
}

// studyReviewMaterial is the ready material for a seeded due review.
func studyReviewMaterial(lemma, targetWord string) domain.StudyMaterialReadyContent {
	return domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 1, TokenOrdinal: 1, Sentence: "Hier steht " + targetWord + " im Satz.",
		TargetWord: targetWord, Gloss: "the meaning of " + lemma,
		SentenceTranslation:        "Here " + lemma + " stands in the sentence.",
		SentenceTranslationTargets: []string{lemma},
	}
}

// awaitingFirstMaterialStore marks one word's progress as awaiting its first
// material, while the fixture store's superseded material marks it
// re-introducing.
type awaitingFirstMaterialStore struct {
	StudyStore
	progressID string
}

func (s awaitingFirstMaterialStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	progress, err := s.StudyStore.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	for i := range progress {
		if progress[i].ID == s.progressID {
			progress[i].AwaitingFirstMaterial = true
		}
	}
	return progress, nil
}
