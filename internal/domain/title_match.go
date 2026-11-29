package domain

import (
	"regexp"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// trailingEditionPattern matches a trailing parenthetical that names an
// edition, such as "(German Edition)".
var trailingEditionPattern = regexp.MustCompile(`(?i)\s*\([^()]*\bedition\)\s*$`)

// titleSubtitleSeparators start a subtitle: a colon, the middle dot and the
// Greek ano teleia, which is the same mark with its own code point.
const titleSubtitleSeparators = ":\u00b7\u0387"

// NormaliseTitle reduces a title to the form two spellings of one title share.
// It collapses whitespace, drops a subtitle after the first ':' or '·', drops a
// trailing edition parenthetical such as "(German Edition)", then takes
// canonicalization.SearchKey: NFC (a precomposed and a decomposed letter
// agree), lower case with final sigma folded (ς equals σ) and combining marks
// removed (an unaccented title equals its accented spelling).
func NormaliseTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if i := strings.IndexAny(title, titleSubtitleSeparators); i >= 0 {
		title = title[:i]
	}
	title = trailingEditionPattern.ReplaceAllString(title, "")
	return strings.TrimSpace(canonicalization.SearchKey(title))
}

// SuggestBook names the one Book whose normalised title equals the
// document's. No title, no match and several matches give no suggestion.
func SuggestBook(documentTitle string, books []Book) (bookID string, ok bool) {
	want := NormaliseTitle(documentTitle)
	if want == "" {
		return "", false
	}
	for _, book := range books {
		if NormaliseTitle(book.Title) != want {
			continue
		}
		if ok {
			return "", false
		}
		bookID, ok = book.ID, true
	}
	return bookID, ok
}

// TitlesAmbiguous reports whether statistics documents under one Document
// digest name more than one book: their titles differ once normalised with
// NormaliseTitle, so case, accents and an edition suffix do not count. An empty
// title names nothing and is ignored.
func TitlesAmbiguous(titles []string) bool {
	var first string
	for _, title := range titles {
		normalised := NormaliseTitle(title)
		switch {
		case normalised == "":
		case first == "":
			first = normalised
		case normalised != first:
			return true
		}
	}
	return false
}

// DistinctTitles is the sorted, distinct non-empty titles, in byte order.
func DistinctTitles(titles []string) []string {
	distinct := slices.DeleteFunc(slices.Clone(titles), func(title string) bool { return title == "" })
	slices.Sort(distinct)
	return slices.Compact(distinct)
}
