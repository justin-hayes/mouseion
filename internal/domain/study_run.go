package domain

import "slices"

// A Study run walks the learner's languages in Study priority order, each
// language's Today in turn (spec #2966). A language's turn is over by the rule
// Fluency unlocks by, FluencyUnlocked: the run reads that rule and never
// restates it. Whether a language still has work left is the negation of it.

// NextStudyRunLanguage is the language the run goes to next: the first of
// ordered, which is OrderStudyPriority's result, that is served, not Paused and
// has work left and is not in skips, the languages the learner passed over for
// this run. It returns false when none is left. Languages in the other two
// groups are left out whatever workLeft says.
func NextStudyRunLanguage(ordered []StudyPriorityLanguage, workLeft map[string]bool, skips []string) (language string, ok bool) {
	for _, l := range ordered {
		if l.Group() == StudyPriorityActive && workLeft[l.Language] && !slices.Contains(skips, l.Language) {
			return l.Language, true
		}
	}
	return "", false
}
