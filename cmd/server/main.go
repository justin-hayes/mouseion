// Command server is the web-only v1 client over the shared Go core.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/calibrepush"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/lemmareview"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectcleanup"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingfeed"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/studyrules"
	"github.com/justin-hayes/mouseion/internal/webapp"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
)

const (
	serverReadHeaderTimeout = 10 * time.Second
	serverReadTimeout       = 30 * time.Second
	serverWriteTimeout      = 30 * time.Second
	serverIdleTimeout       = 2 * time.Minute
)

// Shutdown deadline defaults. Docker Compose sends SIGTERM and then SIGKILL
// after a 10 s stop grace period, so the whole sequence has to finish inside
// it:
//
//	3 s HTTP drain + 2 s River soft stop + 3 s River hard stop = 8 s,
//
// which leaves about 2 s for the deferred closes (store, NLP client, dictionary
// index). Requests are short, so 3 s drains them; a handler still running
// after that is closed. Jobs get 2 s to finish on their own; any still running
// have their context cancelled, which River records as interrupted (available
// again, attempt refunded) instead of leaving them running for the rescuer.
const (
	defaultHTTPShutdownTimeout  = 3 * time.Second
	defaultRiverSoftStopTimeout = 2 * time.Second
	defaultRiverHardStopTimeout = 3 * time.Second
)

