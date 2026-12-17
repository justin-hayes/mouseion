// Package sourcerules enforces repository-wide source rules in tests.
package sourcerules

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
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/migrations"
)

// adrCitation is the decision that retires the tables this rule guards.
const adrCitation = "ADR 0136"

// reference is one source location that names a retired table.
type reference struct {
	file  string
	line  int
	table string
}

func (r reference) String() string {
	return fmt.Sprintf("%s:%d: names retired table %q (%s)", r.file, r.line, r.table, adrCitation)
}

// TestRepositoryHasNoRetiredTableReferences is the gate: no non-generated Go
// source or sqlc query may name a table the Study cutover retired (ADR 0136).
// Migration tests and the explicit allowlist in testExemptions are the only
// exceptions.
func TestRepositoryHasNoRetiredTableReferences(t *testing.T) {
	t.Parallel()

	retired, err := retiredTables(migrations.FS)
	require.NoError(t, err)
	references, err := scanRepository(repositoryRoot(t), retired)
	require.NoError(t, err)
	if len(references) > 0 {
		t.Fatalf("source names a table retired by the Study cutover:\n%s", describeReferences(references))
	}
}

// describeReferences renders the gate failure so it names each file, line,
// table and ADR.
func describeReferences(references []reference) string {
	lines := make([]string, 0, len(references))
	for _, ref := range references {
		lines = append(lines, "  "+ref.String())
	}
	return strings.Join(lines, "\n")
}

// TestRetiredTablesIncludeStudyCutover pins the acceptance set: the derived
// tables include known_vocabulary and the Prepared deck tables, and exclude a
// table that was dropped but later recreated.
func TestRetiredTablesIncludeStudyCutover(t *testing.T) {
	t.Parallel()

	retired, err := retiredTables(migrations.FS)
	require.NoError(t, err)

	for _, name := range []string{
		"known_vocabulary",
		"generated_vocabulary",
		"deck_preparations",
		"deck_preparation_runs",
		"deck_preparation_vocabulary",
		"deck_preparation_manifests",
		"deck_preparation_manifest_items",
		"deck_preparation_batch_chunks",
		"deck_preparation_batch_chunk_items",
		"deck_preparation_translation_outcomes",
		"custom_vocabulary_deck_preparations",
		"custom_vocabulary_deck_preparation_identities",
		"study_screening_not_yet",
	} {
		assert.True(t, retired[name], "%s is not in the retired set", name)
	}

	// Both names are dropped and then recreated by a later migration, so code
	// may still name them.
	for _, name := range []string{"book_covers", "reference_translations"} {
		assert.False(t, retired[name], "%s was recreated and is not retired", name)
	}
}

// TestRetiredTablesReplay checks the migration replay in isolation, including
// the ordering within one file and the temporary-table exclusions.
func TestRetiredTablesReplay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		files   map[string]string
		retired []string
		alive   []string
	}{
		{
			name: "dropped and recreated in a later migration is not retired",
			files: map[string]string{
				"000001_a.up.sql": "CREATE TABLE public.cards (id bigint);\n",
				"000002_b.up.sql": "DROP TABLE public.cards;\n",
				"000003_c.up.sql": "CREATE TABLE public.cards (id bigint);\n",
			},
			alive: []string{"cards"},
		},
		{
			name: "dropped and recreated in the same migration is not retired",
			files: map[string]string{
				"000001_a.up.sql": "DROP TABLE public.book_covers;\n" +
					"ALTER TABLE public.book_pushed_covers RENAME TO book_covers;\n",
			},
			retired: []string{"book_pushed_covers"},
			alive:   []string{"book_covers"},
		},
		{
			name: "renaming retires the old name and keeps the new one",
			files: map[string]string{
				"000001_a.up.sql": "CREATE TABLE public.old_name (id bigint);\n" +
					"ALTER TABLE public.old_name RENAME TO new_name;\n",
			},
			retired: []string{"old_name"},
			alive:   []string{"new_name"},
		},
		{
			name: "temporary tables are not real tables",
			files: map[string]string{
				"000001_a.up.sql": "CREATE TEMPORARY TABLE known_vocabulary_backfill_todo ON COMMIT DROP AS SELECT 1;\n" +
					"CREATE TEMP TABLE eligible_covers ON COMMIT DROP AS SELECT 1;\n" +
					"DROP TABLE IF EXISTS pg_temp.eligible_covers;\n",
			},
		},
		{
			name: "comments and string values do not create tables",
			files: map[string]string{
				"000001_a.up.sql": "-- DROP TABLE public.mentioned_in_comment;\n" +
					"INSERT INTO public.audit (note) VALUES ('DROP TABLE public.mentioned_in_value');\n",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			sqlFS := fstest.MapFS{}
			for name, contents := range tt.files {
				sqlFS[name] = &fstest.MapFile{Data: []byte(contents)}
			}
			retired, err := retiredTables(sqlFS)
			require.NoError(t, err)
			for _, name := range tt.retired {
				assert.True(t, retired[name], "%s should be retired", name)
			}
			for _, name := range tt.alive {
				assert.False(t, retired[name], "%s should still exist", name)
			}
		})
	}
}

