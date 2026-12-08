package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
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
	var listed []domain.BookPreparationJob
	for _, job := range jobs {
		if job.BookID == UnavailableBookID {
			listed = append(listed, job)
		}
	}
	require.Len(t, listed, 1, "Activity lists the failed job under Done")
	t.Run("the listed job failed", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, domain.JobLifecycleFailed, listed[0].Lifecycle)
	})
	t.Run("the job records the dependency-parsing failure", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, domain.BookPreparationCodeDependencyParsingUnavailable, listed[0].Code)
	})
}