func main() {
	if err := runCommand(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

// runCommand dispatches a server subcommand, or starts the server when no
// subcommand is given.
func runCommand(args []string) error {
	if len(args) == 0 {
		return run()
	}
	switch args[0] {
	case "healthcheck":
		if err := runHealthcheck(context.Background()); err != nil {
			return fmt.Errorf("healthcheck failed: %w", err)
		}
		return nil
	case "wait-s3":
		cfg, err := objectStoreConfigFromEnv()
		if err != nil {
			return err
		}
		return waitForObjectStore(context.Background(), cfg, waitS3Timeout, waitS3Interval)
	case "check-objects":
		return runCheckObjects(context.Background(), os.Stdout)
	default:
		return run()
	}
}

// serverConfig is the run configuration the server needs before it opens any
// dependency: the environment settings and the shutdown deadlines. Loading
// the environment first stops a misconfiguration with no partial startup.
type serverConfig struct {
	databaseURL string
	// databaseMaxConns caps the pgx pool; 0 keeps pgx's CPU-based default.
	databaseMaxConns int
	addr             string
	publicAddress    webauth.PublicAddress
	sessionLifetime  time.Duration
	// acquisitionTempDir holds Catalog files while they are acquired. Empty
	// uses the system temporary directory.
	acquisitionTempDir string
	// objectStore configures the S3-compatible bucket every stored file lives in
	// (ADR 0199). Startup checks the bucket before the server serves.
	objectStore objectstore.S3Options
	// requestTiming selects the opt-in per-request timing log
	// (MOUSEION_REQUEST_TIMING); Off installs nothing.
	requestTiming reqtiming.Mode
	// httpShutdownTimeout bounds the HTTP drain on shutdown.
	httpShutdownTimeout time.Duration
	// riverSoftStopTimeout lets running jobs finish before shutdown cancels
	// them; riverHardStopTimeout bounds that cancel.
	riverSoftStopTimeout time.Duration
	riverHardStopTimeout time.Duration
}

// serverDependencies holds the clients and providers built after the store
// opens and before the web application. The HTTP handler reads the same
// instances, so requests and workers share one capability cache and one River
// client.
type serverDependencies struct {
	authService             *auth.Service
	authHandler             *webauth.Handler
	capabilities            analyzer.CapabilityProvider
	riverClient             *river.Client[pgx.Tx]
	studyService            *study.Service
	catchUpWorker           *readingintent.CatchUpWorker
	generationCatchUpWorker *readingintent.GenerationCatchUpWorker
}

func run() (err error) {
	// ctx outlives a shutdown signal: the River client starts on it, and
	// cancelling it would cancel running jobs without the staged stop in
	// stopRiverClient. The startup steps before River, which keep no context
	// beyond their call, run on signalCtx so a signal stops them.
	ctx := context.Background()
	signalCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	defer func() { err = startupResult(signalCtx, err) }()
	cfg, err := loadServerConfig()
	if err != nil {
		return err
	}
	objects, err := newObjectStore(cfg.objectStore)
	if err != nil {
		return err
	}
	var storeOptions []persistence.OpenOption
	if cfg.databaseMaxConns > 0 {
		storeOptions = append(storeOptions, persistence.WithMaxConns(cfg.databaseMaxConns))
	}
	storeOptions = append(storeOptions, persistence.WithObjectStore(objects))
	store, err := migrateAndOpenStore(signalCtx, cfg.databaseURL, cfg.requestTiming, storeOptions...)
	if err != nil {
		return err
	}
	defer closeIntoResult("PostgreSQL store", store.Close, &err)
	ready := newReadiness(store.Ping)
	// Verify the bucket before the web server serves or runs River jobs
	// (ADR 0199 §8).
	if err := checkObjectStoreBucket(signalCtx, objects, cfg.objectStore); err != nil {
		return err
	}
	log.Print("object store bucket checked")
	libraryFiles := libraryfile.NewStore(objects)
	if err := classical.Reconcile(signalCtx, store, classical.ManifestJSONL); err != nil {
		return fmt.Errorf("reconcile Classical catalog manifest: %w", err)
	}
	log.Print("classical catalog manifest reconciled")
	conversion, err := analysis.ConvertLegacyClassicalBooks(signalCtx, store)
	if err != nil {
		// Conversion is a fail-closed catalog precondition, not a startup gate:
		// existing Books stay readable and Add/preparation remain unavailable
		// until a later start converts the legacy rows.
		log.Printf("classical catalog legacy conversion could not run; catalog remains fail-closed: %v", err)
	} else {
		log.Printf("classical catalog legacy conversion: converted=%d unpublished=%d withdrawn=%d evidence_differs=%d skipped=%d",
			conversion.Converted, conversion.Unpublished, conversion.Withdrawn, conversion.EvidenceDiffers, conversion.Skipped)
	}
	nlp, err := analyzer.NewGRPCAnalyzer("")
	if err != nil {
		return err
	}
	defer closeIntoResult("NLP analyzer", nlp.Close, &err)
	llmConfig, err := enrichment.LLMConfigFromEnv()
	if err != nil {
		return err
	}
	dictionaryIndex, hasDictionaryIndex, err := openOptionalDictionaryIndex(signalCtx)
	if err != nil {
		return err
	}
	defer closeIntoResult("dictionary index", dictionaryIndex.Close, &err)
	// A signal that arrived during startup stops it here, before River starts.
	if err := signalCtx.Err(); err != nil {
		return err
	}
	deps, err := startServerDependencies(ctx, cfg, store, nlp, dictionaryIndex, llmConfig, libraryFiles, objects)
	if err != nil {
		return err
	}
	// The one River stop, for a signal shutdown and for a startup failure
	// alike, so it is bounded once inside Compose's grace period.
	defer stopRiverClient(deps.riverClient, &err, cfg.riverSoftStopTimeout, cfg.riverHardStopTimeout)
	handler, preparation, err := buildWebHandler(ctx, cfg, store, dictionaryIndex, hasDictionaryIndex, deps)
	if err != nil {
		return err
	}
	mux := newServerHandler(cfg, store, handler, preparation, deps.capabilities, libraryFiles, ready)
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.addr)
	if err != nil {
		return err
	}
	log.Print("mouseion web server listening")
	return serveUntilShutdown(signalCtx, newHTTPServer(cfg.addr, mux), listener, cfg.httpShutdownTimeout, ready)
}

// startupResult turns a startup step cancelled by a shutdown signal into a
// clean stop, as a signal does once the server is serving. Anything else,
// including a cancellation with no signal, stays a failure.
func startupResult(signalCtx context.Context, err error) error {
	if err != nil && signalCtx.Err() != nil && errors.Is(err, context.Canceled) {
		log.Printf("startup interrupted by shutdown signal: %v", err)
		return nil
	}
	return err
}

// workerStopper is the part of the River client the shutdown sequence uses.
type workerStopper interface {
	Stop(ctx context.Context) error
	StopAndCancel(ctx context.Context) error
}

// serveUntilShutdown serves on listener until it fails or ctx is cancelled.
// On cancellation it stops accepting requests and drains the HTTP server; the
// caller stops the workers afterwards. A shutdown that ctx initiated returns
// nil; http.ErrServerClosed is not an error.
func serveUntilShutdown(ctx context.Context, srv *http.Server, listener net.Listener, httpTimeout time.Duration, ready *readinessState) error {
	serveErr := make(chan error, 1)
	if ready != nil {
		ready.markReady()
	}
	go func() { serveErr <- srv.Serve(listener) }()
	select {
	case err := <-serveErr:
		return serveResult(err)
	case <-ctx.Done():
	}
	if ready != nil {
		ready.beginShutdown()
	}
	log.Print("shutdown signal received; stopping")
	// ctx is already cancelled; the drain gets its own deadline.
	httpCtx, cancelHTTP := context.WithTimeout(context.WithoutCancel(ctx), httpTimeout)
	defer cancelHTTP()
	var result error
	if err := srv.Shutdown(httpCtx); err != nil {
		// Handlers outlasted the drain; close their connections. That is
		// not a failed shutdown.
		log.Printf("HTTP drain incomplete after %s; closing connections: %v", httpTimeout, err)
		result = srv.Close()
	}
	return errors.Join(result, serveResult(<-serveErr))
}

// serveResult is the error Serve returned, without the http.ErrServerClosed
// that every Shutdown or Close produces.
func serveResult(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// stopWorkers lets running jobs finish for softTimeout, then cancels them for
// at most hardTimeout. River records a job cancelled this way as interrupted
// and runs it again on the next start.
func stopWorkers(workers workerStopper, softTimeout, hardTimeout time.Duration) error {
	softCtx, cancelSoft := context.WithTimeout(context.Background(), softTimeout)
	defer cancelSoft()
	if err := workers.Stop(softCtx); err == nil {
		return nil
	}
	// softCtx has expired; the hard stop gets its own deadline.
	hardCtx, cancelHard := context.WithTimeout(context.WithoutCancel(softCtx), hardTimeout)
	defer cancelHard()
	if err := workers.StopAndCancel(hardCtx); err != nil {
		return fmt.Errorf("stop analysis workers: %w", err)
	}
	return nil
}

// loadServerConfig validates the environment every start depends on: a
// database URL and the listen address. It never opens a dependency.
func loadServerConfig() (serverConfig, error) {
	if strings.TrimSpace(os.Getenv("MOUSEION_COOKIE_SECURE")) != "" {
		log.Print("mouseion: MOUSEION_COOKIE_SECURE is no longer read; set MOUSEION_PUBLIC_URL instead")
	}
	databaseURL, err := databaseURLFromEnv()
	if err != nil {
		return serverConfig{}, err
	}
	databaseMaxConns, err := databaseMaxConnsFromEnv()
	if err != nil {
		return serverConfig{}, err
	}
	addr := os.Getenv("MOUSEION_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	acquisitionTempDir, err := acquisitionTempDirFromEnv()
	if err != nil {
		return serverConfig{}, err
	}
	objectStore, err := objectStoreConfigFromEnv()
	if err != nil {
		return serverConfig{}, err
	}
	requestTiming, err := reqtiming.ParseMode(os.Getenv(reqtiming.EnvVar))
	if err != nil {
		return serverConfig{}, err
	}
	publicAddress, err := webauth.ParsePublicAddress(os.Getenv(webauth.PublicURLEnvVar))
	if err != nil {
		return serverConfig{}, err
	}
	return serverConfig{
		requestTiming:        requestTiming,
		databaseURL:          databaseURL,
		databaseMaxConns:     databaseMaxConns,
		addr:                 addr,
		publicAddress:        publicAddress,
		sessionLifetime:      24 * time.Hour,
		acquisitionTempDir:   acquisitionTempDir,
		objectStore:          objectStore,
		httpShutdownTimeout:  defaultHTTPShutdownTimeout,
		riverSoftStopTimeout: defaultRiverSoftStopTimeout,
		riverHardStopTimeout: defaultRiverHardStopTimeout,
	}, nil
}

// databaseMaxConnsFromEnv reads MOUSEION_DATABASE_MAX_CONNS. Unset or blank
// leaves pgx's CPU-based pool sizing; any other value must be a whole number
// from 2 to 1000 so a typo cannot silently cap or uncap the pool.
func databaseMaxConnsFromEnv() (int, error) {
	raw := strings.TrimSpace(os.Getenv("MOUSEION_DATABASE_MAX_CONNS"))
	if raw == "" {
		return 0, nil
	}
	maxConns, err := strconv.Atoi(raw)
	if err != nil || maxConns < 2 || maxConns > 1000 {
		return 0, fmt.Errorf("invalid MOUSEION_DATABASE_MAX_CONNS %q: must be a whole number from 2 to 1000", raw)
	}
	return maxConns, nil
}

// Environment variables of the S3-compatible object store (ADR 0199 §8).
const (
	s3EndpointEnv        = "MOUSEION_S3_ENDPOINT"
	s3BucketEnv          = "MOUSEION_S3_BUCKET"
	s3AccessKeyIDEnv     = "MOUSEION_S3_ACCESS_KEY_ID"
	s3SecretAccessKeyEnv = "MOUSEION_S3_SECRET_ACCESS_KEY" //nolint:gosec // environment variable name, not a credential
	s3RegionEnv          = "MOUSEION_S3_REGION"
)

// wait-s3 readiness polling for the garage-init one-shot Compose service.
const (
	waitS3Timeout  = 60 * time.Second
	waitS3Interval = 500 * time.Millisecond
)

// objectStoreConfigFromEnv reads and validates the five object-store settings
// with objectstore.ValidateS3Options. Every setting is required, so a missing
// one stops startup with its own environment variable name.
func objectStoreConfigFromEnv() (objectstore.S3Options, error) {
	cfg := objectstore.S3Options{
		Endpoint:        strings.TrimSpace(os.Getenv(s3EndpointEnv)),
		Bucket:          strings.TrimSpace(os.Getenv(s3BucketEnv)),
		Region:          strings.TrimSpace(os.Getenv(s3RegionEnv)),
		AccessKeyID:     strings.TrimSpace(os.Getenv(s3AccessKeyIDEnv)),
		SecretAccessKey: strings.TrimSpace(os.Getenv(s3SecretAccessKeyEnv)),
	}
	if err := objectstore.ValidateS3Options(cfg); err != nil {
		return objectstore.S3Options{}, s3EnvValidationError(err)
	}
	return cfg, nil
}

// s3EnvValidationError names the environment variable behind an
// objectstore.S3OptionsError.
func s3EnvValidationError(err error) error {
	var optionErr *objectstore.S3OptionsError
	if !errors.As(err, &optionErr) {
		return err
	}
	var env string
	switch optionErr.Field {
	case "endpoint":
		env = s3EndpointEnv
	case "bucket":
		env = s3BucketEnv
	case "region":
		env = s3RegionEnv
	case "accessKeyID":
		env = s3AccessKeyIDEnv
	case "secretAccessKey":
		env = s3SecretAccessKeyEnv
	default:
		return err
	}
	if strings.HasSuffix(optionErr.Reason, "is required") {
		return fmt.Errorf("%s is required", env)
	}
	return fmt.Errorf("invalid %s: %s", env, optionErr.Reason)
}

// newObjectStore builds the S3 client from the configured store settings
// without contacting the bucket.
func newObjectStore(cfg objectstore.S3Options) (objectstore.Store, error) {
	store, err := objectstore.NewS3(cfg)
	if err != nil {
		return nil, fmt.Errorf("configure object store (%s, %s): %w", s3EndpointEnv, s3BucketEnv, err)
	}
	return store, nil
}

// checkObjectStoreBucket verifies the configured bucket with HeadBucket on the
// shared client. A failure names the store settings without revealing the
// secret, so a misconfigured endpoint or key stops startup immediately
// (ADR 0199 §8).
func checkObjectStoreBucket(ctx context.Context, store objectstore.Store, cfg objectstore.S3Options) error {
	if err := store.CheckBucket(ctx); err != nil {
		return fmt.Errorf("object store check failed for %s=%q, %s=%q (%s/%s): %w",
			s3EndpointEnv, cfg.Endpoint, s3BucketEnv, cfg.Bucket, s3AccessKeyIDEnv, s3SecretAccessKeyEnv, err)
	}
	return nil
}

// waitForObjectStore polls the bucket until it is reachable or timeout passes.
// It gates the garage-init Compose service; the retry loop handles a store
// that is still starting when the service begins.
func waitForObjectStore(ctx context.Context, cfg objectstore.S3Options, timeout, interval time.Duration) error {
	store, err := newObjectStore(cfg)
	if err != nil {
		return err
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		attemptCtx, cancelAttempt := context.WithTimeout(waitCtx, 10*time.Second)
		err := store.CheckBucket(attemptCtx)
		cancelAttempt()
		if err == nil {
			return nil
		}
		select {
		case <-waitCtx.Done():
			return fmt.Errorf("object store did not become reachable within %s (%s=%q, %s=%q): %w",
				timeout, s3EndpointEnv, cfg.Endpoint, s3BucketEnv, cfg.Bucket, errors.Join(err, waitCtx.Err()))
		case <-ticker.C:
		}
	}
}

// runCheckObjects verifies every object the database references without
// changing the database or the bucket: it runs no migrations, starts no River
// client and writes no object. It prints each missing or damaged object and a
// summary, and returns an error when any problem is found.
func runCheckObjects(ctx context.Context, out io.Writer) (err error) {
	databaseURL, cfg, err := checkObjectsConfigFromEnv()
	if err != nil {
		return err
	}
	store, err := persistence.Open(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer closeIntoResult("PostgreSQL store", store.Close, &err)
	objects, err := newObjectStore(cfg)
	if err != nil {
		return err
	}
	return checkObjectsAndReport(ctx, out, objects, store)
}

// checkObjectsAndReport runs the object check and prints its report. It returns
// an error when the check cannot run or when any referenced object is missing
// or damaged.
func checkObjectsAndReport(ctx context.Context, out io.Writer, objects objectstore.Store, references objectcleanup.ReferenceLister) error {
	report, err := objectcleanup.CheckObjects(ctx, objects, references)
	if err != nil {
		return err
	}
	if err := objectcleanup.WriteCheckReport(out, report); err != nil {
		return fmt.Errorf("write check report: %w", err)
	}
	if report.Failed() {
		return fmt.Errorf("check-objects: %d missing, %d damaged", len(report.Missing), len(report.Damaged))
	}
	return nil
}

// checkObjectsConfigFromEnv reads only the settings check-objects needs: the
// database URL and the five object-store settings.
func checkObjectsConfigFromEnv() (string, objectstore.S3Options, error) {
	databaseURL, err := databaseURLFromEnv()
	if err != nil {
		return "", objectstore.S3Options{}, err
	}
	cfg, err := objectStoreConfigFromEnv()
	if err != nil {
		return "", objectstore.S3Options{}, err
	}
	return databaseURL, cfg, nil
}

// databaseURLFromEnv reads the required database URL without loading any other
// server settings.
func databaseURLFromEnv() (string, error) {
	databaseURL := os.Getenv("MOUSEION_DATABASE_URL")
	if databaseURL == "" {
		return "", errors.New("MOUSEION_DATABASE_URL is required")
	}
	return databaseURL, nil
}

// acquisitionTempDirFromEnv resolves where acquisition streams Catalog files.
// An explicitly configured directory must already exist, so a typo stops
// startup instead of the first preparation.
func acquisitionTempDirFromEnv() (string, error) {
	dir := strings.TrimSpace(os.Getenv("MOUSEION_ACQUISITION_TEMP_DIR"))
	if dir == "" {
		return "", nil
	}
	info, err := os.Stat(dir) //nolint:gosec // the operator configures this directory; it is not untrusted request input.
	if err != nil {
		return "", fmt.Errorf("invalid MOUSEION_ACQUISITION_TEMP_DIR: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("invalid MOUSEION_ACQUISITION_TEMP_DIR: not a directory")
	}
	return dir, nil
}

// migrateAndOpenStore migrates before opening, so the shared store only ever
// talks to the current schema.
func migrateAndOpenStore(ctx context.Context, databaseURL string, timing reqtiming.Mode, extra ...persistence.OpenOption) (*persistence.PostgresStore, error) {
	if err := persistence.Migrate(databaseURL); err != nil {
		return nil, err
	}
	var opts []persistence.OpenOption
	if timing != reqtiming.Off {
		opts = append(opts, persistence.WithRequestTiming())
	}
	opts = append(opts, extra...)
	store, err := persistence.Open(ctx, databaseURL, opts...)
	if err != nil {
		return nil, err
	}
	// A Lookup stored or a digest linked queues the Book's resolution in the same
	// transaction (ADR 0010), so the job is never lost to a crash.
	store.SetLookupResolutionEnqueuer(analysis.EnqueueLookupResolutionTx)
	// Highlights follow the same rule: stored, changed, or their digest linked.
	store.SetHighlightResolutionEnqueuer(analysis.EnqueueHighlightResolutionTx)
	// A push that adds a Position report to a linked digest queues the Book's
	// anchoring the same way; the job runs on River, never in the kosync request.
	store.SetPositionAnchorEnqueuer(analysis.EnqueuePositionAnchorsTx)
	// A Read span batch or a Document link queues the Book's placement the same
	// way; the job re-reads the EPUB on River, never in the request.
	store.SetReadSpanPlacementEnqueuer(analysis.EnqueueReadSpanPlacementsTx)
	// A word withdrawn from Study queues the check of the learner's withdrawn
	// words the same way, so its return never waits on a Study page request.
	store.SetStudyWithdrawalReviewEnqueuer(func(ctx context.Context, tx pgx.Tx, owner, language string) error {
		return study.EnqueueWithdrawnReviewTx(ctx, store, tx, owner, language, time.Now)
	})
	return store, nil
}

// registerClassicalWorkers registers the Classical preparation, generation and
// translation workers over the embedded catalog layers and manifest, and
// returns the preparation worker so its River client can be attached later.
func registerClassicalWorkers(workers *river.Workers, store *persistence.PostgresStore, tempDir string, libraryFiles libraryfile.Store) (*analysis.ClassicalPreparationWorker, error) {
	layers, err := classical.ParseLayers(classical.LayersJSON)
	if err != nil {
		return nil, fmt.Errorf("parse Classical catalog layers: %w", err)
	}
	classicalDefinitions, err := classical.ParseDefinitions(classical.ManifestJSONL)
	if err != nil {
		return nil, fmt.Errorf("parse Classical catalog manifest: %w", err)
	}
	worker := analysis.AddClassicalPreparationWorker(workers, store, analysis.ClassicalPreparationConfig{
		Layers:      layers,
		Definitions: classicalDefinitions,
		TempDir:     tempDir,
	}, time.Now)
	analysis.AddClassicalTranslationWorker(workers, store, analysis.ClassicalPreparationConfig{
		Layers:  layers,
		TempDir: tempDir,
	})
	analysis.AddClassicalGenerationWorker(workers, store, analysis.ClassicalPreparationConfig{
		Layers:      layers,
		Definitions: classicalDefinitions,
		TempDir:     tempDir,
	}, libraryFiles)
	return worker, nil
}

// startServerDependencies builds every long-lived client and provider and
// starts the River client, in the order the request handlers and workers expect.
func startServerDependencies(ctx context.Context, cfg serverConfig, store *persistence.PostgresStore, nlp *analyzer.GRPCAnalyzer, dictionaryIndex *dictionary.Index, llmConfig enrichment.LLMConfig, libraryFiles libraryfile.Store, objects objectstore.Store) (*serverDependencies, error) {
	authService := auth.New(store, cfg.sessionLifetime, time.Now)
	authHandler := webauth.New(authService, cfg.publicAddress, cfg.sessionLifetime)
	epubService := epub.NewService(store, time.Now)
	translationProvider, err := enrichment.NewConfiguredLLMProvider(llmConfig, nil)
	if err != nil {
		return nil, err
	}
	capabilities := analyzer.NewCachedCapabilityProvider(nlp, 5*time.Minute, time.Now)
	idiomLanguages, err := study.IdiomLanguagesFromEnv()
	if err != nil {
		return nil, err
	}
	var codec *enrichment.TranslationCodec
	if llmConfig.Enabled {
		codec, err = enrichment.NewTranslationCodec(llmConfig)
		if err != nil {
			return nil, err
		}
	}
	workers := river.NewWorkers()
	catchUpWorker := readingintent.AddCatchUpWorker(workers)
	generationCatchUpWorker := readingintent.AddGenerationCatchUpWorker(workers)
	sourcecheck.AddWorker(workers, store)
	objectcleanup.AddWorker(workers, objects, store, time.Now)
	classicalWorker, err := registerClassicalWorkers(workers, store, cfg.acquisitionTempDir, libraryFiles)
	if err != nil {
		return nil, err
	}
	acquisitionWorker := analysis.AddEPUBAcquisitionWorker(workers, store)
	studyIdioms, err := newStudyIdioms(ctx, dictionaryIndex, idiomLanguages, codec)
	if err != nil {
		return nil, err
	}
	studyWorkers := registerStudyWorker(workers, store, translationProvider, codec, dictionaryIndex, studyIdioms)
	riverClient, err := newRiverClient(ctx, store, nlp, capabilities, workers, dictionaryIndex, libraryFiles)
	if err != nil {
		return nil, err
	}
	acquisitionWorker.WithLibraryFiles(analysis.LibraryFileAcquisition{
		Files: store,
		Read:  libraryFiles.Read,
		Import: func(ctx context.Context, owner, language, bookID string, file epub.LocalFile) (epub.ImportResult, error) {
			return epub.ImportBytes(ctx, epubService, owner, language, bookID, file)
		},
	})
	attachEPUBAcquisitionAnalysis(acquisitionWorker, store, riverClient)
	// The preparation worker enqueues the separate translation import only after
	// the analysis publishes, so the client is attached after construction.
	classicalWorker.Client = riverClient
	sourceStructureChecks := sourcecheck.NewService(store, riverClient, sourcecheck.ConfiguredTarget())
	epubService.WithSourceStructureCheckEnqueuer(sourceStructureChecks)
	studyService := study.NewService(store, riverClient, time.Now).WithDictionaryPin(studyDictionaryPin(dictionaryIndex)).WithIdioms(studyIdioms)
	studyWorkers.plan.Planner = studyService
	studyWorkers.rollover.Planner = studyService
	studyWorkers.prepareAhead.Planner = studyService
	studyWorkers.withdrawn.Reviewer = studyService
	// The day rollover is the one trigger no request can supply: it queues the
	// day's Review-context preparation even when Today is never opened. The
	// prepare-ahead job also runs two hours earlier, so yesterday's reading is
	// prepared for the 05:00 plan without Study being opened.
	riverClient.PeriodicJobs().Add(study.StudyDayRolloverPeriodicJob())
	riverClient.PeriodicJobs().Add(study.StudyPrepareAheadPeriodicJob())
	// The sweep deletes objects no row references once they are past the grace
	// period, replacing every inline Library file deletion (ADR 0199 §5).
	riverClient.PeriodicJobs().Add(objectcleanup.ObjectCleanupPeriodicJob())
	if err := sourceStructureChecks.EnqueueStartupChecks(ctx); err != nil {
		return nil, fmt.Errorf("schedule source structure checks: %w", err)
	}
	if err := riverClient.Start(ctx); err != nil {
		return nil, err
	}
	return &serverDependencies{
		authService:             authService,
		authHandler:             authHandler,
		capabilities:            capabilities,
		riverClient:             riverClient,
		studyService:            studyService,
		catchUpWorker:           catchUpWorker,
		generationCatchUpWorker: generationCatchUpWorker,
	}, nil
}

// idiomIndexVersion stamps Idiom candidate counts with the matching rules, the
// dictionary index version, the reviewed German function-word list version and
// a digest of its idiom entries and filters (which carry the reviewed idiom
// list), so a change to any of them rebuilds the counts.
func idiomIndexVersion(ctx context.Context, dictionaryIndex *dictionary.Index) (string, error) {
	digest, err := dictionaryIndex.IdiomDigest(ctx)
	if err != nil {
		return "", fmt.Errorf("fingerprint idiom entries: %w", err)
	}
	functionWords, err := dictionaryIndex.IdiomFunctionWordsVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("read idiom function-word version: %w", err)
	}
	return persistence.IdiomIndexVersion(dictionaryIndex.Version(), functionWords, digest), nil
}

// newRiverClient registers the Idiom candidate count rebuild, which derives
// counts against the loaded dictionary index and stamps them with its idiom
// version, and builds the River client over the complete worker set. Position
// anchoring and Read span placement read the Library file store, so a generated
// classical file's Device data is placed inside its spine file.
func newRiverClient(ctx context.Context, store *persistence.PostgresStore, nlp *analyzer.GRPCAnalyzer, capabilities analyzer.CapabilityProvider, workers *river.Workers, dictionaryIndex *dictionary.Index, files libraryfile.Store) (*river.Client[pgx.Tx], error) {
	version, err := idiomIndexVersion(ctx, dictionaryIndex)
	if err != nil {
		return nil, err
	}
	analysis.AddIdiomCountsWorker(workers, store, dictionaryIndex, version)
	analysis.AddConstructionRebuildWorker(workers, store)
	analysis.AddPositionAnchorWorker(workers, store, files, time.Now)
	analysis.AddReadSpanPlacementWorker(workers, store, files, time.Now)
	analysis.AddRefusedReadSpanPlacementCatchUpWorker(workers, store)
	return analysis.NewClient(store.Pool(), store, nlp, capabilities, time.Now, workers)
}

// studyDictionaryPin reads the loaded dictionary index's pin for a language, so
// Study tries a no-dictionary-entry word again when the index is rebuilt. It is
// empty for a language with no dictionary, and without an index.
func studyDictionaryPin(dictionaryIndex *dictionary.Index) func(language string) string {
	return func(language string) string {
		if dictionaryIndex == nil {
			return ""
		}
		return studyrules.DictionaryPin(dictionaryIndex, cardpolicy.For(language))
	}
}

// newStudyIdioms is Study's Idiom switch over the dictionary's idiom index: a
// language's Idioms are candidates, and its words' sentences avoid Idiom
// candidates, only when the operator enabled it and its idiom-card payload
// assessment is recorded, the gate ADR 0137 sets. The
// counts it reads are the ones stamped with the same idiom index version. It is
// nil without a dictionary index or an enabled language.
func newStudyIdioms(ctx context.Context, dictionaryIndex *dictionary.Index, idiomLanguages map[string]bool, codec *enrichment.TranslationCodec) (*study.IdiomAvoidance, error) {
	var idioms *study.IdiomAvoidance
	if dictionaryIndex == nil || len(idiomLanguages) == 0 {
		return idioms, nil
	}
	version, err := idiomIndexVersion(ctx, dictionaryIndex)
	if err != nil {
		return nil, err
	}
	return &study.IdiomAvoidance{Index: dictionaryIndex, Enabled: study.IdiomSwitch(idiomLanguages, enrichment.ProviderAssessments(), codec), IndexVersion: version}, nil
}

// registerStudyWorker registers the Study material worker. The translation
// provider is the configured one; Study asks it for a contextual Gloss
// only from a job, never from a request.
//
// The day rollover worker queues planning for every learner and Study language,
// so Review contexts are ready after the rollover without Today being opened
// (ADR 0157 §7).
//
// With a language's idiom switch on, a word's material and Review context
// prefer a sentence outside every Idiom candidate (ADR 0137 §3).
//
// A source-evidence language's material (ADR 0138) also reads the imported
// dictionary and the Book's passage translations, and sends its evidence-assisted
// pass payload only while that assessment is recorded. Its Review contexts run
// that pass per occurrence and then the separate source-evidence agreement
// variant, which is sent only while its own assessment is recorded. Without a dictionary
// index such a word waits instead of being recorded as having no entry.
func registerStudyWorker(workers *river.Workers, store *persistence.PostgresStore, provider enrichment.TranslationProvider, codec *enrichment.TranslationCodec, dictionaryIndex *dictionary.Index, idioms *study.IdiomAvoidance) studyWorkers {
	enricher := enrichment.NewService(enrichment.Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 3}, provider)
	assessments := enrichment.ProviderAssessments()
	evidence := &study.SourceEvidence{
		Translations: store,
		MaySend: func(language string) error {
			return assessments.MaySend(enrichment.StudyEvidenceAssistedPassKind(language), language, codec)
		},
	}
	if dictionaryIndex != nil {
		evidence.Lexical = dictionaryIndex
		evidence.Available = func(policy cardpolicy.Policy) bool {
			switch policy.Entries {
			case cardpolicy.EntryLSJ:
				return dictionaryIndex.AncientGreekLSJAvailable()
			case cardpolicy.EntryLewisShort:
				return dictionaryIndex.LatinLSAvailable()
			case cardpolicy.EntryNone:
			}
			return false
		}
	}
	study.AddMaterialWorker(workers, store, enricher, evidence, idioms, evidence.Lexical)
	planWorker := study.AddPlanWorker(workers)
	rolloverWorker := study.AddDayRolloverWorker(workers)
	prepareAheadWorker := study.AddStudyPrepareAheadWorker(workers)
	withdrawnWorker := study.AddWithdrawnReviewWorker(workers)
	// Review contexts use the agreement payload; a Mature review rotates to
	// another sentence where the word has its Learned meaning (ADR 0157 §3). A
	// source-evidence language's context runs the pass per occurrence and then
	// the separate source-evidence agreement variant.
	study.AddReviewContextWorker(workers, store, enricher, func(language string) error {
		return assessments.MaySend(enrichment.LearnedMeaningAgreementPayload, language, codec)
	}, evidence, func(language string) error {
		return assessments.MaySend(enrichment.LearnedMeaningAgreementSourceEvidencePayload, language, codec)
	}, idioms)
	return studyWorkers{plan: planWorker, rollover: rolloverWorker, prepareAhead: prepareAheadWorker, withdrawn: withdrawnWorker}
}

// studyWorkers are the Study workers whose dependencies are attached once the
// River client and the Study service exist.
type studyWorkers struct {
	plan         *study.PlanWorker
	rollover     *study.DayRolloverWorker
	prepareAhead *study.StudyPrepareAheadWorker
	withdrawn    *study.WithdrawnReviewWorker
}

// attachEPUBAcquisitionAnalysis supplies the analysis submission the worker
// uses after an import, once the River client exists.
func attachEPUBAcquisitionAnalysis(worker *analysis.EPUBAcquisitionWorker, store *persistence.PostgresStore, client *river.Client[pgx.Tx]) {
	var pool *pgxpool.Pool
	if store != nil {
		pool = store.Pool()
	}
	service := analysis.NewService(pool, client)
	if store != nil {
		service = service.WithStore(store)
	}
	worker.Analysis = service
}

// buildWebHandler assembles the web
// application from the dependencies the workers share.
func buildWebHandler(ctx context.Context, cfg serverConfig, store *persistence.PostgresStore, dictionaryIndex *dictionary.Index, hasDictionaryIndex bool, deps *serverDependencies) (*webapp.Handler, readingintent.Preparation, error) {
	analysisService := analysis.NewService(store.Pool(), deps.riverClient).WithStore(store).WithCapabilities(deps.capabilities).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)
	if err := analysisService.EnqueueMissingBrowseCountRebuilds(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Vocabulary Browse counts: %w", err)
	}
	idiomVersion, err := idiomIndexVersion(ctx, dictionaryIndex)
	if err != nil {
		return nil, nil, err
	}
	if err := analysisService.EnqueueMissingIdiomCountRebuilds(ctx, idiomVersion); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Idiom candidate counts: %w", err)
	}
	if err := analysisService.EnqueueMissingLookupResolutions(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Lookup resolutions: %w", err)
	}
	if err := analysisService.EnqueueMissingHighlightResolutions(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Highlight resolutions: %w", err)
	}
	if err := analysisService.EnqueueMissingPositionAnchors(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing position anchors: %w", err)
	}
	if err := analysisService.EnqueueMissingReadSpanPlacements(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Read span placements: %w", err)
	}
	if err := analysisService.EnqueueRefusedReadSpanPlacements(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule refused Read span placements: %w", err)
	}
	if err := analysisService.EnqueueMissingConstructionRebuilds(ctx); err != nil {
		return nil, nil, fmt.Errorf("schedule missing Construction occurrences: %w", err)
	}
	storeDeps := webapp.StoreDependencies{Shell: store, MyBooks: store, Reading: store, Vocabulary: store, VocabularyBooks: store, Catalogs: store, CatalogueRead: store, Jobs: store, Study: store, Devices: auth.NewDeviceService(store, time.Now), DeviceReadSpans: store, UnlinkedDocuments: store, AmbiguousDocuments: store, DocumentUnlinks: store, CalibreLibraries: auth.NewCalibreService(store, time.Now), PushProvenance: store, AnalysisExport: store, Lookups: store, Highlights: store, ReadingTime: store, ReadSpans: store, OlderCopyDevices: store, ReadingShare: store, Encounters: store, ReadingFeed: store, SnapshotConvention: store, SnapshotText: store}
	lemmaReview := lemmareview.New(lemmareview.Config{Store: store, BrowseCounts: analysisService})
	preparation, err := readingintent.NewPreparation(readingintent.PreparationConfig{
		Classical:       analysisService,
		Analysis:        analysisService,
		EPUBAcquisition: analysisService,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize reading intent preparation: %w", err)
	}
	// The switchover catch-up prepares every Book in Reading whose analysis is
	// not in effect. It is one durable job: a restart reuses the settled job
	// instead of scanning again.
	catchUp := readingintent.NewCatchUp(store, preparation, analysisService)
	deps.catchUpWorker.CatchUp = catchUp
	if err := readingintent.EnqueueCatchUp(ctx, deps.riverClient); err != nil {
		return nil, nil, fmt.Errorf("schedule preparation catch-up: %w", err)
	}
	// The Device-file sweep is its own job and runs at every startup. It is
	// unique only while live, so a settled sweep never hides a later start.
	deps.generationCatchUpWorker.CatchUp = catchUp
	if err := readingintent.EnqueueGenerationCatchUp(ctx, deps.riverClient); err != nil {
		return nil, nil, fmt.Errorf("schedule generation catch-up: %w", err)
	}
	readingIntent, err := readingintent.New(readingintent.Config{
		Books:       store,
		Preparation: preparation,
		Generation:  analysisService,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize reading intent: %w", err)
	}
	var studyDictionary enrichment.LexicalProvider
	if hasDictionaryIndex {
		studyDictionary = dictionaryIndex
	}
	webHandler, err := webapp.NewWithError(webapp.Services{Dictionary: studyDictionary, Auth: deps.authService, WebAuth: deps.authHandler, Store: storeDeps, Analysis: analysisService, AnalysisUpdates: analysisService, SourceStructures: analysisService, ClassicalPreparation: analysisService, EPUBAcquisition: analysisService, ReadingIntent: readingIntent, AnalysisInsights: analysisinsights.NewService(store), Study: deps.studyService, StudyScheduler: studyrules.NewScheduler(), StudyRecaller: studyrules.NewScheduler(), Capabilities: deps.capabilities, LemmaReview: lemmaReview, PublicAddress: cfg.publicAddress, SessionLifetime: cfg.sessionLifetime, Clock: time.Now})
	if err != nil {
		return nil, nil, fmt.Errorf("initialize web application: %w", err)
	}
	return webHandler, preparation, nil
}

// newServerHandler assembles the server's top-level handler: the outer mux
// with the liveness and readiness routes, static files, the Device protocols,
// the Reading feed and the web application, wrapped with request timing and
// with HSTS when the public URL is https:// (ADR 0201 §5).
func newServerHandler(cfg serverConfig, store *persistence.PostgresStore, webHandler http.Handler, preparation readingintent.Preparation, capabilities analyzer.CapabilityProvider, libraryFiles libraryfile.Store, ready *readinessState) http.Handler {
	mux := newServerMux()
	mux.HandleFunc("GET /readyz", ready.handleReadyz)
	mux.Handle("/static/", webapp.StaticHandler())
	// Device protocols sit outside the session-authenticated web handler: they
	// take a Device credential in headers and never the session cookie.
	mux.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(auth.NewDeviceService(store, time.Now), store, time.Now))
	// The KOReader plugin's own surface takes the same Device credential.
	mux.Handle(webauth.KoreaderPrefix+"/", webauth.NewKoreader(auth.NewDeviceService(store, time.Now), store, store, store, store, store, time.Now))
	// The Calibre push surface sits beside it for the same reason: it takes a
	// Calibre library credential in headers, never the session cookie or CSRF.
	calibrePush := &calibrepush.Service{
		Store: store, Preparation: preparation, Capabilities: capabilities,
		Files: libraryFiles, Clock: time.Now,
	}
	mux.Handle(webauth.CalibrePrefix+"/", webauth.NewCalibre(auth.NewCalibreService(store, time.Now), calibrePush, http.HandlerFunc(calibrePush.ServeCheck)))
	// The Reading feed sits beside them: it takes Device Basic credentials and
	// serves the paths whole, so the bare /opds is registered as well as its
	// subtree and never redirects.
	feed := webauth.RequireDeviceBasic(auth.NewDeviceService(store, time.Now), readingfeed.New(store, libraryFiles, time.Now))
	mux.Handle(webauth.OPDSPrefix, feed)
	mux.Handle(webauth.OPDSPrefix+"/", feed)
	mux.Handle("/", webHandler)
	return withStrictTransportSecurity(cfg.publicAddress, reqtiming.Middleware(cfg.requestTiming, nil, mux))
}

// newServerMux builds the outer mux and the liveness route that answers before
// the web application is ready.
func newServerMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fmt.Fprintln(w, "ok"); err != nil {
			log.Printf("write health response: %v", err)
		}
	})
	return mux
}

