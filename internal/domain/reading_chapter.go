package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ChapterRefusalError is the stable reason a Position report has no chapter. The
// chapter is worked out whenever it is shown and never stored, so a refusal is
// as transient as the evidence behind it.
type ChapterRefusalError string

const (
	// ErrChapterNoDeviceLocation: the report is not a Device's progress, or it
	// carries no location.
	ErrChapterNoDeviceLocation ChapterRefusalError = "no_device_location"
	// ErrChapterNotAnXPointer: the location is not a usable KOReader xpointer,
	// for example a page number or an xpointer cut short.
	ErrChapterNotAnXPointer ChapterRefusalError = "not_an_xpointer"
	// ErrChapterNoAnalysis: the Book has text but no completed analysis in
	// effect to read a chapter from.
	ErrChapterNoAnalysis ChapterRefusalError = "no_analysis"
	// ErrChapterNoText: the Book has no text, that is no content revision, as a
	// Previously read Book added by its title alone has none.
	ErrChapterNoText ChapterRefusalError = "no_text"
	// ErrChapterDifferentFile: the report is for another file than the one the
	// analysis was built from.
	ErrChapterDifferentFile ChapterRefusalError = "different_file"
	// ErrChapterOutsideText: the fragment is not part of the extracted text, as a
	// non-linear, navigation, non-XHTML or empty spine item is not.
	ErrChapterOutsideText ChapterRefusalError = "outside_text"
)

func (r ChapterRefusalError) Error() string { return "no chapter for the position: " + string(r) }

// ChapterReport is the part of a Position report the chapter is read from.
type ChapterReport struct {
	Source   PositionSource
	Digest   string
	Progress string
}

// LocationRefusal is why the report alone cannot point into the text, nil when
// it names a DocFragment. A store checks it before loading any text, so a
// report that could not anchor costs no text query.
func (r ChapterReport) LocationRefusal() error {
	_, err := r.spineIndex()
	return err
}

// spineIndex is the spine index the report's location names.
func (r ChapterReport) spineIndex() (uint64, error) {
	if r.Source != PositionSourceProgressSync || r.Progress == "" {
		return 0, ErrChapterNoDeviceLocation
	}
	return ParseDocFragment(r.Progress)
}

// ChapterText is the text of a Book: the Document digests its current content
// revision accepts (ADR 0149), whether an analysis is in effect for it, and the
// units of that snapshot in reading order. Units are left empty unless the text
// is analysed and the report's digest is one the revision accepts, since they
// could not anchor it.
type ChapterText struct {
	Analysed        bool
	DocumentDigests []string
	Units           []ExtractedUnit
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
// ChapterRefusalError when the report is not a device location, is not an xpointer,
// the Book has no text or has text with no analysis in effect, the report's digest is not one the
// analysis's revision accepts, or the fragment has no unit. text is nil for a Book with no text.
// Every unit anchors, selected or not, so front and back matter do too.
func AnchorChapter(report ChapterReport, text *ChapterText) (ChapterAnchor, error) {
	spineIndex, err := report.spineIndex()
	if err != nil {
		return ChapterAnchor{}, err
	}
	if text == nil {
		return ChapterAnchor{}, ErrChapterNoText
	}
	if !text.Analysed {
		return ChapterAnchor{}, ErrChapterNoAnalysis
	}
	if report.Digest == "" || !slices.Contains(text.DocumentDigests, report.Digest) {
		return ChapterAnchor{}, ErrChapterDifferentFile
	}
	for position, unit := range text.Units {
		if unit.SpineIndex != spineIndex {
			continue
		}
		return ChapterAnchor{
			UnitID: unit.ID, Title: unit.Title, FromManifestID: unit.TitleSource == UnitTitleManifestID,
			Ordinal: position + 1, UnitCount: len(text.Units),
		}, nil
	}
	return ChapterAnchor{}, ErrChapterOutsideText
}

// IsChapterRefusal reports whether err is a ChapterRefusalError, the stable
// reason a report has no chapter, as opposed to a failure.
func IsChapterRefusal(err error) bool {
	refusal, refused := errors.AsType[ChapterRefusalError](err)
	return refused && refusal != ""
}

// SetPositionChapter records what AnchorChapter returned on the position: the
// chapter, or the stable reason there is none. Any other error is returned, as
// it is no refusal.
func SetPositionChapter(position *ReadingPosition, chapter ChapterAnchor, err error) error {
	if err == nil {
		position.Chapter, position.ChapterRefusal = &chapter, ""
		return nil
	}
	refusal, ok := errors.AsType[ChapterRefusalError](err)
	if !ok {
		return err
	}
	position.Chapter, position.ChapterRefusal = nil, refusal
	return nil
}

const docFragmentPrefix = "/body/DocFragment["

// maxDocFragmentDigits bounds the digits read for a fragment number, so a long
// number is malformed rather than an overflow.
const maxDocFragmentDigits = 9

// ParseDocFragment reads the spine index a KOReader xpointer points into.
// DocFragment[N] is the Nth spine item, counted from 1, so its spine index is
// N-1. A location that does not start with a DocFragment, or whose number is
// missing, zero, non-numeric or overlong, or whose path after it is cut short
// (an unbalanced bracket), is ErrChapterNotAnXPointer.
func ParseDocFragment(progress string) (uint64, error) {
	rest, found := strings.CutPrefix(progress, docFragmentPrefix)
	if !found {
		return 0, ErrChapterNotAnXPointer
	}
	digits, after, closed := strings.Cut(rest, "]")
	if !closed || len(digits) > maxDocFragmentDigits || !digitsOnly(digits) {
		return 0, ErrChapterNotAnXPointer
	}
	if after != "" && (!strings.HasPrefix(after, "/") || !bracketsBalanced(after)) {
		return 0, ErrChapterNotAnXPointer
	}
	number, err := strconv.ParseUint(digits, 10, 64)
	if err != nil || number == 0 {
		return 0, ErrChapterNotAnXPointer
	}
	return number - 1, nil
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

// bracketsBalanced reports that every bracket in the path closes, without
// walking its elements.
func bracketsBalanced(path string) bool {
	depth := 0
	for _, r := range path {
		switch r {
		case '[':
			depth++
		case ']':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}
