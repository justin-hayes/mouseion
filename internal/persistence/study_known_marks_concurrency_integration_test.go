//go:build integration

package persistence

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitForKnownMarkLockWaiter waits until the test database has at least n
// sessions waiting on a lock, so a coordinated test knows a transaction has
// reached the lock it is meant to wait on before releasing its holder.
func waitForKnownMarkLockWaiter(t *testing.T, ctx context.Context, store *PostgresStore, n int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := store.Pool().QueryRow(ctx, `
SELECT count(*) FROM pg_locks l
  JOIN pg_stat_activity a ON a.pid = l.pid
 WHERE NOT l.granted AND a.datname = current_database()`).Scan(&waiting)
		return err == nil && waiting >= n
	}, 5*time.Second, 5*time.Millisecond, "expected %d transaction(s) waiting on a lock", n)
}

func seededProgress(t *testing.T, ctx context.Context, store *PostgresStore, owner, lemma string) domain.StudyProgress {
	t.Helper()
	progress, err := store.ListStudyProgress(ctx, owner, "de")
	require.NoError(t, err)
	for _, item := range progress {
		if item.CanonicalLemma == lemma {
			return item
		}
	}
	t.Fatalf("no Study progress for %s", lemma)
	return domain.StudyProgress{}
}

// The later-action check and the Undo reversal serialize with later Study
// actions for the learner and language: a grade that starts while an Undo is
// mid-transaction waits for the Undo's shared action lock rather than
// committing between its check and its reversal (ADR 0206 §8).
func TestUndoKnownMarkSerializesWithAConcurrentLaterGrade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "known-mark-undo-lock")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "buch", "word", "review", due, &last)
	hausProgress := seededProgress(t, ctx, store, owner.ID, "haus")
	buch := seededProgress(t, ctx, store, owner.ID, "buch")

	haus := domain.WordItem("de", "haus", "NOUN", "")
	marked, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, now)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	hold, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, hold)
	_, err = hold.Exec(ctx, `SELECT 1 FROM study_progress WHERE owner_id=$1 AND id=$2 FOR UPDATE`, owner.ID, hausProgress.ID)
	require.NoError(t, err)

	undoDone := make(chan error, 1)
	go func() {
		undoDone <- store.UndoStudyKnownMarkBatch(ctx, owner.ID, marked.ID, now.Add(time.Hour))
	}()
	waitForKnownMarkLockWaiter(t, ctx, store, 1)

	after := buch.Memory
	after.State = domain.StudyStateReview
	after.Due = now.Add(24 * time.Hour)
	after.LastReview = now.Add(30 * time.Minute)
	after.Reps++
	after.ScheduledDays = 1
	gradeDone := make(chan error, 1)
	go func() {
		gradeDone <- store.RecordStudyGrade(ctx, owner.ID, domain.StudyGradeRecord{
			ProgressID: buch.ID, ExpectedReps: buch.Memory.Reps, MaterialID: buch.MaterialID,
			Grade: domain.StudyGradeGotIt, ReviewedAt: now.Add(30 * time.Minute), StudyDay: domain.StudyDay(now), After: after,
		})
	}()
	waitForKnownMarkLockWaiter(t, ctx, store, 2)
	select {
	case gradeErr := <-gradeDone:
		t.Fatalf("the grade finished between the Undo's check and reversal: %v", gradeErr)
	default:
	}

	require.NoError(t, hold.Rollback(ctx))
	select {
	case undoErr := <-undoDone:
		require.NoError(t, undoErr, "the Undo saw no later action and reversed the mark")
	case <-time.After(10 * time.Second):
		t.Fatal("Undo did not finish after the progress lock was released")
	}
	select {
	case gradeErr := <-gradeDone:
		require.NoError(t, gradeErr, "the grade waited for the Undo and then committed")
	case <-time.After(10 * time.Second):
		t.Fatal("the grade did not finish after the Undo released the action lock")
	}
	stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, stored, "the Undo removed the mark")
	logs, err := store.ListStudyReviewLog(ctx, owner.ID, buch.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1, "the grade committed after the Undo")
}

