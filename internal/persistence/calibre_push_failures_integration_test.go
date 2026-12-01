//go:build integration

package persistence_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// pushFailureFixture is one owner with one Calibre library over its own
// database clone, so a test may break a table without touching another test.
type pushFailureFixture struct {
	store   *persistence.PostgresStore
	owner   string
	library string
}

func newPushFailureFixture(t *testing.T, ctx context.Context) pushFailureFixture {
	t.Helper()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner, err := store.CreateUser(ctx, "push-failures", false)
	require.NoError(t, err)
	library, err := store.CreateCalibreLibrary(ctx, owner.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)
	return pushFailureFixture{store: store, owner: owner.ID, library: library.ID}
}

// push sends the one Calibre book; sha is a two-character pattern repeated to
// a SHA-256.
func (f pushFailureFixture) push(ctx context.Context, title, sha string, asRead bool) (domain.CalibrePushResult, error) {
	return f.store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: f.owner, CalibreLibraryID: f.library, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: title, Author: "Goethe", Language: "de", AsRead: asRead,
		File: domain.LibraryFile{SHA256: strings.Repeat(sha, 32), DocumentDigest: strings.Repeat("d", 32), Size: 10},
	})
}

// failOn makes every operation on table fail, as a database failure would.
func (f pushFailureFixture) failOn(t *testing.T, ctx context.Context, table, operation string) {
	t.Helper()
	_, err := f.store.Pool().Exec(ctx, fmt.Sprintf(`
CREATE FUNCTION reject_%[1]s() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'simulated failure on %[1]s'; END $$;
CREATE TRIGGER reject_%[1]s BEFORE %[2]s ON %[1]s FOR EACH STATEMENT EXECUTE FUNCTION reject_%[1]s()`, table, operation))
	require.NoError(t, err)
}

// hide makes every read of table fail.
func (f pushFailureFixture) hide(t *testing.T, ctx context.Context, table string) {
	t.Helper()
	_, err := f.store.Pool().Exec(ctx, fmt.Sprintf(`ALTER TABLE %[1]s RENAME TO hidden_%[1]s`, table))
	require.NoError(t, err)
}

func TestPushingANewCalibreBookReportsEachWriteFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		table, operation string
		asRead           bool
	}{
		{"supported_languages", "INSERT", false},
		{"books", "INSERT", false},
		{"book_membership", "INSERT", false},
		{"book_dispositions", "INSERT", false},
		{"reading_history", "INSERT", true},
		{"book_aliases", "INSERT", false},
		{"library_files", "INSERT", false},
		{"book_push_provenance", "INSERT", false},
		{"calibre_libraries", "UPDATE", false},
	} {
		t.Run(tc.table, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			f := newPushFailureFixture(t, ctx)
			f.failOn(t, ctx, tc.table, tc.operation)

			_, err := f.push(ctx, "Faust", "aa", tc.asRead)
			require.ErrorContains(t, err, "simulated failure on "+tc.table)
		})
	}
}

func TestRepushingACalibreBookReportsEachFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// failTable fails failOperation on it; hideTable makes it unreadable.
		failTable, failOperation, hideTable string
		title, sha                          string
		remove, asRead                      bool
	}{
		{name: "dropping the pending file", title: "Faust", sha: "bb",
			failTable: "library_files", failOperation: "DELETE"},
		{name: "storing the new pending file", title: "Faust", sha: "bb",
			failTable: "library_files", failOperation: "INSERT"},
		{name: "reading the Library files", title: "Faust", sha: "aa",
			hideTable: "library_files"},
		{name: "updating the metadata", title: "Faust II", sha: "aa",
			failTable: "books", failOperation: "UPDATE"},
		{name: "recording the new language", title: "Faust II", sha: "aa",
			failTable: "supported_languages", failOperation: "INSERT"},
		{name: "reading the provenance", title: "Faust", sha: "aa",
			hideTable: "book_push_provenance"},
		{name: "recording the provenance", title: "Faust", sha: "aa",
			failTable: "book_push_provenance", failOperation: "INSERT"},
		{name: "touching the library", title: "Faust", sha: "aa",
			failTable: "calibre_libraries", failOperation: "UPDATE"},
		{name: "reading the membership", title: "Faust", sha: "aa",
			hideTable: "book_membership"},
		{name: "restoring the disposition", title: "Faust", sha: "aa", remove: true,
			failTable: "book_dispositions", failOperation: "INSERT"},
		{name: "restoring the membership", title: "Faust", sha: "aa", remove: true,
			failTable: "book_membership", failOperation: "INSERT"},
		{name: "restoring as read", title: "Faust", sha: "aa", remove: true, asRead: true,
			failTable: "reading_history", failOperation: "INSERT"},
		{name: "reading the alias", title: "Faust", sha: "aa",
			hideTable: "book_aliases"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			f := newPushFailureFixture(t, ctx)
			first, err := f.push(ctx, "Faust", "aa", false)
			require.NoError(t, err)
			if tc.remove {
				_, err := f.store.Pool().Exec(ctx, `UPDATE book_membership SET state = 'removed', removed_at = now() WHERE book_id = $1`, first.BookID)
				require.NoError(t, err)
			}
			if tc.hideTable != "" {
				f.hide(t, ctx, tc.hideTable)
			} else {
				f.failOn(t, ctx, tc.failTable, tc.failOperation)
			}

			_, err = f.push(ctx, tc.title, tc.sha, tc.asRead)
			require.Error(t, err)
		})
	}
}

func TestCalibrePushStoreReportsUnavailableDatabases(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	f := newPushFailureFixture(t, ctx)
	pushed, err := f.push(ctx, "Faust", "aa", false)
	require.NoError(t, err)
	pending, err := f.store.GetPendingLibraryFile(ctx, f.owner, pushed.BookID)
	require.NoError(t, err)

	_, err = f.store.PushCalibreBook(ctx, domain.CalibrePushBook{OwnerID: f.owner})
	require.ErrorContains(t, err, "incomplete")

	cancelled, stop := context.WithCancel(ctx)
	stop()
	_, err = f.push(cancelled, "Faust", "aa", false)
	require.Error(t, err)
	_, err = f.store.CompleteLibraryFile(cancelled, f.owner, pushed.BookID, pending, unknownRevision)
	require.Error(t, err)

	for _, operation := range []string{"DELETE", "UPDATE"} {
		t.Run("completing the file fails on "+operation, func(t *testing.T) {
			g := newPushFailureFixture(t, ctx)
			pushed, err := g.push(ctx, "Faust", "aa", false)
			require.NoError(t, err)
			pending, err := g.store.GetPendingLibraryFile(ctx, g.owner, pushed.BookID)
			require.NoError(t, err)
			g.failOn(t, ctx, "library_files", operation)

			_, err = g.store.CompleteLibraryFile(ctx, g.owner, pushed.BookID, pending, unknownRevision)
			require.ErrorContains(t, err, "simulated failure on library_files")
		})
	}

	t.Run("completing a replaced file fails on INSERT", func(t *testing.T) {
		g := newPushFailureFixture(t, ctx)
		pushed, err := g.push(ctx, "Faust", "aa", false)
		require.NoError(t, err)
		pending, err := g.store.GetPendingLibraryFile(ctx, g.owner, pushed.BookID)
		require.NoError(t, err)
		g.failOn(t, ctx, "library_files", "INSERT")
		pending.ID = "00000000-0000-0000-0000-000000000000"

		_, err = g.store.CompleteLibraryFile(ctx, g.owner, pushed.BookID, pending, unknownRevision)
		require.ErrorContains(t, err, "simulated failure on library_files")
	})

	t.Run("reading the provenance fails", func(t *testing.T) {
		g := newPushFailureFixture(t, ctx)
		g.hide(t, ctx, "book_push_provenance")

		_, _, err := g.store.BookPushProvenance(ctx, g.owner, pushed.BookID)
		require.Error(t, err)
	})
}

// unknownRevision is a well-formed content revision ID that names nothing; the
// simulated failure is raised before any reference to it is checked.
const unknownRevision = "00000000-0000-0000-0000-000000000001"
