package persistence

import (
	"context"
	"encoding/json"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
)

// ListCorpusSentences loads the requested persisted sentences in one query.
// The result is keyed by the sentence ordinal stored in selection references,
// so callers can join candidate evidence to its complete dependency context.
func (s *PostgresStore) ListCorpusSentences(ctx context.Context, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error) {
	return listCorpusSentences(ctx, s.dbtx(), owner, corpusID, ordinals)
}

func listCorpusSentences(ctx context.Context, q sqlcgen.DBTX, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error) {
	result := make(map[int64]analyzer.Sentence, len(ordinals))
	// Study materials migrated by ADR 0136 have no corpus; an empty ID is not a
	// valid uuid, so querying it would only make Postgres log an error.
	if len(ordinals) == 0 || corpusID == "" {
		return result, nil
	}
	rows, err := sqlcgen.New(q).ListCorpusSentences(ctx, sqlcgen.ListCorpusSentencesParams{
		Owner: owner, Corpus: corpusID, SentenceOrdinals: ordinals,
	})
	if err != nil {
		return nil, err
	}
	reported := make(map[string]bool)
	for _, row := range rows {
		sentence, err := corpusSentenceFromRow(result, row, reported)
		if err != nil {
			return nil, err
		}
		result[row.SentenceOrdinal] = sentence
	}
	if err := attachMultiwordTokens(ctx, q, owner, corpusID, ordinals, result); err != nil {
		return nil, err
	}
	if err := attachNamedEntities(ctx, q, owner, corpusID, ordinals, result); err != nil {
		return nil, err
	}
	return result, nil
}

// attachMultiwordTokens reads the Multiword tokens of the loaded sentences, so
// a target that is a word inside one anchors to its written form. A sentence
// from before Multiword tokens were stored has none.
func attachMultiwordTokens(ctx context.Context, q sqlcgen.DBTX, owner, corpusID string, ordinals []int64, result map[int64]analyzer.Sentence) error {
	rows, err := sqlcgen.New(q).ListCorpusMultiwordTokens(ctx, sqlcgen.ListCorpusMultiwordTokensParams{
		Owner: owner, Corpus: corpusID, SentenceOrdinals: ordinals,
	})
	if err != nil {
		return err
	}
	for _, row := range rows {
		sentence, ok := result[row.SentenceOrdinal]
		if !ok {
			continue
		}
		multiword, err := multiwordTokenFromRow(row)
		if err != nil {
			return err
		}
		sentence.MultiwordTokens = append(sentence.MultiwordTokens, multiword)
		result[row.SentenceOrdinal] = sentence
	}
	return nil
}

// attachNamedEntities reads the Named entities of the loaded sentences, so
// representative sentence selection can reject a target inside one. A sentence
// from before entities were stored has none.
func attachNamedEntities(ctx context.Context, q sqlcgen.DBTX, owner, corpusID string, ordinals []int64, result map[int64]analyzer.Sentence) error {
	rows, err := sqlcgen.New(q).ListCorpusNamedEntities(ctx, sqlcgen.ListCorpusNamedEntitiesParams{
		Owner: owner, Corpus: corpusID, SentenceOrdinals: ordinals,
	})
	if err != nil {
		return err
	}
	for _, row := range rows {
		sentence, ok := result[row.SentenceOrdinal]
		if !ok {
			continue
		}
		entity, err := namedEntityFromRow(row)
		if err != nil {
			return err
		}
		sentence.Entities = append(sentence.Entities, entity)
		result[row.SentenceOrdinal] = sentence
	}
	return nil
}

func namedEntityFromRow(row sqlcgen.ListCorpusNamedEntitiesRow) (analyzer.NamedEntity, error) {
	first, err := checked.Uint32FromInt64(row.FirstWordOrdinal)
	if err != nil {
		return analyzer.NamedEntity{}, fmt.Errorf("decode first word ordinal for sentence %d named entity: %w", row.SentenceOrdinal, err)
	}
	last, err := checked.Uint32FromInt64(row.LastWordOrdinal)
	if err != nil {
		return analyzer.NamedEntity{}, fmt.Errorf("decode last word ordinal for sentence %d named entity: %w", row.SentenceOrdinal, err)
	}
	return analyzer.NamedEntity{FirstWord: first, LastWord: last, Type: row.Type}, nil
}

