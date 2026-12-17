//go:build integration

package webapp

import (
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checklistLinksCapabilities serves the languages the Study handler tests read.
func checklistLinksCapabilities() staticCapabilities {
	return staticCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", DisplayName: "German", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true},
		{Language: "nl", DisplayName: "Dutch", Ready: true},
		{Language: "la", DisplayName: "Latin", Ready: true},
		{Language: "grc", DisplayName: "Ancient Greek", Ready: true},
	}}}
}

// seedChecklistLinkSources gives German words met in Read text and a stated
// frequency table, so the language once offered a Checklist source.
func (s *studyHarness) seedChecklistLinkSources() {
	s.t.Helper()
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(
		"haus", "buch", "wiese", "blume", "stern",
	)}))
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "wiese", UPOS: "NOUN", Occurrences: 1},
	)
	primerBook := s.seedBook("priming",
		testutil.CorpusWord{Lemma: "blume", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "stern", UPOS: "NOUN", Occurrences: 2},
	)
	s.clearBookReadText(s.t, primerBook)
	s.markStarted(s.t, primerBook)
	s.seedCurrentReadingPosition(s.t, primerBook, 0)
	s.prepare("de")
}

// overviewRow returns one language's rendered Study overview row.
func (s *studyHarness) overviewRow(language string) string {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	_, rows := overviewRowsFromPage(s.t, response.Body.String())
	return rows[language]
}

// TestStudyChecklistEntryPointsShowNoChecklistLink holds ADR 0197 §6 across the
// Study details page and Study overview row: no Checklist link, figures or
// retired Priming/Screening links appear for any language.
func TestStudyChecklistEntryPointsShowNoChecklistLink(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		language string
		seed     func(s *studyHarness)
	}{
		"Acquiring with External frequency evidence": {
			language: "de",
			seed:     func(s *studyHarness) { s.seedChecklistLinkSources() },
		},
		"Maintaining": {
			language: "de",
			seed: func(s *studyHarness) {
				s.seedChecklistLinkSources()
				require.NoError(s.t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))
			},
		},
		"Paused": {
			language: "de",
			seed: func(s *studyHarness) {
				s.seedChecklistLinkSources()
				require.NoError(s.t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
			},
		},
		"a language without External frequency evidence": {
			language: "nl",
			seed: func(s *studyHarness) {
				s.seedBookIn("nl", "dutch-reading", testutil.CorpusWord{Lemma: "huis", UPOS: "NOUN", Occurrences: 1})
				s.prepare("nl")
			},
		},
		"Latin": {
			language: "la",
			seed: func(s *studyHarness) {
				s.seedBookIn("la", "classical", testutil.CorpusWord{Lemma: "dico", UPOS: "NOUN", Occurrences: 2})
			},
		},
		"Ancient Greek": {
			language: "grc",
			seed: func(s *studyHarness) {
				s.seedBookIn("grc", "classical", testutil.CorpusWord{Lemma: "λόγος", UPOS: "NOUN", Occurrences: 2})
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
			tc.seed(s)

			page := s.detailsPage(tc.language)
			assert.NotContains(t, page, `class="study-overview__checklist"`)
			assert.NotContains(t, page, `href="/`+tc.language+`/study/checklist"`)
			assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
			assert.NotContains(t, page, `id="study-checklist-link-coming-up"`)
			assert.NotContains(t, page, `id="study-done-priming"`)
			assert.NotContains(t, page, `href="/`+tc.language+`/study/priming"`)
			assert.NotContains(t, page, `href="/`+tc.language+`/study/screening"`)
			assert.NotContains(t, page, "common words to check")

			row := s.overviewRow(tc.language)
			assert.NotContains(t, row, `href="/`+tc.language+`/study/checklist"`)
			assert.NotContains(t, row, `class="study-overview__checklist"`)
			assert.NotContains(t, row, `id="study-checklist-link-most-common"`)
			assert.NotContains(t, row, "common words to check")
			assert.NotContains(t, row, "words checked")
			assert.NotContains(t, row, `href="/`+tc.language+`/study/priming"`)
			assert.NotContains(t, row, `href="/`+tc.language+`/study/screening"`)
			assert.Contains(t, row, `href="/`+tc.language+`/study/details"`)
		})
	}
}
