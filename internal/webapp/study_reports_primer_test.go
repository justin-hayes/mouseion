package webapp

import (
	"bytes"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderPrimerSession(t *testing.T, view studyChecklistComingUpSessionView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyChecklistComingUpSession(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	return body.String()
}

// primerSessionCardView is a Coming-up session page showing one revealed Primer
// card.
func primerSessionCardView(showAnswer bool) studyChecklistComingUpSessionView {
	return studyChecklistComingUpSessionView{Page: studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PrimerSessionID: "session-1", PrimerSessionSpan: domain.PrimerSpanDefault, PrimerSessionTotal: 1,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-1", BatchID: "session-1", MaterialID: "material-1",
			ShowAnswer: showAnswer, Headword: "Garten", PartOfSpeech: "Noun", Forms: "die Gärten",
			Gloss: "the meaning of garten", DiscardName: "Garten", DiscardPartOfSpeech: "noun",
		},
	}}
}

// The revealed Primer card's More menu orders Discard then Report, and the
// Primer report form offers both kinds with copy about the unseen source
// sentence and the stored session card. Before the answer the menu and form are
// absent (ADR 0135, ADR 0178 §5).
func TestStudyPrimerCardOffersReportInItsRevealedMoreMenu(t *testing.T) {
	t.Parallel()

	t.Run("the front offers no More menu or report form", func(t *testing.T) {
		t.Parallel()
		page := renderPrimerSession(t, primerSessionCardView(false))
		assert.NotContains(t, page, `id="study-more"`)
		assert.NotContains(t, page, `id="study-report"`)
		assert.NotContains(t, page, `action="/study/checklist/coming-up/cards/reports"`)
	})

	t.Run("the revealed back orders Discard then Report", func(t *testing.T) {
		t.Parallel()
		page := renderPrimerSession(t, primerSessionCardView(true))
		requirePageOrder(t, page,
			`<details class="study-more" id="study-more" data-study-more>`,
			`action="/study/checklist/coming-up/cards/discards"`,
			`<details class="study-report" id="study-report">`,
			`<summary class="study-quiet">Report Garten (noun)</summary>`,
			`action="/study/checklist/coming-up/cards/reports"`,
		)
		assert.NotContains(t, page, `action="/study/reports"`, "a Primer card uses its own report route")
		assert.NotContains(t, page, `id="study-practise-producing"`, "a Primer card never offers a Production choice")
		assert.NotContains(t, page, `id="study-dont-practise-producing"`)
	})

	t.Run("the report form carries its fields and copy", func(t *testing.T) {
		t.Parallel()
		page := renderPrimerSession(t, primerSessionCardView(true))
		text := html.UnescapeString(page)
		assert.Equal(t, 1, strings.Count(page, `action="/study/checklist/coming-up/cards/reports"`))
		assert.Contains(t, page, `name="card" value="card-1"`)
		assert.Contains(t, page, `name="session" value="session-1"`)
		assert.Contains(t, page, `value="wrong_word"`)
		assert.Contains(t, page, `value="unsuitable_context"`)
		assert.Contains(t, text, "The word isn't Garten")
		assert.Contains(t, text, "unseen source sentence")
		assert.Contains(t, text, "or the Gloss does not fit the word", "a wrong Gloss on the right word is an Unsuitable context")
		assert.Contains(t, text, "The sentence isn't good for learning this word")
		assert.Contains(t, page, `name="note"`)
		assert.Contains(t, page, `maxlength="500"`)
		assert.NotContains(t, page, `name="material"`, "the server reads the card's stored material")
		assert.NotContains(t, page, `name="progress"`, "a Primer card has no Study progress")
	})
}

// The Primer reported card shows the Undo and Next forms for its own report,
// carrying the session and card, and never the sentence, translation, Gloss or
// source Book.
func TestStudyPrimerReportedCardShowsUndoAndNextWithoutTheSentence(t *testing.T) {
	t.Parallel()
	view := studyChecklistComingUpSessionView{Page: studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PrimerSessionID: "session-1",
		PrimerReported:  &studyPrimerReportedView{ReportID: "report-1", CardID: "card-1"},
	}}
	page := renderPrimerSession(t, view)
	require.Contains(t, page, `id="study-reported-heading"`)
	assert.Contains(t, page, `>Reported<`)
	assert.Contains(t, page, "Reported as an unsuitable context. This sentence will not be used for this word again, and the word is prepared again before it is shown or introduced.")
	assert.Contains(t, page, `action="/study/reports/report-1/undo"`)
	assert.Contains(t, page, `id="study-reported-undo"`)
	assert.Contains(t, page, `action="/study/reports/report-1/next"`)
	assert.Contains(t, page, `id="study-reported-next"`)
	assert.Contains(t, page, `name="session" value="session-1"`)
	assert.Contains(t, page, `name="card" value="card-1"`)
	assert.NotContains(t, page, `study-card__sentence`, "the unseen sentence is never shown")
	assert.NotContains(t, page, `study-primer-gloss`, "no Gloss is shown on the reported card")
	assert.NotContains(t, page, `id="study-primer-headword"`)
	assert.NotContains(t, page, `id="study-card-heading"`)
	assert.NotContains(t, page, `name="kind"`, "the reported card offers no second report")
	assert.NotContains(t, page, `id="study-more"`)
}

