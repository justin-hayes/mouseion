package domain

import "time"

// RecomputeStudyDayPlanForStatus re-plans today's plan when the language's
// Study status changes from previous to status (ADR 0193 §3, §6, §9). Only
// active unshown entries are recomputed: recognition reviews, shown and
// completed entries, and tombstones for other reasons never move or leave.
//
// Switching to Maintaining from Acquiring tombstones unshown new words;
// switching to Paused from Acquiring or Maintaining tombstones unshown new
// words and unshown Production entries. Switching to Acquiring from
// Maintaining restores and refills new words up to the setting from the ready
// candidates, respecting No new words today; switching from Paused also
// restores eligible Production entries that were in the morning plan and fills
// unused first-attempt slots up to FirstProductionsPerDay from the ready
// Production candidates, never synthesising Production reviews absent from the
// plan. Every removal uses reason status; restored status rows keep their row
// and original position, and the active unshown new-word and Production
// entries are re-spread. A status equal to the previous one changes nothing.
//
//nolint:gocognit // one switch applies each transition's per-kind rule and delegates candidate work.
func RecomputeStudyDayPlanForStatus(
	plan StudyDayPlan,
	previous, status StudyStatus,
	setting StudyNewWordsPerDay,
	newWordCandidates []StudyItem,
	productionWords []StudyProductionPlanWord,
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
		switch previous {
		case StudyStatusAcquiring:
			changed = removeActiveUnshownStatusItems(&items, map[StudyDayPlanItemKind]bool{
				StudyDayPlanNewWord: true,
			}, now)
		case StudyStatusPaused:
			changed = restoreStatusProductionItems(&items, productionWords)
			if fillStatusFirstProductionSlots(&items, productionWords, plan.Language) {
				changed = true
			}
		case StudyStatusMaintaining:
			// Same status is returned above.
		}
	case StudyStatusPaused:
		switch previous {
		case StudyStatusAcquiring, StudyStatusMaintaining:
			changed = removeActiveUnshownStatusItems(&items, map[StudyDayPlanItemKind]bool{
				StudyDayPlanNewWord:          true,
				StudyDayPlanProductionReview: true,
				StudyDayPlanFirstProduction:  true,
			}, now)
		case StudyStatusPaused:
			// Same status is returned above.
		}
	case StudyStatusAcquiring:
		switch previous {
		case StudyStatusMaintaining:
			changed = restoreStatusNewWords(&items, newWordCandidates, setting, plan.NoNewWordsToday, plan.Language)
		case StudyStatusPaused:
			changed = restoreStatusProductionItems(&items, productionWords)
			if fillStatusFirstProductionSlots(&items, productionWords, plan.Language) {
				changed = true
			}
			if restoreStatusNewWords(&items, newWordCandidates, setting, plan.NoNewWordsToday, plan.Language) {
				changed = true
			}
		case StudyStatusAcquiring:
			// Same status is returned above.
		}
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

// studyStatusItemKey identifies an item within a plan, whose language the plan
// owns, so candidate, progress and entry identities match without repeating it.
type studyStatusItemKey struct {
	itemKind      StudyItemKind
	lemma         string
	upos          UPOS
	discriminator string
}

func studyStatusKey(item StudyItem) studyStatusItemKey {
	return studyStatusItemKey{
		itemKind: item.ItemKind, lemma: item.CanonicalLemma,
		upos: item.UPOS, discriminator: item.LexicalDiscriminator,
	}
}

func studyStatusItemWithLanguage(item StudyItem, language string) StudyItem {
	if language != "" {
		item.Language = language
	}
	return item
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

// countStatusNewWordSlots counts the new-word entries that hold a setting slot
// for a status restore: active, shown, completed and entries removed for a
// reason other than status or setting. A status tombstone is restorable and a
// setting tombstone belongs to the setting, so neither holds a slot here.
func countStatusNewWordSlots(items []StudyDayPlanItem) int {
	count := 0
	for _, item := range items {
		if item.Kind != StudyDayPlanNewWord {
			continue
		}
		if item.RemovedReason == StudyDayPlanRemovedSetting || item.RemovedReason == StudyDayPlanRemovedStatus {
			continue
		}
		count++
	}
	return count
}

// restoreStatusNewWords restores the plan's status-tombstoned unshown new-word
// entries in position order while each word is still a ready candidate, then
// fills the remaining room under the setting from the candidates' order without
// duplicating an existing identity. No new words today keeps the plan unchanged.
//
//nolint:gocognit // restore and fill are one two-pass amendment over the same plan.
func restoreStatusNewWords(items *[]StudyDayPlanItem, candidates []StudyItem, setting StudyNewWordsPerDay, noNewWords bool, language string) bool {
	if noNewWords {
		return false
	}
	target := int(setting)
	if target <= 0 {
		return false
	}
	ready := make(map[studyStatusItemKey]bool, len(candidates))
	for _, candidate := range candidates {
		ready[studyStatusKey(candidate)] = true
	}
	count := countStatusNewWordSlots(*items)
	if count >= target {
		return false
	}
	changed := false
	for i := range *items {
		if count >= target {
			break
		}
		item := &(*items)[i]
		if item.Kind != StudyDayPlanNewWord || item.RemovedReason != StudyDayPlanRemovedStatus ||
			!item.CompletedAt.IsZero() || !item.ShownAt.IsZero() {
			continue
		}
		if !ready[studyStatusKey(item.Item)] {
			continue
		}
		item.RemovedAt, item.RemovedReason = time.Time{}, ""
		count++
		changed = true
	}
	if count >= target {
		return changed
	}
	existing := make(map[studyStatusItemKey]int, len(*items))
	for index, item := range *items {
		if item.Kind == StudyDayPlanNewWord {
			key := studyStatusKey(item.Item)
			if _, seen := existing[key]; !seen {
				existing[key] = index
			}
		}
	}
	nextPosition := maxStudyDayPlanPosition(*items) + 1
	for _, candidate := range candidates {
		if count >= target {
			break
		}
		key := studyStatusKey(candidate)
		if index, seen := existing[key]; seen {
			// A candidate whose identity is a setting tombstone from a flag or
			// lowered setting restores that same row once the slot is free and
			// the flag is clear; other removal reasons stay out and keep their
			// slot or history.
			item := &(*items)[index]
			if item.RemovedReason == StudyDayPlanRemovedSetting && item.CompletedAt.IsZero() && item.ShownAt.IsZero() {
				item.RemovedAt, item.RemovedReason = time.Time{}, ""
				count++
				changed = true
			}
			continue
		}
		*items = append(*items, StudyDayPlanItem{
			Position: nextPosition, Kind: StudyDayPlanNewWord,
			Item: studyStatusItemWithLanguage(candidate, language),
		})
		existing[key] = len(*items) - 1
		nextPosition++
		count++
		changed = true
	}
	return changed
}

// restoreStatusProductionItems restores eligible status-tombstoned Production
// entries that were in the plan. A word must still practise production with a
// usable Production cue; a Production review needs its Production progress and
// a first attempt still has none. No entry is inserted here.
//
//nolint:gocognit // one pass checks each entry's kind and the word's current eligibility.
func restoreStatusProductionItems(items *[]StudyDayPlanItem, words []StudyProductionPlanWord) bool {
	byIdentity := make(map[studyStatusItemKey]StudyProductionPlanWord, len(words))
	for _, word := range words {
		byIdentity[studyStatusKey(word.Progress.StudyItem)] = word
	}
	changed := false
	for i := range *items {
		item := &(*items)[i]
		if item.RemovedReason != StudyDayPlanRemovedStatus || !item.CompletedAt.IsZero() || !item.ShownAt.IsZero() {
			continue
		}
		if item.Kind != StudyDayPlanProductionReview && item.Kind != StudyDayPlanFirstProduction {
			continue
		}
		word, ok := byIdentity[studyStatusKey(item.Item)]
		if !ok || !word.HasUsableSentence || !StudyProductionEligible(word.Progress, word.Eligibility) {
			continue
		}
		if item.Kind == StudyDayPlanProductionReview && word.Production.ID == "" {
			continue
		}
		if item.Kind == StudyDayPlanFirstProduction && word.Production.ID != "" {
			continue
		}
		item.RemovedAt, item.RemovedReason = time.Time{}, ""
		changed = true
	}
	return changed
}

// fillStatusFirstProductionSlots fills unused first-production slots up to
// FirstProductionsPerDay from the ready Production candidates in the first
// attempt order, counting every first-production row in the plan (active,
// completed or tombstoned) and skipping identities the plan already has.
func fillStatusFirstProductionSlots(items *[]StudyDayPlanItem, words []StudyProductionPlanWord, language string) bool {
	existing := make(map[studyStatusItemKey]bool)
	for _, item := range *items {
		if item.Kind == StudyDayPlanFirstProduction {
			existing[studyStatusKey(item.Item)] = true
		}
	}
	count := len(existing)
	if count >= FirstProductionsPerDay {
		return false
	}
	nextPosition := maxStudyDayPlanPosition(*items) + 1
	changed := false
	for _, word := range firstProductionCandidateWords(words) {
		if count >= FirstProductionsPerDay {
			break
		}
		key := studyStatusKey(word.Progress.StudyItem)
		if existing[key] {
			continue
		}
		existing[key] = true
		*items = append(*items, StudyDayPlanItem{
			Position: nextPosition, Kind: StudyDayPlanFirstProduction,
			Item: studyStatusItemWithLanguage(word.Progress.StudyItem, language),
		})
		nextPosition++
		count++
		changed = true
	}
	return changed
}
