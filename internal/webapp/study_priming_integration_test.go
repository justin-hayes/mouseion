//go:build integration

package webapp

import (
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

// primingBook is the Book the Priming tests prime from: three German nouns,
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
func (s *studyHarness) seedPrimingBook(t *testing.T) {
	t.Helper()
	book := s.seedBook("priming", primingBook()...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	s.prepare("de")
}

// startPrimingSession posts the span and returns the session ID the start
// redirect names.
func (s *studyHarness) startPrimingSession(t *testing.T, span string) string {
	t.Helper()
	response := s.post("/study/priming/start", url.Values{"language": {"de"}, "span": {span}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.Contains(t, location, "/de/study/priming/session?")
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

// TestStudyPrimingChooosesASpanAndServesEveryReadyWord is the surface's
// essential path (ADR 0190 §2-§3, §9; ticket #4028): the Study page links to
// Priming with the source Book and the default span's count, the picker offers
// the three spans with the default chosen, and starting a session records a
// taken row with the span and serves every ready word in rank order with "N of
// M" progress and no sentence.
func TestStudyPrimingChoosesASpanAndServesEveryReadyWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)

	studyPage := getAs(t, s.h, "/de/study/priming", s.cookies)
	require.Equal(t, http.StatusOK, studyPage.Code)
	picker := studyPage.Body.String()
	t.Run("the source Book and the default span's count are named", func(t *testing.T) {
		require.Contains(t, picker, `id="study-priming-heading"`)
		require.Contains(t, picker, `id="study-priming-source"`)
		require.Contains(t, picker, "Study priming", "the source Book is named")
		require.Contains(t, picker, `id="study-priming-words">3 Primer words in the default span.`)
	})
	t.Run("three spans are offered with the 25-page default preselected", func(t *testing.T) {
		require.Equal(t, 3, strings.Count(picker, `name="span"`))
		require.Contains(t, picker, `value="2500"`)
		require.Contains(t, picker, "About 10 pages")
		require.Regexp(t, `value="6000"[^>]*checked`, picker, "the default span is preselected")
		require.Contains(t, picker, `value="15000"`)
		require.Contains(t, picker, "About 60 pages")
	})
	t.Run("the picker starts a session", func(t *testing.T) {
		require.Contains(t, picker, `action="/study/priming/start"`)
	})

	sessionID := s.startPrimingSession(t, "6000")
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
	require.Len(t, cards, 3, "every ready word in the span, with no cap")

	page := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `id="study-primer-headword"`)
	assert.Contains(t, body, `id="study-priming-progress-label"`)
	assert.Contains(t, body, "Word 1 of 3")
	assert.NotContains(t, body, "study-card__sentence", "a Primer card never shows a sentence")
}

// TestStudyPrimingSaysHowManyWordsAreStillBeingPrepared covers the session's
// count of the words in its span whose material is not ready, and a later
// session holding them once they are (ADR 0190 §3, §8; ticket #4031).
func TestStudyPrimingSaysHowManyWordsAreStillBeingPrepared(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("priming-preparing", primingBook()...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)

	// Nothing is prepared yet: the session is empty and says why. The
	// preparing count's wording is a handler/render test; this path holds that
	// an empty session is served and a later one holds the prepared words.
	sessionID := s.startPrimingSession(t, "6000")
	page := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, page, "No words are ready")

	// Once the lane has prepared them, a fresh session holds all three.
	s.prepare("de")
	freshID := s.startPrimingSession(t, "6000")
	fresh := getAs(t, s.h, studyPrimingSessionPath("de", freshID), s.cookies).Body.String()
	assert.NotContains(t, fresh, `id="study-priming-preparing"`)
	assert.Contains(t, fresh, "Word 1 of 3")
}

// TestStudyPrimingWithALongerSpanQueuesEachWordOnce covers starting a session
// with a longer span: its unready words are queued for preparation, and a word
// the default-span lane already queued is queued once (ADR 0190 §8).
func TestStudyPrimingWithALongerSpanQueuesEachWordOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedBook("priming-long-span", primingBook()...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)

	// The default-span lane queues one live job per word, unwritten so far.
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	lane := s.livePrimerJobsByMaterial(t)
	require.Len(t, lane, 3, "one job per word in the default span")
	for material, jobs := range lane {
		assert.Equal(t, 1, jobs, "the lane queues each word once: %s", material)
	}

	// The longer span asks for the same words: each coalesces on its live job.
	s.startPrimingSession(t, "15000")
	assert.Equal(t, lane, s.livePrimerJobsByMaterial(t), "a longer span queues no word twice")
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

// TestStudyPrimingKeepsAnswersWhenTheLearnerLeavesAndStartsAfresh covers leaving
// at any card and a fresh session from the current Reading position: the answers
// given count, and the next session drops the word retired by a first-showing
// Got it and the word discarded (ADR 0190 §3). It also proves the session stays
// out of Today's ledger, offers and cards (ADR 0190 §1, §10).
func TestStudyPrimingKeepsAnswersWhenTheLearnerLeavesAndStartsAfresh(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)

	sessionID := s.startPrimingSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)

	// Got it retires the first word, Discard removes the third, and Again keeps
	// the second for a later session.
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[0].ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/discards", url.Values{
		"language": {"de"}, "card": {cards[2].ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {cards[1].ID}, "grade": {"again"}, studyPrimerSessionParam: {sessionID},
	}).Code)

	// The answers are kept; a card left unanswered records nothing (there is
	// none left here, so the session is complete after the repeat).
	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerGotIt, byID[cards[0].ID].FirstAnswer)
	assert.True(t, byID[cards[0].ID].Complete())
	assert.Equal(t, domain.StudyPrimerAnswerAgain, byID[cards[1].ID].FirstAnswer)
	assert.False(t, byID[cards[1].ID].Complete(), "Again brings the card back later in the session")

	// Leaving at any card records nothing extra: the span choice is a plain GET.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/priming", s.cookies).Code)

	// A fresh session is worked out from the Reading position now: the retired
	// and discarded words drop out, the Again word returns.
	freshID := s.startPrimingSession(t, "2500")
	require.NotEqual(t, sessionID, freshID, "a new session is a new ledger row")
	fresh, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", freshID)
	require.NoError(t, err)
	require.Len(t, fresh, 1)
	assert.Equal(t, cards[1].StudyItem, fresh[0].StudyItem)
	freshPage := getAs(t, s.h, studyPrimingSessionPath("de", freshID), s.cookies).Body.String()
	assert.Contains(t, freshPage, "Word 1 of 1")

	// Today neither offers, serves nor counts a session.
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

