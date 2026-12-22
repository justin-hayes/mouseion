//go:build integration && sqlcvet

package persistence

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// sqlcVetBrokenQueries seeds one failure for each configured rule:
// VetSeedTypeMismatch compares a uuid column with an integer (sqlc/db-prepare)
// and VetSeedConflictTarget names a conflict target with no matching unique
// index (postgres-can-plan).
const sqlcVetBrokenQueries = `-- name: VetSeedTypeMismatch :many
SELECT id FROM books WHERE id = 5;

-- name: VetSeedConflictTarget :exec
INSERT INTO books (id, title) VALUES ($1, $2) ON CONFLICT (title) DO NOTHING;
`

func TestSQLQueriesPassVet(t *testing.T) {
	t.Parallel()
	sqlc := requireSQLC(t)
	databaseURL, _ := testutil.Postgres(t, t.Context(), Migrate)
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)

	output, err := runSQLCVet(t, sqlc, repo, databaseURL)
	require.NoError(t, err, "sqlc vet failed:\n%s", output)
}

func TestSQLVetRejectsBrokenQueries(t *testing.T) {
	t.Parallel()
	sqlc := requireSQLC(t)
	databaseURL, _ := testutil.Postgres(t, t.Context(), Migrate)
	repo, err := filepath.Abs("../..")
	require.NoError(t, err)

	temp := t.TempDir()
	copySQLCVetInputs(t, repo, temp)
	seed := filepath.Join(temp, "sqlc", "queries", "vet_seed.sql")
	require.NoError(t, os.WriteFile(seed, []byte(sqlcVetBrokenQueries), 0o600))

	output, err := runSQLCVet(t, sqlc, temp, databaseURL)
	require.Error(t, err, "sqlc vet accepted broken queries:\n%s", output)

	cases := []struct {
		name       string
		diagnostic string
		sqlstate   string
	}{
		{
			name:       "VetSeedTypeMismatch is reported by sqlc/db-prepare",
			diagnostic: "vet_seed.sql: VetSeedTypeMismatch: sqlc/db-prepare:",
			sqlstate:   "(SQLSTATE 42883)",
		},
		{
			name:       "VetSeedConflictTarget is reported by postgres-can-plan",
			diagnostic: "vet_seed.sql: VetSeedConflictTarget: postgres-can-plan:",
			sqlstate:   "(SQLSTATE 42P10)",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line, ok := findSQLCDiagnosticLine(output, tc.diagnostic)
			require.True(t, ok, "sqlc vet output has no line containing %q:\n%s", tc.diagnostic, output)
			require.Contains(t, line, tc.sqlstate, "sqlc vet output:\n%s", output)
		})
	}
}

func requireSQLC(t *testing.T) string {
	t.Helper()
	sqlc, err := exec.LookPath("sqlc")
	if err != nil {
		t.Fatalf("sqlc is not on PATH; run make sqlc-vet: %v", err)
	}
	return sqlc
}

func findSQLCDiagnosticLine(output, diagnostic string) (string, bool) {
	for line := range strings.SplitSeq(output, "\n") {
		if strings.Contains(line, diagnostic) {
			return line, true
		}
	}
	return "", false
}

func runSQLCVet(t *testing.T, sqlc, dir, databaseURL string) (string, error) {
	t.Helper()
	// sqlc is resolved from PATH, installed by the pinned mise toolchain.
	cmd := exec.CommandContext(t.Context(), sqlc, "vet")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "MOUSEION_SQLC_VET_DATABASE_URL="+databaseURL)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func copySQLCVetInputs(t *testing.T, repo, temp string) {
	t.Helper()
	config, err := os.ReadFile(filepath.Join(repo, "sqlc.yaml")) //nolint:gosec // path is the repository's committed sqlc configuration.
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(temp, "sqlc.yaml"), config, 0o600)) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, os.MkdirAll(filepath.Join(temp, "sqlc"), 0o750))
	require.NoError(t, os.CopyFS(filepath.Join(temp, "sqlc", "queries"), os.DirFS(filepath.Join(repo, "sqlc", "queries"))))
	require.NoError(t, os.CopyFS(filepath.Join(temp, "migrations"), os.DirFS(filepath.Join(repo, "migrations"))))
}
