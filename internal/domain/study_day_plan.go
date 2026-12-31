package domain

import (
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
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
	StudyDayPlanRemovedMarkedKnown  StudyDayPlanRemovalReason = "marked_known"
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
// start and a prior-day graded learning card whose repeat the boundary caps
// (ADR 0193 §3, §8). Held, withdrawn, re-introducing, context-replaced, new
// words and learning cards graded today are left out, and a review coming due
// after dayStart is not added.
func PlanStudyDayReviews(progress []StudyProgress, dayStart time.Time) []StudyDayPlanItem {
	candidates := make([]StudyProgress, 0, len(progress))
	for _, word := range progress {
		switch word.Memory.State {
		case StudyStateReview, StudyStateRelearning:
		case StudyStateLearning:
			if word.Memory.LastReview.IsZero() || !word.Memory.LastReview.Before(dayStart) {
				continue
			}
		case StudyStateNew:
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
// recognition members, compared by plan position with its fresh new-word and
// Production entries. When no fresh card can serve, the earliest pending return
// is taken at once (ADR 0193 §4). A review outside the plan is never served, and
// an active entry whose word is currently unanswerable (held, withdrawn,
// discarded, re-introducing or context-replaced) is skipped so no unservable
// card is shown; a new-word entry is served while it has no progress row yet or
// keeps only an untouched one, and a Production entry is served while its word
// still meets the Production state conditions. A plan from another Study day is
// history and serves nothing.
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

// nextFreshPlanItem picks the next fresh entry from the stored blend: today's
// due and learn-ahead rules choose the recognition review, new words and
// Production entries come in plan order, and the earlier plan position wins
// among them.
func nextFreshPlanItem(members []planMember, now time.Time) (StudyDayPlanItem, bool) {
	freshReviews, reviewByKey, freshEntries := freshPlanMembers(members)
	best, hasBest := nextFreshReview(reviewByKey, freshReviews, now)
	if entry, ok := earliestPlanMember(freshEntries); ok && (!hasBest || planMemberBefore(entry, best)) {
		best, hasBest = entry, true
	}
	if !hasBest {
		return StudyDayPlanItem{}, false
	}
	return best.item, true
}

func freshPlanMembers(members []planMember) ([]StudyProgress, map[StudyItem]planMember, []planMember) {
	freshReviews := make([]StudyProgress, 0, len(members))
	reviewByKey := make(map[StudyItem]planMember, len(members))
	freshEntries := make([]planMember, 0, len(members))
	for _, member := range members {
		if member.item.ReturnsAfter != nil {
			continue
		}
		switch member.item.Kind {
		case StudyDayPlanReview:
			if !member.hasWord {
				continue
			}
			key := planItemIdentity(member.word.StudyItem, member.language)
			freshReviews = append(freshReviews, member.word)
			reviewByKey[key] = member
		case StudyDayPlanNewWord, StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
			freshEntries = append(freshEntries, member)
		}
	}
	return freshReviews, reviewByKey, freshEntries
}

func nextFreshReview(reviewByKey map[StudyItem]planMember, freshReviews []StudyProgress, now time.Time) (planMember, bool) {
	if len(freshReviews) == 0 {
		return planMember{}, false
	}
	selected, ok := NextStudyReview(freshReviews, now)
	if !ok {
		return planMember{}, false
	}
	member, found := reviewByKey[planItemIdentity(selected.StudyItem, selected.Language)]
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

// planItemIdentity fills the plan's language on an identity that omits it.
func planItemIdentity(item StudyItem, language string) StudyItem {
	if item.Language == "" {
		item.Language = language
	}
	return item
}

// planMember is one active answerable entry of the plan with its word's
// progress when one exists.
type planMember struct {
	word     StudyProgress
	hasWord  bool
	item     StudyDayPlanItem
	language string
	index    int
}

// planMembers returns the plan's active, answerable entries, keyed by kind and
// identity.
//
//nolint:gocognit // membership applies each entry kind's serving rule in one place.
func planMembers(plan StudyDayPlan, progress []StudyProgress, now time.Time) []planMember {
	members := make([]planMember, 0, len(plan.Items))
	for index, entry := range plan.Items {
		if !entry.Active() {
			continue
		}
		identity := planItemIdentity(entry.Item, plan.Language)
		word, found := ProgressForPlanItem(progress, identity)
		switch entry.Kind {
		case StudyDayPlanReview:
			if !found || studyCardExcluded(word, now) {
				continue
			}
			members = append(members, planMember{word: word, hasWord: true, item: entry, language: plan.Language, index: index})
		case StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
			if !found || !StudyProductionEligible(word, StudyProductionEligibility{Choice: StudyProductionInclude}) {
				continue
			}
			members = append(members, planMember{word: word, hasWord: true, item: entry, language: plan.Language, index: index})
		case StudyDayPlanNewWord:
			if found {
				// A new-word entry is served fresh only while it has no progress
				// or keeps an untouched one. After its first answer it is a
				// returning entry (an Again repeat): it stays a member while its
				// plan entry is active so the return can be served, unless the
				// word is excluded.
				if word.Held || word.Withdrawn || word.Reintroducing || word.StudyContextReplaced(now) {
					continue
				}
				if !StudyUntouchedNewWord(word) && entry.ReturnsAfter == nil {
					continue
				}
			}
			members = append(members, planMember{word: word, hasWord: found, item: entry, language: plan.Language, index: index})
		}
	}
	return members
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

// NamedActiveStudyDayPlanItem returns the plan's entry named by itemID when the
// plan is planID, carries progress's normalized language, and the entry is
// active, of kind, and names progress's word.
func NamedActiveStudyDayPlanItem(plan StudyDayPlan, planID, itemID string, kind StudyDayPlanItemKind, progress StudyProgress) (StudyDayPlanItem, bool) {
	if plan.ID != planID || plan.Language != canonicalization.NormalizeLanguage(progress.Language) {
		return StudyDayPlanItem{}, false
	}
	for _, item := range plan.Items {
		if item.ID != itemID {
			continue
		}
		if item.Active() && item.Kind == kind &&
			item.Item.ItemKind == progress.ItemKind && item.Item.CanonicalLemma == progress.CanonicalLemma &&
			item.Item.UPOS == progress.UPOS && item.Item.LexicalDiscriminator == progress.LexicalDiscriminator {
			return item, true
		}
		return StudyDayPlanItem{}, false
	}
	return StudyDayPlanItem{}, false
}

// ProgressForPlanItem finds the progress of a plan entry's identity. The plan
// owns the language, so the language is not compared when one side omits it.
func ProgressForPlanItem(progress []StudyProgress, identity StudyItem) (StudyProgress, bool) {
	for _, word := range progress {
		if word.ItemKind == identity.ItemKind && word.CanonicalLemma == identity.CanonicalLemma &&
			word.UPOS == identity.UPOS && word.LexicalDiscriminator == identity.LexicalDiscriminator {
			if identity.Language == "" || word.Language == identity.Language {
				return word, true
			}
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

// RemainingNewWords is how many active incomplete new-word entries the plan
// holds (ADR 0193 §5, §9). An entry answered Again stays incomplete and is
// counted once.
func (p StudyDayPlan) RemainingNewWords() int {
	remaining := 0
	for _, item := range p.Items {
		if item.Kind == StudyDayPlanNewWord && item.Active() {
			remaining++
		}
	}
	return remaining
}

// HasHeldEntry reports whether the plan holds at least one entry row, removed
// rows included (ADR 0193 A4). A plan with no entries has never held one and
// may still be filled when its initial material settles.
func (p StudyDayPlan) HasHeldEntry() bool {
	return len(p.Items) > 0
}

// Finished reports whether the plan has held an entry and every entry still in
// the plan is complete. A plan with no entry rows has never held an entry and
// is not finished (ADR 0193 A4, §5).
func (p StudyDayPlan) Finished() bool {
	return p.HasHeldEntry() && p.Remaining() == 0
}
