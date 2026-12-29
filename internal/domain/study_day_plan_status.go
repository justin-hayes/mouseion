package domain

import "time"

// RecomputeStudyDayPlanForStatus re-plans today's plan when the language's
// Study status changes from previous to status (ADR 0193 §3, §6, §9; the
// 2026-12-29 amendment A2). Only removals are applied: recognition reviews,
// shown and completed entries, and tombstones for other reasons never move or
// leave, and moving back towards Acquiring changes no entry today.
//
// Switching to Maintaining from Acquiring tombstones unshown new words;
// switching to Paused from Acquiring or Maintaining tombstones unshown new
// words and unshown Production entries. Moving back towards Acquiring changes
// only later plans: it restores no status-tombstoned entry, adds no new word
// and fills no First Production attempt. Every removal uses reason status and
// keeps its row and position; the active unshown new-word and Production
// entries are re-spread. A status equal to the previous one changes nothing.
func RecomputeStudyDayPlanForStatus(
	plan StudyDayPlan,
	previous, status StudyStatus,
	now time.Time,
) (StudyDayPlan, error) {
	if previous == "" {
		previous = StudyStatusAcquiring
	}
	if previous == status {
		return plan, nil
	}
	items := sortedStudyDayPlanItems(plan.Items)
	changed := false
	switch status {
	case StudyStatusMaintaining:
		if previous == StudyStatusAcquiring {
			changed = removeActiveUnshownStatusItems(&items, map[StudyDayPlanItemKind]bool{
				StudyDayPlanNewWord: true,
			}, now)
		}
	case StudyStatusPaused:
		if previous == StudyStatusAcquiring || previous == StudyStatusMaintaining {
			changed = removeActiveUnshownStatusItems(&items, map[StudyDayPlanItemKind]bool{
				StudyDayPlanNewWord:          true,
				StudyDayPlanProductionReview: true,
				StudyDayPlanFirstProduction:  true,
			}, now)
		}
	case StudyStatusAcquiring:
		// Moving back towards Acquiring changes no entry today (A2).
	}
	if !changed {
		return plan, nil
	}
	respread, err := RespreadStudyDayPlanItems(items)
	if err != nil {
		return StudyDayPlan{}, err
	}
	plan.Items = respread
	return plan, nil
}

func removeActiveUnshownStatusItems(items *[]StudyDayPlanItem, kinds map[StudyDayPlanItemKind]bool, now time.Time) bool {
	changed := false
	for i := range *items {
		item := &(*items)[i]
		if !item.Active() || !item.ShownAt.IsZero() || !kinds[item.Kind] {
			continue
		}
		item.RemovedAt = now.UTC()
		item.RemovedReason = StudyDayPlanRemovedStatus
		changed = true
	}
	return changed
}