func multiwordTokenFromRow(row sqlcgen.ListCorpusMultiwordTokensRow) (analyzer.MultiwordToken, error) {
	first, err := checked.Uint32FromInt64(row.FirstWordOrdinal)
	if err != nil {
		return analyzer.MultiwordToken{}, fmt.Errorf("decode first word ordinal for sentence %d: %w", row.SentenceOrdinal, err)
	}
	last, err := checked.Uint32FromInt64(row.LastWordOrdinal)
	if err != nil {
		return analyzer.MultiwordToken{}, fmt.Errorf("decode last word ordinal for sentence %d: %w", row.SentenceOrdinal, err)
	}
	start, err := checked.Uint64FromInt64(row.StartOffset)
	if err != nil {
		return analyzer.MultiwordToken{}, fmt.Errorf("decode start offset for sentence %d multiword token: %w", row.SentenceOrdinal, err)
	}
	end, err := checked.Uint64FromInt64(row.EndOffset)
	if err != nil {
		return analyzer.MultiwordToken{}, fmt.Errorf("decode end offset for sentence %d multiword token: %w", row.SentenceOrdinal, err)
	}
	return analyzer.MultiwordToken{FirstWord: first, LastWord: last, WrittenForm: row.WrittenForm, Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end}}, nil
}

// corpusSentenceFromRow folds one sentence/token row into the accumulating
// result, keeping the sentence's own start offset and each token's location.
func corpusSentenceFromRow(result map[int64]analyzer.Sentence, row sqlcgen.ListCorpusSentencesRow, reported map[string]bool) (analyzer.Sentence, error) {
	sentence, ok := result[row.SentenceOrdinal]
	if !ok {
		sentenceStartOffset, err := checked.Uint64FromInt64(row.StartOffset)
		if err != nil {
			return analyzer.Sentence{}, fmt.Errorf("decode sentence start offset for sentence %d: %w", row.SentenceOrdinal, err)
		}
		sentence = analyzer.Sentence{Text: row.SentenceText, Tokens: make([]analyzer.Token, 0), Location: analyzer.SourceLocation{StartOffset: sentenceStartOffset}, Citations: append([]string(nil), row.Citations...)}
	}
	if row.TokenOrdinal < 0 {
		return sentence, nil
	}
	token, err := corpusTokenFromRow(row, reported)
	if err != nil {
		return analyzer.Sentence{}, err
	}
	sentence.Tokens = append(sentence.Tokens, token)
	return sentence, nil
}

// corpusTokenFromRow decodes one persisted token, including the document
// absolute offsets the card-export anchor uses.
func corpusTokenFromRow(row sqlcgen.ListCorpusSentencesRow, reported map[string]bool) (analyzer.Token, error) {
	head, err := checked.Uint32FromInt64(row.Head)
	if err != nil {
		return analyzer.Token{}, fmt.Errorf("decode head ordinal for sentence %d token %d: %w", row.SentenceOrdinal, row.TokenOrdinal, err)
	}
	startOffset, err := checked.Uint64FromInt64(row.TokenStartOffset)
	if err != nil {
		return analyzer.Token{}, fmt.Errorf("decode start offset for sentence %d token %d: %w", row.SentenceOrdinal, row.TokenOrdinal, err)
	}
	endOffset, err := checked.Uint64FromInt64(row.TokenEndOffset)
	if err != nil {
		return analyzer.Token{}, fmt.Errorf("decode end offset for sentence %d token %d: %w", row.SentenceOrdinal, row.TokenOrdinal, err)
	}
	morphology := make(map[string]string)
	if err := json.Unmarshal(row.Morphology, &morphology); err != nil {
		return analyzer.Token{}, fmt.Errorf("decode morphology for sentence %d token %d: %w", row.SentenceOrdinal, row.TokenOrdinal, err)
	}
	return analyzer.Token{
		Surface: row.Surface, RawLemma: row.RawLemma, CanonicalLemma: row.CanonicalLemma,
		UPOS: parseStoredUPOS(row.Upos, "corpus-sentences", reported), Dependency: row.Dependency, Head: head, Morphology: morphology,
		Location: analyzer.SourceLocation{StartOffset: startOffset, EndOffset: endOffset},
	}, nil
}
