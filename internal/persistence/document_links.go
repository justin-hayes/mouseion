package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// linkPushedDocument is the push path's link step, run in the same transaction
// as the push so a concurrent push for the digest waits on its stored row. A
// linked digest adds the push as a report of its Book, thinned to one report
// per Device reading session. An unlinked, undismissed
// digest links automatically when exactly one of the owner's Books carries it;
// none or several link nothing, and the digest stays Unlinked.
func linkPushedDocument(ctx context.Context, q *sqlcgen.Queries, owner, deviceID, digest string, at time.Time) error {
	bookID, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest})
	if err == nil {
		return addThinnedPushReport(ctx, q, owner, digest, bookID, deviceID, at)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	bookID, eligible, err := automaticLinkBook(ctx, q, owner, digest)
	if err != nil || !eligible {
		return err
	}
	// The digest is unlinked, and the stored push row stays locked by this
	// transaction, so the link below is inserted and the replaced report goes.
	if err := thinLatestReport(ctx, q, owner, bookID, deviceID, at); err != nil {
		return err
	}
	return linkDocument(ctx, q, owner, digest, bookID, domain.LinkAutomatic)
}

// automaticLinkBook is the Book an unlinked digest links to on its own: the
// one Book of the owner that carries it, unless the owner dismissed the digest.
// A dismissed digest, one that none or several Books carry, and one statistics
// report under several titles, are not eligible.
func automaticLinkBook(ctx context.Context, q *sqlcgen.Queries, owner, digest string) (string, bool, error) {
	dismissed, err := q.KosyncDocumentDismissed(ctx, sqlcgen.KosyncDocumentDismissedParams{Owner: owner, Document: digest})
	if err != nil || dismissed {
		return "", false, err
	}
	books, err := q.ListBooksCarryingDocumentDigest(ctx, sqlcgen.ListBooksCarryingDocumentDigestParams{Owner: owner, Document: digest})
	if err != nil || len(books) != 1 {
		return "", false, err
	}
	titleAmbiguous, err := digestTitleAmbiguous(ctx, q, owner, digest)
	if err != nil || titleAmbiguous {
		return "", false, err
	}
	return books[0], true, nil
}

// registerPluginDocument registers a document the KOReader plugin saw, in the
// caller's transaction: the row holds no push, takes the plugin's title and
// authors where kosync sent none, and keeps its row locked until commit. An
// unlinked, undismissed digest that exactly one of the owner's Books carries
// links automatically, as on a push; it adds no report because nothing was
// pushed, and a linked or dismissed digest changes nothing more.
func registerPluginDocument(ctx context.Context, q *sqlcgen.Queries, owner, deviceID string, document domain.PluginDocument) error {
	if err := q.RegisterKosyncDocument(ctx, sqlcgen.RegisterKosyncDocumentParams{
		Owner: owner, Document: document.Digest, DeviceRef: deviceID, Title: document.Title, Authors: document.Authors,
	}); err != nil {
		return err
	}
	if _, err := q.GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: document.Digest}); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	bookID, eligible, err := automaticLinkBook(ctx, q, owner, document.Digest)
	if err != nil || !eligible {
		return err
	}
	return linkDocument(ctx, q, owner, document.Digest, bookID, domain.LinkAutomatic)
}

// queueDigestWork queues, in the caller's transaction, every durable job a newly
// linked digest makes resolvable: its Lookups, Highlights, Position reports and
// Read spans. planStudy says whether the anchoring should queue Study planning;
// a push at the stored position passes false.
func (s *PostgresStore) queueDigestWork(ctx context.Context, tx pgx.Tx, owner, digest string, planStudy bool) error {
	if err := s.queueDigestLookupResolutions(ctx, tx, owner, digest); err != nil {
		return err
	}
	if err := s.queueDigestHighlightResolutions(ctx, tx, owner, digest); err != nil {
		return err
	}
	if err := s.queueDigestPositionAnchors(ctx, tx, owner, digest, planStudy); err != nil {
		return err
	}
	return s.queueDigestReadSpanPlacements(ctx, tx, owner, digest)
}

// lockDocumentAndBook takes the row locks every writer of a Document link
// takes, in one order: the pushed kosync_documents row first, then the Book
// row. A push already holds its Document row when it adds a report of the
// Book, so a writer that locked the Book first could deadlock with it. Link,
// resolve, unlink and dismiss all go through here. undismissedOnly refuses a
// digest with no undismissed push as ErrNotFound; otherwise any push row is
// locked, and none is fine. An empty bookID locks no Book (dismiss).
func lockDocumentAndBook(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string, undismissedOnly bool) error {
	if undismissedOnly {
		if _, err := q.LockUndismissedKosyncDocument(ctx, sqlcgen.LockUndismissedKosyncDocumentParams{Owner: owner, Document: digest}); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
	} else if _, err := q.LockKosyncDocuments(ctx, sqlcgen.LockKosyncDocumentsParams{Owner: owner, Document: digest}); err != nil {
		return err
	}
	if bookID == "" {
		return nil
	}
	return lockBookForUpdate(ctx, q, owner, bookID)
}

// linkDocument links the owner's Document digest to the Book and records the
// digest's stored push, if any, as the Book's report at the push's own time,
// each Reading day of its stored Page visits as a statistics report, and the
// digest's stored Book status reports that were never applied as they would
// have applied live: a live Finished report records a completion, a live
// Reading or On hold report takes one back within the withdrawal window, and a
// backfill Finished report finishes the Book under the backfill rule. A report
// already applied is never replayed. A digest that is already linked keeps its
// link and gets no report. Callers run it in a transaction holding the
// learner-state lock, and every way of linking (automatic, manual) uses it.
func linkDocument(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string, how domain.LinkHow) error {
	linked, err := q.InsertDocumentLink(ctx, sqlcgen.InsertDocumentLinkParams{Owner: owner, Document: digest, Book: bookID, How: string(how)})
	if err != nil || linked == 0 {
		return err
	}
	if err := addPushReport(ctx, q, owner, digest, bookID); err != nil {
		return err
	}
	if err := addStatisticsReports(ctx, q, owner, digest, bookID); err != nil {
		return err
	}
	return applyStoredBookStatuses(ctx, q, owner, digest)
}

// addPushReport records the owner's stored push for the digest as a
// progress_sync report of the Book. No stored push adds nothing.
func addPushReport(ctx context.Context, q *sqlcgen.Queries, owner, digest, bookID string) error {
	_, err := q.InsertProgressSyncReportFromPush(ctx, sqlcgen.InsertProgressSyncReportFromPushParams{Owner: owner, Book: bookID, Document: digest})
	return err
}

// bookDocumentLinks lists the Document links of the owner's Book.
func (s *PostgresStore) bookDocumentLinks(ctx context.Context, owner, bookID string) ([]domain.BookDocumentLink, error) {
	rows, err := s.queries().ListBookDocumentLinks(ctx, sqlcgen.ListBookDocumentLinksParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, err
	}
	links := make([]domain.BookDocumentLink, len(rows))
	for i, row := range rows {
		links[i] = domain.BookDocumentLink{Digest: row.DocumentDigest, How: domain.LinkHow(row.How), DeviceName: row.DeviceName.String, CreatedAt: row.CreatedAt}
		if row.LastPushAt.Valid {
			links[i].LastPushAt = row.LastPushAt.Time
		}
	}
	return links, nil
}
