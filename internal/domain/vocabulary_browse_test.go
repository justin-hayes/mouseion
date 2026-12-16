package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSortUpcomingBrowseRowsUsesCountThenFirstOccurrenceThenBrowseOrder(t *testing.T) {
	t.Parallel()
	rows := []UpcomingBrowseRow{
		{Row: VocabularyBrowseRow{CanonicalLemma: "keep-order-first", UpcomingCount: 1}, First: 2},
		{Row: VocabularyBrowseRow{CanonicalLemma: "tie-second", UpcomingCount: 2}, First: 5},
		{Row: VocabularyBrowseRow{CanonicalLemma: "most", UpcomingCount: 3}, First: 9},
		{Row: VocabularyBrowseRow{CanonicalLemma: "tie-first", UpcomingCount: 2}, First: 1},
		{Row: VocabularyBrowseRow{CanonicalLemma: "keep-order-second", UpcomingCount: 1}, First: 2},
	}

	SortUpcomingBrowseRows(rows)

	lemmas := make([]string, len(rows))
	for i, row := range rows {
		lemmas[i] = row.Row.CanonicalLemma
	}
	require.Equal(t, []string{"most", "tie-first", "tie-second", "keep-order-first", "keep-order-second"}, lemmas,
		"count descending, then earliest first occurrence, preserving Browse order on ties")
}
