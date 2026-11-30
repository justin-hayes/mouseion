package domain

import (
	"strings"
	"unicode/utf8"
)

// PositionPrecision is how closely a Device position was placed in the analysed
// text. Exact is the sentence at the xpointer's own character. Unwrapped and
// element are the fallbacks for a position the text cannot be matched at
// exactly. Unit is the chapter only: no sentence is named.
type PositionPrecision string

const (
	PositionPrecisionExact     PositionPrecision = "exact"
	PositionPrecisionUnwrapped PositionPrecision = "unwrapped"
	PositionPrecisionElement   PositionPrecision = "element"
	PositionPrecisionUnit      PositionPrecision = "unit"
)

// PositionSentence is the sentence a Device report is anchored to: its text and
// its place in the analysis, with how exactly the position was placed in it.
type PositionSentence struct {
	Text      string
	Ordinal   int64
	Precision PositionPrecision
}

// PositionPlace is where a report's xpointer lands in the analysed text: the
// precision, and for any but a unit one the offset in the unit text and the ordinal of
// the sentence there. A unit place carries neither.
type PositionPlace struct {
	Precision PositionPrecision
	Offset    int64
	Ordinal   int64
}

// SentenceSpan is one analysed sentence of a unit: its ordinal, its text and its
// code-point offsets in the unit text, the end exclusive.
type SentenceSpan struct {
	Ordinal    int64
	Text       string
	Start, End int64
}

// ChooseSentence is the sentence a point in the unit text belongs to: the one
// whose offsets contain the point, the next one when the point is in a gap
// between sentences, and the last one when it is past the end of them all. The
// sentences are in text order. It is false when the unit has none, as an
// unselected unit has none, so the position keeps only its chapter.
func ChooseSentence(sentences []SentenceSpan, point int64) (SentenceSpan, bool) {
	if len(sentences) == 0 {
		return SentenceSpan{}, false
	}
	for _, sentence := range sentences {
		if point < sentence.End {
			return sentence, true
		}
	}
	return sentences[len(sentences)-1], true
}

// MaxQuoteRunes is how long a quoted sentence may be on Book detail.
const MaxQuoteRunes = 160

// QuoteSentence shortens a sentence to at most maxRunes with an ellipsis, cut
// at a word boundary. A sentence that fits is returned whole, with its
// whitespace collapsed. A first word longer than the limit is cut inside it.
func QuoteSentence(text string, maxRunes int) string {
	words := strings.Fields(text)
	whole := strings.Join(words, " ")
	if utf8.RuneCountInString(whole) <= maxRunes {
		return whole
	}
	const ellipsis = "…"
	limit := maxRunes - 1
	quote := ""
	for _, word := range words {
		next := word
		if quote != "" {
			next = quote + " " + word
		}
		if utf8.RuneCountInString(next) > limit {
			break
		}
		quote = next
	}
	if quote == "" {
		quote = string([]rune(whole)[:limit])
	}
	return quote + ellipsis
}
