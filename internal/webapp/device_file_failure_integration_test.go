//go:build integration

package webapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingfeed"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// generationFailureUnitKey is the synthetic whole-work Reading unit the
// device-file failure tests generate for.
const generationFailureUnitKey = "synthetic-generation-failure"

type deviceFileFailureHarness struct {
	ctx        context.Context
	store      *persistence.PostgresStore
	pool       *pgxpool.Pool
	handler    http.Handler
	service    *analysis.Service
	client     *river.Client[pgx.Tx]
	files      libraryfile.Store
	owner      domain.User
	bookID     string
	cookies    []*http.Cookie
	csrf       string
	definition domain.ReadingUnitDefinition
}

// newDeviceFileFailureHarness publishes a classical Book's analysis while its
// generation job waits, so a test can change the pinned source before the
// worker runs. It then starts the real generation worker.
func newDeviceFileFailureHarness(t *testing.T) *deviceFileFailureHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: generationFailureUnitKey, Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	owner := createAccount(t, ctx, store, "device-file-failure", "learner-password")
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, definition)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE reading_units SET constituent_books = 2, source_format = 'oga-conllu',
		source_layer = 'test-oga-text'
		WHERE definition_key = $1`, definition.Key)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: definition.SourceFileSHA256, Layer: "oga", FileName: definition.SourceFileName,
		Size: int64(len(data)), Content: data,
	}))
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	written, err := analysis.NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID: owner.ID, BookID: registration.BookID, Definition: definition,
		SourceBytes: data, FullText: unit.FullText, UnitID: unit.UnitID, UnitTitle: definition.WorkTitle,
		Result: unit.Result, SyntaxState: unit.SyntaxState, NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName: unit.AnalyzerName, AnalyzerVersion: unit.AnalyzerVersion, ConfigIdentity: unit.ConfigIdentity,
	})
	require.NoError(t, err)
	// The production preparation worker records the prepared definition after
	// the import publishes; this harness writes the import directly.
	target, err := store.LoadClassicalPreparationTarget(ctx, owner.ID, registration.BookID)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalPreparedDefinition(ctx, domain.ClassicalPreparedDefinition{
		OwnerID: target.OwnerID, BookID: target.BookID, ReadingUnitKey: target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision, SourceFileSHA256: target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion, AnalysisRunID: written.RunID,
	}))

	files := libraryfile.NewStore(objectstoretest.NewFake(time.Now))
	workers := river.NewWorkers()
	config := analysis.ClassicalPreparationConfig{Layers: classical.Layers{Layers: []classical.Layer{{
		Key: "test-oga-text", Release: "v1", BaseURL: "https://example.test/data/",
		Record:       "10.5281/zenodo.15199546",
		LicenceClass: classical.LicenceClassSourceContent, Restriction: classical.RestrictionShareAlike,
		DeployerRegisterRow: "Fixture OGA text layer.",
		Credit: &classical.Credit{
			ReleaseName: "Opera Graeca Adnotata", Abbreviation: "OGA",
			RepositoryURL: "https://github.com/mgbilby/oga_src",
			Licence:       "CC BY-SA 4.0", LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		},
	}}}}
	analysis.AddClassicalGenerationWorker(workers, store, config, files)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{jobqueue.ClassicalPreparationQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "device file failure client", client.Stop)
	service := analysis.NewService(store.Pool(), client).
		WithClassicalPreparationStore(store).
		WithClassicalGenerationStore(store)
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
		Analysis: service, ClassicalPreparation: service, SessionLifetime: time.Hour,
	})
	cookies, csrf := loginCookies(t, h, owner.Username, "learner-password")
	return &deviceFileFailureHarness{
		ctx: ctx, store: store, pool: pool, handler: h, service: service, client: client, files: files,
		owner: owner, bookID: registration.BookID, cookies: cookies, csrf: csrf, definition: definition,
	}
}

// useMismatchedCut points the Reading unit at a different pinned file, so the
// generation cut no longer reproduces the published sentences.
func (h *deviceFileFailureHarness) useMismatchedCut(t *testing.T) {
	t.Helper()
	other, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-sentences.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(other)
	require.NoError(t, h.store.PutClassicalSource(h.ctx, domain.ClassicalSource{
		SHA256: hex.EncodeToString(sum[:]), Layer: "oga", FileName: "other.conllu",
		Size: int64(len(other)), Content: other,
	}))
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units SET source_file_name = 'other.conllu',
		source_file_size = $2, source_file_sha256 = $3 WHERE definition_key = $1`,
		h.definition.Key, len(other), hex.EncodeToString(sum[:]))
	require.NoError(t, err)
	// A published analysis may name a pin whose cut no longer equals the
	// published sentences; that is the mismatch the stable code reports.
	_, err = h.pool.Exec(h.ctx, `UPDATE classical_prepared_definitions
		SET source_file_sha256 = $3 WHERE owner_id = $1 AND book_id = $2`,
		h.owner.ID, h.bookID, hex.EncodeToString(sum[:]))
	require.NoError(t, err)
}

