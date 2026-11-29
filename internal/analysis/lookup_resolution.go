package analysis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// LookupResolutionQueue is the River queue of Lookup resolutions. Resolution
// reads a Book's whole text, so it never holds up analysis.
const LookupResolutionQueue = "lookup_resolution"

// LookupResolutionArgs queues the resolution of one Book's Lookups to the
// occurrences the learner selected (#2883). The job reads the Book's current
// analysis itself, so its result never depends on when it was queued.
type LookupResolutionArgs struct {
	OwnerID string `json:"owner_id" river:"unique"`
	BookID  string `json:"book_id" river:"unique"`
	// Revision is how many of the Book's Lookups were waiting and when the
	// latest arrived. It only keys uniqueness: a Lookup that arrives while a job
	// runs is a new key, so the running job, which may have read its Lookups
	// already, never absorbs it.
	Revision string `json:"revision" river:"unique"`
}

func (LookupResolutionArgs) Kind() string { return "resolve_book_lookups" }

// InsertOpts makes a resolution unique per Book and revision while it waits or
// runs, so a burst of Lookups or links is one job.
func (LookupResolutionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: LookupResolutionQueue, MaxAttempts: 10, UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveJobStates}}
}

// LookupResolutionWorker resolves a Book's Lookups. It is idempotent: a Lookup
// already resolved against the Book's current analysis is left alone, and a
// retry after a failure repeats only what was not stored.
type LookupResolutionWorker struct {
	river.WorkerDefaults[LookupResolutionArgs]
	Pool *pgxpool.Pool
}

func (w *LookupResolutionWorker) Work(ctx context.Context, job *river.Job[LookupResolutionArgs]) error {
	return persistence.ResolveBookLookups(ctx, w.Pool, job.Args.OwnerID, job.Args.BookID)
}

// EnqueueLookupResolution queues the resolution of the Books the owner's
// Document digests are linked to, when they have Lookups to resolve. A digest
// linked to no Book queues nothing: its Lookups wait for the link, which queues
// the resolution itself. It is cheap when there is nothing to do, so a progress
// push may call it.
func (s *Service) EnqueueLookupResolution(ctx context.Context, owner string, digests []string) (err error) {
	if s == nil || s.pool == nil || s.client == nil {
		return errors.New("analysis: Lookup resolution service is not configured")
	}
	if len(digests) == 0 {
		return nil
	}
	books, err := sqlcgen.New(s.pool).ListBooksWithLookupsToResolveOfDigests(ctx, sqlcgen.ListBooksWithLookupsToResolveOfDigestsParams{Owner: owner, Digests: digests})
	if err != nil {
		return fmt.Errorf("find the Books of Lookup documents: %w", err)
	}
	if len(books) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Lookup resolution scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	for _, book := range books {
		if _, err := s.client.InsertTx(ctx, tx, LookupResolutionArgs{OwnerID: owner, BookID: book.BookID, Revision: lookupResolutionRevision(book.Pending, book.Latest)}, nil); err != nil {
			return fmt.Errorf("enqueue Lookup resolution for Book %s: %w", book.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Lookup resolution scheduling: %w", err)
	}
	return nil
}

// EnqueueMissingLookupResolutions queues the resolution of every Book with a
// linked Lookup that has none against the Book's current analysis. It catches
// up what no hook queued: a link made by a push, or an enqueue lost to a crash
// after the link or the Lookups were stored. Repeating it is safe.
func (s *Service) EnqueueMissingLookupResolutions(ctx context.Context) (err error) {
	if s == nil || s.pool == nil || s.client == nil {
		return errors.New("analysis: Lookup resolution service is not configured")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Lookup resolution scheduling: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	books, err := sqlcgen.New(tx).ListBooksWithLookupsToResolve(ctx)
	if err != nil {
		return fmt.Errorf("find Books with Lookups to resolve: %w", err)
	}
	for _, book := range books {
		if _, err := s.client.InsertTx(ctx, tx, LookupResolutionArgs{OwnerID: book.OwnerID, BookID: book.BookID, Revision: lookupResolutionRevision(book.Pending, book.Latest)}, nil); err != nil {
			return fmt.Errorf("enqueue Lookup resolution for Book %s: %w", book.BookID, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Lookup resolution scheduling: %w", err)
	}
	return nil
}

// lookupResolutionRevision keys a queued resolution by what it was queued for.
func lookupResolutionRevision(pending int64, latest time.Time) string {
	return fmt.Sprintf("%d@%d", pending, latest.UnixNano())
}