// TestStudyPrimerReportCopyNamesTheHeadwordFallback holds the Wrong-word
// question when the card has no headword text.
func TestStudyPrimerReportCopyNamesTheHeadwordFallback(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "The word isn't the word this sentence uses", studyPrimerWrongWordQuestion(" "))
	assert.Equal(t, "The word isn't Garten", studyPrimerWrongWordQuestion(" Garten "))
}

// readyComingUpCard starts a Coming-up session over the fixture's seeded
// Checklist scenario, confirms notYet cards Not yet and reveals the first, so
// the card step serves it with its More menu.
func readyComingUpCard(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string, store *fixtures.Store, notYet int) (string, []domain.StudyPrimerCard) {
	t.Helper()
	sessionID := startComingUpSession(t, h, cookies, csrf)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(cards), notYet)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
	require.Len(t, values, len(cards))
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values}
	if notYet > 0 {
		form["not_yet"] = values[:notYet]
	}
	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", form, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)
	reveal := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, reveal.Code)
	return sessionID, cards
}

func primerReportForm(csrf, sessionID, cardID, kind, note string) url.Values {
	form := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cardID}, "kind": {kind},
	}
	if note != "" {
		form.Set("note", note)
	}
	return form
}

// A Primer card's Wrong-word report holds the word by identity, leaves the
// session and its "N of M" count, appears in Reported words with its
// remediation screen, and Dismiss releases the card back to the session.
func TestStudyPrimerReportWrongWordHoldsAndListsWithRemediation(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID, cards := readyComingUpCard(t, h, cookies, csrf, store, 1)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	card := cards[0]

	revealed := getAs(t, h, sessionPath, cookies).Body.String()
	require.Contains(t, revealed, `action="/study/checklist/coming-up/cards/reports"`)
	assert.Contains(t, revealed, `<summary class="study-quiet">Report `)
	assert.Contains(t, revealed, "Word 1 of 1")

	response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "wrong_word", "  wrong lemma  "), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, sessionPath, response.Header().Get("Location"), "a Wrong-word report goes on to the next card or the end")

	open, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, open, 1)
	report := open[0]
	assert.Empty(t, report.ProgressID, "a Primer report has no Study progress")
	assert.Equal(t, card.MaterialID, report.MaterialID)
	assert.Equal(t, card.StudyItem, report.StudyItem)
	assert.Equal(t, "wrong lemma", report.Note)
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID)
	require.NoError(t, err)
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Sentence, report.Sentence)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.Equal(t, []domain.StudyItem{card.StudyItem}, domain.StudyHeldIdentities(open))
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "a Primer report writes no Study progress")

	// The card leaves the session and its count: with no other card left the
	// session ends on the overview (ADR 0195 §1).
	done := getAs(t, h, sessionPath, cookies)
	require.Equal(t, http.StatusSeeOther, done.Code, "the reported card left the session")
	assert.Equal(t, "/study?finished=checklist&language=de", done.Header().Get("Location"))

	// A double tap returns the same report and returns to the session.
	again := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "wrong_word", "second"), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, sessionPath, again.Header().Get("Location"))
	open, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Len(t, open, 1)

	// Reported words lists the word, and its remediation screen opens.
	reportsPage := getAs(t, h, "/de/study/reports", cookies)
	require.Equal(t, http.StatusOK, reportsPage.Code)
	page := reportsPage.Body.String()
	assert.Contains(t, page, "Repair this word")
	assert.Contains(t, page, `/study/reports/`+report.ID+`/remediation`)
	remediation := getAs(t, h, "/study/reports/"+report.ID+"/remediation", cookies)
	require.Equal(t, http.StatusOK, remediation.Code)
	assert.Contains(t, remediation.Body.String(), "Repair a reported word")

	// Dismiss ends the report and the card returns to its session.
	dismiss := readingTestRequest(t, h, "/study/reports/"+report.ID+"/dismiss", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, dismiss.Code)
	assert.Equal(t, "/study?finished=reports&language=de", dismiss.Header().Get("Location"), "the last open report's Dismiss ends on the overview")
	open, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, open)
	restored := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, restored, `id="study-primer-headword"`, "Dismiss releases the card back to its session")
	assert.Contains(t, restored, "Word 1 of 1")
}

