package webapp

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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
		Language: "de", LanguageLabel: "Deutsch", Available: true,
		Card: &studyCardView{
			Before: "Die Männer fielen im ", Target: "Krieg", After: ".", Marked: true,
			ShowAnswer: true, Headword: "Krieg", Gloss: "war", Translation: "The men fell in the war.", PartOfSpeech: "Noun",
			ProgressID: "p-1", MaterialID: "m-1", Introduction: true, AlreadyKnown: true,
			DiscardLabel: "Discard Krieg (noun) everywhere", DiscardName: "Krieg", DiscardPartOfSpeech: "noun",
		},
		Batch: &studyBatchProgressView{Total: 10, Answered: 3, Current: true},
	}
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
	assert.NotContains(t, page, `data-study-key="1"`, "the grades wait for Show answer")
}

func TestStudySessionSummaryCountsTheBatchsFirstAnswers(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "Deutsch", Available: true,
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

func TestStudyFluencyIsInTheFocusLayoutWithItsShortcuts(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "Deutsch", Available: true, Finished: true, FluencyUnlocked: true,
		Fluency: &fluencyCardView{ContextID: "ctx-1", Before: "Ein ", Target: "Haus", After: ".", Marked: true, ShowAnswer: true, Headword: "Haus", Gloss: "house"},
	}
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `aria-label="Primary navigation"`)
	assert.Contains(t, page, `class="study-session-header__end" href="/study"`)
	assert.Contains(t, page, `<p class="study-session-header__label">Fluency</p>`)
	assert.Contains(t, page, `<main id="main-content" class="study-session"`)
	assert.Contains(t, page, `role="group" aria-label="Did you recognise it?"`)
	assert.Contains(t, page, `data-study-key="1"`)
	assert.Contains(t, page, `data-study-key="2"`)
	assert.Contains(t, page, `src="/static/study.js"`)
	assert.NotContains(t, page, "study-batch-heading", "no offer, no batch section")
}

func TestStudyFluencyKeepsTheOfferAndStatusInTheFocusLayout(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "Deutsch", Available: true, Finished: true, FluencyUnlocked: true,
		Status: domain.StudyStatusMaintaining, Offer: 3, Repeating: 1,
		Fluency: &fluencyCardView{ContextID: "ctx-1", Before: "Ein ", Target: "Haus", After: "."},
	}
	page := renderStudyPage(t, view)

	assert.Contains(t, page, `id="study-status-line"`)
	assert.Contains(t, page, `id="study-offer"`)
	assert.Contains(t, page, `id="study-repeating"`)
	assert.Contains(t, page, `name="answer" value="1"`, "Show answer stays a form")
}

func TestStudyOfferOnlyTakesTheFocusLayout(t *testing.T) {
	t.Parallel()
	offer := studyPageView{Available: true, Finished: true, Offer: 10}
	assert.True(t, studyOfferOnly(offer))
	assert.True(t, studyFocused(offer))

	unlocked := offer
	unlocked.FluencyUnlocked = true
	assert.False(t, studyOfferOnly(unlocked))
	waiting := offer
	waiting.Finished = false
	assert.False(t, studyOfferOnly(waiting))
	none := offer
	none.Offer = 0
	assert.False(t, studyFocused(none))
}
