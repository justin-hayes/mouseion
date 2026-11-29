package persistence

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// calibrePushLockSalt namespaces the per-owner, per-UUID advisory lock a push
// takes, so two pushes of one Calibre book serialize before either writes the
// alias.
const calibrePushLockSalt = 471

// PushCalibreBook accepts a push in one transaction. A Calibre book
// Mouseion has not seen gets the learner's To Read Book with its membership,
// To Read intent and Calibre-book alias, its pending Library file, its push
// provenance and the Calibre library's last-push time. A Calibre book that
// already has a Book, whichever Calibre library pushed it, keeps that Book:
// when the file is the Book's current or pending Library file, the push
// refreshes title, author, language and provenance and restores a removed Book
// as To Read (as Read when sent as read), leaving a Book in Reading where it is. Any other file is
// domain.ErrCalibreBookKnown and writes nothing.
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
	knownBook, err := q.GetCalibreBookAliasForUpdate(ctx, sqlcgen.GetCalibreBookAliasForUpdateParams{Owner: owner, Uuid: uuid})
	switch {
	case err == nil:
		result, err = repushCalibreBook(ctx, q, owner, knownBook, push)
		if err != nil {
			return domain.CalibrePushResult{}, err
		}
		return result, tx.Commit(ctx)
	case !errors.Is(err, pgx.ErrNoRows):
		return domain.CalibrePushResult{}, err
	}
	// A Calibre-Web library serves the same UUID as the Catalog entry
	// identifier; a Book added from that entry is the same Book.
	matched, err := catalogueBookForCalibreUUID(ctx, q, owner, uuid)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	if matched != "" {
		if err := q.InsertCalibreBookAlias(ctx, sqlcgen.InsertCalibreBookAliasParams{
			Owner: owner, Book: matched, Namespace: domain.NamespaceCalibreUUID, Uuid: uuid,
		}); err != nil {
			return domain.CalibrePushResult{}, aliasConflictError(err)
		}
		result, err = repushCalibreBook(ctx, q, owner, matched, push)
		if err != nil {
			return domain.CalibrePushResult{}, err
		}
		return result, tx.Commit(ctx)
	}
	result, err = createCalibreBook(ctx, q, owner, uuid, push)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	return result, tx.Commit(ctx)
}

// catalogueBookForCalibreUUID finds the owner's one Book whose Catalog entry
// identifier is urn:uuid:<uuid> on any connection. It returns "" when none
// has it and domain.ErrCalibreBookAmbiguous when different Books do.
func catalogueBookForCalibreUUID(ctx context.Context, q *sqlcgen.Queries, owner, uuid string) (string, error) {
	books, err := q.ListCatalogueUUIDAliasBooksForUpdate(ctx, sqlcgen.ListCatalogueUUIDAliasBooksForUpdateParams{Owner: owner, Uuid: uuid})
	if err != nil {
		return "", err
	}
	matched := ""
	for _, book := range books {
		if matched != "" && book != matched {
			return "", domain.ErrCalibreBookAmbiguous
		}
		matched = book
	}
	return matched, nil
}

