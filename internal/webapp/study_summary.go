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
	// BatchesLeft is the New-word batches still on offer. Zero with no plan
	// entries left means the language's only work is a batch taken and not yet
	// introduced.
	BatchesLeft int
}

// nextSummary summarises the language the focus card opens: the first with work
// left; ok is false when no language has work left. batchesLeft reads
// the New-word batches left for that one language, so a caller that already
// has the figure passes it back and a caller that does not reads only this
// language's.
func (p studyPlan) nextSummary(batchesLeft func(language string) (int, error)) (studyNextSummary, bool, error) {
	turn, ok := p.nextLanguage()
	if !ok {
		return studyNextSummary{}, false, nil
	}
	summary := studyNextSummary{Language: turn.Language, Label: turn.Label, Due: turn.Due}
	for _, l := range p.Ordered {
		if l.Language == turn.Language {
			summary.Status = l.Status
		}
	}
	left, err := batchesLeft(turn.Language)
	if err != nil {
		return studyNextSummary{}, false, err
	}
	summary.BatchesLeft = left
	return summary, true, nil
}
