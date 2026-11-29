package persistence

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ListAmbiguousDocuments lists the owner's undismissed pushed Documents with no
// link that several of the owner's Books carry, each with those Books, newest
// push first.
func (s *PostgresStore) ListAmbiguousDocuments(ctx context.Context, owner string) ([]domain.AmbiguousDocument, error) {
	rows, err := s.queries().ListAmbiguousDocumentCandidates(ctx, owner)
	if err != nil {
		return nil, err
	}
	var documents []domain.AmbiguousDocument
	for _, row := range rows {
		candidate := domain.AmbiguousCandidate{BookID: row.BookID, Title: row.BookTitle}
		if n := len(documents); n > 0 && documents[n-1].Digest == row.DocumentDigest {
			documents[n-1].Candidates = append(documents[n-1].Candidates, candidate)
			continue
		}
		var document domain.AmbiguousDocument
		document.UnlinkedDocument = domain.UnlinkedDocument{
			Digest: row.DocumentDigest, Title: row.Title, Authors: row.Authors, Filename: row.Filename,
			Percentage: row.Percentage, Device: row.Device, DeviceName: row.DeviceName, LastPushedAt: row.PushedAt.Time, HasPosition: row.HasPosition,
		}
		document.Candidates = []domain.AmbiguousCandidate{candidate}
		documents = append(documents, document)
	}
	for i := range documents {
		documents[i].CarryingBooks = len(documents[i].Candidates)
	}
	return documents, nil
}

// ResolveAmbiguousDocument links the owner's ambiguous digest to the Book they
// chose as a confirmed link and records the stored push as the Book's report.
// A digest nothing was pushed for or that was dismissed, one that fewer than two
// Books carry, and a Book that does not carry it are ErrNotFound; a linked
// digest is domain.ErrDocumentAlreadyLinked and keeps its link.
func (s *PostgresStore) ResolveAmbiguousDocument(ctx context.Context, owner, digest, bookID string) (err error) {
	if !validUUID(bookID) {
		return ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// The Document row lock serializes this with a push and another link of the
	// digest, so the candidate check below describes the state that is linked.
	if err := lockDocumentAndBook(ctx, q, owner, digest, bookID, true); err != nil {
		return err
	}
	if _, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest}); err == nil {
		return domain.ErrDocumentAlreadyLinked
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	carrying, err := q.CountDigestCarryingBooks(ctx, sqlcgen.CountDigestCarryingBooksParams{Owner: owner, Document: digest, Book: bookID})
	if err != nil {
		return err
	}
	if carrying.CarryingBooks < 2 || !carrying.ChosenCarries {
		return ErrNotFound
	}
	if err := linkDocument(ctx, q, owner, digest, bookID, domain.LinkConfirmed); err != nil {
		return err
	}
	if err := s.queueDigestLookupResolutions(ctx, tx, owner, digest); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
