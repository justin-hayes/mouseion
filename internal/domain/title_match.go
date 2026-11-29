package domain

import (
	"regexp"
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
