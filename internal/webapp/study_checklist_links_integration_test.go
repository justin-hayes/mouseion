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

// checklistLinksCapabilities serves the languages the Checklist link tests read.
func checklistLinksCapabilities() staticCapabilities {
	return staticCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", DisplayName: "German", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true},
		{Language: "nl", DisplayName: "Dutch", Ready: true},
		{Language: "la", DisplayName: "Latin", Ready: true},
		{Language: "grc", DisplayName: "Ancient Greek", Ready: true},
	}}}
}

// seedChecklistLinkSources gives German both Checklist sources: three
// Most-common words met in Read text and two Primer words in a Started,
// unread Current reading.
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

// detailsPageForChecklist sets New words a day to 0 and opens the language's
// Study details page, where the Checklist link and its figures live (ADR 0194
// §2).
func (s *studyHarness) detailsPageForChecklist(language string) string {
	s.t.Helper()
	require.NoError(s.t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, language, 0, s.clock.Now()))
	return getAs(s.t, s.h, "/"+language+"/study/details", s.cookies).Body.String()
}

// overviewRow returns one language's rendered Study overview row.
func (s *studyHarness) overviewRow(language string) string {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	_, rows := overviewRowsFromPage(s.t, response.Body.String())
	return rows[language]
}

// TestStudyChecklistEntryPointsCoverOfferedSources holds ADR 0191 §7 across the
// Study details page and Study overview row: one Checklist link with each
// offered source's figures, no Priming or Screening links, absent when no
// source is offered.
func TestStudyChecklistEntryPointsCoverOfferedSources(t *testing.T) {
	t.Parallel()
	t.Run("Acquiring with both sources", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
		s.seedChecklistLinkSources()

		page := s.detailsPageForChecklist("de")
		assert.Equal(t, 1, strings.Count(page, `class="study-overview__checklist"`), "details shows one Checklist link")
		assert.Contains(t, page, `href="/de/study/checklist"`)
		assert.Contains(t, page, `>Checklist<span class="metadata">`)
		assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
		assert.Contains(t, page, "2 coming up")
		assert.Contains(t, page, "Study priming")
		assert.Contains(t, page, `id="study-checklist-link-most-common">3 common words to check · 0 words checked`)
		assert.NotContains(t, page, `id="study-done-priming"`)
		assert.NotContains(t, page, `id="study-priming-link"`)
		assert.NotContains(t, page, `id="study-screening-link"`)
		assert.NotContains(t, page, `href="/de/study/priming"`)
		assert.NotContains(t, page, `href="/de/study/screening"`)

		row := s.overviewRow("de")
		assert.Contains(t, row, `href="/de/study/checklist"`)
		assert.Contains(t, row, `aria-label="Checklist for German: 2 coming up in Study priming · 3 common words to check · 0 words checked"`)
		assert.Contains(t, row, `id="study-checklist-link-coming-up"`)
		assert.Contains(t, row, "2 coming up")
		assert.Contains(t, row, "Study priming")
		assert.Contains(t, row, `id="study-checklist-link-most-common">3 common words to check · 0 words checked`)
		assert.NotContains(t, row, `href="/de/study/priming"`)
		assert.NotContains(t, row, `href="/de/study/screening"`)
		assert.NotContains(t, row, "Study status:", "an Acquiring row hides its status")
		assert.Contains(t, row, `href="/de/study/details"`)
		assert.Contains(t, row, `aria-label="Continue German"`)
		assert.NotContains(t, row, `action="/study/status"`)
		assert.NotContains(t, row, `href="/de/study/evidence"`)
		assert.NotContains(t, row, `href="/de/study/reports"`)
		assert.NotContains(t, row, `href="/de/corpus#study-discards-heading"`)
		assert.NotContains(t, row, "New words left in today's plan")
		assert.NotContains(t, row, `study-overview__new-words`)

		// A focused card page promises none of the details' Checklist link.
		require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 10, s.clock.Now()))
		s.clearTodayPlan()
		focused := s.page()
		assert.NotContains(t, focused, `class="study-overview__checklist"`)
		assert.NotContains(t, focused, `id="study-checklist-link"`)
		assert.NotContains(t, focused, `id="study-done-priming"`)
	})

	t.Run("Maintaining offers only Coming up", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
		s.seedChecklistLinkSources()
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))

		page := s.detailsPageForChecklist("de")
		assert.Contains(t, page, `class="study-overview__checklist"`)
		assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
		assert.NotContains(t, page, `id="study-checklist-link-most-common"`, "Most common is not offered")
		assert.NotContains(t, page, `id="study-priming-link"`)
		assert.NotContains(t, page, `href="/de/study/priming"`)

		row := s.overviewRow("de")
		assert.Contains(t, row, `href="/de/study/checklist"`)
		assert.Contains(t, row, `aria-label="Checklist for German: 2 coming up in Study priming"`)
		assert.Contains(t, row, "2 coming up")
		assert.Contains(t, row, "Study priming")
		assert.Contains(t, row, "Study status: Maintaining")
		assert.Contains(t, row, `href="/de/study/details"`)
		assert.NotContains(t, row, `id="study-checklist-link-most-common"`, "Most common is not offered")
	})

	t.Run("Paused offers no source", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
		s.seedChecklistLinkSources()
		require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))

		page := s.detailsPageForChecklist("de")
		assert.NotContains(t, page, `class="study-overview__checklist"`)
		assert.NotContains(t, page, `href="/de/study/checklist"`)
		assert.NotContains(t, page, `id="study-done-priming"`)
		assert.NotContains(t, page, `href="/de/study/priming"`)
		assert.NotContains(t, page, `href="/de/study/screening"`)

		row := s.overviewRow("de")
		assert.NotContains(t, row, `href="/de/study/checklist"`)
		assert.NotContains(t, row, `href="/de/study/priming"`)
		assert.NotContains(t, row, "common words to check")
		assert.Contains(t, row, "Study status: Paused")
		assert.Contains(t, row, `href="/de/study/details"`)
		assert.Contains(t, row, `aria-label="Continue German"`)
	})

	t.Run("a language without External frequency evidence offers only Coming up", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
		s.seedBookIn("nl", "dutch-reading", testutil.CorpusWord{Lemma: "huis", UPOS: "NOUN", Occurrences: 1})
		primerBook := s.seedBookIn("nl", "dutch-priming", testutil.CorpusWord{Lemma: "bloem", UPOS: "NOUN", Occurrences: 2})
		s.clearBookReadText(t, primerBook)
		s.markStarted(t, primerBook)
		s.seedCurrentReadingPosition(t, primerBook, 0)
		s.prepare("nl")

		page := s.detailsPageForChecklist("nl")
		assert.Contains(t, page, `class="study-overview__checklist"`)
		assert.Contains(t, page, `href="/nl/study/checklist"`)
		assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
		assert.Contains(t, page, "1 coming up")
		assert.NotContains(t, page, `id="study-checklist-link-most-common"`, "Dutch has no External frequency evidence")
		assert.NotContains(t, page, `href="/nl/study/priming"`)

		row := s.overviewRow("nl")
		assert.Contains(t, row, `href="/nl/study/checklist"`)
		assert.Contains(t, row, `aria-label="Checklist for Dutch: 1 coming up in Study dutch-priming"`)
		assert.Contains(t, row, "1 coming up")
		assert.Contains(t, row, "Study dutch-priming")
		assert.NotContains(t, row, `id="study-checklist-link-most-common"`, "Dutch has no External frequency evidence")
	})

	for name, language := range map[string]string{"Latin": "la", "Ancient Greek": "grc"} {
		t.Run(name+" offers no source", func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
			lemma := "dico"
			if language == "grc" {
				lemma = "λόγος"
			}
			s.seedBookIn(language, "classical", testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 2})

			page := s.detailsPageForChecklist(language)
			assert.NotContains(t, page, `class="study-overview__checklist"`)
			assert.NotContains(t, page, `href="/`+language+`/study/checklist"`)
			assert.NotContains(t, page, `id="study-done-priming"`)
			assert.NotContains(t, page, `href="/`+language+`/study/priming"`)

			row := s.overviewRow(language)
			assert.NotContains(t, row, `href="/`+language+`/study/checklist"`)
			assert.NotContains(t, row, `href="/`+language+`/study/priming"`)
			assert.NotContains(t, row, "coming up")
			assert.NotContains(t, row, "common words to check")
			assert.NotContains(t, row, "Study status:")
			assert.Contains(t, row, `href="/`+language+`/study/details"`)
		})
	}
}
