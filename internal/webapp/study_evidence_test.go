package webapp

import (
	"bytes"
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyEvidence(t *testing.T, view studyEvidenceView) string {
	t.Helper()
	var page bytes.Buffer
	require.NoError(t, StudyEvidencePage(domain.User{ID: "owner", Username: "learner"}, "csrf", view).Render(context.Background(), &page))
	return page.String()
}

func TestStudyEvidencePageRendersARealTableWithHeaders(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, studyEvidenceView{
		Language: "de",
		HasData:  true,
		Rows: []studyEvidenceRow{
			{Label: "Not in study", Encounters: 4, Lookups: 2, Rate: "50.0"},
			{Label: "In study, not Mature", Encounters: 3, Lookups: 1, Rate: "33.3"},
			{Label: "Mature, in a form Study has shown", Encounters: 4, Lookups: 0, Rate: "0.0"},
			{Label: "Mature, in a form Study has not shown", Encounters: 1, Lookups: 0, Rate: "0.0"},
		},
	})

	assert.Contains(t, page, `role="region" aria-labelledby="study-evidence-caption" tabindex="0"`, "the scrolling table region is reachable by keyboard")
	assert.Contains(t, page, `<table id="study-evidence" class="study-evidence">`)
	assert.Contains(t, page, `<th scope="col">Study state</th>`)
	assert.Contains(t, page, `<th scope="col" class="study-evidence__number">Encounters</th>`)
	assert.Contains(t, page, `<th scope="col" class="study-evidence__number">Lookups</th>`)
	assert.Contains(t, page, `<th scope="col" class="study-evidence__number">Lookups per 100 Encounters</th>`)
	assert.Contains(t, page, `<th scope="row">Not in study</th>`)
	assert.Contains(t, page, `<th scope="row">In study, not Mature</th>`)
	assert.Contains(t, page, `<th scope="row">Mature, in a form Study has shown</th>`)
	assert.Contains(t, page, `<th scope="row">Mature, in a form Study has not shown</th>`)
	assert.Contains(t, page, "50.0")
	assert.Contains(t, page, "33.3")
	assert.Contains(t, page, `href="/de/study"`, "the page returns to Study")
}

func TestStudyEvidencePageWithoutDeviceDataIsTheEmptyState(t *testing.T) {
	t.Parallel()
	page := renderStudyEvidence(t, studyEvidenceView{Language: "de", HasData: false})

	assert.Contains(t, page, "No Device reading yet")
	assert.Contains(t, page, `href="/devices"`)
	assert.NotContains(t, page, `id="study-evidence"`)
}

func TestStudyEvidenceRateIsADashWithoutEncounters(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "—", studyEvidenceRate(domain.StudyEvidenceTally{Lookups: 2}))
	assert.Equal(t, "50.0", studyEvidenceRate(domain.StudyEvidenceTally{Encounters: 4, Lookups: 2}))
	assert.Equal(t, "0.0", studyEvidenceRate(domain.StudyEvidenceTally{Encounters: 5}))
}
