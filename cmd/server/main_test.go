package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestHealthcheckURL(t *testing.T) {
	for _, test := range []struct {
		name    string
		addr    string
		want    string
		wantErr bool
	}{
		{name: "empty defaults to loopback 8080", addr: "", want: "http://127.0.0.1:8080/healthz"},
		{name: "wildcard host", addr: "0.0.0.0:9090", want: "http://127.0.0.1:9090/healthz"},
		{name: "explicit host", addr: "127.0.0.1:1234", want: "http://127.0.0.1:1234/healthz"},
		{name: "non-loopback host", addr: "catalog.internal:1234", wantErr: true},
		{name: "non-loopback address", addr: "192.0.2.1:1234", wantErr: true},
		{name: "missing port", addr: "notaport", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := healthcheckURL(test.addr)
			if test.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.want, got)
		})
	}
}

func TestNewHTTPServerHasTimeoutPolicy(t *testing.T) {
	server := newHTTPServer(":8080", http.NotFoundHandler())
	assert.Equal(t, serverReadHeaderTimeout, server.ReadHeaderTimeout)
	assert.Equal(t, serverReadTimeout, server.ReadTimeout)
	assert.Equal(t, serverWriteTimeout, server.WriteTimeout)
	assert.Equal(t, serverIdleTimeout, server.IdleTimeout)
}

// Startup validates the database URL before it opens any dependency, so that
// misconfiguration stops with a named error and no partial startup. These hold
// that contract through run, the seam a binary actually enters.
func TestRunRequiresDatabaseURL(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "")

	err := run()

	require.EqualError(t, err, "MOUSEION_DATABASE_URL is required")
}

// A deployment no longer needs MOUSEION_SECRET: the config loads with it unset.
func TestLoadServerConfigNeedsNoSecret(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "")
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)

	_, err := loadServerConfig()

	require.NoError(t, err)
}

func TestLoadServerConfigUsesProductionShutdownTimeouts(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)

	cfg, err := loadServerConfig()

	require.NoError(t, err)
	assert.Equal(t, 3*time.Second, cfg.httpShutdownTimeout)
	assert.Equal(t, 2*time.Second, cfg.riverSoftStopTimeout)
	assert.Equal(t, 3*time.Second, cfg.riverHardStopTimeout)
}

func TestLoadServerConfigReadsAcquisitionTempDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	t.Setenv("MOUSEION_ACQUISITION_TEMP_DIR", "  "+dir+"  ")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)

	cfg, err := loadServerConfig()

	require.NoError(t, err)
	assert.Equal(t, dir, cfg.acquisitionTempDir)
}

func TestLoadServerConfigWarnsWhenRetiredCookieSecureIsSet(t *testing.T) {
	for _, tc := range []struct {
		name     string
		value    string
		wantWarn bool
	}{
		{name: "true", value: "true", wantWarn: true},
		{name: "false still warns", value: "false", wantWarn: true},
		{name: "empty", value: "", wantWarn: false},
		{name: "whitespace only", value: "   ", wantWarn: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
			useLibraryFileDir(t)
			useObjectStoreEnv(t)
			t.Setenv("MOUSEION_COOKIE_SECURE", tc.value)
			var output bytes.Buffer
			previous := log.Writer()
			log.SetOutput(&output)
			t.Cleanup(func() { log.SetOutput(previous) })

			_, err := loadServerConfig()

			require.NoError(t, err)
			if !tc.wantWarn {
				assert.Empty(t, output.String(), "a retired setting with no value logs nothing")
				return
			}
			assert.Contains(t, output.String(), "MOUSEION_COOKIE_SECURE is no longer read")
			assert.Contains(t, output.String(), "MOUSEION_PUBLIC_URL")
			assert.Equal(t, 1, strings.Count(output.String(), "MOUSEION_COOKIE_SECURE is no longer read"), "one startup warning: %s", output.String())
		})
	}
}

func TestLoadServerConfigReadsRequestTiming(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   string
		want    reqtiming.Mode
		wantErr string
	}{
		{name: "empty is off", value: "", want: reqtiming.Off},
		{name: "queries", value: "queries", want: reqtiming.Queries},
		{name: "an invalid value stops startup", value: "loud", wantErr: "MOUSEION_REQUEST_TIMING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
			useLibraryFileDir(t)
			useObjectStoreEnv(t)
			t.Setenv("MOUSEION_REQUEST_TIMING", tc.value)
			cfg, err := loadServerConfig()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.requestTiming)
		})
	}
}

