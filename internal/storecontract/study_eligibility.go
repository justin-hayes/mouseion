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

// requireStudyEligible asserts that both Study reads count the identity's
// occurrences and name exactly the given distinct surface forms for it.
func requireStudyEligible(t *testing.T, h Harness, owner, language string, identity domain.StudyItem, occurrences int64, forms ...string) {
	t.Helper()
	assert.Equal(t, occurrences, studyCandidateCounts(t, h, owner, language)[identity], "an eligible occurrence is a Study candidate")
	read, err := h.Study().ListStudyFrequencyForms(owner, language, []domain.StudyItem{identity})
	require.NoError(t, err)
	assert.ElementsMatch(t, forms, distinctStudyForms(read, identity), "only eligible occurrences contribute a form")
}

// requireStudyIneligible asserts that neither Study read counts the identity.
func requireStudyIneligible(t *testing.T, h Harness, owner, language string, identity domain.StudyItem) {
	t.Helper()
	assert.NotContains(t, studyCandidateCounts(t, h, owner, language), identity, "an ineligible occurrence is no Study candidate")
	read, err := h.Study().ListStudyFrequencyForms(owner, language, []domain.StudyItem{identity})
	require.NoError(t, err)
	assert.Empty(t, read[identity], "an ineligible occurrence has no frequency form")
}

// studyOccurrenceAt returns the reference to the occurrence at sentenceOrdinal
// in base's analysis run, with the locator the store resolves for it.
func studyOccurrenceAt(t *testing.T, h Harness, owner string, base domain.StudyOccurrenceRef, sentenceOrdinal int64) domain.StudyOccurrenceRef {
	t.Helper()
	ref := base
	ref.SentenceOrdinal, ref.TokenOrdinal = sentenceOrdinal, 0
	ref.UnitID, ref.StartOffset, ref.EndOffset = "", 0, 0
	located, err := h.StudyCorrections().StudyOccurrenceLocator(owner, ref)
	require.NoError(t, err)
	return located
}

// studyEligibilityScenarios pin the occurrence eligibility rule in the Study
// reads: an occurrence that domain does not count as vocabulary contributes
// no candidate and no frequency form, while an eligible occurrence of the same
// Book does.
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
		{Name: "study occurrences omit an ineligible occurrence while Study counts only the eligible one", Run: func(t *testing.T, h Harness) {
			// ListStudyOccurrences and FindStudyOccurrences follow the learner's
			// corrections and exclusions and the occurrence eligibility rule,
			// as Study's counts do: a Separable particle is not an Eligible
			// occurrence of its lemma, so both reads leave it out and the
			// correction check falls back to the free-adverb occurrence.
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "gut", Lemma: "gut", UPOS: "ADV", Dependency: "advmod"},
				{Surface: "gutes", Lemma: "gut", UPOS: "ADV", Dependency: "compound:prt"},
			}})
			identity := studyWord(Language, "gut", "ADV")
			occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
			require.NoError(t, err)
			require.Len(t, occurrences, 1, "the ineligible occurrence is left out")
			free := occurrences[0]
			assert.EqualValues(t, 0, free.SentenceOrdinal, "the free-adverb occurrence is returned")
			particle := studyOccurrenceAt(t, h, owner, free, 1)
			found, err := h.StudyCorrections().FindStudyOccurrences(owner, identity, particle)
			require.NoError(t, err)
			assert.Equal(t, []domain.StudyOccurrenceRef{free}, found, "the correction check leaves the particle out and returns the free-adverb occurrence")
			found, err = h.StudyCorrections().FindStudyOccurrences(owner, identity, free)
			require.NoError(t, err)
			assert.Equal(t, []domain.StudyOccurrenceRef{free}, found, "a valid source is its own witness")
			requireStudyEligible(t, h, owner, Language, identity, 1, "gut")
		}},
		{Name: "a separable particle is not a valid occurrence of its lemma", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "compound:prt"},
				{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
			}})
			identity := studyWord(Language, "fort", "ADV")
			occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
			require.NoError(t, err)
			require.Len(t, occurrences, 1, "the Separable particle is not an Eligible occurrence of its lemma")
			free := occurrences[0]
			assert.EqualValues(t, 1, free.SentenceOrdinal, "the free-adverb occurrence is returned")
			particle := studyOccurrenceAt(t, h, owner, free, 0)
			for _, test := range []struct {
				name   string
				source domain.StudyOccurrenceRef
			}{
				{"the correction check replaces a particle source with the free-adverb occurrence", particle},
				{"a valid source is its own witness", free},
			} {
				t.Run(test.name, func(t *testing.T) {
					found, err := h.StudyCorrections().FindStudyOccurrences(owner, identity, test.source)
					require.NoError(t, err)
					require.Equal(t, []domain.StudyOccurrenceRef{free}, found, "the correction check leaves the Separable particle out and returns the free-adverb occurrence")
				})
			}
		}},
		{Name: "a word with only particle occurrences has no valid occurrence", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "compound:prt"},
				{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "compound:prt"},
				{Surface: "gut", Lemma: "gut", UPOS: "ADV", Dependency: "advmod"},
			}})
			fort := studyWord(Language, "fort", "ADV")
			occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, fort)
			require.NoError(t, err)
			require.Empty(t, occurrences, "a word with only Separable particle occurrences has no Eligible occurrence")

			anchor, err := h.StudyCorrections().ListStudyOccurrences(owner, studyWord(Language, "gut", "ADV"))
			require.NoError(t, err)
			require.Len(t, anchor, 1)
			for _, test := range []struct {
				name    string
				ordinal int64
			}{
				{"the correction check finds no Eligible occurrence for the first particle occurrence", 0},
				{"the correction check finds no Eligible occurrence for the second particle occurrence", 1},
			} {
				t.Run(test.name, func(t *testing.T) {
					source := studyOccurrenceAt(t, h, owner, anchor[0], test.ordinal)
					found, err := h.StudyCorrections().FindStudyOccurrences(owner, fort, source)
					require.NoError(t, err)
					require.Empty(t, found, "the correction check also finds no Eligible occurrence")
				})
			}
		}},
		{Name: "study eligibility is judged on the corrected lemma, as PostgreSQL does", Run: func(t *testing.T, h Harness) {
			// PostgreSQL reads a corrected occurrence under the decision's lemma
			// and only then applies domain.OccurrenceEligible, so a correction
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
