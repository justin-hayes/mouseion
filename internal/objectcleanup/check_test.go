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
	"github.com/stretchr/testify/assert"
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
	assert.Equal(t, 3, report.Checked)
	assert.Equal(t, []string{missing}, report.Missing)
	assert.Equal(t, []string{damaged}, report.Damaged)
	assert.True(t, report.Failed())
	var out bytes.Buffer
	require.NoError(t, WriteCheckReport(&out, report))
	assert.Equal(t,
		"missing "+missing+"\n"+
			"damaged "+damaged+"\n"+
			"checked 3 objects: 1 missing, 1 damaged\n",
		out.String())
}

func TestCheckObjectsPassesWhenEveryObjectMatchesItsKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	key := contentKeyForTest(objectstore.PrefixCovers, []byte("cover bytes"))
	require.NoError(t, fake.Put(ctx, key, []byte("cover bytes")))

	report, err := CheckObjects(ctx, fake, fakeKeyLister{keys: []string{key}})

	require.NoError(t, err)
	assert.Equal(t, CheckReport{Checked: 1}, report)
	assert.False(t, report.Failed())
	var out bytes.Buffer
	require.NoError(t, WriteCheckReport(&out, report))
	assert.Equal(t, "checked 1 objects: 0 missing, 0 damaged\n", out.String())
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
	store := &getErrorStore{Store: fake, key: unreachable, err: storeFailure}

	report, err := CheckObjects(ctx, store, fakeKeyLister{keys: []string{intact, unreachable}})

	require.ErrorIs(t, err, storeFailure)
	assert.NotContains(t, report.Missing, unreachable, "a store failure is not reported as missing")
	assert.Empty(t, report.Missing)
	assert.Empty(t, report.Damaged)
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

	require.ErrorIs(t, WriteCheckReport(writer, CheckReport{Checked: 1, Missing: []string{"missing-key"}, Damaged: []string{"damaged-key"}}), writeFailure)
	require.ErrorIs(t, WriteCheckReport(writer, CheckReport{Checked: 1, Damaged: []string{"damaged-key"}}), writeFailure)
	require.ErrorIs(t, WriteCheckReport(writer, CheckReport{Checked: 1}), writeFailure)
}

func TestWriteCheckReportWritesSummaryWithoutProblems(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	require.NoError(t, WriteCheckReport(&out, CheckReport{Checked: 2}))
	assert.Equal(t, "checked 2 objects: 0 missing, 0 damaged\n", out.String())
}

func TestCheckReportFailedWhenEitherProblemExists(t *testing.T) {
	t.Parallel()
	assert.False(t, (CheckReport{}).Failed())
	assert.True(t, (CheckReport{Missing: []string{"missing"}}).Failed())
	assert.True(t, (CheckReport{Damaged: []string{"damaged"}}).Failed())
}
