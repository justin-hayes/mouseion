//go:build integration

package webapp

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	renderedFormPattern        = regexp.MustCompile(`(?s)<form\b[^>]*>.*?</form>`)
	renderedFormActionPattern  = regexp.MustCompile(`<form\b[^>]*\baction="([^"]*)"`)
	renderedHiddenInputPattern = regexp.MustCompile(`<input\b[^>]*\btype="hidden"[^>]*\bname="([^"]*)"[^>]*\bvalue="([^"]*)"`)
)

// renderedFormFor reads the action and hidden fields of the one form in page
// that contains marker, so a test submits the form the card actually rendered.
func renderedFormFor(t *testing.T, page, marker string) (string, url.Values) {
	t.Helper()
	for _, form := range renderedFormPattern.FindAllString(page, -1) {
		if !strings.Contains(form, marker) {
			continue
		}
		action := renderedFormActionPattern.FindStringSubmatch(form)
		require.Len(t, action, 2, "the form carries an action")
		fields := url.Values{}
		for _, input := range renderedHiddenInputPattern.FindAllStringSubmatch(form, -1) {
			fields.Set(input[1], html.UnescapeString(input[2]))
		}
		return html.UnescapeString(action[1]), fields
	}
	t.Fatalf("the page has no form containing %q", marker)
	return "", nil
}

// TestStudyRecognitionCardMoreMenuIsHiddenBeforeAnswerAndOrderedAfter covers
// the recognition word card over HTTP against Postgres: the menu waits hidden
// with the answer side, appears once the answer is shown in the rule's order,
// and its Production choice and Report actions work from the rendered forms.
func TestStudyRecognitionCardMoreMenuIsHiddenBeforeAnswerAndOrderedAfter(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	card := s.currentCard()
	word := lemmadisplay.Format("de", card.CanonicalLemma, card.UPOS)

	front := s.page()
	requirePageOrder(t, front,
		`<div class="study-session__actions" data-study-answer hidden>`,
		`id="study-more"`,
		`data-study-reveal-form`,
	)

	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	requirePageOrder(t, back,
		`<div class="study-session__actions" data-study-answer>`,
		`<details class="study-more" id="study-more" data-study-more>`,
		`<summary class="study-more__summary" data-study-key="m">More <kbd class="study-key">M</kbd></summary>`,
		`id="study-practise-producing"`,
		`id="study-discard"`,
		`id="study-mark-known"`,
		`<details class="study-report" id="study-report">`,
		`<summary class="study-quiet">Report `+word+` (noun)</summary>`,
	)
	require.Contains(t, back, `<span>Practise producing <strong lang="de">`+word+`</strong> (noun)</span>`)
	require.Contains(t, back, `<span>Never study <strong lang="de">`+word+`</strong> (noun)<span class="sr-only"> everywhere</span>`)
	require.Contains(t, back, `<span>Mark <strong lang="de">`+word+`</strong> (noun) as known for recognition everywhere</span>`)

	// Each subtest builds its own harness: a parallel subtest runs after this
	// function returns, by when the parent harness's request deadline may
	// already have passed under load.
	t.Run("the rendered Production choice form records the choice", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		card := s.currentCard()
		back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		action, fields := renderedFormFor(t, back, `id="study-practise-producing"`)
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study?answer=1", response.Header().Get("Location"))
		assert.Equal(t, domain.StudyProductionInclude, s.productionChoices("de")[card.StudyItem])
	})

	t.Run("the rendered Report form retires the sentence, shows the reported card and undoes", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		card := s.currentCard()
		back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()

		action, fields := renderedFormFor(t, back, `class="study-report__form"`)
		fields.Set("kind", string(domain.StudyReportUnsuitableContext))
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code)
		shown := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
		require.Contains(t, shown, `id="study-reported"`, "an unsuitable-context report shows the reported card once more")
		reports := s.unsuitableReports()
		require.Len(t, reports, 1)
		assert.Equal(t, card.ID, reports[0].ProgressID)

		undoAction, undoFields := renderedFormFor(t, shown, `id="study-reported-undo"`)
		s.waitForNewMaterial(card.CanonicalLemma, card.MaterialID)
		undo := s.post(undoAction, undoFields)
		require.Equal(t, http.StatusSeeOther, undo.Code)
		assert.Empty(t, s.unsuitableReports(), "Undo ends the report")
		ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reports[0].ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
		assert.Equal(t, card.MaterialID, s.progressByID(card.ID).MaterialID, "Undo restores the reported material")
	})
}

