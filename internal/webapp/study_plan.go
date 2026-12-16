package webapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyNextLanguage is a language the overview can open.
type studyNextLanguage struct {
	Language, Label string
	// Due is the incomplete entries of its plan today.
	Due int
	// NewWordsLeft is the active incomplete new words left in its plan today.
	NewWordsLeft int
}

// studyPlan is the learner's languages in Study priority order with the work
// each has left. The Study overview's focus card reads it, so the language it
// names and that language's figures cannot disagree. Building it is a pure
// read: it prepares nothing and leaves the Last study language alone.
type studyPlan struct {
	// Ordered is domain.OrderStudyPriority's result.
	Ordered []domain.StudyPriorityLanguage
	// Due is the grouped count of today's plans' incomplete entries and DueErr
	// its failure: with it no language's work left can be told, so none has any.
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

// activePlannedNewWords is the set of word identities holding an active
// new-word entry in the language's plan for today (ADR 0193 §3, §10). Checklist
// and Pre-screen reads reserve these words while their entry is active, without
// counting them as Study progress.
func (h *Handler) activePlannedNewWords(ctx context.Context, owner, language string, now time.Time) (map[domain.StudyItem]bool, error) {
	plan, err := h.ensureStudyDayPlan(ctx, owner, language, now)
	if err != nil {
		return nil, err
	}
	return plan.ActiveNewWordIdentities(), nil
}

// plannedNewWordsRead reads the active planned new-word set at now.
type plannedNewWordsRead func(ctx context.Context, owner, language string, now time.Time) (map[domain.StudyItem]bool, error)

// plannedNewWordsReadOnly reads the active new-word identities from the
// language's existing plan for today, without making a missing plan. The Study
// details page reads Checklist figures with it so opening it prepares nothing
// (ADR 0194 §2).
func (h *Handler) plannedNewWordsReadOnly(ctx context.Context, owner, language string, now time.Time) (map[domain.StudyItem]bool, error) {
	store := h.services.Store.Study
	if store == nil {
		return map[domain.StudyItem]bool{}, nil
	}
	plan, err := store.GetStudyDayPlan(ctx, owner, language, domain.StudyDay(now))
	if errors.Is(err, domain.ErrNotFound) {
		return map[domain.StudyItem]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	return plan.ActiveNewWordIdentities(), nil
}

// reservedPlannedNewWord reports whether identity (normalized to language) is
// held by an active planned new-word entry.
func reservedPlannedNewWord(reserved map[domain.StudyItem]bool, language string, identity domain.StudyItem) bool {
	if len(reserved) == 0 {
		return false
	}
	normalized := domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
	return reserved[normalized]
}

// studyPlanFor reads the plan. A language has work left when it is in the
// Active priority group and its plan still holds an incomplete entry, read from
// the same grouped count Today shows. Without that count no language's work
// left can be told, so the plan is degraded (DueErr) and has none.
func (h *Handler) studyPlanFor(r *http.Request, store studyPriorityStore, owner string, _ time.Time) (studyPlan, error) {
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
		h.studyWorkLeftOf(&plan)
	}
	return plan, nil
}

// studyWorkLeftOf fills in which languages have work left: those in the
// Active priority group whose plan still has an incomplete entry.
func (h *Handler) studyWorkLeftOf(plan *studyPlan) {
	for _, l := range plan.Ordered {
		if l.Group() != domain.StudyPriorityActive {
			continue
		}
		plan.WorkLeft[l.Language] = plan.Due[l.Language] > 0
	}
}
