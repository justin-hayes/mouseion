package persistence

import (
	"context"
	"errors"
	"fmt"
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
// already has a Book, whichever Calibre library pushed it, keeps that Book: the
// push refreshes title, author, language and provenance and restores a removed
// Book as To Read (as Read when sent as read), leaving a Book in Reading where
// it is. A file that is not the Book's current or pending Library file becomes
// its pending one, replacing any pending file already there; pushing back the
// current file cancels a pending one.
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
	if err := insertPendingLibraryFile(ctx, q, owner, book.ID, push); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.UpsertBookPushProvenance(ctx, sqlcgen.UpsertBookPushProvenanceParams{Owner: owner, Book: book.ID, CalibreLibrary: push.CalibreLibraryID}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := q.TouchCalibreLibraryPush(ctx, sqlcgen.TouchCalibreLibraryPushParams{Owner: owner, ID: push.CalibreLibraryID}); err != nil {
		return domain.CalibrePushResult{}, err
	}
	if err := savePushedCover(ctx, q, owner, book.ID, push.Cover); err != nil {
		return domain.CalibrePushResult{}, err
	}
	return domain.CalibrePushResult{BookID: book.ID, Outcome: domain.CalibrePushAdded}, nil
}

// repushCalibreBook applies a push of the Book's own file to the Book it
// already names. Disposition and Current reading are written only for a
// removed Book, which returns as To Read, or as Read when sent as read.
func repushCalibreBook(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) (domain.CalibrePushResult, error) {
	// A Current reading in another language is not changed under the learner.
	if movesCurrentReading, err := q.BookIsCurrentReadingInOtherLanguage(ctx, sqlcgen.BookIsCurrentReadingInOtherLanguageParams{Owner: owner, Book: bookID, Language: push.Language}); err != nil {
		return domain.CalibrePushResult{}, err
	} else if movesCurrentReading {
		return domain.CalibrePushResult{}, domain.ErrCalibreLanguageChangedCurrent
	}
	files, err := applyPushedLibraryFile(ctx, q, owner, bookID, push)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	sameFile, superseded, cancelled := files.sameFile, files.superseded, files.cancelled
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
	moved, err := recordPushProvenance(ctx, q, owner, bookID, push.CalibreLibraryID)
	if err != nil {
		return domain.CalibrePushResult{}, err
	}
	changed = changed || moved || cancelled
	if err := savePushedCover(ctx, q, owner, bookID, push.Cover); err != nil {
		return domain.CalibrePushResult{}, err
	}
	// A file the Book already holds is not new, even when the push restores the
	// Book: that is an update, and Preparation sees the Book's own state.
	outcome := domain.CalibrePushUnchanged
	switch {
	case !sameFile && restored:
		outcome = domain.CalibrePushRestored
	case !sameFile:
		outcome = domain.CalibrePushNewFile
	case changed || restored:
		outcome = domain.CalibrePushUpdated
	}
	return domain.CalibrePushResult{BookID: bookID, Outcome: outcome, Restored: restored, SupersededSHA256: superseded}, nil
}

// replacePendingLibraryFile makes the pushed file the Book's pending Library
// file, dropping the pending file a second new file replaces. It returns the
// replaced file's SHA-256, or "" when there was none.
func replacePendingLibraryFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) (string, error) {
	replaced, err := q.DeletePendingLibraryFile(ctx, sqlcgen.DeletePendingLibraryFileParams{Owner: owner, Book: bookID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if err := insertPendingLibraryFile(ctx, q, owner, bookID, push); err != nil {
		return "", err
	}
	return replaced, nil
}

// insertPendingLibraryFile records the pushed file as the Book's pending Library file.
func insertPendingLibraryFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) error {
	_, err := q.InsertPendingLibraryFile(ctx, sqlcgen.InsertPendingLibraryFileParams{
		Owner: owner, Book: bookID, Sha256: push.File.SHA256, DocumentDigest: push.File.DocumentDigest,
		SizeBytes: push.File.Size, CalibreLibrary: push.CalibreLibraryID,
	})
	return err
}

// pushedLibraryFile is what a push of a known Book did to its Library files.
type pushedLibraryFile struct {
	// sameFile reports a file that is already the Book's current or pending one.
	sameFile bool
	// cancelled reports a pending file the current file pushed back dropped.
	cancelled bool
	// superseded is the SHA-256 of a pending file the push dropped, or "".
	superseded string
}

// applyPushedLibraryFile makes a new file the Book's pending Library file, and
// lets the current file pushed back cancel a pending newer one.
func applyPushedLibraryFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, push domain.CalibrePushBook) (pushedLibraryFile, error) {
	state, err := q.GetBookLibraryFileStateBySHA256(ctx, sqlcgen.GetBookLibraryFileStateBySHA256Params{Owner: owner, Book: bookID, Sha256: push.File.SHA256})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		superseded, err := replacePendingLibraryFile(ctx, q, owner, bookID, push)
		return pushedLibraryFile{superseded: superseded}, err
	case err != nil:
		return pushedLibraryFile{}, err
	case state == libraryFileCurrent:
		superseded, cancelled, err := cancelPendingLibraryFile(ctx, q, owner, bookID)
		return pushedLibraryFile{sameFile: true, cancelled: cancelled, superseded: superseded}, err
	}
	return pushedLibraryFile{sameFile: true}, nil
}

