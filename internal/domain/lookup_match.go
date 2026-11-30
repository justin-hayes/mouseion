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

// LookupText is an extracted unit's text prepared for matching Lookups and
// Highlights: Unicode normalised (NFC), a base character with its combining
// marks at a time, every run of whitespace one space, soft hyphens (U+00AD)
// removed, typographic apostrophes straight, case kept. It remembers where each normalised character came from,
// so a match is reported in the original text. Prepare a unit once and match
// every Lookup against it.
type LookupText struct {
	text string
	// from and to hold, for each rune of text, the rune offsets in the original
	// where it starts and ends.
	from, to []int
}

// softHyphen marks where a word may break; renderers insert it and readers
// never see it.
const softHyphen = '\u00ad'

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
			case r == softHyphen:
				continue // an invisible hyphenation point, never part of the text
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

// LookupFinding is what looking for a Lookup's context in one unit's text found.
type LookupFinding int

const (
	// LookupNoMatch: the context is not in the text.
	LookupNoMatch LookupFinding = iota
	// LookupOneMatch: the context is in the text exactly once.
	LookupOneMatch
	// LookupManyMatches: the context is in the text more than once, so no place
	// in it is the one the learner selected.
	LookupManyMatches
)

// Find is the one place the surface sits in the text with the Lookup's context
// around it. Its span is returned only for LookupOneMatch: a surface found
// nowhere, or found more than once with that context (which is
// LookupManyMatches, so the caller can say why), is no span. Texts compare
// Unicode-normalised, with whitespace runs as one space and case kept.
//
// The context sits immediately around the surface. The one tolerance is a
// single space at each join between the context and the surface: KOReader
// joins its words with spaces, and the text may have none where punctuation
// or an elision comes (`(` + `Das`, `dell'` + `anima`). A join with no space
// must not split a word, so `foo`, `bar` and `baz` do not match inside
// `foobarbaz`. The context's outer end needs no separator when the unit begins
// or ends inside the context (KOReader's context runs on into the
// neighbouring chapter), and an empty context matches only where the unit
// begins or ends at the surface. Anywhere else a context starts or ends on a
// word boundary.
func (t *LookupText) Find(before, surface, after string) (LookupSpan, LookupFinding) {
	spans := t.matches(before, surface, after)
	switch len(spans) {
	case 0:
		return LookupSpan{}, LookupNoMatch
	case 1:
		return spans[0], LookupOneMatch
	}
	return LookupSpan{}, LookupManyMatches
}

// matches lists every place the surface sits in the text with the context
// around it. Find is its one caller.
func (t *LookupText) matches(before, surface, after string) []LookupSpan {
	b, a := prepareLookupString(before), prepareLookupString(after)
	return t.scan(surface, func(preceding, following, s string) bool {
		return contextBeforeFits(preceding, b, s) && contextAfterFits(following, s, a)
	})
}

// FindSurface is the one place the surface sits in the text, with no context
// around it: a Highlight is found by its text alone. As with Find, the span is
// returned only for LookupOneMatch, and a surface found more than once is
// LookupManyMatches.
func (t *LookupText) FindSurface(surface string) (LookupSpan, LookupFinding) {
	spans := t.scan(surface, func(_, _, _ string) bool { return true })
	switch len(spans) {
	case 0:
		return LookupSpan{}, LookupNoMatch
	case 1:
		return spans[0], LookupOneMatch
	}
	return LookupSpan{}, LookupManyMatches
}

// scan lists every place the prepared surface sits in the text, in original
// rune offsets, for which fits accepts the text before and after it and the
// prepared surface. Matches may overlap.
func (t *LookupText) scan(surface string, fits func(preceding, following, surface string) bool) []LookupSpan {
	s := prepareLookupString(surface)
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
		if !fits(t.text[:start], t.text[end:], s) {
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
func contextBeforeFits(preceding, context, surface string) bool {
	spaced := strings.HasSuffix(preceding, " ")
	preceding = strings.TrimSuffix(preceding, " ")
	switch {
	case context == "":
		return preceding == ""
	case strings.HasSuffix(preceding, context):
		before := preceding[:len(preceding)-len(context)]
		return joinFits(context, surface, spaced) && !endsInWord(before)
	default:
		// The unit starts inside the context.
		return strings.HasSuffix(context, preceding) && (preceding == "" || joinFits(preceding, surface, spaced))
	}
}

// contextAfterFits reports whether context is what follows the surface, whose
// following text is following.
func contextAfterFits(following, surface, context string) bool {
	spaced := strings.HasPrefix(following, " ")
	following = strings.TrimPrefix(following, " ")
	switch {
	case context == "":
		return following == ""
	case strings.HasPrefix(following, context):
		return joinFits(surface, context, spaced) && !startsInWord(following[len(context):])
	default:
		// The unit ends inside the context.
		return strings.HasPrefix(context, following) && (following == "" || joinFits(surface, following, spaced))
	}
}

// joinFits reports whether left and right, which the text joins with a space
// (spaced) or with nothing, may sit together: with nothing between them they
// must not be two parts of one word.
func joinFits(left, right string, spaced bool) bool {
	return spaced || !endsInWord(left) || !startsInWord(right)
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

func endsInWord(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return s != "" && isWordRune(r)
}

func startsInWord(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return s != "" && isWordRune(r)
}
