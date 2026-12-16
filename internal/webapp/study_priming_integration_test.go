//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primingBook is the Book the Coming-up tests prime from: three German nouns,
// each met twice in its upcoming text.
func primingBook() []testutil.CorpusWord {
	return []testutil.CorpusWord{
		{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "blume", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "stern", UPOS: "NOUN", Occurrences: 2},
	}
}

// seedPrimingBook gives the harness a Started Book that is the Current reading
// with its words still unread, and prepares their Primer material.
func (s *studyHarness) seedPrimingBook(t *testing.T) domain.Book {
	t.Helper()
	book := s.seedUnreadyPrimingBook(t, "priming", primingBook()...)
	s.prepare("de")
	return book
}

// seedUnreadyPrimingBook gives the harness a Started Book that is the Current
// reading with its words still unread and no Primer material prepared yet.
func (s *studyHarness) seedUnreadyPrimingBook(t *testing.T, key string, words ...testutil.CorpusWord) domain.Book {
	t.Helper()
	book := s.seedBook(key, words...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	return book
}

// readyPrimingMaterial marks one word's material ready ahead of a Primer
// session, so a test can start with a mix of ready and unready words.
func (s *studyHarness) readyPrimingMaterial(t *testing.T, book domain.Book, lemma string) string {
	t.Helper()
	item := domain.WordItem("de", lemma, "NOUN", "")
	id, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, item)
	require.NoError(t, err)
	require.True(t, created)
	runID, corpusID, _ := s.screeningAnalysis(book)
	require.NoError(t, s.store.RecordStudyMaterialReady(s.ctx, s.owner.ID, id, domain.StudyMaterialReadyContent{
		BookID: book.ID, AnalysisRunID: runID, CorpusID: corpusID,
		Sentence: "Der " + lemma + " steht hier.", TargetWord: lemma,
		Gloss: "the " + lemma + " (gloss)", SentenceTranslation: "The " + lemma + " stands here.",
	}))
	return id
}