// TestScanRepositoryFixtures checks the scan itself: SQL-identifier matches
// fail with a message naming the file, table and ADR, while longer identifiers,
// prose, generated files, migration tests, and the explicit test allowlist
// pass. A non-migration test that names a retired table does not pass.
func TestScanRepositoryFixtures(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	files := map[string]string{
		"bad/query.go":      "package bad\n\nconst query = \"SELECT count(id) FROM known_vocabulary\"\n",
		"bad/bare.go":       "package bad\n\nconst table = \"known_vocabulary\"\n",
		"bad/query_test.go": "package bad\n\nconst query = \"SELECT count(id) FROM known_vocabulary\"\n",
		"generated/query.go": "// Code generated by a test. DO NOT EDIT.\n\n" +
			"package generated\n\nconst query = \"SELECT count(id) FROM known_vocabulary\"\n",
		"internal/persistence/replay_migration_integration_test.go": "package persistence\n\n" +
			"const query = \"DROP TABLE public.known_vocabulary\"\n",
		"internal/sourcerules/retired_tables_test.go": "package sourcerules\n\n" +
			"const query = \"SELECT count(id) FROM known_vocabulary\"\n",
		"ok/longer.go": "package ok\n\n" +
			"const query = \"SELECT count(id) FROM known_vocabulary_backfill\"\n" +
			"const value = \"known_vocabulary_backfill\"\n",
		"ok/prose.go": "package ok\n\nconst message = \"the day's cards belong to their language\"\n",
		"sqlc/queries/query.sql": "-- the cards of every deck\n" +
			"SELECT id FROM known_vocabulary_backfill;\n" +
			"SELECT count(id) FROM known_vocabulary;\n",
	}
	for name, contents := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(contents), 0o600))
	}

	retired := map[string]bool{"known_vocabulary": true, "cards": true}
	references, err := scanRepository(root, retired)
	require.NoError(t, err)
	require.Len(t, references, 4)

	assert.Equal(t, "bad/bare.go", references[0].file)
	assert.Equal(t, "known_vocabulary", references[0].table)
	assert.Contains(t, references[0].String(), "bad/bare.go")
	assert.Contains(t, references[0].String(), "known_vocabulary")
	assert.Contains(t, references[0].String(), adrCitation)

	assert.Equal(t, "bad/query.go", references[1].file)
	assert.Equal(t, "bad/query_test.go", references[2].file)
	assert.Equal(t, "sqlc/queries/query.sql", references[3].file)
	assert.Equal(t, 3, references[3].line)
}

// TestScanRepositoryReportsErrors checks that malformed sources surface the
// error instead of passing silently.
func TestScanRepositoryReportsErrors(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "bad.go")
	require.NoError(t, os.WriteFile(path, []byte("package bad\n\nconst query = \"unterminated\n"), 0o600))

	_, err := scanRepository(root, map[string]bool{"cards": true})
	require.Error(t, err)
}

