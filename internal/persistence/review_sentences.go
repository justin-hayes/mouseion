package persistence

import (
	"context"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutCuratedSentence(ctx context.Context, owner, example, lang, lemma string, upos domain.UPOS, notes string) (v domain.CuratedSentence, err error) {
	row, err := s.queries().PutCuratedSentence(ctx, sqlcgen.PutCuratedSentenceParams{
		OwnerID: owner, ExampleSentenceID: example, Language: lang, CanonicalLemma: lemma, Upos: string(upos), Notes: notes,
	})
	if err != nil {
		return v, err
	}
	return curatedSentenceFromFields(row.ID, row.OwnerID, row.ExampleSentenceID, row.Language, row.CanonicalLemma, row.Upos, row.Notes, row.CreatedAt), nil
}

// ListReviewSentences returns the persisted sentence choices for an owner's
// vocabulary identity. The initially selected sentence is first, followed by
// alternatives in deterministic rank order.
func (s *PostgresStore) ListReviewSentences(ctx context.Context, owner, lang, lemma string, upos domain.UPOS) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListReviewSentences(ctx, sqlcgen.ListReviewSentencesParams{
		Owner: owner, Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos)),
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

// ListReviewSentencesForBook binds curation to the source material currently
// being reviewed, even when the same vocabulary identity occurs in other books.
func (s *PostgresStore) ListReviewSentencesForBook(ctx context.Context, owner, bookID, lang, lemma string, upos domain.UPOS) ([]domain.ExampleSentence, error) {
	rows, err := s.queries().ListReviewSentencesForBook(ctx, sqlcgen.ListReviewSentencesForBookParams{
		Owner: owner, Book: bookID,
		Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos)),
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

// CurateReviewSentence atomically applies an optional owner-scoped text edit,
// records the curated choice, and appends its audit provenance.
func (s *PostgresStore) CurateReviewSentence(ctx context.Context, owner, exampleID, lang, lemma string, upos domain.UPOS, editedText, notes string, history domain.ProcessingHistory) (v domain.CuratedSentence, err error) {
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		exists, err := q.CuratedSentenceExists(ctx, sqlcgen.CuratedSentenceExistsParams{
			OwnerID: owner, ID: exampleID, Language: textArg(lang), CanonicalLemma: textArg(lemma), Upos: textArg(string(upos)),
		})
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		if editedText != "" {
			if err := q.UpdateExampleSentenceText(ctx, sqlcgen.UpdateExampleSentenceTextParams{ID: exampleID, OwnerID: owner, SentenceText: editedText}); err != nil {
				return err
			}
		}
		row, err := q.UpsertCuratedSentence(ctx, sqlcgen.UpsertCuratedSentenceParams{
			OwnerID: owner, ExampleSentenceID: exampleID, Language: lang, CanonicalLemma: lemma, Upos: string(upos), Notes: notes,
		})
		if err != nil {
			return err
		}
		v = curatedSentenceFromFields(row.ID, row.OwnerID, row.ExampleSentenceID, row.Language, row.CanonicalLemma, row.Upos, row.Notes, row.CreatedAt)
		return q.InsertProcessingHistoryWithoutCorpus(ctx, sqlcgen.InsertProcessingHistoryWithoutCorpusParams{
			OwnerID: history.OwnerID, Operation: history.Operation, Status: history.Status, Details: history.Details, CompletedAt: pgTimeArgPtr(history.CompletedAt),
		})
	})
	return v, err
}