// startComingUpChecklistSession posts the span to the Checklist Coming-up start
// endpoint and returns the session ID on the canonical Checklist session
// redirect.
func (s *studyHarness) startComingUpChecklistSession(t *testing.T, span string) string {
	t.Helper()
	response := s.post("/study/checklist/coming-up/start", url.Values{"language": {"de"}, "span": {span}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.Contains(t, location, "/de/study/checklist/coming-up/session?")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	sessionID := parsed.Query().Get(studyPrimerSessionParam)
	require.NotEmpty(t, sessionID)
	return sessionID
}

// primingSessions counts the Primer sessions recorded for a language: a taken
// ledger row carrying a span (ADR 0190 §3, §10).
func (s *studyHarness) primingSessions(language string) int {
	s.t.Helper()
	var sessions int
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_primer_batch WHERE owner_id=$1 AND language=$2 AND span IS NOT NULL`,
		s.owner.ID, language).Scan(&sessions))
	return sessions
}

// confirmComingUp submits one rendered Checklist page with the given Not-yet
// and Discard cards (by form key); empty lists leave the page all Already
// known. It returns the response and the page's card keys.
func (s *studyHarness) confirmComingUp(t *testing.T, sessionID string, notYet, discard []string) []string {
	t.Helper()
	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	words := screeningFormWords(t, page.Body.String())
	form := url.Values{"language": {"de"}, "session": {sessionID}, "word": words}
	if len(notYet) > 0 {
		form["not_yet"] = notYet
	}
	if len(discard) > 0 {
		form["discard"] = discard
	}
	response := s.post("/study/checklist/coming-up/confirm", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	return words
}

// TestStudyChecklistComingUpStartsWithLandingPickerAndConfirmsChecklistPages is
// the Coming-up source's essential path (ADR 0191 §2-§6, §8): the Checklist
// landing shows the source Book and span picker with the default preselected,
// starting writes one taken session and its ready cards, the Checklist page
// confirms checked_at, the pre-screen and Discards in one transaction, and the
// card step then serves only the checked Not-yet words.
func TestStudyChecklistComingUpStartsWithLandingPickerAndConfirmsChecklistPages(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)

	landing := getAs(t, s.h, "/de/study/checklist", s.cookies)
	require.Equal(t, http.StatusOK, landing.Code)
	picker := landing.Body.String()
	for _, shown := range []string{
		`id="study-checklist-coming-up-heading">Coming up`,
		`id="study-checklist-coming-up-book"`, "Study priming",
		`action="/study/checklist/coming-up/start"`,
		`id="study-checklist-coming-up-start"`,
	} {
		require.Contains(t, picker, shown)
	}
	require.Equal(t, 3, strings.Count(picker, `name="span"`))
	require.Regexp(t, `value="6000"[^>]*checked`, picker, "the default span is preselected")
	require.Equal(t, 3, strings.Count(picker, `>3 words<`), "one qualifying count per span, ready or not")

	sessionID := s.startComingUpChecklistSession(t, "6000")
	var outcome string
	var span int
	var answeredAtStart bool
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT outcome, span, offered_at = answered_at
  FROM study_primer_batch
 WHERE owner_id=$1 AND id=$2`, s.owner.ID, sessionID).Scan(&outcome, &span, &answeredAtStart))
	assert.Equal(t, string(domain.StudyPrimerBatchTaken), outcome)
	assert.Equal(t, domain.PrimerSpanDefault, span)
	assert.True(t, answeredAtStart, "starting the session is the decision to take it")

	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3, "every qualifying word in the span, in rank order")
	assert.Equal(t, []int{0, 1, 2}, []int{cards[0].Position, cards[1].Position, cards[2].Position})

	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	checklist := page.Body.String()
	assert.Contains(t, checklist, `id="study-checklist-words"`)
	assert.Equal(t, 3, strings.Count(checklist, `class="study-checklist__word"`))
	assert.Contains(t, checklist, `id="study-checklist-count">3 words.`)
	assert.Contains(t, checklist, `action="/study/checklist/coming-up/confirm"`)
	assert.Contains(t, checklist, `id="study-checklist-confirm"`)
	assert.Equal(t, 3, strings.Count(checklist, `type="checkbox" name="not_yet"`))
	assert.Equal(t, 3, strings.Count(checklist, `type="checkbox" name="discard"`))
	assert.NotContains(t, checklist, `id="study-primer-headword"`, "Checklist pages come before Primer cards")
	assert.NotContains(t, checklist, "study-card__sentence")
	assert.NotContains(t, checklist, "study-card__gloss")

	words := s.confirmComingUp(t, sessionID, []string{cards[0].ID}, []string{cards[1].ID})
	require.Len(t, words, 3)
	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, stored, 3)
	for _, card := range stored {
		assert.False(t, card.CheckedAt.IsZero(), "every word of the confirmed page is checked")
	}
	assert.Empty(t, stored[0].FirstAnswer, "Not yet leaves the card unanswered")
	assert.Empty(t, stored[1].FirstAnswer, "Discard leaves the card unanswered")
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, stored[2].FirstAnswer)
	assert.False(t, stored[2].FirstAnsweredAt.IsZero())
	assert.True(t, stored[2].GotItAt.IsZero())
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, cards[1].StudyItem, discards[0].StudyItem)
	assert.Empty(t, s.progress(), "confirming a Coming-up page claims no Study progress")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "the pre-screen event waits for Read-text entry")
	var reviews int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_review_log WHERE owner_id=$1`, s.owner.ID).Scan(&reviews))
	assert.Zero(t, reviews)

	cardStep := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, cardStep, `id="study-primer-headword"`)
	assert.Contains(t, cardStep, `id="study-checklist-coming-up-progress-label"`)
	assert.Contains(t, cardStep, "Word 1 of 1")
	assert.Contains(t, cardStep, `action="/study/checklist/coming-up/cards/grades"`)
	assert.Contains(t, cardStep, `action="/study/checklist/coming-up/cards/reveals"`)
	assert.NotContains(t, cardStep, `action="/study/checklist/coming-up/cards/discards"`, "the unrevealed front offers no Discard")
	assert.NotContains(t, cardStep, `id="study-more"`, "the unrevealed front offers no More menu")
	assert.NotContains(t, cardStep, `id="study-primer-discard"`)
	assert.NotContains(t, cardStep, `study-primer-already-known`)
	assert.NotContains(t, cardStep, "study-card__sentence", "a Primer card never shows a sentence")

	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	revealed := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, revealed, `id="study-primer-gloss"`)
	assert.Contains(t, revealed, `<details class="study-more" id="study-more" data-study-more>`)
	assert.Contains(t, revealed, `action="/study/checklist/coming-up/cards/discards"`)
	assert.Equal(t, 1, strings.Count(revealed, `id="study-primer-discard"`), "Discard appears once, in the More menu")
	assert.NotContains(t, revealed, `id="study-primer-discard-front"`)

	// Leaving records nothing extra and a later session starts afresh from the
	// Reading position: the pre-screened and Discarded words drop out, the
	// Not-yet word without a Got it returns.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist/coming-up", s.cookies).Code)
	freshID := s.startComingUpChecklistSession(t, "6000")
	require.NotEqual(t, sessionID, freshID)
	fresh, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", freshID)
	require.NoError(t, err)
	require.Len(t, fresh, 1)
	assert.Equal(t, cards[0].StudyItem, fresh[0].StudyItem)
	assert.True(t, fresh[0].CheckedAt.IsZero())
}

// TestStudyChecklistComingUpPrimerCardMoreMenuDiscardUndo holds the Primer
// card's More menu over a real store: the unrevealed front offers no secondary
// action, the revealed back offers Discard once in the menu, and Discard from
// that rendered form removes the card from the cohort and its "N of M" count
// until its existing Undo restores it (ADR 0178 §5, ADR 0190 §5 as amended).
func TestStudyChecklistComingUpPrimerCardMoreMenuDiscardUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)

	s.confirmComingUp(t, sessionID, []string{cards[0].ID, cards[1].ID}, nil)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)

	front := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, front, "Word 1 of 2")
	assert.NotContains(t, front, `id="study-more"`)
	assert.NotContains(t, front, `id="study-primer-discard"`)
	assert.NotContains(t, front, `action="/study/checklist/coming-up/cards/discards"`)

	reveal := s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, reveal.Code)
	revealed := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	require.Contains(t, revealed, `<details class="study-more" id="study-more" data-study-more>`)
	require.Equal(t, 1, strings.Count(revealed, `action="/study/checklist/coming-up/cards/discards"`))
	require.Equal(t, 1, strings.Count(revealed, `id="study-primer-discard"`))
	assert.NotContains(t, revealed, `id="study-primer-discard-front"`)

	discard := s.post("/study/checklist/coming-up/cards/discards", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, discard.Code)
	location := discard.Header().Get("Location")
	require.Contains(t, location, sessionPath)
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	discardID := parsed.Query().Get(studyDiscardedParam)
	require.NotEmpty(t, discardID)

	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, cards[0].StudyItem, discards[0].StudyItem)

	offered := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, offered, `id="study-discarded"`)
	assert.Contains(t, offered, `action="/study/discards/`+discardID+`/undo"`)
	assert.Contains(t, offered, "Word 1 of 1", "Discard leaves the cohort and its N of M count")

	undo := s.post("/study/discards/"+discardID+"/undo", url.Values{
		"language": {"de"}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	restored := getAs(t, s.h, sessionPath, s.cookies).Body.String()
	assert.Contains(t, restored, "Word 1 of 2", "Undo restores the card to the cohort")
	assert.NotContains(t, restored, `id="study-discarded"`)
	discards, err = s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
}

// TestStudyChecklistComingUpSessionEndsOnOverview holds the end of a real
// Coming-up session: once no unchecked, ready or waiting card remains, opening
// the session returns to the Study overview with its completion message
// instead of rendering a Session done page (ADR 0195 §1).
func TestStudyChecklistComingUpSessionEndsOnOverview(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	ids := []string{cards[0].ID, cards[1].ID, cards[2].ID}
	words := s.confirmComingUp(t, sessionID, ids, nil)
	require.Len(t, words, 3)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)

	for i, card := range cards {
		answered := s.post("/study/checklist/coming-up/cards/grades", url.Values{
			"language": {"de"}, "card": {card.ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
		})
		require.Equal(t, http.StatusSeeOther, answered.Code)
		assert.Equal(t, sessionPath, answered.Header().Get("Location"), "the card answer returns to the session")
		current := getAs(t, s.h, sessionPath, s.cookies)
		if i < len(cards)-1 {
			require.Equal(t, http.StatusOK, current.Code)
			assert.Contains(t, current.Body.String(), fmt.Sprintf("Word %d of 3", i+2))
			continue
		}
		require.Equal(t, http.StatusSeeOther, current.Code, "the finished session returns to the overview")
		assert.Equal(t, "/study?finished=checklist&language=de", current.Header().Get("Location"))
		overview := completionOverview(t, s, current.Header().Get("Location"))
		assert.Contains(t, overview, `id="study-completion-notice"`)
		assert.Contains(t, overview, "German: checklist complete.")
	}
}

// TestStudyChecklistComingUpOffersAWordLookedUpButNeverMetAndLeavesOutAMetWord
// holds ADR 0194 §3: a word coming up often that the learner looked up but
// never met is offered as a Primer word, while a word met while reading stays
// out of Primer in any Book of the language.
func TestStudyChecklistComingUpOffersAWordLookedUpButNeverMetAndLeavesOutAMetWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedUnreadyPrimingBook(t, "priming",
		testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "stern", UPOS: "NOUN", Occurrences: 2})
	// The learner has met "stern" while reading it in another Book.
	s.seedBook("already-read", testutil.CorpusWord{Lemma: "stern", UPOS: "NOUN", Occurrences: 1})
	s.prepare("de")
	// "baum" is coming up often and was looked up once, but never met.
	s.seedWordLookups(t, book, "baum", 1)

	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 1, "only the looked-up but never-met word is offered")
	assert.Equal(t, domain.WordItem("de", "baum", "NOUN", ""), cards[0].StudyItem)

	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	checklist := page.Body.String()
	assert.Contains(t, checklist, ">Baum<")
	assert.NotContains(t, checklist, ">Stern<", "a word met while reading stays out of Primer")
}

// TestStudyChecklistComingUpSessionHoldsUnreadyWordsAndServesThemAsPrepared
// covers a session holding words whose material is not ready: they appear on
// the Checklist pages, their Not-yet cards wait behind ready cards with the
// being-prepared count, become served once a real preparation job makes their
// material ready, and record the material they take (ADR 0191 §2, §6).
func TestStudyChecklistComingUpSessionHoldsUnreadyWordsAndServesThemAsPrepared(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedUnreadyPrimingBook(t, "priming-unready", primingBook()...)
	baumMaterial := s.readyPrimingMaterial(t, book, "baum")

	landing := getAs(t, s.h, "/de/study/checklist", s.cookies).Body.String()
	assert.Equal(t, 3, strings.Count(landing, `>3 words<`), "one count per span includes the unready words")

	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3, "every qualifying word in the span has a card")
	assert.Equal(t, []int{0, 1, 2}, []int{cards[0].Position, cards[1].Position, cards[2].Position})
	assert.Equal(t, baumMaterial, cards[0].MaterialID, "a ready word records its material")
	assert.Empty(t, cards[1].MaterialID, "an unready word records no material")
	assert.Empty(t, cards[2].MaterialID)

	checklist := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, checklist, `id="study-checklist-words"`)
	assert.Equal(t, 3, strings.Count(checklist, `class="study-checklist__word"`), "unready words are on the Checklist pages")
	assert.Contains(t, checklist, ">Baum<")
	assert.Contains(t, checklist, ">Blume<")
	assert.Contains(t, checklist, ">Stern<")

	words := s.confirmComingUp(t, sessionID, []string{cards[0].ID, cards[1].ID, cards[2].ID}, nil)
	require.Len(t, words, 3)

	first := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, first, `id="study-primer-headword"`)
	assert.Contains(t, first, "Word 1 of 3", "ready and waiting Not-yet cards both count in N of M")
	assert.Contains(t, first, `id="study-checklist-coming-up-preparing"`)
	assert.Contains(t, first, "2 being prepared")

	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
	}).Code)
	waiting := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, waiting, `id="study-primer-headword"`, "while only waiting cards remain no card is shown")
	assert.NotContains(t, waiting, `id="study-checklist-coming-up-done"`)
	assert.Contains(t, waiting, "2 being prepared")

	// Real Primer preparation jobs make the waiting words' material ready.
	s.prepare("de")
	providerBefore := s.provider.Calls()
	servedPage := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, servedPage.Code)
	served := servedPage.Body.String()
	assert.Equal(t, providerBefore, s.provider.Calls(), "a page request makes no provider call")
	assert.Contains(t, served, `id="study-primer-headword"`)
	assert.Contains(t, served, "Word 2 of 3")
	assert.Contains(t, served, "the blume (gloss)")
	assert.NotContains(t, served, `id="study-checklist-coming-up-preparing"`)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	blumeMaterial := stored[1].MaterialID
	require.NotEmpty(t, blumeMaterial, "serving the waiting card records its material on the row in the same request")
	assert.Equal(t, baumMaterial, stored[0].MaterialID)

	reload := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, reload, "the blume (gloss)")
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	assert.Equal(t, blumeMaterial, stored[1].MaterialID, "a reload keeps the taken material")
}

// TestStudyChecklistComingUpWaitingCardDropsWhenPreparationFindsNoSentence
// covers a waiting Not-yet word whose preparation finds no passing upcoming
// sentence: it leaves the card step and its "N of M" count (ADR 0191 §6, ADR
// 0178 §6).
func TestStudyChecklistComingUpWaitingCardDropsWhenPreparationFindsNoSentence(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum", "nebel")}))
	s.seedUnreadyPrimingBook(t, "priming-drop",
		testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "nebel", UPOS: "NOUN", Occurrences: 2, Fragment: true},
	)

	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	s.confirmComingUp(t, sessionID, []string{cards[0].ID, cards[1].ID}, nil)

	waiting := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, waiting, "2 being prepared")

	s.prepare("de")

	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, page, `id="study-primer-headword"`)
	assert.Contains(t, page, ">Baum<")
	assert.Contains(t, page, "Word 1 of 1", "the stopped waiting word leaves the N of M count")
	assert.NotContains(t, page, `id="study-checklist-coming-up-preparing"`)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	for _, card := range stored {
		if card.CanonicalLemma == "nebel" {
			assert.Empty(t, card.MaterialID, "the dropped card never took a material")
		}
	}
	var material domain.StudyMaterial
	materials, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	for _, item := range materials {
		if item.CanonicalLemma == "nebel" {
			material = item
		}
	}
	assert.Equal(t, domain.StudyMaterialPending, material.State, "preparation leaves the material pending, not unpreparable")
	assert.NotEmpty(t, material.ReadingEvidenceFingerprint, "the source it was tried against is recorded")
}

// TestStudyChecklistComingUpWithALongerSpanQueuesEachWordOnce covers starting a
// session with a longer span: its unready words are queued for preparation, and
// a word the default-span lane already queued is queued once (ADR 0190 §8).
func TestStudyChecklistComingUpWithALongerSpanQueuesEachWordOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("priming-long-span", primingBook()...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)

	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	lane := s.livePrimerJobsByMaterial(t)
	require.Len(t, lane, 3, "one job per word in the default span")
	for material, jobs := range lane {
		assert.Equal(t, 1, jobs, "the lane queues each word once: %s", material)
	}

	sessionID := s.startComingUpChecklistSession(t, "15000")
	assert.Equal(t, lane, s.livePrimerJobsByMaterial(t), "a longer span queues no word twice")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3, "the longer-span session holds its unready words too")
	for _, card := range cards {
		assert.Empty(t, card.MaterialID, "an unready word's card records no material")
	}
}

// livePrimerJobsByMaterial counts the live Primer preparation jobs of the
// harness's learner by material ID.
func (s *studyHarness) livePrimerJobsByMaterial(t *testing.T) map[string]int {
	t.Helper()
	jobs := map[string]int{}
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT args->>'material_id', count(*)
  FROM river_job
 WHERE kind=$1 AND args->>'owner_id'=$2
   AND state IN ('available','pending','scheduled','retryable','running')
 GROUP BY 1`, (study.PreparePrimerMaterialArgs{}).Kind(), s.owner.ID)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var material string
		var count int
		require.NoError(t, rows.Scan(&material, &count))
		jobs[material] = count
	}
	require.NoError(t, rows.Err())
	return jobs
}

