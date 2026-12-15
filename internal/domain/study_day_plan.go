package domain

import (
	"sort"
	"time"
)

// StudyDayPlanItemKind is the kind of card a daily plan entry holds (ADR 0193
// §3, §11).
type StudyDayPlanItemKind string

// AgainGap is how many further answers in the session an entry answered Again
// waits before it returns to the session (ADR 0193 §4).
const AgainGap = 5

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
	// ReturnsAfter is the plan's answer count at which an entry answered Again
	// returns; nil while fresh and after completion.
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
// incomplete entries only. Plan members are keyed by kind and identity, so a
// word's recognition and Production entries never stand in for each other. An
// entry answered Again returns once the plan's answer count reaches its
// ReturnsAfter, before fresh entries; eligible returns come in threshold order,
// then plan position and ID. Otherwise the next fresh entry is chosen by
// Today's due, learn-ahead and answerability rules over the plan's fresh
// recognition members, compared by plan position with its fresh Production
// entries. When no fresh card can serve, the earliest pending return is taken
// at once (ADR 0193 §4). A review outside the plan is never served, and an
// active entry whose word is currently unanswerable (held, withdrawn,
// discarded, re-introducing or context-replaced) is skipped so no unservable
// card is shown; a Production entry is served while its word still meets the
// Production state conditions. A plan from another Study day is history and
// serves nothing.
func NextStudyDayPlanItem(plan StudyDayPlan, progress []StudyProgress, now time.Time) (StudyDayPlanItem, bool) {
	if plan.StudyDay != "" && plan.StudyDay != StudyDay(now) {
		return StudyDayPlanItem{}, false
	}
	members := planMembers(plan, progress, now)
	if len(members) == 0 {
		return StudyDayPlanItem{}, false
	}
	if item, ok := nextReturningPlanItem(members, plan.AnswerCount, true); ok {
		return planItemWithLanguage(item, plan), true
	}
	if item, ok := nextFreshPlanItem(members, now); ok {
		return planItemWithLanguage(item, plan), true
	}
	if item, ok := nextReturningPlanItem(members, plan.AnswerCount, false); ok {
		return planItemWithLanguage(item, plan), true
	}
	return StudyDayPlanItem{}, false
}

// planMember is one active answerable entry of the plan with its word's
// progress and its place in the plan's item list.
type planMember struct {
	word  StudyProgress
	item  StudyDayPlanItem
	index int
}

// planMembers returns the plan's active, answerable entries with their
// progress, keyed by kind and identity.
func planMembers(plan StudyDayPlan, progress []StudyProgress, now time.Time) []planMember {
	byIdentity := progressByPlanIdentity(progress)
	members := make([]planMember, 0, len(plan.Items))
	for index, entry := range plan.Items {
		if !entry.Active() {
			continue
		}
		identity := planItemIdentity(entry.Item)
		word, ok := byIdentity[identity]
		if !ok {
			continue
		}
		switch entry.Kind {
		case StudyDayPlanReview:
			if studyCardExcluded(word, now) {
				continue
			}
		case StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
			if !StudyProductionEligible(word, StudyProductionEligibility{Choice: StudyProductionInclude}) {
				continue
			}
		case StudyDayPlanNewWord:
			continue
		}
		members = append(members, planMember{word: word, item: entry, index: index})
	}
	return members
}

// nextFreshPlanItem picks the next fresh entry: recognition entries by Today's
// due and learn-ahead rules, Production entries in plan order, choosing the
// earlier plan position between the two.
func nextFreshPlanItem(members []planMember, now time.Time) (StudyDayPlanItem, bool) {
	freshReviews, reviewByKey, freshProduction := freshPlanMembers(members)
	best, hasBest := nextFreshReview(reviewByKey, freshReviews, now)
	if production, ok := earliestPlanMember(freshProduction); ok && (!hasBest || planMemberBefore(production, best)) {
		best, hasBest = production, true
	}
	if !hasBest {
		return StudyDayPlanItem{}, false
	}
	return best.item, true
}

func freshPlanMembers(members []planMember) ([]StudyProgress, map[StudyItem]planMember, []planMember) {
	freshReviews := make([]StudyProgress, 0, len(members))
	reviewByKey := make(map[StudyItem]planMember, len(members))
	var freshProduction []planMember
	for _, member := range members {
		if member.item.ReturnsAfter != nil {
			continue
		}
		switch member.item.Kind {
		case StudyDayPlanReview:
			key := planItemIdentity(member.word.StudyItem)
			freshReviews = append(freshReviews, member.word)
			reviewByKey[key] = member
		case StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
			freshProduction = append(freshProduction, member)
		case StudyDayPlanNewWord:
			continue
		}
	}
	return freshReviews, reviewByKey, freshProduction
}

func nextFreshReview(reviewByKey map[StudyItem]planMember, freshReviews []StudyProgress, now time.Time) (planMember, bool) {
	if len(freshReviews) == 0 {
		return planMember{}, false
	}
	selected, ok := NextStudyReview(freshReviews, now)
	if !ok {
		return planMember{}, false
	}
	member, found := reviewByKey[planItemIdentity(selected.StudyItem)]
	return member, found
}

func earliestPlanMember(members []planMember) (planMember, bool) {
	if len(members) == 0 {
		return planMember{}, false
	}
	best := members[0]
	for _, member := range members[1:] {
		if planMemberBefore(member, best) {
			best = member
		}
	}
	return best, true
}

func planMemberBefore(a, b planMember) bool {
	if a.item.Position != b.item.Position {
		return a.item.Position < b.item.Position
	}
	return a.index < b.index
}

// nextReturningPlanItem picks the earliest returning entry: threshold order,
// then plan position and ID. eligibleOnly keeps only entries the plan's answer
// count has reached.
func nextReturningPlanItem(members []planMember, answerCount int, eligibleOnly bool) (StudyDayPlanItem, bool) {
	var returns []StudyDayPlanItem
	for _, member := range members {
		if member.item.ReturnsAfter == nil {
			continue
		}
		if eligibleOnly && answerCount < *member.item.ReturnsAfter {
			continue
		}
		returns = append(returns, member.item)
	}
	if len(returns) == 0 {
		return StudyDayPlanItem{}, false
	}
	sort.SliceStable(returns, func(i, j int) bool {
		if *returns[i].ReturnsAfter != *returns[j].ReturnsAfter {
			return *returns[i].ReturnsAfter < *returns[j].ReturnsAfter
		}
		if returns[i].Position != returns[j].Position {
			return returns[i].Position < returns[j].Position
		}
		return returns[i].ID < returns[j].ID
	})
	return returns[0], true
}

// planItemWithLanguage fills the plan's language on a selected entry whose word
// identity omits it.
func planItemWithLanguage(item StudyDayPlanItem, plan StudyDayPlan) StudyDayPlanItem {
	if item.Item.Language == "" {
		item.Item.Language = plan.Language
	}
	return item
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
