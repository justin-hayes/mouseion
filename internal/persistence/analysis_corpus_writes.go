package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// CorpusWriteTarget names the analysis run and corpus a normalized corpus is
// written into, and its language. Every bulk row carries all four.
type CorpusWriteTarget struct {
	OwnerID       string
	AnalysisRunID string
	CorpusID      string
	Language      string
}

// CompletedCorpus is the completed corpus row one analysis run writes: its
// identity, its statistics and the size of the normalized stream.
type CompletedCorpus struct {
	OwnerID              string
	SourceMaterialID     string
	ArtifactHash         string
	AnalysisRunID        string
	AnalyzableTokenCount int64
	DistinctLemmaCount   int64
	TextProfile          domain.TextProfile
}

// InsertCorpusArtifactTx records the normalized artifact identity, ignoring an
// artifact that already has the same content hash.
func (s *PostgresStore) InsertCorpusArtifactTx(ctx context.Context, tx pgx.Tx, artifact domain.NormalizedArtifact) error {
	if err := sqlcgen.New(tx).PutNormalizedCorpusArtifact(ctx, sqlcgen.PutNormalizedCorpusArtifactParams{
		ContentHash: artifact.ContentHash, Language: artifact.Language, SchemaVersion: artifact.SchemaVersion,
		NormalizationProfile: artifact.NormalizationProfile, NormalizationVersion: artifact.NormalizationVersion,
		AnalyzerName: artifact.AnalyzerName, AnalyzerVersion: artifact.AnalyzerVersion,
	}); err != nil {
		return fmt.Errorf("persist normalized corpus artifact: %w", err)
	}
	return nil
}

// UpsertSharedLemmasTx writes the analyzed shared lemmas, replacing the
// frequency of one that is already stored. An upsert cannot use COPY, so the
// rows travel as parallel arrays zipped by unnest in one statement.
func (s *PostgresStore) UpsertSharedLemmasTx(ctx context.Context, tx pgx.Tx, lemmas []domain.SharedLemma) error {
	if len(lemmas) == 0 {
		return nil
	}
	params := sqlcgen.UpsertAnalysisSharedLemmasParams{
		ContentHashes:   make([]string, len(lemmas)),
		Languages:       make([]string, len(lemmas)),
		CanonicalLemmas: make([]string, len(lemmas)),
		Uposes:          make([]string, len(lemmas)),
		Morphologies:    make([][]byte, len(lemmas)),
		Frequencies:     make([]int64, len(lemmas)),
	}
	for i, lemma := range lemmas {
		morphology := lemma.Morphology
		if len(morphology) == 0 {
			morphology = []byte("{}")
		}
		params.ContentHashes[i] = lemma.ContentHash
		params.Languages[i] = lemma.Language
		params.CanonicalLemmas[i] = lemma.CanonicalLemma
		params.Uposes[i] = lemma.UPOS
		params.Morphologies[i] = morphology
		params.Frequencies[i] = lemma.Frequency
	}
	if err := sqlcgen.New(tx).UpsertAnalysisSharedLemmas(ctx, params); err != nil {
		return fmt.Errorf("persist shared lemmas: %w", err)
	}
	return nil
}

