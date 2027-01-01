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
// limit (ADR 0193 §3, §9).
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

// StudyNewWordBlockedIdentities names the identities a new-word selection must
// skip in language (ADR 0193 §3): the words an open Wrong-word report holds, the
// words the learner discarded or marked known, and the words whose Study
// progress excludes them at now (a held, withdrawn, re-introducing,
// context-replaced or already-in-study word). An untouched legacy batch row
// does not block (ADR 0193 §10). Each identity's language is set to language.
func StudyNewWordBlockedIdentities(language string, reports []StudyReport, discards []StudyDiscard, progress []StudyProgress, now time.Time) map[StudyItem]bool {
	blocked := map[StudyItem]bool{}
	for _, identity := range StudyUnofferedIdentities(reports, discards) {
		identity.Language = language
		blocked[identity] = true
	}
	for _, word := range progress {
		if StudyNewWordProgressExcluded(word, now) {
			identity := word.StudyItem
			identity.Language = language
			blocked[identity] = true
		}
	}
	return blocked
}

// StudyDayPlanCanFillNewWords reports whether a plan that has never held an
// entry may be filled with new words now (ADR 0193 A4): an empty plan (no
// entry row) is filled when the ready usable candidates reach New words a day,
// or no new-word material is being prepared. A zero setting or a plan that
// already holds any entry adds nothing.
func StudyDayPlanCanFillNewWords(plan StudyDayPlan, readyCandidates int, setting StudyNewWordsPerDay, preparing bool) bool {
	if plan.HasHeldEntry() || setting <= 0 {
		return false
	}
	return readyCandidates >= int(setting) || !preparing
}

// StudyNewWordMaterialPreparing reports whether any usable candidate material
// is being prepared: a pending record that is not waiting on the current
// reading evidence. Material waiting for more reading is not being prepared
// (ADR 0193 A4).
func StudyNewWordMaterialPreparing(materials []StudyMaterial, readingEvidence string) bool {
	for _, material := range materials {
		if material.State == StudyMaterialPending && !material.WaitingOnReading(readingEvidence) {
			return true
		}
	}
	return false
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
