//go:build integration

package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/jobqueue"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingfeed"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// supersessionHarness is two classical Books of one owner, both in Reading with
// a generated device file, and the real preparation and generation workers.
type supersessionHarness struct {
	ctx     context.Context
	pool    *pgxpool.Pool
	store   *persistence.PostgresStore
	files   libraryfile.Dir
	client  *river.Client[pgx.Tx]
	service *Service
	ownerID string
	first   generationSeed
	second  generationSeed
	device  *auth.DeviceCredential
}

type generatedFileState struct {
	SHA256         string
	DocumentDigest string
	Revision       string
	BecameCurrent  time.Time
	Replaced       bool
	Digests        int
}

func newSupersessionHarness(t *testing.T) *supersessionHarness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	t.Cleanup(cancel)
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	first := seedGenerationBook(t, ctx, store, pool)

	// A second classical Book of the same owner gives the Reading feed an order
	// to move in. It cuts a shorter span of the same pinned source, so its file
	// bytes and download name differ from the first Book's.
	second := generationSeed{ownerID: first.ownerID, data: first.data, definition: first.definition}
	second.definition.Key = "xen-anab-supersession-early"
	second.definition.WorkTitle = "Anabasis Early"
	second.definition.EditionLabel = "Marchant 1904, early"
	second.definition.CitationEnd = "1.2.1"
	registration, err := store.RegisterReadingUnitBook(ctx, second.ownerID, second.definition)
	require.NoError(t, err)
	second.bookID = registration.BookID
	_, err = pool.Exec(ctx, `UPDATE reading_units SET source_format = 'oga-conllu', constituent_books = 1,
		source_layer = 'oga-src-v0.2.0-text'
		WHERE definition_key = $1`, second.definition.Key)
	require.NoError(t, err)
	parsed, err := ancientgreek.ParseOgaSource(second.data)
	require.NoError(t, err)
	second.unit, err = parsed.CutUnit(second.definition)
	require.NoError(t, err)

	files := libraryfile.NewDir(t.TempDir())
	config := generationConfig()
	workers := river.NewWorkers()
	preparation := AddClassicalPreparationWorker(workers, store, config, time.Now)
	AddClassicalGenerationWorker(workers, store, config, files)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{jobqueue.ClassicalPreparationQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	preparation.Client = client
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "classical supersession client", client.Stop)
	service := NewService(store.Pool(), client).WithClassicalPreparationStore(store).WithClassicalGenerationStore(store)

	h := &supersessionHarness{
		ctx: ctx, pool: pool, store: store, files: files, client: client,
		service: service, ownerID: first.ownerID, first: first, second: second,
	}
	// Prepare both Books through the real worker, so each writes the prepared
	// definition an Analysis update compares against, and publishes in a
	// transaction that also queues generation.
	for _, book := range []generationSeed{first, second} {
		_, err := service.SubmitClassicalPreparation(ctx, h.ownerID, book.bookID)
		require.NoError(t, err)
		runID := h.waitForPrepared(t, book.bookID)
		h.waitForFile(t, book.bookID)
		// The file row lands before River's batch completer marks the job
		// completed. A test that deletes the file and resubmits while the job
		// still reads as running would reuse that job, which writes nothing.
		h.waitForGenerationJob(t, book.bookID, runID)
	}

	devices := auth.NewDeviceService(store, time.Now)
	device, err := devices.IssueDevice(ctx, h.ownerID, "Palma")
	require.NoError(t, err)
	h.device = &device
	return h
}

