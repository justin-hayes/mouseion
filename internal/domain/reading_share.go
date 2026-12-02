package domain

import (
	"cmp"
	"slices"
	"time"
)

// ReadingSharePiece is part of a unit's text that a counting Read span showed:
// half-open code-point offsets into the unit's stored text.
type ReadingSharePiece struct {
	Start int64
	End   int64
}

// ReadingShareUnit is one unit as "What you've read" measures it: its text
// length in code points, whether Study selected it, and the pieces of the
// counting Read spans that cover it.
type ReadingShareUnit struct {
	TextLength int64
	Selected   bool
	Pieces     []ReadingSharePiece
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

// CoveredShare is the share of a unit's text the pieces cover, as a whole
// percentage rounded down and never above 100. Pieces are half-open code-point
// ranges; overlapping or repeated pieces count once, and a piece past an end of
// the text is clamped to it.
func CoveredShare(textLength int64, pieces []ReadingSharePiece) int {
	return sharePercent(coveredPoints(textLength, pieces), textLength)
}

// BookCoveredShare is the share of the selected units' text their pieces cover,
// as a whole percentage rounded down and never above 100. Unselected units are
// not counted at all.
func BookCoveredShare(units []ReadingShareUnit) int {
	var covered, total int64
	for _, unit := range units {
		if !unit.Selected {
			continue
		}
		covered += coveredPoints(unit.TextLength, unit.Pieces)
		total += unit.TextLength
	}
	return sharePercent(covered, total)
}

// coveredPoints is how many of the text's code points the pieces cover.
func coveredPoints(textLength int64, pieces []ReadingSharePiece) int64 {
	if textLength <= 0 {
		return 0
	}
	ordered := slices.Clone(pieces)
	slices.SortFunc(ordered, func(a, b ReadingSharePiece) int { return cmp.Compare(a.Start, b.Start) })
	var covered, start, end int64
	for _, piece := range ordered {
		pieceStart, pieceEnd := max(piece.Start, 0), min(piece.End, textLength)
		if pieceStart >= pieceEnd {
			continue
		}
		if pieceStart > end {
			covered += end - start
			start, end = pieceStart, pieceEnd
			continue
		}
		end = max(end, pieceEnd)
	}
	return covered + end - start
}

// sharePercent is covered as a whole percentage of total, rounded down, capped
// at 100, and 0 when there is no text.
func sharePercent(covered, total int64) int {
	if total <= 0 {
		return 0
	}
	return int(min(covered*100/total, 100))
}
