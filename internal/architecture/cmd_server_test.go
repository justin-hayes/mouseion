package architecture

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCmdServerLinksNoTestInfrastructure enforces ADR 0184 §5: the test
// infrastructure packages exist to make tests short and shared, and none of
// them belongs in a shipped binary. The fixtures store joins them for §4's
// reason: a server wired to the in-memory store would lose learner data.
func TestCmdServerLinksNoTestInfrastructure(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/cmd/server"
	assertClosureExcludes(t, "§5", root, []string{
		"github.com/justin-hayes/mouseion/internal/fixtures",
		"github.com/justin-hayes/mouseion/internal/storecontract",
		"github.com/justin-hayes/mouseion/internal/testutil",
		"github.com/justin-hayes/mouseion/internal/testwrite",
		"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest",
	})
}

// TestImportChainFindsShortestPath pins the chain the failure output reports:
// the shortest route to the target, not any route the search happened to take.
func TestImportChainFindsShortestPath(t *testing.T) {
	graph := map[string][]string{
		"example/cmd":    {"example/app", "example/store"},
		"example/app":    {"example/long"},
		"example/long":   {"example/domain"},
		"example/store":  {"example/domain"},
		"example/domain": nil,
	}
	assert.Equal(t, []string{"example/cmd", "example/store", "example/domain"}, importChain(graph, "example/cmd", "example/domain"))
	assert.Nil(t, importChain(graph, "example/cmd", "example/missing"))
}

// TestImportChainReportsAllowedPath shows the reporter on a known allowed
// dependency: cmd/server reaches the domain, and every hop of the chain is a
// real import edge. It proves the failure output reads correctly before a
// forbidden package appears.
func TestImportChainReportsAllowedPath(t *testing.T) {
	const root = "github.com/justin-hayes/mouseion/cmd/server"
	const domain = "github.com/justin-hayes/mouseion/internal/domain"
	imports := dependencyImports(t, root)
	chain := importChain(imports, root, domain)
	require.NotEmpty(t, chain)
	assert.Equal(t, root, chain[0])
	assert.Equal(t, domain, chain[len(chain)-1])
	for i := range len(chain) - 1 {
		assert.Contains(t, imports[chain[i]], chain[i+1], "%s does not import %s", chain[i], chain[i+1])
	}
}
