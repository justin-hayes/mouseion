// Package objectcleanup deletes object-store objects no database row references
// once they are past a grace period (ADR 0199 §5). It replaces the Library
// file push lock and its inline deletion; writers never delete an object
// inline, so a crash can leave an orphan for this sweep but never a reference
// to a missing object.
package objectcleanup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/riverqueue/river"
)

const (
	// SweepGracePeriod is how long an unreferenced object must have gone
	// unmodified before the sweep deletes it, measured from the object's
	// LastModified time. A PUT of an object, including a re-put of identical
	// content, refreshes LastModified, so the period starts when the
	// transaction that writes a reference wrote its object.
	//
	// 24 hours is longer than any transaction that writes a reference. A
	// push's transaction is one short HTTP request, and the longest job that
	// writes a reference is bounded by its job timeout (the analysis job's
	// 30-minute default, with acquisition, classical preparation and
	// translation bounded to 10 minutes or less). The same margin absorbs a
	// small clock difference between the web server and the S3-compatible
	// store.
	SweepGracePeriod = 24 * time.Hour

	// sweepInterval is how often the periodic sweep runs. Objects wait at
	// least SweepGracePeriod, so running every six hours bounds how long an
	// orphan survives past that to six hours without listing the bucket often.
	sweepInterval = 6 * time.Hour

	// sweepMaxAttempts lets River retry a run whose store or reference check
	// failed; deletions are idempotent and every deletion is verified
	// unreferenced first.
	sweepMaxAttempts = 3
)

// sweepPrefixes are the three prefixes of the one Mouseion bucket (ADR 0199 §4).
var sweepPrefixes = []string{
	objectstore.PrefixLibraryFiles,
	objectstore.PrefixSources,
	objectstore.PrefixCovers,
}

// SweepArgs asks for one sweep of unreferenced objects. It carries no state:
// the sweep lists every prefix and checks every candidate against the store.
type SweepArgs struct{}

// Kind names the job for River.
func (SweepArgs) Kind() string { return jobqueue.ObjectCleanupSweepKind }

// ReferenceChecker reports whether any database row references the full
// object key. *persistence.PostgresStore implements it; the sweep package
// declares the narrow read it needs.
type ReferenceChecker interface {
	ObjectReferenced(ctx context.Context, key string) (bool, error)
}

// SweepWorker deletes objects no row references once they are past the grace
// period. It is safe to run concurrently with pushes, generation and
// acquisition: it only deletes an object older than the grace period, which
// exceeds any transaction writing a reference, after checking that no row
// references it.
type SweepWorker struct {
	river.WorkerDefaults[SweepArgs]
	Objects    objectstore.Store
	References ReferenceChecker
	Clock      func() time.Time
}

// AddWorker registers the sweep worker and returns it.
func AddWorker(workers *river.Workers, objects objectstore.Store, references ReferenceChecker, clock func() time.Time) *SweepWorker {
	worker := &SweepWorker{Objects: objects, References: references, Clock: clock}
	river.AddWorker(workers, worker)
	return worker
}

// Work sweeps every prefix for unreferenced objects older than the grace
// period. A store or reference-check failure returns the error so River retries
// and the sweep stops deleting anything further in that run.
func (w *SweepWorker) Work(ctx context.Context, job *river.Job[SweepArgs]) error {
	if job == nil || w.Objects == nil || w.References == nil || w.Clock == nil {
		return errors.New("object cleanup: sweep worker is not configured")
	}
	return sweep(ctx, w.Objects, w.References, w.Clock())
}

// ObjectCleanupPeriodicJob is the River periodic job that sweeps unreferenced
// objects every six hours. RunOnStart runs one when a server becomes leader
// too, so objects orphaned while it was stopped or by a failed startup are
// cleaned promptly; startup backfills finish before River starts.
func ObjectCleanupPeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(sweepSchedule{}, func() (river.JobArgs, *river.InsertOpts) {
		return SweepArgs{}, &river.InsertOpts{
			Queue: jobqueue.ObjectCleanupQueue, MaxAttempts: sweepMaxAttempts,
		}
	}, &river.PeriodicJobOpts{ID: "unreferenced_object_sweep", RunOnStart: true})
}

