package domain

import (
	"fmt"
	"strconv"
	"strings"
)

// ChapterRefusal is the stable reason a Position report has no chapter. The
// chapter is worked out whenever it is shown and never stored, so a refusal is
// as transient as the evidence behind it.
type ChapterRefusal string

const (
	// ChapterNoDeviceLocation: the report is not a Device's progress, or it
	// carries no location.
	ChapterNoDeviceLocation ChapterRefusal = "no_device_location"
	// ChapterNotAnXPointer: the location is not a KOReader xpointer, for example
	// a page number.
	ChapterNotAnXPointer ChapterRefusal = "not_an_xpointer"
	// ChapterMalformedXPointer: the location names a DocFragment but not a
	// usable one.
	ChapterMalformedXPointer ChapterRefusal = "malformed_xpointer"
	// ChapterNoAnalysis: the Book has no analysis in effect to read a chapter
	// from.
	ChapterNoAnalysis ChapterRefusal = "no_analysis"
	// ChapterNoText: the analysed text has no units.
	ChapterNoText ChapterRefusal = "no_text"
	// ChapterDifferentFile: the report is for another file than the one the
	// analysis was built from.
	ChapterDifferentFile ChapterRefusal = "different_file"
	// ChapterOutsideText: the fragment is not part of the extracted text, as a
	// non-linear, navigation, non-XHTML or empty spine item is not.
	ChapterOutsideText ChapterRefusal = "outside_text"
)

func (r ChapterRefusal) Error() string { return "no chapter for the position: " + string(r) }

// ChapterReport is the part of a Position report the chapter is read from.
type ChapterReport struct {
	Source   PositionSource
	Digest   string
	Progress string
}

// ChapterText is the analysed text of a Book: the Document digest of the
// content revision its current analysis was built from, and the units of that
// snapshot in reading order. Units may be left empty when the digest does not
// match the report's, since they cannot anchor it.
type ChapterText struct {
	DocumentDigest string
	Units          []ExtractedUnit
}

// ChapterAnchor is the unit of the analysed text a device position falls in.
type ChapterAnchor struct {
	UnitID string
	Title  string
	// FromManifestID reports a title taken from the manifest ID rather than a
	// heading, so it names nothing a learner would recognise.
	FromManifestID bool
	// Ordinal is the unit's place among the snapshot's units in reading
	// order, from 1, and UnitCount their number.
	Ordinal, UnitCount int
}

// Label is how the chapter reads: its title, or "section N of M" when the
// title is only a manifest ID.
func (a ChapterAnchor) Label() string {
	if a.FromManifestID || strings.TrimSpace(a.Title) == "" {
		return fmt.Sprintf("section %d of %d", a.Ordinal, a.UnitCount)
	}
	return a.Title
}

// AnchorChapter finds the unit a device report points into. It refuses with a
// ChapterRefusal when the report is not a device location, is not an xpointer,
// the Book has no analysis or text, the report is for a different file than the
// analysis, or the fragment has no unit. analysis is nil for a Book with no
// analysis in effect.
func AnchorChapter(report ChapterReport, analysis *ChapterText) (ChapterAnchor, error) {
	if report.Source != PositionSourceProgressSync || report.Progress == "" {
		return ChapterAnchor{}, ChapterNoDeviceLocation
	}
	spineIndex, err := ParseDocFragment(report.Progress)
	if err != nil {
		return ChapterAnchor{}, err
	}
	if analysis == nil {
		return ChapterAnchor{}, ChapterNoAnalysis
	}
	if analysis.DocumentDigest == "" || analysis.DocumentDigest != report.Digest {
		return ChapterAnchor{}, ChapterDifferentFile
	}
	if len(analysis.Units) == 0 {
		return ChapterAnchor{}, ChapterNoText
	}
	for position, unit := range analysis.Units {
		if unit.SpineIndex != spineIndex {
			continue
		}
		return ChapterAnchor{
			UnitID: unit.ID, Title: unit.Title, FromManifestID: unit.TitleSource == UnitTitleManifestID,
			Ordinal: position + 1, UnitCount: len(analysis.Units),
		}, nil
	}
	return ChapterAnchor{}, ChapterOutsideText
}

const docFragmentPrefix = "/body/DocFragment["

// maxDocFragmentDigits bounds the digits read for a fragment number, so a long
// number is malformed rather than an overflow.
const maxDocFragmentDigits = 9

// ParseDocFragment reads the spine index a KOReader xpointer points into.
// DocFragment[N] is the Nth spine item, counted from 1, so its spine index is
// N-1. A location that does not start with a DocFragment is
// ChapterNotAnXPointer; one with a missing, zero or non-numeric number, or no
// closing bracket, is ChapterMalformedXPointer.
func ParseDocFragment(progress string) (uint64, error) {
	rest, found := strings.CutPrefix(progress, docFragmentPrefix)
	if !found {
		return 0, ChapterNotAnXPointer
	}
	digits, after, closed := strings.Cut(rest, "]")
	if !closed || digits == "" || len(digits) > maxDocFragmentDigits || !digitsOnly(digits) {
		return 0, ChapterMalformedXPointer
	}
	if after != "" && !strings.HasPrefix(after, "/") {
		return 0, ChapterMalformedXPointer
	}
	number, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || number == 0 {
		return 0, ChapterMalformedXPointer
	}
	return number - 1, nil
}
