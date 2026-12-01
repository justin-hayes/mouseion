//go:build integration

package readingfeed_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// contentRevision records a content revision for a Library file to join.
// Completing a file records its Document digest with the revision's set, whose
// foreign key needs the revision to exist (ADR 0149).
func (f *fixture) contentRevision(identifier string) string {
	f.t.Helper()
	source, err := f.store.PutSourceMaterialWithExtractedUnits(f.ctx, domain.SourceMaterial{
		OwnerID: f.owner, Language: "de", SourceIdentifier: identifier,
		Title: identifier, MediaType: "application/epub+zip", Content: []byte("Haus."), FullText: "Haus.",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, "join"), Order: 0, SpineIndex: 0, ManifestID: "join",
		SourceHref: "join", ResolvedHref: "join", Text: "Haus.",
		EndOffset: 5, MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(f.t, err)
	return source.ContentRevisionID
}

// push sends one Calibre book through the real push path and returns its id
// and pending Library file.
func (f *fixture) push(uuid, title string) (string, domain.LibraryFile) {
	f.t.Helper()
	result, err := f.store.PushCalibreBook(f.ctx, domain.CalibrePushBook{
		OwnerID: f.owner, CalibreLibraryID: f.libraryOf(f.owner), CalibreUUID: uuid,
		Title: title, Author: "Goethe", Language: "de",
		File: domain.LibraryFile{SHA256: strings.Repeat(uuid[:2], 32), DocumentDigest: strings.Repeat("d", 32), Size: 10},
	})
	require.NoError(f.t, err)
	pending, err := f.store.GetPendingLibraryFile(f.ctx, f.owner, result.BookID)
	require.NoError(f.t, err)
	return result.BookID, pending
}

func TestABookPushedFirstButPreparedLastListsAboveOneThatBecameCurrentFirst(t *testing.T) {
	f := newFixture(t)
	first, firstFile := f.push("aa111111-2222-3333-4444-555555555555", "Pushed first")
	second, secondFile := f.push("bb111111-2222-3333-4444-555555555555", "Pushed second")
	_, err := f.store.CompleteLibraryFile(f.ctx, f.owner, second, secondFile, f.contentRevision("join-second"))
	require.NoError(t, err)
	// became_current_at is the transaction time, so the second completion is later.
	_, err = f.store.CompleteLibraryFile(f.ctx, f.owner, first, firstFile, f.contentRevision("join-first"))
	require.NoError(t, err)

	require.Equal(t, []string{"Pushed first", "Pushed second"}, f.feed("/opds").titles())
}

func TestALibraryFileWithoutBecameCurrentAtStillOrdersByItsReceiptTime(t *testing.T) {
	f := newFixture(t)
	spec := func(title string) bookSpec {
		return bookSpec{title: title, language: "de", disposition: "to_read", file: "current"}
	}
	older, _ := f.seed(f.owner, spec("Older receipt"))
	newer, _ := f.seed(f.owner, spec("Newer receipt"))
	// Activations run the other way, so ignoring the receipt time reverses the order.
	for id, times := range map[string][2]string{older: {"2025-06-01T00:00:00Z", "2026-01-01T00:00:00Z"}, newer: {"2025-01-01T00:00:00Z", "2026-02-01T00:00:00Z"}} {
		_, err := f.store.Pool().Exec(f.ctx, `UPDATE book_membership SET activated_at = $3::timestamptz WHERE owner_id = $1 AND book_id = $2`, f.owner, id, times[0])
		require.NoError(t, err)
		_, err = f.store.Pool().Exec(f.ctx, `UPDATE library_files SET received_at = $3::timestamptz, became_current_at = NULL WHERE owner_id = $1 AND book_id = $2`, f.owner, id, times[1])
		require.NoError(t, err)
	}
	require.Equal(t, []string{"Newer receipt", "Older receipt"}, f.feed("/opds").titles())
}

func TestABookRestoredToReadingMovesToTheTopOfTheFeed(t *testing.T) {
	f := newFixture(t)
	const isbn = "978-feed-restore"
	restored, _ := f.seed(f.owner, bookSpec{title: "Restored", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "Other", language: "de", disposition: "to_read", file: "current"})
	require.NoError(t, f.store.AddBookAlias(f.ctx, f.owner, restored, domain.AliasStrongBibliographic, "isbn", isbn))
	require.NoError(t, f.store.RemoveBookFromMyBooks(f.ctx, f.owner, restored))
	require.Equal(t, []string{"Other"}, f.feed("/opds").titles())

	// Adding a Book that was removed activates its membership again.
	require.NoError(t, f.store.AddBookAlias(f.ctx, f.owner, restored, domain.AliasStrongBibliographic, "isbn", isbn))
	require.Equal(t, []string{"Restored", "Other"}, f.feed("/opds").titles())
}