// stopRiverClient stops the workers in stages (stopWorkers), joining a stop
// failure with any in-flight result so a shutdown problem never masks a
// startup one.
func stopRiverClient(client workerStopper, result *error, softTimeout, hardTimeout time.Duration) { //nolint:gocritic // ptrToRefParam: an out-parameter lets deferred calls join errors into the caller's named result
	stopErr := stopWorkers(client, softTimeout, hardTimeout)
	if stopErr == nil {
		return
	}
	if *result == nil {
		*result = stopErr
	} else {
		*result = errors.Join(*result, stopErr)
	}
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: serverReadHeaderTimeout,
		ReadTimeout:       serverReadTimeout,
		WriteTimeout:      serverWriteTimeout,
		IdleTimeout:       serverIdleTimeout,
	}
}

func closeIntoResult(name string, closeFn func() error, result *error) { //nolint:gocritic // ptrToRefParam: an out-parameter lets deferred calls join errors into the caller's named result
	if closeErr := closeFn(); closeErr != nil {
		closeErr = fmt.Errorf("close %s: %w", name, closeErr)
		if *result == nil {
			*result = closeErr
		} else {
			*result = errors.Join(*result, closeErr)
		}
	}
}

// runHealthcheck probes the server's own /healthz endpoint. It runs as the
// image entrypoint's `healthcheck` subcommand, since the distroless image has
// no shell or network utility for a Compose CMD-SHELL check.
func runHealthcheck(ctx context.Context) error {
	target, err := healthcheckURL(os.Getenv("MOUSEION_HTTP_ADDR"))
	if err != nil {
		return err
	}
	return probeHealth(ctx, target, &http.Client{Timeout: 5 * time.Second})
}

