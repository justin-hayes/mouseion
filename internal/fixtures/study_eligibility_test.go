package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixtureStudyHarness is a contract harness whose store starts with no Study
// state for contractOwner, so these tests only see the Book they seed.
func fixtureStudyHarness(t *testing.T) (*contractHarness, string) {
	t.Helper()
	return &contractHarness{store: NewStore()}, contractOwner
}

// TestFixtureStudyMaterialOnAParticleIsReplacedFromAnEligibleOccurrence holds
// the fixture store's parity with planning: material prepared from a Separable
// particle is superseded and replaced from a free-adverb Eligible occurrence
// (ADR 0154, ADR 0180 §1).
func TestFixtureStudyMaterialOnAParticleIsReplacedFromAnEligibleOccurrence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, owner := fixtureStudyHarness(t)
	bookID := h.SeedBook(t, owner, storecontract.BookSeed{Occurrences: []storecontract.OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: domain.SeparablePrefixDependency},
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	occurrences, err := h.store.ListLemmaReviewOccurrences(ctx, owner, bookID, "fort")
	require.NoError(t, err)
	require.Len(t, occurrences, 2)
	particle, free := occurrences[0], occurrences[1]
	require.Equal(t, int64(0), particle.SentenceOrdinal)
	require.Equal(t, int64(1), free.SentenceOrdinal)

	identity := domain.StudyItem{Language: "de", CanonicalLemma: "fort", UPOS: "ADV"}
	id, created, err := h.store.ReserveStudyMaterial(ctx, owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.store.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: particle.BookID, AnalysisRunID: particle.AnalysisRunID, CorpusID: particle.CorpusID,
		SentenceOrdinal: particle.SentenceOrdinal, TokenOrdinal: particle.TokenOrdinal,
		Sentence: particle.SentenceText, TargetWord: particle.Surface, Gloss: "away", SentenceTranslation: "away.",
		SentenceTranslationTargets: []string{"away"},
	}))

	require.NoError(t, Study{Store: h.store}.EnqueueStudyPreparation(ctx, owner, "de"))
	material, err := h.store.ListCurrentStudyMaterial(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, material, 1)
	require.NotEqual(t, id, material[0].ID, "material from a Separable particle is replaced")
	assert.Equal(t, free.SentenceOrdinal, material[0].SentenceOrdinal, "the replacement comes from the Eligible occurrence")
	assert.Equal(t, free.AnalysisRunID, material[0].AnalysisRunID)
}

// TestFixtureStudyMaterialRefreshRefusesAParticleOnAChangedSentence holds that
// a word in study whose pinned occurrence becomes a Separable particle gets no
// new Gloss from it (ADR 0154, ADR 0180 §1).
func TestFixtureStudyMaterialRefreshRefusesAParticleOnAChangedSentence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, owner := fixtureStudyHarness(t)
	bookID := h.SeedBook(t, owner, storecontract.BookSeed{Occurrences: []storecontract.OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	occurrences, err := h.store.ListLemmaReviewOccurrences(ctx, owner, bookID, "fort")
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	occurrence := occurrences[0]

	identity := domain.StudyItem{Language: "de", CanonicalLemma: "fort", UPOS: "ADV"}
	id, created, err := h.store.ReserveStudyMaterial(ctx, owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.store.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: occurrence.SentenceText, TargetWord: occurrence.Surface, Gloss: "away", SentenceTranslation: "away.",
		SentenceTranslationTargets: []string{"away"},
	}))
	h.SeedIntroducedStudyWord(t, owner, identity, id, time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC))

	// An Analysis update changes the sentence and tags the token as particle.
	const changed = "Er schleppte den Sack fort."
	h.SeedStudySentenceChange(t, owner, bookID, occurrence.SentenceOrdinal, changed, domain.SeparablePrefixDependency)
	require.NoError(t, Study{Store: h.store}.EnqueueStudyPreparation(ctx, owner, "de"))

	material, err := h.store.GetStudyMaterial(ctx, owner, id)
	require.NoError(t, err)
	assert.Equal(t, occurrence.SentenceText, material.Sentence, "no new Gloss is prepared from a Separable particle")
	assert.Equal(t, occurrence.AnalysisRunID, material.AnalysisRunID)
	current, err := h.store.ListCurrentStudyMaterial(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, id, current[0].ID)
	refreshes, err := h.store.ListStudyRefreshes(ctx, owner, "de")
	require.NoError(t, err)
	assert.Empty(t, refreshes, "no refresh is started from a Separable particle")
}