// retiredTables replays every up migration in filename order and returns the
// tables that were created and are no longer present. A rename counts as
// dropping the old name and creating the new one; temporary tables do not
// count. The set is derived at run time, so retiring another table needs no
// edit here.
func retiredTables(migrationFS fs.FS) (map[string]bool, error) {
	entries, err := fs.ReadDir(migrationFS, ".")
	if err != nil {
		return nil, err
	}

	alive := map[string]bool{}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".up.sql") {
			continue
		}
		contents, err := fs.ReadFile(migrationFS, entry.Name())
		if err != nil {
			return nil, err
		}
		events := migrationEvents(contents)
		sort.SliceStable(events, func(i, j int) bool { return events[i].offset < events[j].offset })
		for _, event := range events {
			switch event.kind {
			case migrationCreate:
				alive[event.table] = true
				seen[event.table] = true
			case migrationDrop:
				delete(alive, event.table)
				seen[event.table] = true
			case migrationRename:
				delete(alive, event.table)
				seen[event.table] = true
				alive[event.newName] = true
				seen[event.newName] = true
			}
		}
	}

	retired := make(map[string]bool, len(seen))
	for name := range seen {
		if !alive[name] {
			retired[name] = true
		}
	}
	return retired, nil
}

type migrationKind int

const (
	migrationCreate migrationKind = iota
	migrationDrop
	migrationRename
)

type migrationEvent struct {
	offset  int
	kind    migrationKind
	table   string
	newName string
}

var (
	createTableRE = regexp.MustCompile(`(?i)\bcreate\s+(?:(temporary|temp|unlogged)\s+)?table\s+(?:if\s+not\s+exists\s+)?(` + qualifiedName + `)`)
	dropTableRE   = regexp.MustCompile(`(?i)\bdrop\s+table\s+(?:if\s+exists\s+)?([^;]+)`)
	renameTableRE = regexp.MustCompile(`(?i)\balter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?(` + qualifiedName + `)\s+rename\s+to\s+(` + qualifiedName + `)`)
)

const qualifiedName = `(?:"?[a-z_][a-z0-9_]*"?\.)?"?[a-z_][a-z0-9_]*"?`

// migrationEvents extracts table-changing statements in their file order.
func migrationEvents(contents []byte) []migrationEvent {
	clean := stripSQLNoise(contents)
	var events []migrationEvent

	for _, match := range createTableRE.FindAllSubmatchIndex(clean, -1) {
		events = append(events, migrationEvent{
			offset: match[0],
			kind:   migrationCreate,
			table:  cleanName(string(clean[match[4]:match[5]])),
		})
		// A temporary table leaves no persistent object; drop the event unless
		// it is UNLOGGED, which is a real table.
		if match[2] < 0 {
			continue
		}
		if qualifier := string(clean[match[2]:match[3]]); strings.EqualFold(qualifier, "temporary") || strings.EqualFold(qualifier, "temp") {
			events = events[:len(events)-1]
		}
	}

	for _, match := range dropTableRE.FindAllSubmatchIndex(clean, -1) {
		for raw := range strings.SplitSeq(string(clean[match[2]:match[3]]), ",") {
			name, schema := splitName(raw)
			if name == "" || schema == "pg_temp" {
				continue
			}
			events = append(events, migrationEvent{offset: match[0], kind: migrationDrop, table: name})
		}
	}

	for _, match := range renameTableRE.FindAllSubmatchIndex(clean, -1) {
		oldName, _ := splitName(string(clean[match[2]:match[3]]))
		newName, _ := splitName(string(clean[match[4]:match[5]]))
		if oldName == "" || newName == "" {
			continue
		}
		events = append(events, migrationEvent{offset: match[0], kind: migrationRename, table: oldName, newName: newName})
	}

	return events
}

// cleanName normalizes a possibly qualified, possibly quoted table name.
func cleanName(raw string) string {
	name, _ := splitName(raw)
	return name
}

