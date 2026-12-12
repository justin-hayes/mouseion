package domain

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseDocFragment(t *testing.T) {
	cases := []struct {
		name     string
		progress string
		index    uint64
		refusal  ChapterRefusalError
	}{
		{"the first fragment", "/body/DocFragment[1]/body/p[2]/text().0", 0, ""},
		{"a later fragment with no path after it", "/body/DocFragment[12]", 11, ""},
		{"fragment zero", "/body/DocFragment[0]/body", 0, ErrChapterNotAnXPointer},
		{"a non-numeric fragment", "/body/DocFragment[x]/body", 0, ErrChapterNotAnXPointer},
		{"an empty fragment", "/body/DocFragment[]/body", 0, ErrChapterNotAnXPointer},
		{"a missing closing bracket", "/body/DocFragment[3", 0, ErrChapterNotAnXPointer},
		{"text after the bracket", "/body/DocFragment[3]x", 0, ErrChapterNotAnXPointer},
		{"an overlong number", "/body/DocFragment[1234567890]/a", 0, ErrChapterNotAnXPointer},
		{"a signed number", "/body/DocFragment[-1]/a", 0, ErrChapterNotAnXPointer},
		{"an unclosed bracket in the path", "/body/DocFragment[1]/p[", 0, ErrChapterNotAnXPointer},
		{"a stray closing bracket in the path", "/body/DocFragment[1]/p]", 0, ErrChapterNotAnXPointer},
		{"a nested bracket left open", "/body/DocFragment[1]/p[a[1]", 0, ErrChapterNotAnXPointer},
		{"a page number", "120", 0, ErrChapterNotAnXPointer},
		{"another xpointer", "/body/div[1]", 0, ErrChapterNotAnXPointer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			index, err := ParseDocFragment(tc.progress)
			if tc.refusal != "" {
				require.Equal(t, tc.refusal, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.index, index)
		})
	}
}

// chapterUnits is a Book whose spine items 2 and 4 (indexes 1 and 3) have no
// unit: a navigation page and an empty one.
func chapterUnits() []ExtractedUnit {
	return []ExtractedUnit{
		{ID: "u0", Order: 0, SpineIndex: 0, Title: "Vorwort", TitleSource: UnitTitleHeading, ManifestID: "chap-01"},
		{ID: "u2", Order: 1, SpineIndex: 2, Title: "chap-02", TitleSource: UnitTitleManifestID, ManifestID: "chap-02"},
		{ID: "u4", Order: 2, SpineIndex: 4, Title: "Zweites Kapitel", TitleSource: UnitTitleHeading, ManifestID: "chap-03"},
	}
}

const chapterDigest = "0123456789abcdef0123456789abcdef"

const chapterSecondDigest = "fedcba9876543210fedcba9876543210"

func deviceReportFor(progress, digest string) ChapterReport {
	return ChapterReport{Source: PositionSourceProgressSync, Digest: digest, Progress: progress}
}

func deviceReport(progress string) ChapterReport {
	return ChapterReport{Source: PositionSourceProgressSync, Digest: chapterDigest, Progress: progress}
}