// TestStudyChecklistComingUpKeepsAnswersWhenTheLearnerLeavesAndStartsAfresh
// covers the card step and a fresh session: Got it retires the word, Discard
// removes it, Again keeps the word for a later session; a session is never part
// of Today (ADR 0190 §3; ADR 0191 §5-§6).
func TestStudyChecklistComingUpKeepsAnswersWhenTheLearnerLeavesAndStartsAfresh(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)

	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	words := s.confirmComingUp(t, sessionID, []string{cards[0].ID, cards[1].ID, cards[2].ID}, nil)
	require.Len(t, words, 3)

	// Got it retires the first word, Discard removes the second, and Again keeps
	// the third for a later session.
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/discards", url.Values{
		"language": {"de"}, "card": {cards[1].ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
		"language": {"de"}, "card": {cards[2].ID}, "grade": {"again"}, studyPrimerSessionParam: {sessionID},
	}).Code)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerGotIt, byID[cards[0].ID].FirstAnswer)
	assert.True(t, byID[cards[0].ID].Complete())
	assert.Equal(t, domain.StudyPrimerAnswerAgain, byID[cards[2].ID].FirstAnswer)
	assert.False(t, byID[cards[2].ID].Complete(), "Again brings the card back later in the session")

	// Leaving at any card records nothing extra: the Coming-up picker is a
	// plain GET.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist/coming-up", s.cookies).Code)

	// A fresh session is worked out from the Reading position now: the retired
	// and discarded words drop out, the Again word returns.
	freshID := s.startComingUpChecklistSession(t, "2500")
	require.NotEqual(t, sessionID, freshID, "a new session is a new ledger row")
	fresh, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", freshID)
	require.NoError(t, err)
	require.Len(t, fresh, 1)
	assert.Equal(t, cards[2].StudyItem, fresh[0].StudyItem)
	freshWords := s.confirmComingUp(t, freshID, []string{fresh[0].ID}, nil)
	require.Len(t, freshWords, 1)
	freshPage := getAs(t, s.h, studyChecklistComingUpSessionPath("de", freshID), s.cookies).Body.String()
	assert.Contains(t, freshPage, "Word 1 of 1")

	today := s.page()
	assert.NotContains(t, today, `id="study-primer-batch-heading"`)
	assert.NotContains(t, today, `id="study-primer-offer"`)
	var offeredToday int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT count(*) FROM study_primer_batch
 WHERE owner_id=$1 AND language='de' AND span IS NULL`, s.owner.ID).Scan(&offeredToday))
	assert.Zero(t, offeredToday, "a session is not a Today batch")
	assert.Empty(t, s.progress(), "priming writes no Study progress")
	var reviews int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_review_log WHERE owner_id=$1`, s.owner.ID).Scan(&reviews))
	assert.Zero(t, reviews, "priming writes no review-log row")
}

