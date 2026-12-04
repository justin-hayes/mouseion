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
		Language: "de",
		HasData:  true,
		Rows: []studyEvidenceRow{
			{Label: "Not in study", Encounters: 4, Lookups: 2, Rate: "50.0"},
			{Label: "In study, not Mature", Encounters: 3, Lookups: 1, Rate: "33.3"},
			{Label: "Mature, in a form Study has shown", Encounters: 4, Lookups: 0, Rate: "0.0"},
			{Label: "Mature, in a form Study has not shown", Encounters: 1, Lookups: 0, Rate: "0.0"},
		},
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
			"Not in study", "In study, not Mature",
			"Mature, in a form Study has shown", "Mature, in a form Study has not shown",
		} {
			require.Contains(t, page, `<th scope="row">`+label+`</th>`)
		}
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
	page := renderStudyEvidence(t, studyEvidenceView{Language: "de", HasData: false})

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
