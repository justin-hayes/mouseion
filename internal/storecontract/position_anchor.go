package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// probeFixture is the KOReader probe EPUB, relative to the packages that run the
// contract (internal/persistence and internal/fixtures).
const probeFixture = "../epub/testfixtures/koreader-probe"

// probeStop is the xpointer the device saved when the capture stopped: in the
// second DocFragment, the paragraph marked [P7], on the "t" of "Töchter".
const probeStop = "/body/DocFragment[2]/body/p[3]/text()[1].15"

// seedProbeBook is a Book whose text is the probe EPUB, which carries the
// kosyncDigest. Its units are one sentence each, as the contract analysis
// models them, so the sentence at a position is its whole unit.
func seedProbeBook(t *testing.T, h Harness) string {
	t.Helper()
	return seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, EPUB: testutil.ZipDirectory(t, probeFixture)}})
}

// anchoredPosition pushes the progress, anchors the Book's reports and returns
// its Reading position as Book detail reads it.
func anchoredPosition(t *testing.T, h Harness, bookID, progress string) *domain.ReadingPosition {
	t.Helper()
	owner := h.Seeds().Owner()
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	pushDocument(t, h, owner, device, progress, 0.43, positionEpoch.Add(time.Minute))
	require.NoError(t, h.Positions().ResolvePositionAnchors(owner, bookID))
	return requireChapterPosition(t, h, bookID)
}

func requireAnchorCount(t *testing.T, h Harness, bookID string, want int) {
	t.Helper()
	count, err := h.Positions().PositionAnchorCount(h.Seeds().Owner(), bookID)
	require.NoError(t, err)
	require.Equal(t, want, count)
}

// positionAnchorScenarios pin where a Device position is anchored in the
// analysed text: the sentence at an exact xpointer, only the chapter for any
// other, and an anchor that lives and dies with its report.
func positionAnchorScenarios() []Scenario {
	return []Scenario{{
		Name: "a Device position with no anchor yet shows its chapter and no sentence",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			position := pushedDetail(t, h, bookID, probeStop)
			require.NotNil(t, position.Chapter)
			assert.Nil(t, position.Sentence)
			requireAnchorCount(t, h, bookID, 0)
		},
	}, {
		Name: "an exact xpointer anchors to the sentence it falls in",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			position := anchoredPosition(t, h, bookID, probeStop)
			require.NotNil(t, position.Chapter)
			require.NotNil(t, position.Sentence)
			t.Run("the sentence is the one the xpointer's text is in", func(t *testing.T) {
				assert.Contains(t, position.Sentence.Text, "[P7] Meine Töchter sollen dich war")
			})
			t.Run("it is the second sentence, as its unit is the second", func(t *testing.T) {
				assert.EqualValues(t, 1, position.Sentence.Ordinal)
			})
			t.Run("it was placed exactly", func(t *testing.T) {
				assert.Equal(t, domain.PositionPrecisionExact, position.Sentence.Precision)
			})
			requireAnchorCount(t, h, bookID, 1)
		},
	}, {
		Name: "an xpointer that names only an element anchors to the sentence at the start of its text",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			position := anchoredPosition(t, h, bookID, "/body/DocFragment[2]/body/p[3]")
			require.NotNil(t, position.Chapter)
			require.NotNil(t, position.Sentence)
			assert.Contains(t, position.Sentence.Text, "[P7] Meine Töchter sollen dich war")
			assert.Equal(t, domain.PositionPrecisionElement, position.Sentence.Precision)
			requireAnchorCount(t, h, bookID, 1)
		},
	}, {
		Name: "an xpointer with no element in the file keeps the chapter and no sentence",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			position := anchoredPosition(t, h, bookID, "/body/DocFragment[2]/svg/text().0")
			require.NotNil(t, position.Chapter)
			assert.Nil(t, position.Sentence)
			requireAnchorCount(t, h, bookID, 1)
		},
	}, {
		Name: "an xpointer that matches nothing below the body keeps the chapter and no sentence",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			for _, progress := range []string{"/body/DocFragment[2]/body", "/body/DocFragment[2]/body/p[99]/text().0"} {
				t.Run(progress, func(t *testing.T) {
					position := anchoredPosition(t, h, bookID, progress)
					require.NotNil(t, position.Chapter)
					assert.Nil(t, position.Sentence)
				})
			}
		},
	}, {
		Name: "a position in a spine item with no unit has no anchor at all",
		Run: func(t *testing.T, h Harness) {
			bookID := seedProbeBook(t, h)
			position := anchoredPosition(t, h, bookID, "/body/DocFragment[3]/body/p[1]/text().0") // the non-linear item
			assert.Nil(t, position.Chapter)
			assert.Nil(t, position.Sentence)
			requireAnchorCount(t, h, bookID, 0)
		},
	}, {
		Name: "anchoring again changes nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			first := anchoredPosition(t, h, bookID, probeStop)
			require.NoError(t, h.Positions().ResolvePositionAnchors(owner, bookID))
			second := requireChapterPosition(t, h, bookID)
			assert.Equal(t, first.Sentence, second.Sentence)
			requireAnchorCount(t, h, bookID, 1)
		},
	}, {
		Name: "a thinned report takes its anchor with it and the replacement anchors afresh",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "/body/DocFragment[1]/body/p[2]/text().0", 0.1, positionEpoch.Add(time.Minute))
			require.NoError(t, h.Positions().ResolvePositionAnchors(owner, bookID))
			requireAnchorCount(t, h, bookID, 1)

			pushDocument(t, h, owner, device, probeStop, 0.4, positionEpoch.Add(2*time.Minute)) // within five minutes: replaces it

			requireAnchorCount(t, h, bookID, 0)
			require.NoError(t, h.Positions().ResolvePositionAnchors(owner, bookID))
			requireAnchorCount(t, h, bookID, 1)
			assert.Contains(t, requireChapterPosition(t, h, bookID).Sentence.Text, "[P7]")
		},
	}, {
		Name: "a manual entry later than the Device's shows no sentence",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			anchoredPosition(t, h, bookID, probeStop)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(time.Hour)))
			position := requireChapterPosition(t, h, bookID)
			assert.Nil(t, position.Sentence)
			assert.Nil(t, position.Chapter)
		},
	}, {
		Name: "the plain Book detail read carries no sentence",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			anchoredPosition(t, h, bookID, probeStop)
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition.Sentence)
		},
	}, {
		Name: "a sentence anchored to an earlier analysis is not shown once the Book is analysed again",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			require.NotNil(t, anchoredPosition(t, h, bookID, probeStop).Sentence)

			h.Seeds().SeedBookAnalysis(t, owner, bookID)

			stale := requireChapterPosition(t, h, bookID)
			assert.Nil(t, stale.Sentence)
			assert.NotNil(t, stale.Chapter, "only the chapter is shown until the anchor is resolved again")
		},
	}, {
		Name: "resolving again after the Book is analysed again quotes the sentence of the new analysis",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedProbeBook(t, h)
			first := anchoredPosition(t, h, bookID, probeStop)
			h.Seeds().SeedBookAnalysis(t, owner, bookID)

			require.NoError(t, h.Positions().ResolvePositionAnchors(owner, bookID))

			second := requireChapterPosition(t, h, bookID)
			require.NotNil(t, second.Sentence)
			assert.Equal(t, first.Sentence, second.Sentence)
			requireAnchorCount(t, h, bookID, 1)
		},
	}}
}