// TestStudyChecklistComingUpAlreadyKnownPreScreensAndEntersOnReadText holds the
// Coming-up Already-known answer: the Checklist confirm writes the card's
// pre-screen first answer, the card step never serves it, and entering study
// waits until the learner meets the word in Read text (ADR 0191 §4, §8).
func TestStudyChecklistComingUpAlreadyKnownPreScreensAndEntersOnReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	first, rest := cards[0], cards[1:]

	// Leave the first word Already known (the page default); turn the other two
	// Not yet so the card step serves them.
	words := s.confirmComingUp(t, sessionID, []string{rest[0].ID, rest[1].ID}, nil)
	require.Len(t, words, 3)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, byID[first.ID].FirstAnswer)
	assert.True(t, byID[first.ID].GotItAt.IsZero())
	assert.True(t, byID[first.ID].Complete())
	assert.Empty(t, s.progress(), "the pre-screen claims no Study progress yet")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)

	cardStep := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, cardStep, `study-primer-already-known`)
	assert.NotContains(t, cardStep, `study-pre-screened`)
	assert.Contains(t, cardStep, "Word 1 of 2", "the pre-screened word is not served nor counted")

	// Meeting the word in Read text enters it into study as Already known with
	// source priming.
	s.readWholeBook(t, book)
	s.prepare("de")
	progress := s.progress()
	var entered *domain.StudyProgress
	for i := range progress {
		if progress[i].StudyItem == first.StudyItem {
			entered = &progress[i]
		}
	}
	require.NotNil(t, entered, "the pre-screened word enters study once met in Read text")
	assert.True(t, domain.IsStudyMature(*entered))
	assert.Equal(t, first.CanonicalLemma, entered.LearnedMeaning)
	events, err = s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, first.StudyItem, events[0].StudyItem)
	assert.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)
}

