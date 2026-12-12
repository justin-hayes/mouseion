package study

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeWithdrawnReviewer struct {
	owner, language string
	err             error
}

func (r *fakeWithdrawnReviewer) ReviewWithdrawnWords(_ context.Context, owner, language string) error {
	r.owner, r.language = owner, language
	return r.err
}

func TestWithdrawnReviewWorkerChecksTheJobsLearnerAndLanguage(t *testing.T) {
	t.Parallel()
	reviewer := &fakeWithdrawnReviewer{}
	worker := &WithdrawnReviewWorker{Reviewer: reviewer}

	require.NoError(t, worker.Work(t.Context(), &river.Job[WithdrawnReviewArgs]{Args: WithdrawnReviewArgs{OwnerID: "owner", Language: "de", Trigger: "1"}}))

	assert.Equal(t, "owner", reviewer.owner)
	assert.Equal(t, "de", reviewer.language)
}

func TestWithdrawnReviewWorkerReturnsTheReviewerErrorSoRiverRetries(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")
	worker := &WithdrawnReviewWorker{Reviewer: &fakeWithdrawnReviewer{err: failure}}

	err := worker.Work(t.Context(), &river.Job[WithdrawnReviewArgs]{Args: WithdrawnReviewArgs{OwnerID: "owner", Language: "de"}})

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

// withdrawnReviewStore is a planStore whose words' material lookups answer
// with a fixed error, so a test reaches the check's handling of a store
// answer without a database.
type withdrawnReviewStore struct {
	*planStore
	materialErr error
	listErr     error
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
	service := NewService(store, &recordingRiver{store: store.planStore})

	require.NoError(t, service.ReviewWithdrawnWords(t.Context(), "owner", "de"))

	assert.Empty(t, store.txs, "nothing changed, so no plan is queued")
}

func TestReviewWithdrawnWordsSkipsAWordAnotherRequestChanged(t *testing.T) {
	t.Parallel()
	store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{withdrawnWord("haus")}}, materialErr: domain.ErrNotFound}
	service := NewService(store, &recordingRiver{store: store.planStore})

	require.NoError(t, service.ReviewWithdrawnWords(t.Context(), "owner", "de"))

	assert.Empty(t, store.txs, "a word that is gone changes nothing")
}

func TestReviewWithdrawnWordsReturnsAStoreFailureSoRiverRetries(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")

	t.Run("listing the progress", func(t *testing.T) {
		t.Parallel()
		store := &withdrawnReviewStore{planStore: &planStore{}, listErr: failure}
		err := NewService(store, nil).ReviewWithdrawnWords(t.Context(), "owner", "de")
		assert.ErrorIs(t, err, failure)
	})
	t.Run("checking a word", func(t *testing.T) {
		t.Parallel()
		store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{withdrawnWord("haus")}}, materialErr: failure}
		err := NewService(store, nil).ReviewWithdrawnWords(t.Context(), "owner", "de")
		assert.ErrorIs(t, err, failure)
	})
}

func TestReviewWithdrawnWordsLeavesAnIdiomWithoutAnIndexAlone(t *testing.T) {
	t.Parallel()
	idiom := withdrawnWord("auf die nerven gehen")
	idiom.StudyItem = domain.IdiomItem("de", "auf die Nerven gehen")
	store := &withdrawnReviewStore{planStore: &planStore{progress: []domain.StudyProgress{idiom}}, materialErr: errors.New("an Idiom is not checked as a word")}

	require.NoError(t, NewService(store, nil).ReviewWithdrawnWords(t.Context(), "owner", "de"))

	assert.Empty(t, store.txs)
}

func TestEnqueueWithdrawnReviewTxQueuesNothingWithoutALanguage(t *testing.T) {
	t.Parallel()
	// A transaction nothing may be run on: any statement would panic.
	require.NoError(t, EnqueueWithdrawnReviewTx(t.Context(), &recordingTx{}, "owner", ""))
}
