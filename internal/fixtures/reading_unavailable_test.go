package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedUnavailableBookIsUnavailableAndItsFailedJobIsListed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 3, 12, 0, 0, 0, time.UTC)
	store := NewStoreAt(now)
	store.SeedUnavailableBook(OwnerID)

	books, err := store.ListMyBooksWithEvidence(t.Context(), OwnerID)
	require.NoError(t, err)
	var book domain.MyBook
	for _, candidate := range books {
		if candidate.Book.ID == UnavailableBookID {
			book = candidate
			break
		}
	}
	require.Equal(t, UnavailableBookID, book.Book.ID, "the seed appends the Unavailable Book")
	capabilities, err := Capabilities{}.GetCapabilities(t.Context())
	require.NoError(t, err)
	ready := domain.NewReadyLanguages(capabilities.ReadyLanguages())
	require.Equal(t, domain.BookState{Group: domain.BookStateUnavailable, Condition: domain.ConditionLanguageUnsupported}, domain.ClassifyBookState(book, now, ready))

	jobs, err := store.ListBookPreparationJobs(t.Context(), OwnerID)
	require.NoError(t, err)
	listed := false
	for _, job := range jobs {
		if job.BookID != UnavailableBookID {
			continue
		}
		listed = true
		assert.Equal(t, domain.JobLifecycleFailed, job.Lifecycle)
		assert.Equal(t, domain.BookPreparationCodeDependencyParsingUnavailable, job.Code)
	}
	assert.True(t, listed, "Activity lists the failed job under Done")
}
