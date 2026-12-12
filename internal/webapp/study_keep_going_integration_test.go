//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"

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

func TestStudyKeepGoingGradesAnEarlyReviewAndStaysInKeepGoing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9))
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

func TestStudyKeepGoingShowsNothingWorthStudyingNow(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9))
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
	progress, err = s.h.unintroducedAboveStudyFrequencyFloor(s.ctx, s.h.services.Store.Study, s.owner.ID, "de", progress)
	require.NoError(t, err)
	now := s.clock.Now()
	contexts, err := s.store.ListStudyReviewContexts(s.ctx, s.owner.ID, "de", "")
	require.NoError(t, err)
	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	shownForms, err := s.store.StudyEvidenceForms(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	readyContexts := domain.StudyKeepGoingReadyContexts(progress, contexts, readText, shownForms)
	reading, err := s.h.loadStudyKeepGoingReading(s.ctx, s.store, s.owner.ID, "de", progress, nil, readyContexts, shownForms, now)
	require.NoError(t, err)
	choice, ok, err := domain.NextStudyKeepGoing(progress, nil, nil, nil, domain.StudyStatusAcquiring, readyContexts, reading, now, s.h.services.StudyScheduler, s.h.services.StudyRecaller)
	require.NoError(t, err)
	require.True(t, ok, "Keep going should have a card")
	return choice.Progress
}
