package domain

import (
	"sort"
	"time"
)

// RecomputeStudyDayPlanForSetting lowers today's new words for a New words a
// day change to setting (ADR 0193 A1, §9). Under Acquiring it removes active
// unshown new-word entries from the end until the non-removed new-word count
// reaches the setting; shown, completed and §7-removed entries count towards
// the setting and never move, except a word marked known, which counts against
// nothing (ADR 0206 §4). Raising or saving the same setting changes nothing,
// adds no entry and restores no tombstone. Under Maintaining or Paused only
// the setting is saved; the plan is unchanged. When entries are removed, the
// active unshown new-word and Production entries are re-spread.
func RecomputeStudyDayPlanForSetting(plan StudyDayPlan, setting StudyNewWordsPerDay, status StudyStatus, now time.Time) (StudyDayPlan, error) {
	if status != StudyStatusAcquiring {
		return plan, nil
	}
	items := sortedStudyDayPlanItems(plan.Items)
	target := int(setting)
	changed := false
	if countSettingNewWords(items) > target {
		changed = removeActiveUnshownNewWordsUntil(&items, target, now)
	}
	return applyStudyDayPlanNewWordAmendment(plan, items, changed)
}

func applyStudyDayPlanNewWordAmendment(plan StudyDayPlan, items []StudyDayPlanItem, changed bool) (StudyDayPlan, error) {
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

func sortedStudyDayPlanItems(items []StudyDayPlanItem) []StudyDayPlanItem {
	sorted := append([]StudyDayPlanItem(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Position != sorted[j].Position {
			return sorted[i].Position < sorted[j].Position
		}
		return sorted[i].ID < sorted[j].ID
	})
	return sorted
}

// countSettingNewWords counts the plan's new-word entries that occupy a slot
// under the setting: active, shown, Again and completed entries alike, and
// entries removed for another reason than the setting or Study status. A
// setting or status tombstone frees its slot. A word marked known does not
// count against New words a day (ADR 0206 §4), so a lowered setting keeps that
// many words besides it. Any other §7 removal still occupies its slot, so it
// is never replaced by another new word.
func countSettingNewWords(items []StudyDayPlanItem) int {
	count := 0
	for _, item := range items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedReason != StudyDayPlanRemovedSetting &&
			item.RemovedReason != StudyDayPlanRemovedStatus && item.RemovedReason != StudyDayPlanRemovedMarkedKnown {
			count++
		}
	}
	return count
}

// removeActiveUnshownNewWordsUntil tombstones active unshown new-word entries
// from the end, highest position first, until the non-removed new-word count
// reaches target or none is left. Shown and completed entries stay.
func removeActiveUnshownNewWordsUntil(items *[]StudyDayPlanItem, target int, now time.Time) bool {
	type candidate struct {
		index    int
		position int64
		id       string
	}
	var removable []candidate
	for index, item := range *items {
		if item.Kind == StudyDayPlanNewWord && item.Active() && item.ShownAt.IsZero() {
			removable = append(removable, candidate{index: index, position: item.Position, id: item.ID})
		}
	}
	if len(removable) == 0 {
		return false
	}
	sort.SliceStable(removable, func(i, j int) bool {
		if removable[i].position != removable[j].position {
			return removable[i].position > removable[j].position
		}
		return removable[i].id > removable[j].id
	})
	count := countSettingNewWords(*items)
	changed := false
	for _, entry := range removable {
		if count <= target {
			break
		}
		(*items)[entry.index].RemovedAt = now.UTC()
		(*items)[entry.index].RemovedReason = StudyDayPlanRemovedSetting
		count--
		changed = true
	}
	return changed
}

func maxStudyDayPlanPosition(items []StudyDayPlanItem) int64 {
	var maxPosition int64
	for _, item := range items {
		if item.Position > maxPosition {
			maxPosition = item.Position
		}
	}
	return maxPosition
}
