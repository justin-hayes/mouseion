package domain

// StudyCardMaterialRule is how strictly a card's shown material must still
// count when the word's current material changed since the card was shown.
type StudyCardMaterialRule int

const (
	// StudyCardMaterialExact accepts only the word's current material. Discard,
	// Study report and Mark as known use it.
	StudyCardMaterialExact StudyCardMaterialRule = iota
	// StudyCardMaterialSameWordAfterRefresh accepts another material when it
	// names the same word and the word was not corrected since the card was
	// shown, as after a material refresh. Grades use it.
	StudyCardMaterialSameWordAfterRefresh
)

// StudyMaterialStale reports whether the shown material no longer counts for
// the word. currentMaterialReplaced is supplied only by grades, which are the
// only callers that check whether the current material was replaced by a Study
// report or correction. An empty shown material never fails the material
// comparison.
func StudyMaterialStale(progress StudyProgress, shownMaterialID string, rule StudyCardMaterialRule, shownMaterialBelongsToSameWord, currentMaterialReplaced bool) bool {
	if currentMaterialReplaced {
		return true
	}
	if shownMaterialID == "" || shownMaterialID == progress.MaterialID {
		return false
	}
	if rule == StudyCardMaterialExact {
		return true
	}
	return progress.Corrected() || !shownMaterialBelongsToSameWord
}

// StudyCardStale reports whether a card answer is stale: the word was
// withdrawn, its reps changed since the card was shown, the current material
// was replaced, or the shown material no longer counts under the material rule.
func StudyCardStale(progress StudyProgress, expectedReps int64, shownMaterialID string, rule StudyCardMaterialRule, shownMaterialBelongsToSameWord, currentMaterialReplaced bool) bool {
	return progress.Withdrawn || progress.Memory.Reps != expectedReps ||
		StudyMaterialStale(progress, shownMaterialID, rule, shownMaterialBelongsToSameWord, currentMaterialReplaced)
}
