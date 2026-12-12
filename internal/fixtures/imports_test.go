package fixtures

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFixturesDoNotImportPersistence keeps the fixtures store a peer of the
// PostgreSQL adapter rather than a wrapper around it: the contract types and
// sentinels both adapters share live in domain.
func TestFixturesDoNotImportPersistence(t *testing.T) {
	assertFixturesDoNotImport(t, "github.com/justin-hayes/mouseion/internal/persistence", true)
}

// TestFixturesDoNotImportAnalysis keeps the fixtures store a peer of the
// analysis service: the job and preparation value types both adapters serve
// live in domain (ADR 0184 §4).
func TestFixturesDoNotImportAnalysis(t *testing.T) {
	assertFixturesDoNotImport(t, "github.com/justin-hayes/mouseion/internal/analysis", false)
}

// assertFixturesDoNotImport fails when a file in the fixtures package imports
// banned. Test files are included only when includeTests is set.
func assertFixturesDoNotImport(t *testing.T, banned string, includeTests bool) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	fset := token.NewFileSet()
	for _, name := range files {
		if !includeTests && strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, spec := range file.Imports {
			path, err := strconv.Unquote(spec.Path.Value)
			require.NoError(t, err)
			assert.NotEqual(t, banned, path, "%s imports %s", name, banned)
		}
	}
}
