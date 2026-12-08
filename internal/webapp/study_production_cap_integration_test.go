//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedTodaysFirstProductionAttempts seeds n words whose Production progress was
// created at now: first production attempts made today. Their material has no
// translated sentence, so none is a Production candidate; the cap counts them
// anyway.
func (s *studyHarness) seedTodaysFirstProductionAttempts(n int) {
	s.t.Helper()
	now := s.clock.Now()
	s.exec(`
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  SELECT $1, 'de', 'gezaehlt' || i, 'NOUN', 'unpreparable', 'sentence-quality'
    FROM generate_series(1, $2::int) AS i
  RETURNING id, canonical_lemma),
p AS (
  INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
    state, due, stability, difficulty, scheduled_days, reps, last_review)
  SELECT $1, 'de', m.canonical_lemma, 'NOUN', m.id, $3, 'seeded', 'review', $4, 30, 5, $5, 1, $3 FROM m
  RETURNING id)
INSERT INTO study_production_progress (owner_id, progress_id, state, due, stability, difficulty,
  scheduled_days, reps, last_review, created_at, updated_at)
SELECT $1, p.id, 'review', $4, 30, 5, 1, 1, $3, $3, $3 FROM p`,
		s.owner.ID, n, now, now.AddDate(0, 0, 30), domain.MatureDays)
}

// seedProductionReviewWord puts a Mature word in study with translated material
// from the seeded Book, not due today, and gives it Production progress created
// at createdAt and reviewed five days ago: a production review at 0.90 recall,
// below Keep going's floor.
func (s *studyHarness) seedProductionReviewWord(createdAt time.Time) domain.StudyProgress {
	s.t.Helper()
	occurrence := s.productionOccurrenceOf(s.t, "maus")
	now := s.clock.Now()
	var id string
	err := s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation)
  VALUES ($1, 'de', 'maus', 'NOUN', 'ready', $2, $3, $4, $5, $6, $7, $8, 'a small animal', 'The mouse runs fast.')
  RETURNING id),
p AS (
  INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
    state, due, stability, difficulty, scheduled_days, reps, last_review)
  SELECT $1, 'de', 'maus', 'NOUN', id, $9, 'a small animal', 'review', $10, 5, 5, $11, 6, $12 FROM m
  RETURNING id)
INSERT INTO study_production_progress (owner_id, progress_id, state, due, stability, difficulty,
  scheduled_days, reps, last_review, created_at, updated_at)
SELECT $1, id, 'review', $13, 5, 5, 1, 1, $14, $15, $15 FROM p
RETURNING progress_id::text`,
		s.owner.ID, occurrence.BookID, occurrence.RunID, occurrence.CorpusID,
		occurrence.SentenceOrdinal, occurrence.TokenOrdinal, occurrence.Sentence, occurrence.TargetWord,
		now.AddDate(0, 0, -60), now.AddDate(0, 0, 30), domain.MatureDays, now.AddDate(0, 0, -30),
		now.AddDate(0, 0, 5), now.AddDate(0, 0, -5), createdAt).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByID(id)
}

func TestStudyKeepGoingCapsFirstProductionAttemptsPerStudyDay(t *testing.T) {
	t.Parallel()
	t.Run("no first attempt is offered at the cap", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		s.seedProductionWord()
		s.seedTodaysFirstProductionAttempts(domain.KeepGoingFirstProductionsPerDay)

		page := s.keepGoingPage()
		assert.NotContains(t, page, `id="study-production-heading"`, "the day's first attempts are spent")
		assert.Contains(t, page, "Nothing worth studying now")
	})
	t.Run("a production review is still offered at the cap", func(t *testing.T) {
		t.Parallel()
		s := newProductionHarness(t)
		s.seedProductionReviewWord(s.clock.Now())
		s.seedTodaysFirstProductionAttempts(domain.KeepGoingFirstProductionsPerDay - 1)

		page := s.keepGoingPage()
		require.Contains(t, page, `id="study-production-heading"`, "Production reviews are not capped")
		assert.Contains(t, page, "The mouse runs fast.", "the review's own sentence is served")
	})
}
