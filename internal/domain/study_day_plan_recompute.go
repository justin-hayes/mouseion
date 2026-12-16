package domain

import (
	"sort"
	"time"
)

// RecomputeStudyDayPlanForSetting re-plans today's active unshown new words
// for a new New words a day setting (ADR 0193 §6, §9). Under Acquiring it
// raises the plan from the ready candidates in the order given, or lowers it by
// removing active unshown new-word entries from the end; shown and completed
// new-word entries count towards the setting and never move, and a
// setting-removed entry is restored in place rather than duplicated. Under
// Maintaining or Paused only the setting is saved; the plan is unchanged. A
// plan with No new words today holds no active unshown new words. When the
// entries changed, the active unshown new-word and Production entries are
// re-spread.
func RecomputeStudyDayPlanForSetting(plan StudyDayPlan, candidates []StudyItem, setting StudyNewWordsPerDay, status StudyStatus, now time.Time) (StudyDayPlan, error) {
	if status != StudyStatusAcquiring {
		return plan, nil
	}
	items := sortedStudyDayPlanItems(plan.Items)
	changed := false
	if plan.NoNewWordsToday {
		changed = removeActiveUnshownNewWordsUntil(&items, 0, now)
	} else {
		target := int(setting)
		count := countSettingNewWords(items)
		switch {
		case count > target:
			changed = removeActiveUnshownNewWordsUntil(&items, target, now)
		case count < target:
			changed = addNewWordCandidates(&items, candidates, target, plan.Language)
		}
	}
	return applyStudyDayPlanNewWordAmendment(plan, items, changed)
}

// SetStudyDayPlanNoNewWordsToday applies the learner's No new words today
// choice (disabled true) or its undo (disabled false) to today's plan (ADR 0193
// §6, §9). Setting it when already set, or undoing when already clear, is a
// no-op. Setting it tombstones every active unshown new-word entry with reason
// setting. Undo clears the flag and, under Acquiring, restores the plan's
// setting-tombstoned unshown new-word entries by original position up to the
// current setting, then fills any remaining room from the ready candidates in
// order; both re-spread the active unshown new-word and Production entries.
func SetStudyDayPlanNoNewWordsToday(plan StudyDayPlan, disabled bool, setting StudyNewWordsPerDay, candidates []StudyItem, status StudyStatus, now time.Time) (StudyDayPlan, error) {
	if disabled {
		if plan.NoNewWordsToday {
			return plan, nil
		}
		plan.NoNewWordsToday = true
		items := sortedStudyDayPlanItems(plan.Items)
		changed := removeActiveUnshownNewWordsUntil(&items, 0, now)
		return applyStudyDayPlanNewWordAmendment(plan, items, changed)
	}
	if !plan.NoNewWordsToday {
		return plan, nil
	}
	plan.NoNewWordsToday = false
	items := sortedStudyDayPlanItems(plan.Items)
	changed := false
	if status == StudyStatusAcquiring {
		target := int(setting)
		count := countSettingNewWords(items)
		restoredCount, restored := restoreSettingRemovedNewWords(&items, candidates, target, count, plan.Language)
		count = restoredCount
		changed = changed || restored
		if count < target {
			changed = addNewWordCandidates(&items, candidates, target, plan.Language) || changed
		}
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
// setting or status tombstone frees its slot, so raising the setting or a
// status change can refill it; a §7 removal still occupies its slot, so it is
// never replaced by another new word.
func countSettingNewWords(items []StudyDayPlanItem) int {
	count := 0
	for _, item := range items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedReason != StudyDayPlanRemovedSetting && item.RemovedReason != StudyDayPlanRemovedStatus {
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

// restoreSettingRemovedNewWords clears setting tombstones on unshown new words
// in original position order while the count is below target. Only identities
// that are still ready candidates are restored, so a word Discarded, held, or
// otherwise no longer eligible in between stays out of the plan.
func restoreSettingRemovedNewWords(items *[]StudyDayPlanItem, candidates []StudyItem, target, count int, language string) (int, bool) {
	ready := make(map[StudyItem]bool, len(candidates))
	for _, candidate := range candidates {
		identity := candidate
		if language != "" {
			identity.Language = language
		}
		ready[identity] = true
	}
	type candidate struct {
		index    int
		position int64
		id       string
	}
	var removable []candidate
	for index, item := range *items {
		identity := item.Item
		if language != "" {
			identity.Language = language
		}
		if item.Kind == StudyDayPlanNewWord && !item.RemovedAt.IsZero() &&
			item.RemovedReason == StudyDayPlanRemovedSetting && item.ShownAt.IsZero() && item.CompletedAt.IsZero() && ready[identity] {
			removable = append(removable, candidate{index: index, position: item.Position, id: item.ID})
		}
	}
	sort.SliceStable(removable, func(i, j int) bool {
		if removable[i].position != removable[j].position {
			return removable[i].position < removable[j].position
		}
		return removable[i].id < removable[j].id
	})
	changed := false
	for _, entry := range removable {
		if count >= target {
			break
		}
		(*items)[entry.index].RemovedAt = time.Time{}
		(*items)[entry.index].RemovedReason = ""
		count++
		changed = true
	}
	return count, changed
}

// addNewWordCandidates fills the plan's new-word entries to target from the
// ready candidates in the order given. A candidate already in the plan is
// restored when it is an unshown setting or status tombstone, and otherwise
// skipped so no plan identity appears twice; a new identity is appended as a
// new-word entry for the spread to place.
func addNewWordCandidates(items *[]StudyDayPlanItem, candidates []StudyItem, target int, language string) bool {
	count := countSettingNewWords(*items)
	nextPosition := maxStudyDayPlanPosition(*items) + 1
	changed := false
	for _, candidate := range candidates {
		if count >= target {
			break
		}
		identity := candidate
		if language != "" {
			identity.Language = language
		}
		existing := findNewWordEntryByIdentity(*items, identity)
		if existing >= 0 {
			entry := &(*items)[existing]
			restorable := entry.RemovedReason == StudyDayPlanRemovedSetting || entry.RemovedReason == StudyDayPlanRemovedStatus
			if !entry.RemovedAt.IsZero() && restorable && entry.ShownAt.IsZero() && entry.CompletedAt.IsZero() {
				entry.RemovedAt = time.Time{}
				entry.RemovedReason = ""
				count++
				changed = true
			}
			continue
		}
		*items = append(*items, StudyDayPlanItem{
			Position: nextPosition, Kind: StudyDayPlanNewWord, Item: identity,
		})
		nextPosition++
		count++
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

// findNewWordEntryByIdentity finds the plan's new-word entry for identity, any
// removal reason included, or -1.
func findNewWordEntryByIdentity(items []StudyDayPlanItem, identity StudyItem) int {
	for index, item := range items {
		if item.Kind != StudyDayPlanNewWord {
			continue
		}
		if item.Item.ItemKind == identity.ItemKind && item.Item.CanonicalLemma == identity.CanonicalLemma &&
			item.Item.UPOS == identity.UPOS && item.Item.LexicalDiscriminator == identity.LexicalDiscriminator {
			return index
		}
	}
	return -1
}
