package domain

import (
	"sort"
	"time"
)

// StudyDayPlanItemKind is the kind of card a daily plan entry holds (ADR 0193
// §3, §11).
type StudyDayPlanItemKind string

const (
	// StudyDayPlanReview is a recognition review due at the start of the Study
	// day.
	StudyDayPlanReview StudyDayPlanItemKind = "review"
	// StudyDayPlanNewWord is a new word planned for the day.
	StudyDayPlanNewWord StudyDayPlanItemKind = "new-word"
	// StudyDayPlanProductionReview is a Production review due at the start of
	// the Study day.
	StudyDayPlanProductionReview StudyDayPlanItemKind = "production-review"
	// StudyDayPlanFirstProduction is a first Production attempt planned for the
	// day.
	StudyDayPlanFirstProduction StudyDayPlanItemKind = "first-production"
)

// StudyDayPlanRemovalReason says why an entry left the plan (§7).
type StudyDayPlanRemovalReason string

const (
	StudyDayPlanRemovedDiscarded    StudyDayPlanRemovalReason = "discarded"
	StudyDayPlanRemovedHeld         StudyDayPlanRemovalReason = "held"
	StudyDayPlanRemovedWithdrawn    StudyDayPlanRemovalReason = "withdrawn"
	StudyDayPlanRemovedReintroduced StudyDayPlanRemovalReason = "reintroduced"
	StudyDayPlanRemovedIneligible   StudyDayPlanRemovalReason = "ineligible"
	StudyDayPlanRemovedSetting      StudyDayPlanRemovalReason = "setting"
	StudyDayPlanRemovedStatus       StudyDayPlanRemovalReason = "status"
)

// StudyDayPlan is one language's daily plan for one Study day (ADR 0193 §2,
// §11). Its language is normalized; its items inherit it and are kept in
// position order.
type StudyDayPlan struct {
	ID, OwnerID string
	Language    string
	StudyDay    string
	// NoNewWordsToday is the learner's No new words today choice for the day.
	NoNewWordsToday bool
	// AnswerCount is the running count of answers given in the session.
	AnswerCount int
	CreatedAt   time.Time
	// StartedAt is when Today first served a card from the plan or first showed
	// its finished state; zero until then.
	StartedAt time.Time
	Items     []StudyDayPlanItem
}

// StudyDayPlanItem is one entry of a daily plan. The word's identity is the
// Study item the plan owns (the plan owns the language). Zero times map to
// SQL NULL, as does a nil ReturnsAfter.
type StudyDayPlanItem struct {
	ID, PlanID string
	Position   int64
	Kind       StudyDayPlanItemKind
	Item       StudyItem
	ShownAt    time.Time
	// CompletedAt is set when the entry's card is answered Got it (or Already
	// known for a new word). An entry answered Again stays incomplete.
	CompletedAt time.Time
	RemovedAt   time.Time
	// RemovedReason says why the entry left the plan, empty while active.
	RemovedReason StudyDayPlanRemovalReason
	// ReturnsAfter is reserved for §4's Again gap; nil until set.
	ReturnsAfter *int
}

// PlanStudyDayReviews plans the day's recognition review entries: every review
// belonging to the Study day's due set at dayStart, in due order. A day-scale
// review due anywhere in the Study day or earlier, and not answered that Study
// day, belongs to it, as does a prior-day relearning repeat due by the day's
// start. Held, withdrawn, re-introducing, context-replaced, new and learning
// words are left out, and a review coming due after dayStart is not added. Only
// review entries are planned in this release.
func PlanStudyDayReviews(progress []StudyProgress, dayStart time.Time) []StudyDayPlanItem {
	candidates := make([]StudyProgress, 0, len(progress))
	for _, word := range progress {
		if word.Memory.State != StudyStateReview && word.Memory.State != StudyStateRelearning {
			continue
		}
		if !StudyCardIsDue(word, dayStart) {
			continue
		}
		candidates = append(candidates, word)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return studyReviewBefore(candidates[i], candidates[j], dayStart)
	})
	items := make([]StudyDayPlanItem, 0, len(candidates))
	for i, word := range candidates {
		items = append(items, StudyDayPlanItem{
			Position: int64(i),
			Kind:     StudyDayPlanReview,
			Item:     word.StudyItem,
		})
	}
	return items
}

