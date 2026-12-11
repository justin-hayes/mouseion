//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningWords are the words the Screening harness seeds: five German nouns
// whose stated frequencies order them, with one in study and one discarded.
func screeningWords() []testutil.CorpusWord {
	return []testutil.CorpusWord{
		{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "buch", UPOS: "NOUN", Occurrences: 6},
		{Lemma: "tisch", UPOS: "NOUN", Occurrences: 3},
		{Lemma: "wiese", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
	}
}

// screeningFrequenciesForScreening states the frequency table the harness's
// store and page share.
func screeningFrequenciesForScreening() domain.StudyFrequencySource {
	return studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 5.0, "buch": 4.5, "tisch": 4.0, "wiese": 3.8, "baum": 3.0,
	}})
}

// seedScreeningWords seeds the Book and puts Baum in study and Tisch in the
// learner's discards, so both are ineligible.
func (s *studyHarness) seedScreeningWords() {
	s.t.Helper()
	s.useFrequencies(screeningFrequenciesForScreening())
	s.seedBook("reading", screeningWords()...)
	s.seedScreeningStudyWord("baum")
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'de', 'tisch', 'NOUN', $2)`, s.owner.ID, s.clock.Now())
	require.NoError(s.t, err)
}

// seedScreeningStudyWord puts a word in study, due tomorrow so it is not a
// review Today must show.
func (s *studyHarness) seedScreeningStudyWord(lemma string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', $2, 'NOUN', id, $3, 'seeded', 'review', $4, 5, 5, 1, 1, $3 FROM m`,
		s.owner.ID, lemma, s.clock.Now(), s.clock.Now().AddDate(0, 0, 1))
	require.NoError(s.t, err)
}

// TestStudyScreeningShowsTheFirstPageInFrequencyOrder holds the page and its
// Study link: the most common word leads, a word in study and a Discarded word
// stay out, and the link counts what waits (ADR 0179 §3-4).
func TestStudyScreeningShowsTheFirstPageInFrequencyOrder(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	response := getAs(t, s.h, "/de/study/screening", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()

	first := strings.Index(page, "Haus")
	second := strings.Index(page, "Buch")
	third := strings.Index(page, "Wiese")
	require.NotEqual(t, -1, first)
	require.NotEqual(t, -1, second)
	require.NotEqual(t, -1, third)
	assert.Less(t, first, second, "the higher frequency leads")
	assert.Less(t, second, third)
	assert.NotContains(t, page, "Tisch", "a Discarded word stays out")
	assert.NotContains(t, page, "Baum", "a word in study stays out")
	assert.Contains(t, page, `id="study-screening-count">3 words waiting to be screened.`)

	studyPage := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, studyPage, `href="/de/study/screening"`)
	assert.Contains(t, studyPage, `id="study-screening-waiting">3 words waiting`)
}

// TestStudyScreeningIsOfferedOnlyForAcquiringLanguagesWithFrequencyData holds
// that Maintaining, Paused and Latin offer no Screening and link to none
// (ADR 0179 §1, §12).
func TestStudyScreeningIsOfferedOnlyForAcquiringLanguagesWithFrequencyData(t *testing.T) {
	t.Parallel()
	capabilities := staticCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", DisplayName: "German", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true},
		{Language: "la", DisplayName: "Latin", Ready: true},
	}}}
	for name, tc := range map[string]struct {
		language string
		status   domain.StudyStatus
		seed     func(*studyHarness)
	}{
		"German Maintaining": {
			language: "de", status: domain.StudyStatusMaintaining,
			seed: func(s *studyHarness) {
				s.useFrequencies(screeningFrequenciesForScreening())
				s.seedBook("reading", screeningWords()...)
			},
		},
		"German Paused": {
			language: "de", status: domain.StudyStatusPaused,
			seed: func(s *studyHarness) {
				s.useFrequencies(screeningFrequenciesForScreening())
				s.seedBook("reading", screeningWords()...)
			},
		},
		"Latin has no frequency data": {
			language: "la", status: domain.StudyStatusAcquiring,
			seed: func(s *studyHarness) {
				s.seedBookIn("la", "latin", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 2})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: capabilities})
			tc.seed(s)
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, tc.language, tc.status, s.clock.Now()))

			studyPage := getAs(t, s.h, "/"+tc.language+"/study", s.cookies)
			require.Equal(t, http.StatusOK, studyPage.Code)
			assert.NotContains(t, studyPage.Body.String(), `id="study-screening-link"`)

			response := getAs(t, s.h, "/"+tc.language+"/study/screening", s.cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, "no Screening page is offered")
			assert.Equal(t, "/"+tc.language+"/study", response.Header().Get("Location"))
		})
	}
}

// TestStudyScreeningPageWorksWithoutJavaScript holds the page is one plain GET
// with no script behind it: a learner can open it with scripting off, and
// nothing on it can be submitted yet.
func TestStudyScreeningPageWorksWithoutJavaScript(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	response := getAs(t, s.h, "/de/study/screening", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-screening-words"`)
	assert.Equal(t, 3, strings.Count(page, `class="study-screening__word"`))
	assert.NotContains(t, page, `type="checkbox"`, "nothing can be confirmed yet")
	assert.NotContains(t, page, "study-card__sentence")
}
