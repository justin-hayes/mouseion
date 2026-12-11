package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyCandidateCounts indexes the Study candidates by identity.
func studyCandidateCounts(t *testing.T, h Harness, owner, language string) map[domain.StudyItem]int64 {
	t.Helper()
	candidates, err := h.Study().ListStudyCandidates(owner, language)
	require.NoError(t, err)
	counts := make(map[domain.StudyItem]int64, len(candidates))
	for _, candidate := range candidates {
		counts[candidate.StudyItem] = candidate.Occurrences
	}
	return counts
}

// requireStudyEligible asserts that all three Study reads count the identity's
// occurrences and name exactly the given distinct surface forms for it.
func requireStudyEligible(t *testing.T, h Harness, owner, language string, identity domain.StudyItem, occurrences int64, forms ...string) {
	t.Helper()
	assert.Equal(t, occurrences, studyCandidateCounts(t, h, owner, language)[identity], "an eligible occurrence is a Study candidate")
	screening, err := h.StudyScreening().ListStudyScreeningCandidates(owner, language)
	require.NoError(t, err)
	byIdentity := screeningByIdentity(screening)
	require.Contains(t, byIdentity, identity, "an eligible occurrence is a Screening candidate")
	assert.Equal(t, occurrences, byIdentity[identity].Occurrences, "Screening counts the eligible occurrences")
	assert.True(t, byIdentity[identity].InReadText)
	read, err := h.Study().ListStudyFrequencyForms(owner, language, []domain.StudyItem{identity})
	require.NoError(t, err)
	assert.ElementsMatch(t, forms, distinctStudyForms(read, identity), "only eligible occurrences contribute a form")
}

// requireStudyIneligible asserts that none of the three Study reads counts the
// identity.
func requireStudyIneligible(t *testing.T, h Harness, owner, language string, identity domain.StudyItem) {
	t.Helper()
	assert.NotContains(t, studyCandidateCounts(t, h, owner, language), identity, "an ineligible occurrence is no Study candidate")
	screening, err := h.StudyScreening().ListStudyScreeningCandidates(owner, language)
	require.NoError(t, err)
	assert.NotContains(t, screeningByIdentity(screening), identity, "an ineligible occurrence is no Screening candidate")
	read, err := h.Study().ListStudyFrequencyForms(owner, language, []domain.StudyItem{identity})
	require.NoError(t, err)
	assert.Empty(t, read[identity], "an ineligible occurrence has no frequency form")
}

// studyEligibilityScenarios pin the selection eligibility rule in the Study
// reads: an occurrence that selection does not count as vocabulary contributes
// no candidate, no Screening word and no frequency form, while an eligible
// occurrence of the same Book does.
func studyEligibilityScenarios() []Scenario {
	return []Scenario{
		{Name: "study eligibility drops a separable verb particle but keeps another adverb", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "aus", Lemma: "aus", UPOS: "ADV", Dependency: "compound:prt"},
				{Surface: "gut", Lemma: "gut", UPOS: "ADV", Dependency: "advmod"},
			}})
			requireStudyIneligible(t, h, owner, Language, studyWord(Language, "aus", "ADV"))
			requireStudyEligible(t, h, owner, Language, studyWord(Language, "gut", "ADV"), 1, "gut")
		}},
		{Name: "study eligibility drops a French negation adverb but keeps another adverb", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Language: "fr", Occurrences: []OccurrenceSeed{
				{Surface: "pas", Lemma: "pas", UPOS: "ADV", Dependency: "advmod"},
				{Surface: "près", Lemma: "près", UPOS: "ADV", Dependency: "advmod"},
			}})
			requireStudyIneligible(t, h, owner, "fr", studyWord("fr", "pas", "ADV"))
			requireStudyEligible(t, h, owner, "fr", studyWord("fr", "près", "ADV"), 1, "près")
		}},
		{Name: "study eligibility drops an adposition occurrence", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "an", Lemma: "an", UPOS: "ADP", Dependency: "case"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			requireStudyIneligible(t, h, owner, Language, studyWord(Language, "an", "ADP"))
			requireStudyEligible(t, h, owner, Language, studyWord(Language, "haus", "NOUN"), 1, "Haus")
		}},
		{Name: "study eligibility drops an inadmissible Latin lemma but keeps an admissible one", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Language: "la", Occurrences: []OccurrenceSeed{
				{Surface: "M.", Lemma: "m.", UPOS: "NOUN"},
				{Surface: "Roma", Lemma: "roma", UPOS: "NOUN"},
			}})
			requireStudyIneligible(t, h, owner, "la", studyWord("la", "m.", "NOUN"))
			requireStudyEligible(t, h, owner, "la", studyWord("la", "roma", "NOUN"), 1, "Roma")
		}},
		{Name: "study eligibility counts one of a lemma's two occurrences when only one is eligible", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "gut", Lemma: "gut", UPOS: "ADV", Dependency: "advmod"},
				{Surface: "gutes", Lemma: "gut", UPOS: "ADV", Dependency: "compound:prt"},
			}})
			requireStudyEligible(t, h, owner, Language, studyWord(Language, "gut", "ADV"), 1, "gut")
		}},
		{Name: "study occurrences list an ineligible occurrence while Study counts only the eligible one", Run: func(t *testing.T, h Harness) {
			// ListStudyOccurrences follows the learner's corrections and
			// exclusions, not the selection eligibility rule: PostgreSQL's
			// concordance read lists an occurrence Study never counts. The
			// fixtures store must not drop it from this read.
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "gut", Lemma: "gut", UPOS: "ADV", Dependency: "advmod"},
				{Surface: "gutes", Lemma: "gut", UPOS: "ADV", Dependency: "compound:prt"},
			}})
			identity := studyWord(Language, "gut", "ADV")
			occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
			require.NoError(t, err)
			assert.Len(t, occurrences, 2, "an ineligible occurrence still resolves to the word")
			requireStudyEligible(t, h, owner, Language, identity, 1, "gut")
		}},
		{Name: "study eligibility is judged on the corrected lemma, as PostgreSQL does", Run: func(t *testing.T, h Harness) {
			// PostgreSQL reads a corrected occurrence under the decision's lemma
			// and only then applies selection.OccurrenceEligible, so a correction
			// to an inadmissible lemma removes the occurrence. The fixtures store
			// must make the same call.
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h) // two occurrences of "Weg", analyzed as "weg"
			weg, corrected := studyWord(Language, "weg", "NOUN"), studyWord(Language, "1", "NOUN")
			requireStudyEligible(t, h, owner, Language, weg, 2, reviewSurface)

			proposal := reviewProposal(h, bookID, "correct", "1", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(proposal, previewProposal(t, h, proposal)))

			requireStudyEligible(t, h, owner, Language, weg, 1, reviewSurface)
			requireStudyIneligible(t, h, owner, Language, corrected)
		}},
	}
}
