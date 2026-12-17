package persistence

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// vocabularyEligibilityInputs are the domain declarations that decide which
// occurrences count as vocabulary, in the order their source is hashed.
var vocabularyEligibilityInputs = []string{
	"functionWords",
	"vocabularyPartsOfSpeech",
	"SeparablePrefixDependency",
	"OccurrenceEligible",
	"IsVocabularyStopword",
	"IsAdmissibleLemma",
	"IsLemma",
}

// These pin the eligibility inputs and builder version that were last reviewed
// together. A change to a domain eligibility declaration needs a
// VocabularyBrowseCountBuilderVersion bump (ADR 0087 Decision 4, ADR 0180
// Decision 2), so update the version and then this pin.
const (
	vocabularyEligibilityPinnedVersion = 8
	vocabularyEligibilityPinnedHash    = "ca51e90424747586e257569f016b9d6b8b5c0f613aa3b4b462c0d3bcc367fab0"
)

func TestVocabularyEligibilityChangesRequireBuilderVersionBump(t *testing.T) {
	hash := vocabularyEligibilityInputsHash(t, filepath.Join("..", "domain"))
	if VocabularyBrowseCountBuilderVersion != vocabularyEligibilityPinnedVersion {
		t.Fatalf("persistence.VocabularyBrowseCountBuilderVersion is %d but the eligibility pin was last reviewed at version %d (ADR 0087).\n"+
			"Update the pin in this test to (version %d, hash %q) and commit the reviewed version bump together with the pin.",
			VocabularyBrowseCountBuilderVersion, vocabularyEligibilityPinnedVersion, VocabularyBrowseCountBuilderVersion, hash)
	}
	if hash != vocabularyEligibilityPinnedHash {
		t.Fatalf("domain vocabulary eligibility inputs changed without bumping persistence.VocabularyBrowseCountBuilderVersion (ADR 0087 Decision 4).\n"+
			"Bump persistence.VocabularyBrowseCountBuilderVersion and then update the pin in this test to (version %d, hash %q).\n"+
			"New eligibility hash: %s",
			VocabularyBrowseCountBuilderVersion+1, hash, hash)
	}
}

func vocabularyEligibilityInputsHash(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	wanted := make(map[string]struct{}, len(vocabularyEligibilityInputs))
	for _, name := range vocabularyEligibilityInputs {
		wanted[name] = struct{}{}
	}
	found := make(map[string][]ast.Node, len(vocabularyEligibilityInputs))
	fset := token.NewFileSet()
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					var names []*ast.Ident
					switch s := spec.(type) {
					case *ast.ValueSpec:
						names = s.Names
					case *ast.TypeSpec:
						names = []*ast.Ident{s.Name}
					}
					for _, ident := range names {
						if _, ok := wanted[ident.Name]; !ok {
							continue
						}
						if len(d.Specs) == 1 {
							found[ident.Name] = append(found[ident.Name], d)
						} else {
							found[ident.Name] = append(found[ident.Name], spec)
						}
					}
				}
			case *ast.FuncDecl:
				if _, ok := wanted[d.Name.Name]; ok {
					found[d.Name.Name] = append(found[d.Name.Name], d)
				}
			}
		}
	}
	digest := sha256.New()
	for _, name := range vocabularyEligibilityInputs {
		nodes := found[name]
		require.Len(t, nodes, 1, "domain declaration %q must exist exactly once for the eligibility hash", name)
		var buf bytes.Buffer
		// A fresh FileSet makes source line positions unavailable, so go/format
		// renders canonically and a comment-only edit cannot shift line breaks.
		require.NoError(t, format.Node(&buf, token.NewFileSet(), nodes[0]))
		_, err := fmt.Fprintf(digest, "%s\n%s\n", name, buf.String())
		require.NoError(t, err)
	}
	return hex.EncodeToString(digest.Sum(nil))
}