func TestLoadServerConfigReadsPublicURL(t *testing.T) {
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://request.example/devices", http.NoBody)
	for _, tc := range []struct {
		name       string
		value      string
		wantHTTPS  bool
		wantKosync string
		wantErr    string
	}{
		{
			name: "unset falls back to the request", value: "",
			wantKosync: "http://request.example/kosync",
		},
		{
			name: "https uses the configured origin", value: "https://mouseion.example.ts.net",
			wantHTTPS: true, wantKosync: "https://mouseion.example.ts.net/kosync",
		},
		{
			name: "https with trailing slash", value: "https://mouseion.example.ts.net/",
			wantHTTPS: true, wantKosync: "https://mouseion.example.ts.net/kosync",
		},
		{
			name: "http falls back to the request", value: "http://mouseion.example.ts.net",
			wantKosync: "http://request.example/kosync",
		},
		{name: "relative URL stops startup", value: "mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "missing host stops startup", value: "https://", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "unsupported scheme stops startup", value: "ftp://mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "path stops startup", value: "https://mouseion.example.ts.net/kosync", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "query stops startup", value: "https://mouseion.example.ts.net?x=1", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "fragment stops startup", value: "https://mouseion.example.ts.net#top", wantErr: "MOUSEION_PUBLIC_URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
			useLibraryFileDir(t)
			useObjectStoreEnv(t)
			t.Setenv("MOUSEION_PUBLIC_URL", tc.value)

			cfg, err := loadServerConfig()
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantHTTPS, cfg.publicAddress.HTTPS())
			assert.Equal(t, tc.wantKosync, cfg.publicAddress.Address(request, "/kosync"))
		})
	}
}

func TestRunRejectsMalformedPublicURL(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)
	t.Setenv("MOUSEION_PUBLIC_URL", "https://mouseion.example.ts.net/kosync")

	err := run()

	require.ErrorContains(t, err, "MOUSEION_PUBLIC_URL")
}

func TestLoadServerConfigDefaultsAcquisitionTempDirToSystemTemp(t *testing.T) {
	for _, value := range []string{"", "   "} {
		t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
		t.Setenv("MOUSEION_ACQUISITION_TEMP_DIR", value)
		useLibraryFileDir(t)
		useObjectStoreEnv(t)

		cfg, err := loadServerConfig()

		require.NoError(t, err)
		assert.Empty(t, cfg.acquisitionTempDir)
	}
}

// useLibraryFileDir points the required Library file directory at a usable one.
func useLibraryFileDir(t *testing.T) {
	t.Helper()
	t.Setenv("MOUSEION_LIBRARY_FILE_DIR", t.TempDir())
}

// useObjectStoreEnv sets the five required object-store settings to valid
// values, so a config test exercises the setting it cares about.
func useObjectStoreEnv(t *testing.T) {
	t.Helper()
	t.Setenv("MOUSEION_S3_ENDPOINT", "http://garage:3900")
	t.Setenv("MOUSEION_S3_BUCKET", "mouseion")
	t.Setenv("MOUSEION_S3_REGION", "garage")
	t.Setenv("MOUSEION_S3_ACCESS_KEY_ID", "GK0123456789abcdef01234567")
	t.Setenv("MOUSEION_S3_SECRET_ACCESS_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
}

func TestLoadServerConfigReadsLibraryFileDir(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useObjectStoreEnv(t)
	dir := t.TempDir()
	t.Setenv("MOUSEION_LIBRARY_FILE_DIR", "  "+dir+"  ")

	cfg, err := loadServerConfig()

	require.NoError(t, err)
	assert.Equal(t, dir, cfg.libraryFileDir)
}

func TestLoadServerConfigRefusesAnUnusableLibraryFileDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	cases := map[string]struct{ value, want string }{
		"unset":   {"", "MOUSEION_LIBRARY_FILE_DIR is required"},
		"blank":   {"   ", "MOUSEION_LIBRARY_FILE_DIR is required"},
		"missing": {filepath.Join(t.TempDir(), "absent"), "invalid MOUSEION_LIBRARY_FILE_DIR"},
		"a file":  {file, "not a directory"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
			useObjectStoreEnv(t)
			t.Setenv("MOUSEION_LIBRARY_FILE_DIR", tc.value)

			_, err := loadServerConfig()
			require.ErrorContains(t, err, tc.want)

			assert.ErrorContains(t, run(), tc.want)
		})
	}
}

