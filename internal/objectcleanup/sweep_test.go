package objectcleanup

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeReferences is an in-memory ReferenceChecker that records each key it
// checked and can fail a chosen key.
type fakeReferences struct {
	mu      sync.Mutex
	refs    map[string]bool
	failKey string
	failErr error
	checked []string
}

func (f *fakeReferences) ObjectReferenced(_ context.Context, key string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checked = append(f.checked, key)
	if f.failErr != nil && key == f.failKey {
		return false, f.failErr
	}
	return f.refs[key], nil
}

func (f *fakeReferences) wasChecked(key string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.checked, key)
}

// failingStore delegates to a store and injects list or delete errors for a
// chosen prefix or key.
type failingStore struct {
	objectstore.Store
	listErrPrefix string
	listErr       error
	headErrKey    string
	headErr       error
	deleteErrKey  string
	deleteErr     error
	deleteMissing bool
	deletes       int
}

func (s *failingStore) List(ctx context.Context, request objectstore.ListRequest) (objectstore.ListPage, error) {
	if s.listErr != nil && request.Prefix == s.listErrPrefix {
		return objectstore.ListPage{}, s.listErr
	}
	return s.Store.List(ctx, request)
}

func (s *failingStore) Head(ctx context.Context, key string) (objectstore.Object, error) {
	if s.headErr != nil && key == s.headErrKey {
		return objectstore.Object{}, s.headErr
	}
	return s.Store.Head(ctx, key)
}

func (s *failingStore) Delete(ctx context.Context, key string) error {
	s.deletes++
	if s.deleteErr != nil && key == s.deleteErrKey {
		return s.deleteErr
	}
	if s.deleteMissing {
		return objectstore.ErrNotFound
	}
	return s.Store.Delete(ctx, key)
}

func objectKey(prefix, hex string) string {
	return prefix + hex
}

const epubBytes = "same library file bytes"

var (
	hexA = strings.Repeat("a", 64)
	hexB = strings.Repeat("b", 64)
	hexC = strings.Repeat("c", 64)
)

func TestSweepDeletesOldUnreferencedAndKeepsReferencedAndYoungForEachPrefix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := t0
	fake := objectstoretest.NewFake(func() time.Time { return now })
	refs := &fakeReferences{refs: map[string]bool{}}

	oldUnreferenced := make([]string, 0, len(sweepPrefixes))
	oldReferenced := make([]string, 0, len(sweepPrefixes))
	youngUnreferenced := make([]string, 0, len(sweepPrefixes))
	malformed := make([]string, 0, len(sweepPrefixes))
	for i, prefix := range sweepPrefixes {
		for _, tc := range []struct {
			key  string
			refs bool
			into *[]string
		}{
			{key: objectKey(prefix, hexA), refs: false, into: &oldUnreferenced},
			{key: objectKey(prefix, hexB), refs: true, into: &oldReferenced},
		} {
			require.NoError(t, fake.Put(ctx, tc.key, []byte("old "+prefix)))
			if tc.refs {
				refs.refs[tc.key] = true
			}
			*tc.into = append(*tc.into, tc.key)
		}
		malformed = append(malformed, prefix+[]string{"not-a-hash", "A" + strings.Repeat("0", 63), hexC + "x"}[i%3])
	}
	now = t0.Add(SweepGracePeriod + time.Second)
	for _, prefix := range sweepPrefixes {
		key := objectKey(prefix, hexC)
		require.NoError(t, fake.Put(ctx, key, []byte("young "+prefix)))
		youngUnreferenced = append(youngUnreferenced, key)
	}
	for _, key := range malformed {
		require.NoError(t, fake.Put(ctx, key, []byte("malformed")))
	}

	require.NoError(t, sweep(ctx, fake, refs, now))

	for _, key := range oldUnreferenced {
		_, err := fake.Head(ctx, key)
		require.ErrorIs(t, err, objectstore.ErrNotFound, "old unreferenced %s is deleted", key)
	}
	for _, key := range oldReferenced {
		_, err := fake.Head(ctx, key)
		require.NoError(t, err, "referenced %s is kept", key)
		assert.True(t, refs.wasChecked(key), "an old object is checked before deletion")
	}
	for _, key := range youngUnreferenced {
		_, err := fake.Head(ctx, key)
		require.NoError(t, err, "young unreferenced %s is kept", key)
		assert.False(t, refs.wasChecked(key), "a young object is not even checked")
	}
	for _, key := range malformed {
		_, err := fake.Head(ctx, key)
		require.NoError(t, err, "malformed key %s is left alone", key)
		assert.False(t, refs.wasChecked(key), "a malformed key is not checked")
	}
}

