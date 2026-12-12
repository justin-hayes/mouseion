package architecture

import "testing"

// TestFixturesStoreLinksNoDatabase enforces ADR 0184 §4: the in-memory
// fixtures store exists for the browser-acceptance harness, which ADR 0033
// says binds no PostgreSQL, so the store's own dependency closure must not
// contain persistence, gen/sqlc or pgx. The full fixture-server closure is
// issue #3833's scope: the web app, readingintent and study reach the
// database by design.
func TestFixturesStoreLinksNoDatabase(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/internal/fixtures"
	assertClosureExcludes(t, "§4", root, []string{
		"github.com/justin-hayes/mouseion/internal/persistence",
		"github.com/justin-hayes/mouseion/gen/sqlc",
		"github.com/jackc/pgx",
	})
}
