//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassicalPreviouslyReadRecordsAReadBookWithoutPreparing(t *testing.T) {
	// Not parallel: classicalAddHarness replaces the process-wide http.DefaultTransport.
	ctx, store, pool, h, layerRequests := classicalAddHarness(t)
	learner := createAccount(t, ctx, store, "classical-read-learner", "learner-password")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, "de"))
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")

	read := perform(t, h, http.MethodPost, "/catalogs/classical/units/homer-iliad/previously-read", url.Values{
		"csrf_token": {csrf},
		"return":     {"index"}, "catalog_language": {"grc"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, read.Code, read.Body.String())
	location, err := url.Parse(read.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/catalogs", location.Path)
	assert.Equal(t, "grc", location.Query().Get("language"))
	assert.Equal(t, "Recorded “Iliad” as previously read.", location.Query().Get("message"))
	bookID := location.Query().Get("read_book")
	require.NotEmpty(t, bookID)

	detail, err := store.GetBookDetail(ctx, learner.ID, bookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionInbox, detail.Disposition, "a Read Book is not To Read")
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket())
	assert.Equal(t, 1, detail.CompletionCount)
	assert.Equal(t, domain.ReadingCompletionPreviouslyRead, detail.LatestCompletionSource)
	require.NotNil(t, detail.ReadingUnit)
	assert.Equal(t, "homer-iliad", detail.ReadingUnit.ReadingUnitKey)
	assert.Nil(t, detail.Acquired, "I've read this downloads nothing")

	assert.Zero(t, countRows(t, pool, `SELECT count(*) FROM analysis_jobs WHERE owner_id = $1`, learner.ID), "I've read this uses no analysis job")
	assert.Zero(t, countRows(t, pool, `SELECT count(*) FROM river_job WHERE kind=$1`, analysis.ClassicalPreparationQueue), "I've read this queues no preparation")
	assert.Zero(t, countRows(t, pool, `SELECT count(*) FROM source_materials WHERE owner_id = $1`, learner.ID), "I've read this downloads nothing")
	assert.Zero(t, layerRequests.Load(), "I've read this makes no layer request")

	page := perform(t, h, http.MethodGet, read.Header().Get("Location"), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "Recorded “Iliad” as previously read.")
	assert.Contains(t, body, `id="catalog-read-confirmation"`)
	assert.Contains(t, body, `href="/catalogs/books/`+bookID+`/in-my-books">View in Reading</a>`)
	assert.NotContains(t, body, `units/homer-iliad/previously-read`, "an owned unit offers no I've read this")
}
