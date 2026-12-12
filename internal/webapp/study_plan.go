package webapp

import (
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyNextLanguage is a language the overview can open.
type studyNextLanguage struct {
	Language, Label string
	// Due is the reviews due in it today.
	Due int
}

// studyPlan is the learner's languages in Study priority order with the work
// each has left. The Study overview's focus card reads it, so the language it
// names and that language's figures cannot disagree. Building it is a pure
// read: it prepares nothing, records no batch offer and leaves the Last study
// language alone.
type studyPlan struct {
	// Ordered is domain.OrderStudyPriority's result.
	Ordered []domain.StudyPriorityLanguage
	// Due is the grouped due count and DueErr its failure: with it no language's
	// work left can be told, so none has any.
	Due    map[string]int
	DueErr error
	// WorkLeft is the languages whose Today is not done.
	WorkLeft map[string]bool
}

// nextLanguage is the language the focus card opens now: the first in Study
// priority order with work left.
func (p studyPlan) nextLanguage() (studyNextLanguage, bool) {
	language, ok := domain.NextStudyLanguage(p.Ordered, p.WorkLeft)
	if !ok {
		return studyNextLanguage{}, false
	}
	for _, l := range p.Ordered {
		if l.Language == language {
			return studyNextLanguage{Language: language, Label: l.Name, Due: p.Due[language]}, true
		}
	}
	return studyNextLanguage{}, false
}

// studyWorkLeftStore is what telling whether a language has work left reads: the
// learner's progress and the frequency floor, the New-word batch offer, and the
// Primer read that can hold Today open. It is the narrow seam the shared
// studyWorkLeft helper takes, not the handler's composite.
type studyWorkLeftStore interface {
	studyProgressStore
	studyFrequencyStore
	studyBatchOfferStore
	primerReadStore
}

// studyPlanStore is what the overview's plan reads: the Study status and
// priority the ordering starts from and the work-left seams underneath.
type studyPlanStore interface {
	studyPriorityStore
	studyWorkLeftStore
}

// studyPlanFor reads the plan. A language has work left unless Today is done
// (domain.TodayDone), read here on the same grouped due count Today shows.
// Without that count no language's work left can be told, so the plan is
// degraded (DueErr) and has none.
func (h *Handler) studyPlanFor(r *http.Request, store studyPlanStore, owner string, now time.Time) (studyPlan, error) {
	shell := shellViewFromContext(r.Context())
	if shell == nil {
		return studyPlan{}, nil
	}
	due, dueErr := shell.dueCounts(r.Context())
	statuses, err := shell.statuses(r.Context())
	if err != nil {
		return studyPlan{}, err
	}
	positions, err := store.StudyLanguagePriorities(r.Context(), owner)
	if err != nil {
		return studyPlan{}, err
	}
	plan := studyPlan{
		Ordered:  domain.OrderStudyPriority(studyPriorityLanguages(shell.Options, statuses, positions, shell.studyAvailable)),
		Due:      due,
		DueErr:   dueErr,
		WorkLeft: map[string]bool{},
	}
	if dueErr == nil {
		err = h.studyWorkLeftOf(r, store, owner, &plan, now)
	}
	return plan, err
}

// studyWorkLeftOf fills in which languages have work left: those in the
// Active group, whose Today is not done.
func (h *Handler) studyWorkLeftOf(r *http.Request, store studyWorkLeftStore, owner string, plan *studyPlan, now time.Time) error {
	for _, l := range plan.Ordered {
		if l.Group() != domain.StudyPriorityActive {
			continue
		}
		left, err := h.studyWorkLeft(r, store, owner, l, plan.Due[l.Language], now)
		if err != nil {
			return err
		}
		plan.WorkLeft[l.Language] = left
	}
	return nil
}

// studyWorkLeft is whether the language's Today is not done: reviews are due,
// a Primer batch or its cards are on hand, or a New-word batch is undecided.
// The offers are read, never recorded; recording happens only when Today shows
// them. It stops as soon as an earlier rule keeps Today open so /study avoids
// unneeded upcoming-text reads (#3677).
func (h *Handler) studyWorkLeft(r *http.Request, store studyWorkLeftStore, owner string, l domain.StudyPriorityLanguage, due int, now time.Time) (bool, error) {
	// Reviews still due keep Today open, and no offer can change that.
	if due > 0 {
		return true, nil
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, l.Language)
	if err != nil {
		return false, err
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(r.Context(), store, owner, l.Language, progress)
	if err != nil {
		return false, err
	}
	// Words taken earlier but not yet introduced are cards Today still shows,
	// while the offer is withheld, so Today is not done until they are done.
	if len(domain.StudyUnintroduced(progress, now)) > 0 {
		return true, nil
	}
	offer, err := h.studyBatchOffer(r, store, owner, l.Language, l.Status, progress, now)
	if err != nil {
		return false, err
	}
	today := domain.StudyToday{Finished: true}
	if !domain.TodayDone(today, offer.Ledger, len(offer.Batch) > 0, domain.StudyPrimerToday{}) {
		// An undecided New-word batch keeps Today open on its own, and the
		// Primer read cannot change that, so it is only made once the batch is
		// answered.
		return true, nil
	}
	primer, err := h.primerToday(r.Context(), store, newPrimerDay(owner, l.Language, now), l.Status, progress)
	if err != nil {
		return false, err
	}
	return !domain.TodayDone(today, offer.Ledger, len(offer.Batch) > 0, primer), nil
}
