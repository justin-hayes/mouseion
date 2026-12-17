package architecture

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// importEdge is one directed package import edge, from the importing package
// to the package it imports.
type importEdge struct {
	from string
	to   string
}

// fixtureServerAllowlist records the package import edges that still pull
// database code into cmd/fixtureserver while issue #3833 moves them out
// (ADR 0184 §4). Edges are package-level: a second file in the same package
// does not fail while its edge is listed. Delete each entry in the ticket
// named on its line so the allowlist only shrinks; an entry whose edge
// disappears fails until it is deleted.
var fixtureServerAllowlist = []importEdge{
	{from: "github.com/justin-hayes/mouseion/internal/webapp", to: "github.com/justin-hayes/mouseion/internal/analysis"},        // removed by #4186
	{from: "github.com/justin-hayes/mouseion/internal/readingintent", to: "github.com/justin-hayes/mouseion/internal/analysis"}, // removed by #4187
	{from: "github.com/justin-hayes/mouseion/internal/webapp", to: "github.com/justin-hayes/mouseion/internal/study"},           // removed by #4188
	{from: "github.com/justin-hayes/mouseion/cmd/fixtureserver", to: "github.com/justin-hayes/mouseion/internal/study"},         // removed by #4188
}

// filterAllowlistedImports returns a copy of imports with each allowlisted
// edge removed. The original graph is left untouched.
func filterAllowlistedImports(imports map[string][]string, allowlist []importEdge) map[string][]string {
	allowed := make(map[importEdge]bool, len(allowlist))
	for _, edge := range allowlist {
		allowed[edge] = true
	}
	filtered := make(map[string][]string, len(imports))
	for pkg, children := range imports {
		var kept []string
		for _, child := range children {
			if allowed[importEdge{from: pkg, to: child}] {
				continue
			}
			kept = append(kept, child)
		}
		filtered[pkg] = kept
	}
	return filtered
}

// staleAllowlistedEdges returns the allowlisted edges whose direct import is
// absent from the graph. An entry is stale when from is not in the closure or
// does not import to directly.
func staleAllowlistedEdges(imports map[string][]string, allowlist []importEdge) []importEdge {
	var stale []importEdge
	for _, edge := range allowlist {
		children, ok := imports[edge.from]
		if !ok || !slices.Contains(children, edge.to) {
			stale = append(stale, edge)
		}
	}
	return stale
}

// assertAllowlistNotStale fails for each allowlisted edge whose direct import
// is absent from imports, so a removed edge cannot leave a stale entry behind.
// The fix is deleting the entry, so the message cites ADR 0184 §4 without the
// §7 amendment sentence.
func assertAllowlistNotStale(t *testing.T, imports map[string][]string, root string, allowlist []importEdge) {
	t.Helper()
	for _, edge := range staleAllowlistedEdges(imports, allowlist) {
		t.Errorf("allowlisted edge %s -> %s no longer exists in %s's closure; delete its entry (ADR 0184 §4)",
			edge.from, edge.to, root)
	}
}

// TestFixtureServerLinksNoDatabase enforces ADR 0184 §4: the browser-acceptance
// fixture server binds no PostgreSQL (ADR 0033), so cmd/fixtureserver's
// non-test dependency closure contains no persistence, gen/sqlc or pgx. The
// allowlist names each import edge that still reaches them while issue #3833
// moves them out; any other path fails, and an entry whose edge disappears
// fails until it is deleted.
func TestFixtureServerLinksNoDatabase(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/cmd/fixtureserver"
	imports := dependencyImports(t, root)
	assertAllowlistNotStale(t, imports, root, fixtureServerAllowlist)
	assertGraphExcludes(t, filterAllowlistedImports(imports, fixtureServerAllowlist), "§4", root, []string{
		"github.com/justin-hayes/mouseion/internal/persistence",
		"github.com/justin-hayes/mouseion/gen/sqlc",
		"github.com/jackc/pgx",
	})
}

// TestAllowlistFiltersAndDetectsStaleEdges pins the ratchet's matching rules
// on a small graph: a path into a forbidden package crossing an allowlisted
// edge passes, a second path avoiding the allowlisted edge is still reported,
// an edge absent from the graph is stale, and an empty allowlist filters
// nothing and is never stale.
func TestAllowlistFiltersAndDetectsStaleEdges(t *testing.T) {
	graph := map[string][]string{
		"example/cmd":      {"example/web"},
		"example/web":      {"example/analysis"},
		"example/analysis": {"example/persistence"},
	}
	allowed := []importEdge{{from: "example/web", to: "example/analysis"}}

	assert.Empty(t, staleAllowlistedEdges(graph, allowed))
	filtered := filterAllowlistedImports(graph, allowed)
	assert.Nil(t, importChain(filtered, "example/cmd", "example/persistence"))
	assert.Equal(t, []string{"example/analysis"}, graph["example/web"], "filter must not mutate the input graph")

	graph["example/cmd"] = []string{"example/web", "example/shortcut"}
	graph["example/shortcut"] = []string{"example/persistence"}
	filtered = filterAllowlistedImports(graph, allowed)
	assert.Equal(t, []string{"example/cmd", "example/shortcut", "example/persistence"},
		importChain(filtered, "example/cmd", "example/persistence"))

	stale := staleAllowlistedEdges(map[string][]string{"example/cmd": {"example/web"}}, allowed)
	assert.Equal(t, allowed, stale)

	assert.Equal(t, graph, filterAllowlistedImports(graph, nil))
	assert.Empty(t, staleAllowlistedEdges(graph, nil))
}
