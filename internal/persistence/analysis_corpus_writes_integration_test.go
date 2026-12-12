//go:build integration

package persistence

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// corpusWriteFixture seeds the run and corpus the corpus-write store methods
// write into, outside the transaction under test.
type corpusWriteFixture struct {
	store     *PostgresStore
	owner     string
	source    domain.SourceMaterial
	runID     string
	artifact  domain.NormalizedArtifact
	sentences []analyzer.Sentence
}

func newCorpusWriteFixture(t *testing.T, ctx context.Context) corpusWriteFixture {
	t.Helper()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "corpus-writes")
	require.NoError(t, err)
	_, source := createConcordanceBook(t, ctx, store, owner.ID, "Corpus Writes", "corpus-writes", []domain.ExtractedUnit{
		concordanceUnit(0, "corpus-writes-unit", "Das Haus steht zum Verkauf.", 0, 27),
	})
	var revisionID, snapshotID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT current_content_revision_id::text, current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`,
		owner.ID, source.ID).Scan(&revisionID, &snapshotID))
	runID := uuid.NewString()
	_, err = store.Pool().Exec(ctx,
		`INSERT INTO analysis_runs(id,owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		 VALUES($1,$2,$3,$4,$5,'test','1','corpus-writes','completed',now())`,
		runID, owner.ID, source.ID, revisionID, snapshotID)
	require.NoError(t, err)

	unitID := domain.EPUBUnitID(0, "corpus-writes-unit")
	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma string, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: "NOUN", Dependency: "dep", Head: 0, Location: at(start, end), Morphology: map[string]string{"Case": "Nom"}}
	}
	sentences := []analyzer.Sentence{{
		Text: "Das Haus steht zum Verkauf.", Location: at(0, 27),
		Citations: []string{"1.1"},
		Tokens: []analyzer.Token{
			word("Das", "der", 0, 3), word("Haus", "haus", 4, 8), word("steht", "stehen", 9, 14), word("zum", "zu", 15, 18), word("Verkauf", "verkauf", 19, 26),
			{Surface: "x", RawLemma: "x", CanonicalLemma: "x", UPOS: "X", Dependency: "dep", Head: 5, HeadUnprintedNode: "n1", Location: at(27, 28)},
		},
		MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 3, WrittenForm: "zum", Location: at(15, 18)}},
		Entities:        []analyzer.NamedEntity{{FirstWord: 1, LastWord: 1, Type: analyzer.NamedEntityPlace}},
		UnprintedNodes:  []analyzer.UnprintedSyntaxNode{{SourceID: "n1", Dependency: "PRED"}},
	}, {
		// A sentence with no citations stores an empty array, never NULL.
		Text: "Zweiter Satz.", Location: at(28, 40),
	}}
	return corpusWriteFixture{
		store: store, owner: owner.ID, source: source, runID: runID,
		artifact: domain.NormalizedArtifact{
			ContentHash: "sha256:corpus-writes-" + runID, Language: "de", SchemaVersion: "1",
			NormalizationProfile: "casefold", NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
		},
		sentences: sentences,
	}
}

// TestCorpusWritesPersistTheNormalizedCorpus writes one run's artifact, lemmas,
// completed corpus, sentences, nodes, tokens, Multiword tokens and Named
// entities through the store seam, then reads each back.
func TestCorpusWritesPersistTheNormalizedCorpus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCorpusWriteFixture(t, ctx)
	fx := f.artifact
	lemmas := []domain.SharedLemma{
		{ContentHash: fx.ContentHash, Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", Morphology: []byte(`{}`), Frequency: 2},
		{ContentHash: fx.ContentHash, Language: "de", CanonicalLemma: "stehen", UPOS: "VERB", Morphology: []byte(`{}`), Frequency: 1},
	}
	tx, err := f.store.Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, f.store.InsertCorpusArtifactTx(ctx, tx, fx))
	require.NoError(t, f.store.UpsertSharedLemmasTx(ctx, tx, lemmas))
	corpus := CompletedCorpus{
		OwnerID: f.owner, SourceMaterialID: f.source.ID, ArtifactHash: fx.ContentHash, AnalysisRunID: f.runID,
		AnalyzableTokenCount: 6, DistinctLemmaCount: 2,
		TextProfile: domain.TextProfile{SentenceCount: 2, NormalizedTokenCount: 6, P90SentenceTokenCount: 5, LongSentenceCount: 0},
	}
	corpusID, err := f.store.InsertCompletedCorpusTx(ctx, tx, corpus)
	require.NoError(t, err)
	require.NotEmpty(t, corpusID)
	// A second write for the same run finds the existing corpus instead of
	// inserting a duplicate.
	again, err := f.store.InsertCompletedCorpusTx(ctx, tx, corpus)
	require.NoError(t, err)
	assert.Equal(t, corpusID, again)

	target := CorpusWriteTarget{OwnerID: f.owner, AnalysisRunID: f.runID, CorpusID: corpusID, Language: "de"}
	require.NoError(t, f.store.InsertCorpusSentencesTx(ctx, tx, target, f.sentences))
	require.NoError(t, f.store.InsertCorpusUnprintedNodesTx(ctx, tx, target, f.sentences))
	require.NoError(t, f.store.InsertCorpusTokensTx(ctx, tx, target, f.sentences))
	require.NoError(t, f.store.InsertCorpusMultiwordTokensTx(ctx, tx, target, f.sentences))
	require.NoError(t, f.store.InsertCorpusNamedEntitiesTx(ctx, tx, target, f.sentences))
	require.NoError(t, f.store.RefreshCorpusStatisticsTx(ctx, tx))
	require.NoError(t, tx.Commit(ctx))

	var status string
	var sentenceCount, normalizedTokenCount int64
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT status, sentence_count, normalized_token_count FROM corpora WHERE owner_id=$1 AND id=$2`,
		f.owner, corpusID).Scan(&status, &sentenceCount, &normalizedTokenCount))
	assert.Equal(t, "complete", status)
	assert.Equal(t, int64(2), sentenceCount)
	assert.Equal(t, int64(6), normalizedTokenCount)

	var citations []string
	var citationsNull bool
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT citations, citations IS NULL FROM corpus_sentences WHERE owner_id=$1 AND corpus_id=$2 AND sentence_ordinal=0`,
		f.owner, corpusID).Scan(&citations, &citationsNull))
	assert.Equal(t, []string{"1.1"}, citations)
	assert.False(t, citationsNull)
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT citations, citations IS NULL FROM corpus_sentences WHERE owner_id=$1 AND corpus_id=$2 AND sentence_ordinal=1`,
		f.owner, corpusID).Scan(&citations, &citationsNull))
	assert.Empty(t, citations, "an absent citation list is stored empty, never NULL")
	assert.False(t, citationsNull)

	var storedLemmas int
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT count(*) FROM shared_lemmas WHERE content_hash=$1`, fx.ContentHash).Scan(&storedLemmas))
	assert.Equal(t, 2, storedLemmas)

	var surface string
	var nativeTag *string
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT surface, native_tag FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2 AND token_ordinal=1`,
		f.owner, corpusID).Scan(&surface, &nativeTag))
	assert.Equal(t, "Haus", surface)
	assert.Nil(t, nativeTag, "a token without a Native tag stores NULL")
	var headNode, plainHeadNode *string
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT head_unprinted_node FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2 AND token_ordinal=5`,
		f.owner, corpusID).Scan(&headNode))
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT head_unprinted_node FROM corpus_tokens WHERE owner_id=$1 AND corpus_id=$2 AND token_ordinal=1`,
		f.owner, corpusID).Scan(&plainHeadNode))
	require.NotNil(t, headNode)
	assert.Equal(t, "n1", *headNode, "a token headed by an unprinted node stores its source id")
	assert.Nil(t, plainHeadNode, "a token headed by a printed token stores NULL")

	var writtenForm string
	var firstWord, lastWord int64
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT written_form, first_word_ordinal, last_word_ordinal FROM corpus_multiword_tokens WHERE owner_id=$1 AND corpus_id=$2`,
		f.owner, corpusID).Scan(&writtenForm, &firstWord, &lastWord))
	assert.Equal(t, []any{"zum", int64(3), int64(3)}, []any{writtenForm, firstWord, lastWord})

	var entityType string
	var entityFirst, entityLast int64
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT type, first_word_ordinal, last_word_ordinal FROM corpus_named_entities WHERE owner_id=$1 AND corpus_id=$2`,
		f.owner, corpusID).Scan(&entityType, &entityFirst, &entityLast))
	assert.Equal(t, []any{"place", int64(1), int64(1)}, []any{entityType, entityFirst, entityLast})

	var analyzedTokens float64
	require.NoError(t, f.store.Pool().QueryRow(ctx,
		`SELECT reltuples FROM pg_class WHERE oid='corpus_tokens'::regclass`).Scan(&analyzedTokens))
	assert.InDelta(t, 6, analyzedTokens, 0, "the write refreshes corpus_tokens planner statistics")
}