// The Library file directory is read-only for the startup backfill now that
// Library files live in the object store (ADR 0199 §9).
func TestLoadServerConfigAcceptsAReadOnlyLibraryFileDir(t *testing.T) {
	readOnly := t.TempDir()
	require.NoError(t, os.Chmod(readOnly, 0o500))                       //nolint:gosec // a test directory.
	t.Cleanup(func() { require.NoError(t, os.Chmod(readOnly, 0o700)) }) //nolint:gosec // restore for cleanup.
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useObjectStoreEnv(t)
	t.Setenv("MOUSEION_LIBRARY_FILE_DIR", readOnly)

	cfg, err := loadServerConfig()

	require.NoError(t, err)
	assert.Equal(t, readOnly, cfg.libraryFileDir)
}

func TestRunRejectsMissingAcquisitionTempDir(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)
	t.Setenv("MOUSEION_ACQUISITION_TEMP_DIR", filepath.Join(t.TempDir(), "absent"))

	err := run()

	require.ErrorContains(t, err, "invalid MOUSEION_ACQUISITION_TEMP_DIR")
}

func TestRunRejectsAcquisitionTempFile(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	useObjectStoreEnv(t)
	file := filepath.Join(t.TempDir(), "not-a-directory")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	t.Setenv("MOUSEION_ACQUISITION_TEMP_DIR", file)

	err := run()

	require.ErrorContains(t, err, "invalid MOUSEION_ACQUISITION_TEMP_DIR")
}

func TestLoadServerConfigReadsObjectStoreSettings(t *testing.T) {
	t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
	useLibraryFileDir(t)
	t.Setenv("MOUSEION_S3_ENDPOINT", "  http://object-store.internal:9000  ")
	t.Setenv("MOUSEION_S3_BUCKET", "  mouseion  ")
	t.Setenv("MOUSEION_S3_REGION", "  us-east-1  ")
	t.Setenv("MOUSEION_S3_ACCESS_KEY_ID", "  AKIAEXAMPLE  ")
	t.Setenv("MOUSEION_S3_SECRET_ACCESS_KEY", "  secret  ")

	cfg, err := loadServerConfig()

	require.NoError(t, err)
	assert.Equal(t, objectstore.S3Options{
		Endpoint:        "http://object-store.internal:9000",
		Bucket:          "mouseion",
		Region:          "us-east-1",
		AccessKeyID:     "AKIAEXAMPLE",
		SecretAccessKey: "secret",
	}, cfg.objectStore)
}

func TestLoadServerConfigRequiresObjectStoreSettings(t *testing.T) {
	required := []string{
		"MOUSEION_S3_ENDPOINT",
		"MOUSEION_S3_BUCKET",
		"MOUSEION_S3_REGION",
		"MOUSEION_S3_ACCESS_KEY_ID",
		"MOUSEION_S3_SECRET_ACCESS_KEY",
	}
	for _, name := range required {
		for _, value := range []string{"", "   "} {
			t.Run(name+" set to "+fmt.Sprintf("%q", value), func(t *testing.T) {
				t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
				useLibraryFileDir(t)
				useObjectStoreEnv(t)
				t.Setenv(name, value)

				_, err := loadServerConfig()

				require.ErrorContains(t, err, name)
				require.ErrorContains(t, err, "is required")
			})
		}
	}
	t.Run("invalid endpoint", func(t *testing.T) {
		t.Setenv("MOUSEION_DATABASE_URL", "postgres://unused")
		useLibraryFileDir(t)
		useObjectStoreEnv(t)
		t.Setenv("MOUSEION_S3_ENDPOINT", "garage:3900")

		_, err := loadServerConfig()

		require.ErrorContains(t, err, "invalid MOUSEION_S3_ENDPOINT")
	})
}