// InsertCompletedCorpusTx inserts the completed corpus row, or loads the
// existing one when this run already persisted it, and returns its id.
func (s *PostgresStore) InsertCompletedCorpusTx(ctx context.Context, tx pgx.Tx, corpus CompletedCorpus) (string, error) {
	q := sqlcgen.New(tx)
	corpusID, err := q.InsertAnalysisCompletedCorpus(ctx, sqlcgen.InsertAnalysisCompletedCorpusParams{
		OwnerID: corpus.OwnerID, SourceMaterialID: corpus.SourceMaterialID, ArtifactHash: corpus.ArtifactHash,
		AnalysisRunID: corpus.AnalysisRunID, AnalyzableTokenCount: corpus.AnalyzableTokenCount,
		DistinctLemmaCount: corpus.DistinctLemmaCount, SentenceCount: corpus.TextProfile.SentenceCount,
		NormalizedTokenCount: corpus.TextProfile.NormalizedTokenCount, EmptySentenceCount: corpus.TextProfile.EmptySentenceCount,
		MedianSentenceTokenCount: corpus.TextProfile.MedianSentenceTokenCount, P90SentenceTokenCount: corpus.TextProfile.P90SentenceTokenCount,
		LongSentenceCount: corpus.TextProfile.LongSentenceCount,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		corpusID, err = q.GetAnalysisCorpusIDByRun(ctx, sqlcgen.GetAnalysisCorpusIDByRunParams{
			OwnerID: corpus.OwnerID, AnalysisRunID: corpus.AnalysisRunID,
		})
	}
	if err != nil {
		return "", fmt.Errorf("persist completed corpus: %w", err)
	}
	return corpusID, nil
}

// InsertCorpusSentencesTx writes the normalized sentences. COPY streams the rows
// so no bind-parameter limit applies.
func (s *PostgresStore) InsertCorpusSentencesTx(ctx context.Context, tx pgx.Tx, target CorpusWriteTarget, sentences []analyzer.Sentence) error {
	if len(sentences) == 0 {
		return nil
	}
	rows := make([]sqlcgen.InsertAnalysisCorpusSentencesParams, len(sentences))
	for i, sentence := range sentences {
		startOffset, err := checked.Int64FromUint64(sentence.Location.StartOffset)
		if err != nil {
			return fmt.Errorf("persist normalized corpus sentence %d: start offset overflows bigint: %w", i, err)
		}
		endOffset, err := checked.Int64FromUint64(sentence.Location.EndOffset)
		if err != nil {
			return fmt.Errorf("persist normalized corpus sentence %d: end offset overflows bigint: %w", i, err)
		}
		citations := sentence.Citations
		if citations == nil {
			citations = []string{}
		}
		rows[i] = sqlcgen.InsertAnalysisCorpusSentencesParams{
			OwnerID: target.OwnerID, AnalysisRunID: target.AnalysisRunID, CorpusID: target.CorpusID,
			UnitID: sentence.Location.SourceDocumentID, SentenceOrdinal: int64(i), SentenceText: sentence.Text,
			StartOffset: startOffset, EndOffset: endOffset, Citations: citations,
		}
	}
	if _, err := sqlcgen.New(tx).InsertAnalysisCorpusSentences(ctx, rows); err != nil {
		return fmt.Errorf("persist normalized corpus sentences: %w", err)
	}
	return nil
}

// InsertCorpusUnprintedNodesTx writes every sentence's unprinted syntax nodes.
func (s *PostgresStore) InsertCorpusUnprintedNodesTx(ctx context.Context, tx pgx.Tx, target CorpusWriteTarget, sentences []analyzer.Sentence) error {
	var rows []sqlcgen.InsertAnalysisCorpusUnprintedSyntaxNodesParams
	for sentenceOrdinal, sentence := range sentences {
		for _, node := range sentence.UnprintedNodes {
			var headToken pgtype.Int8
			if node.HeadTokenOrdinal != nil {
				headToken = pgtype.Int8{Int64: int64(*node.HeadTokenOrdinal), Valid: true}
			}
			var headNode pgtype.Text
			if node.HeadUnprintedNode != "" {
				headNode = pgtype.Text{String: node.HeadUnprintedNode, Valid: true}
			}
			rows = append(rows, sqlcgen.InsertAnalysisCorpusUnprintedSyntaxNodesParams{
				OwnerID: target.OwnerID, AnalysisRunID: target.AnalysisRunID, CorpusID: target.CorpusID,
				SentenceOrdinal: int64(sentenceOrdinal), SourceID: node.SourceID, Dependency: node.Dependency,
				HeadTokenOrdinal: headToken, HeadUnprintedNode: headNode,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	if _, err := sqlcgen.New(tx).InsertAnalysisCorpusUnprintedSyntaxNodes(ctx, rows); err != nil {
		return fmt.Errorf("persist unprinted syntax nodes: %w", err)
	}
	return nil
}

// InsertCorpusTokensTx writes every sentence's analyzed tokens. COPY streams the
// rows so the old twenty-placeholder INSERT and its argument list are gone.
func (s *PostgresStore) InsertCorpusTokensTx(ctx context.Context, tx pgx.Tx, target CorpusWriteTarget, sentences []analyzer.Sentence) error {
	var rows []sqlcgen.InsertAnalysisCorpusTokensParams
	for sentenceOrdinal, sentence := range sentences {
		for tokenOrdinal, token := range sentence.Tokens {
			row, err := corpusTokenRow(target, sentenceOrdinal, tokenOrdinal, token)
			if err != nil {
				return err
			}
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	if _, err := sqlcgen.New(tx).InsertAnalysisCorpusTokens(ctx, rows); err != nil {
		return fmt.Errorf("persist normalized corpus tokens: %w", err)
	}
	return nil
}

// corpusTokenRow converts one analyzed token into its stored row: its identity
// and morphology, and its checked offsets.
func corpusTokenRow(target CorpusWriteTarget, sentenceOrdinal, tokenOrdinal int, token analyzer.Token) (sqlcgen.InsertAnalysisCorpusTokensParams, error) {
	morphology := token.Morphology
	if morphology == nil {
		morphology = map[string]string{}
	}
	morphologyJSON, err := json.Marshal(morphology)
	if err != nil {
		return sqlcgen.InsertAnalysisCorpusTokensParams{}, err
	}
	startOffset, err := checked.Int64FromUint64(token.Location.StartOffset)
	if err != nil {
		return sqlcgen.InsertAnalysisCorpusTokensParams{}, fmt.Errorf("persist normalized corpus token %d in sentence %d: start offset overflows bigint: %w", tokenOrdinal, sentenceOrdinal, err)
	}
	endOffset, err := checked.Int64FromUint64(token.Location.EndOffset)
	if err != nil {
		return sqlcgen.InsertAnalysisCorpusTokensParams{}, fmt.Errorf("persist normalized corpus token %d in sentence %d: end offset overflows bigint: %w", tokenOrdinal, sentenceOrdinal, err)
	}
	// A token headed by a printed token or the root stores NULL, not ''.
	var headUnprintedNode pgtype.Text
	if token.HeadUnprintedNode != "" {
		headUnprintedNode = pgtype.Text{String: token.HeadUnprintedNode, Valid: true}
	}
	var nativeTag pgtype.Text
	if token.NativeTag != "" {
		nativeTag = pgtype.Text{String: token.NativeTag, Valid: true}
	}
	return sqlcgen.InsertAnalysisCorpusTokensParams{
		OwnerID: target.OwnerID, Language: target.Language, AnalysisRunID: target.AnalysisRunID, CorpusID: target.CorpusID,
		SentenceOrdinal: int64(sentenceOrdinal), TokenOrdinal: int64(tokenOrdinal), Surface: token.Surface,
		RawLemma: token.RawLemma, CanonicalLemma: token.CanonicalLemma, Upos: token.UPOS, Dependency: token.Dependency,
		Head: int64(token.Head), Morphology: morphologyJSON, StartOffset: startOffset, EndOffset: endOffset,
		LexicalDiscriminator: token.LexicalDiscriminator, Headword: token.Headword, SearchKey: token.SearchKey,
		NativeTag: nativeTag, HeadUnprintedNode: headUnprintedNode,
	}, nil
}

// InsertCorpusMultiwordTokensTx writes every sentence's Multiword tokens.
func (s *PostgresStore) InsertCorpusMultiwordTokensTx(ctx context.Context, tx pgx.Tx, target CorpusWriteTarget, sentences []analyzer.Sentence) error {
	var rows []sqlcgen.InsertAnalysisCorpusMultiwordTokensParams
	for sentenceOrdinal, sentence := range sentences {
		for _, multiword := range sentence.MultiwordTokens {
			startOffset, err := checked.Int64FromUint64(multiword.Location.StartOffset)
			if err != nil {
				return fmt.Errorf("persist multiword token %q in sentence %d: start offset overflows bigint: %w", multiword.WrittenForm, sentenceOrdinal, err)
			}
			endOffset, err := checked.Int64FromUint64(multiword.Location.EndOffset)
			if err != nil {
				return fmt.Errorf("persist multiword token %q in sentence %d: end offset overflows bigint: %w", multiword.WrittenForm, sentenceOrdinal, err)
			}
			rows = append(rows, sqlcgen.InsertAnalysisCorpusMultiwordTokensParams{
				OwnerID: target.OwnerID, AnalysisRunID: target.AnalysisRunID, CorpusID: target.CorpusID,
				SentenceOrdinal: int64(sentenceOrdinal), FirstWordOrdinal: int64(multiword.FirstWord),
				LastWordOrdinal: int64(multiword.LastWord), WrittenForm: multiword.WrittenForm,
				StartOffset: startOffset, EndOffset: endOffset,
			})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	if _, err := sqlcgen.New(tx).InsertAnalysisCorpusMultiwordTokens(ctx, rows); err != nil {
		return fmt.Errorf("persist corpus Multiword tokens: %w", err)
	}
	return nil
}

// InsertCorpusNamedEntitiesTx writes every sentence's Named entities. A small
// row set measured faster as parallel arrays zipped by unnest than as COPY.
func (s *PostgresStore) InsertCorpusNamedEntitiesTx(ctx context.Context, tx pgx.Tx, target CorpusWriteTarget, sentences []analyzer.Sentence) error {
	var count int
	for _, sentence := range sentences {
		count += len(sentence.Entities)
	}
	if count == 0 {
		return nil
	}
	params := sqlcgen.InsertAnalysisCorpusNamedEntitiesUnnestParams{
		OwnerIds:          make([]string, 0, count),
		AnalysisRunIds:    make([]string, 0, count),
		CorpusIds:         make([]string, 0, count),
		SentenceOrdinals:  make([]int64, 0, count),
		FirstWordOrdinals: make([]int64, 0, count),
		LastWordOrdinals:  make([]int64, 0, count),
		Types:             make([]string, 0, count),
	}
	for sentenceOrdinal, sentence := range sentences {
		for _, entity := range sentence.Entities {
			params.OwnerIds = append(params.OwnerIds, target.OwnerID)
			params.AnalysisRunIds = append(params.AnalysisRunIds, target.AnalysisRunID)
			params.CorpusIds = append(params.CorpusIds, target.CorpusID)
			params.SentenceOrdinals = append(params.SentenceOrdinals, int64(sentenceOrdinal))
			params.FirstWordOrdinals = append(params.FirstWordOrdinals, int64(entity.FirstWord))
			params.LastWordOrdinals = append(params.LastWordOrdinals, int64(entity.LastWord))
			params.Types = append(params.Types, entity.Type)
		}
	}
	if err := sqlcgen.New(tx).InsertAnalysisCorpusNamedEntitiesUnnest(ctx, params); err != nil {
		return fmt.Errorf("persist corpus Named entities: %w", err)
	}
	return nil
}

// RefreshCorpusStatisticsTx analyzes the corpus tables so queries over a corpus
// that was just written see its rows. ANALYZE is a utility statement sqlc cannot
// type, so it stays hand-written here. Until autoanalyze catches up, the planner
// estimates a new run (or a first-seen language) at about one row, and the
// Browse projection read during publication can then pick a plan that runs for
// tens of minutes instead of well under a second. ANALYZE samples the caller's
// uncommitted rows, so running it inside the writing transaction is enough.
func (s *PostgresStore) RefreshCorpusStatisticsTx(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `ANALYZE corpus_sentences, corpus_unprinted_syntax_nodes, corpus_tokens, corpus_multiword_tokens, corpus_named_entities`); err != nil {
		return fmt.Errorf("refresh corpus planner statistics: %w", err)
	}
	return nil
}
