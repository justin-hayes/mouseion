package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWithdrawnReviewer struct {
	owner, language string
	replan          bool
	err             error
}

func (r *fakeWithdrawnReviewer) ReviewWithdrawnWords(_ context.Context, owner, language string, replan bool) error {
	r.owner, r.language, r.replan = owner, language, replan
	return r.err
}

func TestWithdrawnReviewWorkerChecksTheJobsLearnerAndLanguage(t *testing.T) {
	t.Parallel()
	reviewer := &fakeWithdrawnReviewer{}
	worker := &WithdrawnReviewWorker{Reviewer: reviewer}

	job := &river.Job[WithdrawnReviewArgs]{JobRow: &rivertype.JobRow{Attempt: 1}, Args: WithdrawnReviewArgs{OwnerID: "owner", Language: "de", Trigger: "1"}}
	require.NoError(t, worker.Work(t.Context(), job))

	assert.Equal(t, "owner", reviewer.owner)
	assert.Equal(t, "de", reviewer.language)
	assert.False(t, reviewer.replan, "a first attempt plans only on a change")

	job.Attempt = 2
	require.NoError(t, worker.Work(t.Context(), job))
	assert.True(t, reviewer.replan, "a retry always plans")
}

func TestWithdrawnReviewWorkerReturnsTheReviewerErrorSoRiverRetries(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")
	worker := &WithdrawnReviewWorker{Reviewer: &fakeWithdrawnReviewer{err: failure}}

	err := worker.Work(t.Context(), &river.Job[WithdrawnReviewArgs]{JobRow: &rivertype.JobRow{}, Args: WithdrawnReviewArgs{OwnerID: "owner", Language: "de"}})

	assert.ErrorIs(t, err, failure)
}

func TestWithdrawnReviewWorkerWithoutAReviewerIsNotConfigured(t *testing.T) {
	t.Parallel()
	require.Error(t, (&WithdrawnReviewWorker{}).Work(t.Context(), &river.Job[WithdrawnReviewArgs]{}))
	require.Error(t, (&WithdrawnReviewWorker{Reviewer: &fakeWithdrawnReviewer{}}).Work(t.Context(), nil))
}

func TestAddWithdrawnReviewWorkerRegistersTheCheck(t *testing.T) {
	t.Parallel()
	workers := river.NewWorkers()

	worker := AddWithdrawnReviewWorker(workers)

	require.NotNil(t, worker)
	assert.Equal(t, "study_review_withdrawn", (WithdrawnReviewArgs{}).Kind())
}

// withdrawnReviewStore answers only the seams the withdrawn check exercises.
// The words' material lookups answer with a fixed error, so a test reaches the
// check's handling of a store answer without a database; every other seam
// fails loudly with its name.
type withdrawnReviewStore struct {
	unexercisedSeamStore
	planStore   *planStore
	materialErr error
	listErr     error
}

// unexercisedRiver fails a River insert a test does not exercise, naming the
// seam instead of dereferencing a nil client.
type unexercisedRiver struct{}

func (unexercisedRiver) Insert(context.Context, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	panic(unexercisedSeam("riverClient.Insert"))
}

func (unexercisedRiver) InsertTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	panic(unexercisedSeam("riverClient.InsertTx"))
}

func (unexercisedRiver) InsertManyTx(context.Context, pgx.Tx, []river.InsertManyParams) ([]*rivertype.JobInsertResult, error) {
	panic(unexercisedSeam("riverClient.InsertManyTx"))
}

// newWithdrawnReviewer builds the Service through its constructor over the
// seams the withdrawn check reads, with the lanes it does not exercise turned
// off. Unexercised seams fail with their name, so reaching one fails loudly.
func newWithdrawnReviewer(store *withdrawnReviewStore) *Service {
	return NewService(store, unexercisedRiver{}, testutil.NewManualClock(time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)).Func()).
		WithReviewContexts(false)
}