func TestAnchorChapter(t *testing.T) {
	text := &ChapterText{Analysed: true, DocumentDigests: []string{chapterDigest}, Units: chapterUnits()}
	cases := []struct {
		name     string
		report   ChapterReport
		analysis *ChapterText
		want     ChapterAnchor
		refusal  ChapterRefusalError
	}{
		{"the first fragment", deviceReport("/body/DocFragment[1]/body/p[1]"), text, ChapterAnchor{UnitID: "u0", Title: "Vorwort", Ordinal: 1, UnitCount: 3}, ""},
		{"the last fragment", deviceReport("/body/DocFragment[5]/body/p[1]"), text, ChapterAnchor{UnitID: "u4", Title: "Zweites Kapitel", Ordinal: 3, UnitCount: 3}, ""},
		{"a manifest-ID title", deviceReport("/body/DocFragment[3]"), text, ChapterAnchor{UnitID: "u2", Title: "chap-02", FromManifestID: true, Ordinal: 2, UnitCount: 3}, ""},
		{"a manifest title that is not the id", deviceReport("/body/DocFragment[3]"), &ChapterText{Analysed: true, DocumentDigests: []string{chapterDigest}, Units: []ExtractedUnit{{ID: "u2", Order: 0, SpineIndex: 2, Title: "Anabasis", TitleSource: UnitTitleManifestID, ManifestID: "xen-anab-b1"}}}, ChapterAnchor{UnitID: "u2", Title: "Anabasis", Ordinal: 1, UnitCount: 1}, ""},
		{"a navigation or non-linear spine item has no unit", deviceReport("/body/DocFragment[2]"), text, ChapterAnchor{}, ErrChapterOutsideText},
		{"an empty spine item has no unit", deviceReport("/body/DocFragment[4]"), text, ChapterAnchor{}, ErrChapterOutsideText},
		{"a fragment past the spine", deviceReport("/body/DocFragment[9]"), text, ChapterAnchor{}, ErrChapterOutsideText},
		{"a statistics-shaped report with no location", ChapterReport{Source: PositionSource("statistics"), Digest: chapterDigest}, text, ChapterAnchor{}, ErrChapterNoDeviceLocation},
		{"a device report with no location", deviceReport(""), text, ChapterAnchor{}, ErrChapterNoDeviceLocation},
		{"a page-number progress", deviceReport("120"), text, ChapterAnchor{}, ErrChapterNotAnXPointer},
		{"a malformed xpointer", deviceReport("/body/DocFragment[x]"), text, ChapterAnchor{}, ErrChapterNotAnXPointer},
		{"a Book with no text", deviceReport("/body/DocFragment[1]"), nil, ChapterAnchor{}, ErrChapterNoText},
		{"text with no analysis in effect", deviceReport("/body/DocFragment[1]"), &ChapterText{DocumentDigests: []string{chapterDigest}}, ChapterAnchor{}, ErrChapterNoAnalysis},
		{"the second digest the revision accepts", deviceReportFor("/body/DocFragment[1]", chapterSecondDigest), &ChapterText{Analysed: true, DocumentDigests: []string{chapterDigest, chapterSecondDigest}, Units: chapterUnits()}, ChapterAnchor{UnitID: "u0", Title: "Vorwort", Ordinal: 1, UnitCount: 3}, ""},
		{"a different digest", deviceReport("/body/DocFragment[1]"), &ChapterText{Analysed: true, DocumentDigests: []string{"ffff"}, Units: chapterUnits()}, ChapterAnchor{}, ErrChapterDifferentFile},
		{"an analysis revision with no digest", deviceReport("/body/DocFragment[1]"), &ChapterText{Analysed: true, Units: chapterUnits()}, ChapterAnchor{}, ErrChapterDifferentFile},
		{"an analysis with no units", deviceReport("/body/DocFragment[1]"), &ChapterText{Analysed: true, DocumentDigests: []string{chapterDigest}}, ChapterAnchor{}, ErrChapterOutsideText},
		// Selection is a Study concern the anchor never sees, so units carry none;
		// the store contract proves an unselected unit reaches the anchor.
		{"front matter anchors", deviceReport("/body/DocFragment[1]"), &ChapterText{Analysed: true, DocumentDigests: []string{chapterDigest}, Units: []ExtractedUnit{{ID: "cover", SpineIndex: 0, Title: "Titelblatt", TitleSource: UnitTitleHeading}, {ID: "u1", Order: 1, SpineIndex: 1, Title: "Kapitel", TitleSource: UnitTitleHeading}}}, ChapterAnchor{UnitID: "cover", Title: "Titelblatt", Ordinal: 1, UnitCount: 2}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := AnchorChapter(tc.report, tc.analysis)
			if tc.refusal != "" {
				require.Equal(t, tc.refusal, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestChapterAnchorLabel(t *testing.T) {
	cases := []struct {
		name   string
		anchor ChapterAnchor
		want   string
	}{
		{"a heading is the title", ChapterAnchor{Title: "Zweites Kapitel", Ordinal: 3, UnitCount: 3}, "Zweites Kapitel"},
		{"a manifest ID reads as a section", ChapterAnchor{Title: "chap-02", FromManifestID: true, Ordinal: 2, UnitCount: 3}, "Section 2"},
		{"no title reads as a section", ChapterAnchor{Ordinal: 1, UnitCount: 4}, "Section 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.anchor.Label())
		})
	}
}

func TestSetPositionChapter(t *testing.T) {
	t.Run("an anchor is kept and clears the reason", func(t *testing.T) {
		position := ReadingPosition{ChapterRefusal: ErrChapterNoText}
		require.NoError(t, SetPositionChapter(&position, ChapterAnchor{UnitID: "u0"}, nil))
		require.NotNil(t, position.Chapter)
		require.Equal(t, "u0", position.Chapter.UnitID)
		require.Empty(t, position.ChapterRefusal)
	})
	t.Run("a refusal is kept as the reason", func(t *testing.T) {
		position := ReadingPosition{}
		require.NoError(t, SetPositionChapter(&position, ChapterAnchor{}, ErrChapterOutsideText))
		require.Nil(t, position.Chapter)
		require.Equal(t, ErrChapterOutsideText, position.ChapterRefusal)
	})
	t.Run("any other error is returned", func(t *testing.T) {
		position := ReadingPosition{}
		require.Error(t, SetPositionChapter(&position, ChapterAnchor{}, errors.New("boom")))
		require.Nil(t, position.Chapter)
		require.Empty(t, position.ChapterRefusal)
	})
}
