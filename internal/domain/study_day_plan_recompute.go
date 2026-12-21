package domain

import (
	"sort"
	"time"
)

// RecomputeStudyDayPlanForSetting re-plans today's active unshown new words
// for a New words a day change from previous to setting (ADR 0193 §6, §9; ADR
// 0204 §4). Under Acquiring it fills the plan from the ready candidates in the
// order given, or lowers it by removing active unshown new-word entries from
// the end; shown, completed and §7-removed entries count towards the setting
// and never move, except a word marked known, which counts against nothing
// and is never refilled by saving the same or a lower setting (ADR 0206 §4).
// Filling (restoring tombstones and adding candidates) happens
// only when the setting was raised from previous, or when the plan has no
// setting tombstones; saving the same or a lower setting leaves legacy setting
// tombstones removed. A restored row keeps its place rather than being
// duplicated. Under Maintaining or Paused only the setting is saved; the plan
// is unchanged. When the entries changed, the active unshown new-word and
// Production entries are re-spread.
func RecomputeStudyDayPlanForSetting(plan StudyDayPlan, candidates []StudyItem, previous, setting StudyNewWordsPerDay, status StudyStatus, now time.Time) (StudyDayPlan, error) {
	if status != StudyStatusAcquiring {
		return plan, nil
	}
	items := sortedStudyDayPlanItems(plan.Items)
	changed := false
	target := int(setting)
	count := countSettingNewWords(items)
	switch {
	case count > target:
		changed = removeActiveUnshownNewWordsUntil(&items, target, now)
	case count < target && setting > previous:
		// A raised setting fills every slot it names; a word marked known
		// holds none (ADR 0206 §4).
		changed = addNewWordCandidates(&items, candidates, target, plan.Language, countSettingNewWords)
	case count < target && !hasSettingTombstone(items):
		// Saving the same or a lower setting never replaces a word marked
		// known: its entry still keeps its slot from being refilled.
		changed = addNewWordCandidates(&items, candidates, target, plan.Language, countFilledNewWordSlots)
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
// under the setting for a setting recomputation: active, shown, Again and
// completed entries alike, and entries removed for another reason than the
// setting or Study status. A setting or status tombstone frees its slot, so
// raising the setting or a status change can refill or restore it. A word
// marked known does not count against New words a day (ADR 0206 §4), so a
// lowered setting keeps that many words besides it. Any other §7 removal still
// occupies its slot, so it is never replaced by another new word.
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

// countFilledNewWordSlots counts the new-word entries whose slots no
// replacement may take: those countSettingNewWords counts and a word marked
// known, which nothing replaces (ADR 0206 §4).
func countFilledNewWordSlots(items []StudyDayPlanItem) int {
	count := countSettingNewWords(items)
	for _, item := range items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedReason == StudyDayPlanRemovedMarkedKnown {
			count++
		}
	}
	return count
}

// hasSettingTombstone reports whether the plan holds a new-word entry removed
// for the setting, as a retired No new words today flag or a lower setting
// left behind.
func hasSettingTombstone(items []StudyDayPlanItem) bool {
	for _, item := range items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedReason == StudyDayPlanRemovedSetting {
			return true
		}
	}
	return false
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

// addNewWordCandidates fills the plan's new-word entries to target from the
// ready candidates in the order given. A candidate already in the plan is
// restored when it is an unshown setting or status tombstone, and otherwise
// skipped so no plan identity appears twice; a new identity is appended as a
// new-word entry for the spread to place. counted is how the slots already
// taken are counted.
func addNewWordCandidates(items *[]StudyDayPlanItem, candidates []StudyItem, target int, language string, counted func([]StudyDayPlanItem) int) bool {
	count := counted(*items)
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