// createCalibreBook writes the To Read Book (Read, sent as read) a push of a new Calibre book makes.
func createCalibreBook(ctx context.Context, q *sqlcgen.Queries, owner, uuid string, push domain.CalibrePushBook) (domain.CalibrePushResult, error) {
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
	if err := upsertBookDisposition(ctx, q, owner, book.ID, pushedDisposition(push.AsRead)); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if push.AsRead {
		if _, err := insertPreviouslyReadTx(ctx, q, owner, book.ID); err != nil {
			return domain.CalibrePushResult{}, err
		}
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
	return domain.CalibrePushResult{BookID: book.ID, Outcome: domain.CalibrePushAdded}, nil
}

// repushCalibreBook applies a push of the Book's own file to the Book it
// already names. Disposition and Current reading are written only for a
// removed Book, which returns as To Read, or as Read when sent as read.
func repushCalibreBook(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) (domain.CalibrePushResult, error) {
	newFile, err := pushNeedsNewFile(ctx, q, owner, bookID, push.File.SHA256)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	current, err := q.GetBookMetadata(ctx, sqlcgen.GetBookMetadataParams{OwnerID: owner, ID: bookID})
	if err != nil {
		return domain.CalibrePushResult{}, missing(err)
	}
	changed := current.Title != push.Title || current.Author != push.Author ||
		current.LanguageState != domain.LanguageChosen || canonicalization.NormalizeLanguage(current.LanguageTag) != push.Language
	if changed {
		if err := updateCalibreBookMetadata(ctx, q, owner, bookID, push); err != nil {
			return domain.CalibrePushResult{}, err
		}
	}
	restored, err := restoreRemovedBook(ctx, q, owner, bookID, push.AsRead)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	if newFile {
		if _, err := q.InsertPendingLibraryFile(ctx, sqlcgen.InsertPendingLibraryFileParams{
			Owner: owner, Book: bookID, Sha256: push.File.SHA256, DocumentDigest: push.File.DocumentDigest,
			SizeBytes: push.File.Size, CalibreLibrary: push.CalibreLibraryID,
		}); err != nil {
			return domain.CalibrePushResult{}, err
		}
	}
	moved, err := recordPushProvenance(ctx, q, owner, bookID, push.CalibreLibraryID)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	changed = changed || moved
	outcome := domain.CalibrePushUnchanged
	switch {
	case restored:
		outcome = domain.CalibrePushRestored
	case newFile:
		outcome = domain.CalibrePushNewFile
	case changed:
		outcome = domain.CalibrePushUpdated
	}
	return domain.CalibrePushResult{BookID: bookID, Outcome: outcome}, nil
}

// pushNeedsNewFile reports whether a push of the SHA-256 for a known Book keeps
// a new pending Library file: true for a Book with no Library file yet, such
// as one added from a Catalog entry, false for the Book's own file, and
// domain.ErrCalibreBookKnown for any other.
func pushNeedsNewFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID, sha256 string) (bool, error) {
	sameFile, err := q.BookHasLibraryFileSHA256(ctx, sqlcgen.BookHasLibraryFileSHA256Params{Owner: owner, Book: bookID, Sha256: sha256})
	if err != nil || sameFile {
		return false, err
	}
	anyFile, err := q.BookHasAnyLibraryFile(ctx, sqlcgen.BookHasAnyLibraryFileParams{Owner: owner, Book: bookID})
	if err != nil {
		return false, err
	}
	if anyFile {
		return false, domain.ErrCalibreBookKnown
	}
	return true, nil
}

// updateCalibreBookMetadata makes Calibre's title, author and language the Book's.
func updateCalibreBookMetadata(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) error {
	if err := q.PutSupportedLanguageOrIgnore(ctx, push.Language); err != nil {
		return err
	}
	// Update first, then drop goals in another language, as UpdateBookMetadata does.
	// A language change necessarily ends a Current reading in the old language.
	if _, err := q.UpdateBookMetadata(ctx, sqlcgen.UpdateBookMetadataParams{
		OwnerID: owner, ID: bookID, Title: push.Title, Author: push.Author,
		LanguageState: domain.LanguageChosen, LanguageTag: textArg(push.Language),
	}); err != nil {
		return missing(err)
	}
	return removeIncompatibleBookGoals(ctx, q, owner, bookID, push.Language)
}

// recordPushProvenance records the pushing library and time on a known Book
// and the library's last push, reporting whether another library pushed it last.
func recordPushProvenance(ctx context.Context, q *sqlcgen.Queries, owner, bookID, libraryID string) (moved bool, err error) {
	last, err := q.GetBookPushProvenanceLibrary(ctx, sqlcgen.GetBookPushProvenanceLibraryParams{Owner: owner, Book: bookID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err := q.UpsertBookPushProvenance(ctx, sqlcgen.UpsertBookPushProvenanceParams{Owner: owner, Book: bookID, CalibreLibrary: libraryID}); err != nil {
		return false, err
	}
	if err := q.TouchCalibreLibraryPush(ctx, sqlcgen.TouchCalibreLibraryPushParams{Owner: owner, ID: libraryID}); err != nil {
		return false, err
	}
	return last != libraryID, nil
}

// pushedDisposition is the disposition a push gives a Book it makes or
// restores: Read (not To Read) when sent as read, otherwise To Read.
func pushedDisposition(asRead bool) domain.BookDisposition {
	if asRead {
		return domain.BookDispositionInbox
	}
	return domain.BookDispositionToRead
}

// restoreRemovedBook makes a Book without an active membership reachable
// again, as To Read or, sent as read, as Read with a Previously read record
// (none is added when the Book already has history). It reports whether it
// did. A Book with an active membership is in Reading, whatever its
// disposition, and is left alone.
func restoreRemovedBook(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, asRead bool) (bool, error) {
	membership, err := q.GetBookMembershipForUpdate(ctx, sqlcgen.GetBookMembershipForUpdateParams{Owner: owner, Book: bookID})
	switch {
	case err == nil && membership == "active":
		return false, nil
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return false, err
	}
	if err := upsertBookDisposition(ctx, q, owner, bookID, pushedDisposition(asRead)); err != nil {
		return false, err
	}
	if err := q.ActivateBookMembership(ctx, sqlcgen.ActivateBookMembershipParams{OwnerID: owner, BookID: bookID}); err != nil {
		return false, err
	}
	if asRead {
		if _, err := insertPreviouslyReadTx(ctx, q, owner, bookID); err != nil {
			return false, err
		}
	}
	return true, nil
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
