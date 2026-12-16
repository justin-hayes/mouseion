//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// startPrimerReportSession starts a Coming-up session over the priming Book,
// turns its Not-yet cards, and reveals the first card so its More menu's report
// form is served. It returns the session ID, path and cards.
func (s *studyHarness) startPrimerReportSession(t *testing.T, notYet int) (string, string, []domain.StudyPrimerCard) {
	t.Helper()
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(cards), notYet)
	notYetIDs := make([]string, 0, notYet)
	for i := range notYet {
		notYetIDs = append(notYetIDs, cards[i].ID)
	}
	s.confirmComingUp(t, sessionID, notYetIDs, nil)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	return sessionID, sessionPath, cards
}

func primerReportPost(sessionID, cardID, kind, note string) url.Values {
	form := url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {cardID}, "kind": {kind},
	}
	if note != "" {
		form.Set("note", note)
	}
	return form
}

// TestStudyPrimerWrongWordReportHoldsLeavesTheSessionAndRepairs drives a
// Wrong-word report from a revealed Primer card over Postgres: the stored
// report names the card's material occurrence with no Study progress, holds
// the word so it leaves priming, takes the card out of the session and its
// "N of M" count, appears in Reported words with its remediation screen, and
// Dismiss releases it.
func TestStudyPrimerWrongWordReportHoldsLeavesTheSessionAndRepairs(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 2)
	card := cards[0]
	before := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	require.Contains(t, before, "Word 1 of 2")
	require.Contains(t, before, `action="/study/checklist/coming-up/cards/reports"`)

	response := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "wrong_word", "wrong lemma"))
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, sessionPath, response.Header().Get("Location"), "a Wrong-word report goes on to the session")

	reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	report := reports[0]
	assert.Empty(t, report.ProgressID, "a Primer report has no Study progress row")
	assert.Equal(t, card.MaterialID, report.MaterialID)
	assert.Equal(t, card.StudyItem, report.StudyItem)
	assert.Equal(t, "wrong lemma", report.Note)
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, card.MaterialID)
	require.NoError(t, err)
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Sentence, report.Sentence)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.Equal(t, material.SentenceTranslation, report.SentenceTranslation)
	assert.Empty(t, s.progress(), "a Primer report writes no Study progress")
	var reviewLogs int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_review_log WHERE owner_id=$1`, s.owner.ID).Scan(&reviewLogs))
	assert.Zero(t, reviewLogs, "a Primer report writes no review-log row")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)

	// The word is held and leaves the session's cohort and its N of M count.
	next := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, next, "Word 1 of 1", "the reported card leaves the N of M count")
	assert.NotContains(t, next, ">Baum<", "the reported card is not served")
	assert.Contains(t, next, `id="study-primer-headword"`)

	// The held word is passed over by Primer selection: a fresh session leaves
	// it out.
	freshID := s.startComingUpChecklistSession(t, "6000")
	freshCards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", freshID)
	require.NoError(t, err)
	require.NotEmpty(t, freshCards)
	for _, freshCard := range freshCards {
		assert.NotEqual(t, card.StudyItem, freshCard.StudyItem, "a held word is not offered as a Primer word")
	}
	held, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{card.StudyItem}, domain.StudyHeldIdentities(held))

	// A double tap returns the same report without a second row.
	again := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "wrong_word", "second"))
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, sessionPath, again.Header().Get("Location"))
	reports, err = s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Len(t, reports, 1)

	// Reported words lists it with a link to its remediation screen.
	reportedPage := getAs(t, s.h, "/de/study/reports", s.cookies).Body.String()
	assert.Contains(t, reportedPage, "Repair this word")
	assert.Contains(t, reportedPage, studyRemediationPath(report.ID))
	remediation := getAs(t, s.h, studyRemediationPath(report.ID), s.cookies)
	require.Equal(t, http.StatusOK, remediation.Code)
	assert.Contains(t, remediation.Body.String(), "Repair a reported word")
	assert.Contains(t, remediation.Body.String(), material.Sentence)

	// Dismiss ends the report and the card returns to its session's cohort.
	dismiss := s.post("/study/reports/"+report.ID+"/dismiss", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, dismiss.Code)
	reports, err = s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, reports)
	restored := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, restored, "Word 1 of 2", "Dismiss returns the card to the cohort")
	assert.Contains(t, restored, ">Baum<")
}

// TestStudyPrimerUnsuitableReportRetiresTheSentenceAndUndoes drives an
// Unsuitable-context report from a revealed Primer card over Postgres: the
// stored report names the card's material occurrence, the material is
// superseded and its sentence retired so the word is prepared again, the card
// leaves the session and count, the reported card shows Undo and Next without
// the sentence, Undo restores the material and card, Next keeps the sentence
// retired, and a later Primer answer closes the Undo window.
func TestStudyPrimerUnsuitableReportRetiresTheSentenceAndUndoes(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 2)
	card := cards[0]
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, card.MaterialID)
	require.NoError(t, err)

	response := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "unsuitable_context", "not this sentence"))
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, "/de/study/checklist/coming-up/session", parsed.Path)
	assert.Equal(t, sessionID, parsed.Query().Get(studyPrimerSessionParam))
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)

	reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	report := reports[0]
	assert.Equal(t, reportID, report.ID)
	assert.Empty(t, report.ProgressID)
	assert.Equal(t, card.MaterialID, report.MaterialID)
	assert.Equal(t, card.StudyItem, report.StudyItem)
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.False(t, report.Held())
	retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, card.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired)
	current, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	for _, item := range current {
		assert.NotEqual(t, card.MaterialID, item.ID, "the reported material is superseded")
	}
	assert.Empty(t, s.progress(), "a Primer report writes no Study progress")

	// The word is prepared again from another sentence before it is shown.
	s.prepare("de")
	var replacement domain.StudyMaterial
	for _, item := range s.materialByLemma() {
		if item.StudyItem == card.StudyItem {
			replacement = item
		}
	}
	require.Equal(t, card.StudyItem, replacement.StudyItem, "the reported word is prepared again")
	assert.NotEqual(t, card.MaterialID, replacement.ID, "the replacement is a new material")
	assert.NotEqual(t, material.SentenceOrdinal, replacement.SentenceOrdinal, "the retired sentence is not prepared again")

	// The reported card shows no sentence, translation, Gloss or source Book.
	shown := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, shown, `id="study-reported"`)
	assert.Contains(t, shown, `id="study-reported-undo"`)
	assert.Contains(t, shown, `id="study-reported-next"`)
	assert.Contains(t, shown, `name="session" value="`+sessionID+`"`)
	assert.Contains(t, shown, `name="card" value="`+card.ID+`"`)
	assert.NotContains(t, shown, material.Sentence, "the unseen sentence is never revealed")
	assert.NotContains(t, shown, material.SentenceTranslation)
	assert.NotContains(t, shown, material.Gloss)
	assert.NotContains(t, shown, `study-card__sentence`)
	assert.NotContains(t, shown, `id="study-primer-headword"`)
	assert.NotContains(t, shown, `id="study-more"`)
	withoutReported := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, withoutReported, "Word 1 of 1", "the reported card leaves the cohort and its N of M count")
	assert.NotContains(t, withoutReported, `id="study-reported"`)

	// A double tap returns the same report and the reported view.
	again := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "unsuitable_context", "second"))
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, location, again.Header().Get("Location"))
	open, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Len(t, open, 1)

	// Undo restores the material and returns the card to the cohort.
	undo := s.post("/study/reports/"+reportID+"/undo", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {card.ID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	current, err = s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	found := false
	for _, item := range current {
		if item.ID == card.MaterialID {
			found = true
		}
	}
	assert.True(t, found, "Undo makes the reported material current again")
	restored := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, restored, "Word 1 of 2", "Undo restores the card to the cohort")

	// Report it again and move on with Next: the report ends retired, the
	// sentence stays retired and the card stays out.
	second := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "unsuitable_context", ""))
	require.Equal(t, http.StatusSeeOther, second.Code)
	secondLocation := second.Header().Get("Location")
	parsed, err = url.Parse(secondLocation)
	require.NoError(t, err)
	secondID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, secondID)
	next := s.post("/study/reports/"+secondID+"/next", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {card.ID},
	})
	require.Equal(t, http.StatusSeeOther, next.Code)
	assert.Equal(t, sessionPath, next.Header().Get("Location"))
	retiredEnded, err := s.store.GetStudyReport(s.ctx, s.owner.ID, secondID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, retiredEnded.EndReason)
	retired, err = s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, card.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired)
	afterNext := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, afterNext, "Word 1 of 1")
	assert.NotContains(t, afterNext, `id="study-reported"`)
	today := getAs(t, s.h, "/de/study?reported="+secondID, s.cookies).Body.String()
	assert.NotContains(t, today, `id="study-reported"`, "Today never shows a Primer report as a sentence card")
}

// TestStudyPrimerReportUndoClosesAfterALaterPrimerAnswer proves a later Primer
// card action in the language closes the Unsuitable-context Undo window, while
// Undo works immediately after the report.
func TestStudyPrimerReportUndoClosesAfterALaterPrimerAnswer(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 2)

	response := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, cards[0].ID, "unsuitable_context", ""))
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {cards[1].ID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}, "grade": {"got-it"},
	}).Code)

	// The Undo offer is gone and Undo is refused, leaving the report open.
	gone := getAs(t, s.h, location, s.cookies).Body.String()
	assert.NotContains(t, gone, `id="study-reported"`, "a later Primer answer ends the Undo offer")
	undo := s.post("/study/reports/"+reportID+"/undo", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	still, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
	require.NoError(t, err)
	assert.True(t, still.Open(), "the refused Undo leaves the report open")
}

// TestStudyPrimerReportUndoWorksImmediatelyAndKeepsACardAcrossReplacement
// proves Undo works before any other Primer action, and a card keeps its
// stored material across an ordinary material replacement (ADR 0191 §6): only
// a report retiring that material takes the card out of the cohort.
func TestStudyPrimerReportUndoWorksImmediatelyAndKeepsACardAcrossReplacement(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 3)
	card := cards[0]

	response := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "unsuitable_context", ""))
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)
	undo := s.post("/study/reports/"+reportID+"/undo", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {card.ID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)

	// An ordinary replacement or correction of another word's material does not
	// remove its card: the card keeps the material it took (ADR 0191 §6).
	other := cards[1]
	otherMaterial, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, other.MaterialID)
	require.NoError(t, err)
	require.NoError(t, s.store.SupersedeStudyMaterial(s.ctx, s.owner.ID, other.MaterialID))
	replacement, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, other.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	content := domain.StudyMaterialReadyContent{
		BookID: otherMaterial.BookID, AnalysisRunID: otherMaterial.AnalysisRunID, CorpusID: otherMaterial.CorpusID,
		SentenceOrdinal: otherMaterial.SentenceOrdinal + 1, TokenOrdinal: otherMaterial.TokenOrdinal,
		Sentence: "Ein anderer Satz " + other.CanonicalLemma + ".", TargetWord: otherMaterial.TargetWord,
		Gloss: "the " + other.CanonicalLemma + " again", SentenceTranslation: "Another sentence.",
	}
	require.NoError(t, s.store.RecordStudyMaterialReady(s.ctx, s.owner.ID, replacement, content))
	current, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	replaced := false
	for _, item := range current {
		if item.StudyItem == other.StudyItem {
			assert.Equal(t, replacement, item.ID, "the replacement is the word's current material")
			replaced = true
		}
	}
	require.True(t, replaced)
	page := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, page, "Word 1 of 3", "a replaced material does not remove a kept card from the cohort")
	assert.Contains(t, page, `id="study-primer-headword"`)
	assert.NotContains(t, page, `id="study-reported"`)
}

// TestStudyPrimerReportWorksOnSupersededCardMaterial proves a Primer card keeps
// the material it took across an ordinary replacement and both report kinds
// still work on that stored material after it was superseded over Postgres:
// Wrong word holds the word, Unsuitable context retires the sentence, and Undo
// makes the card's material current again.
func TestStudyPrimerReportWorksOnSupersededCardMaterial(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 1)
	card := cards[0]
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, card.MaterialID)
	require.NoError(t, err)
	require.NoError(t, s.store.SupersedeStudyMaterial(s.ctx, s.owner.ID, card.MaterialID))
	replacement, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, card.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, s.store.RecordStudyMaterialReady(s.ctx, s.owner.ID, replacement, domain.StudyMaterialReadyContent{
		BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SentenceOrdinal: material.SentenceOrdinal + 1, TokenOrdinal: material.TokenOrdinal,
		Sentence: "Ein anderer Satz " + card.CanonicalLemma + ".", TargetWord: material.TargetWord,
		Gloss: "the " + card.CanonicalLemma + " again", SentenceTranslation: "Another sentence.",
	}))

	wrongResponse := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "wrong_word", "wrong"))
	require.Equal(t, http.StatusSeeOther, wrongResponse.Code)
	assert.Equal(t, sessionPath, wrongResponse.Header().Get("Location"))
	open, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, open, 1)
	wrong := open[0]
	assert.Empty(t, wrong.ProgressID)
	assert.Equal(t, card.MaterialID, wrong.MaterialID)
	assert.Equal(t, material.Source(), wrong.Source)
	assert.Equal(t, material.Sentence, wrong.Sentence)
	assert.Equal(t, material.TargetWord, wrong.TargetWord)
	assert.Equal(t, material.Gloss, wrong.Gloss)
	assert.Equal(t, material.SentenceTranslation, wrong.SentenceTranslation)
	dismiss := s.post("/study/reports/"+wrong.ID+"/dismiss", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, dismiss.Code)

	unsuitableResponse := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, card.ID, "unsuitable_context", "bad sentence"))
	require.Equal(t, http.StatusSeeOther, unsuitableResponse.Code)
	parsed, err := url.Parse(unsuitableResponse.Header().Get("Location"))
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)
	openUnsuitable, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	require.Len(t, openUnsuitable, 1)
	assert.Equal(t, card.MaterialID, openUnsuitable[0].MaterialID)
	assert.Equal(t, material.Source(), openUnsuitable[0].Source)
	assert.Equal(t, material.Gloss, openUnsuitable[0].Gloss)
	retired, err := s.store.ListRetiredStudyOccurrencesOfWord(s.ctx, s.owner.ID, card.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{material.Source()}, retired)

	undo := s.post("/study/reports/"+reportID+"/undo", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {card.ID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	current, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	restored := false
	for _, item := range current {
		assert.NotEqual(t, replacement, item.ID, "the replacement is superseded again")
		if item.ID == card.MaterialID {
			restored = true
		}
	}
	assert.True(t, restored, "Undo makes the card's stored material current again")
}

// TestStudyPrimerReportRefusesUnscopedUndoAndNext proves a Primer report (no
// Study progress row) is undone or advanced only from its own session and card
// over the real route: missing, unknown or wrong scope changes nothing.
func TestStudyPrimerReportRefusesUnscopedUndoAndNext(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID, sessionPath, cards := s.startPrimerReportSession(t, 2)
	response := s.post("/study/checklist/coming-up/cards/reports", primerReportPost(sessionID, cards[0].ID, "unsuitable_context", ""))
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	reportID := parsed.Query().Get(studyReportedParam)
	require.NotEmpty(t, reportID)

	refused := []struct {
		name, path string
		form       url.Values
		location   string
	}{
		{"Undo without session or card", "/undo", url.Values{"language": {"de"}}, "/de/study"},
		{"Next without session or card", "/next", url.Values{"language": {"de"}}, "/de/study"},
		{"Undo without card", "/undo", url.Values{"language": {"de"}, "session": {sessionID}}, sessionPath},
		{"Next without card", "/next", url.Values{"language": {"de"}, "session": {sessionID}}, sessionPath},
		{"Undo with unknown session", "/undo", url.Values{"language": {"de"}, "session": {"missing"}, "card": {cards[0].ID}}, "/de/study"},
		{"Next with unknown session", "/next", url.Values{"language": {"de"}, "session": {"missing"}, "card": {cards[0].ID}}, "/de/study"},
		{"Undo with another card of the session", "/undo", url.Values{"language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}}, sessionPath},
		{"Next with another card of the session", "/next", url.Values{"language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}}, sessionPath},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			response := s.post("/study/reports/"+reportID+tc.path, tc.form)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, tc.location, response.Header().Get("Location"))
			still, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
			require.NoError(t, err)
			assert.True(t, still.Open(), "the refused form ends nothing")
		})
	}
	undo := s.post("/study/reports/"+reportID+"/undo", url.Values{
		"language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, reportID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason, "the correct scope undoes the report")
}
