package architecture

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sqlStatementText matches a string literal that is a SQL statement: the
// keyword must open the literal after any leading SQL comments are skipped, so
// prose that merely mentions "select" or "update" does not match. The ADR 0185
// §1 forms are SELECT … FROM, INSERT INTO, UPDATE … SET, DELETE FROM and
// WITH … AS (, plus a function-call SELECT such as
// SELECT pg_advisory_xact_lock($1).
// The keyword match is case-sensitive: the repository writes SQL keywords in
// upper case, and a plain sentence such as "Select a book from the list" must
// stay prose.
var sqlStatementText = regexp.MustCompile(`(?s)^(?:SELECT\b.*\bFROM\b|SELECT\s+[A-Za-z_][A-Za-z0-9_.]*\s*\(|INSERT\s+INTO\b|UPDATE\b.*\bSET\b|DELETE\s+FROM\b|WITH\b.*\bAS\s*\()`)

// sqlTextBody strips leading whitespace and SQL comments from a literal, so an
// advisory lock or a statement documented with a leading comment is still
// recognized.
func sqlTextBody(value string) string {
	body := strings.TrimSpace(value)
	for {
		switch {
		case strings.HasPrefix(body, "--"):
			nextLine := strings.IndexByte(body, '\n')
			if nextLine < 0 {
				return ""
			}
			body = strings.TrimSpace(body[nextLine+1:])
		case strings.HasPrefix(body, "/*"):
			end := strings.Index(body, "*/")
			if end < 0 {
				return ""
			}
			body = strings.TrimSpace(body[end+2:])
		default:
			return body
		}
	}
}

// sqlFinding is one SQL statement literal found in a source file.
type sqlFinding struct {
	file string
	line int
}

// exemptPrefixes are the directories ADR 0185 keeps outside the rule:
// persistence owns the PostgreSQL SQL, gen/ is generated, and the
// test-infrastructure packages ADR 0091 §5 names hold test SQL.
var exemptPrefixes = []string{
	"gen/",
	"internal/persistence/",
	"internal/storecontract/",
	"internal/testutil/",
	"internal/testwrite/",
	"internal/analyzer/analyzertest/",
}

// dictionaryPrefix is ADR 0185 §2's exemption: the dictionary Index reads a
// local, read-only SQLite artifact, a separate database sqlc cannot describe.
const dictionaryPrefix = "internal/dictionary/"

// sqlExemptPath reports whether a repository-relative slash path is outside
// the rule, either because it is a test, generated, persistence, test
// infrastructure or the dictionary's SQLite store.
func sqlExemptPath(relative string) bool {
	if strings.HasSuffix(relative, "_test.go") {
		return true
	}
	// ADR 0185 §2: the dictionary's local read-only SQLite index is not the
	// PostgreSQL schema, so persistence cannot own or type-check its SQL.
	if strings.HasPrefix(relative, dictionaryPrefix) {
		return true
	}
	for _, prefix := range exemptPrefixes {
		if strings.HasPrefix(relative, prefix) {
			return true
		}
	}
	return false
}

// sqlStatementFindings reports the SQL statement literals in one Go source
// file. A test, generated or exempt file yields none. Concatenated string
// constants are joined with a space before matching, so a statement split
// across literals is still found.
func sqlStatementFindings(filename string, src []byte) ([]sqlFinding, error) {
	if sqlExemptPath(filename) || isGeneratedSource(src) {
		return nil, nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, 0)
	if err != nil {
		return nil, err
	}
	var findings []sqlFinding
	ast.Inspect(file, func(node ast.Node) bool {
		switch expr := node.(type) {
		case *ast.BasicLit:
			if expr.Kind != token.STRING {
				return true
			}
			if value, ok := unquote(expr.Value); ok && sqlStatementText.MatchString(sqlTextBody(value)) {
				findings = append(findings, sqlFinding{file: filename, line: fset.Position(expr.Pos()).Line})
			}
		case *ast.BinaryExpr:
			if expr.Op != token.ADD {
				return true
			}
			if value, ok := concatenatedText(expr); ok && sqlStatementText.MatchString(sqlTextBody(value)) {
				findings = append(findings, sqlFinding{file: filename, line: fset.Position(expr.Pos()).Line})
			}
		}
		return true
	})
	return findings, nil
}

// concatenatedText joins the string constants of a + expression, using a space
// for an operand that is not constant so a statement split by interpolation is
// still recognizable.
func concatenatedText(expr ast.Expr) (string, bool) {
	var builder strings.Builder
	found := false
	var walk func(ast.Expr) bool
	walk = func(node ast.Expr) bool {
		switch e := node.(type) {
		case *ast.BasicLit:
			if e.Kind != token.STRING {
				builder.WriteString(" ")
				return true
			}
			value, ok := unquote(e.Value)
			if !ok {
				builder.WriteString(" ")
				return true
			}
			found = true
			builder.WriteString(value)
			return true
		case *ast.BinaryExpr:
			if e.Op != token.ADD {
				builder.WriteString(" ")
				return true
			}
			return walk(e.X) && walk(e.Y)
		case *ast.ParenExpr:
			return walk(e.X)
		default:
			builder.WriteString(" ")
			return true
		}
	}
	walk(expr)
	return builder.String(), found
}

func unquote(literal string) (string, bool) {
	value, err := strconv.Unquote(literal)
	return value, err == nil
}

// isGeneratedSource reports whether the standard generated-code header opens
// the file. make sqlc and make templ write it.
func isGeneratedSource(src []byte) bool {
	firstLine, _, _ := bytes.Cut(src, []byte("\n"))
	return strings.HasPrefix(strings.TrimSpace(string(firstLine)), "// Code generated") &&
		strings.Contains(string(firstLine), "DO NOT EDIT")
}

