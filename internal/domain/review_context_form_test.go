package domain

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func reviewContextForm(surface, features string) StudyContextForm {
	return StudyContextForm{Surface: surface, Features: features}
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

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, nil)

	if got, want := reviewContextCandidateKeys(ranked), []string{"latest-met", "older-met", "other", "same-form"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want %v", got, want)
	}
	steps := make([]int, 0, len(ranked))
	for _, candidate := range ranked {
		steps = append(steps, ReviewContextRankingStep(introduced, candidate.Form, met, ReviewContextFormTimes{}, nil))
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

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, nil)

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

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, nil)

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

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, shown, nil)

	if got, want := reviewContextCandidateKeys(ranked), []string{"unshown-met", "shown-met"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want only the unshown met form in step 1, got %v", got, want)
	}
	if step := ReviewContextRankingStep(introduced, reviewContextForm("haeuser", "Case=Nom|Number=Plur"), met, shown, nil); step != 3 {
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
		form StudyContextForm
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
			if got := ReviewContextRankingStep(introduced, test.form, met, shown, nil); got != test.want {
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

	ranked := RankReviewContextCandidates("de", introduced, candidates, ReviewContextFormTimes{}, ReviewContextFormTimes{}, nil)

	if got, want := reviewContextCandidateKeys(ranked), []string{"b", "a", "c"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want the higher quality then the key, got %v", got, want)
	}
	for _, candidate := range ranked {
		if step := ReviewContextRankingStep(introduced, candidate.Form, ReviewContextFormTimes{}, ReviewContextFormTimes{}, nil); step != 4 {
			t.Fatalf("an invariable word's candidate is step %d, want 4", step)
		}
	}
}

func reviewContextUpcomingForms(forms ...StudyContextForm) ReviewContextUpcomingForms {
	upcoming := ReviewContextUpcomingForms{}
	for _, form := range forms {
		upcoming.Add(form)
	}
	return upcoming
}

func TestRankReviewContextCandidatesPrefersUpcomingFormsAfterMetForms(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	met := reviewContextFormTimes(map[string]time.Time{"hauses": at})
	upcoming := reviewContextUpcomingForms(reviewContextForm("haeuser", "Case=Nom|Number=Plur"))
	candidates := []ReviewContextCandidate{
		{Key: "same-form", Form: introduced, Quality: 100},
		{Key: "other", Form: reviewContextForm("hausen", "Case=Dat|Number=Plur"), Quality: 90},
		{Key: "upcoming", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), Quality: 1},
		{Key: "met", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing"), Quality: 1},
	}

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, upcoming)

	if got, want := reviewContextCandidateKeys(ranked), []string{"met", "upcoming", "other", "same-form"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want a met form, then an upcoming form, then the other forms %v", got, want)
	}
	steps := make([]int, 0, len(ranked))
	for _, candidate := range ranked {
		steps = append(steps, ReviewContextRankingStep(introduced, candidate.Form, met, ReviewContextFormTimes{}, upcoming))
	}
	if got, want := steps, []int{1, 2, 3, 4}; !equalInts(got, want) {
		t.Fatalf("ranked steps = %v, want %v", got, want)
	}
}