// TestFixtureStudyMaterialRefreshRefusesAParticleWhenOnlyTheDependencyChanges
// holds that a dependency-only Analysis update does not move a word in study
// onto a Separable particle (ADR 0154, ADR 0180 §1).
func TestFixtureStudyMaterialRefreshRefusesAParticleWhenOnlyTheDependencyChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	h, owner := fixtureStudyHarness(t)
	bookID := h.SeedBook(t, owner, storecontract.BookSeed{Occurrences: []storecontract.OccurrenceSeed{
		{Surface: "fort", Lemma: "fort", UPOS: "ADV", Dependency: "advmod"},
	}})
	occurrences, err := h.store.ListLemmaReviewOccurrences(ctx, owner, bookID, "fort")
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	occurrence := occurrences[0]

	identity := domain.StudyItem{Language: "de", CanonicalLemma: "fort", UPOS: "ADV"}
	id, created, err := h.store.ReserveStudyMaterial(ctx, owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.store.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
		Sentence: occurrence.SentenceText, TargetWord: occurrence.Surface, Gloss: "away", SentenceTranslation: "away.",
		SentenceTranslationTargets: []string{"away"},
	}))
	h.SeedIntroducedStudyWord(t, owner, identity, id, time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC))

	// A later analysis keeps the locator, sentence, lemma and UPOS but tags
	// the token as a Separable particle.
	h.SeedStudySentenceChange(t, owner, bookID, occurrence.SentenceOrdinal, occurrence.SentenceText, domain.SeparablePrefixDependency)
	require.NoError(t, Study{Store: h.store}.EnqueueStudyPreparation(ctx, owner, "de"))

	material, err := h.store.GetStudyMaterial(ctx, owner, id)
	require.NoError(t, err)
	assert.Equal(t, occurrence.AnalysisRunID, material.AnalysisRunID, "the material is not moved onto a Separable particle")
	current, err := h.store.ListCurrentStudyMaterial(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, id, current[0].ID)
}

// TestFixtureReviewContextJudgesItsTargetTokenInASharedSpan holds that a
// Review context on a later word of a shared span is judged by that word, not
// the span's first token (ADR 0150, ADR 0157 §10, ADR 0180 §1).
func TestFixtureReviewContextJudgesItsTargetTokenInASharedSpan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewStore()
	const (
		owner    = "span-owner"
		bookID   = "span-book"
		unitID   = "span-unit"
		runID    = bookID + "-run"
		corpusID = bookID + "-corpus"
	)
	store.mu.Lock()
	store.books = append(store.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: bookID + "-source", OwnerID: owner, Language: "de", Title: "Span", MediaType: "text/plain",
			ContentRevisionID: bookID + "-revision", ContentSnapshotID: bookID + "-snapshot",
		},
		BookID: bookID, Signals: analyzedSignals, AnalysisRunID: runID, CorpusID: corpusID,
	})
	store.mu.Unlock()
	for ordinal, dependency := range []string{"advmod", domain.SeparablePrefixDependency} {
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: bookID, CorpusID: corpusID, AnalysisRunID: runID,
			SourceDocumentID: unitID, StartOffset: 0, EndOffset: 4, SentenceOrdinal: 0, TokenOrdinal: int64(ordinal),
			Surface: "fort", RawLemma: "fort", CanonicalLemma: "fort", UPOS: "ADV", Dependency: dependency, SentenceText: "fort",
		})
	}
	identity := domain.StudyItem{Language: "de", CanonicalLemma: "fort", UPOS: "ADV"}
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	progressID := store.SeedMatureStudyWord(owner, identity, domain.StudyMaterialReadyContent{
		BookID: bookID, AnalysisRunID: runID, CorpusID: corpusID, SentenceOrdinal: 0, TokenOrdinal: 1,
		Sentence: "fort", TargetWord: "fort", Gloss: "away", SentenceTranslation: "away.",
		SentenceTranslationTargets: []string{"away"},
	}, now)
	require.NoError(t, store.RecordStudyReviewContext(ctx, owner, domain.ReviewContextRecord{
		ProgressID: progressID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: bookID, AnalysisRunID: runID, CorpusID: corpusID, SentenceOrdinal: 0, TokenOrdinal: 1,
		Sentence: "fort", TargetWord: "fort", Gloss: "away", SentenceTranslation: "away.",
		SentenceTranslationTargets: []string{"away"}, Form: domain.StudyContextForm{Surface: "fort"}, RankingStep: 3,
	}))

	ref := domain.StudyOccurrenceRef{
		BookID: bookID, AnalysisRunID: runID, CorpusID: corpusID,
		SentenceOrdinal: 0, TokenOrdinal: 1, UnitID: unitID, StartOffset: 0, EndOffset: 4,
	}
	held, err := store.StudyOccurrenceSentence(ctx, owner, ref)
	require.NoError(t, err)
	require.Equal(t, int64(1), held.Occurrence.TokenOrdinal, "the locator keeps the context's target token")

	contexts, err := store.ListStudyReviewContexts(ctx, owner, "de", progressID)
	require.NoError(t, err)
	assert.Empty(t, contexts, "the context's later-word target is a Separable particle")
}
