package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// chapterText is a Book whose spine items 2 and 4 (indexes 1 and 3) have no
// unit, and whose middle unit has no heading.
func chapterText(digest string) *BookTextSeed {
	return &BookTextSeed{DocumentDigest: digest, Units: []UnitSeed{
		{SpineIndex: 0, Title: "Vorwort", Unselected: true},
		{SpineIndex: 2},
		{SpineIndex: 4, Title: "Zweites Kapitel"},
	}}
}

const otherDigest = "fedcba9876543210fedcba9876543210"

// pushedDetail pushes the progress for the digest and returns the Book's
// detail Reading position with its chapter.
func pushedDetail(t *testing.T, h Harness, bookID, progress string) *domain.ReadingPosition {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	pushDocument(t, h, owner, device, progress, 0.43, positionEpoch.Add(time.Minute))
	return requireChapterPosition(t, h, bookID)
}

// requireChapterPosition is the Book's Reading position as Book detail reads it.
func requireChapterPosition(t *testing.T, h Harness, bookID string) *domain.ReadingPosition {
	t.Helper()
	detail, err := h.Positions().GetBookDetailWithChapter(h.Seeds().Owner(), bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingPosition, "the Book has a Reading position")
	return detail.ReadingPosition
}

// seedAnalysedChapterBook is the Book whose analysed text carries kosyncDigest.
func seedAnalysedChapterBook(t *testing.T, h Harness) string {
	t.Helper()
	return seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
}

// refusalCase is a Device position that anchors to no chapter and the stable
// reason it says so.
type refusalCase struct {
	name     string
	seed     func(t *testing.T, h Harness) string
	progress string
	reason   domain.ChapterRefusalError
}

// readingChapterScenarios pin the chapter of a Device position: derived on the
// Book detail read from the analysed text, never stored.
func readingChapterScenarios() []Scenario {
	scenarios := []Scenario{{
		Name: "a Device position anchors to the chapter of the analysed text",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedDetail(t, h, bookID, "/body/DocFragment[5]/body/p[2]/text().0")
			require.NotNil(t, position.Chapter)
			t.Run("the chapter is the unit's heading", func(t *testing.T) {
				require.Equal(t, "Zweites Kapitel", position.Chapter.Label())
			})
			t.Run("the chapter's place is its order among the units", func(t *testing.T) {
				require.Equal(t, 3, position.Chapter.Ordinal)
				require.Equal(t, 3, position.Chapter.UnitCount)
			})
			t.Run("an anchor carries no reason", func(t *testing.T) {
				require.Empty(t, position.ChapterRefusal)
			})
		},
	}, {
		Name: "a front matter unit left out of Study still anchors",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedDetail(t, h, bookID, "/body/DocFragment[1]")
			require.NotNil(t, position.Chapter)
			t.Run("the chapter is the front matter heading", func(t *testing.T) {
				require.Equal(t, "Vorwort", position.Chapter.Label())
			})
			t.Run("the chapter is first in reading order", func(t *testing.T) {
				require.Equal(t, 1, position.Chapter.Ordinal)
			})
		},
	}, {
		Name: "a chapter with no heading is a section of the text",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedDetail(t, h, bookID, "/body/DocFragment[3]")
			require.NotNil(t, position.Chapter)
			require.Equal(t, "section 2 of 3", position.Chapter.Label())
		},
	}, {
		Name: "a digest the analysis was not built from still shows the Device's fraction",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(otherDigest)})
			h.Seeds().SeedBookDocumentDigest(t, h.Seeds().Owner(), bookID, kosyncDigest)
			position := pushedDetail(t, h, bookID, "/body/DocFragment[1]")
			require.InDelta(t, 0.43, position.Fraction, 1e-9)
		},
	}, {
		Name: "a manual entry has no chapter and says no device location",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			require.NotNil(t, pushedDetail(t, h, bookID, "/body/DocFragment[1]").Chapter)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(time.Hour)))
			position := requireChapterPosition(t, h, bookID)
			t.Run("the latest report is the manual one", func(t *testing.T) {
				require.Equal(t, domain.PositionSourceManual, position.Source)
			})
			t.Run("it has no chapter", func(t *testing.T) {
				require.Nil(t, position.Chapter)
			})
			t.Run("it says no device location", func(t *testing.T) {
				require.Equal(t, domain.ErrChapterNoDeviceLocation, position.ChapterRefusal)
			})
		},
	}, {
		Name: "the plain Book detail read, as Study and the lists use, carries no chapter",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			require.NotNil(t, pushedDetail(t, h, bookID, "/body/DocFragment[1]").Chapter)
			position := requireDetail(t, h, owner, bookID).ReadingPosition
			require.NotNil(t, position)
			t.Run("it has no chapter", func(t *testing.T) {
				require.Nil(t, position.Chapter)
			})
			t.Run("it has no reason either", func(t *testing.T) {
				require.Empty(t, position.ChapterRefusal)
			})
		},
	}}
	for _, tc := range refusalCases() {
		scenarios = append(scenarios, Scenario{Name: tc.name, Run: func(t *testing.T, h Harness) {
			bookID := tc.seed(t, h)
			var position *domain.ReadingPosition
			if tc.progress == "" {
				position = requireChapterPosition(t, h, bookID)
			} else {
				position = pushedDetail(t, h, bookID, tc.progress)
			}
			t.Run("it has no chapter", func(t *testing.T) {
				require.Nil(t, position.Chapter)
			})
			t.Run("it says the stable reason", func(t *testing.T) {
				require.Equal(t, tc.reason, position.ChapterRefusal)
			})
		}})
	}
	return scenarios
}