// TestStudyPrimingAlreadyKnownPreScreensAndUndoes is the front-only answer's
// essential path (ADR 0190 §5, §10; ticket #4032): Already known is offered on
// the front, records the first answer, refuses a grade until its undo, and the
// undo returns the card so it can be answered again.
func TestStudyPrimingAlreadyKnownPreScreensAndUndoes(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startPrimingSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	first := cards[0]

	front := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, front, `data-study-primer-already-known`)
	assert.Contains(t, front, `value="already-known"`)
	assert.Contains(t, front, `name="turned" value="0"`)

	response := s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	assert.Equal(t, first.ID, parsed.Query().Get(studyPreScreenedParam), "the undo is offered for the answered card")
	assert.Equal(t, sessionID, parsed.Query().Get(studyPrimerSessionParam), "the undo stays in the session")

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, byID[first.ID].FirstAnswer)
	assert.True(t, byID[first.ID].GotItAt.IsZero())
	assert.True(t, byID[first.ID].Complete())

	// The next card is shown with the undo, and the pre-screened card is never
	// graded.
	next := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, next, `id="study-pre-screened"`)
	assert.Contains(t, next, `id="study-pre-screened-undo"`)
	refused := s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, refused.Code)
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID = map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.True(t, byID[first.ID].GotItAt.IsZero(), "a pre-screened card is not graded until its undo")

	// Undo returns the restored front, and the card can be answered again.
	undo := s.post("/study/primer/already-known/undo", url.Values{
		"language": {"de"}, "card": {first.ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, undo.Code)
	restored := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, restored, `id="study-pre-screened"`)
	assert.Contains(t, restored, `id="study-primer-headword"`)
	// A revealed card refuses the recognition claim: the rendered side says
	// turned, and the server changes nothing.
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"already-known"}, "turned": {"1"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	for _, card := range stored {
		if card.ID == first.ID {
			assert.Empty(t, card.FirstAnswer, "a turned card records no Already known")
		}
	}
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"got-it"}, "turned": {"1"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID = map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Equal(t, domain.StudyPrimerAnswerGotIt, byID[first.ID].FirstAnswer)
}

