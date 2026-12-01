package domain

import (
	"math"
	"time"
)

// PositionSource is where a Position report came from: the learner's own entry,
// the progress a Device pushed through KOReader's kosync, or the last Page
// visit of a Reading day in the statistics a Device sent.
type PositionSource string

const (
	PositionSourceManual       PositionSource = "manual"
	PositionSourceProgressSync PositionSource = "progress_sync"
	PositionSourceStatistics   PositionSource = "statistics"
)

// ReadingPosition is a Book's latest known place in it: its latest Position
// report. Fraction is the fraction of the whole Book from 0 to 1, held to six
// decimal places. A Book with no report has no Reading position, which is not
// the same as 0%.
type ReadingPosition struct {
	Fraction float64
	// Place is the page and page count the learner entered, nil for a
	// percentage entry.
	Place  *PagePlace
	Source PositionSource
	// DeviceName is the name of the Device that pushed a progress_sync report or
	// sent a statistics one, empty for a manual one.
	DeviceName string
	RecordedAt time.Time
	// Chapter is the unit of the Book's analysed text a Device report points
	// into, derived whenever the Book detail is read and never stored. Nil when
	// there is none; ChapterRefusal then says why. Only the Book detail read
	// loads either, and the Current reading hero reads that detail for its one
	// Book; the list reads never do.
	Chapter        *ChapterAnchor
	ChapterRefusal ChapterRefusalError
	// Sentence is the sentence of the Book's current analysis the latest report
	// is anchored to, read with the Chapter. Nil when the report has no anchor
	// yet, or only a chapter-level (unit) one.
	Sentence *PositionSentence
}

// PagePlace is a page of a Book's page count ("page 120 of 340"). The page
// count is at least 1 and the page runs from 0 to the page count.
type PagePlace struct {
	Page, Count int
}

// Percent is the whole percentage shown for the position, floored so a
// position of 99.6% never reads as 100%.
func (p ReadingPosition) Percent() int {
	// The stored fraction has six decimals, so scaling to millionths is exact
	// and the integer division floors without float error (0.29 stays 29).
	millionths := int64(math.Round(p.Fraction * 1e6))
	return int(millionths / 10000)
}
