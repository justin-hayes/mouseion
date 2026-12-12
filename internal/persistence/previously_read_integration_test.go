//go:build integration

package persistence

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreviouslyReadImportConvergesUnderConcurrentRetries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, pool := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)

	owner, err := store.CreateUser(ctx, "previously-read-concurrent")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Imported history", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageTag: "de",
	})
	require.NoError(t, err)

	const retries = 16
	completedAt := time.Date(2026, time.February, 3, 4, 5, 6, 0, time.UTC)
	results := make(chan domain.ReadingCompletion, retries)
	errors := make(chan error, retries)
	var wait sync.WaitGroup
	wait.Add(retries)
	for range retries {
		go func() {
			defer wait.Done()
			completion, importErr := store.ImportPreviouslyRead(ctx, owner.ID, book.ID, completedAt)
			if importErr != nil {
				errors <- importErr
				return
			}
			results <- completion
		}()
	}
	wait.Wait()
	close(results)
	close(errors)
	for importErr := range errors {
		require.NoError(t, importErr)
	}
	var canonical domain.ReadingCompletion
	first := true
	for completion := range results {
		assert.Equal(t, domain.ReadingCompletionPreviouslyRead, completion.Source)
		assert.Zero(t, completion.SnapshotVocabularyCount)
		assert.Zero(t, completion.EligibleVocabularyCount)
		assert.True(t, completion.CompletedAt.Equal(completedAt), "completed at %v, want the time passed in, %v", completion.CompletedAt, completedAt)
		if first {
			canonical = completion
			first = false
		}
		assert.Equal(t, canonical.CompletedAt, completion.CompletedAt)
	}
	var importedCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND book_id=$2 AND completion_source='previously_read_import'`, owner.ID, book.ID).Scan(&importedCount))
	assert.Equal(t, 1, importedCount)
}
