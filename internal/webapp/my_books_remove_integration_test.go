//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workPreparationJobs returns queued classical preparation jobs in insertion order.
func workPreparationJobs(t *testing.T, pool *pgxpool.Pool) (queues, bookIDs []string) {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT queue::text, args->>'book_id' FROM river_job WHERE kind=$1 ORDER BY id`, analysis.ClassicalPreparationQueue)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var queue, bookID string
		require.NoError(t, rows.Scan(&queue, &bookID))
		queues = append(queues, queue)
		bookIDs = append(bookIDs, bookID)
	}
	require.NoError(t, rows.Err())
	return queues, bookIDs
}

func TestMyBooksRemoveBookEndsMembershipAndRemovesTheCurrentReading(t *testing.T) {
	// Not parallel: classicalAddHarness replaces the process-wide http.DefaultTransport.
	ctx, store, pool, h, _ := classicalAddHarness(t)
	learner := createAccount(t, ctx, store, "remove-book", "learner-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	addClassicalTestUnits(t, h, cookies, csrf, "homer-iliad", "xenophon-hellenica")

	ids := ownerBooks(t, pool, learner.ID)
	require.Len(t, ids, 2)
	unreadID, otherID := booksByUnitKey(t, ctx, store, learner.ID, "homer-iliad"), booksByUnitKey(t, ctx, store, learner.ID, "xenophon-hellenica")
	other, err := store.GetBookDetail(ctx, learner.ID, otherID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, other.WorkflowBucket())
	require.NotNil(t, other.ReadingUnit)

	removed := perform(t, h, http.MethodPost, "/library/books/"+otherID+"/remove", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	assert.Contains(t, removed.Header().Get("Location"), url.QueryEscape("Removed from Reading."))
	_, err = store.GetBookDetail(ctx, learner.ID, otherID)
	require.ErrorIs(t, err, domain.ErrNotFound, "Remove ends membership")

	restored := perform(t, h, http.MethodPost, "/catalogs/classical/units/"+other.ReadingUnit.ReadingUnitKey+"/add", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, restored.Code, restored.Body.String())
	afterRestore, err := store.GetBookDetail(ctx, learner.ID, otherID)
	require.NoError(t, err)
	assert.Equal(t, otherID, afterRestore.Book.ID, "Add restores the same Book")
	assert.Equal(t, domain.MyBookBucketToRead, afterRestore.WorkflowBucket())

	// The Current reading removes like any Book, and the next Started Book
	// takes over.
	earlier, err := store.CreateBook(ctx, domain.Book{OwnerID: learner.ID, Title: "Earlier Reader", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	seedProjectionCurrent(t, ctx, store, learner.ID, earlier.ID)
	current, err := store.CreateBook(ctx, domain.Book{OwnerID: learner.ID, Title: "Current Reader", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	seedProjectionCurrent(t, ctx, store, learner.ID, current.ID)
	detail, err := store.GetBookDetail(ctx, learner.ID, current.ID)
	require.NoError(t, err)
	require.True(t, detail.IsCurrentReading)

	removedCurrent := perform(t, h, http.MethodPost, "/library/books/"+current.ID+"/remove", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, removedCurrent.Code, removedCurrent.Body.String())
	assert.Contains(t, removedCurrent.Header().Get("Location"), url.QueryEscape("Removed from Reading."))
	_, err = store.GetBookDetail(ctx, learner.ID, current.ID)
	require.ErrorIs(t, err, domain.ErrNotFound, "the Current reading leaves My Books")
	next, err := store.GetCurrentReading(ctx, learner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, earlier.ID, next.BookID, "the next Started Book becomes current")
	stillInReading, err := store.GetBookDetail(ctx, learner.ID, unreadID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, stillInReading.WorkflowBucket(), "the Classical Book stays in Reading")
}