// A Primer card's Unsuitable-context report retires the card's material, shows
// the reported card once more without its sentence and with Undo and Next,
// Undo restores the material and the card, and Next keeps the sentence retired.
func TestStudyPrimerReportUnsuitableContextRetiresCardAndUndoes(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID, cards := readyComingUpCard(t, h, cookies, csrf, store, 2)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	card := cards[0]

	response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "unsuitable_context", "bad context"), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, "/de/study/checklist/coming-up/session", parsed.Path)
	assert.Equal(t, sessionID, parsed.Query().Get(studyPrimerSessionParam))
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)

	open, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	require.Len(t, open, 1)
	report := open[0]
	assert.Equal(t, reportID, report.ID)
	assert.Empty(t, report.ProgressID)
	assert.Equal(t, card.MaterialID, report.MaterialID)
	assert.Equal(t, "bad context", report.Note)
	assert.False(t, report.Held())
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID)
	require.NoError(t, err)
	assert.Equal(t, material.Source(), report.Source)
	retired, err := store.ListRetiredStudyOccurrencesOfWord(t.Context(), fixtures.OwnerID, card.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired)
	current, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	for _, item := range current {
		assert.NotEqual(t, card.MaterialID, item.ID, "the reported material is no longer current")
	}

	// The reported card shows no sentence, translation, Gloss or source Book,
	// and offers Undo and Next scoped to the session and card.
	shown := getAs(t, h, location, cookies).Body.String()
	assert.Contains(t, shown, `id="study-reported"`)
	assert.Contains(t, shown, "Reported as an unsuitable context. This sentence will not be used for this word again, and the word is prepared again before it is shown or introduced.")
	assert.Contains(t, shown, `id="study-reported-undo"`)
	assert.Contains(t, shown, `id="study-reported-next"`)
	assert.Contains(t, shown, `action="/study/reports/`+reportID+`/undo"`)
	assert.Contains(t, shown, `action="/study/reports/`+reportID+`/next"`)
	assert.Contains(t, shown, `name="session" value="`+sessionID+`"`)
	assert.Contains(t, shown, `name="card" value="`+card.ID+`"`)
	assert.NotContains(t, shown, material.Sentence, "the reported sentence is never revealed")
	assert.NotContains(t, shown, material.SentenceTranslation)
	assert.NotContains(t, shown, material.Gloss)
	assert.NotContains(t, shown, `id="study-primer-headword"`)
	assert.NotContains(t, shown, `study-card__sentence`)
	assert.NotContains(t, shown, "Der lange Weg nach Hause", "the source Book is not shown")
	assert.NotContains(t, shown, `id="study-more"`)

	// The card leaves the session and its "N of M" count.
	sessionWithoutReport := getAs(t, h, sessionPath, cookies).Body.String()
	assert.NotContains(t, sessionWithoutReport, `id="study-reported"`)
	assert.Contains(t, sessionWithoutReport, "Word 1 of 1", "the reported card left the cohort count")

	// A double tap on the same report returns to the reported view.
	again := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "unsuitable_context", "second"), cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, location, again.Header().Get("Location"))
	open, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Len(t, open, 1)

	// Undo returns to the session, restores the material and the card.
	undo := readingTestRequest(t, h, "/study/reports/"+reportID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {card.ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	current, err = store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	found := false
	for _, item := range current {
		if item.ID == card.MaterialID {
			found = true
		}
	}
	assert.True(t, found, "Undo makes the reported material current again")
	restored := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, restored, "Word 1 of 2", "Undo restores the card to the cohort")
	assert.NotContains(t, restored, `id="study-reported"`)

	// Report it once more and choose Next: the report ends retired, the card
	// stays out and the sentence stays retired.
	second := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "unsuitable_context", ""), cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	secondLocation := second.Header().Get("Location")
	parsed, err = url.Parse(secondLocation)
	require.NoError(t, err)
	assert.Equal(t, "/de/study/checklist/coming-up/session", parsed.Path)
	assert.Equal(t, sessionID, parsed.Query().Get(studyPrimerSessionParam))
	secondID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, secondID)
	next := readingTestRequest(t, h, "/study/reports/"+secondID+"/next", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {card.ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, next.Code)
	assert.Equal(t, sessionPath, next.Header().Get("Location"))
	retiredEnded, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, secondID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, retiredEnded.EndReason)
	retired, err = store.ListRetiredStudyOccurrencesOfWord(t.Context(), fixtures.OwnerID, card.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired, "Next keeps the sentence retired")
	afterNext := getAs(t, h, sessionPath, cookies).Body.String()
	assert.NotContains(t, afterNext, `id="study-reported"`)
	assert.Contains(t, afterNext, "Word 1 of 1", "the card stays out of the cohort")
	assert.Contains(t, afterNext, `id="study-primer-headword"`, "the other card is served")
	// Today never renders a Primer report as a sentence card.
	today := getAs(t, h, "/de/study?reported="+secondID, cookies).Body.String()
	assert.NotContains(t, today, `id="study-reported"`)
}