func splitName(raw string) (name, schema string) {
	raw = strings.TrimSpace(raw)
	for _, keyword := range []string{"cascade", "restrict"} {
		if len(raw) > len(keyword) && strings.EqualFold(raw[len(raw)-len(keyword):], keyword) {
			raw = strings.TrimSpace(raw[:len(raw)-len(keyword)])
		}
	}
	parts := strings.Split(raw, ".")
	name = strings.Trim(strings.TrimSpace(parts[len(parts)-1]), `"`)
	if len(parts) > 1 {
		schema = strings.Trim(strings.TrimSpace(parts[0]), `"`)
	}
	return name, schema
}

// stripSQLNoise blanks comments and single-quoted values while preserving byte
// offsets and newlines, so statements and their line numbers stay aligned.
func stripSQLNoise(src []byte) []byte {
	const (
		normal = iota
		lineComment
		blockComment
		singleQuote
		doubleQuote
	)

	out := make([]byte, len(src))
	copy(out, src)
	state := normal
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch state {
		case normal:
			switch {
			case c == '-' && i+1 < len(src) && src[i+1] == '-':
				out[i], out[i+1] = ' ', ' '
				i++
				state = lineComment
			case c == '/' && i+1 < len(src) && src[i+1] == '*':
				out[i], out[i+1] = ' ', ' '
				i++
				state = blockComment
			case c == '\'':
				out[i] = ' '
				state = singleQuote
			case c == '"':
				state = doubleQuote
			}
		case lineComment:
			if c == '\n' {
				state = normal
				continue
			}
			out[i] = ' '
		case blockComment:
			switch {
			case c == '*' && i+1 < len(src) && src[i+1] == '/':
				out[i], out[i+1] = ' ', ' '
				i++
				state = normal
			case c != '\n':
				out[i] = ' '
			}
		case singleQuote:
			switch {
			case c == '\'' && i+1 < len(src) && src[i+1] == '\'':
				out[i], out[i+1] = ' ', ' '
				i++
			case c == '\'':
				out[i] = ' '
				state = normal
			case c != '\n':
				out[i] = ' '
			}
		case doubleQuote:
			switch {
			case c == '"' && i+1 < len(src) && src[i+1] == '"':
				i++
			case c == '"':
				state = normal
			}
		}
	}
	return out
}

// Exemptions from the scan:
//   - Migration tests: the persistence integration tests replay a migration and
//     must name the tables it drops or renames, so isMigrationTest exempts
//     them by the explicit path and suffix below.
//   - The explicit test allowlist: testExemptions names each other test file
//     that may mention a retired table, with the reason. The scan covers test
//     files, because a test outside the migration suite can still put a retired
//     table back into a query.
//   - known_vocabulary_backfill: an omission reason stored as a value in
//     sqlc/queries/study_progress.sql, not a table. Identifier-boundary
//     matching keeps it out, like any longer identifier.
//
// retiredMatcher finds retired table names used as SQL identifiers.
type retiredMatcher struct {
	patterns map[string]*regexp.Regexp
}

// testExemptions lists the non-migration test files that may name a retired
// table, with the reason. Add a path only with a reason, or change the test.
var testExemptions = map[string]string{
	"internal/persistence/book_membership_test_helper_test.go":       "seeds a pre-cutover row for migration tests",
	"internal/persistence/catalogue_seed_test.go":                    "seeds pre-cutover rows for migration tests",
	"internal/persistence/current_reading_roles_integration_test.go": "seeds the retired current-reading row for migration tests",
	"internal/sourcerules/retired_tables_test.go":                    "the guard's own fixtures name retired tables to prove the scan",
	"internal/webapp/source_structure_update_test.go":                "asserts the page message omits the retired word decks, not a table",
}

// isMigrationTest reports the persistence integration tests that replay a
// migration. The suffix is the exemption's contract; a non-migration test with
// another name needs a testExemptions entry.
func isMigrationTest(relative string) bool {
	return strings.HasPrefix(relative, "internal/persistence/") &&
		strings.HasSuffix(relative, "_migration_integration_test.go")
}

// exemptTest reports whether a Go test file may name retired tables.
func exemptTest(relative string) bool {
	if !strings.HasSuffix(relative, "_test.go") {
		return false
	}
	if isMigrationTest(relative) {
		return true
	}
	_, ok := testExemptions[relative]
	return ok
}

