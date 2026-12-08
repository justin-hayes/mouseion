package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// chosenBookScenarios pin ADR 0117's invariant: My Books holds only chosen
// Books, so every store operation that creates a Book leaves it Currently
// reading, To Read or Read. No path creates a member the learner never chose.
func chosenBookScenarios() []Scenario {
	return []Scenario{{
		Name: "every operation that creates a Book leaves it chosen",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedClassicalCatalog(t)
			report, err := h.Classical().AddClassicalReadingUnits(owner, []string{ClassicalUnitBook1Key})
			require.NoError(t, err)
			requireChosen(t, h, owner, report.Books[0].BookID, "Classical Add")

			classicalRead, err := h.Classical().MarkClassicalReadingUnitPreviouslyRead(owner, ClassicalUnitBook2Key)
			require.NoError(t, err)
			requireChosen(t, h, owner, classicalRead.Book.ID, "Classical I've read this")

			acquired, err := h.BookState().ResolveOrCreateBookForAcquisition(owner, "chosen-new-source", Language, "Acquired")
			require.NoError(t, err)
			requireChosen(t, h, owner, acquired, "EPUB ingest that creates a Book")
		},
	}}
}

// requireChosen fails unless the Book is in My Books with one projection
// bucket.
func requireChosen(t *testing.T, h Harness, owner, bookID, operation string) {
	t.Helper()
	detail, err := h.BookState().GetBookDetail(owner, bookID)
	require.NoError(t, err, "%s leaves the Book in My Books", operation)
	require.NotEqual(t, domain.MyBookBucketNone, detail.WorkflowBucket(), "%s leaves the Book in a bucket", operation)
}