func TestSweepKeepsAnObjectAtTheGraceBoundary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	key := objectKey(objectstore.PrefixCovers, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("boundary")))
	refs := &fakeReferences{refs: map[string]bool{}}

	require.NoError(t, sweep(ctx, fake, refs, t0.Add(SweepGracePeriod)))

	_, err := fake.Head(ctx, key)
	require.NoError(t, err, "an object exactly at the grace boundary is kept")
	assert.False(t, refs.wasChecked(key))
}

// A writer may reuse an existing content-addressed object: the PUT refreshes
// LastModified (as S3 does), so the sweep treats the reused object as young
// even if an earlier orphan of the same key was already old.
func TestSweepTreatsARePutObjectAsYoung(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := t0
	fake := objectstoretest.NewFake(func() time.Time { return now })
	key := objectKey(objectstore.PrefixLibraryFiles, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("same bytes")))
	refs := &fakeReferences{refs: map[string]bool{}}

	now = t0.Add(2 * SweepGracePeriod)
	require.NoError(t, fake.Put(ctx, key, []byte("same bytes")))
	now = now.Add(SweepGracePeriod / 2)

	require.NoError(t, sweep(ctx, fake, refs, now))

	_, err := fake.Head(ctx, key)
	require.NoError(t, err, "a re-put refreshes LastModified and protects the object")
	assert.False(t, refs.wasChecked(key))
}

// A Library file writer re-putting identical content refreshes the object's
// LastModified through libraryfile.Store.Put, so the sweep keeps the object as
// young even though an earlier orphan at the same key was old.
func TestSweepKeepsALibraryFileRePutThroughTheLibraryFileStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := t0
	fake := objectstoretest.NewFake(func() time.Time { return now })
	files := libraryfile.NewStore(fake)
	sha, err := files.Put(ctx, []byte(epubBytes))
	require.NoError(t, err)
	key := objectKey(objectstore.PrefixLibraryFiles, sha)
	refs := &fakeReferences{refs: map[string]bool{}}

	now = t0.Add(2 * SweepGracePeriod)
	_, err = files.Put(ctx, []byte(epubBytes))
	require.NoError(t, err)
	now = now.Add(SweepGracePeriod / 2)

	require.NoError(t, sweep(ctx, fake, refs, now))

	_, err = fake.Head(ctx, key)
	require.NoError(t, err, "a Library file re-put refreshes LastModified and protects the object")
	assert.False(t, refs.wasChecked(key))
}

// rePutOnListStore simulates a writer re-putting the same content-addressed
// key after the sweep listed it: the listing still carries the old
// last-modified time, while a fresh head sees the refreshed one.
type rePutOnListStore struct {
	objectstore.Store
	key           string
	triggerPrefix string
	onList        func()
}

func (s *rePutOnListStore) List(ctx context.Context, request objectstore.ListRequest) (objectstore.ListPage, error) {
	page, err := s.Store.List(ctx, request)
	if err != nil {
		return objectstore.ListPage{}, err
	}
	if s.onList != nil && request.Prefix == s.triggerPrefix {
		s.onList()
		s.onList = nil
	}
	return page, nil
}

