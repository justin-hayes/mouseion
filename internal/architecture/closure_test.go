package architecture

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

// dependencyImports runs go list -deps for a main package and returns every
// package in its closure with the import paths that package names directly.
// With no build tag set, the graph is what an ordinary build links.
func dependencyImports(t *testing.T, root string) map[string][]string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-json", root) //nolint:gosec // root is a package pattern fixed by the calling test, not input.
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go list -deps %s: %v\n%s", root, err, stderr.String())
	}
	imports := make(map[string][]string)
	decoder := json.NewDecoder(&stdout)
	for {
		var pkg struct {
			ImportPath string   `json:"ImportPath"`
			Imports    []string `json:"Imports"`
		}
		err := decoder.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("decode go list -deps %s output: %v", root, err)
		}
		imports[pkg.ImportPath] = pkg.Imports
	}
	if _, ok := imports[root]; !ok {
		t.Fatalf("go list -deps did not report the root package %s", root)
	}
	return imports
}

// importChain returns the shortest chain of imports from root to target, with
// root first and target last. It returns nil when no chain exists.
func importChain(imports map[string][]string, root, target string) []string {
	if root == target {
		return []string{root}
	}
	parent := map[string]string{root: ""}
	queue := []string{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		children := append([]string(nil), imports[current]...)
		sort.Strings(children)
		for _, child := range children {
			if _, seen := parent[child]; seen {
				continue
			}
			parent[child] = current
			if child == target {
				return pathTo(parent, root, target)
			}
			queue = append(queue, child)
		}
	}
	return nil
}

// pathTo walks the breadth-first search parents back from target to root and
// returns the chain in root-to-target order.
func pathTo(parent map[string]string, root, target string) []string {
	chain := []string{target}
	for current := target; current != root; current = parent[current] {
		chain = append(chain, parent[current])
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

// assertClosureExcludes fails when root's dependency closure contains a
// package matching one of forbidden. An entry matches its own path and any
// subpackage, so a module root covers the packages beneath it. Each failure
// names the forbidden package and the shortest import chain that reaches it,
// starting at the binary, cites ADR 0184 at adrSection, and closes with the
// sentence ADR 0184 §7 requires, so the edge that introduced the dependency is
// the first one to inspect.
func assertClosureExcludes(t *testing.T, adrSection, root string, forbidden []string) {
	t.Helper()
	assertGraphExcludes(t, dependencyImports(t, root), adrSection, root, forbidden)
}

// assertGraphExcludes checks the package graph that dependencyImports returns
// against forbidden. Callers that transform the graph, such as the fixture
// server's allowlist filter, share this core so the failure text is the same.
func assertGraphExcludes(t *testing.T, imports map[string][]string, adrSection, root string, forbidden []string) {
	t.Helper()
	for _, forbiddenPath := range forbidden {
		var shortest []string
		for dep := range imports {
			if !matchesPackage(dep, forbiddenPath) {
				continue
			}
			chain := importChain(imports, root, dep)
			if len(chain) == 0 {
				continue
			}
			if shortest == nil || shorterChain(chain, shortest) {
				shortest = chain
			}
		}
		if shortest != nil {
			t.Errorf("%s links forbidden package %s: %s (ADR 0184 %s). To add a package, amend ADR 0184.",
				root, shortest[len(shortest)-1], strings.Join(shortest, " -> "), adrSection)
		}
	}
}

// shorterChain reports whether a is a shorter chain than b, breaking ties on
// the joined path so the reported chain is stable across map iteration.
func shorterChain(a, b []string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return strings.Join(a, "\x00") < strings.Join(b, "\x00")
}

// matchesPackage reports whether path is pkg itself or a subpackage of it.
// The separator check keeps a path such as internal/fixturesextra from
// matching internal/fixtures.
func matchesPackage(path, pkg string) bool {
	return path == pkg || strings.HasPrefix(path, pkg+"/")
}
