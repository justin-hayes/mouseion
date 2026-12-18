//go:build integration

package analysis

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

// browseCountCandidateStallLockKey holds a rebuild's staged candidate INSERT
// until the test releases it. It is deliberately not the production publication
// fence key (hashtextextended(owner+":"+book, 193)), which the decision itself
// takes: the decision must be able to commit while the scan is stalled.
const browseCountCandidateStallLockKey int64 = 3325001

// TestBrowseCountsRebuildDiscardsCandidateWhenDecisionChangesDuringScan proves
// that a decision never waits for a Browse-count rebuild scan. The rebuild is
// parked in its staged candidate INSERT on a test-only advisory lock, so the
// decision commits with no rebuild running ahead of it, and the rebuild's
// publication fence then discards the candidate it scanned before that decision.
func TestBrowseCountsRebuildDiscardsCandidateWhenDecisionChangesDuringScan(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	deadline, ok := ctx.Deadline()
	require.True(t, ok)

	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "analysis store", store.Close)

	owner, err := store.CreateUser(ctx, "browse-count-decision-race")
	require.NoError(t, err)
	book, _ := makeCurrentAnalyzedBook(t, ctx, store, owner.ID)
	runID, corpusID := addCountableTagToken(t, ctx, pool, owner.ID, book.ID)
	var eligibleTokens int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens t JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.corpus_id=t.corpus_id AND s.sentence_ordinal=t.sentence_ordinal
		JOIN source_material_units u ON u.owner_id=$1 AND u.source_material_id=(SELECT source_material_id FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2) AND u.snapshot_id=(SELECT snapshot_id FROM analysis_runs WHERE owner_id=$1 AND id=$3) AND u.unit_id=s.unit_id
		WHERE t.owner_id=$1 AND t.analysis_run_id=$3 AND t.corpus_id=$4 AND t.language='de' AND t.upos IN ('NOUN','VERB','ADJ','ADV') AND t.dependency <> 'compound:prt'`, owner.ID, book.ID, runID, corpusID).Scan(&eligibleTokens))
	require.Equal(t, 1, eligibleTokens)

	// A dedicated connection, not a pooled one: a session-level advisory lock
	// cannot move between pool sessions.
	stall, err := pgx.Connect(ctx, url)
	require.NoError(t, err)
	dropCandidateStall := func(dropCtx context.Context) error {
		_, err := pool.Exec(dropCtx, `DROP TRIGGER IF EXISTS pause_browse_count_candidate ON vocabulary_browse_counts; DROP FUNCTION IF EXISTS pause_browse_count_candidate()`)
		return err
	}
	// Release the stall lock before dropping the trigger: DROP TRIGGER waits
	// for the INSERT the lock is holding, which ends only once the lock frees.
	// The bound keeps a wedged DROP from hanging the package.
	testutil.Cleanup(t, "Browse count candidate stall", func() error {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return errors.Join(stall.Close(cleanupCtx), dropCandidateStall(cleanupCtx))
	})
	_, err = stall.Exec(ctx, `SELECT pg_advisory_lock($1)`, browseCountCandidateStallLockKey)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION pause_browse_count_candidate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN NEW; END $$;
		CREATE TRIGGER pause_browse_count_candidate BEFORE INSERT ON vocabulary_browse_counts FOR EACH ROW EXECUTE FUNCTION pause_browse_count_candidate()`, browseCountCandidateStallLockKey))
	require.NoError(t, err)

	worker := newBrowseCountsRebuildWorker(store, fixedTriggerClock)
	result := make(chan error, 1)
	go func() {
		result <- worker.Work(ctx, &river.Job[BrowseCountsRebuildArgs]{Args: BrowseCountsRebuildArgs{OwnerID: owner.ID, BookID: book.ID, RunID: runID}})
	}()
	testutil.Eventually(t, time.Until(deadline), "the Browse rebuild to block in its staged candidate INSERT", func() (bool, string) {
		var blocked bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND state='active' AND wait_event_type='Lock' AND wait_event='advisory' AND query ILIKE '%INSERT INTO vocabulary_browse_counts%')`).Scan(&blocked))
		if !blocked {
			return false, "no Browse count INSERT is waiting on the advisory lock"
		}
		return true, ""
	})

	occurrences, err := store.ListLemmaReviewOccurrences(ctx, owner.ID, book.ID, "Tag")
	require.NoError(t, err)
	require.Len(t, occurrences, 1)
	decision := make(chan error, 1)
	go func() {
		decision <- store.PutLemmaDecisions(ctx, []domain.LemmaReviewDecision{{Occurrence: occurrences[0], CanonicalLemma: "tageszeit", NormalizationProfile: "german-post-1996", NormalizationVersion: "6"}})
	}()
	var decisionErr error
	select {
	case decisionErr = <-decision:
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		require.Fail(t, "the decision waited for the rebuild scan", "the test context expired while the decision was pending")
	}
	require.NoError(t, decisionErr)

	var unlocked bool
	require.NoError(t, stall.QueryRow(ctx, `SELECT pg_advisory_unlock($1)`, browseCountCandidateStallLockKey).Scan(&unlocked))
	require.True(t, unlocked, "the test holds the Browse count stall lock")
	require.ErrorIs(t, <-result, persistence.ErrBrowseCountDecisionsChanged, "the stale staged candidate must be discarded")

	require.NoError(t, dropCandidateStall(ctx))
	require.NoError(t, worker.Work(ctx, &river.Job[BrowseCountsRebuildArgs]{Args: BrowseCountsRebuildArgs{OwnerID: owner.ID, BookID: book.ID, RunID: runID}}))
	page, err := store.ListVocabularyBrowsePage(ctx, owner.ID, "de", domain.VocabularyBrowseQuery{CurrentBookID: book.ID, Page: 1})
	require.NoError(t, err)
	require.False(t, page.BrowseCountsUpdating)
	require.Len(t, page.Rows, 1)
	t.Run("the rebuilt page shows the decided lemma", func(t *testing.T) {
		require.Equal(t, "tageszeit", page.Rows[0].CanonicalLemma)
	})
	t.Run("the rebuilt page counts the single occurrence", func(t *testing.T) {
		require.Equal(t, int64(1), page.Rows[0].OccurrenceCount)
	})
}