// libraryFileCurrent is the state of the Library file a Book was last prepared from.
const libraryFileCurrent = "current"

// cancelPendingLibraryFile drops the Book's pending Library file, reporting its
// SHA-256 for deletion and whether there was one.
func cancelPendingLibraryFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (string, bool, error) {
	cancelled, err := q.DeletePendingLibraryFile(ctx, sqlcgen.DeletePendingLibraryFileParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return cancelled, true, nil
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

// CompleteLibraryFile makes the Library file the worker imported the Book's
// current one, recording the content revision imported from it and replacing
// the Book's previous current file. A newer push may have replaced the file's
// pending row during the import; the imported file still becomes current, and
// the newer pending file stays for the worker to import next. It returns the
// replaced current file's SHA-256, or "" when there was none; the caller
// deletes those bytes once no Library file row references them. The
// superseded content revision is not touched, so it keeps its Document digest.
func (s *PostgresStore) CompleteLibraryFile(ctx context.Context, owner, bookID string, file domain.LibraryFile, revisionID string) (superseded string, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	superseded, err = completeLibraryFile(ctx, q, owner, bookID, file, revisionID)
	if err != nil {
		return "", err
	}
	return superseded, tx.Commit(ctx)
}

// JoinUnchangedLibraryFile makes a pushed file the Book's current Library file
// without importing it, when the Book is still settled on revisionID (ADR 0149).
// Under the owner's analysis lock it re-reads the Book's evidence and source, so
// a run queued, started, failed or cancelled between the caller's comparison and
// this write makes it join nothing and report false. On a join the revision
// accepts the file's Document digest with its set, in the same transaction: the
// revision's retained bytes came from another file. The revision's own bytes and
// Document digest column are not touched. It returns the replaced current file's
// SHA-256, or "" when there was none; the caller deletes those bytes once no
// Library file row references them.
func (s *PostgresStore) JoinUnchangedLibraryFile(ctx context.Context, owner, bookID, sourceID, revisionID string, file domain.LibraryFile) (joined bool, superseded string, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, "", err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// Analysis submission, cancellation, retry and publication use this same
	// per-owner lock, so a run cannot be queued between the re-check and the
	// join.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 191))`, owner); err != nil {
		return false, "", fmt.Errorf("lock unchanged Library file join: %w", err)
	}
	settlement, err := q.GetSettledBookSourceForUpdate(ctx, sqlcgen.GetSettledBookSourceForUpdateParams{OwnerID: owner, ID: sourceID, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}
	if settlement.SourceContentRevisionID != revisionID || !settledSourceSignals(settlement).SettledForUnchangedLibraryFile() {
		return false, "", nil
	}
	superseded, err = completeLibraryFile(ctx, q, owner, bookID, file, revisionID)
	if err != nil {
		return false, "", err
	}
	if err := recordRevisionDocumentDigest(ctx, q, owner, revisionID, file.DocumentDigest, domain.DocumentDigestOriginLibraryFile); err != nil {
		return false, "", err
	}
	return true, superseded, tx.Commit(ctx)
}

// settledSourceSignals maps a locked evidence row to its typed signals. It is
// the same mapping Book detail uses, so a join and the Book detail that chose to
// compare agree on what settled means.
func settledSourceSignals(row sqlcgen.GetSettledBookSourceForUpdateRow) domain.AnalysisSignals {
	return analysisSignalsFromView(row.SourceID, row.SourceMediaType, row.SourceContentRevisionID,
		row.SourceContentSnapshotID, row.AnalysisStatus, row.AnalysisState, row.AnalysisRunID, "")
}

// completeLibraryFile replaces the Book's current Library file with file in the
// caller's transaction, naming the content revision the file belongs to. It
// records no Document digest: the import path already recorded the revision it
// created, and a joined digest belongs to the join path.
func completeLibraryFile(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, file domain.LibraryFile, revisionID string) (superseded string, err error) {
	superseded, err = q.DeleteCurrentLibraryFile(ctx, sqlcgen.DeleteCurrentLibraryFileParams{Owner: owner, Book: bookID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	rows, err := q.PromoteLibraryFile(ctx, sqlcgen.PromoteLibraryFileParams{Owner: owner, Book: bookID, ID: file.ID, Revision: uuidArg(revisionID)})
	if err != nil {
		return "", err
	}
	if rows == 0 {
		if err := q.InsertCurrentLibraryFile(ctx, sqlcgen.InsertCurrentLibraryFileParams{
			Owner: owner, Book: bookID, Sha256: file.SHA256, DocumentDigest: file.DocumentDigest, SizeBytes: file.Size,
			ReceivedAt: file.ReceivedAt, CalibreLibrary: file.CalibreLibraryID, Revision: uuidArg(revisionID),
		}); err != nil {
			return "", err
		}
	}
	return superseded, nil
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
