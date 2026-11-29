package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// LookupSpan is where a Lookup's surface sits in a unit's text: rune offsets
// into the original, unnormalised text, End exclusive. They are the same
// offsets the analyzer's sentences and tokens use.
type LookupSpan struct{ Start, End int }

// Surface is the text the learner selected: the selection, else the word the
// dictionary was asked for.
func (l Lookup) Surface() string {
	if strings.TrimSpace(l.Selection) != "" {
		return l.Selection
	}
	return l.Word
}

// LookupText is an extracted unit's text prepared for matching Lookups: Unicode
// normalised (NFC), a base character with its combining marks at a time, every run of whitespace one space, typographic apostrophes
// straight, case kept. It remembers where each normalised character came from,
// so a match is reported in the original text. Prepare a unit once and match
// every Lookup against it.
type LookupText struct {
	text string
	// from and to hold, for each rune of text, the rune offsets in the original
	// where it starts and ends.
	from, to []int
}

// NewLookupText prepares text for matching. Each base character is normalised
// together with the combining marks that follow it, which is how the polytonic
// Greek and decomposed umlauts of a source compose.
func NewLookupText(text string) *LookupText {
	t := &LookupText{}
	var b strings.Builder
	runes := []rune(text)
	spaced := false
	for start := 0; start < len(runes); {
		end := start + 1
		for end < len(runes) && unicode.IsMark(runes[end]) {
			end++
		}
		for _, r := range canonicalization.NFC(string(runes[start:end])) {
			switch {
			case unicode.IsSpace(r):
				if spaced {
					t.to[len(t.to)-1] = end // the run's one space spans all of it
					continue
				}
				spaced = true
				r = ' '
			case r == '\u2019':
				spaced = false
				r = '\''
			default:
				spaced = false
			}
			b.WriteRune(r)
			t.from = append(t.from, start)
			t.to = append(t.to, end)
		}
		start = end
	}
	t.text = b.String()
	return t
}

// prepareLookupString is the comparison form of a Lookup's text: prepared like a
// unit's text, without leading or trailing space.
func prepareLookupString(s string) string {
	return strings.TrimSpace(NewLookupText(s).text)
}

// Matches lists every place the surface sits in the text with the Lookup's
// context immediately around it. Texts compare Unicode-normalised, with
// whitespace runs as one space and case kept.
//
// The context before must end where the surface starts and the context after
// must start where it ends, each on a word boundary. A context may differ from
// the text only where the unit starts or ends: a context that runs on past the
// unit's start or end (KOReader's covers neighbouring chapters), or is empty
// because the unit begins or ends at the surface. An empty context anywhere else
// matches nothing.
func (t *LookupText) Matches(before, surface, after string) []LookupSpan {
	b, s, a := prepareLookupString(before), prepareLookupString(surface), prepareLookupString(after)
	if s == "" {
		return nil
	}
	var spans []LookupSpan
	for from := 0; from < len(t.text); {
		i := strings.Index(t.text[from:], s)
		if i < 0 {
			break
		}
		start := from + i
		end := start + len(s)
		_, width := utf8.DecodeRuneInString(t.text[start:])
		from = start + width
		if !contextBeforeFits(t.text[:start], b) || !contextAfterFits(t.text[end:], a) {
			continue
		}
		first := utf8.RuneCountInString(t.text[:start])
		last := first + utf8.RuneCountInString(s) - 1
		spans = append(spans, LookupSpan{Start: t.from[first], End: t.to[last]})
	}
	return spans
}

// contextBeforeFits reports whether context is what precedes the surface, whose
// preceding text is preceding.
func contextBeforeFits(preceding, context string) bool {
	preceding = strings.TrimSuffix(preceding, " ")
	if context == "" {
		return preceding == ""
	}
	if strings.HasSuffix(preceding, context) {
		return len(preceding) == len(context) || preceding[len(preceding)-len(context)-1] == ' '
	}
	// The unit starts inside the context.
	return strings.HasSuffix(context, preceding) && (preceding == "" || context[len(context)-len(preceding)-1] == ' ')
}

// contextAfterFits reports whether context is what follows the surface, whose
// following text is following.
func contextAfterFits(following, context string) bool {
	following = strings.TrimPrefix(following, " ")
	if context == "" {
		return following == ""
	}
	if strings.HasPrefix(following, context) {
		return len(following) == len(context) || following[len(context)] == ' '
	}
	// The unit ends inside the context.
	return strings.HasPrefix(context, following) && (following == "" || context[len(following)] == ' ')
}
