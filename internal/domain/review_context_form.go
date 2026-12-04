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

// ReviewContextCandidate is one occurrence that could become a Review context:
// the sentence's quality and the form the word takes in it. Key makes the order
// deterministic. InIdiom is set when the word lies inside an Idiom candidate of
// the sentence and the language's idiom switch is on.
type ReviewContextCandidate struct {
	Key     string
	Form    FluencyForm
	InIdiom bool
	Quality float64
	// MetAt is when the learner last met this occurrence in reading, zero when
	// they never did. The candidate whose own sentence is the form's latest
	// Encounter is shown first within step 1.
	MetAt time.Time
}

// RankReviewContextCandidates orders candidates by the preparation steps of
// ADR 0157 §4: first a form met in an Encounter that Study has not shown; then
// any other form; then another sentence in the introducing form. Within step 1
// the candidate whose own sentence is that form's latest Encounter comes first,
// then candidates are ordered by their form's latest Encounter time. Step 2, a
// form in Upcoming text, is added by #3286. Within a step a candidate outside an
// Idiom comes first, then Fluency's form novelty, then the higher sentence
// quality, then the key. The introducing form counts as shown, so it never
// reaches step 1. The input is not modified.
func RankReviewContextCandidates(introduced FluencyForm, candidates []ReviewContextCandidate, met, shown ReviewContextFormTimes) []ReviewContextCandidate {
	remaining := append([]ReviewContextCandidate{}, candidates...)
	seenKeys := map[string]bool{introduced.Key(): true}
	seenSurfaces := map[string]bool{introduced.surfaceKey(): true}
	ranked := make([]ReviewContextCandidate, 0, len(remaining))
	for len(remaining) > 0 {
		best := 0
		for i := 1; i < len(remaining); i++ {
			if reviewContextCandidateBefore(remaining[i], remaining[best], introduced, met, shown, seenKeys, seenSurfaces) {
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

func reviewContextCandidateBefore(a, b ReviewContextCandidate, introduced FluencyForm, met, shown ReviewContextFormTimes, seenKeys, seenSurfaces map[string]bool) bool {
	stepA, stepB := ReviewContextRankingStep(introduced, a.Form, met, shown), ReviewContextRankingStep(introduced, b.Form, met, shown)
	if stepA != stepB {
		return stepA < stepB
	}
	if a.InIdiom != b.InIdiom {
		return !a.InIdiom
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

// reviewContextNovelty is Fluency's distinction between a new set of
// morphological features and a new surface form of a set already chosen. Step 3
// therefore prefers a different form before another surface of one already
// shown, and step 4's introducing form comes last.
func reviewContextNovelty(form FluencyForm, seenKeys, seenSurfaces map[string]bool) int {
	switch {
	case !seenKeys[form.Key()]:
		return 2
	case !seenSurfaces[form.surfaceKey()]:
		return 1
	}
	return 0
}

// ReviewContextRankingStep reports which preparation step chooses a candidate:
// 1 when its form was met in an Encounter and Study has not shown it, 4 when it
// is another sentence in the introducing form, and 3 otherwise. Step 2 is added
// by #3286. The introducing form always counts as shown, so it reaches step 4.
func ReviewContextRankingStep(introduced, form FluencyForm, met, shown ReviewContextFormTimes) int {
	if form.Key() == introduced.Key() && form.surfaceKey() == introduced.surfaceKey() {
		return 4
	}
	if met.has(form.Surface) && !shown.has(form.Surface) && form.surfaceKey() != introduced.surfaceKey() {
		return 1
	}
	return 3
}
