package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutExampleSentence(ctx context.Context, owner, corpus, key, sentence string, loc []byte) (v domain.ExampleSentence, err error) {
	row, err := s.queries().PutExampleSentence(ctx, sqlcgen.PutExampleSentenceParams{
		OwnerID: owner, CorpusID: corpus, SentenceKey: key, SentenceText: sentence, SourceLocation: loc,
	})
	if err != nil {
		return v, err
	}
	return exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, pgtype.Text{}, pgtype.Text{}, pgtype.Text{}, pgtype.Int4{}, pgtype.Int4{}, nil, false, row.CreatedAt), nil
}

// ReplaceSelectedSentences atomically replaces one owner's ranked examples for
// a vocabulary identity. The owner/corpus foreign key rejects references to a
// different owner's corpus.
func (s *PostgresStore) ReplaceSelectedSentences(ctx context.Context, owner, corpus, language, lemma string, upos domain.UPOS, examples []domain.ExampleSentence) error {
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		return replaceSelectedSentencesTx(ctx, sqlcgen.New(tx), owner, corpus, language, lemma, upos, examples)
	})
}

// replaceSelectedSentencesTx verifies the corpus belongs to owner, clears the
// identity's stored examples and inserts the replacement set.
func replaceSelectedSentencesTx(ctx context.Context, q *sqlcgen.Queries, owner, corpus, language, lemma string, upos domain.UPOS, examples []domain.ExampleSentence) error {
	ownsCorpus, err := q.CorpusOwned(ctx, sqlcgen.CorpusOwnedParams{OwnerID: owner, ID: corpus})
	if err != nil {
		return err
	}
	if !ownsCorpus {
		return ErrNotFound
	}
	if err := q.DeleteSelectedSentences(ctx, sqlcgen.DeleteSelectedSentencesParams{OwnerID: owner, CorpusID: corpus, Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos))}); err != nil {
		return err
	}
	for _, example := range examples {
		if err := insertSelectedSentence(ctx, q, owner, corpus, language, lemma, upos, example); err != nil {
			return err
		}
	}
	return nil
}

// insertSelectedSentence converts one example's rank and score to their
// validated column forms and inserts it.
func insertSelectedSentence(ctx context.Context, q *sqlcgen.Queries, owner, corpus, language, lemma string, upos domain.UPOS, example domain.ExampleSentence) error {
	selectionRank, err := intArg(example.SelectionRank)
	if err != nil {
		return fmt.Errorf("invalid selected sentence rank: %w", err)
	}
	selectionScore, err := intArg(example.SelectionScore)
	if err != nil {
		return fmt.Errorf("invalid selected sentence score: %w", err)
	}
	return q.InsertSelectedSentence(ctx, sqlcgen.InsertSelectedSentenceParams{
		OwnerID: owner, CorpusID: corpus, SentenceKey: example.SentenceKey,
		SentenceText: example.Text, SourceLocation: example.SourceLocation,
		Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos)),
		SelectionRank: selectionRank, SelectionScore: selectionScore,
		SelectionReasons: example.SelectionReasons, IsChosen: example.Chosen,
	})
}

func (s *PostgresStore) ListSelectedSentences(ctx context.Context, owner, corpus, language, lemma string, upos domain.UPOS) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListSelectedSentences(ctx, sqlcgen.ListSelectedSentencesParams{
		Owner: owner, Corpus: corpus,
		Language: textArg(language), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos)),
	})
	if err != nil {
		return nil, err
	}
	var out []domain.ExampleSentence
	for _, row := range rows {
		out = append(out, exampleSentenceFromFields(row.ID, row.OwnerID, row.CorpusID, row.SentenceKey, row.SentenceText, row.SourceLocation, row.Language, row.CanonicalLemma, row.Upos, row.SelectionRank, row.SelectionScore, row.SelectionReasons, row.IsChosen, row.CreatedAt))
	}
	return out, nil
}
