package main

import (
	"context"
	"fmt"
	"log"

	"github.com/justin-hayes/mouseion/internal/persistence"
)

// runStartupBackfill copies files that predate object storage into the bucket
// before the server serves requests or River runs jobs (ADR 0199 §9). It is
// the shared startup entry point: each ticket that moves a kind of file adds
// its idempotent, resumable step here. Every step runs after migrations and
// the bucket check, and leaves the legacy bytea columns and volume untouched
// so the previous release can still run against the same database.
func runStartupBackfill(ctx context.Context, store *persistence.PostgresStore) error {
	report, err := store.BackfillSourceContent(ctx)
	if err != nil {
		return fmt.Errorf("backfill source content: %w", err)
	}
	log.Printf("startup backfill: source materials copied=%d content revisions copied=%d",
		report.SourceMaterialsCopied, report.ContentRevisionsCopied)
	return nil
}
