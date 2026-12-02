//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// currentReadingRoleBook reads the retired Current reading role directly. The
// role still exists until its own ticket, but GetCurrentReading now returns the
// reading state projection's answer instead.
func currentReadingRoleBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, language string) string {
	t.Helper()
	var book string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT COALESCE((SELECT book_id::text FROM primary_goals WHERE owner_id=$1 AND language=$2),'')`, owner, language).Scan(&book))
	return book
}

// seedCurrentReadingRole records the retired Current reading role for the Book,
// so the transitions that still act on it have a reading.
func seedCurrentReadingRole(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, bookID string) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,$2,$3) ON CONFLICT (owner_id,language) DO UPDATE SET book_id=EXCLUDED.book_id`, owner, language, bookID)
	require.NoError(t, err)
}
