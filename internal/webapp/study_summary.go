package webapp

import "github.com/justin-hayes/mouseion/internal/domain"

// studyNextSummary is the one per-language Study summary: the language the
// Study run would start with and the work left there. The Study overview's
// focus card and Reading's Study today panel both read it, so they cannot
// disagree about which language is next or what it has left.
type studyNextSummary struct {
	Language, Label string
	Status          domain.StudyStatus
	// Due is the reviews still due today; zero means they are done.
	Due int
	// BatchesLeft is the New-word batches still on offer. Zero with no reviews
	// due means the language's only work is a batch taken and not yet
	// introduced.
	BatchesLeft int
}

// nextSummary summarises the language the Study run's next would pick with
// nothing passed over; ok is false when no language has work left. batchesLeft reads
// the New-word batches left for that one language, so a caller that already
// has the figure passes it back and a caller that does not reads only this
// language's.
func (p studyRunPlan) nextSummary(batchesLeft func(language string, status domain.StudyStatus) (int, error)) (studyNextSummary, bool, error) {
	turn, ok := p.next("", nil)
	if !ok {
		return studyNextSummary{}, false, nil
	}
	summary := studyNextSummary{Language: turn.Language, Label: turn.Label, Due: turn.Due}
	for _, l := range p.Ordered {
		if l.Language == turn.Language {
			summary.Status = l.Status
		}
	}
	left, err := batchesLeft(turn.Language, summary.Status)
	if err != nil {
		return studyNextSummary{}, false, err
	}
	summary.BatchesLeft = left
	return summary, true, nil
}

// hasAcquiringOrMaintaining is whether the plan has a language Study serves that is
// Acquiring or Maintaining (not Paused).
func (p studyRunPlan) hasAcquiringOrMaintaining() bool {
	for _, l := range p.Ordered {
		if l.Group() == domain.StudyPriorityActive {
			return true
		}
	}
	return false
}