// TestStudyRecognitionCardMoreMenuExcludeFromTheRenderedFormAndUndo covers the
// rendered Don't practise producing form in the More menu and its Undo offer:
// the choice is stored exclude and Undo deletes the row when there was no
// earlier choice.
func TestStudyRecognitionCardMoreMenuExcludeFromTheRenderedFormAndUndo(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	s.makeRecognitionCardDue(word.ID)
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()

	action, fields := renderedFormFor(t, back, `id="study-dont-practise-producing"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, domain.StudyProductionExclude, s.productionChoices("de")[word.StudyItem])

	offer := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, offer, `id="study-production-choice-undo-button"`)
	undoAction, undoFields := renderedFormFor(t, offer, `id="study-production-choice-undo-button"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Empty(t, s.productionChoices("de"), "Undo deletes the row when there was no earlier choice")
}

// TestStudyRecognitionCardMoreMenuDiscardFromTheRenderedForm covers a Discard
// submitted from the recognition card's More menu: the discard is stored, its
// Undo is offered, and Undo restores the word and its card.
func TestStudyRecognitionCardMoreMenuDiscardFromTheRenderedForm(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	card := s.currentCard()
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()

	action, fields := renderedFormFor(t, back, `id="study-discard"`)
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	discards := s.discards()
	require.Len(t, discards, 1)
	assert.Equal(t, card.StudyItem, discards[0].StudyItem)
	assert.Empty(t, s.reviewLog(card.ID), "a discard is never a grade")

	offer := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	require.Contains(t, offer, `id="study-discarded-undo"`)
	undoAction, undoFields := renderedFormFor(t, offer, `id="study-discarded"`)
	undo := s.post(undoAction, undoFields)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Empty(t, s.discards(), "Undo lifts the discard")
	restored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry := planItemForLemma(t, restored, card.CanonicalLemma)
	assert.True(t, entry.Active(), "same-day undo restores the entry")
	assert.Equal(t, card.StudyItem, s.currentCard().StudyItem, "the restored word's card is served again")
}

// TestStudyRecognitionCardMoreMenuWrongWordReportFromTheRenderedForm covers a
// Wrong-word report submitted from the recognition card's More menu: the word
// is held and the report is open.
func TestStudyRecognitionCardMoreMenuWrongWordReportFromTheRenderedForm(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()

	action, fields := renderedFormFor(t, back, `class="study-report__form"`)
	fields.Set("kind", string(domain.StudyReportWrongWord))
	fields.Set("note", "wrong lemma")
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"), "a Wrong-word report goes on to the next card")
	reports := s.openReports()
	require.Len(t, reports, 1)
	assert.Equal(t, card.ID, reports[0].ProgressID)
	assert.Equal(t, "wrong lemma", reports[0].Note)
	assert.True(t, s.progressByID(card.ID).Held, "the reported word is held")
}

// TestStudyIdiomCardMoreMenuOffersDiscardThenReportWithoutProductionChoice
// covers the Idiom recognition card: the menu orders Discard then Report, its
// Idiom Report offers only Unsuitable context, and the rendered form reports
// the occurrence.
func TestStudyIdiomCardMoreMenuOffersDiscardThenReportWithoutProductionChoice(t *testing.T) {
	t.Parallel()
	s := idiomTodayHarness(t)
	s.preparedIdiom()
	s.take()
	card := s.showIdiomCard()
	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()

	requirePageOrder(t, back,
		`<details class="study-more" id="study-more" data-study-more>`,
		`id="study-discard"`,
		`<details class="study-report" id="study-report">`,
		`<summary class="study-quiet">Report mit dem haus (idiom)</summary>`,
	)
	assert.NotContains(t, back, `id="study-practise-producing"`)
	assert.NotContains(t, back, `id="study-dont-practise-producing"`)
	require.NotContains(t, back, `value="wrong_word"`, "an Idiom's Report offers Unsuitable context only")

	action, fields := renderedFormFor(t, back, `class="study-report__form"`)
	fields.Set("kind", string(domain.StudyReportUnsuitableContext))
	response := s.post(action, fields)
	require.Equal(t, http.StatusSeeOther, response.Code)
	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	assert.True(t, reports[0].IsIdiom())
	assert.Equal(t, card.ID, reports[0].ProgressID)
}

// TestStudyIdiomCardMoreMenuWithholdsReportWhileTheSwitchIsOff covers the
// recognition Idiom card against Postgres once the language's idiom switch is
// off: its More menu keeps Discard only and offers no Report or Production
// choice.
func TestStudyIdiomCardMoreMenuWithholdsReportWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()
	headword := strings.Join([]string{"mit", "dem", "haus"}, " ")
	lookup := newFakeIdiomLookup(germanIdiom(headword))
	on := true
	avoidance := germanIdiomAvoidance(t, lookup, true)
	switchOn := avoidance.Enabled
	avoidance.Enabled = func(language string) bool { return on && switchOn(language) }
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: avoidance})
	book := s.seedBook("reading", studyWordPair()...)
	s.buildIdiomCounts(book, lookup)
	s.preparedIdiom()
	s.take()
	s.showIdiomCard()
	on = false

	back := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	require.Contains(t, back, `<details class="study-more" id="study-more" data-study-more>`)
	require.Contains(t, back, `id="study-discard"`)
	assert.NotContains(t, back, `id="study-report"`, "Report is withheld while the idiom switch is off")
	assert.NotContains(t, back, `id="study-practise-producing"`)
	assert.NotContains(t, back, `id="study-dont-practise-producing"`)
}
