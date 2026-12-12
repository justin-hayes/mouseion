package analysis

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// corpusWriteStore is the persistence one analysis run's normalized corpus is
// written through. Every method shares the caller's transaction, which analysis
// still begins, commits and rolls back; the SQL lives in persistence.
type corpusWriteStore interface {
	InsertCorpusArtifactTx(ctx context.Context, tx pgx.Tx, artifact domain.NormalizedArtifact) error
	UpsertSharedLemmasTx(ctx context.Context, tx pgx.Tx, lemmas []domain.SharedLemma) error
	InsertCompletedCorpusTx(ctx context.Context, tx pgx.Tx, corpus persistence.CompletedCorpus) (string, error)
	InsertCorpusSentencesTx(ctx context.Context, tx pgx.Tx, target persistence.CorpusWriteTarget, sentences []analyzer.Sentence) error
	InsertCorpusUnprintedNodesTx(ctx context.Context, tx pgx.Tx, target persistence.CorpusWriteTarget, sentences []analyzer.Sentence) error
	InsertCorpusTokensTx(ctx context.Context, tx pgx.Tx, target persistence.CorpusWriteTarget, sentences []analyzer.Sentence) error
	InsertCorpusMultiwordTokensTx(ctx context.Context, tx pgx.Tx, target persistence.CorpusWriteTarget, sentences []analyzer.Sentence) error
	InsertCorpusNamedEntitiesTx(ctx context.Context, tx pgx.Tx, target persistence.CorpusWriteTarget, sentences []analyzer.Sentence) error
	RefreshCorpusStatisticsTx(ctx context.Context, tx pgx.Tx) error
}

// persistNormalizedCorpus writes the normalized sentences and then the tokens
// they contain, in the caller's transaction, and refreshes their planner
// statistics.
func persistNormalizedCorpus(ctx context.Context, store corpusWriteStore, tx pgx.Tx, target persistence.CorpusWriteTarget, result analyzer.Result) error {
	if err := store.InsertCorpusSentencesTx(ctx, tx, target, result.Sentences); err != nil {
		return err
	}
	// Unprinted syntax nodes go first: a token whose head is one references it.
	if err := store.InsertCorpusUnprintedNodesTx(ctx, tx, target, result.Sentences); err != nil {
		return err
	}
	if err := validateCorpusTokens(result.Sentences); err != nil {
		return err
	}
	if err := store.InsertCorpusTokensTx(ctx, tx, target, result.Sentences); err != nil {
		return err
	}
	if err := validateCorpusMultiwordTokens(result.Sentences); err != nil {
		return err
	}
	if err := store.InsertCorpusMultiwordTokensTx(ctx, tx, target, result.Sentences); err != nil {
		return err
	}
	if err := validateCorpusNamedEntities(result.Sentences); err != nil {
		return err
	}
	if err := store.InsertCorpusNamedEntitiesTx(ctx, tx, target, result.Sentences); err != nil {
		return err
	}
	return store.RefreshCorpusStatisticsTx(ctx, tx)
}

