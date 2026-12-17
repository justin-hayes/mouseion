package architecture

import "testing"

// TestFixtureServerLinksNoDatabase enforces ADR 0184 §4: the browser-acceptance
// fixture server binds no PostgreSQL (ADR 0033), so cmd/fixtureserver's
// non-test dependency closure contains no persistence, gen/sqlc or pgx.
func TestFixtureServerLinksNoDatabase(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/cmd/fixtureserver"
	assertClosureExcludes(t, "§4", root, []string{
		"github.com/justin-hayes/mouseion/internal/persistence",
		"github.com/justin-hayes/mouseion/gen/sqlc",
		"github.com/jackc/pgx",
	})
}