// TestStudyPrimingRecordsTheTurnAndRefusesAlreadyKnownAfterIt is the durable
// turn's essential path (ADR 0190 §5, §10): Show answer posts to the server, a
// reload keeps the back, a stale front form that still says turned=0 can no
// longer pre-screen the word, and a fresh front card still can.
func TestStudyPrimingRecordsTheTurnAndRefusesAlreadyKnownAfterIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startPrimingSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	first, second := cards[0], cards[1]

	reveal := s.post("/study/primer/reveals", url.Values{
		"language": {"de"}, "card": {first.ID}, studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, reveal.Code)
	require.Contains(t, reveal.Header().Get("Location"), studyPrimerSessionParam+"="+sessionID)

	stored, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	require.False(t, byID[first.ID].RevealedAt.IsZero(), "the server records the turn")

	// A reload keeps the back shown and does not offer the front's claim.
	page := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, page, `data-study-answer hidden`, "the revealed back stays shown")
	assert.Contains(t, page, `id="study-primer-gloss"`)
	assert.NotContains(t, page, `id="study-primer-already-known"`)

	// A front form rendered before the turn still says turned=0; the stored turn
	// refuses its claim.
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	byID = map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	assert.Empty(t, byID[first.ID].FirstAnswer, "a turned card records no Already known")
	assert.False(t, byID[first.ID].RevealedAt.IsZero())

	// The revealed card is still graded, and the next card's fresh front accepts
	// the claim.
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {first.ID}, "grade": {"got-it"}, "turned": {"1"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	front := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, front, `id="study-primer-already-known"`, "the next card is a fresh front")
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {second.ID}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	stored, err = s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	for _, card := range stored {
		if card.ID == second.ID {
			assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, card.FirstAnswer)
		}
	}
}

// TestStudyPrimingAgainRepeatStartsOnTheFront holds ADR 0190 §7: Again brings the
// card back later in its session, and the repeat starts on the front so it can
// be turned again, unlike a first showing whose back a reload keeps.
func TestStudyPrimingAgainRepeatStartsOnTheFront(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startPrimingSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	// Clear the cards ahead of the one under test so its repeat is served next.
	for _, card := range cards[1:] {
		require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
			"language": {"de"}, "card": {card.ID}, "grade": {"got-it"}, studyPrimerSessionParam: {sessionID},
		}).Code)
	}
	repeat := cards[0]
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/reveals", url.Values{
		"language": {"de"}, "card": {repeat.ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {repeat.ID}, "grade": {"again"}, "turned": {"1"},
		studyPrimerSessionParam: {sessionID},
	}).Code)

	page := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.Contains(t, page, `data-study-answer hidden`, "an Again repeat starts on the front")
	assert.NotContains(t, page, `id="study-primer-already-known"`, "a repeat never offers the claim again")

	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/reveals", url.Values{
		"language": {"de"}, "card": {repeat.ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	revealed := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, revealed, `data-study-answer hidden`, "the repeat can be turned again")
	assert.Contains(t, revealed, `id="study-primer-gloss"`)
}

