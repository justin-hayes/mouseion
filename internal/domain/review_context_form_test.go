package domain

import (
	"testing"
	"time"
)

func reviewContextForm(surface, features string) FluencyForm {
	return FluencyForm{Surface: surface, Features: features}
}

func reviewContextFormTimes(entries map[string]time.Time) ReviewContextFormTimes {
	times := ReviewContextFormTimes{}
	for surface, at := range entries {
		times.Add(surface, at)
	}
	return times
}

func reviewContextCandidateKeys(candidates []ReviewContextCandidate) []string {
	keys := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		keys = append(keys, candidate.Key)
	}
	return keys
}

func TestRankReviewContextCandidatesPrefersMetFormsBeforeOtherSteps(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	earlier := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	met := reviewContextFormTimes(map[string]time.Time{
		"haeuser": later,
		"hauses":  earlier,
	})
	candidates := []ReviewContextCandidate{
		{Key: "same-form", Form: introduced, Quality: 100},
		{Key: "other", Form: reviewContextForm("hausen", "Case=Dat|Number=Plur"), Quality: 90},
		{Key: "older-met", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing"), Quality: 1},
		{Key: "latest-met", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), Quality: 1},
	}

	ranked := RankReviewContextCandidates(introduced, candidates, met, ReviewContextFormTimes{})

	if got, want := reviewContextCandidateKeys(ranked), []string{"latest-met", "older-met", "other", "same-form"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want %v", got, want)
	}
	steps := make([]int, 0, len(ranked))
	for _, candidate := range ranked {
		steps = append(steps, ReviewContextRankingStep(introduced, candidate.Form, met, ReviewContextFormTimes{}))
	}
	if got, want := steps, []int{1, 1, 3, 4}; !equalInts(got, want) {
		t.Fatalf("ranked steps = %v, want %v", got, want)
	}
}

func TestRankReviewContextCandidatesPutsTheLatestMetFormFirst(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	earlier := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	met := reviewContextFormTimes(map[string]time.Time{
		"haeuser": later,
		"hauses":  earlier,
	})
	candidates := []ReviewContextCandidate{
		{Key: "older", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing"), Quality: 100},
		{Key: "latest", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), Quality: 1},
	}

	ranked := RankReviewContextCandidates(introduced, candidates, met, ReviewContextFormTimes{})

	if got, want := reviewContextCandidateKeys(ranked), []string{"latest", "older"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want the latest Encounter first %v", got, want)
	}
}

func TestRankReviewContextCandidatesPrefersTheSentenceOfTheLatestEncounter(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	earlier := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	met := reviewContextFormTimes(map[string]time.Time{"haeuser": later})
	// Both candidates show the same met form, so the form's latest Encounter
	// cannot tell them apart; the sentence the learner met most recently must.
	candidates := []ReviewContextCandidate{
		{Key: "earlier-sentence", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), MetAt: earlier, Quality: 100},
		{Key: "latest-sentence", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), MetAt: later, Quality: 1},
	}

	ranked := RankReviewContextCandidates(introduced, candidates, met, ReviewContextFormTimes{})

	if got, want := reviewContextCandidateKeys(ranked), []string{"latest-sentence", "earlier-sentence"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want the sentence of the latest Encounter first %v", got, want)
	}
}

func TestRankReviewContextCandidatesExcludesFormsStudyHasShownFromStepOne(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	met := reviewContextFormTimes(map[string]time.Time{"haeuser": at, "hauses": at})
	shown := reviewContextFormTimes(map[string]time.Time{"haeuser": at})
	candidates := []ReviewContextCandidate{
		{Key: "shown-met", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur")},
		{Key: "unshown-met", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing")},
	}

	ranked := RankReviewContextCandidates(introduced, candidates, met, shown)

	if got, want := reviewContextCandidateKeys(ranked), []string{"unshown-met", "shown-met"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want only the unshown met form in step 1, got %v", got, want)
	}
	if step := ReviewContextRankingStep(introduced, reviewContextForm("haeuser", "Case=Nom|Number=Plur"), met, shown); step != 3 {
		t.Fatalf("a shown met form is step %d, want 3", step)
	}
}

func TestReviewContextRankingStep(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	met := reviewContextFormTimes(map[string]time.Time{"haeuser": at})
	shown := reviewContextFormTimes(map[string]time.Time{"hauses": at})
	tests := []struct {
		name string
		form FluencyForm
		want int
	}{
		{"the introducing form", introduced, 4},
		{"another surface of the introducing form", reviewContextForm("Haus", "Case=Nom|Number=Sing"), 4},
		{"a form met and not shown", reviewContextForm("haeuser", "Case=Nom|Number=Plur"), 1},
		{"a form met but shown", reviewContextForm("hauses", "Case=Gen|Number=Sing"), 3},
		{"any other form", reviewContextForm("hausen", "Case=Dat|Number=Plur"), 3},
		{"the introducing surface in another form", reviewContextForm("Haus", "Case=Acc|Number=Sing"), 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ReviewContextRankingStep(introduced, test.form, met, shown); got != test.want {
				t.Fatalf("ReviewContextRankingStep = %d, want %d", got, test.want)
			}
		})
	}
}

func TestRankReviewContextCandidatesReachesStepFourForAnInvariableWord(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	candidates := []ReviewContextCandidate{
		{Key: "c", Form: introduced, Quality: 1},
		{Key: "a", Form: reviewContextForm("Haus", "Case=Nom|Number=Sing"), Quality: 1},
		{Key: "b", Form: introduced, Quality: 9},
	}

	ranked := RankReviewContextCandidates(introduced, candidates, ReviewContextFormTimes{}, ReviewContextFormTimes{})

	if got, want := reviewContextCandidateKeys(ranked), []string{"b", "a", "c"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want the higher quality then the key, got %v", got, want)
	}
	for _, candidate := range ranked {
		if step := ReviewContextRankingStep(introduced, candidate.Form, ReviewContextFormTimes{}, ReviewContextFormTimes{}); step != 4 {
			t.Fatalf("an invariable word's candidate is step %d, want 4", step)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