// TestCorpusWritesPersistUnprintedNodes writes a native-AGDT sentence's
// unprinted nodes, including one whose head is another node.
func TestCorpusWritesPersistUnprintedNodes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCorpusWriteFixture(t, ctx)
	tx, err := f.store.Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	require.NoError(t, f.store.InsertCorpusArtifactTx(ctx, tx, f.artifact))
	corpusID, err := f.store.InsertCompletedCorpusTx(ctx, tx, CompletedCorpus{
		OwnerID: f.owner, SourceMaterialID: f.source.ID, ArtifactHash: f.artifact.ContentHash, AnalysisRunID: f.runID,
		TextProfile: domain.TextProfile{SentenceCount: 1},
	})
	require.NoError(t, err)
	sentences := append([]analyzer.Sentence{}, f.sentences...)
	sentences[0].UnprintedNodes = []analyzer.UnprintedSyntaxNode{
		{SourceID: "n1", Dependency: "PRED"},
		{SourceID: "n2", Dependency: "OBJ", HeadUnprintedNode: "n1"},
	}
	target := CorpusWriteTarget{OwnerID: f.owner, AnalysisRunID: f.runID, CorpusID: corpusID, Language: "de"}
	require.NoError(t, f.store.InsertCorpusSentencesTx(ctx, tx, target, sentences))
	require.NoError(t, f.store.InsertCorpusUnprintedNodesTx(ctx, tx, target, sentences))
	require.NoError(t, tx.Commit(ctx))

	rows, err := f.store.Pool().Query(ctx,
		`SELECT source_id, dependency, head_unprinted_node FROM corpus_unprinted_syntax_nodes WHERE owner_id=$1 AND corpus_id=$2 ORDER BY source_id`,
		f.owner, corpusID)
	require.NoError(t, err)
	defer rows.Close()
	var got []string
	for rows.Next() {
		var sourceID, dependency string
		var head *string
		require.NoError(t, rows.Scan(&sourceID, &dependency, &head))
		if head != nil {
			got = append(got, sourceID+">"+*head)
			continue
		}
		got = append(got, sourceID+">")
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"n1>", "n2>n1"}, got)
}

