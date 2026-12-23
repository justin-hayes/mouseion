package main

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

type checkKeyLister struct {
	keys []string
	err  error
}

func (l checkKeyLister) ReferencedObjectKeys(context.Context) ([]string, error) {
	if l.err != nil {
		return nil, l.err
	}
	return l.keys, nil
}

func TestCheckObjectsConfigReadsOnlyDatabaseAndStoreSettings(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://mouseion@db/mouseion")
	useObjectStoreEnv(t)
	// Settings the server needs but check-objects does not: invalid values must
	// not stop or be read by check-objects.
	t.Setenv("MOUSEION_HTTP_ADDR", "not-an-address")
	t.Setenv("MOUSEION_PUBLIC_URL", "not a URL")
	t.Setenv("MOUSEION_ACQUISITION_TEMP_DIR", "/path/that/does/not/exist")
	t.Setenv("MOUSEION_REQUEST_TIMING", "loud")

	databaseURL, cfg, err := checkObjectsConfigFromEnv()
	require.NoError(t, err)

	t.Run("reads the database URL", func(t *testing.T) {
		require.Equal(t, "postgres://mouseion@db/mouseion", databaseURL)
	})
	t.Run("reads the object-store settings", func(t *testing.T) {
		require.Equal(t, objectstore.S3Options{
			Endpoint:        "http://garage:3900",
			Bucket:          "mouseion",
			Region:          "garage",
			AccessKeyID:     "GK0123456789abcdef01234567",
			SecretAccessKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		}, cfg)
	})
}

func TestCheckObjectsConfigRequiresDatabaseURL(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "")
	useObjectStoreEnv(t)

	_, _, err := checkObjectsConfigFromEnv()

	require.EqualError(t, err, "MOUSEION_DATABASE_URL is required")
}

func TestCheckObjectsConfigRequiresObjectStoreSettings(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://mouseion@db/mouseion")
	useObjectStoreEnv(t)
	t.Setenv("MOUSEION_S3_BUCKET", "")

	_, _, err := checkObjectsConfigFromEnv()

	require.ErrorContains(t, err, "MOUSEION_S3_BUCKET")
}

func TestCheckObjectsAndReportSucceedsOnACompleteBucket(t *testing.T) {
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	data := []byte("x")
	sum := sha256.Sum256(data)
	key := "sources/" + hex.EncodeToString(sum[:])
	require.NoError(t, fake.Put(ctx, key, data))
	var out bytes.Buffer

	err := checkObjectsAndReport(ctx, &out, fake, checkKeyLister{keys: []string{key}})

	require.NoError(t, err)
	require.Equal(t, "checked 1 objects: 0 missing, 0 damaged\n", out.String())
}

func TestCheckObjectsAndReportFailsWithProblems(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fake := objectstoretest.NewFake(time.Now)
	missing := "library-files/" + strings.Repeat("b", 64)
	damaged := "sources/" + strings.Repeat("c", 64)
	require.NoError(t, fake.Put(ctx, damaged, []byte("altered bytes")))

	for _, tt := range []struct {
		name    string
		key     string
		wantErr string
		wantOut string
	}{
		{
			name:    "missing object",
			key:     missing,
			wantErr: "check-objects: 1 missing, 0 damaged",
			wantOut: "missing " + missing + "\nchecked 1 objects: 1 missing, 0 damaged\n",
		},
		{
			name:    "damaged object",
			key:     damaged,
			wantErr: "check-objects: 0 missing, 1 damaged",
			wantOut: "damaged " + damaged + "\nchecked 1 objects: 0 missing, 1 damaged\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := checkObjectsAndReport(ctx, &out, fake, checkKeyLister{keys: []string{tt.key}})
			require.EqualError(t, err, tt.wantErr)
			require.Equal(t, tt.wantOut, out.String())
		})
	}
}

func TestCheckObjectsAndReportReturnsCheckErrors(t *testing.T) {
	ctx := context.Background()
	failure := errors.New("store unavailable")

	err := checkObjectsAndReport(ctx, &bytes.Buffer{}, objectstoretest.NewFake(time.Now), checkKeyLister{err: failure})

	require.ErrorIs(t, err, failure)
}

func TestCheckObjectsAndReportReturnsWriteErrors(t *testing.T) {
	ctx := context.Background()
	writeFailure := errors.New("write failed")

	err := checkObjectsAndReport(ctx, errorWriter{err: writeFailure}, objectstoretest.NewFake(time.Now), checkKeyLister{})

	require.ErrorIs(t, err, writeFailure)
}

type errorWriter struct {
	err error
}

func (w errorWriter) Write([]byte) (int, error) { return 0, w.err }

func TestRunCheckObjectsRequiresDatabaseURL(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "")
	useObjectStoreEnv(t)

	err := runCheckObjects(context.Background(), &bytes.Buffer{})

	require.EqualError(t, err, "MOUSEION_DATABASE_URL is required")
}

func TestRunCheckObjectsRejectsMalformedDatabaseURL(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://%zz")
	useObjectStoreEnv(t)

	err := runCheckObjects(context.Background(), &bytes.Buffer{})

	require.ErrorContains(t, err, "open database")
}

func TestRunCommandWithoutSubcommandStartsTheServer(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "")

	err := runCommand(nil)

	require.EqualError(t, err, "MOUSEION_DATABASE_URL is required")
}

func TestRunCommandDispatchesHealthcheck(t *testing.T) {
	t.Setenv("MOUSEION_HTTP_ADDR", "not-a-port")

	err := runCommand([]string{"healthcheck"})

	require.ErrorContains(t, err, "healthcheck failed")
}

func TestRunCommandDispatchesWaitS3ConfigError(t *testing.T) {
	useObjectStoreEnv(t)
	t.Setenv("MOUSEION_S3_ENDPOINT", "")

	err := runCommand([]string{"wait-s3"})

	require.EqualError(t, err, "MOUSEION_S3_ENDPOINT is required")
}

func TestRunCommandDispatchesCheckObjects(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "")
	useObjectStoreEnv(t)

	err := runCommand([]string{"check-objects"})

	require.EqualError(t, err, "MOUSEION_DATABASE_URL is required")
}
