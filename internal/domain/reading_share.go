package domain

import (
	"cmp"
	"slices"
	"time"
	"unicode"
)

// ReadingSharePiece is part of a unit's text that a counting Read span showed:
// half-open code-point offsets into the unit's stored text.
type ReadingSharePiece struct {
	Start int64
	End   int64
}

// ReadingShareUnit is one unit as "What you've read" measures it: its stored
// text, whether Study selected it, and the pieces of the counting Read spans
// that cover it. An unselected unit is never measured, so its text may be
// left empty.
type ReadingShareUnit struct {
	Text     string
	Selected bool
	Pieces   []ReadingSharePiece
}

// BookReadingShare is what Book detail shows of what was read: the Book's
// selected units in reading order, each with its share and when it was last
// read, and the Book's total share over the selected units.
type BookReadingShare struct {
	Units []BookReadingShareUnit
	Total int
}

// BookReadingShareUnit is one selected unit's share of what was read.
type BookReadingShareUnit struct {
	UnitID string
	Title  string
	Share  int
	// LastRead is when a counting Read span last showed part of the unit; the
	// zero time means no counting span showed it.
	LastRead time.Time
}

// CoveredShare is the share of a unit's stored text the pieces cover, as a
// whole percentage rounded down and never above 100. Pieces are half-open
// code-point ranges; overlapping or repeated pieces count once, and a piece past
// an end of the text is clamped to it.
//
// A gap that holds only whitespace counts as read when it lies between two
// pieces or between a piece and an end of the text: a page that ends at a
// paragraph or sentence boundary stops just before the separator the next page
// starts just after. A gap with any other character is not bridged, and text no
// piece covers at all stays unread.
func CoveredShare(text string, pieces []ReadingSharePiece) int {
	points := []rune(text)
	return sharePercent(coveredPoints(points, pieces), int64(len(points)))
}

// BookCoveredShare is the share of the selected units' text their pieces cover,
// by the same rule as CoveredShare, as a whole percentage rounded down and never
// above 100. Unselected units are not counted at all.
func BookCoveredShare(units []ReadingShareUnit) int {
	var covered, total int64
	for _, unit := range units {
		if !unit.Selected {
			continue
		}
		points := []rune(unit.Text)
		covered += coveredPoints(points, unit.Pieces)
		total += int64(len(points))
	}
	return sharePercent(covered, total)
}

// coveredPoints is how many of the text's code points the pieces cover once
// whitespace-only gaps between them, and before the first or after the last,
// are bridged.
func coveredPoints(text []rune, pieces []ReadingSharePiece) int64 {
	spans := mergedSpans(int64(len(text)), pieces)
	if len(spans) == 0 {
		return 0
	}
	var covered int64
	start, end := spans[0].Start, spans[0].End
	if onlySpace(text[:start]) {
		start = 0
	}
	for _, next := range spans[1:] {
		if onlySpace(text[end:next.Start]) {
			end = next.End
			continue
		}
		covered += end - start
		start, end = next.Start, next.End
	}
	if onlySpace(text[end:]) {
		end = int64(len(text))
	}
	return covered + end - start
}

// mergedSpans is the pieces clamped to a text of the given length, with empty
// pieces dropped and overlapping or touching pieces merged, in text order.
func mergedSpans(textLength int64, pieces []ReadingSharePiece) []ReadingSharePiece {
	ordered := slices.Clone(pieces)
	slices.SortFunc(ordered, func(a, b ReadingSharePiece) int { return cmp.Compare(a.Start, b.Start) })
	var merged []ReadingSharePiece
	for _, piece := range ordered {
		start, end := max(piece.Start, 0), min(piece.End, textLength)
		if start >= end {
			continue
		}
		if last := len(merged) - 1; last >= 0 && start <= merged[last].End {
			merged[last].End = max(merged[last].End, end)
			continue
		}
		merged = append(merged, ReadingSharePiece{Start: start, End: end})
	}
	return merged
}

// onlySpace reports whether the code points are all whitespace, by the same
// unicode.IsSpace rule that normalizes the whitespace of stored unit text and
// separates its paragraphs with "\n\n". Empty text is only whitespace.
func onlySpace(points []rune) bool {
	for _, r := range points {
		if !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// sharePercent is covered as a whole percentage of total, rounded down, capped
// at 100, and 0 when there is no text.
func sharePercent(covered, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(min(covered*100/total, 100))
}