// TestCorpusWritesRejectOverflowingOffsets checks an offset that cannot fit the
// stored bigint column fails the write instead of truncating.
func TestCorpusWritesRejectOverflowingOffsets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCorpusWriteFixture(t, ctx)
	tx, err := f.store.Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer rollbackIntegrationTx(t, ctx, tx)
	target := CorpusWriteTarget{OwnerID: f.owner, AnalysisRunID: f.runID, CorpusID: uuid.NewString(), Language: "de"}
	tooLarge := analyzer.SourceLocation{StartOffset: math.MaxUint64, EndOffset: math.MaxUint64}
	sentence := analyzer.Sentence{Text: "x", Location: tooLarge}
	require.ErrorContains(t, f.store.InsertCorpusSentencesTx(ctx, tx, target, []analyzer.Sentence{sentence}), "start offset overflows bigint")
	require.ErrorContains(t, f.store.InsertCorpusTokensTx(ctx, tx, target, []analyzer.Sentence{{
		Location: analyzer.SourceLocation{}, Tokens: []analyzer.Token{{Dependency: "dep", Location: tooLarge}},
	}}), "start offset overflows bigint")
	require.ErrorContains(t, f.store.InsertCorpusMultiwordTokensTx(ctx, tx, target, []analyzer.Sentence{{
		Location: analyzer.SourceLocation{}, MultiwordTokens: []analyzer.MultiwordToken{{WrittenForm: "zum", Location: tooLarge}},
	}}), "start offset overflows bigint")
	endOnly := analyzer.SourceLocation{EndOffset: math.MaxUint64}
	require.ErrorContains(t, f.store.InsertCorpusSentencesTx(ctx, tx, target, []analyzer.Sentence{{Text: "x", Location: endOnly}}), "end offset overflows bigint")
	require.ErrorContains(t, f.store.InsertCorpusTokensTx(ctx, tx, target, []analyzer.Sentence{{
		Location: analyzer.SourceLocation{}, Tokens: []analyzer.Token{{Dependency: "dep", Location: endOnly}},
	}}), "end offset overflows bigint")
	require.ErrorContains(t, f.store.InsertCorpusMultiwordTokensTx(ctx, tx, target, []analyzer.Sentence{{
		Location: analyzer.SourceLocation{}, MultiwordTokens: []analyzer.MultiwordToken{{WrittenForm: "zum", Location: endOnly}},
	}}), "end offset overflows bigint")
}

// TestCorpusWritesReportACancelledContext checks every method surfaces the
// caller's cancellation instead of a partial write.
func TestCorpusWritesReportACancelledContext(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newCorpusWriteFixture(t, ctx)
	tx, err := f.store.Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, tx)
	defer rollbackIntegrationTx(t, ctx, tx)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	target := CorpusWriteTarget{OwnerID: f.owner, AnalysisRunID: f.runID, CorpusID: uuid.NewString(), Language: "de"}
	require.Error(t, f.store.InsertCorpusArtifactTx(cancelled, tx, f.artifact))
	require.Error(t, f.store.UpsertSharedLemmasTx(cancelled, tx, []domain.SharedLemma{{ContentHash: f.artifact.ContentHash}}))
	require.Error(t, func() error {
		_, err := f.store.InsertCompletedCorpusTx(cancelled, tx, CompletedCorpus{OwnerID: f.owner, AnalysisRunID: f.runID})
		return err
	}())
	require.Error(t, f.store.InsertCorpusSentencesTx(cancelled, tx, target, f.sentences))
	require.Error(t, f.store.InsertCorpusUnprintedNodesTx(cancelled, tx, target, f.sentences))
	require.Error(t, f.store.InsertCorpusTokensTx(cancelled, tx, target, f.sentences))
	require.Error(t, f.store.InsertCorpusMultiwordTokensTx(cancelled, tx, target, f.sentences))
	require.Error(t, f.store.InsertCorpusNamedEntitiesTx(cancelled, tx, target, f.sentences))
	require.Error(t, f.store.RefreshCorpusStatisticsTx(cancelled, tx))
}
