package webapp

import (
	"bytes"
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func renderStudyEvidence(t *testing.T, view studyEvidenceView) string {
	t.Helper()
	var page bytes.Buffer
	require.NoError(t, StudyEvidencePage(domain.User{ID: "owner", Username: "learner"}, "csrf", view).Render(context.Background(), &page))
	return page.String()
}

func populatedStudyEvidenceView() studyEvidenceView {
	return studyEvidenceView{
		Language:   "de",
		HasEvents:  true,
		HasReviews: true,
		Rows: []studyEvidenceRow{
			{Label: "Not in study, primed", Encounters: 2, Lookups: 0, Rate: "0.0"},
			{Label: "Not in study, not primed", Encounters: 4, Lookups: 2, Rate: "50.0"},
			{Label: "In study, not Mature", Encounters: 3, Lookups: 1, Rate: "33.3"},
			{Label: "Mature, in a form Study has shown", Encounters: 4, Lookups: 0, Rate: "0.0"},
			{Label: "Mature, in a Distinct form Study has not shown", Encounters: 2, Lookups: 1, Rate: "50.0"},
			{Label: "Mature, in another form Study has not shown", Encounters: 1, Lookups: 0, Rate: "0.0"},
		},
		AgainRows: []studyEvidenceAgainRow{
			{Label: "With a Review context", Reviews: 4, Again: 1, Rate: "25.0"},
			{Label: "With the introducing sentence", Reviews: 2, Again: 1, Rate: "50.0"},
		},
		Readiness: studyEvidenceReadiness{Used: 4, Qualifying: 6, Share: "66.7"},
	}
}

func TestStudyEvidencePageRendersARealTableWithHeaders(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, populatedStudyEvidenceView())

	t.Run("the scrolling region is reachable by keyboard", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `class="table-region" role="region" aria-label="Lookups per 100 Encounters by Study state" tabindex="0"`)
	})
	t.Run("the table has a caption naming its measure", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<caption class="sr-only">Lookups per 100 Encounters by Study state at the moment the word was met</caption>`)
	})
	t.Run("every column has a header", func(t *testing.T) {
		t.Parallel()
		for _, header := range []string{
			`<th scope="col">Study state</th>`,
			`<th scope="col" class="study-evidence__number">Encounters</th>`,
			`<th scope="col" class="study-evidence__number">Lookups</th>`,
			`<th scope="col" class="study-evidence__number">Lookups per 100 Encounters</th>`,
		} {
			require.Contains(t, page, header)
		}
	})
	t.Run("every row has a row header", func(t *testing.T) {
		t.Parallel()
		for _, label := range []string{
			"Not in study, primed", "Not in study, not primed", "In study, not Mature",
			"Mature, in a form Study has shown",
			"Mature, in a Distinct form Study has not shown",
			"Mature, in another form Study has not shown",
		} {
			require.Contains(t, page, `<th scope="row">`+label+`</th>`)
		}
	})
	t.Run("the two not-in-study rows carry their counts and rates", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<tr data-study-state="Not in study, primed"><th scope="row">Not in study, primed</th>`+
			`<td class="study-evidence__number">2</td><td class="study-evidence__number">0</td>`+
			`<td class="study-evidence__number">0.0</td></tr>`)
		require.Contains(t, page, `<tr data-study-state="Not in study, not primed"><th scope="row">Not in study, not primed</th>`+
			`<td class="study-evidence__number">4</td><td class="study-evidence__number">2</td>`+
			`<td class="study-evidence__number">50.0</td></tr>`)
	})
	t.Run("the note says the groups are not matched", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `data-study-evidence-primed-note`)
		require.Contains(t, page, "The primed and not-primed groups are not matched, so the comparison is indicative.")
	})
	t.Run("the rates are shown", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "50.0")
		require.Contains(t, page, "33.3")
	})
	t.Run("the page returns to Study", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/de/study"`)
	})
}

