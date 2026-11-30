package domain

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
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

// PositionRefusalError is the stable reason a learner's position input is refused.
type PositionRefusalError string

const (
	// ErrPositionMissing: nothing was entered.
	ErrPositionMissing PositionRefusalError = "missing"
	// ErrPositionNotANumber: the input is not a number with at most one
	// decimal place.
	ErrPositionNotANumber PositionRefusalError = "not_a_number"
	// ErrPositionOutOfRange: the percentage is below 0 or above 100.
	ErrPositionOutOfRange PositionRefusalError = "out_of_range"
	// ErrPositionPageNotANumber: the page is not a whole number.
	ErrPositionPageNotANumber PositionRefusalError = "page_not_a_number"
	// ErrPositionPageOutOfRange: the page is negative or past the page count.
	ErrPositionPageOutOfRange PositionRefusalError = "page_out_of_range"
	// ErrPositionPageCountNotANumber: a page was entered without a page count,
	// or the page count is not a whole number.
	ErrPositionPageCountNotANumber PositionRefusalError = "page_count_not_a_number"
	// ErrPositionPageCountTooSmall: the page count is below 1.
	ErrPositionPageCountTooSmall PositionRefusalError = "page_count_too_small"
	// ErrPositionPageCountTooLarge: the page count is beyond what a Book holds.
	ErrPositionPageCountTooLarge PositionRefusalError = "page_count_too_large"
)

func (r PositionRefusalError) Error() string { return "reading position refused: " + string(r) }

// ErrNothingToUndo refuses withdrawing a position when the Book has no Position
// report.
var ErrNothingToUndo = errors.New("the Book has no position entry to undo")

// ErrLatestPositionNotManual refuses withdrawing a position whose latest report
// did not come from the learner's own entry. Only a manual report is withdrawn.
var ErrLatestPositionNotManual = errors.New("the latest Reading position was not entered by hand")

var percentagePattern = regexp.MustCompile(`^([+-]?)(\d+)(?:\.(\d+))?$`)

// maxPercentageDigits bounds the whole-number digits read, so an absurdly long
// number is out of range rather than an overflow.
const maxPercentageDigits = 6

// PositionFromPercentage turns a learner's percentage, from 0 to 100 with at
// most one decimal place, into a fraction from 0 to 1. A trailing percent sign
// is allowed.
func PositionFromPercentage(input string) (float64, error) {
	text := strings.TrimSpace(input)
	if text == "" {
		return 0, ErrPositionMissing
	}
	text = strings.TrimSpace(strings.TrimSuffix(text, "%"))
	match := percentagePattern.FindStringSubmatch(text)
	if match == nil {
		return 0, ErrPositionNotANumber
	}
	negative := match[1] == "-"
	whole := strings.TrimLeft(match[2], "0")
	decimals := strings.TrimRight(match[3], "0")
	if len(decimals) > 1 {
		return 0, ErrPositionNotANumber
	}
	if len(whole) > maxPercentageDigits {
		return 0, ErrPositionOutOfRange
	}
	tenths := 0
	for _, digit := range whole + decimals + strings.Repeat("0", 1-len(decimals)) {
		tenths = tenths*10 + int(digit-'0')
	}
	if (negative && tenths > 0) || tenths > 1000 {
		return 0, ErrPositionOutOfRange
	}
	return float64(tenths) / 1000, nil
}

// PositionEntry is a learner's input turned into a Position report's content:
// the fraction of the whole Book, and the page and page count when the learner
// entered them.
type PositionEntry struct {
	Fraction float64
	Place    *PagePlace
}

// maxPageDigits bounds the digits read for a page or page count, so a long
// number is refused rather than overflowing. A page count has far fewer in
// practice.
const maxPageDigits = 9

// PositionFromEntry turns the learner's page, page count and percentage into a
// Position report's content. A page wins: when one is entered the percentage is
// ignored, and the fraction is page / count truncated to millionths. With no
// page the percentage is used and the page count is ignored. Every refusal is a
// PositionRefusalError.
func PositionFromEntry(page, pageCount, percentage string) (PositionEntry, error) {
	page, pageCount = strings.TrimSpace(page), strings.TrimSpace(pageCount)
	if page == "" {
		fraction, err := PositionFromPercentage(percentage)
		return PositionEntry{Fraction: fraction}, err
	}
	count, err := parseCount(pageCount)
	if err != nil {
		return PositionEntry{}, err
	}
	number, err := parsePage(page, count)
	if err != nil {
		return PositionEntry{}, err
	}
	// Millionths in integers: page*1e6 stays within int64 for nine digits, and
	// the integer division truncates so the stored numeric never rounds up.
	millionths := int64(number) * 1_000_000 / int64(count)
	return PositionEntry{Fraction: float64(millionths) / 1e6, Place: &PagePlace{Page: number, Count: count}}, nil
}

// parseCount reads the page count: a whole number of at least 1.
func parseCount(text string) (int, error) {
	if !digitsOnly(strings.TrimPrefix(text, "-")) || text == "" {
		return 0, ErrPositionPageCountNotANumber
	}
	if strings.HasPrefix(text, "-") {
		return 0, ErrPositionPageCountTooSmall
	}
	if len(strings.TrimLeft(text, "0")) > maxPageDigits {
		return 0, ErrPositionPageCountTooLarge
	}
	count, err := strconv.Atoi(text)
	if err != nil {
		return 0, ErrPositionPageCountNotANumber
	}
	if count < 1 {
		return 0, ErrPositionPageCountTooSmall
	}
	return count, nil
}

// parsePage reads the page: a whole number from 0 to the page count.
func parsePage(text string, count int) (int, error) {
	if !digitsOnly(strings.TrimPrefix(text, "-")) {
		return 0, ErrPositionPageNotANumber
	}
	if strings.HasPrefix(text, "-") && strings.Trim(text, "-0") != "" {
		return 0, ErrPositionPageOutOfRange
	}
	trimmed := strings.TrimLeft(strings.TrimPrefix(text, "-"), "0")
	if len(trimmed) > maxPageDigits {
		return 0, ErrPositionPageOutOfRange
	}
	page := 0
	if trimmed != "" {
		var err error
		if page, err = strconv.Atoi(trimmed); err != nil {
			return 0, ErrPositionPageNotANumber
		}
	}
	if page > count {
		return 0, ErrPositionPageOutOfRange
	}
	return page, nil
}

// digitsOnly reports whether text is a non-empty run of ASCII digits.
func digitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
