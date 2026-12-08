package domain

import (
	"time"
)

// ReviewContextFormTimes maps a written form's case-folded surface to the
// latest moment it was met in an Encounter or shown by Study. It is the shape
// both the Encounter read and StudyEvidenceForms give the Review-context
// ranking.
type ReviewContextFormTimes map[string]time.Time

// Add records that the surface was met or shown at the moment, keeping the
// latest moment for a form seen more than once. Forms compare case-folded, so
// "Haus" and "HAUS" are the same form.
func (t ReviewContextFormTimes) Add(surface string, at time.Time) {
	key := caseFoldVocabularySurface(surface)
	if key == "" {
		return
	}
	if last, ok := t[key]; !ok || at.After(last) {
		t[key] = at
	}
}

// last returns when the form was last met or shown, and whether it was at all.
func (t ReviewContextFormTimes) last(surface string) (time.Time, bool) {
	at, ok := t[caseFoldVocabularySurface(surface)]
	return at, ok
}

// has reports whether the form was met or shown at all.
func (t ReviewContextFormTimes) has(surface string) bool {
	_, ok := t.last(surface)
	return ok
}

// StudyUpcomingFormSet is the forms a word takes in the Started Books' upcoming
// text, keyed by the form as the analysis read it, each with its count per
// Started Book. The Review-context set folds surfaces when a word is ranked, so
// the language-wide read does no case folding for forms no Review context may
// use; Contains and the count readers fold when they compare.
type StudyUpcomingFormSet map[StudyContextForm]map[string]int

// Add records one occurrence of a form in a Book's upcoming text.
func (s StudyUpcomingFormSet) Add(form StudyContextForm, bookID string) {
	if form.Surface == "" {
		return
	}
	counts := s[form]
	if counts == nil {
		counts = map[string]int{}
		s[form] = counts
	}
	counts[bookID]++
}

// ReviewContextForms folds the set into the form times the ranking compares,
// case-folding each surface. A word with no upcoming form gives an empty set.
func (s StudyUpcomingFormSet) ReviewContextForms() ReviewContextUpcomingForms {
	forms := ReviewContextUpcomingForms{}
	for form := range s {
		forms.Add(form)
	}
	return forms
}

// Contains reports whether the form occurs in the word's upcoming text. Forms
// compare as the Review-context ranking compares them: case-folded surface,
// features and split, so a sentence-initial "Sah" matches a context's "sah".
func (s StudyUpcomingFormSet) Contains(form StudyContextForm) bool {
	return len(s.BookCounts(form)) > 0
}

// BookCounts returns each Started Book's upcoming occurrences of the form,
// folding surfaces as the ranking folds them, so a sentence-initial "Sah"
// adds to "sah". A form with no upcoming occurrence gives an empty map.
func (s StudyUpcomingFormSet) BookCounts(form StudyContextForm) map[string]int {
	key := form.fullKey()
	if key == "" {
		return nil
	}
	counts := map[string]int{}
	for upcoming, books := range s {
		if upcoming.fullKey() != key {
			continue
		}
		for bookID, occurrences := range books {
			counts[bookID] += occurrences
		}
	}
	return counts
}

// ReviewContextUpcomingForms is the set of full forms a word takes in the
// Started Books' upcoming text. A form is its case-folded surface, its
// morphological features and its separable split, so a different form of the
// same word does not qualify as the upcoming one. It is derived on read and
// stored nowhere.
type ReviewContextUpcomingForms map[string]struct{}

// Add records one form found in upcoming text.
func (u ReviewContextUpcomingForms) Add(form StudyContextForm) {
	if key := form.fullKey(); key != "" {
		u[key] = struct{}{}
	}
}

// Contains reports whether the form occurs in upcoming text.
func (u ReviewContextUpcomingForms) Contains(form StudyContextForm) bool {
	if form.surfaceKey() == "" {
		return false
	}
	_, ok := u[form.fullKey()]
	return ok
}

// fullKey is the form's identity for an exact match: its case-folded surface
// with its features and split.
func (f StudyContextForm) fullKey() string {
	if f.surfaceKey() == "" {
		return ""
	}
	return f.surfaceKey() + "\x00" + f.Key()
}

// ReviewContextCandidate is one occurrence that could become a Review context:
// the sentence's quality and the form the word takes in it. Key makes the order
// deterministic. InIdiom is set when the word lies inside an Idiom candidate of
// the sentence and the language's idiom switch is on.
type ReviewContextCandidate struct {
	Key     string
	Form    StudyContextForm
	InIdiom bool
	Quality float64
	// MetAt is when the learner last met this occurrence in reading, zero when
	// they never did. The candidate whose own sentence is the form's latest
	// Encounter is shown first within step 1.
	MetAt time.Time
}