// TestNoSQLTextOutsidePersistence enforces ADR 0185 §1: SQL statement text
// lives only in persistence, apart from generated code, tests, test
// infrastructure and the dictionary's SQLite store.
func TestNoSQLTextOutsidePersistence(t *testing.T) {
	t.Parallel()
	root := repositoryRoot(t)
	repoFS := os.DirFS(root)
	var findings []sqlFinding
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".tmp", ".venv", "node_modules", "vendor":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if sqlExemptPath(relative) {
			return nil
		}
		src, err := fs.ReadFile(repoFS, relative)
		if err != nil {
			return err
		}
		found, err := sqlStatementFindings(relative, src)
		if err != nil {
			return fmt.Errorf("parse %s: %w", relative, err)
		}
		findings = append(findings, found...)
		return nil
	})
	require.NoError(t, err)
	for _, finding := range findings {
		t.Errorf("%s:%d contains SQL statement text (ADR 0185 §1). SQL belongs in a persistence sqlc query: add it under sqlc/queries/, wrap it with a method on *persistence.PostgresStore, and run make sqlc. A lock that cannot move may be a commented exemption here with its reason (ADR 0185 §1); a second database needs an amendment to ADR 0185 (§2).",
			finding.file, finding.line)
	}
}

// TestSQLStatementMatcher proves the rule on fixture snippets: each ADR 0185
// §1 statement form fails outside persistence, the same literal passes inside
// persistence, prose containing "select" passes, and the dictionary exemption
// holds.
func TestSQLStatementMatcher(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		filename  string
		source    string
		wantCount int
	}{
		{
			name:      "SELECT outside persistence fails",
			filename:  "internal/analysis/jobs.go",
			source:    "package analysis\nconst query = `SELECT id, owner_id FROM books`\n",
			wantCount: 1,
		},
		{
			name:     "the same SELECT inside persistence passes",
			filename: "internal/persistence/books.go",
			source:   "package persistence\nconst query = `SELECT id, owner_id FROM books`\n",
		},
		{
			name:     "prose containing select passes",
			filename: "internal/analysis/jobs.go",
			source:   "package analysis\nconst note = \"Use select to choose a row from the list.\"\n",
		},
		{
			name:     "prose opening with select passes",
			filename: "internal/analysis/jobs.go",
			source:   "package analysis\nconst note = \"Select a book from the list.\"\n",
		},
		{
			name:      "a leading line comment does not hide SELECT",
			filename:  "internal/analysis/jobs.go",
			source:    "package analysis\nconst query = `-- the owner lock\nSELECT id, owner_id FROM books`\n",
			wantCount: 1,
		},
		{
			name:      "a leading block comment does not hide SELECT",
			filename:  "internal/analysis/jobs.go",
			source:    "package analysis\nconst query = `/* lock the owner */\nSELECT id, owner_id FROM books`\n",
			wantCount: 1,
		},
		{
			name:      "a function-call SELECT fails",
			filename:  "internal/study/study.go",
			source:    "package study\nconst query = `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`\n",
			wantCount: 1,
		},
		{
			name:     "the dictionary SQLite exemption holds",
			filename: dictionaryPrefix + "index.go",
			source:   "package dictionary\nconst query = `SELECT value FROM metadata WHERE key = ?`\n",
		},
		{
			name:      "INSERT INTO fails",
			filename:  "internal/study/study.go",
			source:    "package study\nconst query = `INSERT INTO river_job (kind) VALUES ($1)`\n",
			wantCount: 1,
		},
		{
			name:      "UPDATE … SET fails",
			filename:  "internal/study/study.go",
			source:    "package study\nconst query = \"UPDATE river_job SET state = 'running'\"\n",
			wantCount: 1,
		},
		{
			name:      "DELETE FROM fails",
			filename:  "cmd/server/main.go",
			source:    "package main\nconst query = `DELETE FROM books WHERE id = $1`\n",
			wantCount: 1,
		},
		{
			name:      "WITH … AS ( fails",
			filename:  "internal/analysis/jobs.go",
			source:    "package analysis\nconst query = `WITH live AS (SELECT id FROM books) SELECT id FROM live`\n",
			wantCount: 1,
		},
		{
			name:      "concatenated statement fails",
			filename:  "internal/analysis/jobs.go",
			source:    "package analysis\nconst query = \"SELECT \" + columns + \" FROM books\"\n",
			wantCount: 1,
		},
		{
			name:     "test file is exempt",
			filename: "internal/analysis/jobs_test.go",
			source:   "package analysis\nconst query = `SELECT id FROM books`\n",
		},
		{
			name:     "generated file is exempt",
			filename: "internal/webapp/page_templ.go",
			source:   "// Code generated by templ - DO NOT EDIT.\n\npackage webapp\nconst query = `SELECT id FROM books`\n",
		},
		{
			name:      "parse error is reported",
			filename:  "internal/analysis/broken.go",
			source:    "package analysis\nconst query = ",
			wantCount: -1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			findings, err := sqlStatementFindings(tc.filename, []byte(tc.source))
			if tc.wantCount < 0 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Len(t, findings, tc.wantCount)
			for _, finding := range findings {
				assert.Equal(t, tc.filename, finding.file)
				assert.Positive(t, finding.line)
			}
		})
	}
}

// repositoryRoot finds the module root so the test never depends on the
// working directory it is launched from.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "no go.mod above the working directory")
		dir = parent
	}
}
