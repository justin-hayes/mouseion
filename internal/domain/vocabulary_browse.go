package domain

import (
	"cmp"
	"slices"
)

// VocabularyBrowsePageSize is how many words one page of a Book's word list
// shows.
const VocabularyBrowsePageSize = 25

// UpcomingBrowseRow is one Browse row whose identity occurs in the Book's
// Upcoming text, with the counted-token index of its earliest occurrence.
type UpcomingBrowseRow struct {
	Row   VocabularyBrowseRow
	First int
}

// SortUpcomingBrowseRows orders kept rows by upcoming count descending, then
// earliest first occurrence, preserving the caller's Browse order on ties.
func SortUpcomingBrowseRows(rows []UpcomingBrowseRow) {
	slices.SortStableFunc(rows, func(a, b UpcomingBrowseRow) int {
		if c := cmp.Compare(b.Row.UpcomingCount, a.Row.UpcomingCount); c != 0 {
			return c
		}
		return cmp.Compare(a.First, b.First)
	})
}