// RankReviewContextCandidates orders candidates by the preparation steps of
// ADR 0157 §4, amended by ADR 0165 decision 3: first a form met in an Encounter
// that Study has not shown; then a form in the Upcoming text of any Started Book
// that Study has not shown; then any other form; then another sentence in the
// introducing form. Within step 1 the candidate whose own sentence is that
// form's latest Encounter comes first, then candidates are ordered by their
// form's latest Encounter time. Within any step a candidate outside an Idiom
// comes first, then a Distinct form against the surfaces Study has shown the
// word, then the form novelty, then the higher sentence quality, then the key.
// The introducing form counts as shown, so it never reaches step 1 or 2 and is
// never Distinct. The input is not modified.
func RankReviewContextCandidates(language string, introduced StudyContextForm, candidates []ReviewContextCandidate, met, shown ReviewContextFormTimes, upcoming ReviewContextUpcomingForms) []ReviewContextCandidate {
	shownSurfaces := reviewContextShownSurfaces(introduced, shown)
	distinct := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		distinct[candidate.Key] = IsDistinctForm(language, candidate.Form.Surface, shownSurfaces)
	}
	remaining := append([]ReviewContextCandidate{}, candidates...)
	seenKeys := map[string]bool{introduced.Key(): true}
	seenSurfaces := map[string]bool{introduced.surfaceKey(): true}
	ranked := make([]ReviewContextCandidate, 0, len(remaining))
	for len(remaining) > 0 {
		best := 0
		for i := 1; i < len(remaining); i++ {
			if reviewContextCandidateBefore(remaining[i], remaining[best], introduced, met, shown, upcoming, seenKeys, seenSurfaces, distinct) {
				best = i
			}
		}
		pick := remaining[best]
		ranked = append(ranked, pick)
		seenKeys[pick.Form.Key()] = true
		seenSurfaces[pick.Form.surfaceKey()] = true
		remaining = append(remaining[:best], remaining[best+1:]...)
	}
	return ranked
}

// reviewContextShownSurfaces is every surface Study has shown the word: the
// introducing form's target and the forms the shown index holds. The predicate
// must never miss the introducing form (ADR 0165 decision 2).
func reviewContextShownSurfaces(introduced StudyContextForm, shown ReviewContextFormTimes) []string {
	surfaces := make([]string, 0, len(shown)+1)
	if introduced.Surface != "" {
		surfaces = append(surfaces, introduced.Surface)
	}
	for surface := range shown {
		surfaces = append(surfaces, surface)
	}
	return surfaces
}

func reviewContextCandidateBefore(a, b ReviewContextCandidate, introduced StudyContextForm, met, shown ReviewContextFormTimes, upcoming ReviewContextUpcomingForms, seenKeys, seenSurfaces map[string]bool, distinct map[string]bool) bool {
	stepA, stepB := ReviewContextRankingStep(introduced, a.Form, met, shown, upcoming), ReviewContextRankingStep(introduced, b.Form, met, shown, upcoming)
	if stepA != stepB {
		return stepA < stepB
	}
	if a.InIdiom != b.InIdiom {
		return !a.InIdiom
	}
	if distinct[a.Key] != distinct[b.Key] {
		return distinct[a.Key]
	}
	if stepA == 1 {
		latestA, latestB := reviewContextLatestSentence(a, met), reviewContextLatestSentence(b, met)
		if latestA != latestB {
			return latestA
		}
		lastA, _ := met.last(a.Form.Surface)
		lastB, _ := met.last(b.Form.Surface)
		if !lastA.Equal(lastB) {
			return lastA.After(lastB)
		}
	}
	if na, nb := reviewContextNovelty(a.Form, seenKeys, seenSurfaces), reviewContextNovelty(b.Form, seenKeys, seenSurfaces); na != nb {
		return na > nb
	}
	if a.Quality != b.Quality {
		return a.Quality > b.Quality
	}
	return a.Key < b.Key
}

// reviewContextLatestSentence reports whether the candidate's own occurrence is
// the one the learner last met that form in.
func reviewContextLatestSentence(candidate ReviewContextCandidate, met ReviewContextFormTimes) bool {
	last, ok := met.last(candidate.Form.Surface)
	return ok && !candidate.MetAt.IsZero() && candidate.MetAt.Equal(last)
}

// reviewContextNovelty is the distinction between a new set of
// morphological features and a new surface form of a set already chosen. Step 3
// therefore prefers a different form before another surface of one already
// shown, and step 4's introducing form comes last.
func reviewContextNovelty(form StudyContextForm, seenKeys, seenSurfaces map[string]bool) int {
	switch {
	case !seenKeys[form.Key()]:
		return 2
	case !seenSurfaces[form.surfaceKey()]:
		return 1
	}
	return 0
}

// ReviewContextRankingStep reports which preparation step chooses a candidate:
// 1 when its form was met in an Encounter and Study has not shown it, 2 when
// its form is in a Started Book's Upcoming text and Study has not shown it, 4
// when it is another sentence in the introducing form, and 3 otherwise. The
// introducing form always counts as shown, so it reaches step 4.
func ReviewContextRankingStep(introduced, form StudyContextForm, met, shown ReviewContextFormTimes, upcoming ReviewContextUpcomingForms) int {
	if form.Key() == introduced.Key() && form.surfaceKey() == introduced.surfaceKey() {
		return 4
	}
	if form.surfaceKey() == introduced.surfaceKey() {
		return 3
	}
	if met.has(form.Surface) && !shown.has(form.Surface) {
		return 1
	}
	if upcoming.Contains(form) && !shown.has(form.Surface) {
		return 2
	}
	return 3
}
