//go:build integration

package persistence_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A sentence an Unsuitable-context report retired follows its token to the
// Book's new analysis: the store names it in the run it was reported in and in
// the run an Analysis update carried it to, so the sentence is never chosen
// again.
func TestStudyRetiredOccurrenceFollowsItsTokenToTheAnalysisUpdate(t *testing.T) {
	t.Parallel()
	h := newPostgresHarness(t)
	owner := h.Seeds().Owner()
	identity := domain.StudyItem{Language: "de", CanonicalLemma: "weg", UPOS: "NOUN"}
	bookID := h.Seeds().SeedBook(t, owner, storecontract.BookSeed{
		Vocabulary: []domain.SnapshotIdentity{{Language: "de", CanonicalLemma: "weg", UPOS: "NOUN"}},
		Occurrences: []storecontract.OccurrenceSeed{
			{Surface: "Weg", Lemma: "weg", UPOS: "NOUN"},
			{Surface: "Weg", Lemma: "weg", UPOS: "NOUN"},
		},
	})
	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, identity)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(occurrences), 2, "the Book holds two occurrences")
	original := occurrences[0]
	sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, original)
	require.NoError(t, err)

	// The word is in study in the reported occurrence's sentence, and its
	// material is reported as unsuitable.
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, materialID, domain.StudyMaterialReadyContent{
		BookID: original.BookID, AnalysisRunID: original.AnalysisRunID, CorpusID: original.CorpusID,
		SentenceOrdinal: original.SentenceOrdinal, TokenOrdinal: original.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: "Weg", Gloss: "a way", SentenceTranslation: "A way.",
		SentenceTranslationTargets: []string{"way"},
	}))
	type introducedSeeder interface {
		SeedIntroducedStudyWord(t *testing.T, owner string, identity domain.StudyItem, materialID string, now time.Time) domain.StudyProgress
	}
	seeder, ok := h.Seeds().(introducedSeeder)
	require.True(t, ok, "the harness can seed an introduced Study word")
	word := seeder.SeedIntroducedStudyWord(t, owner, identity, materialID, time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC))
	report, err := h.StudyReports().CreateStudyReport(owner, domain.StudyReportRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps,
		Kind: domain.StudyReportUnsuitableContext, CreatedAt: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	reported := domain.StudyOccurrenceRef{
		BookID: original.BookID, AnalysisRunID: original.AnalysisRunID, CorpusID: original.CorpusID,
		SentenceOrdinal: original.SentenceOrdinal, TokenOrdinal: original.TokenOrdinal,
	}
	require.Equal(t, reported, report.Source, "the report names the reported occurrence")

	// The word has a Review context on the same sentence, so the retirement the
	// report leaves is visible on it too.
	require.NoError(t, h.StudyProgress().RecordStudyReviewContext(owner, domain.ReviewContextRecord{
		ProgressID: word.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: original.BookID, AnalysisRunID: original.AnalysisRunID, CorpusID: original.CorpusID,
		SentenceOrdinal: original.SentenceOrdinal, TokenOrdinal: original.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: "Weg", Gloss: "a way", SentenceTranslation: "A way.",
		SentenceTranslationTargets: []string{"way"}, Form: domain.StudyContextForm{Surface: "Weg"}, RankingStep: 1,
	}))

	retired, err := h.StudyReports().ListRetiredStudyOccurrencesOfWord(owner, identity)
	require.NoError(t, err)
	require.Equal(t, []domain.StudyOccurrenceRef{reported}, retired, "only the run it was reported in is known yet")

	// An Analysis update carries the token, with its locator, to a new run.
	h.Seeds().SeedStudySentenceChange(t, owner, bookID, original.SentenceOrdinal, sentence.Text)
	moved, err := h.StudyCorrections().StudyOccurrenceSentence(owner, original)
	require.NoError(t, err)
	require.NotEqual(t, original.AnalysisRunID, moved.Occurrence.AnalysisRunID, "the token is in the new run")
	assert.Equal(t, original.UnitID, moved.Occurrence.UnitID)
	assert.Equal(t, original.StartOffset, moved.Occurrence.StartOffset)
	assert.Equal(t, original.EndOffset, moved.Occurrence.EndOffset)

	relocated := moved.Occurrence
	relocated.UnitID, relocated.StartOffset, relocated.EndOffset = "", 0, 0
	retired, err = h.StudyReports().ListRetiredStudyOccurrencesOfWord(owner, identity)
	require.NoError(t, err)
	assert.Contains(t, retired, reported, "the run it was reported in")
	assert.Contains(t, retired, relocated, "and the run the Analysis update carried it to")
	otherToken := relocated
	otherToken.TokenOrdinal++
	assert.True(t, domain.RetiredStudyOccurrence(retired, otherToken), "every token of the word in the retired sentence is retired")
	otherSentence := relocated
	otherSentence.SentenceOrdinal++
	assert.False(t, domain.RetiredStudyOccurrence(retired, otherSentence), "another sentence is not")

	// The Review context on the reported sentence stays retired in the new run.
	contexts, err := h.StudyProgress().ListStudyReviewContexts(owner, "de", word.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	assert.True(t, contexts[0].Retired, "the context follows the retirement to the new run")
}