// restoreCut points the Reading unit back at the published analysis's source.
func (h *deviceFileFailureHarness) restoreCut(t *testing.T) {
	t.Helper()
	_, err := h.pool.Exec(h.ctx, `UPDATE reading_units SET source_file_name = $2,
		source_file_size = $3, source_file_sha256 = $4 WHERE definition_key = $1`,
		h.definition.Key, h.definition.SourceFileName, h.definition.SourceFileSize, h.definition.SourceFileSHA256)
	require.NoError(t, err)
	_, err = h.pool.Exec(h.ctx, `UPDATE classical_prepared_definitions
		SET source_file_sha256 = $3 WHERE owner_id = $1 AND book_id = $2`,
		h.owner.ID, h.bookID, h.definition.SourceFileSHA256)
	require.NoError(t, err)
}

// withdraw marks the Reading unit's definition withdrawn, as the catalog
// reconciliation does when a release drops it.
func (h *deviceFileFailureHarness) withdraw(t *testing.T) {
	t.Helper()
	_, err := h.pool.Exec(h.ctx, `UPDATE reading_units SET withdrawn = true WHERE definition_key = $1`, h.definition.Key)
	require.NoError(t, err)
}

// waitForFailedGeneration waits for the latest generation job to settle
// discarded and returns its stable code.
func (h *deviceFileFailureHarness) waitForFailedGeneration(t *testing.T) domain.BookPreparationCode {
	t.Helper()
	var code string
	require.Eventually(t, func() bool {
		var state string
		err := h.pool.QueryRow(h.ctx, `SELECT job.state::text, COALESCE(job.metadata->'output'->>'code', '')
			FROM river_job job
			WHERE job.kind = 'generate_classical_library_file' AND job.args->>'book_id' = $1
			ORDER BY job.id DESC LIMIT 1`, h.bookID).Scan(&state, &code)
		return err == nil && state == "discarded"
	}, 30*time.Second, 50*time.Millisecond, "generation did not settle discarded")
	return domain.BookPreparationCode(code)
}

func (h *deviceFileFailureHarness) startClient(t *testing.T) {
	t.Helper()
	require.NoError(t, h.client.Start(h.ctx))
}

func (h *deviceFileFailureHarness) page(t *testing.T, path string) string {
	t.Helper()
	response := perform(t, h.handler, http.MethodGet, path, nil, h.cookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	return html.UnescapeString(response.Body.String())
}

func (h *deviceFileFailureHarness) retry(t *testing.T, returnTo string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"csrf_token": {h.csrf}}
	if returnTo != "" {
		form.Set("return_to", returnTo)
	}
	return perform(t, h.handler, http.MethodPost, classicalGenerationRetryURL(h.bookID), form, h.cookies)
}