func TestSweepReChecksLastModifiedAfterTheListing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	now := t0
	fake := objectstoretest.NewFake(func() time.Time { return now })
	key := objectKey(objectstore.PrefixCovers, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("same bytes")))
	refs := &fakeReferences{refs: map[string]bool{}}
	now = t0.Add(SweepGracePeriod + time.Minute)
	store := &rePutOnListStore{
		Store: fake, key: key, triggerPrefix: objectstore.PrefixCovers,
		onList: func() { require.NoError(t, fake.Put(ctx, key, []byte("same bytes"))) },
	}

	require.NoError(t, sweep(ctx, store, refs, now))

	_, err := fake.Head(ctx, key)
	require.NoError(t, err, "a re-put after the listing keeps the object")
	assert.True(t, refs.wasChecked(key))
}

func TestSweepHeadErrorStopsWithoutDeleting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	key := objectKey(objectstore.PrefixCovers, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("old")))
	headFailure := errors.New("store head failed")
	store := &failingStore{Store: fake, headErrKey: key, headErr: headFailure}
	refs := &fakeReferences{refs: map[string]bool{}}

	err := sweep(ctx, store, refs, t0.Add(SweepGracePeriod+time.Minute))

	require.ErrorIs(t, err, headFailure)
	assert.Zero(t, store.deletes)
	_, headErr := fake.Head(ctx, key)
	require.NoError(t, headErr)
}

func TestSweepListErrorDeletesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	oldKey := objectKey(objectstore.PrefixLibraryFiles, hexA)
	require.NoError(t, fake.Put(ctx, oldKey, []byte("old")))
	listFailure := errors.New("store list failed")
	store := &failingStore{Store: fake, listErrPrefix: objectstore.PrefixSources, listErr: listFailure}
	refs := &fakeReferences{refs: map[string]bool{}}

	err := sweep(ctx, store, refs, t0.Add(SweepGracePeriod+time.Minute))

	require.ErrorIs(t, err, listFailure)
	assert.Zero(t, store.deletes, "a listing error happens before any deletion")
	_, headErr := fake.Head(ctx, oldKey)
	require.NoError(t, headErr, "the earlier prefix's object is untouched")
}

func TestSweepReferenceErrorStopsBeforeDeletingAnythingElse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	first := objectKey(objectstore.PrefixCovers, strings.Repeat("0", 64))
	second := objectKey(objectstore.PrefixCovers, strings.Repeat("1", 64))
	require.NoError(t, fake.Put(ctx, first, []byte("first")))
	require.NoError(t, fake.Put(ctx, second, []byte("second")))
	refFailure := errors.New("database unavailable")
	refs := &fakeReferences{refs: map[string]bool{}, failKey: first, failErr: refFailure}
	store := &failingStore{Store: fake}

	err := sweep(ctx, store, refs, t0.Add(SweepGracePeriod+time.Minute))

	require.ErrorIs(t, err, refFailure)
	assert.Zero(t, store.deletes)
	for _, key := range []string{first, second} {
		_, headErr := fake.Head(ctx, key)
		require.NoError(t, headErr, "reference-check failure leaves %s in place", key)
	}
}

func TestSweepDeleteErrorStopsAndKeepsTheObject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	key := objectKey(objectstore.PrefixSources, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("old")))
	deleteFailure := errors.New("store delete failed")
	store := &failingStore{Store: fake, deleteErrKey: key, deleteErr: deleteFailure}
	refs := &fakeReferences{refs: map[string]bool{}}

	err := sweep(ctx, store, refs, t0.Add(SweepGracePeriod+time.Minute))

	require.ErrorIs(t, err, deleteFailure)
	_, headErr := fake.Head(ctx, key)
	require.NoError(t, headErr)
}

func TestSweepTreatsADisappearedObjectAsDeleted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	key := objectKey(objectstore.PrefixSources, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("old")))
	store := &failingStore{Store: fake, deleteMissing: true}
	refs := &fakeReferences{refs: map[string]bool{}}

	require.NoError(t, sweep(ctx, store, refs, t0.Add(SweepGracePeriod+time.Minute)))
	assert.Equal(t, 1, store.deletes)
}

