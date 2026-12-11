package testutil

import (
	"os"
	"strconv"
)

const defaultTestDatabaseURL = "postgres://postgres@localhost:5432/mouseion_test?sslmode=disable"

// disposableTestContainerEnv names the explicit opt-in to disposable-container
// mode. It is set only where the test PostgreSQL container dies with the run
// (CI); locally the named container is reused between runs, so its clones must
// still be dropped.
const disposableTestContainerEnv = "MOUSEION_TEST_DISPOSABLE_CONTAINER"

func externalDatabaseURL() (string, bool) {
	if databaseURL := os.Getenv("MOUSEION_TEST_DATABASE_URL"); databaseURL != "" {
		return databaseURL, true
	}
	return defaultTestDatabaseURL, false
}

// disposableTestContainer reports whether the test PostgreSQL container is
// thrown away at the end of the run, so per-test databases need not be dropped.
func disposableTestContainer() bool {
	disposable, err := strconv.ParseBool(os.Getenv(disposableTestContainerEnv))
	return err == nil && disposable
}