func newRetiredMatcher(retired map[string]bool) retiredMatcher {
	m := retiredMatcher{patterns: make(map[string]*regexp.Regexp, len(retired))}
	for name := range retired {
		// The keyword and optional schema qualification put the name in SQL
		// context; the trailing class makes a longer identifier miss. The
		// `known_vocabulary_backfill` omission reason is a value, not a table,
		// so it is not matched inside a longer identifier either.
		m.patterns[name] = regexp.MustCompile(
			`(?i)\b(?:from|join|into|update|table|truncate|using|references)\s+` +
				`(?:only\s+)?(?:if\s+(?:not\s+)?exists\s+)?` +
				`(?:"?(?:public|pg_temp)"?\s*\.\s*)?"?` + regexp.QuoteMeta(name) +
				`"?(?:[^\w]|$)`)
	}
	return m
}

type tableMatch struct {
	name   string
	offset int
}

// matches returns each retired table named as an SQL identifier in text, sorted
// by offset. An exact identifier literal counts even without SQL syntax around
// it, for queries assembled from a table-name constant.
func (m retiredMatcher) matches(text string) []tableMatch {
	var found []tableMatch
	trimmed := strings.TrimSpace(text)
	for name, pattern := range m.patterns {
		if strings.EqualFold(trimmed, name) {
			found = append(found, tableMatch{name: name})
		}
		for _, loc := range pattern.FindAllStringIndex(text, -1) {
			found = append(found, tableMatch{name: name, offset: loc[0]})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].offset < found[j].offset })
	return found
}

// scanRepository walks root and reports retired-table references in
// non-generated Go files (tests included unless exemptTest allows them) and the
// sqlc query files.
func scanRepository(root string, retired map[string]bool) ([]reference, error) {
	matcher := newRetiredMatcher(retired)
	repoFS := os.DirFS(root)
	var references []reference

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

		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)

		switch {
		case strings.HasSuffix(relative, ".go"):
			// Migration tests and the explicit allowlist may name a retired
			// table; every other Go file, test or not, may not.
			if exemptTest(relative) {
				return nil
			}
			contents, err := fs.ReadFile(repoFS, relative)
			if err != nil {
				return err
			}
			if isGenerated(contents) {
				return nil
			}
			found, err := scanGoFile(relative, contents, matcher)
			if err != nil {
				return err
			}
			references = append(references, found...)
		case isSQLQuery(relative):
			contents, err := fs.ReadFile(repoFS, relative)
			if err != nil {
				return err
			}
			references = append(references, scanSQLFile(relative, contents, matcher)...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return references, nil
}

var generatedHeaderRE = regexp.MustCompile(`^// Code generated .* DO NOT EDIT\.$`)

func isGenerated(src []byte) bool {
	firstLine, _, _ := bytes.Cut(src, []byte("\n"))
	firstLine = bytes.TrimSuffix(firstLine, []byte("\r"))
	return generatedHeaderRE.Match(firstLine)
}

func isSQLQuery(relative string) bool {
	return strings.HasPrefix(relative, "sqlc/queries/") && strings.HasSuffix(relative, ".sql")
}

func scanGoFile(filename string, src []byte, matcher retiredMatcher) ([]reference, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}

	var references []reference
	var scanErr error
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			scanErr = err
			return false
		}
		for _, match := range matcher.matches(value) {
			references = append(references, reference{
				file:  filename,
				line:  fset.Position(literal.Pos()).Line,
				table: match.name,
			})
		}
		return true
	})
	if scanErr != nil {
		return nil, scanErr
	}
	return references, nil
}

func scanSQLFile(filename string, src []byte, matcher retiredMatcher) []reference {
	clean := stripSQLNoise(src)
	var references []reference
	for _, match := range matcher.matches(string(clean)) {
		line := 1 + strings.Count(string(clean[:match.offset]), "\n")
		references = append(references, reference{file: filename, line: line, table: match.name})
	}
	return references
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
