package persistence

import (
	"context"
	"fmt"
	"log"

	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// BackfillObjects copies stored files that still live outside the object store
// into it before the web server serves, after migrations and the bucket check
// (ADR 0199 §9). It is idempotent and safe to retry: each file is written only
// when its object is missing, so an interrupted run resumes on the next start.
// It leaves the Library file volume untouched, and every existing object is
// skipped.
func BackfillObjects(ctx context.Context, objects objectstore.Store, libraryDir string) error {
	result, err := libraryfile.BackfillVolume(ctx, libraryfile.NewStore(objects), libraryDir)
	if err != nil {
		return fmt.Errorf("backfill Library files from %s: %w", libraryDir, err)
	}
	log.Printf("startup backfill: Library files copied=%d skipped=%d", result.Copied, result.Skipped)
	return nil
}
