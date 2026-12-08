//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedEarlyReview puts a word in study in the Review state with ready material
// and a review not due today: its recall at now is the FSRS curve for a
// stability of 5 seen elapsed days ago. It is a Keep going Early review
// candidate, not part of Today.
func (s *studyHarness) seedEarlyReview(lemma string, elapsed int) domain.StudyProgress {
	s.t.Helper()
	now := s.clock.Now()
	due := now.AddDate(0, 0, elapsed)
	lastReview := now.AddDate(0, 0, -elapsed)
	var id string
	err := s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation)
  VALUES ($1, 'de', $2, 'NOUN', 'ready', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0,
    'Hier steht das Wort im Satz.', $2, 'meaning', 'Here stands the word in the sentence.')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
  state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', $2, 'NOUN', id, $3, 'meaning', 'review', $4, $5, 5, 1, 6, $6 FROM m
RETURNING id::text`,
		s.owner.ID, lemma, now.AddDate(0, 0, -60), due, 5.0, lastReview).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByID(id)
}

// keepGoingPage GETs the language's Keep going page.
func (s *studyHarness) keepGoingPage() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/de/study/keep-going", s.cookies).Body.String()
}

// keepGoingForm is the form every Keep going action submits: the card's word and
// the markers that keep the learner there.
func (s *studyHarness) keepGoingForm(card domain.StudyProgress) url.Values {
	return url.Values{
		"language": {"de"}, "progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)},
		"material": {card.MaterialID}, "keep-going": {"1"},
	}
}

func TestStudyKeepGoingIsLinkedOnlyWhenTodayIsDone(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.take()
	s.gradeAll()

	assert.Contains(t, s.page(), `id="study-keep-going"`, "a Done Today offers Keep going")

	stale := getAs(t, s.h, "/de/study?run=1", s.cookies).Body.String()
	assert.Contains(t, stale, `id="study-keep-going"`, "a retired run's address is the ordinary Today, so it offers Keep going")

	s.clock.Set(berlinTime(t, 26, 9, 0))
	assert.NotContains(t, s.page(), `id="study-keep-going"`, "reviews still due keep Today open")
}

func TestStudyKeepGoingRedirectsToTodayBeforeDoneAndWhenPaused(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 25, 9, 0))

	early := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusSeeOther, early.Code, "an undecided batch keeps Today open")
	assert.Equal(t, "/de/study", early.Header().Get("Location"))

	s.take()
	card := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusSeeOther, card.Code, "a card Today still shows keeps it open")
	assert.Equal(t, "/de/study", card.Header().Get("Location"))

	// Revealing the taken batch's card carries no Keep going marker, so it
	// cannot be let into Keep going either.
	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1", s.cookies)
	require.Equal(t, http.StatusSeeOther, revealed.Code, "a taken batch's card stays in Today")
	assert.Equal(t, "/de/study", revealed.Header().Get("Location"))

	paused := newStudyHarness(t)
	paused.prepared()
	paused.setStatus(domain.StudyStatusPaused)
	response := getAs(t, paused.h, "/de/study/keep-going", paused.cookies)
	require.Equal(t, http.StatusSeeOther, response.Code, "a Paused language has no Keep going")
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
}

func TestStudyKeepGoingGradesAnEarlyReviewAndStaysInKeepGoing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	word := s.seedEarlyReview("frueh", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, `id="study-card-heading"`)
	assert.Contains(t, page, ">Review<")
	assert.Contains(t, page, `id="study-keep-going-label"`)

	form := s.keepGoingForm(word)
	form.Set("grade", "got-it")
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Contains(t, location, "/de/study/keep-going", "an Early review returns to Keep going")
	assert.NotContains(t, location, "batch=done", "Keep going has no batch summary")

	graded := s.progressByID(word.ID)
	assert.Equal(t, domain.StudyStateReview, graded.Memory.State)
	assert.True(t, graded.Memory.Due.After(word.Memory.Due), "the review moved the word's next due date")

	response = getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusOK, response.Code, "Keep going still serves")
}

func TestStudyKeepGoingReportsAndDiscardsReturnToKeepGoing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	reported := s.seedEarlyReview("gemeldet", 5)
	discarded := s.seedEarlyReview("verworfen", 5)

	form := s.keepGoingForm(reported)
	form.Set("kind", "wrong_word")
	form.Set("note", "")
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/keep-going", response.Header().Get("Location"), "a report returns to Keep going")
	assert.True(t, s.progressByID(reported.ID).Held, "a reported word is held")

	response = s.post("/study/discards", s.keepGoingForm(discarded))
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study/keep-going"), "a discard returns to Keep going")
	assert.True(t, s.progressByID(discarded.ID).Held, "a discarded word is held")
}

// An unsuitable-context report in Keep going shows the reported card with its
// Undo and Next, as Today does, and never drops the learner out of the stream.
func TestStudyKeepGoingShowsTheReportedCardsUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	word := s.seedEarlyReview("gemeldet", 5)

	form := s.keepGoingForm(word)
	form.Set("kind", "unsuitable_context")
	form.Set("note", "")
	response := s.post("/study/reports", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.Contains(t, location, "/de/study/keep-going")
	require.Contains(t, location, "reported=")

	page := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, page.Code, "the reported card stays in Keep going")
	body := page.Body.String()
	assert.Contains(t, body, `id="study-reported-heading"`)
	assert.Contains(t, body, `id="study-reported-undo"`)
	assert.Contains(t, body, `id="study-reported-next"`)
	assert.Contains(t, body, `id="study-keep-going-label"`, "the header stays Keep going")
}

// A discard in Keep going keeps its Undo above the next card, as Today does.
func TestStudyKeepGoingShowsTheDiscardsUndo(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	discarded := s.seedEarlyReview("verworfen", 5)
	s.seedEarlyReview("danach", 8)

	response := s.post("/study/discards", s.keepGoingForm(discarded))
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.Contains(t, location, "/de/study/keep-going")
	require.Contains(t, location, "discarded=")

	page := getAs(t, s.h, location, s.cookies)
	require.Equal(t, http.StatusOK, page.Code, "the Undo stays in Keep going")
	body := page.Body.String()
	assert.Contains(t, body, `id="study-discarded-undo"`, "the discard's Undo is offered")
	assert.Contains(t, body, "Discarded", "the Undo names the discard")
	assert.Contains(t, body, `id="study-card-heading"`, "the next card is still served")
}

// Show answer without the script names the card it was on, so a stronger
// candidate appearing meanwhile cannot swap the card under the answer.
func TestStudyKeepGoingRevealsTheCardItShowed(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	first := s.seedEarlyReview("zuerst", 5)

	page := s.keepGoingPage()
	assert.Contains(t, page, `name="card" value="`+first.ID+`"`, "the reveal form carries the card")

	// A stronger candidate appears after the page was read: the answer page
	// must still reveal the card the learner was on.
	stronger := s.seedEarlyReview("staerker", 8)
	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1&card="+first.ID, s.cookies)
	require.Equal(t, http.StatusOK, revealed.Code)
	body := revealed.Body.String()
	assert.Contains(t, body, `name="progress" value="`+first.ID+`"`, "the card shown is the one revealed")
	assert.NotContains(t, body, `name="progress" value="`+stronger.ID+`"`)
	assert.NotContains(t, body, "data-study-answer hidden", "the answer is shown")

	// A named card that is no longer eligible falls back to the next one.
	fallback := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1&card=gone", s.cookies)
	require.Equal(t, http.StatusOK, fallback.Code)
	assert.Contains(t, fallback.Body.String(), `name="progress" value="`+stronger.ID+`"`, "the next card is revealed instead")
}

func TestStudyKeepGoingShowsNothingWorthStudyingNow(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedEarlyReview("erstes", 5)
	s.seedEarlyReview("zweites", 8)

	card := s.keepGoingCard(t)
	page := s.keepGoingPage()
	assert.Contains(t, page, `id="study-card-heading"`, "an Early review is served")

	form := s.keepGoingForm(card)
	form.Set("grade", "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/grades", form).Code)
	assert.Contains(t, s.keepGoingPage(), `id="study-card-heading"`, "the next Early review is served")

	card = s.keepGoingCard(t)
	form = s.keepGoingForm(card)
	form.Set("grade", "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/grades", form).Code)
	page = s.keepGoingPage()
	assert.Contains(t, page, "Nothing worth studying now", "Keep going ends when no candidate remains")
	assert.NotContains(t, page, `id="study-card-heading"`)
	assert.Contains(t, page, `href="/de/study"`, "the way back to Study")
}

// keepGoingCard is the word the Keep going page shows now, read the way the page
// reads it.
func (s *studyHarness) keepGoingCard(t *testing.T) domain.StudyProgress {
	t.Helper()
	progress, err := s.h.services.Store.Study.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	progress, err = s.h.unintroducedAboveStudyFrequencyFloor(s.ctx, s.owner.ID, "de", progress)
	require.NoError(t, err)
	now := s.clock.Now()
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", "")
	require.NoError(t, err)
	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	shownForms, err := s.store.StudyEvidenceForms(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	readyContexts := domain.StudyKeepGoingReadyContexts(progress, contexts, readText, shownForms)
	reading, err := s.h.loadStudyKeepGoingReading(s.ctx, s.owner.ID, "de", progress, nil, readyContexts, shownForms, now)
	require.NoError(t, err)
	choice, ok, err := domain.NextStudyKeepGoing(progress, nil, nil, nil, domain.StudyStatusAcquiring, readyContexts, reading, now, s.h.services.StudyScheduler, s.h.services.StudyRecaller)
	require.NoError(t, err)
	require.True(t, ok, "Keep going should have a card")
	return choice.Progress
}

func TestStudyKeepGoingAgainStaysAndServesTheRepeat(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9, 0))
	word := s.seedEarlyReview("nochmal", 5)

	form := s.keepGoingForm(word)
	form.Set("grade", "again")
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going", "grading Again stays in Keep going")
	assert.Equal(t, domain.StudyStateRelearning, s.progressByID(word.ID).Memory.State)

	page := getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusOK, page.Code, "the pending repeat does not hand the learner back to Today")
	assert.Contains(t, page.Body.String(), "Nothing worth studying now", "the repeat is not due yet")

	s.clock.Set(s.clock.Now().Add(11 * time.Minute))
	page = getAs(t, s.h, "/de/study/keep-going", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `id="study-card-heading"`, "the same-day repeat comes back in Keep going")
	assert.Contains(t, page.Body.String(), `action="/de/study/keep-going"`, "its Show answer stays in Keep going")
}