// TestStudyPrimingAlreadyKnownUndoOnTheCompletionScreen holds the undo after
// the last card: the completion screen offers it, and undoing returns the
// restored front rather than an empty session.
func TestStudyPrimingAlreadyKnownUndoOnTheCompletionScreen(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	s.seedPrimingBook(t)
	sessionID := s.startPrimingSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	for _, card := range cards[:2] {
		require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
			"language": {"de"}, "card": {card.ID}, "grade": {"got-it"}, "turned": {"1"},
			studyPrimerSessionParam: {sessionID},
		}).Code)
	}
	last := cards[2]
	response := s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {last.ID}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {sessionID},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	done := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, done, `id="study-priming-done"`)
	assert.Contains(t, done, `id="study-pre-screened-undo"`, "the completion screen still offers the undo")

	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/already-known/undo", url.Values{
		"language": {"de"}, "card": {last.ID}, studyPrimerSessionParam: {sessionID},
	}).Code)
	restored := getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String()
	assert.NotContains(t, restored, `id="study-priming-done"`)
	assert.Contains(t, restored, `id="study-primer-headword"`, "undo returns the last card's front")
	require.Equal(t, http.StatusSeeOther, s.post("/study/primer/grades", url.Values{
		"language": {"de"}, "card": {last.ID}, "grade": {"got-it"}, "turned": {"1"},
		studyPrimerSessionParam: {sessionID},
	}).Code)
	assert.Contains(t, getAs(t, s.h, studyPrimingSessionPath("de", sessionID), s.cookies).Body.String(), `id="study-priming-done"`)
}

// TestStudyPrimingLeavesOutALanguageThatCannotPrime holds the gates #4030 keeps:
// a Maintaining modern language is offered, a Paused language is not, Latin is
// never offered in any status, and a language with no source Book says there is
// nothing to prime (ADR 0190 §4, §9).
func TestStudyPrimingLeavesOutALanguageThatCannotPrime(t *testing.T) {
	t.Parallel()
	t.Run("Maintaining is offered", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))

		response := getAs(t, s.h, "/de/study/priming", s.cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), `id="study-priming-heading"`)

		// Today's New-word offer takes the focus layout; declining it shows the
		// details page, where the Priming link is.
		s.declineNewWordBatch()
		assert.Contains(t, getAs(t, s.h, "/de/study", s.cookies).Body.String(), `id="study-priming-link"`)

		sessionID := s.startPrimingSession(t, "6000")
		cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
		require.NoError(t, err)
		assert.Len(t, cards, 3)
	})

	t.Run("Paused is not offered", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))

		response := getAs(t, s.h, "/de/study/priming", s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		assert.NotContains(t, getAs(t, s.h, "/de/study", s.cookies).Body.String(), `id="study-priming-link"`)

		start := s.post("/study/priming/start", url.Values{"language": {"de"}, "span": {"6000"}})
		require.Equal(t, http.StatusSeeOther, start.Code)
		assert.Equal(t, "/de/study", start.Header().Get("Location"))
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
			assert.Equal(t, "/la/study", response.Header().Get("Location"), status)

			start := s.post("/study/priming/start", url.Values{"language": {"la"}, "span": {"6000"}})
			require.Equal(t, http.StatusSeeOther, start.Code)
			assert.Equal(t, "/la/study", start.Header().Get("Location"), status)
		}
		assert.Zero(t, s.primingSessions("la"), "a refused start records no session")
	})

	t.Run("no source Book says there is nothing to prime", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		// A To Read Book gives the language a prefix without a source Book.
		s.seedBook("unstarted", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2})

		response := getAs(t, s.h, "/de/study/priming", s.cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		assert.Contains(t, page, "Nothing to prime")
		assert.NotContains(t, page, `action="/study/priming/start"`)
	})

	t.Run("the start route refuses a span it does not offer", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
		s.seedPrimingBook(t)

		response := s.post("/study/priming/start", url.Values{"language": {"de"}, "span": {"5000"}})
		require.Equal(t, http.StatusBadRequest, response.Code)
	})
}
