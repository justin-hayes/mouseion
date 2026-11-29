package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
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

// pushedPosition pushes the progress for the digest and returns the Book's
// detail Reading position.
func pushedPosition(t *testing.T, h Harness, bookID, progress string) *domain.ReadingPosition {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	pushDocument(t, h, owner, device, progress, 0.43, positionEpoch.Add(time.Minute))
	position := requireDetail(t, h, owner, bookID).ReadingPosition
	require.NotNil(t, position, "the push is the Book's Reading position")
	return position
}

// readingChapterScenarios pin the chapter of a Device position: derived on the
// Book detail read from the analysed text, never stored.
func readingChapterScenarios() []Scenario {
	return []Scenario{{
		Name: "a Device position anchors to the chapter of the analysed text",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedPosition(t, h, bookID, "/body/DocFragment[5]/body/p[2]/text().0")
			require.NotNil(t, position.Chapter)
			assert.Equal(t, "Zweites Kapitel", position.Chapter.Label())
			assert.Equal(t, 3, position.Chapter.Ordinal)
			assert.Equal(t, 3, position.Chapter.UnitCount)
			assert.Empty(t, position.ChapterRefusal)
		},
	}, {
		Name: "a front matter unit left out of Study still anchors",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedPosition(t, h, bookID, "/body/DocFragment[1]")
			require.NotNil(t, position.Chapter)
			assert.Equal(t, "Vorwort", position.Chapter.Label())
			assert.Equal(t, 1, position.Chapter.Ordinal)
		},
	}, {
		Name: "a Book with text but no analysis has no chapter and says no analysis",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Unanalysed: true, Text: chapterText(kosyncDigest)})
			position := pushedPosition(t, h, bookID, "/body/DocFragment[1]")
			assert.Nil(t, position.Chapter)
			assert.Equal(t, domain.ErrChapterNoAnalysis, position.ChapterRefusal)
		},
	}, {
		Name: "a chapter with no heading is a section of the text",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedPosition(t, h, bookID, "/body/DocFragment[3]")
			require.NotNil(t, position.Chapter)
			assert.Equal(t, "section 2 of 3", position.Chapter.Label())
		},
	}, {
		Name: "a position outside the extracted text has no chapter",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			position := pushedPosition(t, h, bookID, "/body/DocFragment[2]")
			assert.Nil(t, position.Chapter)
			assert.Equal(t, domain.ErrChapterOutsideText, position.ChapterRefusal)
		},
	}, {
		Name: "a Book with no analysed digest shows a position without a chapter",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			h.Seeds().SeedBookDocumentDigest(t, h.Seeds().Owner(), bookID, kosyncDigest)
			position := pushedPosition(t, h, bookID, "/body/DocFragment[1]")
			assert.Nil(t, position.Chapter)
			assert.Equal(t, domain.ErrChapterDifferentFile, position.ChapterRefusal)
		},
	}, {
		Name: "a digest the analysis was not built from has no chapter",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Text: chapterText(otherDigest)})
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			position := pushedPosition(t, h, bookID, "/body/DocFragment[1]")
			assert.InDelta(t, 0.43, position.Fraction, 1e-9)
			assert.Nil(t, position.Chapter)
			assert.Equal(t, domain.ErrChapterDifferentFile, position.ChapterRefusal)
		},
	}, {
		Name: "a newer manual entry has no chapter",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Text: chapterText(kosyncDigest)})
			require.NotNil(t, pushedPosition(t, h, bookID, "/body/DocFragment[1]").Chapter)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(time.Hour)))
			position := requireDetail(t, h, owner, bookID).ReadingPosition
			require.NotNil(t, position)
			assert.Equal(t, domain.PositionSourceManual, position.Source)
			assert.Nil(t, position.Chapter)
		},
	}}
}
