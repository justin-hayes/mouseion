package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// studyContextCard is a Mature recognition card showing the given Review
// context, whose translation carries the given English target alignment.
func studyContextCard(targets []string, showAnswer bool) studyPageView {
	progress := domain.StudyProgress{
		ID: "p-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Memory: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays},
	}
	card := domain.StudyCard{
		Progress: progress,
		Material: domain.StudyMaterial{
			Sentence: "Hier steht das Haus.", TargetWord: "Haus", Gloss: "house",
			SentenceTranslation: "The house stands here.",
		},
		Context: &domain.ReviewContext{
			ID: "c-1", ProgressID: progress.ID,
			Sentence: "Am Ende steht das Haus.", TargetWord: "Haus", Gloss: "a building",
			SentenceTranslation: "A translation.", SentenceTranslationTargets: targets,
		},
	}
	return studyPageView{Language: "de", LanguageLabel: "German", Available: true, Card: newStudyCardView("de", card, showAnswer)}
}

// A Review context's own English target alignment is emphasised on the answer
// side; an alignment that does not validate leaves the context's translation
// plain, so the card never guesses which word the translation meant.
func TestStudyContextCardEmphasisesItsEnglishTargetAlignment(t *testing.T) {
	t.Parallel()
	t.Run("a valid alignment is emphasised", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studyContextCard([]string{"translation"}, true))
		require.Contains(t, page, "A <mark>translation</mark>.")
		require.Contains(t, page, "a building", "the card shows the context's own Gloss")
	})

	cases := []struct {
		name    string
		targets []string
	}{
		{"no alignment", []string{}},
		{"an alignment missing from the translation", []string{"missing"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyContextCard(tc.targets, true))
			require.Contains(t, page, "A translation.", "the translation is shown plain")
			require.NotContains(t, page, "<mark>translation</mark>", "an unusable alignment is never guessed")
		})
	}
}
