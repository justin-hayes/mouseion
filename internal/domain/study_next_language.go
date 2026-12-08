package domain

// Every study language has a Today, and each Today is its own page. The Study
// overview's focus card opens the first language with work left, in Study
// priority order. A language has work left when Today is not done, TodayDone:
// the overview reads that rule and never restates it.

// NextStudyLanguage is the language the focus card opens: the first of ordered,
// which is OrderStudyPriority's result, that is served, not Paused and has work
// left. It returns false when none is left. Languages in the other two groups
// are left out whatever workLeft says.
func NextStudyLanguage(ordered []StudyPriorityLanguage, workLeft map[string]bool) (language string, ok bool) {
	for _, l := range ordered {
		if l.Group() == StudyPriorityActive && workLeft[l.Language] {
			return l.Language, true
		}
	}
	return "", false
}