// TestStudyChecklistComingUpRecordsTheTurnAndAgainRepeat holds the card step's
// reveal and repeat behaviour: Show answer posts to the server, a reload keeps
// the back, an Again repeat starts on the front and can be revealed again, and
// no card offers Already known or a pre-screen undo (ADR 0190 §5, §7, §10;
// ADR 0191 §6).
func TestStudyChecklistComingUpRecordsTheTurnAndAgainRepeat(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	first := cards[0]
	s.confirmComingUp(t, sessionID, []string{first.ID, cards[1].ID, cards[2].ID}, nil)

	reveal := s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "card": {first.ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, reveal.Code)
	require.Contains(t, reveal.Header().Get("Location"), "/de/study/checklist/coming-up/session?")
	require.Contains(t, reveal.Header().Get("Location"), studyPrimerSessionParam+"="+sessionID)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	require.False(t, byID[first.ID].RevealedAt.IsZero(), "the server records the turn")

	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, page, `data-study-answer hidden`, "the revealed back stays shown")
	assert.Contains(t, page, `id="study-primer-gloss"`)
	assert.NotContains(t, page, `study-primer-already-known`)
	assert.NotContains(t, page, `study-pre-screened`)

	// Again starts the repeat on the front: complete the other cards so the
	// repeat is served, then turn it again.
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"again"}, studyPrimerSessionParam: {sessionID},
	}).Code)
	for _, other := range []domain.StudyPrimerCard{cards[1], cards[2]} {
		require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/grades", url.Values{
			"language": {"de"}, "card": {other.ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
		}).Code)
	}
	repeat := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, repeat, `data-study-answer hidden`, "an Again repeat starts on the front")
	assert.NotContains(t, repeat, `study-primer-already-known`)
	require.Equal(t, http.StatusSeeOther, s.post("/study/checklist/coming-up/cards/reveals", url.Values{
		"language": {"de"}, "card": {first.ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	revealed := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, revealed, `data-study-answer hidden`, "the repeat can be turned again")
	assert.Contains(t, revealed, `id="study-primer-gloss"`)
}

// TestStudyChecklistComingUpCardActionsCannotBypassTheChecklist holds the guard
// on card actions: before the Checklist page is confirmed, no card action
// writes; the old Primer endpoints are wrappers with the same guard; and the
// old Already-known grade and undo record nothing (ADR 0191 §3, §6).
func TestStudyChecklistComingUpCardActionsCannotBypassTheChecklist(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)

	for _, tc := range []struct{ endpoint, want string }{
		{"/study/checklist/coming-up/cards/grades", sessionPath},
		{"/study/primer/grades", studyChecklistComingUpPath("de")},
	} {
		response := s.post(tc.endpoint, url.Values{
			"language": {"de"}, "card": {cards[0].ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
		})
		require.Equal(t, http.StatusSeeOther, response.Code, tc.endpoint)
		assert.Equal(t, tc.want, response.Header().Get("Location"))
	}
	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	assert.Empty(t, stored[0].FirstAnswer, "no card action bypasses the Checklist pages")
	assert.True(t, stored[0].GotItAt.IsZero())

	s.confirmComingUp(t, sessionID, []string{cards[0].ID}, nil)
	before, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, before, 3)

	// Old Already-known and undo endpoints write nothing and return to the
	// Coming-up picker without the old session. Cards[0] was answered Not yet;
	// cards[1] is one of the page's pre-screened words, so the old undo must not
	// clear its claim.
	already := s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"already-known"}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, already.Code)
	assert.Equal(t, studyChecklistComingUpPath("de"), already.Header().Get("Location"))
	undo := s.post("/study/primer/already-known/undo", url.Values{
		"language": {"de"}, "card": {cards[1].ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, studyChecklistComingUpPath("de"), undo.Header().Get("Location"))
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	priorByID := make(map[string]domain.StudyPrimerCard, len(before))
	for _, card := range before {
		priorByID[card.ID] = card
	}
	byID := make(map[string]domain.StudyPrimerCard, len(stored))
	for _, card := range stored {
		prior, ok := priorByID[card.ID]
		require.True(t, ok)
		assert.Equal(t, prior.FirstAnswer, card.FirstAnswer, "the old actions leave the first answer unchanged")
		assert.True(t, prior.FirstAnsweredAt.Equal(card.FirstAnsweredAt), "the old actions leave the answer time unchanged")
		assert.Equal(t, prior.GotItAt, card.GotItAt)
		assert.Equal(t, prior.RevealedAt, card.RevealedAt)
		assert.True(t, prior.CheckedAt.Equal(card.CheckedAt), "the old actions leave checked_at unchanged")
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, byID[cards[1].ID].FirstAnswer,
		"the old undo never clears a Checklist pre-screen")
}

// TestStudyChecklistComingUpLeavesOutALanguageThatCannotOfferIt holds the gates
// #4030 keeps (ADR 0190 §4, §9; ADR 0191 §1-§2): a Maintaining modern language
// is offered, a Paused language is not, Latin is never offered in any status,
// and a language with no source Book says there is nothing to pick.
func TestStudyChecklistComingUpLeavesOutALanguageThatCannotOfferIt(t *testing.T) {
	t.Parallel()
	t.Run("Maintaining is offered", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))

		landing := getAs(t, s.h, "/de/study/checklist", s.cookies)
		require.Equal(t, http.StatusOK, landing.Code)
		assert.Contains(t, landing.Body.String(), `id="study-checklist-coming-up-start"`)

		oldPicker := getAs(t, s.h, "/de/study/priming", s.cookies)
		require.Equal(t, http.StatusSeeOther, oldPicker.Code)
		assert.Equal(t, studyChecklistComingUpPath("de"), oldPicker.Header().Get("Location"), "the old Priming address redirects to Coming up")

		studyPage := s.detailsPage("de")
		assert.Contains(t, studyPage, `class="study-overview__checklist"`)
		assert.Contains(t, studyPage, `id="study-checklist-link-coming-up"`)
		assert.NotContains(t, studyPage, `id="study-priming-link"`)
		assert.NotContains(t, studyPage, `href="/de/study/priming"`)

		sessionID := s.startComingUpChecklistSession(t, "6000")
		cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
		require.NoError(t, err)
		assert.Len(t, cards, 3)
	})

	t.Run("Paused is not offered", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))

		response := getAs(t, s.h, "/de/study/checklist/coming-up", s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		old := getAs(t, s.h, "/de/study/priming", s.cookies)
		require.Equal(t, http.StatusSeeOther, old.Code)
		assert.Equal(t, studyChecklistComingUpPath("de"), old.Header().Get("Location"))

		start := s.post("/study/checklist/coming-up/start", url.Values{"language": {"de"}, "span": {"6000"}})
		require.Equal(t, http.StatusSeeOther, start.Code)
		assert.Equal(t, "/de/study", start.Header().Get("Location"))
		oldStart := s.post("/study/priming/start", url.Values{"language": {"de"}, "span": {"6000"}})
		require.Equal(t, http.StatusSeeOther, oldStart.Code)
		assert.Equal(t, studyChecklistComingUpPath("de"), oldStart.Header().Get("Location"),
			"the old picker start redirects to Coming up and records nothing")
		assert.Zero(t, s.primingSessions("de"), "a refused start records no session")
	})

	t.Run("Latin is never offered", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyLatin()})
		s.seedBookIn("la", "latin", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 2})

		for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining} {
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "la", status, s.clock.Now()))
			response := getAs(t, s.h, "/la/study/priming", s.cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, studyChecklistComingUpPath("la"), response.Header().Get("Location"), status)
			page := getAs(t, s.h, "/la/study/checklist/coming-up", s.cookies)
			require.Equal(t, http.StatusSeeOther, page.Code)
			assert.Equal(t, "/la/study", page.Header().Get("Location"), status)

			start := s.post("/study/checklist/coming-up/start", url.Values{"language": {"la"}, "span": {"6000"}})
			require.Equal(t, http.StatusSeeOther, start.Code)
			assert.Equal(t, "/la/study", start.Header().Get("Location"), status)
			oldStart := s.post("/study/priming/start", url.Values{"language": {"la"}, "span": {"6000"}})
			require.Equal(t, http.StatusSeeOther, oldStart.Code)
			assert.Equal(t, studyChecklistComingUpPath("la"), oldStart.Header().Get("Location"),
				"the old picker start redirects to Coming up and records nothing")
		}
		assert.Zero(t, s.primingSessions("la"), "a refused start records no session")
	})

	t.Run("no source Book says there is nothing to pick", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedBook("unstarted", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})

		comingUp := getAs(t, s.h, "/de/study/checklist/coming-up", s.cookies)
		require.Equal(t, http.StatusOK, comingUp.Code)
		assert.Contains(t, comingUp.Body.String(), `id="study-checklist-coming-up-empty"`)
		assert.NotContains(t, comingUp.Body.String(), `id="study-checklist-coming-up-start"`)
	})

	t.Run("the start routes refuse a span they do not offer", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)

		response := s.post("/study/checklist/coming-up/start", url.Values{"language": {"de"}, "span": {"5000"}})
		require.Equal(t, http.StatusBadRequest, response.Code)
	})
}

