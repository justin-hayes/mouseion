package fixtures

// Contract status: contractual. Daily plan making, reading and completion must
// match internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan returns the learner's daily plan for the language and
// Study day containing now, making it once if none exists (ADR 0193 §2, §3,
// §11). An existing plan, including an empty one, is returned unchanged.
func (s *Store) EnsureStudyDayPlan(_ context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.Language == language && plan.StudyDay == studyDay {
			return cloneStudyDayPlan(*plan), nil
		}
	}
	progress := s.listStudyProgressLocked(owner, language)
	planned := domain.PlanStudyDayReviews(progress, domain.StudyDayStart(now))
	s.planSeq++
	plan := domain.StudyDayPlan{
		ID:        fmt.Sprintf("fixture-study-day-plan-%d", s.planSeq),
		OwnerID:   owner,
		Language:  language,
		StudyDay:  studyDay,
		CreatedAt: now.UTC(),
		Items:     make([]domain.StudyDayPlanItem, 0, len(planned)),
	}
	for _, item := range planned {
		s.planItemSeq++
		item.ID = fmt.Sprintf("fixture-study-day-plan-item-%d", s.planItemSeq)
		item.PlanID = plan.ID
		if item.Item.Language == "" {
			item.Item.Language = language
		}
		plan.Items = append(plan.Items, item)
	}
	s.studyDayPlans = append(s.studyDayPlans, plan)
	return cloneStudyDayPlan(plan), nil
}

// GetStudyDayPlan returns the learner's plan for the language and Study day,
// with its entries in position order.
func (s *Store) GetStudyDayPlan(_ context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.Language == language && plan.StudyDay == studyDay {
			return cloneStudyDayPlan(plan), nil
		}
	}
	return domain.StudyDayPlan{}, errNotFound
}

// CountIncompleteStudyDayPlanItemsByLanguage counts each language's incomplete
// entries in the daily plan for the Study day containing now, in one read
// across languages: entries neither completed nor removed (ADR 0193 §5). A
// language with none left is absent.
func (s *Store) CountIncompleteStudyDayPlanItemsByLanguage(_ context.Context, owner string, now time.Time) (map[string]int, error) {
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	remaining := map[string]int{}
	for _, plan := range s.studyDayPlans {
		if plan.OwnerID != owner || plan.StudyDay != studyDay {
			continue
		}
		for _, item := range plan.Items {
			if item.CompletedAt.IsZero() && item.RemovedAt.IsZero() {
				remaining[plan.Language]++
			}
		}
	}
	return remaining, nil
}

// StartStudyDayPlan records when Today first served a card from the plan or
// first showed its finished state; a later call changes nothing.
func (s *Store) StartStudyDayPlan(_ context.Context, owner, planID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID == owner && plan.ID == planID && plan.StartedAt.IsZero() {
			plan.StartedAt = now.UTC()
		}
	}
	return nil
}

// ShowStudyDayPlanItem records when the server first served the plan entry as
// the session's current card; a later call changes nothing.
func (s *Store) ShowStudyDayPlanItem(_ context.Context, owner, planID, itemID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.ID != planID {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if item.ID == itemID && item.ShownAt.IsZero() {
				item.ShownAt = now.UTC()
			}
		}
	}
	return nil
}

// studyDayPlanAnswerTargetLocked validates the plan entry a grade answers. It
// returns the plan and entry to update, or stale when no active entry matches
// the answer's Study day, identity and kind. The caller holds s.mu.
func (s *Store) studyDayPlanAnswerTargetLocked(owner string, progress domain.StudyProgress, record domain.StudyGradeRecord) (*domain.StudyDayPlan, *domain.StudyDayPlanItem, bool) {
	if record.PlanID == "" {
		return nil, nil, false
	}
	plan := s.findStudyDayPlanByIDLocked(owner, record.PlanID)
	if plan == nil || record.PlanItemKind == "" || plan.StudyDay != record.StudyDay || plan.Language != progress.Language {
		return nil, nil, true
	}
	item := studyDayPlanItemByID(plan, record.PlanItemID)
	if item == nil || !studyDayPlanItemAnswers(*item, progress, record.PlanItemKind) {
		return nil, nil, true
	}
	return plan, item, false
}

