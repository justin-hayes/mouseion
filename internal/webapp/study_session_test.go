package webapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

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
	assert.Empty(t, studySessionLabel(studyPageView{}))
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
			ProgressID: "p-1", MaterialID: "m-1", Introduction: true, AlreadyKnown: true,
			DiscardLabel: "Discard Krieg (noun) everywhere", DiscardName: "Krieg", DiscardPartOfSpeech: "noun",
		},
	}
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

func TestStudySessionIsAFocusLayoutWithThreeGrades(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())

	assert.NotContains(t, page, `aria-label="Primary navigation"`, "the card flow has no main navigation")
	assert.Contains(t, page, `class="skip-link" href="#main-content"`)
	assert.Contains(t, page, `<main id="main-content" class="study-session"`)
	assert.Contains(t, page, `href="/study">`, "End session goes back to Study")
	assert.Contains(t, page, "End session")
	assert.NotContains(t, page, `role="progressbar"`, "a Today card has no batch progress")

	assert.Contains(t, page, `Die Männer fielen im <mark class="study-card__target">Krieg</mark>.</p>`, "no space is added around the marked word")
	assert.Contains(t, page, `role="group" aria-label="How did it go?"`)
	for key, label := range map[string]string{"1": "Again", "2": "Got it", "3": "Already known"} {
		assert.Contains(t, page, `data-study-key="`+key+`"`)
		assert.Contains(t, page, `<kbd class="study-key">`+key+`</kbd>`)
		assert.Contains(t, page, label)
	}
	assert.Contains(t, page, `<span>Never study <strong lang="de">Krieg</strong> (noun)<span class="sr-only"> everywhere</span>`)
	assert.Contains(t, page, "Something wrong with this card?")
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
	view.Card.Introduction, view.Card.AlreadyKnown, view.Card.ShowAnswer = false, false, false
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `role="progressbar"`)
	assert.Contains(t, page, `<span id="study-remaining">7 reviews left today.</span>`)
	assert.Contains(t, page, `data-study-key="Space"`)
	assert.Contains(t, page, "Show answer")
	assert.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.Contains(t, page, `data-study-key="1"`, "the grades are rendered hidden until Show answer")
}

func TestStudyKeepGoingLinkNeedsADoneTodayThatTakesReviews(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		view studyPageView
		want bool
	}{
		{"Done and Acquiring", studyPageView{Available: true, Finished: true, Status: domain.StudyStatusAcquiring}, true},
		{"Done and Maintaining", studyPageView{Available: true, Finished: true, Status: domain.StudyStatusMaintaining}, true},
		{"Done and Paused", studyPageView{Available: true, Finished: true, Status: domain.StudyStatusPaused}, false},
		{"not Done", studyPageView{Available: true, Status: domain.StudyStatusAcquiring}, false},
		{"unavailable", studyPageView{Finished: true, Status: domain.StudyStatusAcquiring}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyKeepGoingLink(tc.view))
		})
	}
}

func renderStudyKeepGoingPage(t *testing.T, view studyPageView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyKeepGoingPage(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	return body.String()
}

func TestStudyKeepGoingPageShowsTheCardInTheFocusLayout(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true,
		Card: &studyCardView{
			ProgressID: "p-1", MaterialID: "m-1", Reps: 6,
			DiscardLabel: "Discard Krieg (noun) everywhere", DiscardName: "Krieg", DiscardPartOfSpeech: "noun",
		},
	}
	view.Card.Headword, view.Card.Gloss = "Krieg", "war"
	page := renderStudyKeepGoingPage(t, view)

	assert.Contains(t, page, `id="study-keep-going-label"`, "the header says Keep going")
	assert.Contains(t, page, "End session")
	assert.NotContains(t, page, "Primary navigation", "Keep going takes the focus layout")
	assert.Contains(t, page, `name="keep-going" value="1"`, "every form keeps the learner in Keep going")
	assert.Contains(t, page, `action="/de/study/keep-going"`, "Show answer loads the Keep going page")
	assert.Contains(t, page, `name="card" value="p-1"`, "Show answer names the card it reveals")
	assert.NotContains(t, page, "batch=done")
}

func TestStudyKeepGoingPageEndsWithNothingWorthStudyingNow(t *testing.T) {
	t.Parallel()
	page := renderStudyKeepGoingPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true})

	assert.Contains(t, page, "Nothing worth studying now")
	assert.Contains(t, page, `href="/de/study"`, "the way back to Study")
	assert.NotContains(t, page, "End session", "the ending view is not the session")
}

func TestStudyKeepGoingPageShowsTheReportedCard(t *testing.T) {
	t.Parallel()
	reported := &studyReportedView{ReportID: "r-1"}
	reported.cardFace = cardFace{ShowAnswer: true, Headword: "Krieg", Gloss: "war"}
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true,
		Reported: reported,
	}
	page := renderStudyKeepGoingPage(t, view)

	assert.Contains(t, page, `id="study-reported-heading"`)
	assert.Contains(t, page, `id="study-reported-undo"`)
	assert.Contains(t, page, `id="study-reported-next"`)
	assert.Contains(t, page, `id="study-keep-going-label"`, "the reported card stays in the Keep going session")
	assert.NotContains(t, page, `id="study-card-heading"`)
}

func TestStudyKeepGoingPageShowsTheDiscardsUndo(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, KeepGoing: true,
		Discarded: &studyDiscardedView{DiscardID: "d-1", Name: "Krieg (noun)"},
	}
	page := renderStudyKeepGoingPage(t, view)

	assert.Contains(t, page, `id="study-discarded-undo"`)
	assert.Contains(t, page, "Nothing worth studying now", "the ending view keeps the Undo")
}

func TestStudyVisitKeepsKeepGoingThroughAForm(t *testing.T) {
	t.Parallel()
	t.Run("the marker is read only from its one value", func(t *testing.T) {
		t.Parallel()
		assert.True(t, studyKeepGoingOf(url.Values{"keep-going": {"1"}}))
		assert.False(t, studyKeepGoingOf(url.Values{"keep-going": {"0"}}))
		assert.False(t, studyKeepGoingOf(url.Values{}))
	})
	t.Run("the form returns to the Keep going page", func(t *testing.T) {
		t.Parallel()
		visit := studyVisitOf(url.Values{"keep-going": {"1"}})
		assert.Equal(t, "/de/study/keep-going", visit.back("de"))
	})
	t.Run("an answer returns to the page the form named", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/de/study/keep-going", studyActionBack("/de/study/keep-going"))
		assert.Equal(t, "/de/study", studyActionBack("/de/study"))
	})
}
