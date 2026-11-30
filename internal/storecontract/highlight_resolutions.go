package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The seeded units read "Text of item-N", one analysed sentence each.

// highlightIn is a Highlight of the text in the Nth (1-based) spine item.
func highlightIn(key string, fragment int, text string) domain.Highlight {
	h := highlightAt(key, fragment, positionEpoch)
	h.Text = text
	return h
}

// textBook is a linked, analysed Book of two units with the digest's Highlights
// waiting, and the owner and Device that sent them.
func textBookWithHighlights(t *testing.T, h Harness, highlights ...domain.Highlight) (owner, device, bookID string) {
	t.Helper()
	owner = h.Seeds().Owner()
	device = h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	bookID = seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}})
	pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch) // the Book carries the digest, so the push links it
	recordHighlights(t, h, owner, device, highlights...)
	return owner, device, bookID
}

// highlightResolutions is each of the Book's Highlights' resolution by key.
func highlightResolutions(t *testing.T, h Harness, owner, bookID string) map[string]domain.HighlightResolution {
	t.Helper()
	page, err := h.Highlights().BookHighlights(owner, bookID, 0, 50)
	require.NoError(t, err)
	resolutions := map[string]domain.HighlightResolution{}
	for _, hl := range page.Highlights {
		resolutions[hl.Key] = hl.Resolution
	}
	return resolutions
}

