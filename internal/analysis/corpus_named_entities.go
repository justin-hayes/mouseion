package analysis

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/justin-hayes/mouseion/internal/analyzer"
)

// namedEntityTypes are the four types an analysis maps a model's Named-entity
// labels onto (ADR 0148).
var namedEntityTypes = map[string]bool{
	analyzer.NamedEntityPerson:       true,
	analyzer.NamedEntityPlace:        true,
	analyzer.NamedEntityOrganisation: true,
	analyzer.NamedEntityOther:        true,
}

// validateNamedEntities checks one sentence's Named entities. Each needs a
// known type and an inclusive word range inside the sentence.
func validateNamedEntities(sentenceOrdinal, tokenTotal int, entities []analyzer.NamedEntity) error {
	for _, entity := range entities {
		switch {
		case !namedEntityTypes[entity.Type]:
			return fmt.Errorf("persist named entity in sentence %d: type %q is not one of person, place, organisation, other", sentenceOrdinal, entity.Type)
		case entity.FirstWord > entity.LastWord:
			return fmt.Errorf("persist named entity %q in sentence %d: first word %d follows last word %d", entity.Type, sentenceOrdinal, entity.FirstWord, entity.LastWord)
		case int64(entity.LastWord) >= int64(tokenTotal):
			return fmt.Errorf("persist named entity %q in sentence %d: last word %d is out of range", entity.Type, sentenceOrdinal, entity.LastWord)
		}
	}
	return nil
}

// insertCorpusNamedEntities writes every sentence's Named entities in batches.
// It writes nothing for a run without any.
func insertCorpusNamedEntities(ctx context.Context, tx pgx.Tx, ownerID, runID, corpusID string, sentences []analyzer.Sentence) error {
	var batch namedEntityBatch
	for sentenceOrdinal, sentence := range sentences {
		if err := validateNamedEntities(sentenceOrdinal, len(sentence.Tokens), sentence.Entities); err != nil {
			return err
		}
		for _, entity := range sentence.Entities {
			batch.add(ownerID, runID, corpusID, sentenceOrdinal, entity)
			if batch.rows == namedEntityInsertBatchSize {
				if err := batch.flush(ctx, tx); err != nil {
					return err
				}
			}
		}
	}
	return batch.flush(ctx, tx)
}

// namedEntityBatch accumulates one batched Named-entity INSERT.
type namedEntityBatch struct {
	query strings.Builder
	args  []any
	rows  int
}

// add appends one Named entity's row.
func (b *namedEntityBatch) add(ownerID, runID, corpusID string, sentenceOrdinal int, entity analyzer.NamedEntity) {
	if b.rows > 0 {
		b.query.WriteString(",")
	}
	arg := len(b.args) + 1
	fmt.Fprintf(&b.query, "($%d,$%d,$%d,$%d,$%d,$%d,$%d)", arg, arg+1, arg+2, arg+3, arg+4, arg+5, arg+6)
	b.args = append(b.args, ownerID, runID, corpusID, int64(sentenceOrdinal), int64(entity.FirstWord), int64(entity.LastWord), entity.Type)
	b.rows++
}

// flush writes the accumulated rows, if any, and clears the batch.
func (b *namedEntityBatch) flush(ctx context.Context, tx pgx.Tx) error {
	if b.rows == 0 {
		return nil
	}
	statement := `INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type) VALUES ` + b.query.String()
	if _, err := tx.Exec(ctx, statement, b.args...); err != nil {
		return err
	}
	b.query.Reset()
	b.args = b.args[:0]
	b.rows = 0
	return nil
}