func TestSweepWorkerUsesItsInjectedClockAndReturnsStoreErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	key := objectKey(objectstore.PrefixCovers, hexA)
	require.NoError(t, fake.Put(ctx, key, []byte("old")))
	refs := &fakeReferences{refs: map[string]bool{}}

	worker := &SweepWorker{
		Objects: fake, References: refs,
		Clock: func() time.Time { return t0.Add(SweepGracePeriod + time.Minute) },
	}
	require.NoError(t, worker.Work(ctx, &river.Job[SweepArgs]{}))
	_, err := fake.Head(ctx, key)
	require.ErrorIs(t, err, objectstore.ErrNotFound)

	listFailure := errors.New("store list failed")
	failing := &SweepWorker{
		Objects:    &failingStore{Store: fake, listErrPrefix: objectstore.PrefixSources, listErr: listFailure},
		References: refs,
		Clock:      func() time.Time { return t0 },
	}
	require.ErrorIs(t, failing.Work(ctx, &river.Job[SweepArgs]{}), listFailure)
}

func TestSweepWorkerWithoutDependenciesIsNotConfigured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	valid := &SweepWorker{
		Objects:    objectstoretest.NewFake(time.Now),
		References: &fakeReferences{refs: map[string]bool{}},
		Clock:      time.Now,
	}
	tests := []struct {
		name   string
		worker *SweepWorker
		job    *river.Job[SweepArgs]
	}{
		{name: "nil job", worker: valid, job: nil},
		{name: "no objects", worker: &SweepWorker{References: valid.References, Clock: time.Now}, job: &river.Job[SweepArgs]{}},
		{name: "no references", worker: &SweepWorker{Objects: valid.Objects, Clock: time.Now}, job: &river.Job[SweepArgs]{}},
		{name: "no clock", worker: &SweepWorker{Objects: valid.Objects, References: valid.References}, job: &river.Job[SweepArgs]{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, tt.worker.Work(ctx, tt.job))
		})
	}
}

func TestSweepConcurrentRunsAreSafe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	fake := objectstoretest.NewFake(func() time.Time { return t0 })
	unreferenced := objectKey(objectstore.PrefixLibraryFiles, hexA)
	referenced := objectKey(objectstore.PrefixLibraryFiles, hexB)
	require.NoError(t, fake.Put(ctx, unreferenced, []byte("orphan")))
	require.NoError(t, fake.Put(ctx, referenced, []byte("kept")))
	refs := &fakeReferences{refs: map[string]bool{referenced: true}}
	now := t0.Add(SweepGracePeriod + time.Minute)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() {
			errs[i] = sweep(ctx, fake, refs, now)
		})
	}
	wg.Wait()
	require.NoError(t, errors.Join(errs...))
	_, err := fake.Head(ctx, unreferenced)
	require.ErrorIs(t, err, objectstore.ErrNotFound)
	_, err = fake.Head(ctx, referenced)
	require.NoError(t, err, "two concurrent sweeps keep the referenced object")
}

func TestSweepJobAndScheduleAreConfigured(t *testing.T) {
	t.Parallel()
	assert.Equal(t, jobqueue.ObjectCleanupSweepKind, SweepArgs{}.Kind())
	assert.Equal(t, "sweep_unreferenced_objects", SweepArgs{}.Kind())
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	assert.Equal(t, at.Add(6*time.Hour), sweepSchedule{}.Next(at))
	assert.NotNil(t, ObjectCleanupPeriodicJob())
}

func TestAddWorkerRegistersTheSweepWorker(t *testing.T) {
	t.Parallel()
	workers := river.NewWorkers()
	worker := AddWorker(workers, objectstoretest.NewFake(time.Now), &fakeReferences{refs: map[string]bool{}}, time.Now)
	assert.NotNil(t, worker)
}