// fileState reads the Book's current generated file and the number of Library
// file digests in its content revision.
func (h *supersessionHarness) fileState(t *testing.T, bookID string) generatedFileState {
	t.Helper()
	var state generatedFileState
	require.NoError(t, h.pool.QueryRow(h.ctx, `
		SELECT sha256, document_digest, content_revision_id::text, became_current_at, replaced_previous,
		       (SELECT count(*) FROM source_content_revision_document_digests d
		         WHERE d.owner_id = lf.owner_id AND d.revision_id = lf.content_revision_id
		           AND d.origin = 'library_file')
		  FROM library_files lf
		 WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
		h.ownerID, bookID).Scan(&state.SHA256, &state.DocumentDigest, &state.Revision, &state.BecameCurrent,
		&state.Replaced, &state.Digests))
	return state
}

func (h *supersessionHarness) waitForFile(t *testing.T, bookID string) generatedFileState {
	t.Helper()
	var state generatedFileState
	testutil.Eventually(t, 30*time.Second, "a generated Library file", func() (bool, string) {
		err := h.pool.QueryRow(h.ctx, `
			SELECT sha256, document_digest, content_revision_id::text, became_current_at, replaced_previous
			  FROM library_files
			 WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			h.ownerID, bookID).Scan(&state.SHA256, &state.DocumentDigest, &state.Revision, &state.BecameCurrent, &state.Replaced)
		if err != nil {
			return false, err.Error()
		}
		return true, ""
	})
	return state
}

func (h *supersessionHarness) sourceID(t *testing.T, bookID string) string {
	t.Helper()
	var sourceID string
	require.NoError(t, h.pool.QueryRow(h.ctx,
		`SELECT id::text FROM source_materials WHERE owner_id = $1 AND book_id = $2`,
		h.ownerID, bookID).Scan(&sourceID))
	return sourceID
}

func (h *supersessionHarness) waitForPrepared(t *testing.T, bookID string) string {
	t.Helper()
	var runID string
	testutil.Eventually(t, 30*time.Second, "a prepared definition", func() (bool, string) {
		err := h.pool.QueryRow(h.ctx,
			`SELECT analysis_run_id::text FROM classical_prepared_definitions WHERE owner_id = $1 AND book_id = $2`,
			h.ownerID, bookID).Scan(&runID)
		if err != nil {
			return false, err.Error()
		}
		return true, ""
	})
	return runID
}

func (h *supersessionHarness) preparedRun(t *testing.T, bookID string) string {
	t.Helper()
	return h.waitForPrepared(t, bookID)
}

// confirmUpdate reads the offered Analysis update and confirms it.
func (h *supersessionHarness) confirmUpdate(t *testing.T, bookID string) {
	t.Helper()
	sourceID := h.sourceID(t, bookID)
	candidates, err := h.service.AnalysisUpdateCandidates(h.ctx, h.ownerID, []string{sourceID})
	require.NoError(t, err)
	candidate, ok := candidates[sourceID]
	require.True(t, ok, "the definition change offers an Analysis update")
	_, err = h.service.SubmitAnalysisUpdate(h.ctx, h.ownerID, bookID, sourceID, candidate.PublishedRunID, candidate.Target.Key())
	require.NoError(t, err)
}

// waitForUpdatePublishes waits for the confirmed preparation to publish a run
// other than oldRun, then for its generation job to finish.
func (h *supersessionHarness) waitForUpdatePublishes(t *testing.T, bookID, oldRun string) {
	t.Helper()
	var runID string
	testutil.Eventually(t, 60*time.Second, "the confirmed update publishes", func() (bool, string) {
		err := h.pool.QueryRow(h.ctx,
			`SELECT analysis_run_id::text FROM classical_prepared_definitions WHERE owner_id = $1 AND book_id = $2`,
			h.ownerID, bookID).Scan(&runID)
		if err != nil {
			return false, err.Error()
		}
		return runID != oldRun, "the prepared definition still names the old run"
	})
	h.waitForGenerationJob(t, bookID, runID)
}

// waitForGenerationJob waits for the latest generation job of the Book's run
// to complete.
func (h *supersessionHarness) waitForGenerationJob(t *testing.T, bookID, runID string) {
	t.Helper()
	testutil.Eventually(t, 60*time.Second, "the generation job completes", func() (bool, string) {
		var state string
		err := h.pool.QueryRow(h.ctx, `
			SELECT state FROM river_job
			 WHERE kind = 'generate_classical_library_file'
			   AND args->>'book_id' = $1 AND args->>'run_id' = $2
			 ORDER BY id DESC LIMIT 1`, bookID, runID).Scan(&state)
		if err != nil {
			return false, err.Error()
		}
		return state == "completed", state
	})
}