func TestCheckObjectStoreFailsNamingTheStoreSetting(t *testing.T) {
	t.Run("unreachable endpoint", func(t *testing.T) {
		cfg := objectstore.S3Options{
			Endpoint:        "http://127.0.0.1:1",
			Bucket:          "mouseion",
			Region:          "garage",
			AccessKeyID:     "GK0123456789abcdef01234567",
			SecretAccessKey: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		objects, storeErr := newObjectStore(cfg)
		require.NoError(t, storeErr)

		err := checkObjectStoreBucket(ctx, objects, cfg)

		require.ErrorContains(t, err, "MOUSEION_S3_ENDPOINT")
		require.ErrorContains(t, err, "MOUSEION_S3_BUCKET")
	})
	t.Run("rejected credentials", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
		}))
		defer server.Close()
		cfg := objectstore.S3Options{
			Endpoint:        server.URL,
			Bucket:          "mouseion",
			Region:          "garage",
			AccessKeyID:     "wrong-key",
			SecretAccessKey: "wrong-secret",
		}
		objects, storeErr := newObjectStore(cfg)
		require.NoError(t, storeErr)

		err := checkObjectStoreBucket(t.Context(), objects, cfg)

		require.ErrorContains(t, err, "MOUSEION_S3_ENDPOINT")
		require.ErrorContains(t, err, "MOUSEION_S3_ACCESS_KEY_ID")
		require.ErrorContains(t, err, "MOUSEION_S3_SECRET_ACCESS_KEY")
	})
}

func TestWaitForObjectStoreRetriesUntilReady(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if requests.Add(1) < 3 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	cfg := objectstore.S3Options{
		Endpoint:        server.URL,
		Bucket:          "mouseion",
		Region:          "garage",
		AccessKeyID:     "key",
		SecretAccessKey: "secret",
	}

	err := waitForObjectStore(t.Context(), cfg, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, err)
	require.GreaterOrEqual(t, requests.Load(), int64(3))
}

func TestWaitForObjectStoreTimesOutNamingSettings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	cfg := objectstore.S3Options{
		Endpoint:        server.URL,
		Bucket:          "mouseion",
		Region:          "garage",
		AccessKeyID:     "key",
		SecretAccessKey: "secret",
	}

	err := waitForObjectStore(t.Context(), cfg, 80*time.Millisecond, 10*time.Millisecond)

	require.ErrorContains(t, err, "MOUSEION_S3_ENDPOINT")
	require.ErrorContains(t, err, "MOUSEION_S3_BUCKET")
}

func TestHealthzDoesNotProbeObjectStore(t *testing.T) {
	recorder := httptest.NewRecorder()
	newServerMux().ServeHTTP(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil))

	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, "ok\n", recorder.Body.String())
}

func TestProbeHealth(t *testing.T) {
	client := &http.Client{Timeout: time.Second}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		if _, err := fmt.Fprintln(w, "ok"); err != nil {
			t.Errorf("write health response: %v", err)
		}
	}))
	defer server.Close()
	require.NoError(t, probeHealth(t.Context(), server.URL+"/healthz", client))
	var redirectFollowed bool
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			http.Redirect(w, r, "/should-not-follow", http.StatusFound)
			return
		}
		redirectFollowed = true
		http.Error(w, "redirect followed", http.StatusInternalServerError)
	}))
	defer redirecting.Close()
	require.Error(t, probeHealth(t.Context(), redirecting.URL+"/healthz", client))
	assert.False(t, redirectFollowed, "healthcheck followed a redirect")

	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer failing.Close()
	require.Error(t, probeHealth(t.Context(), failing.URL+"/healthz", client))

	require.Error(t, probeHealth(t.Context(), "http://127.0.0.1:1/healthz", client))
	require.Error(t, probeHealth(t.Context(), "http://192.0.2.1:1/healthz", client))
	require.Error(t, probeHealth(t.Context(), "http://127.0.0.1:1/not-healthz", client))
}

func TestOpenDictionaryIndexMissingFileIsOptional(t *testing.T) {
	index, found, err := openDictionaryIndex(t.Context(), filepath.Join(t.TempDir(), "absent.sqlite"))

	require.NoError(t, err)
	assert.False(t, found)
	assert.Nil(t, index)
}

