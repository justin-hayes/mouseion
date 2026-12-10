package domain

// StudyKeepsUnreadMaterial reports whether new-word planning keeps a word's
// current Study material whose sentence lies outside Read text. own is the
// occurrence the material was prepared from, and met is every occurrence of the
// word the learner has met while reading.
//
// The material is kept while the learner has not met the word at another
// occurrence: once they have, ADR 0156 decision 7 prefers the sentence they met,
// so the material is prepared again (ADR 0178 §6). A word the learner met only
// at the material's own occurrence keeps it, since that is already the sentence
// decision 7 prefers.
//
// The caller asks it only for a not-yet-introduced word whose sentence lies
// outside Read text. An item in study keeps its material here (ADR 0159 §5),
// and an Idiom is prepared again from Read text as before, because priming never
// prepares one (ADR 0178 §9).
func StudyKeepsUnreadMaterial(own EncounterOccurrenceKey, met []EncounterOccurrenceKey) bool {
	for _, occurrence := range met {
		if occurrence != own {
			return false
		}
	}
	return true
}
