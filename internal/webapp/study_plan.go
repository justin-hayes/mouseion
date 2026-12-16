package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyNextLanguage is a language the overview can open.
type studyNextLanguage struct {
	Language, Label string
	// Due is the incomplete entries of its plan today.
	Due int
}

// studyPlan is the learner's languages in the Study overview's automatic order
// with the work each has left. The Study overview's focus card reads it, so the
// language it names and that language's figures cannot disagree. Building it is
// a pure read: it prepares nothing and leaves the Last study language alone.
type studyPlan struct {
	// Ordered is domain.OrderStudyOverview's result.
	Ordered []domain.StudyOverviewLanguage
	// Due is the grouped count of today's plans' incomplete entries and DueErr
	// its failure: with it no language's cards left can be told, so every row
	// says its count is unavailable and the ordering keeps recent and name.
	Due    map[string]int
	DueErr error
}

// nextLanguage is the language the focus card opens now: the first served
// language with cards left in the overview's order.
func (p studyPlan) nextLanguage() (studyNextLanguage, bool) {
	language, ok := domain.NextStudyLanguage(p.Ordered)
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
// (ADR 0195 §2).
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

// studyPlanFor reads the plan. A language's cards left are the incomplete
// entries of today's plan, read from the same grouped count Today shows. The
// order then puts served languages that are not Paused with cards left first,
// the rest without next, the Paused group after them, and unserved languages
// last, each by most recent review and then name (ADR 0195 §4). A failed due
// count leaves every language without cards left in the ordering, and a failed
// last-studied read leaves every time zero: the overview degrades to recent and
// name order rather than failing or misordering.
func (h *Handler) studyPlanFor(r *http.Request, store studyLastStudiedStore, owner string, _ time.Time) (studyPlan, error) {
	shell := shellViewFromContext(r.Context())
	if shell == nil {
		return studyPlan{}, nil
	}
	due, dueErr := shell.dueCounts(r.Context())
	statuses, err := shell.statuses(r.Context())
	if err != nil {
		return studyPlan{}, err
	}
	cardsLeft := due
	if dueErr != nil {
		cardsLeft = nil
	}
	lastStudied, err := store.StudyLanguageLastStudied(r.Context(), owner)
	if err != nil {
		log.Printf("mouseion: read study last studied times: %v", err)
		lastStudied = nil
	}
	return studyPlan{
		Ordered: domain.OrderStudyOverview(studyOverviewLanguages(shell.Options, statuses, cardsLeft, lastStudied, shell.studyAvailable)),
		Due:     due,
		DueErr:  dueErr,
	}, nil
}

// studyOverviewLanguages is every listed language as the overview's ordering
// rule sees it.
func studyOverviewLanguages(options []activeStudyLanguageOption, statuses map[string]domain.StudyStatus, cardsLeft map[string]int, lastStudied map[string]time.Time, available func(language string) bool) []domain.StudyOverviewLanguage {
	languages := make([]domain.StudyOverviewLanguage, 0, len(options))
	for _, option := range options {
		languages = append(languages, domain.StudyOverviewLanguage{
			Language:    option.Language,
			Name:        studyOverviewLabel(option),
			Served:      available(option.Language),
			Status:      domain.StudyStatusOf(statuses, option.Language),
			CardsLeft:   cardsLeft[option.Language],
			LastStudied: lastStudied[option.Language],
		})
	}
	return languages
}
