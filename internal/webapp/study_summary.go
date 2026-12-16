package webapp

import "github.com/justin-hayes/mouseion/internal/domain"

// studyNextSummary is the one per-language Study summary: the language the
// focus card opens and the work left there. The Study overview reads it to name
// the next language and what it has left.
type studyNextSummary struct {
	Language, Label string
	Status          domain.StudyStatus
	// Due is the incomplete entries of today's plan; zero means they are done.
	Due int
}

// nextSummary summarises the language the focus card opens: the first with work
// left; ok is false when no language has work left.
func (p studyPlan) nextSummary() (studyNextSummary, bool) {
	turn, ok := p.nextLanguage()
	if !ok {
		return studyNextSummary{}, false
	}
	summary := studyNextSummary{Language: turn.Language, Label: turn.Label, Due: turn.Due}
	for _, l := range p.Ordered {
		if l.Language == turn.Language {
			summary.Status = l.Status
		}
	}
	return summary, true
}