// validateCorpusTokens rejects an analyzed token whose dependency or head cannot
// describe the sentence it belongs to, and each sentence's unprinted syntax
// nodes with it.
func validateCorpusTokens(sentences []analyzer.Sentence) error {
	for sentenceOrdinal, sentence := range sentences {
		nodes, err := validateUnprintedNodes(sentenceOrdinal, len(sentence.Tokens), sentence.UnprintedNodes)
		if err != nil {
			return err
		}
		for tokenOrdinal, token := range sentence.Tokens {
			if err := validateCorpusToken(sentenceOrdinal, tokenOrdinal, len(sentence.Tokens), token, nodes); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCorpusToken rejects an analyzed token whose dependency or head cannot
// describe the sentence it belongs to. nodes holds the source ids of the
// sentence's unprinted syntax nodes.
func validateCorpusToken(sentenceOrdinal, tokenOrdinal, tokenTotal int, token analyzer.Token, nodes map[string]struct{}) error {
	if token.Dependency == "" {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: dependency is required", tokenOrdinal, sentenceOrdinal)
	}
	if int64(token.Head) >= int64(tokenTotal) {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: head ordinal %d is out of range", tokenOrdinal, sentenceOrdinal, token.Head)
	}
	if token.Dependency == "root" && int64(token.Head) != int64(tokenOrdinal) {
		return fmt.Errorf("persist normalized corpus token %d in sentence %d: root must be self-headed", tokenOrdinal, sentenceOrdinal)
	}
	if token.HeadUnprintedNode != "" {
		if int64(token.Head) != int64(tokenOrdinal) {
			return fmt.Errorf("persist normalized corpus token %d in sentence %d: a token headed by an unprinted node must be self-headed", tokenOrdinal, sentenceOrdinal)
		}
		if _, ok := nodes[token.HeadUnprintedNode]; !ok {
			return fmt.Errorf("persist normalized corpus token %d in sentence %d: head names no unprinted node", tokenOrdinal, sentenceOrdinal)
		}
	}
	return nil
}

// validateUnprintedNodes checks one sentence's unprinted syntax nodes and
// returns their source ids. A node needs a source id and a relation, at most one
// head, a printed head inside the sentence and an unprinted head that is one of
// the sentence's nodes.
func validateUnprintedNodes(sentenceOrdinal, tokenTotal int, nodes []analyzer.UnprintedSyntaxNode) (map[string]struct{}, error) {
	ids := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		if node.SourceID == "" {
			return nil, fmt.Errorf("persist unprinted syntax node in sentence %d: source id is required", sentenceOrdinal)
		}
		if _, duplicate := ids[node.SourceID]; duplicate {
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: duplicate source id", node.SourceID, sentenceOrdinal)
		}
		ids[node.SourceID] = struct{}{}
	}
	for _, node := range nodes {
		switch {
		case node.Dependency == "":
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: dependency is required", node.SourceID, sentenceOrdinal)
		case node.HeadTokenOrdinal != nil && node.HeadUnprintedNode != "":
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: node has both a printed and an unprinted head", node.SourceID, sentenceOrdinal)
		case node.HeadTokenOrdinal != nil && int64(*node.HeadTokenOrdinal) >= int64(tokenTotal):
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: head ordinal %d is out of range", node.SourceID, sentenceOrdinal, *node.HeadTokenOrdinal)
		}
		if _, ok := ids[node.HeadUnprintedNode]; node.HeadUnprintedNode != "" && !ok {
			return nil, fmt.Errorf("persist unprinted syntax node %q in sentence %d: head names no unprinted node", node.SourceID, sentenceOrdinal)
		}
	}
	return ids, nil
}

// validateCorpusMultiwordTokens checks each sentence's Multiword tokens. Each
// needs a written form and a word range inside the sentence, and no two may
// share a word.
func validateCorpusMultiwordTokens(sentences []analyzer.Sentence) error {
	for sentenceOrdinal, sentence := range sentences {
		if err := validateMultiwordTokens(sentenceOrdinal, len(sentence.Tokens), sentence.MultiwordTokens); err != nil {
			return err
		}
	}
	return nil
}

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

// validateCorpusNamedEntities checks each sentence's Named entities. Each needs
// a known type and an inclusive word range inside the sentence.
func validateCorpusNamedEntities(sentences []analyzer.Sentence) error {
	for sentenceOrdinal, sentence := range sentences {
		if err := validateNamedEntities(sentenceOrdinal, len(sentence.Tokens), sentence.Entities); err != nil {
			return err
		}
	}
	return nil
}

// validateNamedEntities checks one sentence's Named entities. Each needs a known
// type and an inclusive word range inside the sentence.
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

// namedEntityTypes are the four types an analysis maps a model's Named-entity
// labels onto (ADR 0148).
var namedEntityTypes = map[string]bool{
	analyzer.NamedEntityPerson:       true,
	analyzer.NamedEntityPlace:        true,
	analyzer.NamedEntityOrganisation: true,
	analyzer.NamedEntityOther:        true,
}
