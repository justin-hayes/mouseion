package webapp

import (
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// comprehensionView is one Book's Comprehension bar: the share of its
// analyzable word occurrences that is Mature, then the further share in study,
// the rest not yet studied. Ready is false when the Book has no coverage to
// show; then no bar renders, so a missing count is never drawn as 0%.
type comprehensionView struct {
	Ready bool
	// MaturePct and InStudyPct are the bar's two segments. InStudyPct is the
	// share in study but not yet Mature, so the segments never overlap.
	MaturePct   float64
	InStudyPct  float64
	MatureText  string
	InStudyText string
	// Label is the bar's text equivalent for assistive technology.
	Label string
	// Occurrences is the analyzable word occurrences the shares count.
	Occurrences int64
	// GapTarget is the next coverage band and Gap the Mature occurrences still
	// missing to reach it; GapTarget is zero at the top band.
	GapTarget int
	Gap       int64
}

// newComprehensionView reads the Book's coverage counts: mature occurrences,
// occurrences with words in study (which include the Mature ones), and the
// analyzable total. A Book without analyzable occurrences has no bar.
func newComprehensionView(mature, withInStudy, analyzable int64) comprehensionView {
	if analyzable <= 0 {
		return comprehensionView{}
	}
	mature = min(max(mature, 0), analyzable)
	withInStudy = min(max(withInStudy, mature), analyzable)
	maturePct := readingCoveragePercent(mature, analyzable)
	inStudyPct := readingCoveragePercent(withInStudy-mature, analyzable)
	view := comprehensionView{
		Ready:       true,
		MaturePct:   maturePct,
		InStudyPct:  inStudyPct,
		MatureText:  fmt.Sprintf("%.1f%%", maturePct),
		InStudyText: fmt.Sprintf("%.1f%%", inStudyPct),
		Occurrences: analyzable,
	}
	view.Label = fmt.Sprintf("%s Mature, %s in study, %.1f%% not yet studied",
		view.MatureText, view.InStudyText, readingCoveragePercent(analyzable-withInStudy, analyzable))
	view.GapTarget, view.Gap = domain.CoverageGapToNextBand(mature, analyzable)
	return view
}

// readingCoveragePercent is tokens as a percentage of the analyzable tokens,
// capped at 100. The caller has checked that analyzable is positive.
func readingCoveragePercent(tokens, analyzable int64) float64 {
	return min(float64(tokens)*100/float64(analyzable), 100)
}

// comprehensionGapText is the Mature occurrences missing to reach the next
// coverage band, or empty at the top band.
func comprehensionGapText(view comprehensionView) string {
	if view.GapTarget == 0 {
		return ""
	}
	return fmt.Sprintf("%s more words to reach %d%%", readingCoverageCount(view.Gap), view.GapTarget)
}

// percentWidth is an inline width for a bar segment of percent.
func percentWidth(percent float64) string {
	return fmt.Sprintf("width:%.3f%%", percent)
}
