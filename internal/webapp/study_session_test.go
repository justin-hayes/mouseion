package webapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func studySessionWord(id string, introduced time.Time, reps int64) domain.StudyProgress {
	return domain.StudyProgress{
		ID:       id,
		Language: "de", CanonicalLemma: id, UPOS: "NOUN",
		IntroducedAt: introduced,
		Memory:       domain.StudyMemory{State: domain.StudyStateLearning, Reps: reps},
	}
}

func TestStudyBatchProgressCountsTheCurrentBatchOnly(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC)
	taken := now.Add(-time.Hour)
	progress := []domain.StudyProgress{
		studySessionWord("a", taken, 1),
		studySessionWord("b", taken, 1),
		studySessionWord("c", taken, 0),
		studySessionWord("d", taken, 0),
		studySessionWord("old", now.Add(-72*time.Hour), 4),
	}

	batch := studyBatchProgressOf(progress, "c", now)
	require.NotNil(t, batch)
	assert.Equal(t, studyBatchProgressView{Total: 4, Answered: 2, Current: true}, *batch)
	assert.Equal(t, "Word 3 of 4", batch.Label())
	assert.Equal(t, "3 / 4", batch.Short())
	assert.Equal(t, []studyBatchSegment{{Answered: true}, {Answered: true}, {Current: true}, {}}, batch.Segments())

	repeat := studyBatchProgressOf(progress, "a", now)
	require.NotNil(t, repeat)
	assert.False(t, repeat.Current, "a repeat of an answered word has no segment in progress")
	assert.Equal(t, "2 of 4 answered", repeat.Label())
	assert.Equal(t, "2 / 4", repeat.Short())
	assert.Equal(t, []studyBatchSegment{{Answered: true}, {Answered: true}, {}, {}}, repeat.Segments())

	assert.Nil(t, studyBatchProgressOf(progress, "old", now), "a review of an earlier day has no batch")
}

func TestStudyAnswerBackMarksTheAnswerThatCompletesTheBatch(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC)
	taken := now.Add(-time.Hour)
	progress := []domain.StudyProgress{studySessionWord("a", taken, 1), studySessionWord("b", taken, 0)}

	assert.Equal(t, "/de/study?batch=done", studyAnswerBack("/de/study", progress, "b", now))
	assert.Equal(t, "/de/study?run=1&batch=done", studyAnswerBack("/de/study?run=1", progress, "b", now))
	assert.Equal(t, "/de/study", studyAnswerBack("/de/study", progress, "a", now), "a repeat completes nothing")
}

func TestStudySessionHelpersNameTheirParts(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "10 words added to your study", studyBatchSummaryView{Words: 10}.Heading())
	assert.Equal(t, "1 word and 1 idiom added to your study", studyBatchSummaryView{Words: 1, Idioms: 1}.Heading())
	assert.Equal(t, "Noun", capitalized("noun"))
	assert.Empty(t, capitalized(""))
	assert.Equal(t, "The highlighted word isn't Krieg", studyReportWordLabel("Krieg"))
	assert.Equal(t, "The highlighted word is a different word here", studyReportWordLabel(" "))
	assert.Equal(t, "Done", studySessionLabel(studyPageView{Summary: &studyBatchSummaryView{Words: 3}}))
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
		Batch: &studyBatchProgressView{Total: 10, Answered: 3, Current: true},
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

func TestStudySessionIsAFocusLayoutWithTheBatchProgressAndThreeGrades(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())

	assert.NotContains(t, page, `aria-label="Primary navigation"`, "the card flow has no main navigation")
	assert.Contains(t, page, `class="skip-link" href="#main-content"`)
	assert.Contains(t, page, `<main id="main-content" class="study-session"`)
	assert.Contains(t, page, `href="/study">`, "End session goes back to Study")
	assert.Contains(t, page, "End session")
	assert.Contains(t, page, `role="progressbar" aria-label="Batch progress" aria-valuemin="0" aria-valuemax="10" aria-valuenow="3" aria-valuetext="Word 4 of 10"`)
	assert.Equal(t, 10, strings.Count(page, `class="study-progress__segment`), "one segment per word of the batch")
	assert.Equal(t, 3, strings.Count(page, "study-progress__segment--answered"))
	assert.Equal(t, 1, strings.Count(page, "study-progress__segment--current"))
	assert.Contains(t, page, "4 / 10")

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

func TestStudyTodayOfferLoadsThePendingScriptBesideItsBatchActions(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Offer: 5, OfferNumber: 1})
	assert.Contains(t, page, `class="study-batch"`)
	assert.Contains(t, page, `action="/study/batches/take"`)
	assert.Contains(t, page, `src="/static/study.js"`, "the offer's buttons show they were pressed only with the script")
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
	view.Batch, view.Remaining = nil, 7
	view.Card.Introduction, view.Card.AlreadyKnown, view.Card.ShowAnswer = false, false, false
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `role="progressbar"`, "a review of an earlier day is in no batch")
	assert.Contains(t, page, `<span id="study-remaining">7 reviews left today.</span>`)
	assert.Contains(t, page, `data-study-key="Space"`)
	assert.Contains(t, page, "Show answer")
	assert.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
	assert.Contains(t, page, `data-study-key="1"`, "the grades are rendered hidden until Show answer")
}

