//go:build integration

package testutil

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// PostgreSQL 19's pg_stat_statements records a statement's text without the
// leading `-- name: X :kind` comment sqlc puts first (16 kept it). Database
// work is attributed to statements by that name, so the name is recovered by
// matching the recorded text against the generated sqlc sources, ours and
// River's, on a form that ignores comments, literals, parameters, and spacing.

// riverDriverModule is the module whose generated queries are River's own.
const riverDriverModule = "github.com/riverqueue/river/riverdriver/riverpgxv5"

// splicedBacktick is how sqlc writes a backtick inside a raw-string query.
const splicedBacktick = "` + \"`\" + `"

var (
	namedQueryPattern = regexp.MustCompile("(?s)`-- name: (\\w+) :\\w+\\n(.*?)`")
	blockComments     = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComments      = regexp.MustCompile(`--[^\n]*`)
	stringLiterals    = regexp.MustCompile(`'(?:[^']|'')*'`)
	parameters        = regexp.MustCompile(`\$\d+`)
	placeholderLists  = regexp.MustCompile(`\(\s*\?(?:\s*,\s*\?)*\s*\)`)
	numbers           = regexp.MustCompile(`\b\d+(?:\.\d+)?\b|(?i:\b(?:true|false)\b)`)

	statementNamesOnce sync.Once
	statementNames     map[string]string
)

// statementShape reduces a statement to what pg_stat_statements keeps stable:
// comments, literals (booleans included), and parameters become placeholders,
// a list of placeholders collapses to one, and whitespace is collapsed.
func statementShape(query string) string {
	query = blockComments.ReplaceAllString(query, "")
	query = lineComments.ReplaceAllString(query, "")
	query = stringLiterals.ReplaceAllString(query, "?")
	query = parameters.ReplaceAllString(query, "?")
	query = numbers.ReplaceAllString(query, "?")
	query = strings.TrimRight(strings.Join(strings.Fields(query), " "), "; ")
	// PostgreSQL 19 folds a list of constants into one placeholder.
	return placeholderLists.ReplaceAllString(query, "(?)")
}

// statementName names a recorded statement: by its own marker when PostgreSQL
// kept one, otherwise by the generated query it matches. It is empty for a
// statement no generated source defines.
func statementName(query string) string {
	if name := markerName(query); name != "" {
		return name
	}
	statementNamesOnce.Do(loadStatementNames)
	return statementNames[statementShape(query)]
}

func loadStatementNames() {
	statementNames = map[string]string{}
	dirs := generatedQueryDirs()
	if len(dirs) < 2 {
		panic("testutil: cannot locate the generated sqlc sources (is the build using -trimpath, or is River's module missing from the module cache?)")
	}
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.sql.go"))
		if err != nil || len(files) == 0 {
			panic("testutil: no generated sqlc sources in " + dir)
		}
		for _, file := range files {
			content, err := os.ReadFile(file) //nolint:gosec // generated sources of this module and its pinned River driver
			if err != nil {
				continue
			}
			// A backtick inside a query splices as ` + "`" + `, which would end the
			// raw string early; only comments carry one, so any character will do.
			text := strings.ReplaceAll(string(content), splicedBacktick, "_")
			for _, match := range namedQueryPattern.FindAllStringSubmatch(text, -1) {
				statementNames[statementShape(match[2])] = match[1]
			}
		}
	}
}

// generatedQueryDirs are the directories holding the sqlc output: this
// module's gen/sqlc and the River driver's dbsqlc.
func generatedQueryDirs() []string {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		return nil
	}
	root := filepath.Join(filepath.Dir(here), "..", "..")
	dirs := []string{filepath.Join(root, "gen", "sqlc")}
	if river := riverDriverDir(root); river != "" {
		dirs = append(dirs, filepath.Join(river, "internal", "dbsqlc"))
	}
	return dirs
}

// riverDriverDir is the River driver's directory in the module cache, at the
// version go.mod in root requires; empty when it cannot be found.
func riverDriverDir(root string) string {
	goMod, err := os.ReadFile(filepath.Join(root, "go.mod")) //nolint:gosec // this module's own go.mod
	if err != nil {
		return ""
	}
	var version string
	for line := range strings.SplitSeq(string(goMod), "\n") {
		if fields := strings.Fields(line); len(fields) >= 2 && fields[0] == riverDriverModule {
			version = fields[1]
		}
	}
	if version == "" {
		return ""
	}
	cache := os.Getenv("GOMODCACHE")
	if cache == "" {
		gopath := os.Getenv("GOPATH")
		if gopath == "" {
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				return ""
			}
			gopath = filepath.Join(home, "go")
		}
		cache = filepath.Join(filepath.SplitList(gopath)[0], "pkg", "mod")
	}
	return filepath.Join(cache, riverDriverModule+"@"+version)
}
