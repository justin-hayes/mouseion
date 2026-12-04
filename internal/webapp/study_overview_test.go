package webapp

import (
	"bytes"
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyOverview(t *testing.T, rows []studyOverviewRow, startAll bool) string {
	t.Helper()
	var page bytes.Buffer
	require.NoError(t, StudyOverviewPage(domain.User{ID: "owner", Username: "learner"}, "csrf", startAll, false, rows, "", "", false).Render(context.Background(), &page))
	return page.String()
}

func TestStudyOverviewCardOffersTheStatusSwitchAsAForm(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Due: 4, BatchesLeft: 3, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
	}, true)

	assert.Contains(t, page, `action="/study/status"`)
	assert.Contains(t, page, `aria-label="German Study status: Acquiring"`)
	assert.Contains(t, page, "Study status for German")
	assert.NotRegexp(t, `(?i)\bmode\b`, page)
	assert.Contains(t, page, `name="status" value="acquiring" aria-pressed="true" disabled`)
	assert.Contains(t, page, `name="status" value="maintaining" aria-pressed="false"`)
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="false"`)
	assert.Contains(t, page, "Today offers New-word batches after the reviews.")
	assert.Contains(t, page, "Reviews and Fluency, no new words.")
	assert.Contains(t, page, "Its reviews still fall due.")
	assert.Contains(t, page, "4 reviews due")
	assert.Contains(t, page, "3 batches left")
	assert.Contains(t, page, `aria-label="Continue German"`)
	assert.Contains(t, page, `href="/de/study/reports"`, "the Reported words link stays")
	assert.Contains(t, page, `href="/de/study/evidence"`, "the Study evidence link is offered")
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
	assert.Contains(t, page, `id="study-run-start"`)
	assert.Contains(t, page, `aria-describedby="study-language-de-acquiring"`)
	assert.NotContains(t, page, `id="study-overview-done"`, "reviews are due")
}

func TestStudyOverviewPausedLanguageOffersItsStudyEvidence(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyPriorityPaused},
	}, false)

	assert.Contains(t, page, `href="/de/study/evidence"`, "Paused languages still link to Study evidence")
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
}

func TestStudyOverviewDoneStateNamesTheStudyDayStartFromTheConstant(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusMaintaining, Group: domain.StudyPriorityActive},
	}, false)

	assert.Contains(t, page, `id="study-overview-done"`)
	assert.Contains(t, page, "You&#39;re done for today")
	assert.Contains(t, page, "No reviews are due. Your next ones start with the next Study day, at 5:00.")
	assert.Contains(t, page, "Back to reading")
	assert.NotContains(t, page, `id="study-run-start"`)
}

func TestStudyOverviewWithoutLanguagesIsTheNothingToStudyState(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, nil, false)
	assert.Contains(t, page, `id="study-overview-empty"`)
	assert.Contains(t, page, "Nothing to study yet")
	assert.Contains(t, page, "Browse the Catalog")
	assert.NotContains(t, page, `id="study-overview-done"`)
}

func TestStudyOverviewUnservedLanguageHasNoControls(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{{Language: "xx", Label: "Xx", Group: domain.StudyPriorityUnserved}}, false)
	assert.Contains(t, page, "Study not available yet")
	assert.NotContains(t, page, `action="/study/status"`)
	assert.NotContains(t, page, `id="study-overview-done"`, "no served language is not done")
}

func TestStudyOverviewAllDone(t *testing.T) {
	t.Parallel()
	done := studyOverviewRow{Available: true, Status: domain.StudyStatusAcquiring}
	cases := map[string]struct {
		rows []studyOverviewRow
		want bool
	}{
		"nothing due and no batches":  {[]studyOverviewRow{done}, true},
		"a review is due":             {[]studyOverviewRow{{Available: true, Due: 1}}, false},
		"a Paused review is due":      {[]studyOverviewRow{done, {Available: true, Due: 2, Status: domain.StudyStatusPaused}}, false},
		"the count is unavailable":    {[]studyOverviewRow{{Available: true, DueUnavailable: true}}, false},
		"an Acquiring batch is left":  {[]studyOverviewRow{{Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring}}, false},
		"Maintaining ignores batches": {[]studyOverviewRow{{Available: true, BatchesLeft: 1, Status: domain.StudyStatusMaintaining}}, true},
		"none served":                 {[]studyOverviewRow{{}}, false},
		"empty":                       {nil, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyOverviewAllDone(tc.rows))
		})
	}
}

func TestStudyOverviewBadge(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "De", studyOverviewBadge("de"))
	assert.Equal(t, "Gr", studyOverviewBadge("grc"))
	assert.Empty(t, studyOverviewBadge(""))
}