func TestRankReviewContextCandidatesPutsAShownUpcomingFormInStepThree(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	shown := reviewContextFormTimes(map[string]time.Time{"haeuser": at})
	upcoming := reviewContextUpcomingForms(reviewContextForm("haeuser", "Case=Nom|Number=Plur"))
	candidates := []ReviewContextCandidate{
		{Key: "shown-upcoming", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur")},
	}

	if step := ReviewContextRankingStep(introduced, candidates[0].Form, ReviewContextFormTimes{}, shown, upcoming); step != 3 {
		t.Fatalf("a shown upcoming form is step %d, want 3", step)
	}
	ranked := RankReviewContextCandidates("de", introduced, candidates, ReviewContextFormTimes{}, shown, upcoming)
	if got, want := reviewContextCandidateKeys(ranked), []string{"shown-upcoming"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want %v", got, want)
	}
}

func TestReviewContextRankingStepMatchesTheWholeUpcomingForm(t *testing.T) {
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	upcoming := reviewContextUpcomingForms(reviewContextForm("haeuser", "Case=Nom|Number=Plur"))
	shown := reviewContextFormTimes(map[string]time.Time{"hauses": time.Now()})
	met := reviewContextFormTimes(map[string]time.Time{"haeuser": time.Now()})
	tests := []struct {
		name string
		form StudyContextForm
		met  ReviewContextFormTimes
		want int
	}{
		{"a form in upcoming text", reviewContextForm("haeuser", "Case=Nom|Number=Plur"), ReviewContextFormTimes{}, 2},
		{"the same surface in another form", reviewContextForm("haeuser", "Case=Acc|Number=Sing"), ReviewContextFormTimes{}, 3},
		{"a met and upcoming form is step 1", reviewContextForm("haeuser", "Case=Nom|Number=Plur"), met, 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ReviewContextRankingStep(introduced, test.form, test.met, shown, upcoming); got != test.want {
				t.Fatalf("ReviewContextRankingStep = %d, want %d", got, test.want)
			}
		})
	}
}

func equalStrings(a, b []string) bool { return slices.Equal(a, b) }

func equalInts(a, b []int) bool { return slices.Equal(a, b) }

func TestReviewContextFormTimesFoldSurfaces(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	t.Run("an empty surface is not a form", func(t *testing.T) {
		t.Parallel()
		times := ReviewContextFormTimes{}
		times.Add("  ", at)
		require.Empty(t, times)
	})
	t.Run("a surface seen twice keeps its latest moment", func(t *testing.T) {
		t.Parallel()
		times := ReviewContextFormTimes{}
		times.Add("Haus", at)
		times.Add("HAUS", at.Add(time.Hour))
		last, ok := times.last("haus")
		require.True(t, ok)
		require.True(t, last.Equal(at.Add(time.Hour)))
	})
}

func TestReviewContextUpcomingFormsCompareTheFullForm(t *testing.T) {
	t.Parallel()
	t.Run("an empty surface never matches", func(t *testing.T) {
		t.Parallel()
		forms := ReviewContextUpcomingForms{}
		forms.Add(StudyContextForm{Surface: " "})
		require.Empty(t, forms)
		require.False(t, forms.Contains(StudyContextForm{Surface: ""}))
	})
	t.Run("surface, features and split all decide", func(t *testing.T) {
		t.Parallel()
		forms := ReviewContextUpcomingForms{}
		forms.Add(StudyContextForm{Surface: "Häuser", Features: "Case=Nom|Number=Plur"})
		require.True(t, forms.Contains(StudyContextForm{Surface: "HÄUSER", Features: "Case=Nom|Number=Plur"}))
		require.False(t, forms.Contains(StudyContextForm{Surface: "Häuser", Features: "Case=Acc|Number=Plur"}))
		require.False(t, forms.Contains(StudyContextForm{Surface: "Häuser", Features: "Case=Nom|Number=Plur", Split: true}))
	})
}

func TestRankReviewContextCandidatesPrefersAnOccurrenceOutsideAnIdiom(t *testing.T) {
	t.Parallel()
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	form := reviewContextForm("hausen", "Case=Dat|Number=Plur")
	inIdiom := ReviewContextCandidate{Key: "idiom", Form: form, InIdiom: true, Quality: 100}
	outside := ReviewContextCandidate{Key: "outside", Form: form, Quality: 1}

	ranked := RankReviewContextCandidates("de", introduced, []ReviewContextCandidate{inIdiom, outside}, ReviewContextFormTimes{}, ReviewContextFormTimes{}, nil)

	if got, want := reviewContextCandidateKeys(ranked), []string{"outside", "idiom"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want an occurrence outside an Idiom first %v", got, want)
	}
}