// highlightResolutionScenarios pin resolving a Highlight to the sentences it
// covers.
func highlightResolutionScenarios() []Scenario {
	unresolved := func(reason domain.HighlightUnresolvedReason) domain.HighlightResolution {
		return domain.HighlightResolution{Tried: true, Reason: reason}
	}
	return []Scenario{{
		Name: "a Highlight is not tried until it is resolved, and a Book with no text says so",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{MetadataOnly: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device, highlightAt("k", 1, positionEpoch))
			assert.Equal(t, domain.HighlightResolution{}, highlightResolutions(t, h, owner, bookID)["k"], "not tried yet")

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID), "trying again changes nothing")

			assert.Equal(t, unresolved(domain.HighlightNoText), highlightResolutions(t, h, owner, bookID)["k"])
		},
	}, {
		Name: "a Highlight of a Book with text and no analysis is unresolved for want of analysis",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Unanalysed: true})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device, highlightAt("k", 1, positionEpoch))

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))

			assert.Equal(t, unresolved(domain.HighlightNoAnalysis), highlightResolutions(t, h, owner, bookID)["k"])
		},
	}, {
		Name: "a Highlight found once resolves to its unit, span and sentence, and resolved ones list before unresolved ones",
		Run: func(t *testing.T, h Harness) {
			late := highlightIn("late", 2, "item-1")
			late.CreatedAt = positionEpoch.Add(-time.Hour) // earlier than the others, yet listed after the resolved ones
			missing := highlightIn("missing", 1, "fehlt")
			missing.CreatedAt = positionEpoch.Add(-2 * time.Hour)
			owner, _, bookID := textBookWithHighlights(t, h, late, highlightIn("early", 1, "of item"), missing)

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))

			resolutions := highlightResolutions(t, h, owner, bookID)
			assert.True(t, resolutions["late"].Resolved)
			assert.Equal(t, domain.EPUBUnitID(1, "item-1"), resolutions["late"].Unit)
			assert.Equal(t, domain.LookupSpan{Start: 8, End: 14}, resolutions["late"].Span)
			assert.Len(t, resolutions["late"].Sentences, 1, "the unit is one sentence")
			assert.Equal(t, domain.LookupSpan{Start: 5, End: 12}, resolutions["early"].Span)
			assert.Equal(t, unresolved(domain.HighlightNotFound), resolutions["missing"])
			page, err := h.Highlights().BookHighlights(owner, bookID, 0, 10)
			require.NoError(t, err)
			assert.Equal(t, []string{"early", "late", "missing"}, highlightKeys(page))
		},
	}, {
		Name: "each reason a Highlight cannot be found is recorded",
		Run: func(t *testing.T, h Harness) {
			crossing := highlightIn("crossing", 1, "item")
			crossing.Pos1 = "/body/DocFragment[2]/body/p[1]/text().5"
			malformed := highlightIn("malformed", 1, "item")
			malformed.Pos0 = "/body/p[1]/text().0"
			edited := highlightIn("edited", 1, "item")
			edited.TextEdited = true
			owner, _, bookID := textBookWithHighlights(t, h, crossing, malformed, edited,
				highlightIn("outside", 9, "item"), highlightIn("repeated", 1, "t"), highlightIn("absent", 1, "Haus"))

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))

			assert.Equal(t, map[string]domain.HighlightResolution{
				"crossing":  unresolved(domain.HighlightCrossesChapters),
				"malformed": unresolved(domain.HighlightNotFound),
				"edited":    unresolved(domain.HighlightTextEdited),
				"outside":   unresolved(domain.HighlightOutsideAnalysedText),
				"repeated":  unresolved(domain.HighlightAmbiguous),
				"absent":    unresolved(domain.HighlightNotFound),
			}, highlightResolutions(t, h, owner, bookID))
		},
	}, {
		Name: "a Highlight in a unit Study leaves out is outside the analysed text",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0, Unselected: true}, {SpineIndex: 1}}}})
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordHighlights(t, h, owner, device, highlightIn("front", 1, "item-0"))

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))

			assert.Equal(t, unresolved(domain.HighlightOutsideAnalysedText), highlightResolutions(t, h, owner, bookID)["front"])
		},
	}, {
		Name: "the sentences a resolved Highlight covers are queryable, for its owner only",
		Run: func(t *testing.T, h Harness) {
			owner, _, bookID := textBookWithHighlights(t, h, highlightIn("k", 2, "item-1"))
			other := h.Seeds().OtherOwner()
			unit := domain.EPUBUnitID(1, "item-1")
			highlighted := func(owner, unit string, ordinal int64) bool {
				got, err := h.Highlights().IsSentenceHighlighted(owner, bookID, unit, ordinal)
				require.NoError(t, err)
				return got
			}
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))

			covered := highlightResolutions(t, h, owner, bookID)["k"].Sentences
			require.Len(t, covered, 1)
			assert.True(t, highlighted(owner, unit, covered[0]))
			assert.False(t, highlighted(owner, unit, covered[0]+100), "another sentence")
			assert.False(t, highlighted(owner, domain.EPUBUnitID(0, "item-0"), covered[0]), "another unit")
			assert.False(t, highlighted(other, unit, covered[0]), "another learner's question")
		},
	}, {
		Name: "an edited Highlight is resolved again, and a resolution made against one analysis is stale after the next",
		Run: func(t *testing.T, h Harness) {
			original := highlightIn("k", 1, "item-0")
			owner, device, bookID := textBookWithHighlights(t, h, original)
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))
			require.True(t, highlightResolutions(t, h, owner, bookID)["k"].Resolved)

			edited := original
			edited.Text, edited.UpdatedAt = "Text of", positionEpoch.Add(time.Hour)
			recordHighlights(t, h, owner, device, edited)
			assert.Equal(t, domain.HighlightResolution{}, highlightResolutions(t, h, owner, bookID)["k"], "the edit cleared the resolution")
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))
			assert.Equal(t, domain.LookupSpan{Start: 0, End: 7}, highlightResolutions(t, h, owner, bookID)["k"].Span)

			h.Seeds().SeedBookAnalysis(t, owner, bookID) // analysis B replaces analysis A
			assert.Equal(t, domain.HighlightResolution{}, highlightResolutions(t, h, owner, bookID)["k"], "a resolution against analysis A is not shown")
			stale, err := h.Highlights().IsSentenceHighlighted(owner, bookID, domain.EPUBUnitID(0, "item-0"), 0)
			require.NoError(t, err)
			assert.False(t, stale, "it covers nothing in analysis B")
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, bookID))
			assert.True(t, highlightResolutions(t, h, owner, bookID)["k"].Resolved, "it resolves again against analysis B")
		},
	}, {
		Name: "unlinking clears the Highlights' resolutions and the sentences they cover, and relinking to another Book resolves them against it",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			text := func() BookSeed {
				return BookSeed{Text: &BookTextSeed{Units: []UnitSeed{{SpineIndex: 0}, {SpineIndex: 1}}}}
			}
			first, second := seedBook(t, h, text()), seedBook(t, h, text())
			confirmDocumentLink(t, h, owner, device, first, kosyncDigest, 0.5, positionEpoch)
			recordHighlights(t, h, owner, device, highlightIn("k", 2, "item-1"))
			unit := domain.EPUBUnitID(1, "item-1")
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, first))
			resolved := highlightResolutions(t, h, owner, first)["k"]
			require.True(t, resolved.Resolved)
			covered, err := h.Highlights().IsSentenceHighlighted(owner, first, unit, resolved.Sentences[0])
			require.NoError(t, err)
			require.True(t, covered)

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, first, kosyncDigest))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, first))
			assert.False(t, highlightResolutions(t, h, owner, first)["k"].Resolved, "the resolution did not survive the unlink")
			covered, err = h.Highlights().IsSentenceHighlighted(owner, first, unit, resolved.Sentences[0])
			require.NoError(t, err)
			assert.False(t, covered, "nor did the sentences it covered")

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, first, kosyncDigest))
			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, second))
			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, second))
			assert.True(t, highlightResolutions(t, h, owner, second)["k"].Resolved)
		},
	}, {
		Name: "a Book's Highlights are resolved on their own and another learner's are untouched",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			ownerBook := seedBook(t, h, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}}}})
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{Text: &BookTextSeed{DocumentDigest: kosyncDigest, Units: []UnitSeed{{SpineIndex: 0}}}})
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			pushDigest(t, h, other, otherDevice, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
			recordHighlights(t, h, owner, device, highlightIn("k", 1, "item-0"))
			recordHighlights(t, h, other, otherDevice, highlightIn("k", 1, "item-0"))

			require.NoError(t, h.Highlights().ResolveBookHighlights(owner, ownerBook))

			assert.True(t, highlightResolutions(t, h, owner, ownerBook)["k"].Resolved)
			assert.Equal(t, domain.HighlightResolution{}, highlightResolutions(t, h, other, otherBook)["k"], "the other learner's Highlight was not tried")
		},
	}}
}
