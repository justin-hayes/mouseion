package domain

import "time"

// StudyKeepsUnreadMaterial reports whether new-word planning keeps a word's
// current Study material whose sentence lies outside Read text. The material is
// kept while the learner has not met the word at another occurrence: once they
// have, ADR 0156 decision 7 prefers the sentence they met, so the material is
// prepared again (ADR 0178 §6). A word the learner met only at the material's
// own occurrence keeps it, since that is already the sentence decision 7
// prefers.
//
// It decides only for a word not yet in study: an item in study is unaffected
// by this rule (ADR 0159 §5), and an Idiom keeps the rule it had, preparing
// again from Read text, because priming never prepares one (ADR 0178 §9).
func StudyKeepsUnreadMaterial(own EncounterOccurrenceKey, met map[EncounterOccurrenceKey]time.Time) bool {
	for occurrence := range met {
		if occurrence != own {
			return false
		}
	}
	return true
}
