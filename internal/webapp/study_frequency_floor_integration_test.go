//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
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

// A hyphenated word absent from the table still clears the floor end to end:
// the plan combines grand-mère's parts' frequencies and holds it (ADR 0160).
func TestStudyPlanOffersAHyphenatedWordWhosePartsAreFrequent(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"fr": {"grand": 5.79, "mère": 5.45}, // the hyphenated form itself is absent
	}))
	s.seedBookIn("fr", "grand-mere", testutil.CorpusWord{Lemma: "grand-mère", UPOS: "NOUN", Occurrences: 1})
	opened := getAs(t, s.h, "/fr/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("fr")
	s.clearTodayPlanFor("fr")

	plan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "fr", s.clock.Now())
	require.NoError(t, err)
	var kept []domain.StudyItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
			kept = append(kept, item.Item)
		}
	}
	require.Len(t, kept, 1, "the hyphenated word clears the floor")
	assert.Equal(t, domain.WordItem("fr", "grand-mère", "NOUN", ""), kept[0], "the plan holds it")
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