// NextStudyDayPlanItem picks the next card to serve from the plan's active
// incomplete entries only, reusing Today's due, learn-ahead and answerability
// rules for recognition entries and the plan's order for Production entries.
// Plan members are keyed by kind and identity, so a word's recognition and
// Production entries never stand in for each other. A review outside the plan
// is never served. An active recognition entry whose word is currently
// unanswerable (held, withdrawn, discarded, re-introducing or context-replaced)
// is skipped so no unservable card is shown; a Production entry is served while
// its word still meets the Production state conditions. A Production entry
// answered Again waits for its ReturnsAfter answer count unless no other card
// is left. A plan from another Study day is history and serves nothing.
func NextStudyDayPlanItem(plan StudyDayPlan, progress []StudyProgress, now time.Time) (StudyDayPlanItem, bool) {
	if plan.StudyDay != "" && plan.StudyDay != StudyDay(now) {
		return StudyDayPlanItem{}, false
	}
	byIdentity := progressByPlanIdentity(progress)
	reviewMembers := make([]StudyProgress, 0, len(plan.Items))
	reviewItems := make(map[studyDayPlanMemberKey]studyDayPlanCandidate, len(plan.Items))
	var production, blocked []studyDayPlanCandidate
	for index, entry := range plan.Items {
		if !entry.CompletedAt.IsZero() || !entry.RemovedAt.IsZero() {
			continue
		}
		key := studyDayPlanMemberKey{Kind: entry.Kind, Item: planItemIdentity(entry.Item)}
		word, ok := byIdentity[key.Item]
		if !ok {
			continue
		}
		candidate := studyDayPlanCandidate{entry: entry, index: index}
		switch entry.Kind {
		case StudyDayPlanReview:
			if studyCardExcluded(word, now) {
				continue
			}
			reviewMembers = append(reviewMembers, word)
			reviewItems[key] = candidate
		case StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
			if !StudyProductionEligible(word, StudyProductionEligibility{Choice: StudyProductionInclude}) {
				continue
			}
			if productionGapOpen(plan, entry) {
				production = append(production, candidate)
			} else {
				blocked = append(blocked, candidate)
			}
		}
	}
	productionChoice, hasProduction := earliestStudyDayPlanCandidate(production)

	var reviewChoice studyDayPlanCandidate
	hasReview := false
	if len(reviewMembers) > 0 {
		if selected, ok := NextStudyReview(reviewMembers, now); ok {
			key := studyDayPlanMemberKey{Kind: StudyDayPlanReview, Item: planItemIdentity(selected.StudyItem)}
			reviewChoice, hasReview = reviewItems[key]
		}
	}
	languageOf := func(candidate studyDayPlanCandidate) studyDayPlanCandidate {
		if candidate.entry.Item.Language == "" {
			candidate.entry.Item.Language = plan.Language
		}
		return candidate
	}
	switch {
	case hasReview && hasProduction:
		if studyDayPlanCandidateBefore(productionChoice, reviewChoice) {
			return languageOf(productionChoice).entry, true
		}
		return languageOf(reviewChoice).entry, true
	case hasReview:
		return languageOf(reviewChoice).entry, true
	case hasProduction:
		return languageOf(productionChoice).entry, true
	}
	if only, ok := earliestStudyDayPlanCandidate(blocked); ok {
		return languageOf(only).entry, true
	}
	return StudyDayPlanItem{}, false
}

// studyDayPlanCandidate is one plan entry with its place in Items, for
// deterministic ordering when positions tie (legacy tests without positions).
type studyDayPlanCandidate struct {
	entry StudyDayPlanItem
	index int
}

func earliestStudyDayPlanCandidate(candidates []studyDayPlanCandidate) (studyDayPlanCandidate, bool) {
	if len(candidates) == 0 {
		return studyDayPlanCandidate{}, false
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if studyDayPlanCandidateBefore(candidate, best) {
			best = candidate
		}
	}
	return best, true
}

func studyDayPlanCandidateBefore(a, b studyDayPlanCandidate) bool {
	if a.entry.Position != b.entry.Position {
		return a.entry.Position < b.entry.Position
	}
	return a.index < b.index
}

// studyDayPlanMemberKey keys a plan member by kind and vocabulary identity; the
// plan owns the language, so Language is omitted from the identity.
type studyDayPlanMemberKey struct {
	Kind StudyDayPlanItemKind
	Item StudyItem
}

func planItemIdentity(item StudyItem) StudyItem {
	item.Language = ""
	return item
}

func progressByPlanIdentity(progress []StudyProgress) map[StudyItem]StudyProgress {
	byIdentity := make(map[StudyItem]StudyProgress, len(progress))
	for _, word := range progress {
		byIdentity[planItemIdentity(word.StudyItem)] = word
	}
	return byIdentity
}

func productionGapOpen(plan StudyDayPlan, entry StudyDayPlanItem) bool {
	return entry.ReturnsAfter == nil || plan.AnswerCount >= *entry.ReturnsAfter
}

// Remaining is how many entries of the plan are still incomplete: neither
// completed nor removed. An entry answered Again stays incomplete and is
// counted once.
func (p StudyDayPlan) Remaining() int {
	remaining := 0
	for _, item := range p.Items {
		if item.CompletedAt.IsZero() && item.RemovedAt.IsZero() {
			remaining++
		}
	}
	return remaining
}

// Finished reports whether every entry still in the plan is complete.
func (p StudyDayPlan) Finished() bool {
	return p.Remaining() == 0
}
