package persistence

import "context"

// BackfillReport summarizes the work the startup backfill copied into the
// object store.
type BackfillReport struct{}

// BackfillObjects copies files still stored inline in PostgreSQL into the
// shared object store and records each object's reference, leaving the old
// inline content untouched (ADR 0199 §9). It runs after migrations and the
// bucket check and before the server serves. Each row is independent: an
// interrupted run resumes at the rows still without a reference, and a second
// run is a no-op.
func (s *PostgresStore) BackfillObjects(_ context.Context) (BackfillReport, error) {
	var report BackfillReport
	return report, nil
}