// Primer report requests that are incomplete are 400, and foreign, missing,
// unrevealed, completed or pre-screened cards write no report and return to the
// canonical session or picker.
func TestStudyPrimerReportRefusesIncompleteAndOutOfScopeRequests(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID := startComingUpSession(t, h, cookies, csrf)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(cards), 3)
	values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
	// cards[0] Not yet (still unrevealed), cards[1] Not yet, cards[2] Already known.
	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
		"word": values, "not_yet": {values[0], values[1]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)

	noReports := func(t *testing.T) {
		t.Helper()
		for _, kind := range []domain.StudyReportKind{domain.StudyReportWrongWord, domain.StudyReportUnsuitableContext} {
			open, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			assert.Empty(t, open, string(kind))
		}
	}

	bad := []struct {
		name string
		form url.Values
		want int
	}{
		{"missing kind", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}}, http.StatusBadRequest},
		{"unknown kind", primerReportForm(csrf, sessionID, cards[0].ID, "other", ""), http.StatusBadRequest},
		{"note too long", primerReportForm(csrf, sessionID, cards[0].ID, "wrong_word", strings.Repeat("x", domain.StudyReportNoteMax+1)), http.StatusBadRequest},
		{"missing session", primerReportForm(csrf, "", cards[0].ID, "wrong_word", ""), http.StatusBadRequest},
		{"missing card", primerReportForm(csrf, sessionID, "", "wrong_word", ""), http.StatusBadRequest},
		{"missing CSRF", url.Values{"language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "kind": {"wrong_word"}}, http.StatusForbidden},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports", tc.form, cookies).Code)
		})
	}
	noReports(t)

	// An unknown or foreign session goes to the Coming-up picker.
	missing := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, "missing", cards[0].ID, "wrong_word", ""), cookies)
	require.Equal(t, http.StatusSeeOther, missing.Code)
	assert.Equal(t, studyChecklistComingUpPath("de"), missing.Header().Get("Location"))

	// A card outside the session returns to the canonical session.
	foreign := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, "other-card", "wrong_word", ""), cookies)
	require.Equal(t, http.StatusSeeOther, foreign.Code)
	assert.Equal(t, sessionPath, foreign.Header().Get("Location"))

	// An unrevealed card, a pre-screened card and a card not in the queue write
	// nothing.
	for name, cardID := range map[string]string{
		"unrevealed":   cards[0].ID,
		"pre-screened": cards[2].ID,
	} {
		t.Run(name, func(t *testing.T) {
			response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
				primerReportForm(csrf, sessionID, cardID, "wrong_word", ""), cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, sessionPath, response.Header().Get("Location"))
		})
	}
	noReports(t)

	// Reveal cards[0], report it, then a second report on the completed card
	// and a card from another session are refused without writing.
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies).Code)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, cards[0].ID, "wrong_word", ""), cookies).Code)
	// The reported card held; another session's card is not in this session.
	otherSession := startComingUpSession(t, h, cookies, csrf)
	otherCards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", otherSession)
	require.NoError(t, err)
	require.NotEmpty(t, otherCards)
	foreignCard := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, otherCards[0].ID, "wrong_word", ""), cookies)
	require.Equal(t, http.StatusSeeOther, foreignCard.Code)
	assert.Equal(t, sessionPath, foreignCard.Header().Get("Location"))
	// A completed card (Got it on cards[1]) is refused even though it still
	// holds a RevealedAt and stays in the cohort.
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}, "grade": {"got-it"},
	}, cookies).Code)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID},
	}, cookies).Code)
	completed := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, cards[1].ID, "unsuitable_context", ""), cookies)
	require.Equal(t, http.StatusSeeOther, completed.Code)
	assert.Equal(t, sessionPath, completed.Header().Get("Location"))
	openUnsuitable, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Empty(t, openUnsuitable, "a completed card is not reported")

	// An Undo or Next scoped to another session or card refuses to act.
	openWrong, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, openWrong, 1)
	reportID := openWrong[0].ID
	nextWrong := readingTestRequest(t, h, "/study/reports/"+reportID+"/next", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, nextWrong.Code)
	still, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, reportID)
	require.NoError(t, err)
	assert.True(t, still.Open(), "Next refuses a Wrong-word report")
	// A malformed session id goes back to Today with no write.
	badSession := readingTestRequest(t, h, "/study/reports/"+reportID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {"missing"}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, badSession.Code)
	assert.Equal(t, "/de/study", badSession.Header().Get("Location"))
}