func TestStudySessionSummaryCountsTheBatchsFirstAnswers(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Summary: &studyBatchSummaryView{Words: 3, Again: 1, GotIt: 1, AlreadyKnown: 1},
		Offer:   2, Repeating: 1,
	}
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `aria-label="Primary navigation"`)
	assert.Contains(t, page, "Batch done")
	assert.Contains(t, page, "3 words added to your study")
	assert.Contains(t, page, `aria-valuemax="3" aria-valuenow="3" aria-valuetext="Done"`)
	assert.Contains(t, page, `<dt>Again</dt><dd>1</dd>`)
	assert.Contains(t, page, `<dt>Got it</dt><dd>1</dd>`)
	assert.Contains(t, page, `<dt>Already known</dt><dd>1</dd>`)
	assert.Contains(t, page, `<p id="study-repeating" class="study-summary__next">1 word comes back later today.</p>`)
	assert.Contains(t, page, "Take another batch")
	assert.Contains(t, page, `id="study-summary-continue"`)
	assert.Contains(t, page, "Back to reading")
}

func TestStudyOfferTakesTheFocusLayoutUntilDeclined(t *testing.T) {
	t.Parallel()
	offer := studyPageView{Available: true, Finished: true, Offer: 10}
	assert.True(t, studyOfferOnly(offer))
	assert.True(t, studyFocused(offer))

	declined := offer
	declined.OfferDeclined = true
	assert.False(t, studyOfferOnly(declined), "a declined batch lands on the ordinary finished page")
	assert.False(t, studyFocused(declined))
	page := renderStudyPage(t, declined)
	assert.Contains(t, page, `aria-label="Primary navigation"`)
	assert.Contains(t, page, `id="study-finished"`)
	assert.Contains(t, page, "Today is finished.")
	assert.Contains(t, page, "Learn these words", "the declined batch stays takeable")
	assert.NotContains(t, page, "Reviews done for today", "no session header claims the page")

	runOffer := offer
	runOffer.Run = studyRun{On: true}
	assert.True(t, studyOfferOnly(runOffer), "a run still shows an offer that awaits an answer")
	runDeclined := declined
	runDeclined.Run = studyRun{On: true}
	runDeclined.TodayDone = true
	assert.False(t, studyOfferOnly(runDeclined), "a run whose turn is over shows its handoff")
	assert.False(t, studyFocused(runDeclined))
	waiting := offer
	waiting.Finished = false
	assert.False(t, studyOfferOnly(waiting))
	none := offer
	none.Offer = 0
	assert.False(t, studyFocused(none))
}

func TestStudyKeepGoingLinkNeedsADoneTodayThatTakesReviews(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		view studyPageView
		want bool
	}{
		{"Done and Acquiring", studyPageView{Available: true, TodayDone: true, Status: domain.StudyStatusAcquiring}, true},
		{"Done and Maintaining", studyPageView{Available: true, TodayDone: true, Status: domain.StudyStatusMaintaining}, true},
		{"Done and Paused", studyPageView{Available: true, TodayDone: true, Status: domain.StudyStatusPaused}, false},
		{"not Done", studyPageView{Available: true, Status: domain.StudyStatusAcquiring}, false},
		{"in a run", studyPageView{Available: true, TodayDone: true, Status: domain.StudyStatusAcquiring, Run: studyRun{On: true}}, false},
		{"unavailable", studyPageView{TodayDone: true, Status: domain.StudyStatusAcquiring}, false},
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
	now := time.Date(2026, 11, 26, 11, 0, 0, 0, time.UTC)
	taken := now.Add(-time.Hour)
	progress := []domain.StudyProgress{studySessionWord("a", taken, 1), studySessionWord("b", taken, 0)}

	t.Run("the marker is read only from its one value", func(t *testing.T) {
		t.Parallel()
		assert.True(t, studyKeepGoingOf(url.Values{"keep-going": {"1"}}))
		assert.False(t, studyKeepGoingOf(url.Values{"keep-going": {"0"}}))
		assert.False(t, studyKeepGoingOf(url.Values{}))
	})
	t.Run("the form returns to the Keep going page", func(t *testing.T) {
		t.Parallel()
		visit := studyVisitOf(url.Values{"keep-going": {"1"}}, nil, "de")
		assert.Equal(t, "/de/study/keep-going", visit.back("de"))
	})
	t.Run("an answer never carries the batch summary", func(t *testing.T) {
		t.Parallel()
		form := url.Values{"keep-going": {"1"}, "progress": {"b"}}
		assert.Equal(t, "/de/study/keep-going", studyActionBack(form, "/de/study/keep-going", progress, "b", now))
	})
	t.Run("Today's answer still carries it", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/de/study?batch=done", studyActionBack(url.Values{}, "/de/study", progress, "b", now))
	})
}
