package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureConcordanceServesHausAndMultiBookOccurrences(t *testing.T) {
	store := NewStore()

	haus, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus"})
	require.NoError(t, err)
	require.NotEmpty(t, haus.Occurrences)
	for _, occurrence := range haus.Occurrences {
		assert.Equal(t, "haus", occurrence.CanonicalLemma)
	}

	books, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "fixture-books"})
	require.NoError(t, err)
	assert.NotEmpty(t, books.Occurrences)
}

func TestFixtureConcordanceAttachesSeededEncountersAndLookupsToALemma(t *testing.T) {
	store := NewStore()
	last := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	store.SeedBookEncounters(OwnerID, BookID, "de", []SeededEncounter{{
		CanonicalLemma: "haus", UPOS: "NOUN", Count: 2, First: last.Add(-time.Hour), Last: last,
		Occurrences: []SeededEncounterOccurrence{{UnitID: "fixture-concordance-unit", Start: 4, End: 8, Last: last}},
	}})
	store.SeedBookEncounters(OwnerID, "fixture-kwic-two", "de", []SeededEncounter{{
		CanonicalLemma: "haus", UPOS: "NOUN", Count: 1, First: last, Last: last,
	}})
	store.SeedConcordanceLookups(OwnerID, "de", []SeededLookupTotal{{CanonicalLemma: "haus", UPOS: "NOUN", Count: 2}})

	result, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus"})
	require.NoError(t, err)
	require.Len(t, result.EncounterSummaries, 1)
	summary := result.EncounterSummaries[0]
	assert.Equal(t, "haus", summary.Identity.CanonicalLemma)
	assert.Equal(t, int64(3), summary.Count)
	assert.Equal(t, 2, summary.BookCount)
	assert.Equal(t, int64(2), summary.Lookups)
	var met domain.ConcordanceResultOccurrence
	for _, occurrence := range result.Occurrences {
		if occurrence.EffectiveLemma == "haus" {
			met = occurrence
			break
		}
	}
	assert.True(t, met.LastMet.Equal(last), "the seeded occurrence shows when it was last met")

	form, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchForm})
	require.NoError(t, err)
	assert.Empty(t, form.EncounterSummaries, "a form lookup shows no reading history")
	var marked int
	for _, occurrence := range form.Occurrences {
		if !occurrence.LastMet.IsZero() {
			marked++
		}
	}
	assert.Positive(t, marked, "a form lookup still marks the occurrences the reading met")
}

// TestFixtureSentenceStudyServesStoredMorphology exercises the fixtureserver's
// Sentence study read path so the browser smoke fixtures carry morphology into
// the text alternative, in source order and with empty features preserved.
func TestFixtureSentenceStudyServesStoredMorphology(t *testing.T) {
	store := NewStore()

	study, err := store.GetVocabularySentenceStudy(t.Context(), OwnerID, BookID, ResultRunID, "fixture-corpus", "fixture-concordance-unit", 2, 1, "Haus")
	require.NoError(t, err)
	require.Len(t, study.Tokens, 6)
	assert.Equal(t, map[string]string{"Case": "Nom", "Gender": "Neut", "Number": "Sing"}, study.Tokens[0].Morphology)
	assert.Equal(t, "Haus", study.Tokens[1].Surface)
	assert.True(t, study.Tokens[1].Corrected)
	assert.Equal(t, map[string]string{"Mood": "Ind", "Number": "Sing", "Person": "3", "Tense": "Pres", "VerbForm": "Fin"}, study.Tokens[2].Morphology)
	assert.Empty(t, study.Tokens[3].Morphology, "a word with no supplied features keeps empty morphology")
	assert.Equal(t, map[string]string{"PartType": "Sep"}, study.Tokens[4].Morphology)
}

// TestFixturePoetryPresentationsServeVerseLinesAndAttribution exercises the
// fixture server's line-aware Concordance and Sentence study data so browser
// acceptance can prove source lines, per-line morphology and attribution
// without a fake analyzer claim.
func TestFixturePoetryPresentationsServeVerseLinesAndAttribution(t *testing.T) {
	store := NewStore()
	ctx := t.Context()

	concordance, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "fixture-poetry"})
	require.NoError(t, err)
	require.Len(t, concordance.Occurrences, 1)
	occurrence := concordance.Occurrences[0]
	assert.Equal(t, fixturePoetrySentence, occurrence.SentenceText)
	assert.Contains(t, occurrence.SentenceText, "\n")

	study, err := store.GetVocabularySentenceStudy(ctx, OwnerID, "fixture-kwic-poetry", ResultRunID, "fixture-corpus", "fixture-poetry-unit", 0, 1, "Geist")
	require.NoError(t, err)
	assert.Contains(t, study.SentenceText, "\n")
	assert.Equal(t, domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: "Mephistopheles"}, study.Attribution)
	require.Len(t, study.Tokens, 29)
	assert.Equal(t, "Geist", study.Tokens[1].Surface)
	assert.Equal(t, int64(4), study.Tokens[1].StartOffset)
	assert.Equal(t, int64(9), study.Tokens[1].EndOffset)

	stage, err := store.GetVocabularySentenceStudy(ctx, OwnerID, "fixture-kwic-poetry", ResultRunID, "fixture-corpus", "fixture-stage-unit", 0, 1, "schlägt")
	require.NoError(t, err)
	assert.Equal(t, domain.SourceAttribution{Kind: domain.AttributionStageDirection}, stage.Attribution)
	assert.Equal(t, "schlägt", stage.Tokens[1].Surface)
}

