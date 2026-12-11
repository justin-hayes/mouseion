package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningByIdentity indexes a Screening read by the identity it names.
func screeningByIdentity(candidates []domain.StudyScreeningCandidate) map[domain.StudyItem]domain.StudyScreeningCandidate {
	byIdentity := make(map[domain.StudyItem]domain.StudyScreeningCandidate, len(candidates))
	for _, candidate := range candidates {
		byIdentity[candidate.StudyItem] = candidate
	}
	return byIdentity
}

func studyScreeningScenarios() []Scenario {
	return []Scenario{
		{Name: "study Screening reads the words met in Read text with their occurrences and forms", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})

			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(candidates)
			require.Contains(t, byIdentity, studyNoun("haus"))
			require.Contains(t, byIdentity, studyNoun("hund"))
			assert.EqualValues(t, 3, byIdentity[studyNoun("haus")].Occurrences, "occurrences count across analyzed Books")
			assert.EqualValues(t, 1, byIdentity[studyNoun("hund")].Occurrences)
			assert.True(t, byIdentity[studyNoun("haus")].InReadText)
			assert.ElementsMatch(t, []string{"Haus"}, byIdentity[studyNoun("haus")].Forms)
			assert.ElementsMatch(t, []string{"Hund"}, byIdentity[studyNoun("hund")].Forms)

			none, err := h.StudyScreening().ListStudyScreeningCandidates(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			assert.Empty(t, none, "another learner's Read text is not the learner's")

			other, err := h.StudyScreening().ListStudyScreeningCandidates(owner, "it")
			require.NoError(t, err)
			assert.Empty(t, other, "the read is scoped to the screening language")
		}},
		{Name: "study Screening applies a Lemma correction and an Occurrence exclusion", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h)

			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(candidates)
			require.Contains(t, byIdentity, studyNoun("weg"))
			assert.EqualValues(t, 2, byIdentity[studyNoun("weg")].Occurrences)

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			candidates, err = h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity = screeningByIdentity(candidates)
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].Occurrences, "a correction moves one occurrence to the corrected identity")
			assert.EqualValues(t, 1, byIdentity[studyNoun("weg")].Occurrences)

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			candidates, err = h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity = screeningByIdentity(candidates)
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].Occurrences, "an excluded occurrence is never met in Read text")
			assert.NotContains(t, byIdentity, studyNoun("weg"), "an identity with no occurrence left is absent")
		}},
		{Name: "study Screening reads nothing without Read text", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{MetadataOnly: true})
			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, candidates)
		}},
	}
}