// A concurrent Restore and Mark of one Discarded word cannot delete the new
// mark: the delete requires the row to be Discarded when it runs, so Restore
// finds nothing and the mark stands (ADR 0206 §§6, 11).
func TestConcurrentRestoreDoesNotDeleteAReplacementMark(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "restore-and-mark-race")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	progressID, materialID := seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
	discard, err := store.DiscardStudyItem(ctx, owner.ID, domain.StudyDiscardRecord{
		ProgressID: progressID, MaterialID: materialID, ExpectedReps: 1, DiscardedAt: now,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)

	hold, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, hold)
	_, err = hold.Exec(ctx, `SELECT 1 FROM study_discard WHERE owner_id=$1 AND id=$2 FOR UPDATE`, owner.ID, discard.ID)
	require.NoError(t, err)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	markDone := make(chan error, 1)
	go func() {
		_, markErr := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, now.Add(time.Hour))
		markDone <- markErr
	}()
	waitForKnownMarkLockWaiter(t, ctx, store, 1)

	restoreDone := make(chan error, 1)
	go func() {
		restoreDone <- store.RestoreStudyDiscard(ctx, owner.ID, discard.ID, now.Add(time.Hour))
	}()
	waitForKnownMarkLockWaiter(t, ctx, store, 2)
	require.NoError(t, hold.Rollback(ctx))

	require.NoError(t, <-markDone)
	require.ErrorIs(t, <-restoreDone, ErrNotFound, "the row was no longer a Discard when Restore deleted")
	stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, discard.ID, stored[0].ID)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition, "the replacement mark stands")
}

// Overlapping bulk Mark, Mark and Discard transactions take their progress and
// held-row locks in the same stable order and all finish without a deadlock
// (ADR 0206 §8).
func TestOverlappingKnownMarkWritesDoNotDeadlock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "known-mark-overlap")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	lemmas := []string{"eins", "zwei", "drei", "vier", "fuenf"}
	progress := map[string]domain.StudyProgress{}
	for _, lemma := range lemmas {
		seedStudyDueWord(t, ctx, store, owner.ID, "de", lemma, "word", "review", due, &last)
		progress[lemma] = seededProgress(t, ctx, store, owner.ID, lemma)
	}
	_, err = store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
	require.NoError(t, err)

	items := func(names ...string) []domain.StudyItem {
		out := make([]domain.StudyItem, 0, len(names))
		for _, name := range names {
			out = append(out, domain.WordItem("de", name, "NOUN", ""))
		}
		return out
	}
	opCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, 3)
	wg.Add(3)
	go func() {
		defer wg.Done()
		_, markErr := store.MarkStudyWordsKnown(opCtx, owner.ID, "de", items("eins", "zwei", "drei"), domain.StudyKnownMarkPage, now)
		errs <- markErr
	}()
	go func() {
		defer wg.Done()
		_, markErr := store.MarkStudyWordsKnown(opCtx, owner.ID, "de", items("drei", "zwei", "vier"), domain.StudyKnownMarkPage, now.Add(time.Second))
		errs <- markErr
	}()
	go func() {
		defer wg.Done()
		fuenf := progress["fuenf"]
		_, discardErr := store.DiscardStudyItem(opCtx, owner.ID, domain.StudyDiscardRecord{
			ProgressID: fuenf.ID, MaterialID: fuenf.MaterialID, ExpectedReps: fuenf.Memory.Reps, DiscardedAt: now.Add(2 * time.Second),
		})
		errs <- discardErr
	}()
	wg.Wait()
	close(errs)
	for opErr := range errs {
		require.NoError(t, opErr)
	}

	stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	dispositions := map[string]domain.StudyDiscardDisposition{}
	for _, row := range stored {
		dispositions[row.CanonicalLemma] = row.Disposition
	}
	for _, lemma := range []string{"eins", "zwei", "drei", "vier"} {
		assert.Equal(t, domain.StudyDiscardMarkedKnown, dispositions[lemma], lemma)
	}
	assert.Equal(t, domain.StudyDiscardDiscarded, dispositions["fuenf"])
}
