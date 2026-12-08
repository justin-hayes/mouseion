//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// Twenty words introduced today leave room for one more full batch; taking it
// reaches the thirty-word allowance, and the count, not the ledger, withholds
// the next one.
func TestStudyNewWordCountCapsTheDaysNewWordBatches(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedTwelve()
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedIntroducedToday(20, berlinTime(t, 26, 9, 0))

	require.Equal(t, 20, domain.StudyNewWordCount(s.progress(), s.clock.Now()))
	assert.Contains(t, s.page(), "Learn these words", "one full batch still fits the allowance")
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1}, s.ledger())

	s.take()
	s.gradeAll()
	assert.Equal(t, 30, domain.StudyNewWordCount(s.progress(), s.clock.Now()))
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Taken: 1}, s.ledger(),
		"the ledger still counts batches only, not the words introduced today")
	page := s.page()
	assert.NotContains(t, page, "Learn these words", "a full batch would take the count past the thirty-word allowance")
	assert.Contains(t, page, "Nothing to study right now.")

	s.take()
	assert.Len(t, s.progress(), 30, "a batch past the allowance cannot be taken")
	assert.Equal(t, 1, s.ledger().Taken)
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
