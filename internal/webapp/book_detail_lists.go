package webapp

import (
	"maps"
	"net/url"
	"slices"
)

// Book detail pages four lists in place: Words, Lookups, Highlights and
// Reading days.
// Each owns its query parameters, and every link or form of one list carries
// the others' parameters from the request, so paging one list keeps the
// others where they are, with or without JavaScript. static/layout.js keeps
// the carried parameters current after htmx pages a list in place.
var (
	bookWordsParams       = []string{"q", "state", "upcoming", "page", "rev"}
	bookLookupsParams     = []string{"lookups"}
	bookHighlightsParams  = []string{"highlights"}
	bookReadingDaysParams = []string{"reading_days"}
)

// bookDetailCarry is the request's parameters of the named lists, for the links
// of another list to carry. A parameter the request lacks is left out.
func bookDetailCarry(query url.Values, lists ...[]string) url.Values {
	carry := url.Values{}
	for _, key := range slices.Concat(lists...) {
		if values, ok := query[key]; ok {
			carry[key] = slices.Clone(values)
		}
	}
	return carry
}

// bookDetailAddress is the Book detail page with one list's parameters, the
// other lists' carried ones, and the fragment, if any. A carried parameter
// never overrides the list's own.
func bookDetailAddress(bookID string, own, carry url.Values, fragment string) string {
	values := url.Values{}
	maps.Copy(values, carry)
	maps.Copy(values, own)
	address := bookDetailURL(bookID)
	if encoded := values.Encode(); encoded != "" {
		address += "?" + encoded
	}
	if fragment != "" {
		address += "#" + fragment
	}
	return address
}
