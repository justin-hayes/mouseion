package persistence

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ListAmbiguousDocuments lists the owner's undismissed pushed Documents with no
// link that are ambiguous, newest push first. Several of the owner's Books
// carry one kind, listed with those Books; statistics report the other kind
// under several titles.
func (s *PostgresStore) ListAmbiguousDocuments(ctx context.Context, owner string) ([]domain.AmbiguousDocument, error) {
	q := s.queries()
	rows, err := q.ListAmbiguousDocumentCandidates(ctx, owner)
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
	unlinked, titles, err := unlinkedDocumentsAndTitles(ctx, q, owner)
	if err != nil {
		return nil, err
	}
	for _, document := range unlinked {
		if distinct, ambiguous := titles[document.Digest]; ambiguous {
			documents = append(documents, domain.AmbiguousDocument{UnlinkedDocument: document, TitleAmbiguous: true, Titles: distinct})
		}
	}
	slices.SortStableFunc(documents, func(a, b domain.AmbiguousDocument) int {
		return cmp.Or(b.LastPushedAt.Compare(a.LastPushedAt), strings.Compare(a.Digest, b.Digest))
	})
	return documents, nil
}

// titleAmbiguousDigests maps each of the owner's digests that statistics report
// under several titles to those titles, distinct and in byte order. A digest
// whose titles differ only in case, accents or an edition suffix is left out.
func titleAmbiguousDigests(ctx context.Context, q *sqlcgen.Queries, owner string) (map[string][]string, error) {
	rows, err := q.ListMultiDocumentStatisticsTitles(ctx, owner)
	if err != nil {
		return nil, err
	}
	byDigest := map[string][]string{}
	for _, row := range rows {
		byDigest[row.DocumentDigest] = append(byDigest[row.DocumentDigest], row.Title)
	}
	ambiguous := map[string][]string{}
	for digest, titles := range byDigest {
		if domain.TitlesAmbiguous(titles) {
			ambiguous[digest] = domain.DistinctTitles(titles)
		}
	}
	return ambiguous, nil
}

// digestTitleAmbiguous reports whether statistics report the owner's digest
// under several titles.
func digestTitleAmbiguous(ctx context.Context, q *sqlcgen.Queries, owner, digest string) (bool, error) {
	titles, err := q.ListStatisticsDocumentTitles(ctx, sqlcgen.ListStatisticsDocumentTitlesParams{Owner: owner, Document: digest})
	if err != nil {
		return false, err
	}
	return domain.TitlesAmbiguous(titles), nil
}

// ResolveAmbiguousDocument links the owner's ambiguous digest to the Book they
// chose as a confirmed link and records the stored push as the Book's report.
// For a digest several Books carry the Book must be one of them. For a digest
// statistics report under several titles it is any Book in the owner's Reading.
// A digest nothing was pushed for or that was dismissed, one that is ambiguous
// neither way, and a Book that is not a valid choice are ErrNotFound; a linked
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
	// Linking applies the digest's stored Book statuses to learner state, so
	// take the same first learner-state lock before the Document row.
	if err := lockLemmaReviewLearnerState(ctx, tx, owner); err != nil {
		return err
	}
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
	if carrying.CarryingBooks >= 2 {
		// Several Books carry it: the learner chooses one of them.
		if !carrying.ChosenCarries {
			return ErrNotFound
		}
	} else if err := requireTitleAmbiguousChoice(ctx, q, owner, digest, bookID); err != nil {
		return err
	}
	if err := linkDocument(ctx, q, owner, digest, bookID, domain.LinkConfirmed); err != nil {
		return err
	}
	if err := s.queueDigestWork(ctx, tx, owner, digest, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// requireTitleAmbiguousChoice accepts the Book as the choice for a digest
// fewer than two Books carry: the digest must be reported under several titles
// and the Book must be in the owner's Reading. Anything else is ErrNotFound.
func requireTitleAmbiguousChoice(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string) error {
	ambiguous, err := digestTitleAmbiguous(ctx, q, owner, digest)
	if err != nil {
		return err
	}
	if !ambiguous {
		return ErrNotFound
	}
	inReading, err := q.BookInOwnersReading(ctx, sqlcgen.BookInOwnersReadingParams{Owner: owner, Book: bookID})
	if err != nil {
		return err
	}
	if !inReading {
		return ErrNotFound
	}
	return nil
}