// sweepSchedule runs the sweep at a fixed interval.
type sweepSchedule struct{}

func (sweepSchedule) Next(current time.Time) time.Time {
	return current.Add(sweepInterval)
}

// sweep lists every object under each prefix before deleting any of them, so a
// listing failure leaves the whole run untouched. An object is considered only
// when it is older than SweepGracePeriod (now.Sub(LastModified) > the grace
// period); a malformed key is skipped rather than deleted. An older object is
// checked against the database, re-checked for a refreshed last-modified time,
// and deleted only when no row references it and it is still older than the
// grace period. A reference-check, re-check or delete error stops the run
// before that object is touched.
func sweep(ctx context.Context, objects objectstore.Store, references ReferenceChecker, now time.Time) error {
	listed, err := listAll(ctx, objects)
	if err != nil {
		return err
	}
	for _, object := range listed {
		if err := sweepObject(ctx, objects, references, object, now); err != nil {
			return err
		}
	}
	return nil
}

// listAll reads every page under every prefix.
func listAll(ctx context.Context, objects objectstore.Store) ([]objectstore.Object, error) {
	listed := make([]objectstore.Object, 0)
	for _, prefix := range sweepPrefixes {
		prefixObjects, err := listPrefix(ctx, objects, prefix)
		if err != nil {
			return nil, fmt.Errorf("object cleanup: list %s: %w", prefix, err)
		}
		listed = append(listed, prefixObjects...)
	}
	return listed, nil
}

// sweepObject deletes one listed object when it is a valid key older than the
// grace period that no row references and that is still old on a fresh head.
func sweepObject(ctx context.Context, objects objectstore.Store, references ReferenceChecker, object objectstore.Object, now time.Time) error {
	if !validObjectKey(object.Key) || now.Sub(object.LastModified) <= SweepGracePeriod {
		return nil
	}
	referenced, err := references.ObjectReferenced(ctx, object.Key)
	if err != nil {
		return fmt.Errorf("object cleanup: check reference for %s: %w", object.Key, err)
	}
	if referenced {
		return nil
	}
	// The listing may be minutes old by the time every reference check has run.
	// Re-read the object's last-modified time before deleting it, so an object a
	// writer re-put (and will reference) after the listing is seen as young and
	// kept.
	fresh, err := objects.Head(ctx, object.Key)
	switch {
	case errors.Is(err, objectstore.ErrNotFound):
		return nil
	case err != nil:
		return fmt.Errorf("object cleanup: re-check %s: %w", object.Key, err)
	case now.Sub(fresh.LastModified) <= SweepGracePeriod:
		return nil
	}
	if err := objects.Delete(ctx, object.Key); err != nil && !errors.Is(err, objectstore.ErrNotFound) {
		return fmt.Errorf("object cleanup: delete %s: %w", object.Key, err)
	}
	return nil
}

// listPrefix reads every page under prefix.
func listPrefix(ctx context.Context, objects objectstore.Store, prefix string) ([]objectstore.Object, error) {
	var all []objectstore.Object
	cursor := ""
	for {
		page, err := objects.List(ctx, objectstore.ListRequest{Prefix: prefix, Cursor: cursor})
		if err != nil {
			return nil, err
		}
		all = append(all, page.Objects...)
		if page.NextCursor == "" {
			return all, nil
		}
		cursor = page.NextCursor
	}
}

// validObjectKey reports whether key is one of Mouseion's object keys: a known
// prefix followed by a lowercase hex SHA-256 (ADR 0199 §4). The sweep leaves
// any other key in place rather than guess at its owner.
func validObjectKey(key string) bool {
	for _, prefix := range sweepPrefixes {
		if suffix, ok := strings.CutPrefix(key, prefix); ok {
			return isLowerSHA256(suffix)
		}
	}
	return false
}

// isLowerSHA256 reports whether value is 64 lowercase hexadecimal characters.
func isLowerSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