func healthcheckURL(addr string) (string, error) {
	if strings.TrimSpace(addr) == "" {
		addr = ":8080"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("invalid MOUSEION_HTTP_ADDR %q: %w", addr, err)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	if !loopbackHost(host) {
		return "", fmt.Errorf("MOUSEION_HTTP_ADDR host must be loopback, got %q", host)
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func probeHealth(ctx context.Context, target string, client *http.Client) (err error) {
	if err := validateHealthcheckTarget(target); err != nil {
		return err
	}
	probeClient := *client
	probeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// validateHealthcheckTarget permits only this process's loopback health endpoint.
	//nolint:gosec // the destination is constrained before the request is sent.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return err
	}
	//nolint:gosec // the destination is constrained before the request is sent.
	resp, err := probeClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if _, readErr := io.Copy(io.Discard, resp.Body); readErr != nil {
		return fmt.Errorf("read health endpoint %s: %w", target, readErr)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint %s returned %s", target, resp.Status)
	}
	return nil
}

func validateHealthcheckTarget(target string) error {
	parsed, err := url.Parse(target)
	if err != nil || parsed.User != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.Path != "/healthz" || parsed.RawQuery != "" || parsed.Fragment != "" || !loopbackHost(parsed.Hostname()) {
		return errors.New("healthcheck target must be the local HTTP health endpoint")
	}
	return nil
}

func loopbackHost(host string) bool {
	return host == "localhost" || (net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback())
}

// openOptionalDictionaryIndex opens the index named by MOUSEION_DICTIONARY_INDEX.
// An unset variable is the same absent state as a missing file.
func openOptionalDictionaryIndex(ctx context.Context) (*dictionary.Index, bool, error) {
	path := strings.TrimSpace(os.Getenv("MOUSEION_DICTIONARY_INDEX"))
	if path == "" {
		return nil, false, nil
	}
	return openDictionaryIndex(ctx, path)
}

// openDictionaryIndex loads the optional local dictionary index. An absent file
// means the operator has not derived the index, so glosses fall back to the
// morphology heuristic; it reports found=false and is a successful startup mode.
// A path that exists but is not a usable index is a misconfiguration and must
// not silently degrade card output.
func openDictionaryIndex(ctx context.Context, path string) (index *dictionary.Index, found bool, err error) {
	index, err = dictionary.OpenIndex(ctx, path)
	if err == nil {
		log.Print("dictionary index loaded")
		if skipped := index.SkippedGreekHeadwords(); skipped > 0 {
			//nolint:gosec // the count is an integer derived from the index, not user text.
			log.Printf("dictionary index skipped %d Ancient Greek headwords that failed admission", skipped)
		}
		return index, true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		log.Print("dictionary index not found; continuing without local glosses")
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("invalid dictionary index at %s: %w", path, err)
}
