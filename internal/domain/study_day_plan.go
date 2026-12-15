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

// Active reports whether the entry still belongs to the plan: it is neither
// completed nor removed (§5, §7).
func (i StudyDayPlanItem) Active() bool {
	return i.CompletedAt.IsZero() && i.RemovedAt.IsZero()
}

// NextStudyDayPlanItem picks the next card to serve from the plan's active
// incomplete entries only, reusing Today's due, learn-ahead and answerability
// rules over the plan's members. A review outside the plan is never served. An
// active entry whose word is currently unanswerable (held, withdrawn,
// discarded, re-introducing or context-replaced) is skipped so no unservable
// card is shown. A plan from another Study day is history and serves nothing.
func NextStudyDayPlanItem(plan StudyDayPlan, progress []StudyProgress, now time.Time) (StudyDayPlanItem, bool) {
	if plan.StudyDay != "" && plan.StudyDay != StudyDay(now) {
		return StudyDayPlanItem{}, false
	}
	members, itemOf := planMemberProgress(plan, progress, now)
	if len(members) == 0 {
		return StudyDayPlanItem{}, false
	}
	selected, ok := NextStudyReview(members, now)
	if !ok {
		return StudyDayPlanItem{}, false
	}
	item, ok := itemOf[selected.StudyItem]
	if !ok {
		return StudyDayPlanItem{}, false
	}
	if item.Item.Language == "" {
		item.Item.Language = plan.Language
	}
	return item, true
}

// planMemberProgress returns the progress of the plan's active, answerable
// entries and the entry for each progress, ready for NextStudyReview.
func planMemberProgress(plan StudyDayPlan, progress []StudyProgress, now time.Time) ([]StudyProgress, map[StudyItem]StudyDayPlanItem) {
	byIdentity := make(map[StudyItem]StudyProgress, len(progress))
	for _, word := range progress {
		byIdentity[word.StudyItem] = word
	}
	members := make([]StudyProgress, 0, len(plan.Items))
	itemOf := make(map[StudyItem]StudyDayPlanItem, len(plan.Items))
	for _, entry := range plan.Items {
		if !entry.Active() {
			continue
		}
		identity := entry.Item
		if identity.Language == "" {
			identity.Language = plan.Language
		}
		word, ok := progressForPlanItem(byIdentity, identity)
		if !ok || studyCardExcluded(word, now) {
			continue
		}
		members = append(members, word)
		itemOf[word.StudyItem] = entry
	}
	return members, itemOf
}

// progressForPlanItem finds the progress of a plan entry's identity. The plan
// owns the language, so the language is not compared when one side omits it.
func progressForPlanItem(byIdentity map[StudyItem]StudyProgress, identity StudyItem) (StudyProgress, bool) {
	if word, ok := byIdentity[identity]; ok {
		return word, true
	}
	if identity.Language == "" {
		return StudyProgress{}, false
	}
	for wordID, word := range byIdentity {
		if wordID.ItemKind == identity.ItemKind && wordID.CanonicalLemma == identity.CanonicalLemma &&
			wordID.UPOS == identity.UPOS && wordID.LexicalDiscriminator == identity.LexicalDiscriminator {
			return word, true
		}
	}
	return StudyProgress{}, false
}

// Remaining is how many entries of the plan are still incomplete: neither
// completed nor removed. An entry answered Again stays incomplete and is
// counted once.
func (p StudyDayPlan) Remaining() int {
	remaining := 0
	for _, item := range p.Items {
		if item.Active() {
			remaining++
		}
	}
	return remaining
}

// Finished reports whether every entry still in the plan is complete.
func (p StudyDayPlan) Finished() bool {
	return p.Remaining() == 0
}