// TestClassicalGenerationFailureShowsInActivityAndBookDetailWithRetry proves a
// failed device file appears as its own Activity entry and quiet Book detail
// notice, leaves the Book readable, and Retry recovers it.
func TestClassicalGenerationFailureShowsInActivityAndBookDetailWithRetry(t *testing.T) {
	t.Parallel()
	h := newDeviceFileFailureHarness(t)
	h.useMismatchedCut(t)
	h.startClient(t)

	code := h.waitForFailedGeneration(t)
	assert.Equal(t, domain.BookPreparationCodeClassicalGenerationMismatch, code)

	activity := h.page(t, "/activity?done=all")
	requireMarkup(t, activity,
		`Couldn't make the device file`,
		`The text no longer matches the published analysis, so no device file was made.`,
		`<td>classical_generation_text_mismatch</td>`,
		`action="/reading/books/`+h.bookID+`/retry-device-file"`,
		`aria-label="Retry making the device file">Retry</button>`,
		`<input type="hidden" name="return_to" value="/activity">`,
	)

	detail := h.page(t, bookDetailURL(h.bookID))
	requireMarkup(t, detail,
		`data-classical-generation-failed`,
		`<strong>Couldn't make the device file.</strong>`,
		`action="/reading/books/`+h.bookID+`/retry-device-file"`,
	)

	// The Book's preparation and reading state are untouched.
	book, err := h.store.GetBookDetail(h.ctx, h.owner.ID, h.bookID)
	require.NoError(t, err)
	assert.Nil(t, book.ClassicalPreparation, "a generation failure does not fail preparation")
	assert.True(t, book.Classification().AnalysisInEffect(), "the Book stays readable with its published analysis")
	assert.Contains(t, activity, "Ready to read")
	assert.Zero(t, countRows(t, h.pool, `SELECT count(*) FROM book_preparation_failures`))
	reading := h.page(t, "/reading?disposition=to_read")
	assert.NotContains(t, reading, "Couldn't make the device file", "Reading shows no generation failure")

	h.restoreCut(t)
	retried := h.retry(t, activityPath)
	require.Equal(t, http.StatusSeeOther, retried.Code)
	assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape(classicalGenerationRetrySubmittedMessage))

	var sha string
	require.Eventually(t, func() bool {
		return h.pool.QueryRow(h.ctx, `SELECT sha256 FROM library_files
			WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			h.owner.ID, h.bookID).Scan(&sha) == nil
	}, 30*time.Second, 50*time.Millisecond, "a successful retry did not store a device file")
	retriedFile, err := h.files.Read(h.ctx, sha)
	require.NoError(t, err, "the retried file is in the object store")
	assert.NotEmpty(t, retriedFile)

	// The file route serves it to the learner's Device.
	devices := auth.NewDeviceService(h.store, time.Now)
	device, err := devices.IssueDevice(h.ctx, h.owner.ID, "Palma")
	require.NoError(t, err)
	reader := webauth.RequireDeviceBasic(devices, readingfeed.New(h.store, h.files, time.Now))
	request := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "/opds/books/"+h.bookID+"/file", nil)
	request.SetBasicAuth(device.Device.Username, device.Password)
	response := httptest.NewRecorder()
	reader.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	served := sha256.Sum256(response.Body.Bytes())
	assert.Equal(t, sha, hex.EncodeToString(served[:]), "Retry's file is the one the feed serves")

	after := h.page(t, bookDetailURL(h.bookID))
	assert.NotContains(t, after, "data-classical-generation-failed", "a success clears the notice")
}

// TestClassicalGenerationRetryKeepsACurrentFile proves Retry only recovers a
// failure: when the published analysis already has its current file, nothing is
// enqueued and no replacement may appear outside a confirmed Analysis update.
func TestClassicalGenerationRetryKeepsACurrentFile(t *testing.T) {
	t.Parallel()
	h := newDeviceFileFailureHarness(t)
	h.startClient(t)

	var sha string
	require.Eventually(t, func() bool {
		return h.pool.QueryRow(h.ctx, `SELECT sha256 FROM library_files
			WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			h.owner.ID, h.bookID).Scan(&sha) == nil
	}, 30*time.Second, 50*time.Millisecond, "the initial device file was not stored")
	jobsBefore := countRows(t, h.pool, `SELECT count(*) FROM river_job WHERE kind = 'generate_classical_library_file'`)

	retried := h.retry(t, bookDetailURL(h.bookID))
	require.Equal(t, http.StatusSeeOther, retried.Code)
	assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape(classicalGenerationAlreadyCurrentMessage))
	assert.Equal(t, jobsBefore, countRows(t, h.pool, `SELECT count(*) FROM river_job WHERE kind = 'generate_classical_library_file'`),
		"Retry enqueues nothing when the file is current")
	var after string
	require.NoError(t, h.pool.QueryRow(h.ctx, `SELECT sha256 FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
		h.owner.ID, h.bookID).Scan(&after))
	assert.Equal(t, sha, after, "the current file stays")
}

// TestClassicalGenerationRetryOnAWithdrawnDefinitionFailsWithItsCode proves a
// withdrawn definition refuses Retry before enqueueing anything, reports the
// withdrawal in plain words, and keeps the stable code out of the feedback.
func TestClassicalGenerationRetryOnAWithdrawnDefinitionFailsWithItsCode(t *testing.T) {
	t.Parallel()
	h := newDeviceFileFailureHarness(t)
	h.useMismatchedCut(t)
	h.startClient(t)
	require.Equal(t, domain.BookPreparationCodeClassicalGenerationMismatch, h.waitForFailedGeneration(t))

	h.withdraw(t)
	before := countRows(t, h.pool, `SELECT count(*) FROM river_job WHERE kind = 'generate_classical_library_file'`)

	retried := h.retry(t, bookDetailURL(h.bookID))
	require.Equal(t, http.StatusSeeOther, retried.Code)
	location := retried.Header().Get("Location")
	assert.Contains(t, location, "error=")
	assert.Contains(t, location, "withdrawn")
	assert.NotContains(t, location, "definition_withdrawn", "the stable code stays under Technical details")
	assert.Equal(t, before, countRows(t, h.pool, `SELECT count(*) FROM river_job WHERE kind = 'generate_classical_library_file'`),
		"a withdrawn retry enqueues nothing")
	assert.Zero(t, countRows(t, h.pool, `SELECT count(*) FROM library_files`), "a withdrawn retry writes no file")
	assert.Zero(t, countRows(t, h.pool, `SELECT count(*) FROM book_preparation_failures`))

	_, err := h.service.RetryClassicalGeneration(h.ctx, h.owner.ID, h.bookID)
	require.ErrorIs(t, err, domain.ErrWithdrawnClassicalDefinition)
	assert.Equal(t, domain.BookPreparationCodeDefinitionWithdrawn, analysis.ClassicalGenerationFailureCode(err))
}