// TestFixtureConcordanceReportsStaleErrorsPriorityAndEmptyPages holds the
// Concordance edge responses: a stale revision is flagged without occurrences,
// the canned server-error and timeout terms surface the same errors the
// PostgreSQL adapter returns, a captured priority Book always matches the
// single-Book fixture corpus, and a page past the matches is empty.
func TestFixtureConcordanceReportsStaleErrorsPriorityAndEmptyPages(t *testing.T) {
	store := NewStore()
	ctx := t.Context()

	t.Run("a stale revision is flagged without occurrences", func(t *testing.T) {
		stale, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Revision: "fixture-stale-revision"})
		require.NoError(t, err)
		assert.True(t, stale.Stale)
		assert.Empty(t, stale.Occurrences)
	})

	t.Run("the canned server error reports an error", func(t *testing.T) {
		_, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "fixture-server-error"})
		require.Error(t, err)
	})

	t.Run("the canned timeout reports a deadline", func(t *testing.T) {
		_, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "fixture-server-timeout"})
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})

	t.Run("a captured priority Book always matches", func(t *testing.T) {
		priority, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Priority: BookID, Page: 1})
		require.NoError(t, err)
		assert.Equal(t, domain.ConcordancePriorityMatches, priority.PriorityState)
		assert.Equal(t, BookID, priority.PriorityBookID)
	})

	t.Run("a page past the matches is empty", func(t *testing.T) {
		beyond, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Page: 100})
		require.NoError(t, err)
		assert.Empty(t, beyond.Occurrences)
		assert.False(t, beyond.HasNext)
	})
}

// TestFixtureConcordanceAppliesSuppliedAndFormInterpretations holds how a
// Concordance lookup interprets its term: a supplied interpretation is honored,
// a term that is not an evidenced fixture lemma falls back to a source-form
// match, and an unrecognized interpretation matches nothing.
func TestFixtureConcordanceAppliesSuppliedAndFormInterpretations(t *testing.T) {
	store := NewStore()
	ctx := t.Context()

	t.Run("a supplied form interpretation matches the source form", func(t *testing.T) {
		supplied, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: domain.ConcordanceMatchForm, UPOS: "NOUN", Page: 1})
		require.NoError(t, err)
		assert.Equal(t, domain.ConcordanceMatchForm, supplied.Match)
		require.NotEmpty(t, supplied.Occurrences)
		for _, occurrence := range supplied.Occurrences {
			assert.Equal(t, "NOUN", string(occurrence.UPOS))
		}
	})

	t.Run("a term that is not an evidenced lemma falls back to form", func(t *testing.T) {
		form, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "sehen", Page: 1})
		require.NoError(t, err)
		assert.Equal(t, domain.ConcordanceMatchForm, form.Match)
		assert.Empty(t, form.Occurrences)
	})

	t.Run("an unrecognized interpretation matches nothing", func(t *testing.T) {
		unrecognized, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Match: "unrecognized", Page: 1})
		require.NoError(t, err)
		assert.Empty(t, unrecognized.Occurrences)
	})
}

// TestFixtureSyntaxPresentationServesANativeAGDTSentence exercises the Greek
// native_agdt fixture so browser acceptance can open Word relations.
func TestFixtureSyntaxPresentationServesANativeAGDTSentence(t *testing.T) {
	store := NewStore()
	ctx := t.Context()

	concordance, err := store.ListVocabularyConcordance(ctx, OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "fixture-syntax"})
	require.NoError(t, err)
	require.Len(t, concordance.Occurrences, 1)
	occurrence := concordance.Occurrences[0]
	assert.Equal(t, "ὅτι", occurrence.Surface)

	study, err := store.GetVocabularySentenceStudy(ctx, OwnerID, occurrence.BookID, ResultRunID, "fixture-corpus", occurrence.UnitID, 0, occurrence.TokenOrdinal, occurrence.Surface)
	require.NoError(t, err)
	assert.Equal(t, "native_agdt", study.SyntaxState)
	require.Len(t, study.Tokens, 6)
	assert.Equal(t, "e_1", study.Tokens[2].HeadUnprintedNode)
	require.Len(t, study.UnprintedNodes, 1)
	assert.Equal(t, "e_1", study.UnprintedNodes[0].SourceID)
}

func TestFixtureConcordanceServesTheKriegLemmaWithItsForms(t *testing.T) {
	t.Parallel()
	store := NewStore()

	all, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "krieg"})
	require.NoError(t, err)
	assert.Len(t, all.Occurrences, 6)
	assert.EqualValues(t, 2, all.TocHidden)
	require.Len(t, all.Forms, 3)
	assert.Equal(t, "Krieg", all.Forms[0].Surface)

	narrowed, err := store.ListVocabularyConcordance(t.Context(), OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "krieg", Form: "Krieges"})
	require.NoError(t, err)
	assert.Len(t, narrowed.Occurrences, 2)
	for _, form := range narrowed.Forms {
		assert.Equal(t, form.Surface == "Krieges", form.Applied)
	}
}
