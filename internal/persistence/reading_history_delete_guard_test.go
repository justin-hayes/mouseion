package persistence

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Reading completion is append-only except for a Device taking its own
// Finished Book status back (spec #3109). The schema cascades completions when
// their Book or owner is deleted, so this checks the application's annotated
// queries, the only statements the store runs: exactly the withdrawal may
// delete a completion.
var readingHistoryDelete = regexp.MustCompile(`(?i)\bdelete\s+from\s+(?:public\.)?reading_history\b`)

func TestOnlyWithdrawalDeletesReadingHistory(t *testing.T) {
	sqlFiles, err := filepath.Glob(filepath.Join("..", "..", "sqlc", "queries", "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, sqlFiles)
	var deletions []string
	for _, path := range sqlFiles {
		content, err := os.ReadFile(filepath.Clean(path))
		require.NoError(t, err)
		for _, query := range annotationBlocks(string(content)) {
			if readingHistoryDelete.MatchString(query.body) {
				deletions = append(deletions, query.name)
			}
		}
	}
	assert.Equal(t, []string{"DeleteDeviceReadingCompletion"}, deletions, "withdrawal is the only deletion from Reading history")
}

type annotatedQuery struct {
	name string
	body string
}

// annotationBlocks splits an annotated query file into its queries, named by
// the `-- name: Name :mode` annotation that opens each one.
func annotationBlocks(content string) []annotatedQuery {
	blocks := strings.Split(content, "-- name: ")
	queries := make([]annotatedQuery, 0, len(blocks)-1)
	for _, block := range blocks[1:] {
		name, body, _ := strings.Cut(block, " ")
		queries = append(queries, annotatedQuery{name: name, body: body})
	}
	return queries
}
