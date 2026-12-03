package webapp

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderComprehension(t *testing.T, view comprehensionView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, ComprehensionBar(view).Render(context.Background(), &output))
	require.NoError(t, ComprehensionFigures(view).Render(context.Background(), &output))
	return output.String()
}

func TestNewComprehensionView(t *testing.T) {
	t.Parallel()

	t.Run("splits Mature from the further share in study", func(t *testing.T) {
		t.Parallel()
		view := newComprehensionView(370, 421, 1000)
		require.True(t, view.Ready)
		assert.InDelta(t, 37.0, view.MaturePct, 0.001)
		assert.InDelta(t, 5.1, view.InStudyPct, 0.001, "with words in study includes Mature, so In study is the difference")
		assert.Equal(t, "37.0%", view.MatureText)
		assert.Equal(t, "5.1%", view.InStudyText)
		assert.Equal(t, "37.0% Mature, 5.1% in study, 57.9% not yet studied", view.Label)
		assert.Equal(t, int64(1000), view.Occurrences)
		assert.Equal(t, 95, view.GapTarget)
		assert.Equal(t, int64(580), view.Gap)
	})

	t.Run("equal shares leave nothing in study", func(t *testing.T) {
		t.Parallel()
		view := newComprehensionView(40, 40, 100)
		assert.InDelta(t, 0, view.InStudyPct, 0.001)
		assert.Equal(t, "40.0% Mature, 0.0% in study, 60.0% not yet studied", view.Label)
	})

	t.Run("counts beyond the total are capped", func(t *testing.T) {
		t.Parallel()
		view := newComprehensionView(140, 150, 100)
		assert.InDelta(t, 100, view.MaturePct, 0.001)
		assert.InDelta(t, 0, view.InStudyPct, 0.001)
		assert.Zero(t, view.GapTarget, "the top band has no gap")
	})

	t.Run("an in-study count below Mature counts as Mature only", func(t *testing.T) {
		t.Parallel()
		view := newComprehensionView(50, 10, 100)
		assert.InDelta(t, 50, view.MaturePct, 0.001)
		assert.InDelta(t, 0, view.InStudyPct, 0.001)
	})

	for name, analyzable := range map[string]int64{"no analyzable occurrences": 0, "negative total": -1} {
		t.Run(name+" has no bar", func(t *testing.T) {
			t.Parallel()
			assert.False(t, newComprehensionView(0, 0, analyzable).Ready)
		})
	}
}

func TestComprehensionBarRendersSegmentsWithATextEquivalent(t *testing.T) {
	t.Parallel()
	html := renderComprehension(t, newComprehensionView(370, 421, 1000))
	requireInOrder(t, html,
		`<div class="comprehension-bar" role="img" aria-label="37.0% Mature, 5.1% in study, 57.9% not yet studied">`,
		`<span class="comprehension-bar__mature" aria-hidden="true" style="width:37.000%;"></span>`,
		`<span class="comprehension-bar__study" aria-hidden="true" style="width:5.100%;"></span>`,
		`Mature</span>`, `data-comprehension-mature>37.0%</span>`,
		`In study</span>`, `data-comprehension-in-study>5.1%</span>`,
		`To reach 95%`, `data-comprehension-gap>580 <span class="comprehension-figures__unit">words</span>`,
	)
	assert.Equal(t, 2, strings.Count(html, `class="comprehension-swatch`), "each figure has its segment's swatch")
}

func TestComprehensionBarRendersNothingWithoutCoverage(t *testing.T) {
	t.Parallel()
	assert.Empty(t, renderComprehension(t, comprehensionView{}), "degraded coverage has no bar and no figures, never 0%")
}

func TestAnalysisCoverageComprehensionReadsThePublishedCounts(t *testing.T) {
	t.Parallel()
	view := analysisCoverageComprehension(domain.AnalysisCoverage{AnalyzableTokenCount: 123456, MatureTokenCount: 45678, InStudyTokenCount: 52000})
	assert.Equal(t, "37.0%", view.MatureText)
	assert.Equal(t, "5.1%", view.InStudyText)
	assert.Equal(t, "71,606 more words to reach 95%", comprehensionGapText(view))
	assert.Empty(t, comprehensionGapText(newComprehensionView(100, 100, 100)), "no gap at the top band")
}
