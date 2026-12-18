//go:build integration

package webapp

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type acquisitionHandlerFixture struct {
	store    *persistence.PostgresStore
	pool     *pgxpool.Pool
	handler  http.Handler
	owner    domain.User
	cookies  []*http.Cookie
	csrf     string
	analysis *recordingAnalysis
}

// newAcquisitionHandlerFixture seeds one owner, migrates River, and wires the
// real acquisition submission service over a River client that is never
// started.
func newAcquisitionHandlerFixture(t *testing.T) acquisitionHandlerFixture {
	t.Helper()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	authService := auth.New(store, time.Hour, time.Now)
	owner := createAccount(t, ctx, store, "acquisition-handler-owner", "owner-password")

	workers := river.NewWorkers()
	analysis.AddEPUBAcquisitionWorker(workers, nil)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{analysis.EPUBAcquisitionQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	testutil.StopOnCleanup(t, "acquisition handler client", client.Stop)

	recorder := &recordingAnalysis{}
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
		Analysis:        recorder,
		EPUBAcquisition: analysis.NewService(store.Pool(), client),
		Capabilities:    readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, csrf := loginCookies(t, h, owner.Username, "owner-password")
	return acquisitionHandlerFixture{
		store: store, pool: pool, handler: h, owner: owner, cookies: cookies, csrf: csrf,
		analysis: recorder,
	}
}

func (f acquisitionHandlerFixture) acquisitionJobCount(t *testing.T) int {
	t.Helper()
	return countRows(t, f.pool, `SELECT count(*) FROM river_job WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
}

func (f acquisitionHandlerFixture) createToReadBook(t *testing.T, title string) domain.Book {
	t.Helper()
	book, err := f.store.CreateBook(context.Background(), domain.Book{
		OwnerID: f.owner.ID, Title: title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
	})
	require.NoError(t, err)
	return book
}

func TestEPUBAcquisitionRetryEnqueuesOneJobForANeverPushedBook(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	book := fixture.createToReadBook(t, "Add Entry")
	added := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+book.ID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)

	require.Equal(t, http.StatusSeeOther, added.Code, added.Body.String())
	assert.Contains(t, added.Header().Get("Location"), url.QueryEscape("Preparing the text for reading."))
	assert.Equal(t, 1, fixture.acquisitionJobCount(t))
	assert.Zero(t, fixture.analysis.calls, "preparing must not submit analysis before the EPUB exists")

	page := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	assert.Contains(t, page.Body.String(), epubAcquisitionInProgressLabel+".", "Reading shows the queued acquisition")

	_, err := fixture.pool.Exec(context.Background(), `UPDATE river_job SET state='running' WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)
	running := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, running.Code, running.Body.String())
	assert.Contains(t, running.Body.String(), epubAcquisitionInProgressLabel+".", "Reading shows the running acquisition")

	_, err = fixture.pool.Exec(context.Background(), `UPDATE river_job SET state='discarded', finalized_at=now() WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)
	discarded := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, discarded.Code, discarded.Body.String())
	assert.NotContains(t, discarded.Body.String(), epubAcquisitionInProgressLabel+".", "a settled job is not live work")
}

// TestEPUBAcquisitionLifecycleOnMyBooks walks one EPUB Book through the four
// states its newest acquisition job gives Reading. While the job is queued or
// running the Book carries the same in-progress label a classical Book shows
// and offers no Retry; once the job has failed the recorded Book preparation
// failure takes over with its Retry; once a later acquisition succeeds the
// preparation leaves no evidence and the Book shows its analysis state as
// today.
func TestEPUBAcquisitionLifecycleOnMyBooks(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	ctx := context.Background()
	book := fixture.createToReadBook(t, "Lifecycle Entry")
	bookID := book.ID
	queuedRetry := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+bookID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, queuedRetry.Code, queuedRetry.Body.String())
	retryAction := `action="/reading/books/` + bookID + `/reanalyze"`

	myBooksBody := func() string {
		page := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
		require.Equal(t, http.StatusOK, page.Code, page.Body.String())
		return page.Body.String()
	}

	// Queued: the one in-progress label, and no Retry.
	queued := myBooksBody()
	assert.Contains(t, queued, epubAcquisitionInProgressLabel+".")
	assert.NotContains(t, queued, retryAction, "no Retry while the acquisition is queued")

	// Running: the same in-progress label, and still no Retry.
	_, err := fixture.pool.Exec(ctx, `UPDATE river_job SET state='running' WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)
	running := myBooksBody()
	assert.Contains(t, running, epubAcquisitionInProgressLabel+".")
	assert.NotContains(t, running, retryAction, "no Retry while the acquisition is running")

	// The job fails and records its Book preparation failure: the failure
	// reason takes over, with Retry.
	_, err = fixture.pool.Exec(ctx, `UPDATE river_job SET state='discarded', finalized_at=now() WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)
	require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: fixture.owner.ID, BookID: bookID,
		Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeLibraryFileMissing,
	}))
	failed := myBooksBody()
	assert.NotContains(t, failed, epubAcquisitionInProgressLabel+".", "the in-progress label leaves with the live job")
	assert.Contains(t, failed, html.EscapeString(epubAcquisitionFileMissingLabel))
	assert.Contains(t, failed, "How to push again", "a missing pushed file is a dead end on Reading")
	assert.NotContains(t, failed, retryAction, "a dead end never offers Retry on Reading")

	// The learner retries, and the later acquisition succeeds: the failure is
	// cleared, the newest job completes, and the Book shows its analysis state
	// as today, with no acquisition evidence left.
	retried := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+bookID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, retried.Code, retried.Body.String())
	assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape(epubPreparationConfirmation))
	assert.Equal(t, 2, fixture.acquisitionJobCount(t), "the learner's Retry starts a new job")

	imported, err := epub.NewService(fixture.store, time.Now).ImportForAcquisitionForBook(ctx, fixture.owner.ID, "de", bookID, epub.AcquisitionContent{
		Content: testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text")),
	})
	require.NoError(t, err)
	seedNewerAnalysisRun(t, ctx, fixture.store, fixture.owner.ID, imported.Source)
	require.NoError(t, fixture.store.ClearEPUBAcquisitionFailure(ctx, fixture.owner.ID, bookID))
	_, err = fixture.pool.Exec(ctx, `UPDATE river_job SET state='completed', finalized_at=now() WHERE kind=$1 AND state='available'`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)

	completed := myBooksBody()
	assert.NotContains(t, completed, epubAcquisitionInProgressLabel+".", "a completed acquisition is no longer in progress")
	assert.NotContains(t, completed, epubAcquisitionFileMissingLabel, "the later success clears the recorded failure")
	assert.Contains(t, completed, "Analysis queued for under a minute.", "the Book shows its queued analysis and how long it has waited")
	assert.NotContains(t, completed, retryAction, "an analysis under way offers no Retry")
}

// TestEPUBAcquisitionEntryFailureWithoutCatalogIdentityShowsEverywhere covers
// the failure shape acquisition records when it cannot resolve an entry at all.
// Reading asks for a push from Calibre with no Retry, and /jobs lists the same failed preparation.
func TestEPUBAcquisitionEntryFailureWithoutCatalogIdentityShowsEverywhere(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	book := fixture.createToReadBook(t, "No catalog identity")
	require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(context.Background(), domain.EPUBAcquisitionFailureRecord{
		OwnerID: fixture.owner.ID, BookID: book.ID,
		Stage: domain.BookPreparationStageEntry, Code: domain.BookPreparationCodeCatalogEntryMissing,
	}))
	retryAction := `action="/reading/books/` + book.ID + `/reanalyze"`

	myBooks := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, myBooks.Code, myBooks.Body.String())
	assert.Contains(t, myBooks.Body.String(), epubAcquisitionEntryMissingLabel)
	assert.NotContains(t, myBooks.Body.String(), retryAction, "an unresolvable catalog Book asks to be pushed, not retried")

	jobs := perform(t, fixture.handler, http.MethodGet, "/activity", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, jobs.Code, jobs.Body.String())
	assert.Contains(t, jobs.Body.String(), "No catalog identity")
	assert.Contains(t, jobs.Body.String(), epubAcquisitionEntryMissingLabel)
}

func TestEPUBAcquisitionRetryEnqueuesOneLiveJob(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	book := fixture.createToReadBook(t, "Retry")
	require.NoError(t, fixture.store.MarkBookPreviouslyRead(context.Background(), fixture.owner.ID, book.ID, time.Now()))
	state, err := fixture.store.GetBookDetail(context.Background(), fixture.owner.ID, book.ID)
	require.NoError(t, err)
	require.Equal(t, domain.MyBookBucketRead, state.WorkflowBucket(), "Retry prepares a Read Book in Reading")

	retried := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+book.ID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, retried.Code, retried.Body.String())
	assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape("Preparing the text for reading."))
	assert.Equal(t, 1, fixture.acquisitionJobCount(t), "Retry enqueues one job")

	_, err = fixture.pool.Exec(context.Background(), `UPDATE river_job SET state='running' WHERE kind=$1`, analysis.EPUBAcquisitionQueue)
	require.NoError(t, err)
	retriedAgain := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+book.ID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, retriedAgain.Code, retriedAgain.Body.String())
	assert.Equal(t, 1, fixture.acquisitionJobCount(t), "a second Retry while the job is running enqueues nothing")
	assert.Zero(t, fixture.analysis.calls)
}

func TestEPUBBookThatAlreadyHasItsEPUBRetriesAnalysisWithoutAcquisition(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	book := fixture.createToReadBook(t, "Already acquired")
	imported, err := epub.NewService(fixture.store, time.Now).ImportForAcquisitionForBook(context.Background(), fixture.owner.ID, "de", book.ID, epub.AcquisitionContent{
		Content: testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text")),
	})
	require.NoError(t, err)

	retried := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+book.ID+"/reanalyze", url.Values{
		"csrf_token": {fixture.csrf},
	}, fixture.cookies)

	require.Equal(t, http.StatusSeeOther, retried.Code, retried.Body.String())
	assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape("Analysis job #1 submitted."))
	assert.Zero(t, fixture.acquisitionJobCount(t), "an imported but unanalyzed Book needs no second download")
	assert.Equal(t, 1, fixture.analysis.calls, "Retry submits analysis directly")
	assert.Equal(t, imported.Source.ID, fixture.analysis.source)
}

func TestEPUBAcquisitionFailurePresentationOffersRetryOnlyWhenItCanHelp(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		stage     domain.BookPreparationStage
		code      domain.BookPreparationCode
		label     string
		wantRetry bool
	}{
		{name: "entry", stage: domain.BookPreparationStageEntry, code: domain.BookPreparationCodeCatalogEntryMissing, label: epubAcquisitionEntryMissingLabel},
		{name: "fetch", stage: domain.BookPreparationStageFetch, code: domain.BookPreparationCodeSourceDownloadFailed, label: epubAcquisitionDownloadFailedLabel, wantRetry: true},
		// A missing pushed file is a dead end: Reading offers a new push, not Retry.
		{name: "library file missing", stage: domain.BookPreparationStageFetch, code: domain.BookPreparationCodeLibraryFileMissing, label: epubAcquisitionFileMissingLabel},
		{name: "oversize", stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceOversize, label: epubAcquisitionOversizeLabel},
		{name: "format", stage: domain.BookPreparationStageSource, code: domain.BookPreparationCodeSourceFormatUnknown, label: epubAcquisitionFormatLabel},
		{name: "import", stage: domain.BookPreparationStageImport, code: domain.BookPreparationCodeEPUBImportFailed, label: epubAcquisitionImportFailedLabel, wantRetry: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newAcquisitionHandlerFixture(t)
			book := fixture.createToReadBook(t, "Failure "+tt.name)
			record := domain.EPUBAcquisitionFailureRecord{
				OwnerID: fixture.owner.ID, BookID: book.ID, Stage: tt.stage, Code: tt.code,
			}
			require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(context.Background(), record))

			page := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
			require.Equal(t, http.StatusOK, page.Code, page.Body.String())
			body := page.Body.String()
			assert.Contains(t, body, html.EscapeString(tt.label))
			retryAction := `action="/reading/books/` + book.ID + `/reanalyze"`
			if tt.wantRetry {
				assert.Contains(t, body, retryAction)
			} else {
				assert.NotContains(t, body, retryAction)
			}
		})
	}
}

func TestReadingBookStatesAgainstPostgres(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	ctx := context.Background()
	failing := fixture.createToReadBook(t, "Failing Book")
	unusable := fixture.createToReadBook(t, "Unusable Book")
	healthy := fixture.createToReadBook(t, "Quiet Book")
	require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: fixture.owner.ID, BookID: failing.ID,
		Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed,
	}))
	require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: fixture.owner.ID, BookID: unusable.ID,
		Stage: domain.BookPreparationStageSource, Code: domain.BookPreparationCodeSourceFormatUnknown,
	}))
	require.NoError(t, fixture.store.SetActiveStudyLanguage(ctx, fixture.owner.ID, "de"))

	all := perform(t, fixture.handler, http.MethodGet, "/reading?disposition=to_read", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, all.Code, all.Body.String())
	body := all.Body.String()
	assert.ElementsMatch(t, []string{failing.ID, unusable.ID}, attentionRowIDs(body))
	assert.Equal(t, []string{healthy.ID}, listedRowIDs(body))
	assert.Contains(t, body, "1 to retry · 1 needs a new file")
	assert.Contains(t, myBookRowHTML(t, body, failing.ID), epubAcquisitionDownloadFailedLabel)
	assert.Contains(t, myBookRowHTML(t, body, unusable.ID), "How to push again")
	assert.Contains(t, body, `Needs action · 2</a>`)
	assert.Contains(t, body, `aria-label="Background activity: 2 books need attention"`, "the header counts the same states")

	jobs := perform(t, fixture.handler, http.MethodGet, "/activity", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, jobs.Code)
	assert.Contains(t, jobs.Body.String(), `aria-label="Background activity: 2 books need attention"`, "every page counts the Books that need action")

	filtered := perform(t, fixture.handler, http.MethodGet, "/reading?filter=needs-action", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, filtered.Code, filtered.Body.String())
	assert.Contains(t, filtered.Body.String(), "Needs action · 2 (listed above)")
	assert.Empty(t, listedRowIDs(filtered.Body.String()))

	legacy := perform(t, fixture.handler, http.MethodGet, "/reading?needs=action&q=quiet", nil, fixture.cookies)
	require.Equal(t, http.StatusSeeOther, legacy.Code)
	assert.Equal(t, "/reading?filter=needs-action&q=quiet", legacy.Header().Get("Location"))

	searched := perform(t, fixture.handler, http.MethodGet, "/reading?q=quiet", nil, fixture.cookies)
	require.Equal(t, http.StatusOK, searched.Code)
	assert.Equal(t, []string{healthy.ID}, listedRowIDs(searched.Body.String()))
	assert.Len(t, attentionRowIDs(searched.Body.String()), 2, "the attention block does not follow the search")
}