// TestStudyChecklistComingUpConfirmLeavesStaleWordsUntouched holds ADR 0191 §3:
// a posted word whose reading position moved past the span before Confirm is
// skipped with no checked_at, first answer, Discard or event, while the posted
// words still in the span confirm in the same page transaction.
func TestStudyChecklistComingUpConfirmLeavesStaleWordsUntouched(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	stale, eligible := cards[0], cards[1:]

	page := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 3)

	// Move the Reading position past the first word's two occurrences.
	s.seedCurrentReadingPosition(t, book, 2)
	fresh := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, fresh, ">Baum<", "a fresh GET omits the word that stopped qualifying")
	assert.Contains(t, fresh, ">Blume<")

	// Post the stale page: Discard the stale word and leave the rest Already
	// known. The stale word is left untouched and reported.
	response := s.post("/study/checklist/coming-up/confirm", url.Values{
		"language": {"de"}, "session": {sessionID}, "word": values, "discard": {stale.ID},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "skipped=1")

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	staleCard := byID[stale.ID]
	assert.True(t, staleCard.CheckedAt.IsZero(), "the stale word's checked_at is untouched")
	assert.Empty(t, staleCard.FirstAnswer, "the stale word takes no pre-screen answer")
	assert.True(t, staleCard.FirstAnsweredAt.IsZero())
	for _, card := range eligible {
		confirmed := byID[card.ID]
		assert.False(t, confirmed.CheckedAt.IsZero(), "an eligible word still confirms")
		assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, confirmed.FirstAnswer)
		assert.False(t, confirmed.FirstAnsweredAt.IsZero())
	}
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "the stale word's Discard is not written")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	assert.Empty(t, s.progress())
	next := getAs(t, s.h, response.Header().Get("Location"), s.cookies)
	require.Equal(t, http.StatusSeeOther, next.Code)
	assert.Equal(t, "/study?finished=checklist&language=de", next.Header().Get("Location"))
}

