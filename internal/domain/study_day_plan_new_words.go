package domain

import "time"

// PlanStudyDayNewWords takes the day's new-word entries from the stream order
// (ADR 0156): up to limit distinct candidates whose current material is ready
// and usable, each identity once, in the order given. Eligibility (the floor,
// holds, Discards, Pre-screens, Read text and the Study status) is the caller's
// eligibility map; the limit is the learner's New words a day setting (ADR 0193
// §3, §9).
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
