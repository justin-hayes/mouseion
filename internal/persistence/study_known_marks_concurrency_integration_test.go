//go:build integration

package persistence

import (
	"context"
	"sync"
	"testing"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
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
	t.Run("a concurrent recognition grade commits after the Undo", func(t *testing.T) {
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
	})

	t.Run("a concurrent Production grade is retained and a later-action Undo is refused", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
		owner, err := store.CreateUser(ctx, "known-mark-undo-production-lock")
		require.NoError(t, err)
		now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
		due := now.Add(-time.Hour)
		last := now.Add(-48 * time.Hour)
		seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
		seedStudyDueWord(t, ctx, store, owner.ID, "de", "buch", "word", "review", due, &last)
		buch := seededProgress(t, ctx, store, owner.ID, "buch")

		haus := domain.WordItem("de", "haus", "NOUN", "")
		marked, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, now)
		require.NoError(t, err)
		require.Equal(t, 1, marked.Count)

		// Hold buch's progress row so the Production grade acquires the action
		// lock first, then waits; the Undo waits behind it on the action lock.
		hold, err := store.Pool().Begin(ctx)
		require.NoError(t, err)
		cleanupIntegrationTx(t, hold)
		_, err = hold.Exec(ctx, `SELECT 1 FROM study_progress WHERE owner_id=$1 AND id=$2 FOR UPDATE`, owner.ID, buch.ID)
		require.NoError(t, err)

		productionDone := make(chan error, 1)
		go func() {
			productionDone <- store.RecordStudyProductionGrade(ctx, owner.ID, domain.StudyProductionGradeRecord{
				ProgressID: buch.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
				ReviewedAt: now.Add(30 * time.Minute), StudyDay: domain.StudyDay(now),
				After: domain.StudyMemory{
					State: domain.StudyStateReview, Due: now.Add(24 * time.Hour), Stability: 5,
					Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.Add(30 * time.Minute),
				},
			})
		}()
		waitForKnownMarkLockWaiter(t, ctx, store, 1)

		undoDone := make(chan error, 1)
		go func() {
			undoDone <- store.UndoStudyKnownMarkBatch(ctx, owner.ID, marked.ID, now.Add(time.Hour))
		}()
		waitForKnownMarkLockWaiter(t, ctx, store, 2)
		require.NoError(t, hold.Rollback(ctx))

		select {
		case productionErr := <-productionDone:
			require.NoError(t, productionErr, "the Production grade committed first and is retained")
		case <-time.After(10 * time.Second):
			t.Fatal("the Production grade did not finish after the progress lock was released")
		}
		select {
		case undoErr := <-undoDone:
			require.ErrorIs(t, undoErr, domain.ErrStudyStale, "the Production grade is a later Study action, so the Undo is refused")
		case <-time.After(10 * time.Second):
			t.Fatal("the Undo did not finish after the Production grade released the action lock")
		}
		stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
		require.NoError(t, err)
		require.Len(t, stored, 1, "the mark stands after the refused Undo")
		production, err := store.ListStudyProduction(ctx, owner.ID, "de")
		require.NoError(t, err)
		require.Len(t, production, 1, "the Production grade is retained")
		logs, err := store.ListStudyProductionReviewLog(ctx, owner.ID, production[0].ID)
		require.NoError(t, err)
		assert.Len(t, logs, 1)
	})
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

// A Production grade whose transaction started before a mark but acquires the
// language action lock after the mark still counts as a later Study action:
// its review log is stamped at write time under the lock, not at transaction
// start, so the mark's Undo is refused and the grade is retained (ADR 0206 §8).
func TestProductionGradeStartedBeforeMarkStillClosesMarkUndo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "known-mark-grade-before-mark")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	due := now.Add(-time.Hour)
	last := now.Add(-48 * time.Hour)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &last)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "buch", "word", "review", due, &last)
	buch := seededProgress(t, ctx, store, owner.ID, "buch")

	// Start the grade transaction first, so its transaction-start now() is
	// earlier than the mark's write time.
	gradeTx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	cleanupIntegrationTx(t, gradeTx)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	marked, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, now)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	// The grade acquires the language action lock after the mark committed and
	// writes through the same production path the store uses.
	q := sqlcgen.New(gradeTx)
	require.NoError(t, lockStudyActionScopeForProgressTx(ctx, q, owner.ID, buch.ID))
	day, err := studyDayDate(domain.StudyDay(now))
	require.NoError(t, err)
	require.NoError(t, recordStudyProductionGradeTx(ctx, q, owner.ID, domain.StudyProductionGradeRecord{
		ProgressID: buch.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: now.Add(30 * time.Minute), StudyDay: domain.StudyDay(now),
		After: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(24 * time.Hour), Stability: 5,
			Difficulty: 5, ScheduledDays: 1, Reps: 1, LastReview: now.Add(30 * time.Minute),
		},
	}, day))
	require.NoError(t, gradeTx.Commit(ctx))

	_, undoable, err := store.StudyKnownMarkBatchUndoable(ctx, owner.ID, marked.ID)
	require.NoError(t, err)
	assert.False(t, undoable, "the Production grade closed the mark's Undo even though its transaction started earlier")
	require.ErrorIs(t, store.UndoStudyKnownMarkBatch(ctx, owner.ID, marked.ID, now.Add(time.Hour)), domain.ErrStudyStale)

	stored, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, stored, 1, "the mark stands after the refused Undo")
	production, err := store.ListStudyProduction(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, production, 1, "the Production grade is retained")
	logs, err := store.ListStudyProductionReviewLog(ctx, owner.ID, production[0].ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1)
}
