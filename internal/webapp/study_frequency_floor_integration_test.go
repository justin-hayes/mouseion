//go:build integration

package webapp

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// The words the frequency-floor tests use, with the numbers the test table
// states. The corpus seeder writes the lemma as the surface, so a word's
// language frequency is its lemma's (spec #3375 Testing Decisions: fixtures
// state their own numbers).
const (
	belowFloorWord = "kabeljau"
	aboveFloorWord = "affe"
)

// floorTable is the small frequency table `useFloorTable` supplies, so no test
// here reads the real wordfreq data.
var floorTable = domain.StudyFrequencyTable{
	aboveFloorWord: 5.0, // well above the Zipf 3.0 floor
	"haus":         5.0,
	"alt":          5.0,
	"wartet":       5.0,
	"warten":       5.0,
	belowFloorWord: 2.7, // below the floor
	"zisterne":     2.7,
	"bockshorn":    2.1,
}

// useFloorTable gives the harness the table above for German and no table for
// another language.
func (s *studyHarness) useFloorTable() {
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": floorTable}))
}

// seedStudyProgressWord puts one word in study with an unpreparable material
// record, as seedReviews does, so a test can state a taken-but-not-introduced
// word or a due review without preparing it.
func (s *studyHarness) seedStudyProgressWord(t *testing.T, lemma, state string, introducedAt, due time.Time) {
	t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due)
SELECT $1, 'de', $2, 'NOUN', id, $3, 'seeded', $4, $5 FROM m`,
		s.owner.ID, lemma, introducedAt, state, due)
	require.NoError(t, err)
}
