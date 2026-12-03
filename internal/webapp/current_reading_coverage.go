package webapp

import (
	"github.com/justin-hayes/mouseion/internal/domain"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// The learner-facing interface is English; group evidence counts in that locale.
func readingCoverageCount(count int64) string {
	return message.NewPrinter(language.English).Sprintf("%d", count)
}

// currentReadingCoverageView is the hero's coverage: the Comprehension bar and
// its figures when the counts are ready, otherwise a word that says why they
// are not.
type currentReadingCoverageView struct {
	Bar  comprehensionView
	Word string
}

// currentReadingCoverageFor never reports zero for coverage it does not have:
// updating counts read "Updating"; missing or empty statistics read "Unavailable".
func currentReadingCoverageFor(item readingBookView) currentReadingCoverageView {
	coverage := item.Coverage
	if coverage == nil || item.StatisticsUnavailable || coverage.AnalyzableTokenCount <= 0 {
		if item.CountsUpdating {
			return currentReadingCoverageView{Word: "Updating"}
		}
		return currentReadingCoverageView{Word: "Unavailable"}
	}
	return currentReadingCoverageView{Bar: analysisCoverageComprehension(*coverage)}
}

// analysisCoverageComprehension is the Comprehension bar of a published
// analysis's coverage.
func analysisCoverageComprehension(coverage domain.AnalysisCoverage) comprehensionView {
	return newComprehensionView(coverage.MatureTokenCount, coverage.InStudyTokenCount, coverage.AnalyzableTokenCount)
}