func (h *supersessionHarness) feedTitles(t *testing.T) []string {
	t.Helper()
	devices := auth.NewDeviceService(h.store, time.Now)
	handler := webauth.RequireDeviceBasic(devices, readingfeed.New(h.store, h.files, time.Now))
	request := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "/opds", nil)
	request.SetBasicAuth(h.device.Device.Username, h.device.Password)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	feed := feedFor(t, response)
	titles := make([]string, len(feed.Entries))
	for i, entry := range feed.Entries {
		titles[i] = entry.Title
	}
	return titles
}

func (h *supersessionHarness) feedFile(t *testing.T, bookID string) *httptest.ResponseRecorder {
	t.Helper()
	devices := auth.NewDeviceService(h.store, time.Now)
	handler := webauth.RequireDeviceBasic(devices, readingfeed.New(h.store, h.files, time.Now))
	request := httptest.NewRequestWithContext(h.ctx, http.MethodGet, "/opds/books/"+bookID+"/file", nil)
	request.SetBasicAuth(h.device.Device.Username, h.device.Password)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// TestClassicalRepeatedGenerationKeepsTheDeviceFile proves generation that
// reproduces the same bytes writes nothing: no row, no digest, no feed move.
// A second run of the same analysis is what a retried or duplicate job does;
// the path does not depend on what the generator puts in the file.
func TestClassicalRepeatedGenerationKeepsTheDeviceFile(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	require.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))

	worker := newClassicalGenerationWorker(h.store, generationConfig(), h.files)
	require.NoError(t, worker.Work(h.ctx, &river.Job[ClassicalGenerationArgs]{Args: ClassicalGenerationArgs{
		OwnerID: h.ownerID, BookID: h.first.bookID, RunID: h.preparedRun(t, h.first.bookID),
	}}))

	after := h.fileState(t, h.first.bookID)
	assert.Equal(t, before.SHA256, after.SHA256, "identical bytes create no new file")
	assert.Equal(t, before.Revision, after.Revision, "the file stays in its content revision")
	assert.Equal(t, before.BecameCurrent.UTC(), after.BecameCurrent.UTC(), "the Book does not move in the feed")
	assert.False(t, after.Replaced, "no replacement is offered")
	assert.Equal(t, 1, after.Digests, "the digest set gains nothing")
	assert.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))

	var rows int
	require.NoError(t, h.pool.QueryRow(h.ctx,
		`SELECT count(*) FROM library_files WHERE owner_id = $1 AND book_id = $2`,
		h.ownerID, h.first.bookID).Scan(&rows))
	assert.Equal(t, 1, rows)
	assert.False(t, h.storeDeviceFileReplaced(t, h.first.bookID), "Book detail offers no replacement")
}

func (h *supersessionHarness) storeDeviceFileReplaced(t *testing.T, bookID string) bool {
	t.Helper()
	detail, err := h.store.GetBookDetail(h.ctx, h.ownerID, bookID)
	require.NoError(t, err)
	return detail.DeviceFileReplaced
}

