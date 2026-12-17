package architecture

import "testing"

// TestFixturesStoreLinksNoDatabase enforces ADR 0184 §4: the in-memory
// fixtures store exists for the browser-acceptance harness, which ADR 0033
// says binds no PostgreSQL, so the store's own dependency closure must not
// contain persistence, gen/sqlc or pgx. TestFixtureServerLinksNoDatabase
// enforces the same rule for the full fixture-server closure, with a ratchet
// allowlist while issue #3833 moves its remaining edges out.
func TestFixturesStoreLinksNoDatabase(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/internal/fixtures"
	assertClosureExcludes(t, "§4", root, []string{
		"github.com/justin-hayes/mouseion/internal/persistence",
		"github.com/justin-hayes/mouseion/gen/sqlc",
		"github.com/jackc/pgx",
	})
}
