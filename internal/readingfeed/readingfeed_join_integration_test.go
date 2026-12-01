//go:build integration

package readingfeed_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

const joinRevision = "11111111-1111-4111-8111-111111111111"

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
	_, err := f.store.CompleteLibraryFile(f.ctx, f.owner, second, secondFile, joinRevision)
	require.NoError(t, err)
	time.Sleep(10 * time.Millisecond)
	_, err = f.store.CompleteLibraryFile(f.ctx, f.owner, first, firstFile, joinRevision)
	require.NoError(t, err)

	assert.Equal(t, []string{"Pushed first", "Pushed second"}, f.feed("/opds").titles())
}

func TestADirectlyInsertedCurrentFileBecomesCurrentNowAndKeepsItsReceiptTime(t *testing.T) {
	f := newFixture(t)
	id, pending := f.push("aa111111-2222-3333-4444-555555555555", "Replaced")
	pending.ID = "00000000-0000-0000-0000-000000000000" // a newer push replaced the pending row
	_, err := f.store.CompleteLibraryFile(f.ctx, f.owner, id, pending, joinRevision)
	require.NoError(t, err)

	var receivedKept, becameNow bool
	require.NoError(t, f.store.Pool().QueryRow(f.ctx, `SELECT received_at = $3, became_current_at > received_at
		FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`,
		f.owner, id, pending.ReceivedAt).Scan(&receivedKept, &becameNow))
	assert.True(t, receivedKept, "the original receipt time is kept")
	assert.True(t, becameNow, "it became current after it was received")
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
	assert.Equal(t, []string{"Newer receipt", "Older receipt"}, f.feed("/opds").titles())
}

func TestABookRestoredToReadingMovesToTheTopOfTheFeed(t *testing.T) {
	f := newFixture(t)
	const isbn = "978-feed-restore"
	restored, _ := f.seed(f.owner, bookSpec{title: "Restored", language: "de", disposition: "to_read", file: "current"})
	f.seed(f.owner, bookSpec{title: "Other", language: "de", disposition: "to_read", file: "current"})
	require.NoError(t, f.store.AddBookAlias(f.ctx, f.owner, restored, domain.AliasStrongBibliographic, "isbn", isbn))
	require.NoError(t, f.store.RemoveBookFromMyBooks(f.ctx, f.owner, restored))
	assert.Equal(t, []string{"Other"}, f.feed("/opds").titles())

	// Adding a Book that was removed activates its membership again.
	require.NoError(t, f.store.AddBookAlias(f.ctx, f.owner, restored, domain.AliasStrongBibliographic, "isbn", isbn))
	assert.Equal(t, []string{"Restored", "Other"}, f.feed("/opds").titles())
}