// TestStudyChecklistComingUpPreScreenSurvivesLookup holds ADR 0194 §4: a
// Pre-screened word stays Pre-screened after a resolved Lookup, is not offered
// as a new word, and enters study as Already known once met in Read text.
func TestStudyChecklistComingUpPreScreenSurvivesLookup(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedPrimingBook(t)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	first := cards[0]

	words := s.confirmComingUp(t, sessionID, []string{cards[1].ID, cards[2].ID}, nil)
	require.Len(t, words, 3)
	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	for _, card := range stored {
		if card.ID == first.ID {
			assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, card.FirstAnswer)
		}
	}
	assert.Empty(t, s.progress(), "the pre-screen claims no Study progress")

	// The learner's first meeting with the word is a Lookup, not Read text, so
	// the pre-screen survives and the word is still never met in Read text.
	s.seedWordLookups(t, book, first.CanonicalLemma, 1)
	preScreened, err := s.store.ListStudyPreScreenedWords(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, preScreened, 1)
	assert.Equal(t, first.StudyItem, preScreened[0].StudyItem)
	assert.Empty(t, preScreened[0].Occurrences, "a Lookup does not meet the word in Read text")
	assert.False(t, domain.StudyPreScreenedEnters(preScreened[0]),
		"a looked-up word stays Pre-screened until met in Read text")

	// Once the Book's Read text is readable, the Pre-screened word is still not
	// offered as a new word: today's plan leaves it out even though its
	// material is usable, and the planning job enters it as Already known.
	s.readWholeBook(t, book)
	assert.Empty(t, s.progress(), "meeting the word in Read text enters nothing until planning")
	s.page()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			assert.NotEqual(t, first.StudyItem, item.Item, "a Pre-screened word is never a new word")
		}
	}
	s.prepare("de")
	progress := s.progress()
	var entered *domain.StudyProgress
	for i := range progress {
		if progress[i].StudyItem == first.StudyItem {
			entered = &progress[i]
		}
	}
	require.NotNil(t, entered, "the Pre-screened word enters study once met in Read text")
	assert.True(t, entered.Screened, "the entered claim is an Already-known claim")
	assert.True(t, domain.IsStudyMature(*entered), "the entered claim is Mature")
	assert.Equal(t, first.CanonicalLemma, entered.LearnedMeaning)
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, first.StudyItem, events[0].StudyItem)
	assert.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)
}

