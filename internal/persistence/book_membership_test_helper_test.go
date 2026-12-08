//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// insertLegacyActiveMembership seeds the active book_membership row a schema
// version before migration 143 requires. Callers decide whether their schema
// still has the table; from 143 on it is gone.
func insertLegacyActiveMembership(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, bookID string) {
	t.Helper()
	_, err := pool.Exec(ctx, `INSERT INTO book_membership(owner_id, book_id, state, activated_at) VALUES ($1, $2, 'active', now())`, owner, bookID)
	require.NoError(t, err)
}
