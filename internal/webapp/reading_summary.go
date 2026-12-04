package webapp

import "github.com/justin-hayes/mouseion/internal/domain"

// startedSummaryLead is the summary row's bold lead: "2 more started books".
func startedSummaryLead(count int) string {
	return countNoun(count, "more started book", "more started books")
}

// startedSummaryBooks names at most the first two remaining Started Books in
// the row; the covers and the lead carry the rest.
func startedSummaryBooks(remaining []domain.MyBook) []domain.MyBook {
	if len(remaining) > 2 {
		return remaining[:2]
	}
	return remaining
}
