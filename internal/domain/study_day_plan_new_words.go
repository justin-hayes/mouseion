package domain

import "time"

// PlanStudyDayNewWords takes the day's new-word entries from the stream order
// (ADR 0156): up to limit distinct candidates whose current material is ready
// and usable, each identity once, in the order given. Eligibility (the floor,
// holds, Discards, Read text and the Study status) is the caller's eligibility
// map; the limit is the learner's New words a day setting (ADR 0193 §3, §9).
func PlanStudyDayNewWords(ordered []StudyCandidate, eligibleReady map[StudyItem]bool, limit StudyNewWordsPerDay) []StudyDayPlanItem {
	if limit <= 0 {
		return nil
	}
	identities := EligibleStudyDayNewWordCandidates(ordered, eligibleReady)
	if len(identities) > int(limit) {
		identities = identities[:int(limit)]
	}
	items := make([]StudyDayPlanItem, 0, len(identities))
	for _, identity := range identities {
		items = append(items, StudyDayPlanItem{Kind: StudyDayPlanNewWord, Item: identity})
	}
	return items
}

// EligibleStudyDayNewWordCandidates returns the distinct ready, eligible
// candidates in reading-driven stream order (ADR 0156), without the setting's
// limit, so a later recomputation can add the next ready candidates (ADR 0193
// §6, §9).
func EligibleStudyDayNewWordCandidates(ordered []StudyCandidate, eligibleReady map[StudyItem]bool) []StudyItem {
	identities := make([]StudyItem, 0, len(ordered))
	seen := make(map[StudyItem]bool, len(ordered))
	for _, candidate := range ordered {
		identity := candidate.StudyItem
		if seen[identity] {
			continue
		}
		seen[identity] = true
		if !eligibleReady[identity] {
			continue
		}
		identities = append(identities, identity)
	}
	return identities
}

// StudyNewWordMaterialUsable reports whether a current ready Study material can
// serve a new word: its introducing sentence lies entirely in the Book's Read
// text at the material's current analysis location (ADR 0156, spec #3349). A
// Book-backed material whose current location cannot be found fails closed, so
// nothing outside Read text is ever offered.
func StudyNewWordMaterialUsable(material StudyMaterial, position StudyMaterialPosition, readText []StudyBookReadText) bool {
	if material.State != StudyMaterialReady || material.BookID == "" {
		return false
	}
	if position.BookID == "" || position.BookID != material.BookID {
		return false
	}
	return InStudyReadText(readText, position.BookID, position.BookStartOffset)
}

// StudyUntouchedNewWord reports whether a Study progress row is the untouched
// row of a word never presented or answered (state new, no reps). A legacy row
// taken in a retired batch is one such row: it may be offered and rebound to
// its current material, never counted as already in study (ADR 0193 §10).
func StudyUntouchedNewWord(p StudyProgress) bool {
	return p.Memory.State == StudyStateNew && p.Memory.Reps == 0
}

// StudyNewWordProgressBlocks reports whether a word's Study progress keeps it
// out of the new-word stream: a held, withdrawn or re-introducing word, any
// word already in study, and any graded word. An untouched row does not block
// (ADR 0193 §10). A context replaced during the day is checked by the caller,
// which has now.
func StudyNewWordProgressBlocks(p StudyProgress) bool {
	if p.Held || p.Withdrawn || p.Reintroducing {
		return true
	}
	return !StudyUntouchedNewWord(p)
}

// StudyNewWordProgressExcluded reports whether the word's progress keeps it out
// of today's new-word plan at now, the day check included.
func StudyNewWordProgressExcluded(p StudyProgress, now time.Time) bool {
	return p.StudyContextReplaced(now) || StudyNewWordProgressBlocks(p)
}

// StudyDayPlanNewWordsTopUpAllowed reports whether the plan may be topped up
// with new words at now (ADR 0193 §6): the plan has not started, the language
// is Acquiring and the setting is above zero. The plan's status lives with its
// language; a caller that only has the plan's items and the candidate list
// still uses this guard before loading candidates.
func StudyDayPlanNewWordsTopUpAllowed(plan StudyDayPlan, status StudyStatus, setting StudyNewWordsPerDay) bool {
	return plan.StartedAt.IsZero() && status == StudyStatusAcquiring && setting > 0
}

// PlannedNewWords is how many new-word entries hold a slot in the plan under
// New words a day for a top-up: active and completed entries both count, so
// does an entry removed for a §7 reason, which keeps its slot and is never
// replaced, and so does a setting tombstone, which keeps its slot and stays
// removed (ADR 0193 §3, §6, §7; ADR 0204 §4). A status tombstone frees its
// slot. A word marked known is counted here only so nothing replaces it; an
// explicit setting change does not count it (ADR 0206 §4,
// RecomputeStudyDayPlanForSetting).
func (p StudyDayPlan) PlannedNewWords() int {
	count := 0
	for _, item := range p.Items {
		if item.Kind == StudyDayPlanNewWord && item.RemovedReason != StudyDayPlanRemovedStatus {
			count++
		}
	}
	return count
}

