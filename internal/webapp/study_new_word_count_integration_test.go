//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// seedIntroducedToday puts n answered review words in study with their
// introduction today, as an Already-known answer or a Keep going introduction
// leaves them, and no batch ledger row.
func (s *studyHarness) seedIntroducedToday(n int, due time.Time) {
	s.t.Helper()
	s.exec(`
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  SELECT $1, 'de', 'today' || g, 'NOUN', 'unpreparable', 'sentence-quality' FROM generate_series(1, $2::int) g
  RETURNING id, canonical_lemma)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', canonical_lemma, 'NOUN', id, $3, 'seeded', 'review', $4, 21, 5, 21, 1, $3 FROM m`,
		s.owner.ID, n, s.clock.Now(), due)
}

// The overview's batches left agrees with Today's offer: the new-word count
// caps it too, so the figure is not a batch the page would withhold.
func TestStudyOverviewNewWordCountCapsTheBatchesLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedIntroducedToday(21, berlinTime(t, 26, 9, 0))

	assert.NotContains(t, s.page(), "Learn these words", "less than a full batch is left of the allowance")
	row := s.overviewDeRow()
	assert.Contains(t, row, "None today")
	assert.NotContains(t, row, "batches left")
}
