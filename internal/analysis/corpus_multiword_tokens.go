package analysis

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
)

// validateMultiwordTokens checks one sentence's Multiword tokens. Each needs a
// written form and a word range inside the sentence, and no two may share a
// word.
func validateMultiwordTokens(sentenceOrdinal, tokenTotal int, multiwords []analyzer.MultiwordToken) error {
	next := uint32(0)
	ordered := make([]analyzer.MultiwordToken, len(multiwords))
	copy(ordered, multiwords)
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0 && ordered[j].FirstWord < ordered[j-1].FirstWord; j-- {
			ordered[j], ordered[j-1] = ordered[j-1], ordered[j]
		}
	}
	for index, multiword := range ordered {
		switch {
		case strings.TrimSpace(multiword.WrittenForm) == "":
			return fmt.Errorf("persist multiword token in sentence %d: written form is required", sentenceOrdinal)
		case multiword.FirstWord > multiword.LastWord:
			return fmt.Errorf("persist multiword token %q in sentence %d: first word %d follows last word %d", multiword.WrittenForm, sentenceOrdinal, multiword.FirstWord, multiword.LastWord)
		case int64(multiword.LastWord) >= int64(tokenTotal):
			return fmt.Errorf("persist multiword token %q in sentence %d: last word %d is out of range", multiword.WrittenForm, sentenceOrdinal, multiword.LastWord)
		case index > 0 && multiword.FirstWord < next:
			return fmt.Errorf("persist multiword token %q in sentence %d: words overlap another multiword token", multiword.WrittenForm, sentenceOrdinal)
		}
		next = multiword.LastWord + 1
	}
	return nil
}

// insertCorpusMultiwordTokens writes every sentence's Multiword tokens in
// batches. It writes nothing for a run without any.
func insertCorpusMultiwordTokens(ctx context.Context, tx pgx.Tx, ownerID, runID, corpusID string, sentences []analyzer.Sentence) error {
	var batch multiwordTokenBatch
	for sentenceOrdinal, sentence := range sentences {
		if err := validateMultiwordTokens(sentenceOrdinal, len(sentence.Tokens), sentence.MultiwordTokens); err != nil {
			return err
		}
		for _, multiword := range sentence.MultiwordTokens {
			if err := batch.add(ownerID, runID, corpusID, sentenceOrdinal, multiword); err != nil {
				return err
			}
			if batch.rows == multiwordTokenInsertBatchSize {
				if err := batch.flush(ctx, tx); err != nil {
					return err
				}
			}
		}
	}
	return batch.flush(ctx, tx)
}

// multiwordTokenBatch accumulates one batched Multiword token INSERT.
type multiwordTokenBatch struct {
	query strings.Builder
	args  []any
	rows  int
}

// add appends one Multiword token's row.
func (b *multiwordTokenBatch) add(ownerID, runID, corpusID string, sentenceOrdinal int, multiword analyzer.MultiwordToken) error {
	startOffset, err := checked.Int64FromUint64(multiword.Location.StartOffset)
	if err != nil {
		return fmt.Errorf("persist multiword token %q in sentence %d: start offset overflows bigint: %w", multiword.WrittenForm, sentenceOrdinal, err)
	}
	endOffset, err := checked.Int64FromUint64(multiword.Location.EndOffset)
	if err != nil {
		return fmt.Errorf("persist multiword token %q in sentence %d: end offset overflows bigint: %w", multiword.WrittenForm, sentenceOrdinal, err)
	}
	if b.rows > 0 {
		b.query.WriteString(",")
	}
	arg := len(b.args) + 1
	fmt.Fprintf(&b.query, "($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)", arg, arg+1, arg+2, arg+3, arg+4, arg+5, arg+6, arg+7, arg+8)
	b.args = append(b.args, ownerID, runID, corpusID, int64(sentenceOrdinal), int64(multiword.FirstWord), int64(multiword.LastWord), multiword.WrittenForm, startOffset, endOffset)
	b.rows++
	return nil
}

// flush writes the accumulated rows, if any, and clears the batch.
func (b *multiwordTokenBatch) flush(ctx context.Context, tx pgx.Tx) error {
	if b.rows == 0 {
		return nil
	}
	statement := `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset) VALUES ` + b.query.String()
	if _, err := tx.Exec(ctx, statement, b.args...); err != nil {
		return err
	}
	b.query.Reset()
	b.args = b.args[:0]
	b.rows = 0
	return nil
}