func TestOpenOptionalDictionaryIndexUnsetIsAbsent(t *testing.T) {
	t.Setenv("MOUSEION_DICTIONARY_INDEX", "  ")

	index, found, err := openOptionalDictionaryIndex(t.Context())

	require.NoError(t, err)
	assert.False(t, found)
	assert.Nil(t, index)
}

func TestOpenOptionalDictionaryIndexMissingFileIsAbsent(t *testing.T) {
	t.Setenv("MOUSEION_DICTIONARY_INDEX", filepath.Join(t.TempDir(), "absent.sqlite"))

	index, found, err := openOptionalDictionaryIndex(t.Context())

	require.NoError(t, err)
	assert.False(t, found)
	assert.Nil(t, index)
}

func TestOpenDictionaryIndexRejectsInvalidPath(t *testing.T) {
	index, found, err := openDictionaryIndex(t.Context(), t.TempDir())

	require.Error(t, err)
	assert.False(t, found)
	assert.Nil(t, index)
	assert.Contains(t, err.Error(), "directory")
}

func TestOpenDictionaryIndexOpensValidIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos)); INSERT INTO metadata VALUES ('provider_version', 'fixture-v1')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	index, found, err := openDictionaryIndex(t.Context(), path)

	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, index)
	testutil.Cleanup(t, "dictionary index", index.Close)
	assert.Equal(t, "fixture-v1", index.Version())
}

func TestOpenDictionaryIndexOpensAnAncientGreekIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos)); CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL); INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'); INSERT INTO metadata VALUES ('index_format', '2'); INSERT INTO greek_entries VALUES ('·', 'PUNCT', '', '[{"Gloss":"punctuation"}]')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	index, found, err := openDictionaryIndex(t.Context(), path)

	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, index)
	testutil.Cleanup(t, "dictionary index", index.Close)
	assert.True(t, index.AncientGreekAvailable())
	assert.Equal(t, 1, index.SkippedGreekHeadwords(), "opening an index with an inadmissible headword logs the skip count")
}

func TestAddEPUBAcquisitionWorkerRegistersTheJobKind(t *testing.T) {
	workers := river.NewWorkers()
	worker := analysis.AddEPUBAcquisitionWorker(workers, nil)

	require.NotNil(t, worker)
	assert.Error(t, river.AddWorkerSafely(workers, &analysis.EPUBAcquisitionWorker{}), "worker kind must already be registered")
}

func TestAttachEPUBAcquisitionAnalysisSuppliesTheSubmission(t *testing.T) {
	worker := &analysis.EPUBAcquisitionWorker{}

	attachEPUBAcquisitionAnalysis(worker, nil, nil)

	require.NotNil(t, worker.Analysis)
}

func TestRegisterStudyWorkerRegistersTheJobKind(t *testing.T) {
	workers := river.NewWorkers()
	registered := registerStudyWorker(workers, nil, enrichment.DisabledTranslationProvider{}, nil, nil, nil)

	t.Run("every Study job kind is registered", func(t *testing.T) {
		// The retired study_prepare_fluency kind has no worker here. With its
		// default config River fetches a kind with no registered worker and
		// fails the attempt with UnknownJobKindError; the job is discarded once
		// its attempts are spent, so a leftover retired job at deploy changes
		// nothing. The retired study_prepare_primer_material kind has no worker
		// either; migration 000162 deletes its leftover jobs.
		require.Error(t, river.AddWorkerSafely(workers, &study.MaterialWorker{}))
		require.Error(t, river.AddWorkerSafely(workers, &study.PlanWorker{}))
		require.Error(t, river.AddWorkerSafely(workers, &study.DayRolloverWorker{}))
	})
	t.Run("the workers whose dependencies are attached later are returned", func(t *testing.T) {
		require.NotNil(t, registered.plan)
		require.NotNil(t, registered.rollover)
	})
}

func TestStudyDictionaryPinIsEmptyWithoutAnIndexOrADictionary(t *testing.T) {
	assert.Empty(t, studyDictionaryPin(nil)("grc"), "without an index there is no pin to compare")
	assert.Empty(t, studyDictionaryPin(&dictionary.Index{})("de"), "a modern language has no dictionary")
}
