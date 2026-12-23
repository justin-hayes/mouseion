package objectcleanup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/stretchr/testify/require"
)

func contentKeyForTest(prefix string, data []byte) string {
	sum := sha256.Sum256(data)
	return prefix + hex.EncodeToString(sum[:])
}

type fakeKeyLister struct {
	keys []string
	err  error
}

func (l fakeKeyLister) ReferencedObjectKeys(context.Context) ([]string, error) {
	if l.err != nil {
		return nil, l.err
	}
	return l.keys, nil
}

type getErrorStore struct {
	objectstore.Store
	key string
	err error
}

func (s *getErrorStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == s.key {
		return nil, s.err
	}
	return s.Store.Get(ctx, key)
}

type bucketErrorStore struct {
	objectstore.Store
	err error
}

func (s bucketErrorStore) CheckBucket(context.Context) error { return s.err }

func TestCheckObjectsReportsMissingDamagedAndContinues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	missing := objectKey(objectstore.PrefixLibraryFiles, hexA)
	intactBytes := []byte("intact bytes")
	intact := contentKeyForTest(objectstore.PrefixSources, intactBytes)
	damaged := objectKey(objectstore.PrefixCovers, hexC)
	require.NoError(t, fake.Put(ctx, intact, intactBytes))
	require.NoError(t, fake.Put(ctx, damaged, []byte("different bytes")))
	lister := fakeKeyLister{keys: []string{missing, damaged, intact}}

	report, err := CheckObjects(ctx, fake, lister)
	require.NoError(t, err)

	t.Run("counts and names the problems", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, CheckReport{
			Checked: 3,
			Missing: []string{missing},
			Damaged: []string{damaged},
		}, report)
	})
	t.Run("fails", func(t *testing.T) {
		t.Parallel()
		require.True(t, report.Failed())
	})
	t.Run("prints problem lines and summary", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, WriteCheckReport(&out, report))
		require.Equal(t,
			"missing "+missing+"\n"+
				"damaged "+damaged+"\n"+
				"checked 3 objects: 1 missing, 1 damaged\n",
			out.String())
	})
}

func TestCheckObjectsPassesWhenEveryObjectMatchesItsKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	key := contentKeyForTest(objectstore.PrefixCovers, []byte("cover bytes"))
	require.NoError(t, fake.Put(ctx, key, []byte("cover bytes")))

	report, err := CheckObjects(ctx, fake, fakeKeyLister{keys: []string{key}})
	require.NoError(t, err)

	t.Run("reports the checked object with no problems", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, CheckReport{Checked: 1}, report)
	})
	t.Run("does not fail", func(t *testing.T) {
		t.Parallel()
		require.False(t, report.Failed())
	})
	t.Run("prints the summary", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, WriteCheckReport(&out, report))
		require.Equal(t, "checked 1 objects: 0 missing, 0 damaged\n", out.String())
	})
}

func TestCheckObjectsStopsOnAStoreError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	intact := contentKeyForTest(objectstore.PrefixSources, []byte("intact"))
	unreachable := contentKeyForTest(objectstore.PrefixLibraryFiles, []byte("unreachable"))
	require.NoError(t, fake.Put(ctx, intact, []byte("intact")))
	require.NoError(t, fake.Put(ctx, unreachable, []byte("unreachable")))
	storeFailure := errors.New("store unavailable")

	for _, tt := range []struct {
		name   string
		store  objectstore.Store
		keys   []string
		failed string
	}{
		{
			name:   "object read failure",
			store:  &getErrorStore{Store: fake, key: unreachable, err: storeFailure},
			keys:   []string{intact, unreachable},
			failed: unreachable,
		},
		{
			name:   "bucket check failure",
			store:  bucketErrorStore{Store: fake, err: storeFailure},
			keys:   []string{intact},
			failed: intact,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			report, err := CheckObjects(ctx, tt.store, fakeKeyLister{keys: tt.keys})

			require.ErrorIs(t, err, storeFailure)
			require.NotContains(t, report.Missing, tt.failed, "a store failure is not reported as missing")
			require.Equal(t, CheckReport{}, report)
		})
	}
}

func TestCheckObjectsReturnsDatabaseErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	databaseFailure := errors.New("database unavailable")

	_, err := CheckObjects(ctx, fake, fakeKeyLister{err: databaseFailure})

	require.ErrorIs(t, err, databaseFailure)
}

func TestCheckObjectsNeedsObjectsAndReferences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)

	for _, tt := range []struct {
		name       string
		objects    objectstore.Store
		references ReferenceLister
	}{
		{name: "no objects", objects: nil, references: fakeKeyLister{}},
		{name: "no references", objects: fake, references: nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := CheckObjects(ctx, tt.objects, tt.references)
			require.Error(t, err)
		})
	}
}

// errorWriter fails every write, standing in for a closed stdout.
type errorWriter struct {
	err error
}

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestWriteCheckReportReturnsWriteErrors(t *testing.T) {
	t.Parallel()
	writeFailure := errors.New("write failed")
	writer := errorWriter{err: writeFailure}

	for _, tt := range []struct {
		name   string
		report CheckReport
	}{
		{name: "missing line", report: CheckReport{Checked: 1, Missing: []string{"missing-key"}, Damaged: []string{"damaged-key"}}},
		{name: "damaged line", report: CheckReport{Checked: 1, Damaged: []string{"damaged-key"}}},
		{name: "summary line", report: CheckReport{Checked: 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, WriteCheckReport(writer, tt.report), writeFailure)
		})
	}
}

func TestWriteCheckReportWritesSummaryWithoutProblems(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	require.NoError(t, WriteCheckReport(&out, CheckReport{Checked: 2}))
	require.Equal(t, "checked 2 objects: 0 missing, 0 damaged\n", out.String())
}

func TestCheckReportFailedWhenEitherProblemExists(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		report CheckReport
		want   bool
	}{
		{name: "no problems", report: CheckReport{}, want: false},
		{name: "missing object", report: CheckReport{Missing: []string{"missing"}}, want: true},
		{name: "damaged object", report: CheckReport{Damaged: []string{"damaged"}}, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, tt.report.Failed())
		})
	}
}