func (s *withdrawnReviewStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.planStore.ListStudyProgress(ctx, owner, language)
}

func (s *withdrawnReviewStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return domain.StudyMaterial{}, s.materialErr
}

func withdrawnWord(lemma string) domain.StudyProgress {
	return domain.StudyProgress{
		ID: "progress-" + lemma, StudyItem: domain.WordItem("de", lemma, "NOUN", ""),
		MaterialID: "material-" + lemma, Withdrawn: true,
	}
}

func TestReviewWithdrawnWordsLeavesAWordInStudyAlone(t *testing.T) {
	t.Parallel()
	inStudy := withdrawnWord("haus")
	inStudy.Withdrawn = false
	store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{inStudy}}, materialErr: errors.New("a word in study is not checked")}
	service := newWithdrawnReviewer(store)

	require.NoError(t, service.ReviewWithdrawnWords(t.Context(), "owner", "de", false))

	assert.Empty(t, store.planStore.txs, "nothing changed, so no plan is queued")
}

func TestReviewWithdrawnWordsSkipsAWordAnotherRequestChanged(t *testing.T) {
	t.Parallel()
	store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{withdrawnWord("haus")}}, materialErr: domain.ErrNotFound}
	service := newWithdrawnReviewer(store)

	require.NoError(t, service.ReviewWithdrawnWords(t.Context(), "owner", "de", false))

	assert.Empty(t, store.planStore.txs, "a word that is gone changes nothing")
}

func TestReviewWithdrawnWordsReturnsAStoreFailureSoRiverRetries(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")

	t.Run("listing the progress", func(t *testing.T) {
		t.Parallel()
		store := &withdrawnReviewStore{planStore: &planStore{}, listErr: failure}
		err := newWithdrawnReviewer(store).ReviewWithdrawnWords(t.Context(), "owner", "de", false)
		assert.ErrorIs(t, err, failure)
	})
	t.Run("checking a word", func(t *testing.T) {
		t.Parallel()
		store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{withdrawnWord("haus")}}, materialErr: failure}
		err := newWithdrawnReviewer(store).ReviewWithdrawnWords(t.Context(), "owner", "de", false)
		assert.ErrorIs(t, err, failure)
	})
}

func TestReviewWithdrawnWordsLeavesAnIdiomWithoutAnIndexAlone(t *testing.T) {
	t.Parallel()
	idiom := withdrawnWord("auf die nerven gehen")
	idiom.StudyItem = domain.IdiomItem("de", "auf die Nerven gehen")
	store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{idiom}}, materialErr: errors.New("an Idiom is not checked as a word")}

	require.NoError(t, newWithdrawnReviewer(store).ReviewWithdrawnWords(t.Context(), "owner", "de", false))

	assert.Empty(t, store.planStore.txs)
}

func TestEnqueueWithdrawnReviewTxQueuesNothingWithoutALanguage(t *testing.T) {
	t.Parallel()
	// A transaction nothing may be run on: any statement would panic.
	require.NoError(t, EnqueueWithdrawnReviewTx(t.Context(), nil, &recordingTx{}, "owner", "", func() time.Time { return time.Time{} }))
}

// failingTriggerStore fails the planner's advisory lock.
type failingTriggerStore struct{ err error }

func (s failingTriggerStore) LockStudyPlannerTriggerTx(context.Context, pgx.Tx, string, string) error {
	return s.err
}

func (s failingTriggerStore) WaitingStudyJobTx(context.Context, pgx.Tx, string, []string, string, string) (bool, error) {
	return false, nil
}

// A database failure taking the planner's lock is reported, never mistaken for
// a job that is not waiting.
func TestLockWaitingJobReportsALockFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	_, err := lockWaitingJob(t.Context(), failingTriggerStore{err: boom}, nil, "study_plan", "key", "owner", "de")
	require.ErrorIs(t, err, boom)
}
