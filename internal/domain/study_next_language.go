package domain

// Every study language has a Today, and each Today is its own page. The Study
// overview's focus card opens the first language with cards left, in the
// overview's automatic order. Cards left are the incomplete entries of today's
// daily plan (ADR 0193 §5); the overview reads that rule and never restates it.

// NextStudyLanguage is the language the focus card opens: the first of ordered,
// which is OrderStudyOverview's result, that Study serves and has cards left.
// It returns false when none has cards left. A Paused language counts when no
// non-Paused language has cards left; a language Study does not serve is left
// out.
func NextStudyLanguage(ordered []StudyOverviewLanguage) (language string, ok bool) {
	for _, l := range ordered {
		if l.Served && l.CardsLeft > 0 {
			return l.Language, true
		}
	}
	return "", false
}
