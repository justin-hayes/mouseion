package webapp

import (
	"bytes"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func renderStudyReportsPage(t *testing.T, reports ...studyReportEntry) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyReportsPage(domain.User{}, "", studyReportsView{Language: "de", Reports: reports}).Render(t.Context(), &body))
	return body.String()
}

func TestStudyReportsPageShowsHeldSentencesAsSourceLines(t *testing.T) {
	t.Parallel()

	t.Run("a multi-line sentence renders one block per source line", func(t *testing.T) {
		t.Parallel()
		page := reportPageWithBreak(t)

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`), "one block per source line")
	})

	t.Run("the target keeps its own source line", func(t *testing.T) {
		t.Parallel()
		page := reportPageWithBreak(t)

		require.Contains(t, page, `<span class="study-card__source-line">Der <mark class="study-card__target">Geist</mark></span>`)
		require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
		require.Equal(t, 1, strings.Count(page, `<mark class="study-card__target">Geist</mark>`), "one highlighted target on the correct line")
	})

	t.Run("an unmarked multi-line sentence renders its whole text as source lines", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{ID: "report-1", Word: "Geist", Before: "Der Geist\nist leicht."})

		require.Equal(t, 2, strings.Count(page, `class="study-card__source-line"`))
		require.Contains(t, page, `<span class="study-card__source-line">Der Geist</span>`)
		require.Contains(t, page, `<span class="study-card__source-line">ist leicht.</span>`)
		require.NotContains(t, page, `class="study-card__target"`)
	})

	t.Run("a sentence without an authorial break keeps the shipped inline markup exactly", func(t *testing.T) {
		t.Parallel()
		page := renderStudyReportsPage(t, studyReportEntry{
			ID: "report-1", Word: "Haus", Before: "Das ", Target: "Haus", After: " sieht gut aus.", Marked: true,
		})

		requireSentenceMarkup(t, page, `<p class="study-card__sentence" lang="de">Das <mark class="study-card__target">Haus</mark> sieht gut aus.</p>`)
		require.NotContains(t, page, `class="study-card__source-line"`)
	})
}

// reportPageWithBreak renders one report whose sentence carries an authorial
// break around the target.
func reportPageWithBreak(t *testing.T) string {
	t.Helper()
	before, target, after, marked := markTarget("Der Geist\nist leicht.", "Geist")
	return renderStudyReportsPage(t, studyReportEntry{
		ID: "report-1", Word: "Geist", Before: before, Target: target, After: after, Marked: marked,
	})
}