// TopUpStudyDayPlanNewWords tops a plan's new-word entries up to setting from
// the eligible ready candidates in reading-driven order (ADR 0193 §6; ADR 0204
// §4). It counts every new-word slot, including completed entries, entries
// removed for a §7 reason and setting tombstones, so it never exceeds the
// setting and never replaces a removed new word. A candidate whose
// status-tombstoned row is still in the plan is restored in that row; a
// setting tombstone stays removed and keeps its slot; otherwise a new entry is
// added. The entries are then re-spread by RespreadStudyDayPlanItems, which
// freezes the plan's recognition reviews and shown or completed entries. It
// reports whether the plan changed; the caller's plan is not modified.
//
//nolint:gocognit // one pass counts, restores or adds candidates, then re-spreads the plan.
func TopUpStudyDayPlanNewWords(plan StudyDayPlan, ordered []StudyCandidate, eligible map[StudyItem]bool, setting StudyNewWordsPerDay) (StudyDayPlan, bool, error) {
	if setting <= 0 || plan.PlannedNewWords() >= int(setting) {
		return plan, false, nil
	}
	items := append([]StudyDayPlanItem(nil), plan.Items...)
	byIdentity := make(map[StudyItem]int)
	maxPosition := int64(-1)
	for i, item := range items {
		if item.Position > maxPosition {
			maxPosition = item.Position
		}
		if item.Kind != StudyDayPlanNewWord {
			continue
		}
		identity := planItemIdentity(item.Item, plan.Language)
		if _, exists := byIdentity[identity]; !exists {
			byIdentity[identity] = i
		}
	}
	count := plan.PlannedNewWords()
	seen := make(map[StudyItem]bool, len(ordered))
	nextPosition := maxPosition + 1
	changed := false
	for _, candidate := range ordered {
		if count >= int(setting) {
			break
		}
		identity := planItemIdentity(candidate.StudyItem, plan.Language)
		if seen[identity] || !eligible[identity] {
			continue
		}
		seen[identity] = true
		if index, exists := byIdentity[identity]; exists {
			item := &items[index]
			restorable := item.RemovedReason == StudyDayPlanRemovedStatus
			if item.RemovedAt.IsZero() || !restorable || !item.CompletedAt.IsZero() || !item.ShownAt.IsZero() {
				continue
			}
			item.RemovedAt, item.RemovedReason = time.Time{}, ""
			count++
			changed = true
			continue
		}
		items = append(items, StudyDayPlanItem{
			Position: nextPosition, Kind: StudyDayPlanNewWord, Item: identity,
		})
		nextPosition++
		count++
		changed = true
	}
	if !changed {
		return plan, false, nil
	}
	respread, err := RespreadStudyDayPlanItems(items)
	if err != nil {
		return plan, false, err
	}
	plan.Items = respread
	return plan, true, nil
}

// StudyDayPlanNewWordStale reports whether a planned new-word entry is stale
// (ADR 0193 §6): its identity is no longer in the current eligible ready
// candidate set (material, Read text, frequency floor, holds, Discards, Corpus
// candidates), or another active plan entry holds the same identity. The caller
// only swaps an unshown entry; a shown entry keeps its bound card.
func StudyDayPlanNewWordStale(plan StudyDayPlan, item StudyDayPlanItem, eligible map[StudyItem]bool) bool {
	if item.Kind != StudyDayPlanNewWord {
		return false
	}
	identity := planItemIdentity(item.Item, plan.Language)
	if !eligible[identity] {
		return true
	}
	for _, other := range plan.Items {
		if other.ID == item.ID || !other.Active() {
			continue
		}
		if planItemIdentity(other.Item, plan.Language) == identity {
			return true
		}
	}
	return false
}

// NextStudyDayPlanNewWordCandidate chooses the next eligible ready candidate
// for a stale planned new-word entry, in reading-driven order, excluding the
// stale identity and every identity already present in the plan (active,
// completed or removed). The returned entry replaces the stale entry's word in
// place: it keeps the entry's row ID, position, plan and marks, so the entry's
// count does not change. It reports false when no ready candidate exists; the
// stale entry is then left as it was for a later turn to retry.
func NextStudyDayPlanNewWordCandidate(plan StudyDayPlan, item StudyDayPlanItem, ordered []StudyCandidate, eligible map[StudyItem]bool) (StudyDayPlanItem, bool) {
	used := make(map[StudyItem]bool, len(plan.Items))
	for _, existing := range plan.Items {
		used[planItemIdentity(existing.Item, plan.Language)] = true
	}
	used[planItemIdentity(item.Item, plan.Language)] = true
	seen := make(map[StudyItem]bool, len(ordered))
	for _, candidate := range ordered {
		identity := planItemIdentity(candidate.StudyItem, plan.Language)
		if seen[identity] || !eligible[identity] || used[identity] {
			continue
		}
		seen[identity] = true
		swapped := item
		swapped.Item = identity
		return swapped, true
	}
	return StudyDayPlanItem{}, false
}
