package domain

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Unmatched verse layout thresholds (spec #4245, Implementation Decisions).
// The calibration rests on five Books; revise the thresholds and calibration
// table together and keep the rule in one place.
const (
	unmatchedVerseLayoutMinGroups      = 200
	unmatchedVerseLayoutMaxMedian      = 45
	unmatchedVerseLayoutMinOpenEndings = 0.40
	unmatchedVerseLayoutMinBareNumbers = 0.02
)

// unmatchedVerseLayoutGroupSeparator splits a unit's text into line groups on
// runs of two or more newlines.
var unmatchedVerseLayoutGroupSeparator = regexp.MustCompile("\n\n+")

// unmatchedVerseLayoutBareNumber matches a printed line number group in full:
// Arabic or Roman numerals, optionally one trailing lowercase letter or a full
// stop.
var unmatchedVerseLayoutBareNumber = regexp.MustCompile(`^(\d+|[IVXLCivxlc]+)[a-z]?\.?$`)

// unmatchedVerseLayoutSentenceEnds are the runes that end a sentence,
// including the Greek question mark and ano teleia.
const unmatchedVerseLayoutSentenceEnds = ".!?…;:·\u037e\u0387"

// unmatchedVerseLayoutTrailingMarks are stripped from the end of a group in a
// loop before its last character is judged: quotes and closing brackets.
// Whitespace is stripped too.
const unmatchedVerseLayoutTrailingMarks = "\"'«»“”„‘’)]"

// UnmatchedVerseLayoutUnit is one snapshot unit's text and whether it is
// selected as Main text (ADR 0066).
type UnmatchedVerseLayoutUnit struct {
	Text     string
	Selected bool
}

// UnmatchedVerseLayoutResult is the outcome of the Unmatched verse layout
// diagnostic. S1 is the open-endings share, S2 the median group length in
// code points, S3 the bare-numbers share. The zero value is not judged.
type UnmatchedVerseLayoutResult struct {
	Judged bool
	S1     float64
	S2     int
	S3     float64
	Fired  bool
}

// UnmatchedVerseLayout diagnoses a snapshot's selected units for Unmatched
// verse layout (ADR 0200 §1). It only reports and never changes extraction.
//
// Only selected units count, in unit order. Each unit's text is split into
// line groups on runs of two or more newlines; each group is trimmed and empty
// groups are dropped. Fewer than 200 groups is not judged. For an even group
// count the median length is the average of the two middle lengths, rounded
// half up to a whole number.
func UnmatchedVerseLayout(units []UnmatchedVerseLayoutUnit) UnmatchedVerseLayoutResult {
	groups := unmatchedVerseLayoutGroups(units)
	if len(groups) < unmatchedVerseLayoutMinGroups {
		return UnmatchedVerseLayoutResult{}
	}
	lengths, openEndings, bareNumbers := unmatchedVerseLayoutMeasures(groups)
	slices.Sort(lengths)
	total := float64(len(groups))
	result := UnmatchedVerseLayoutResult{
		Judged: true,
		S1:     float64(openEndings) / total,
		S2:     unmatchedVerseLayoutMedian(lengths),
		S3:     float64(bareNumbers) / total,
	}
	result.Fired = (result.S2 <= unmatchedVerseLayoutMaxMedian && result.S1 >= unmatchedVerseLayoutMinOpenEndings) ||
		result.S3 >= unmatchedVerseLayoutMinBareNumbers
	return result
}

// unmatchedVerseLayoutGroups splits selected units into trimmed, non-empty
// line groups in unit order.
func unmatchedVerseLayoutGroups(units []UnmatchedVerseLayoutUnit) []string {
	var groups []string
	for _, unit := range units {
		if !unit.Selected {
			continue
		}
		for _, group := range unmatchedVerseLayoutGroupSeparator.Split(unit.Text, -1) {
			if trimmed := strings.TrimSpace(group); trimmed != "" {
				groups = append(groups, trimmed)
			}
		}
	}
	return groups
}

// unmatchedVerseLayoutMeasures returns each group's rune length, the open
// endings count and the bare numbers count.
func unmatchedVerseLayoutMeasures(groups []string) ([]int, int, int) {
	lengths := make([]int, len(groups))
	openEndings, bareNumbers := 0, 0
	for index, group := range groups {
		lengths[index] = utf8.RuneCountInString(group)
		if !unmatchedVerseLayoutEndsSentence(group) {
			openEndings++
		}
		if unmatchedVerseLayoutBareNumber.MatchString(group) {
			bareNumbers++
		}
	}
	return lengths, openEndings, bareNumbers
}

// unmatchedVerseLayoutMedian returns the median of sorted lengths. For an even
// count it averages the two middle lengths, rounding half up to a whole number.
func unmatchedVerseLayoutMedian(sortedLengths []int) int {
	median := sortedLengths[len(sortedLengths)/2]
	if len(sortedLengths)%2 == 0 {
		median = (sortedLengths[len(sortedLengths)/2-1] + sortedLengths[len(sortedLengths)/2] + 1) / 2
	}
	return median
}

// unmatchedVerseLayoutEndsSentence reports whether a group's last character,
// after stripping trailing whitespace, quotes and closing brackets, is one of
// the sentence-ending runes. An empty remainder ends no sentence.
func unmatchedVerseLayoutEndsSentence(group string) bool {
	trimmed := strings.TrimRightFunc(group, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(unmatchedVerseLayoutTrailingMarks, r)
	})
	if trimmed == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(trimmed)
	return strings.ContainsRune(unmatchedVerseLayoutSentenceEnds, last)
}