// A Primer card keeps the material it took across an ordinary replacement, and
// both report kinds still work on that stored material after it was superseded
// (ADR 0191 §6): Wrong word holds the word, Unsuitable context retires the
// sentence and Undo makes the card's material current again.
func TestStudyPrimerReportHandlerWorksOnSupersededCardMaterial(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID, cards := readyComingUpCard(t, h, cookies, csrf, store, 1)
	card := cards[0]
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID)
	require.NoError(t, err)
	require.NoError(t, store.SupersedeStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID))

	wrong := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "wrong_word", "wrong"), cookies)
	require.Equal(t, http.StatusSeeOther, wrong.Code)
	open, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, open, 1)
	report := open[0]
	assert.Equal(t, card.MaterialID, report.MaterialID)
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Sentence, report.Sentence)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.Equal(t, material.SentenceTranslation, report.SentenceTranslation)
	dismiss := readingTestRequest(t, h, "/study/reports/"+report.ID+"/dismiss", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, dismiss.Code)

	unsuitable := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, card.ID, "unsuitable_context", "bad sentence"), cookies)
	require.Equal(t, http.StatusSeeOther, unsuitable.Code)
	parsed, err := url.Parse(unsuitable.Header().Get("Location"))
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)
	open, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, card.MaterialID, open[0].MaterialID)
	assert.Equal(t, material.Source(), open[0].Source)
	assert.Equal(t, material.Gloss, open[0].Gloss)

	undo := readingTestRequest(t, h, "/study/reports/"+reportID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {card.ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, studyChecklistComingUpSessionPath("de", sessionID), undo.Header().Get("Location"))
	current, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	found := false
	for _, item := range current {
		if item.ID == card.MaterialID {
			found = true
		}
	}
	assert.True(t, found, "Undo makes the card's stored material current again")
}

// TestStudyPrimerReportUndoAndNextRequirePrimerSessionAndCardScope proves a
// Primer report (no Study progress row) is undone or advanced only from a form
// scoped to its own session and card; a missing, unknown or wrong scope changes
// nothing, while the correct scope still works.
func TestStudyPrimerReportUndoAndNextRequirePrimerSessionAndCardScope(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID, cards := readyComingUpCard(t, h, cookies, csrf, store, 2)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
		primerReportForm(csrf, sessionID, cards[0].ID, "unsuitable_context", ""), cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)
	open := func(t *testing.T) domain.StudyReport {
		t.Helper()
		report, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, reportID)
		require.NoError(t, err)
		return report
	}

	refused := []struct {
		name, path string
		form       url.Values
		location   string
	}{
		{"Undo without session or card", "/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}}, "/de/study"},
		{"Next without session or card", "/next", url.Values{"csrf_token": {csrf}, "language": {"de"}}, "/de/study"},
		{"Undo without card", "/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}}, sessionPath},
		{"Next without card", "/next", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}}, sessionPath},
		{"Undo with unknown session", "/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {"missing"}, "card": {cards[0].ID}}, "/de/study"},
		{"Next with unknown session", "/next", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {"missing"}, "card": {cards[0].ID}}, "/de/study"},
		{"Undo with another card of the session", "/undo", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}}, sessionPath},
		{"Next with another card of the session", "/next", url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}}, sessionPath},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			response := readingTestRequest(t, h, "/study/reports/"+reportID+tc.path, tc.form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, tc.location, response.Header().Get("Location"))
			assert.True(t, open(t).Open(), "the refused form ends nothing")
		})
	}

	undo := readingTestRequest(t, h, "/study/reports/"+reportID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason, "the correct scope undoes the report")
}