func TestRankReviewContextCandidatesPrefersADistinctFormWithinEachStep(t *testing.T) {
	t.Parallel()
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	met := reviewContextFormTimes(map[string]time.Time{"haeuser": at, "hauses": at})
	upcoming := reviewContextUpcomingForms(
		reviewContextForm("häuser", "Case=Nom|Number=Plur"),
		reviewContextForm("hause", "Case=Dat|Number=Sing"),
	)
	candidates := []ReviewContextCandidate{
		// Step 1: both forms were met and neither was shown. The umlaut form
		// is Distinct; the regular form has the higher quality and the later
		// Encounter, so only the Distinct rule can put it second.
		{Key: "step-1-regular", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing"), Quality: 100, MetAt: at.Add(time.Hour)},
		{Key: "step-1-distinct", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), Quality: 1, MetAt: at},
		// Step 2: the same split among upcoming forms.
		{Key: "step-2-regular", Form: reviewContextForm("hause", "Case=Dat|Number=Sing"), Quality: 100},
		{Key: "step-2-distinct", Form: reviewContextForm("häuser", "Case=Nom|Number=Plur"), Quality: 1},
		// Step 3: the same split among other forms.
		{Key: "step-3-regular", Form: reviewContextForm("hausen", "Case=Dat|Number=Plur"), Quality: 100},
		{Key: "step-3-distinct", Form: reviewContextForm("häusern", "Case=Dat|Number=Plur"), Quality: 1},
		// Step 4 is always the introducing form, which can never be Distinct.
		{Key: "step-4-introducing", Form: introduced, Quality: 100},
	}

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, upcoming)

	want := []string{
		"step-1-distinct", "step-1-regular",
		"step-2-distinct", "step-2-regular",
		"step-3-distinct", "step-3-regular",
		"step-4-introducing",
	}
	if got := reviewContextCandidateKeys(ranked); !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want a Distinct form first within each step %v", got, want)
	}
}

func TestRankReviewContextCandidatesKeepsTheStepsAboveADistinctForm(t *testing.T) {
	t.Parallel()
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	at := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	met := reviewContextFormTimes(map[string]time.Time{"hauses": at})
	upcoming := reviewContextUpcomingForms(reviewContextForm("häuser", "Case=Nom|Number=Plur"))
	candidates := []ReviewContextCandidate{
		{Key: "step-1-regular", Form: reviewContextForm("hauses", "Case=Gen|Number=Sing"), Quality: 1},
		{Key: "step-2-distinct", Form: reviewContextForm("häuser", "Case=Nom|Number=Plur"), Quality: 100},
	}

	ranked := RankReviewContextCandidates("de", introduced, candidates, met, ReviewContextFormTimes{}, upcoming)

	if got, want := reviewContextCandidateKeys(ranked), []string{"step-1-regular", "step-2-distinct"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want a step-1 form before a step-2 Distinct form %v", got, want)
	}
}

func TestRankReviewContextCandidatesKeepsAnIdiomLastAmongDistinctForms(t *testing.T) {
	t.Parallel()
	introduced := reviewContextForm("haus", "Case=Nom|Number=Sing")
	// Both are step 3 and Distinct; only the Idiom condition separates them.
	inIdiom := ReviewContextCandidate{Key: "idiom", Form: reviewContextForm("häusern", "Case=Dat|Number=Plur"), InIdiom: true, Quality: 100}
	outside := ReviewContextCandidate{Key: "outside", Form: reviewContextForm("haeuser", "Case=Nom|Number=Plur"), Quality: 1}

	ranked := RankReviewContextCandidates("de", introduced, []ReviewContextCandidate{inIdiom, outside}, ReviewContextFormTimes{}, ReviewContextFormTimes{}, nil)

	if got, want := reviewContextCandidateKeys(ranked), []string{"outside", "idiom"}; !equalStrings(got, want) {
		t.Fatalf("ranked keys = %v, want an occurrence outside an Idiom first even when the Idiom is Distinct %v", got, want)
	}
}