// TestStudyChecklistComingUpServesReadyCardWithNoSpanSignals holds ADR 0191 §6:
// a waiting card whose material becomes ready is served once ready even when
// the current span has no signals.
func TestStudyChecklistComingUpServesReadyCardWithNoSpanSignals(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedUnreadyPrimingBook(t, "priming-no-signals", primingBook()...)
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	ids := []string{cards[0].ID, cards[1].ID, cards[2].ID}
	s.confirmComingUp(t, sessionID, ids, nil)
	waiting := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, waiting, "3 being prepared")

	s.prepare("de")
	empty := s.seedBook("empty-current", testutil.CorpusWord{Lemma: "der", UPOS: "DET", Occurrences: 1})
	s.markStarted(t, empty)
	s.seedCurrentReadingPosition(t, empty, 0)

	served := getAs(t, s.h, studyChecklistComingUpSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, served.Code)
	body := served.Body.String()
	assert.Contains(t, body, `id="study-primer-headword"`, "the ready card is served with no span signals")
	assert.NotContains(t, body, `id="study-checklist-coming-up-preparing"`)
	assert.Contains(t, body, "the baum (gloss)")
}

// TestStudyChecklistComingUpStartRefusesASpanWithNoQualifyingWords holds ADR
// 0191 §2: POSTing a span with no qualifying word records no session, card or
// preparation job and returns to the picker with a notice, while a span holding
// words still starts.
func TestStudyChecklistComingUpStartRefusesASpanWithNoQualifyingWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedUnreadyPrimingBook(t, "empty-short-span",
		testutil.CorpusWord{Lemma: "füll", UPOS: "NOUN", Occurrences: domain.PrimerSpanShort},
		testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
	)
	s.seedScreeningStudyWord("füll")
	var sessionsBefore, cardsBefore, jobsBefore int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_primer_batch WHERE owner_id=$1`, s.owner.ID).Scan(&sessionsBefore))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_primer_card WHERE owner_id=$1`, s.owner.ID).Scan(&cardsBefore))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job`).Scan(&jobsBefore))

	response := s.post("/study/checklist/coming-up/start", url.Values{"language": {"de"}, "span": {"2500"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, studyChecklistComingUpPath("de")+"?notice="+studyChecklistNoWordsNotice, response.Header().Get("Location"))

	var sessionsAfter, cardsAfter, jobsAfter int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_primer_batch WHERE owner_id=$1`, s.owner.ID).Scan(&sessionsAfter))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM study_primer_card WHERE owner_id=$1`, s.owner.ID).Scan(&cardsAfter))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT count(*) FROM river_job`).Scan(&jobsAfter))
	assert.Equal(t, sessionsBefore, sessionsAfter, "an empty span records no session")
	assert.Equal(t, cardsBefore, cardsAfter, "an empty span records no cards")
	assert.Equal(t, jobsBefore, jobsAfter, "an empty span queues nothing")

	notice := getAs(t, s.h, response.Header().Get("Location"), s.cookies)
	require.Equal(t, http.StatusOK, notice.Code)
	assert.Contains(t, notice.Body.String(), `id="study-checklist-coming-up-notice"`)

	sessionID := s.startComingUpChecklistSession(t, "6000")
	started, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, started, 1)
	assert.Equal(t, domain.WordItem("de", "baum", "NOUN", ""), started[0].StudyItem)
}