// findStudyDayPlanByIDLocked returns the learner's plan with the ID, or nil.
// The caller holds s.mu.
func (s *Store) findStudyDayPlanByIDLocked(owner, planID string) *domain.StudyDayPlan {
	for i := range s.studyDayPlans {
		if s.studyDayPlans[i].OwnerID == owner && s.studyDayPlans[i].ID == planID {
			return &s.studyDayPlans[i]
		}
	}
	return nil
}

// studyDayPlanItemByID returns the plan's entry with the ID, or nil.
func studyDayPlanItemByID(plan *domain.StudyDayPlan, itemID string) *domain.StudyDayPlanItem {
	for i := range plan.Items {
		if plan.Items[i].ID == itemID {
			return &plan.Items[i]
		}
	}
	return nil
}

// studyDayPlanItemAnswers reports whether the active plan entry matches the
// answer's word identity and kind.
func studyDayPlanItemAnswers(item domain.StudyDayPlanItem, progress domain.StudyProgress, kind domain.StudyDayPlanItemKind) bool {
	if !item.Active() || item.Kind != kind {
		return false
	}
	return item.Item.ItemKind == progress.ItemKind && item.Item.CanonicalLemma == progress.CanonicalLemma &&
		item.Item.UPOS == progress.UPOS && item.Item.LexicalDiscriminator == progress.LexicalDiscriminator
}

// studyDayPlanItemHasIdentity reports whether the entry names the word identity.
func studyDayPlanItemHasIdentity(item domain.StudyDayPlanItem, identity domain.StudyItem) bool {
	return item.Item.ItemKind == identity.ItemKind && item.Item.CanonicalLemma == identity.CanonicalLemma &&
		item.Item.UPOS == identity.UPOS && item.Item.LexicalDiscriminator == identity.LexicalDiscriminator
}

// removeStudyDayPlanItemsForIdentityLocked marks the word's active entries in
// the plan for the Study day containing actionAt as removed for reason (ADR
// 0193 §7). The caller holds s.mu.
func (s *Store) removeStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	removedAt := actionAt.UTC()
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if !item.Active() || !studyDayPlanItemHasIdentity(*item, identity) {
				continue
			}
			item.RemovedAt, item.RemovedReason = removedAt, reason
		}
	}
}

// restoreStudyDayPlanItemsForIdentityLocked clears the removal of the word's
// entries removed for reason in the plan for the Study day containing actionAt,
// only on that same Study day (ADR 0193 §7). The caller holds s.mu.
func (s *Store) restoreStudyDayPlanItemsForIdentityLocked(owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) {
	if !domain.SameStudyDay(actionAt, now) {
		return
	}
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(actionAt)
	for i := range s.studyDayPlans {
		plan := &s.studyDayPlans[i]
		if plan.OwnerID != owner || plan.Language != language || plan.StudyDay != studyDay {
			continue
		}
		for j := range plan.Items {
			item := &plan.Items[j]
			if item.RemovedAt.IsZero() || item.RemovedReason != reason || !item.CompletedAt.IsZero() || !studyDayPlanItemHasIdentity(*item, identity) {
				continue
			}
			item.RemovedAt, item.RemovedReason = time.Time{}, ""
		}
	}
}

// cloneStudyDayPlan returns a deep copy of the plan and its items.
func cloneStudyDayPlan(plan domain.StudyDayPlan) domain.StudyDayPlan {
	clone := plan
	clone.Items = make([]domain.StudyDayPlanItem, len(plan.Items))
	for i, item := range plan.Items {
		clone.Items[i] = item
		if item.ReturnsAfter != nil {
			v := *item.ReturnsAfter
			clone.Items[i].ReturnsAfter = &v
		}
	}
	return clone
}
