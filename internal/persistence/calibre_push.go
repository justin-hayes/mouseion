package persistence

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// calibrePushLockSalt namespaces the per-owner, per-UUID advisory lock a push
// takes, so two pushes of one Calibre book serialize before either writes the
// alias.
const calibrePushLockSalt = 471

// PushCalibreBook creates the learner's To Read Book for a Calibre book
// Mouseion has not seen, in one transaction: the Book with its membership, To
// Read intent and Calibre-book alias, its pending Library file, its push
// provenance and the Calibre library's last-push time. A Calibre book that
// already has a Book is domain.ErrCalibreBookKnown and writes nothing.
func (s *PostgresStore) PushCalibreBook(ctx context.Context, push domain.CalibrePushBook) (result domain.CalibrePushResult, err error) {
	owner, uuid := strings.TrimSpace(push.OwnerID), strings.TrimSpace(push.CalibreUUID)
	if owner == "" || uuid == "" || push.CalibreLibraryID == "" || push.Language == "" || push.File.SHA256 == "" {
		return domain.CalibrePushResult{}, errors.New("persistence: Calibre push identity is incomplete")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, $2))`, owner+":"+uuid, calibrePushLockSalt); err != nil {
		return domain.CalibrePushResult{}, err
	}
	_, err = q.GetCalibreBookAliasForUpdate(ctx, sqlcgen.GetCalibreBookAliasForUpdateParams{Owner: owner, Uuid: uuid})
	switch {
	case err == nil:
		return domain.CalibrePushResult{}, domain.ErrCalibreBookKnown
	case !errors.Is(err, pgx.ErrNoRows):
		return domain.CalibrePushResult{}, err
	}
	if err := q.PutSupportedLanguageOrIgnore(ctx, push.Language); err != nil {
		return domain.CalibrePushResult{}, err
	}
	book, err := q.InsertBook(ctx, sqlcgen.InsertBookParams{
		OwnerID:            owner,
		Title:              push.Title,
		Author:             push.Author,
		MetadataProvenance: domain.MetadataProvenanceCalibrePush,
		LanguageState:      domain.LanguageChosen,
		LanguageTag:        textArg(push.Language),
	})
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.InsertBookMembership(ctx, sqlcgen.InsertBookMembershipParams{OwnerID: owner, BookID: book.ID}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := upsertBookDisposition(ctx, q, owner, book.ID, domain.BookDispositionToRead); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.InsertCalibreBookAlias(ctx, sqlcgen.InsertCalibreBookAliasParams{
		Owner: owner, Book: book.ID, Namespace: domain.NamespaceCalibreUUID, Uuid: uuid,
	}); err != nil {
		return domain.CalibrePushResult{}, aliasConflictError(err)
	}
	if _, err := q.InsertPendingLibraryFile(ctx, sqlcgen.InsertPendingLibraryFileParams{
		Owner: owner, Book: book.ID, Sha256: push.File.SHA256, DocumentDigest: push.File.DocumentDigest,
		SizeBytes: push.File.Size, CalibreLibrary: push.CalibreLibraryID,
	}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.UpsertBookPushProvenance(ctx, sqlcgen.UpsertBookPushProvenanceParams{Owner: owner, Book: book.ID, CalibreLibrary: push.CalibreLibraryID}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.TouchCalibreLibraryPush(ctx, sqlcgen.TouchCalibreLibraryPushParams{Owner: owner, ID: push.CalibreLibraryID}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CalibrePushResult{}, err
	}
	return domain.CalibrePushResult{BookID: book.ID}, nil
}

// GetPendingLibraryFile returns the Book's pending Library file, or
// ErrNotFound when it has none.
func (s *PostgresStore) GetPendingLibraryFile(ctx context.Context, owner, bookID string) (domain.LibraryFile, error) {
	row, err := s.queries().GetPendingLibraryFile(ctx, sqlcgen.GetPendingLibraryFileParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.LibraryFile{}, missing(err)
	}
	return domain.LibraryFile{
		ID: row.ID, SHA256: row.Sha256, DocumentDigest: row.DocumentDigest, Size: row.SizeBytes,
		ReceivedAt: row.ReceivedAt, CalibreLibraryID: row.CalibreLibraryID,
	}, nil
}

// CompleteLibraryFile makes a pending Library file current and records the
// content revision imported from it. A file that is not pending is
// domain.ErrNotFound, so a completion that changed nothing is never mistaken
// for one that worked.
func (s *PostgresStore) CompleteLibraryFile(ctx context.Context, owner, fileID, revisionID string) error {
	rows, err := s.queries().PromoteLibraryFile(ctx, sqlcgen.PromoteLibraryFileParams{Owner: owner, ID: fileID, Revision: uuidArg(revisionID)})
	if err != nil {
		return err
	}
	if rows == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// LibraryFileReferenced reports whether any Library file row, of any owner,
// names the SHA-256.
func (s *PostgresStore) LibraryFileReferenced(ctx context.Context, sha256 string) (bool, error) {
	return s.queries().LibraryFileSHA256Referenced(ctx, sha256)
}

// BookPushProvenance reports which Calibre library last pushed the owner's
// Book, and when. ok is false for a Book that was never pushed.
func (s *PostgresStore) BookPushProvenance(ctx context.Context, owner, bookID string) (provenance domain.BookPushProvenance, ok bool, err error) {
	row, err := sqlcgen.New(s.pool).GetBookPushProvenance(ctx, sqlcgen.GetBookPushProvenanceParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.BookPushProvenance{}, false, nil
	}
	if err != nil {
		return domain.BookPushProvenance{}, false, err
	}
	return domain.BookPushProvenance{LibraryName: row.LibraryName, PushedAt: row.PushedAt}, true, nil
}

// bookIsPushed reports whether pushes own the Book's title and author. Add from
// the Catalog, I've read this and catalog sync consult it before refreshing
// either from a Catalog entry.
func bookIsPushed(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (bool, error) {
	_, err := q.GetBookPushProvenance(ctx, sqlcgen.GetBookPushProvenanceParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// pushedMetadataOr returns the Book's own title and author when it was pushed,
// and the Catalog entry's title and author otherwise.
func pushedMetadataOr(ctx context.Context, q *sqlcgen.Queries, owner, bookID, title, author string) (string, string, error) {
	pushed, err := bookIsPushed(ctx, q, owner, bookID)
	if err != nil || !pushed {
		return title, author, err
	}
	current, err := q.GetBookMetadata(ctx, sqlcgen.GetBookMetadataParams{OwnerID: owner, ID: bookID})
	if err != nil {
		return "", "", missing(err)
	}
	return current.Title, current.Author, nil
}