// TestClassicalDifferentUpdateSupersedesTheDeviceFile proves a confirmed update
// whose source pin changes publishes a new file into the new content revision,
// keeps the old digest and Document link, moves the Book to the top of the feed
// under the same name, and removes the old bytes.
func TestClassicalDifferentUpdateSupersedesTheDeviceFile(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	oldRun := h.preparedRun(t, h.first.bookID)
	require.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))
	oldName := h.feedFile(t, h.first.bookID).Header().Get("Content-Disposition")
	require.NotEmpty(t, oldName)

	// A confirmed Document link on the old digest must survive the replacement.
	_, err := h.pool.Exec(h.ctx, `INSERT INTO document_links(owner_id, document_digest, book_id, how)
		VALUES ($1, $2, $3, 'automatic')`, h.ownerID, before.DocumentDigest, h.first.bookID)
	require.NoError(t, err)

	// A new source pin with different text is a content-bearing revision.
	changed := []byte(strings.Replace(string(h.first.data), "\tλέγει\t", "\tλέγειν\t", 1))
	require.NotEqual(t, h.first.data, changed)
	sum := sha256.Sum256(changed)
	changedSHA := hex.EncodeToString(sum[:])
	require.NoError(t, h.store.PutClassicalSource(h.ctx, domain.ClassicalSource{
		SHA256: changedSHA, Layer: "oga", FileName: "tlg0032.tlg006.perseus-grc2_oga021_src.conllu", Size: int64(len(changed)), Content: changed,
	}))
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units
		SET source_file_name = 'tlg0032.tlg006.perseus-grc2_oga021_src.conllu', source_file_size = $2, source_file_sha256 = $3,
		    revision = revision + 1
		WHERE definition_key = $1`, h.first.definition.Key, len(changed), changedSHA)
	require.NoError(t, err)
	h.confirmUpdate(t, h.first.bookID)
	h.waitForUpdatePublishes(t, h.first.bookID, oldRun)

	after := h.fileState(t, h.first.bookID)
	assert.NotEqual(t, before.SHA256, after.SHA256)
	assert.NotEqual(t, before.Revision, after.Revision, "a source-pin change makes a new content revision")
	assert.True(t, after.Replaced, "Book detail reports the replacement")
	assert.Equal(t, 1, after.Digests, "the new revision carries the new digest")
	assert.Equal(t, []string{"Anabasis", "Anabasis Early"}, h.feedTitles(t), "the Book moves to the top of the feed")
	assert.Equal(t, oldName, h.feedFile(t, h.first.bookID).Header().Get("Content-Disposition"), "the download name is unchanged")

	var oldDigests int
	require.NoError(t, h.pool.QueryRow(h.ctx, `SELECT count(*) FROM source_content_revision_document_digests
		WHERE owner_id = $1 AND revision_id = $2 AND document_digest = $3`, h.ownerID, before.Revision, before.DocumentDigest).Scan(&oldDigests))
	assert.Equal(t, 1, oldDigests, "the old revision keeps its digest")

	var links int
	require.NoError(t, h.pool.QueryRow(h.ctx, `SELECT count(*) FROM document_links
		WHERE owner_id = $1 AND book_id = $2 AND document_digest = $3`, h.ownerID, h.first.bookID, before.DocumentDigest).Scan(&links))
	assert.Equal(t, 1, links, "the old Document link stays with the Book")

	assert.False(t, h.files.Has(before.SHA256), "the superseded bytes leave the volume")
	assert.True(t, h.files.Has(after.SHA256), "the new bytes are kept")
	assert.True(t, h.storeDeviceFileReplaced(t, h.first.bookID))
}

// TestClassicalNonContentDefinitionRevisionChangesNothing proves a definition
// revision that is not content-bearing offers no Analysis update, queues no
// generation, and leaves the file and feed position alone.
func TestClassicalNonContentDefinitionRevisionChangesNothing(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	require.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))

	// A translation-pin-only revision bumps the definition but changes neither
	// source nor interpretation, so no Analysis update is offered.
	_, err := h.pool.Exec(h.ctx, `UPDATE reading_units
		SET translation_layer = 'oga', translation_file_name = 'translation.xml', translation_file_size = 1,
		    translation_file_sha256 = $2, translation_citation_start = '1.1.1',
		    translation_citation_end = '1.2.1', revision = revision + 1
		WHERE definition_key = $1`, h.first.definition.Key, strings.Repeat("a", 64))
	require.NoError(t, err)
	candidates, err := h.service.AnalysisUpdateCandidates(h.ctx, h.ownerID, []string{h.sourceID(t, h.first.bookID)})
	require.NoError(t, err)
	assert.Empty(t, candidates, "a translation-pin-only revision is not content-bearing")

	after := h.fileState(t, h.first.bookID)
	assert.Equal(t, before, after, "nothing about the device file changes")
	assert.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))
	assert.False(t, h.storeDeviceFileReplaced(t, h.first.bookID))
}

// TestClassicalTranslationPinRevisionKeepsGenerationEligible proves a
// translation-pin-only definition revision does not make a prepared Book
// ineligible for the generation catch-up or Retry.
func TestClassicalTranslationPinRevisionKeepsGenerationEligible(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	// Remove the file so eligibility is observable: the Book is prepared but
	// has no generated file for its current revision.
	_, err := h.pool.Exec(h.ctx, `DELETE FROM library_files WHERE owner_id = $1 AND book_id = $2`,
		h.ownerID, h.first.bookID)
	require.NoError(t, err)

	// A translation-pin-only revision bumps the definition but changes neither
	// source nor interpretation, so no Analysis update is offered.
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units
		SET translation_layer = 'oga', translation_file_name = 'translation.xml', translation_file_size = 1,
		    translation_file_sha256 = $2, translation_citation_start = '1.1.1',
		    translation_citation_end = '1.2.1', revision = revision + 1
		WHERE definition_key = $1`, h.first.definition.Key, strings.Repeat("a", 64))
	require.NoError(t, err)

	handle, err := h.service.SubmitClassicalGeneration(h.ctx, h.ownerID, h.first.bookID)
	require.NoError(t, err)
	require.True(t, handle.Queued, "a translation-pin-only revision is still prepared for generation")
	testutil.Eventually(t, 30*time.Second, "the translation-only revision's device file", func() (bool, string) {
		var count int
		if err := h.pool.QueryRow(h.ctx, `SELECT count(*) FROM library_files
			WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			h.ownerID, h.first.bookID).Scan(&count); err != nil {
			return false, err.Error()
		}
		return count == 1, "no generated file yet"
	})
}

// TestClassicalGenerationUsesThePublishedPinDuringAPendingUpdate proves a
// missing file is made from the source pin and interpretation version that
// produced the published analysis, never from a pending Analysis update's newer
// pin, which would fail with the mismatch code.
func TestClassicalGenerationUsesThePublishedPinDuringAPendingUpdate(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	oldRun := h.preparedRun(t, h.first.bookID)
	_, err := h.pool.Exec(h.ctx, `DELETE FROM library_files WHERE owner_id = $1 AND book_id = $2`,
		h.ownerID, h.first.bookID)
	require.NoError(t, err)

	// A newer source pin is reconciled but not published: the Book still has its
	// old analysis and sentences.
	changed := []byte(strings.Replace(string(h.first.data), "\tλέγει\t", "\tλέγειν\t", 1))
	require.NotEqual(t, h.first.data, changed)
	sum := sha256.Sum256(changed)
	changedSHA := hex.EncodeToString(sum[:])
	require.NoError(t, h.store.PutClassicalSource(h.ctx, domain.ClassicalSource{
		SHA256: changedSHA, Layer: "oga", FileName: "tlg0032.tlg006.perseus-grc2_oga021_src.conllu", Size: int64(len(changed)), Content: changed,
	}))
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units
		SET source_file_name = 'tlg0032.tlg006.perseus-grc2_oga021_src.conllu', source_file_size = $2,
		    source_file_sha256 = $3, revision = revision + 1
		WHERE definition_key = $1`, h.first.definition.Key, len(changed), changedSHA)
	require.NoError(t, err)

	handle, err := h.service.SubmitClassicalGeneration(h.ctx, h.ownerID, h.first.bookID)
	require.NoError(t, err)
	require.True(t, handle.Queued)
	h.waitForGenerationJob(t, h.first.bookID, oldRun)

	after := h.fileState(t, h.first.bookID)
	assert.Equal(t, before.Revision, after.Revision, "the file stays in the published analysis's revision")
	assert.NotEmpty(t, after.SHA256, "the published pin and interpretation produce the file instead of a mismatch")
}

// TestClassicalWithdrawnBookKeepsItsDeviceFile proves a withdrawn Book keeps
// its file, feed entry and Document link, and generation writes nothing.
func TestClassicalWithdrawnBookKeepsItsDeviceFile(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	_, err := h.pool.Exec(h.ctx, `INSERT INTO document_links(owner_id, document_digest, book_id, how)
		VALUES ($1, $2, $3, 'automatic')`, h.ownerID, before.DocumentDigest, h.first.bookID)
	require.NoError(t, err)
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units SET withdrawn = true WHERE definition_key = $1`, h.first.definition.Key)
	require.NoError(t, err)

	worker := newClassicalGenerationWorker(h.store, generationConfig(), h.files)
	err = worker.Work(h.ctx, &river.Job[ClassicalGenerationArgs]{Args: ClassicalGenerationArgs{
		OwnerID: h.ownerID, BookID: h.first.bookID, RunID: h.preparedRun(t, h.first.bookID),
	}})
	require.ErrorIs(t, err, domain.ErrWithdrawnClassicalDefinition)

	after := h.fileState(t, h.first.bookID)
	assert.Equal(t, before, after, "the withdrawn Book keeps its file")
	assert.Equal(t, []string{"Anabasis Early", "Anabasis"}, h.feedTitles(t))

	var links int
	require.NoError(t, h.pool.QueryRow(h.ctx, `SELECT count(*) FROM document_links
		WHERE owner_id = $1 AND book_id = $2 AND document_digest = $3`, h.ownerID, h.first.bookID, before.DocumentDigest).Scan(&links))
	assert.Equal(t, 1, links, "the Document link stays with the Book")
}

// TestClassicalSupersededBytesStayWhileAnotherRowReferencesThem proves the old
// volume bytes are removed only when no Library file row names them.
func TestClassicalSupersededBytesStayWhileAnotherRowReferencesThem(t *testing.T) {
	t.Parallel()
	h := newSupersessionHarness(t)
	before := h.fileState(t, h.first.bookID)
	oldRun := h.preparedRun(t, h.first.bookID)

	// A pending file of another Book names the old SHA-256. Volume files are
	// shared by content, so the old bytes must stay until that row goes.
	library, err := h.store.CreateCalibreLibrary(h.ctx, h.ownerID, "Supersession Calibre", "supersession-calibre", "key-hash")
	require.NoError(t, err)
	_, err = h.pool.Exec(h.ctx, `INSERT INTO library_files(
		owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id)
		VALUES ($1, $2, 'pending', $3, $4, 1, $5)`,
		h.ownerID, h.second.bookID, before.SHA256, before.DocumentDigest, library.ID)
	require.NoError(t, err)

	changed := []byte(strings.Replace(string(h.first.data), "\tλέγει\t", "\tλέγειν\t", 1))
	sum := sha256.Sum256(changed)
	changedSHA := hex.EncodeToString(sum[:])
	require.NoError(t, h.store.PutClassicalSource(h.ctx, domain.ClassicalSource{
		SHA256: changedSHA, Layer: "oga", FileName: "tlg0032.tlg006.perseus-grc2_oga021_src.conllu", Size: int64(len(changed)), Content: changed,
	}))
	_, err = h.pool.Exec(h.ctx, `UPDATE reading_units
		SET source_file_name = 'tlg0032.tlg006.perseus-grc2_oga021_src.conllu', source_file_size = $2, source_file_sha256 = $3,
		    revision = revision + 1
		WHERE definition_key = $1`, h.first.definition.Key, len(changed), changedSHA)
	require.NoError(t, err)
	h.confirmUpdate(t, h.first.bookID)
	h.waitForUpdatePublishes(t, h.first.bookID, oldRun)

	after := h.fileState(t, h.first.bookID)
	assert.NotEqual(t, before.SHA256, after.SHA256)
	assert.True(t, h.files.Has(before.SHA256), "a row still names the old SHA-256")

	// The referencing row goes, and the same cleanup then removes the bytes.
	_, err = h.pool.Exec(h.ctx, `DELETE FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'pending'`,
		h.ownerID, h.second.bookID)
	require.NoError(t, err)
	require.NoError(t, h.files.RemoveUnreferenced(h.ctx, before.SHA256, h.store.LibraryFileReferenced))
	assert.False(t, h.files.Has(before.SHA256))
}
