//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newProductionHarness is a German harness whose dictionary index holds "haus",
// so a Production card's answer shows a forms line. No word is due and no batch
// is on offer, so Today is Done and Keep going is open.
func newProductionHarness(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t)})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	return s
}

// seedProductionWord puts "haus" in study on a Mature schedule, with ready
// material carrying a translated sentence, not due today. Its recall is below
// Keep going's floor, so a production review would be worth offering once the
// word has Production progress.
func (s *studyHarness) seedProductionWord() domain.StudyProgress {
	s.t.Helper()
	now := s.clock.Now()
	var id string
	err := s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation)
  VALUES ($1, 'de', 'haus', 'NOUN', 'ready', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0,
    'Hier steht das Haus im Satz.', 'Haus', 'a building', 'Here stands the house in the sentence.')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
  state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', 'haus', 'NOUN', id, $2, 'a building', 'review', $3, 5, 5, $4, 6, $5 FROM m
RETURNING id::text`,
		s.owner.ID, now.AddDate(0, 0, -60), now.AddDate(0, 0, 30), domain.MatureDays, now.AddDate(0, 0, -30)).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByID(id)
}

// productionProgress is the word's stored Production progress.
func (s *studyHarness) productionProgress(progressID string) (domain.ProductionProgress, bool) {
	s.t.Helper()
	rows, err := s.store.ListStudyProduction(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range rows {
		if item.ProgressID == progressID {
			return item, true
		}
	}
	return domain.ProductionProgress{}, false
}

// productionLog is the word's stored production review log.
func (s *studyHarness) productionLog(progressID string) []domain.StudyProductionReviewLog {
	s.t.Helper()
	production, ok := s.productionProgress(progressID)
	if !ok {
		return nil
	}
	logs, err := s.store.ListStudyProductionReviewLog(s.ctx, s.owner.ID, production.ID)
	require.NoError(s.t, err)
	return logs
}

func TestStudyKeepGoingServesAProductionCardForAMatureWord(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedProductionWord()

	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-production-heading"`, "the Mature word gets a Production card")
	assert.Contains(t, page, "Production")
	assert.Contains(t, page, `id="study-production-translation"`)
	assert.Contains(t, page, "Here stands the house in the sentence.", "the translation is the cue")
	assert.Contains(t, page, `<span class="study-card__blank"><span class="sr-only">Blank</span></span>`, "the word is blanked")
	assert.Contains(t, page, `id="study-production-pos"`, "the part of speech is below the sentence")
	assert.Less(t, strings.Index(page, `id="study-production-translation"`), strings.Index(page, `class="study-card__blank"`), "the translation is above the blank")
	assert.Less(t, strings.Index(page, `class="study-card__blank"`), strings.Index(page, `id="study-production-pos"`), "the part of speech is below the blank")

	assert.NotContains(t, page, "Already known", "a Production card never offers Already known")
	assert.NotContains(t, page, `class="study-session__more"`, "a Production card offers neither Discard nor a report")
	assert.Contains(t, page, "Due in 30 days", "the reason line follows the Early review's rules")
}

func TestStudyKeepGoingShowAnswerRevealsTheProductionAnswer(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedProductionWord()

	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Body.String()
	assert.Contains(t, revealed, `<mark class="study-card__target">Haus</mark>`, "Show answer marks the word in its sentence")
	assert.Contains(t, revealed, `id="study-production-headword"`, "the answer names the citation headword")
	assert.Contains(t, revealed, "Haus", "the citation headword is the word")
	assert.Contains(t, revealed, `id="study-production-gloss"`, "the answer gives the Gloss")
	assert.Contains(t, revealed, "a building")
	assert.Contains(t, revealed, `id="study-production-forms"`, "the answer gives the forms line")
	assert.Contains(t, revealed, "das Haus, die Häuser")
}

func TestStudyKeepGoingProductionGradeWritesOnlyProductionState(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	require.Empty(t, s.productionLog(word.ID), "no production grade yet")

	form := s.keepGoingForm(word)
	form.Set("reps", "0")
	form.Set("grade", "got-it")
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going", "the grade returns to Keep going")

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok, "the first grade creates Production progress")
	assert.EqualValues(t, 1, production.Memory.Reps)
	assert.Equal(t, domain.StudyStateReview, production.Memory.State, "Got it graduates the production memory, as an introduction")
	assert.EqualValues(t, 1, production.Memory.ScheduledDays, "an introducing Got it is due the next Study day")
	assert.True(t, domain.NextStudyDayStart(s.clock.Now()).Equal(production.Memory.Due))
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeGotIt, logs[0].Grade)
	assert.Equal(t, word.MaterialID, logs[0].MaterialID)
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind)

	// Study progress, the review log and maturity are untouched.
	after := s.progressByID(word.ID)
	assert.Equal(t, word.Memory.Reps, after.Memory.Reps, "a production grade never grades the recognition card")
	assert.Equal(t, word.Memory.ScheduledDays, after.Memory.ScheduledDays)
	assert.True(t, domain.IsStudyMature(after), "production never ends maturity")
	assert.Empty(t, s.reviewLog(word.ID), "a production grade never writes the review log")

	// A repeated tap of the same card is ignored.
	again := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Len(t, s.productionLog(word.ID), 1, "a repeated tap grades once")
}

func TestStudyKeepGoingProductionAgainRepeatsWithinKeepGoing(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()

	form := s.keepGoingForm(word)
	form.Set("reps", "0")
	form.Set("grade", "again")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, domain.StudyStateLearning, production.Memory.State, "Again keeps the production memory repeating")
	s.clock.Advance(2 * time.Minute)
	assert.False(t, production.Memory.Due.After(s.clock.Now()), "the repeat comes back within the same day")

	page := s.keepGoingPage()
	assert.Contains(t, page, `id="study-production-heading"`, "the repeat is served in Keep going")
	assert.Contains(t, page, `name="reps" value="1"`, "the card carries its production rep count")

	form = s.keepGoingForm(word)
	form.Set("grade", "got-it")
	form.Set("reps", "1")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	assert.Len(t, s.productionLog(word.ID), 2, "the repeat's grade appends its own log row")
	production, ok = s.productionProgress(word.ID)
	require.True(t, ok)
	assert.EqualValues(t, 2, production.Memory.Reps)
}
