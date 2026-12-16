package webapp

import (
	"bytes"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyReportsPage(t *testing.T, reports ...studyReportEntry) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyReportsPage(domain.User{}, "", studyReportsView{Language: "de", Reports: reports}).Render(t.Context(), &body))
	return body.String()
}

func TestStudyReportsPageShowsHeldSentencesAsSourceLines(t *testing.T) {
	t.Parallel()

	t.Run("a multi-line sentence renders one block per source line", func(t *testing.T) {
		t.Parallel()
		page := reportPageWithBreak(t)

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`), "one block per source line")
	})

	t.Run("the target keeps its own source line", func(t *testing.T) {
		t.Parallel()
		page := reportPageWithBreak(t)

		require.Contains(t, page, `<span class="study-card__source-line">Der <mark class="study-card__target">Geist</mark></span>`)
		require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
		require.Equal(t, 1, strings.Count(page, `<mark class="study-card__target">Geist</mark>`), "one highlighted target on the correct line")
	})

	t.Run("an unmarked multi-line sentence renders its whole text as source lines", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{ID: "report-1", Word: "Geist", Before: "Der Geist\nist leicht."})

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`))
		require.Contains(t, page, `<span class="study-card__source-line">Der Geist</span>`)
		require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
		require.NotContains(t, page, `class="study-card__target"`)
	})

	t.Run("a sentence without an authorial break keeps the shipped inline markup exactly", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{
			ID: "report-1", Word: "Haus", Before: "Das ", Target: "Haus", After: " sieht gut aus.", Marked: true,
		})

		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Das <mark class="study-card__target">Haus</mark> sieht gut aus.</p>`)
		require.NotContains(t, page, `class="study-card__source-line"`)
	})
}

// The Reported words page says when nothing is held, and otherwise names each
// report's word, Book, date, note and the repair link its occurrence supports.
func TestStudyReportsPageListsHeldWordsAndSaysWhenNoneAreHeld(t *testing.T) {
	t.Parallel()

	t.Run("no open report says so", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t)
		require.Contains(t, page, "No words are held.")
		require.NotContains(t, page, `id="study-reports"`)
	})

	t.Run("a report names its word, Book, date, note and repair link", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{
			ID: "report-1", Word: "Haus", Before: "Das ", Target: "Haus", After: " ist da.", Marked: true,
			BookTitle: "Study reading", Date: "2026-11-26", Note: "wrong lemma",
			RemediationPath: "/study/reports/report-1/remediation",
		})
		require.Contains(t, page, `id="study-report-report-1"`)
		assert.Contains(t, page, `<h2 lang="de">Haus</h2>`)
		assert.Contains(t, page, `<dt>Book</dt>`)
		assert.Contains(t, page, "Study reading")
		assert.Contains(t, page, `<dt>Reported</dt>`)
		assert.Contains(t, page, "2026-11-26")
		assert.Contains(t, page, `<dt>Note</dt>`)
		assert.Contains(t, page, "wrong lemma")
		assert.Contains(t, page, `<a class="study-report-review" href="/study/reports/report-1/remediation">Repair this word</a>`)
		assert.Contains(t, page, `<mark class="study-card__target">Haus</mark>`)
	})

	t.Run("a report of a Book that left the library links no repair", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{
			ID: "report-1", Word: "Haus", BookTitle: studyReportMissingBook, Date: "2026-11-26",
		})
		require.Contains(t, page, studyReportMissingBook)
		require.NotContains(t, page, `class="study-report-review"`)
	})
}

// The Report control is on the answer side only, offers both kinds for a word
// and carries the Review context the card showed.
func TestStudyCardOffersReportOnTheAnswerSide(t *testing.T) {
	t.Parallel()

	t.Run("the question side hides the report", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ShowAnswer = false
		page := renderStudyPage(t, view)
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
		assert.Contains(t, page, `name="kind"`, "the control is rendered hidden until Show answer")
	})

	t.Run("the answer side offers both kinds for a word", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		assert.Contains(t, page, `action="/study/reports"`)
		assert.Contains(t, page, `value="wrong_word"`)
		assert.Contains(t, page, `value="unsuitable_context"`)
		assert.NotContains(t, page, `value="unsuitable_context" disabled`, "both kinds are available")
	})

	t.Run("a Review-context card carries the context it showed", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.ContextKind = string(domain.ReviewContextReview)
		view.Card.ContextID = "context-1"
		page := renderStudyPage(t, view)
		assert.Contains(t, page, `name="context_kind" value="review-context"`)
		assert.Contains(t, page, `name="context_id" value="context-1"`)
		assert.Contains(t, page, "its next Mature review uses another one")
	})
}

// Today counts the words its open reports hold.
func TestStudyTodayCountsTheWordsItsReportsHold(t *testing.T) {
	t.Parallel()

	t.Run("one word", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Held: 1})
		assert.Contains(t, page, "1 word is held because you reported it.")
	})
	t.Run("several words", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Held: 2})
		assert.Contains(t, page, "2 words are held because you reported them.")
	})
}

// The reported card says how the word comes back: on its next Mature review
// when the reported sentence was a Review context, on the next Study day when
// it was the word's material.
func TestStudyReportedCardNamesHowTheWordComesBack(t *testing.T) {
	t.Parallel()
	reported := &studyReportedView{ReportID: "report-1", ReviewContext: true}
	reported.cardFace = cardFace{ShowAnswer: true, Headword: "Krieg", Gloss: "war"}

	page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Reported: reported})
	assert.Contains(t, page, "its next Mature review uses another one")
	assert.NotContains(t, page, "comes back on the next Study day from another one")

	reported.ReviewContext = false
	page = renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Reported: reported})
	assert.Contains(t, page, "comes back on the next Study day from another one")
	assert.NotContains(t, page, "its next Mature review uses another one")
}

// A word with no suitable context is listed on its Study details page, apart
// from the words corrected out of their sentence (ADR 0195 §2).
func TestStudyDetailsPageNamesWordsWithNoSuitableContext(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{Language: "de", LanguageLabel: "German", NoSuitableContext: []string{"Buch"}})
	assert.Contains(t, page, `id="study-no-suitable-context"`)
	assert.Contains(t, page, "No suitable context left")
	assert.Contains(t, page, "<li>Buch</li>")
	assert.NotContains(t, page, "Withdrawn by a correction")
	assert.NotContains(t, page, "Waiting for a usable sentence")
}

// reportPageWithBreak renders one report whose sentence carries an authorial
// break around the target.
func reportPageWithBreak(t *testing.T) string {
	t.Helper()
	before, target, after, marked := markTarget("Der Geist\nist leicht.", "Geist")
	return renderStudyReportsPage(t, studyReportEntry{
		ID: "report-1", Word: "Geist", Before: before, Target: target, After: after, Marked: marked,
	})
}