// refusalCases are the Device positions that anchor to no chapter.
func refusalCases() []refusalCase {
	return []refusalCase{{
		name: "a Book with text but no analysis says no analysis",
		seed: func(t *testing.T, h Harness) string {
			t.Helper()
			return seedBook(t, h, BookSeed{Unanalysed: true, Text: chapterText(kosyncDigest)})
		},
		progress: "/body/DocFragment[1]", reason: domain.ErrChapterNoAnalysis,
	}, {
		name:     "a spine item outside the extracted text says outside the text",
		seed:     seedAnalysedChapterBook,
		progress: "/body/DocFragment[2]", reason: domain.ErrChapterOutsideText,
	}, {
		name: "a Book that carries the digest with no analysed digest says a different file",
		seed: func(t *testing.T, h Harness) string {
			t.Helper()
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, h.Seeds().Owner(), bookID, kosyncDigest)
			return bookID
		},
		progress: "/body/DocFragment[1]", reason: domain.ErrChapterDifferentFile,
	}, {
		name: "a digest the analysis was not built from says a different file",
		seed: func(t *testing.T, h Harness) string {
			t.Helper()
			bookID := seedBook(t, h, BookSeed{Text: chapterText(otherDigest)})
			h.Seeds().SeedBookDocumentDigest(t, h.Seeds().Owner(), bookID, kosyncDigest)
			return bookID
		},
		progress: "/body/DocFragment[1]", reason: domain.ErrChapterDifferentFile,
	}, {
		name: "a Book with no text says no text",
		seed: func(t *testing.T, h Harness) string {
			t.Helper()
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "/body/DocFragment[1]", 0.43, positionEpoch.Add(time.Minute))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			return bookID
		},
		reason: domain.ErrChapterNoText,
	}, {
		name:     "a page-number progress says not an xpointer",
		seed:     seedAnalysedChapterBook,
		progress: "120", reason: domain.ErrChapterNotAnXPointer,
	}, {
		name:     "an xpointer cut short says not an xpointer",
		seed:     seedAnalysedChapterBook,
		progress: "/body/DocFragment[1]/p[", reason: domain.ErrChapterNotAnXPointer,
	}}
}
