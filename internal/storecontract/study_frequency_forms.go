package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// distinctStudyForms is the identity's surface forms, each once. The PostgreSQL
// read returns a distinct set per Book while the fixtures read names every
// occurrence, and the frequency floor sums distinct forms, so a scenario
// compares the set both adapters state (ADR 0160).
func distinctStudyForms(forms map[domain.StudyItem][]string, identity domain.StudyItem) []string {
	seen := make(map[string]bool, len(forms[identity]))
	distinct := make([]string, 0, len(forms[identity]))
	for _, form := range forms[identity] {
		if seen[form] {
			continue
		}
		seen[form] = true
		distinct = append(distinct, form)
	}
	return distinct
}

func studyFrequencyFormsScenarios() []Scenario {
	return []Scenario{
		{Name: "study frequency forms are the distinct surface forms of each identity, across the language's Books", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Buch", Lemma: "buch", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Häuser", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})

			forms, err := h.Study().ListStudyFrequencyForms(owner, Language, []domain.StudyItem{
				studyNoun("haus"), studyNoun("buch"), studyNoun("katze"),
			})
			require.NoError(t, err)
			assert.ElementsMatch(t, []string{"Haus", "Häuser"}, distinctStudyForms(forms, studyNoun("haus")),
				"each distinct surface form of the identity contributes once, across analyzed Books")
			assert.ElementsMatch(t, []string{"Buch"}, distinctStudyForms(forms, studyNoun("buch")))
			assert.Empty(t, forms[studyNoun("katze")], "an identity with no occurrence has no forms")

			none, err := h.Study().ListStudyFrequencyForms(h.Seeds().OtherOwner(), Language, []domain.StudyItem{studyNoun("haus")})
			require.NoError(t, err)
			assert.Empty(t, none, "another learner's Books contribute no forms")

			other, err := h.Study().ListStudyFrequencyForms(owner, "it", []domain.StudyItem{studyNoun("haus")})
			require.NoError(t, err)
			assert.Empty(t, other, "the read is scoped to the study language")
		}},
		{Name: "study frequency forms apply a Lemma correction and an Occurrence exclusion", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h) // two occurrences of "Weg", analyzed as "weg"
			wanted := []domain.StudyItem{studyNoun("weg"), studyNoun("pfad")}
			read := func() map[domain.StudyItem][]string {
				forms, err := h.Study().ListStudyFrequencyForms(owner, Language, wanted)
				require.NoError(t, err)
				return forms
			}

			forms := read()
			assert.ElementsMatch(t, []string{reviewSurface}, distinctStudyForms(forms, studyNoun("weg")))
			assert.Empty(t, forms[studyNoun("pfad")], "an occurrence's analyzed lemma keeps its form under that identity")

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			forms = read()
			assert.ElementsMatch(t, []string{reviewSurface}, distinctStudyForms(forms, studyNoun("pfad")),
				"a correction moves the occurrence's form to the corrected identity")
			assert.ElementsMatch(t, []string{reviewSurface}, distinctStudyForms(forms, studyNoun("weg")),
				"the uncorrected occurrence stays")

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			forms = read()
			assert.ElementsMatch(t, []string{reviewSurface}, distinctStudyForms(forms, studyNoun("pfad")))
			assert.Empty(t, forms[studyNoun("weg")],
				"an excluded occurrence's form contributes nothing, and an identity with none is absent")
		}},
	}
}