func TestStudyEvidencePageRendersTheAgainRateTable(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, populatedStudyEvidenceView())

	t.Run("the second table has its own accessible name", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `role="region" aria-label="Again rate on Mature reviews"`)
	})
	t.Run("the table has a caption", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<caption class="sr-only">Again rate on Mature reviews with a Review context against with the introducing sentence</caption>`)
	})
	t.Run("every column has a header", func(t *testing.T) {
		t.Parallel()
		for _, header := range []string{
			`<th scope="col">Context</th>`,
			`<th scope="col" class="study-evidence__number">Reviews</th>`,
			`<th scope="col" class="study-evidence__number">Again</th>`,
			`<th scope="col" class="study-evidence__number">Again rate</th>`,
		} {
			require.Contains(t, page, header)
		}
	})
	t.Run("both rows have row headers and their counts", func(t *testing.T) {
		t.Parallel()
		for _, row := range []string{"With a Review context", "With the introducing sentence"} {
			require.Contains(t, page, `<th scope="row">`+row+`</th>`)
		}
		require.Contains(t, page, `data-study-context="With a Review context"`)
		require.Contains(t, page, `data-study-context="With the introducing sentence"`)
		require.Contains(t, page, "25.0")
		require.Contains(t, page, "50.0")
	})
	t.Run("readiness shows its count and share", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "66.7% (4 of 6 Mature reviews used a Review context)")
	})
	t.Run("the page does not state the gate", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "80%")
		require.NotContains(t, page, "four weeks")
	})
}

func TestStudyEvidencePageShowsWordsWaitingForAReadSentence(t *testing.T) {
	t.Parallel()
	t.Run("the count is named in the page's words", func(t *testing.T) {
		t.Parallel()
		view := populatedStudyEvidenceView()
		view.WaitingWords = 2
		page := renderStudyEvidence(t, view)
		require.Contains(t, page, `data-study-evidence-waiting`)
		require.Contains(t, page, "2 new words are waiting for a sentence you've read.")
	})
	t.Run("one waiting word reads in the singular", func(t *testing.T) {
		t.Parallel()
		view := populatedStudyEvidenceView()
		view.WaitingWords = 1
		require.Contains(t, renderStudyEvidence(t, view), "1 new word is waiting for a sentence you've read.")
	})
	t.Run("no waiting words hides the line", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, renderStudyEvidence(t, populatedStudyEvidenceView()), `data-study-evidence-waiting`)
	})
	t.Run("the line renders without any Device events or reviews", func(t *testing.T) {
		t.Parallel()
		page := renderStudyEvidence(t, studyEvidenceView{Language: "de", WaitingWords: 3})
		require.Contains(t, page, "3 new words are waiting for a sentence you've read.")
	})
}

func TestStudyEvidenceRateIsADashWithoutReviews(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, studyEvidenceView{
		Language:   "de",
		HasReviews: true,
		AgainRows: []studyEvidenceAgainRow{
			{Label: "With a Review context", Rate: studyEvidenceAgainRate(domain.StudyEvidenceContextTally{})},
			{Label: "With the introducing sentence", Rate: studyEvidenceAgainRate(domain.StudyEvidenceContextTally{})},
		},
		Readiness: studyEvidenceReadiness{Share: "—"},
	})
	require.Contains(t, page, "— no Mature reviews yet")
}

func TestStudyEvidenceErrorPageExplainsWhatToDo(t *testing.T) {
	t.Parallel()
	var page bytes.Buffer
	require.NoError(t, StudyEvidenceErrorPage(domain.User{ID: "owner", Username: "learner"}, "csrf", "de").Render(context.Background(), &page))
	body := page.String()

	t.Run("it says what happened and what to do next", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, body, `role="alert"`)
		require.Contains(t, body, "Study evidence could not be loaded. Nothing was changed. Reload the page to try again, or go back to Study.")
	})
	t.Run("it returns to Study", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, body, `href="/de/study"`)
	})
}

func TestStudyEvidencePageWithoutDeviceDataIsTheEmptyState(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, studyEvidenceView{Language: "de"})

	t.Run("it explains the empty state", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "No Device reading yet")
	})
	t.Run("it links to Devices & sync", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/devices"`)
		require.Contains(t, page, "Devices &amp; sync")
	})
	t.Run("it shows no table", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "<table>")
	})
}

func TestStudyEvidencePageNamesEachTablesMissingEvidence(t *testing.T) {
	t.Parallel()
	t.Run("with reviews but no Device events the Again table still renders", func(t *testing.T) {
		t.Parallel()
		page := renderStudyEvidence(t, studyEvidenceView{
			Language:   "de",
			HasReviews: true,
			AgainRows: []studyEvidenceAgainRow{
				{Label: "With a Review context", Reviews: 2, Again: 1, Rate: "50.0"},
				{Label: "With the introducing sentence", Rate: "—"},
			},
			Readiness: studyEvidenceReadiness{Used: 2, Qualifying: 2, Share: "100.0"},
		})
		require.Contains(t, page, `data-study-evidence-events`)
		require.NotContains(t, page, `data-study-state="`)
		require.Contains(t, page, `data-study-context="With a Review context"`)
		require.NotContains(t, page, `data-study-evidence-reviews`)
	})
	t.Run("with Device events but no reviews the Lookups table still renders", func(t *testing.T) {
		t.Parallel()
		page := renderStudyEvidence(t, studyEvidenceView{
			Language:  "de",
			HasEvents: true,
			Rows:      []studyEvidenceRow{{Label: "Not in study, not primed", Encounters: 1, Rate: "0.0"}},
		})
		require.NotContains(t, page, `data-study-evidence-events`)
		require.Contains(t, page, `data-study-state="Not in study, not primed"`)
		require.Contains(t, page, `data-study-evidence-reviews`)
		require.NotContains(t, page, `data-study-context="`)
	})
}

func TestStudyEvidenceRateIsADashWithoutEncounters(t *testing.T) {
	t.Parallel()
	t.Run("no Encounters shows a dash", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "—", studyEvidenceRate(domain.StudyEvidenceTally{Lookups: 2}))
	})
	t.Run("half", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "50.0", studyEvidenceRate(domain.StudyEvidenceTally{Encounters: 4, Lookups: 2}))
	})
	t.Run("no Lookups", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "0.0", studyEvidenceRate(domain.StudyEvidenceTally{Encounters: 5}))
	})
}
