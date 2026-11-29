package storecontract

import (
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var positionEpoch = time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)

// requirePosition asserts the Book's Reading position has the fraction.
func requirePosition(t *testing.T, h Harness, bookID string, fraction float64) *domain.ReadingPosition {
	t.Helper()
	detail := requireDetail(t, h, h.Seeds().Owner(), bookID)
	require.NotNil(t, detail.ReadingPosition, "the Book has a Reading position")
	assert.InDelta(t, fraction, detail.ReadingPosition.Fraction, 1e-9)
	assert.Equal(t, domain.PositionSourceManual, detail.ReadingPosition.Source)
	return detail.ReadingPosition
}

// requireDevicePosition asserts the Book's Reading position is a report a
// Device pushed, with the fraction, the Device's name (kosyncDeviceName) and
// the push time.
func requireDevicePosition(t *testing.T, h Harness, bookID string, fraction float64, at time.Time) {
	t.Helper()
	detail := requireDetail(t, h, h.Seeds().Owner(), bookID)
	require.NotNil(t, detail.ReadingPosition, "the Book has a Reading position")
	assert.InDelta(t, fraction, detail.ReadingPosition.Fraction, 1e-9)
	assert.Equal(t, domain.PositionSourceProgressSync, detail.ReadingPosition.Source)
	assert.Equal(t, kosyncDeviceName, detail.ReadingPosition.DeviceName)
	assert.Nil(t, detail.ReadingPosition.Place)
	assert.True(t, detail.ReadingPosition.RecordedAt.Equal(at), "recorded at %v, want %v", detail.ReadingPosition.RecordedAt, at)
}

// fractionEntry is a percentage entry: a fraction with no page.
func fractionEntry(fraction float64) domain.PositionEntry {
	return domain.PositionEntry{Fraction: fraction}
}

// pageEntry is a page entry, with the fraction the domain computes for it.
func pageEntry(t *testing.T, page, count int) domain.PositionEntry {
	t.Helper()
	entry, err := domain.PositionFromEntry(strconv.Itoa(page), strconv.Itoa(count), "")
	require.NoError(t, err)
	return entry
}

// readingPositionScenarios pin the Reading position: the latest Position report
// by recorded time, insertion order breaking ties, and a signal only.
func readingPositionScenarios() []Scenario {
	return []Scenario{{
		Name: "a Book has no Reading position until one is recorded",
		Run: func(t *testing.T, h Harness) {
			bookID := seedBook(t, h, BookSeed{})
			assert.Nil(t, requireDetail(t, h, h.Seeds().Owner(), bookID).ReadingPosition)
		},
	}, {
		Name: "the latest Position report is the Reading position, even when lower",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch))
			position := requirePosition(t, h, bookID, 0.5)
			assert.True(t, position.RecordedAt.Equal(positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.25), positionEpoch.Add(time.Hour)))
			requirePosition(t, h, bookID, 0.25)
			// A report recorded at an earlier time never overtakes a later one.
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.9), positionEpoch.Add(-time.Hour)))
			requirePosition(t, h, bookID, 0.25)
		},
	}, {
		Name: "reports recorded at the same time go to insertion order",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.1), positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.7), positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.3), positionEpoch))
			requirePosition(t, h, bookID, 0.3)
		},
	}, {
		Name: "a Book outside Reading or another owner's refuses a position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.ErrorIs(t, h.Positions().RecordManualPosition(h.Seeds().OtherOwner(), bookID, fractionEntry(0.5), positionEpoch), domain.ErrNotFound)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			require.ErrorIs(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch), domain.ErrNotFound)
		},
	}, {
		Name: "recording a position changes no disposition and starts no reading",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{Vocabulary: defaultVocabulary})
			before := requireDetail(t, h, owner, bookID)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(1), positionEpoch))
			after := requireDetail(t, h, owner, bookID)
			assert.Equal(t, before.Disposition, after.Disposition)
			assert.Equal(t, before.DispositionRevision, after.DispositionRevision)
			assert.False(t, after.IsCurrentReading)
			assert.Zero(t, after.CompletionCount, "100% does not finish the Book")
			started, err := h.Store().GetCurrentReading(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, started.BookID, "no Current reading was started")

			current, _ := startReading(t, h, defaultVocabulary)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.4), positionEpoch))
			requireCurrent(t, h, current)
		},
	}, {
		Name: "Read next, End, Finish and Read again leave reports unchanged",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, _ := startReading(t, h, defaultVocabulary)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.6), positionEpoch))
			requirePosition(t, h, bookID, 0.6) // Read next came first

			require.NoError(t, h.Store().EndCurrentReading(owner, Language))
			requirePosition(t, h, bookID, 0.6)

			_, err := h.Store().StartCurrentReading(owner, Language, bookID)
			require.NoError(t, err)
			_, err = h.Store().FinishCurrentReading(owner, Language)
			require.NoError(t, err)
			requirePosition(t, h, bookID, 0.6)

			detail := requireDetail(t, h, owner, bookID)
			applied, err := h.BookState().TransitionBookDisposition(owner, bookID, detail.DispositionRevision, domain.BookDispositionToRead)
			require.NoError(t, err)
			require.True(t, applied)
			requirePosition(t, h, bookID, 0.6)
		},
	}, {
		Name: "Remove keeps positions and Add brings them back",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			book := requireDetail(t, h, owner, bookID).Book
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.45), positionEpoch))
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			connectionID := h.Seeds().SeedCatalogueConnection(t, owner, "Position catalog")
			h.Seeds().SeedCatalogueEntries(t, owner, connectionID, []CatalogueEntrySeed{{
				Entry:  domain.CatalogueIndexEntry{EntryIdentifier: "position-book", Title: book.Title, Author: book.Author, LanguageTag: Language, EPUBHref: "https://catalog.example/position.epub"},
				BookID: bookID,
			}})
			_, err := h.Catalogue().AddCatalogueEntry(owner, connectionID, "position-book")
			require.NoError(t, err)
			requirePosition(t, h, bookID, 0.45)
		},
	}, {
		Name: "withdrawing the latest manual report restores the previous position",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.3}, positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.6}, positionEpoch.Add(time.Hour)))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.9}, positionEpoch.Add(-time.Hour)))

			// The latest by recorded time goes, not the last inserted.
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			requirePosition(t, h, bookID, 0.3)
			// Only the latest is ever withdrawn: 0.3 goes before the older 0.9.
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			requirePosition(t, h, bookID, 0.9)
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition, "no report left is No position yet")
		},
	}, {
		Name: "withdrawing among reports at the same time removes the latest insertion",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.1}, positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.7}, positionEpoch))
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			requirePosition(t, h, bookID, 0.1)
		},
	}, {
		Name: "withdrawing with no report is refused and changes nothing",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.ErrorIs(t, h.Positions().WithdrawManualPosition(owner, bookID), domain.ErrNothingToUndo)
			assert.Nil(t, requireDetail(t, h, owner, bookID).ReadingPosition)
		},
	}, {
		Name: "withdrawing touches only the owner's Book and only a Book in Reading",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.5}, positionEpoch))
			require.ErrorIs(t, h.Positions().WithdrawManualPosition(h.Seeds().OtherOwner(), bookID), domain.ErrNotFound)
			requirePosition(t, h, bookID, 0.5)
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, bookID))
			require.ErrorIs(t, h.Positions().WithdrawManualPosition(owner, bookID), domain.ErrNotFound)
		},
	}, {
		Name: "withdrawing a position changes no disposition and no Current reading",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID, _ := startReading(t, h, defaultVocabulary)
			before := requireDetail(t, h, owner, bookID)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, domain.PositionEntry{Fraction: 0.5}, positionEpoch))
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			after := requireDetail(t, h, owner, bookID)
			assert.Equal(t, before.Disposition, after.Disposition)
			assert.Equal(t, before.DispositionRevision, after.DispositionRevision)
			assert.True(t, after.IsCurrentReading)
		},
	}, {
		Name: "any Book in Reading takes a position whatever its state, analysis or language",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bare := seedBook(t, h, BookSeed{MetadataOnly: true, LanguageUnknown: true})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bare, fractionEntry(0.2), positionEpoch))
			requirePosition(t, h, bare, 0.2)

			read := seedBook(t, h, BookSeed{Vocabulary: defaultVocabulary})
			_, err := h.BookState().ImportPreviouslyRead(owner, read)
			require.NoError(t, err)
			require.NoError(t, h.Positions().RecordManualPosition(owner, read, fractionEntry(0.8), positionEpoch))
			requirePosition(t, h, read, 0.8)
		},
	}, {
		Name: "a page entry keeps its page and the page count for the next entry",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			assert.Zero(t, requireDetail(t, h, owner, bookID).RememberedPageCount, "nothing is remembered before a page entry")

			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, pageEntry(t, 120, 340), positionEpoch))
			position := requirePosition(t, h, bookID, 0.352941) // 120/340 truncated to millionths
			assert.Equal(t, &domain.PagePlace{Page: 120, Count: 340}, position.Place)
			assert.Equal(t, 340, requireDetail(t, h, owner, bookID).RememberedPageCount)
		},
	}, {
		Name: "the remembered page count is the latest manual report that has one, not the latest report",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, pageEntry(t, 10, 300), positionEpoch))
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, pageEntry(t, 20, 320), positionEpoch.Add(time.Hour)))
			assert.Equal(t, 320, requireDetail(t, h, owner, bookID).RememberedPageCount, "a changed count replaces the old one")

			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.5), positionEpoch.Add(2*time.Hour)))
			detail := requireDetail(t, h, owner, bookID)
			assert.Equal(t, 320, detail.RememberedPageCount, "a later percentage report does not forget it")
			assert.InDelta(t, 0.5, detail.ReadingPosition.Fraction, 1e-9)
			assert.Nil(t, detail.ReadingPosition.Place, "a percentage entry has no page form")

			// A report recorded earlier than the latest page report never overtakes it.
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, pageEntry(t, 1, 99), positionEpoch.Add(-time.Hour)))
			assert.Equal(t, 320, requireDetail(t, h, owner, bookID).RememberedPageCount)
		},
	}, {
		Name: "a remembered page count belongs to its Book and owner",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			first := seedBook(t, h, BookSeed{})
			second := seedBook(t, h, BookSeed{})
			require.NoError(t, h.Positions().RecordManualPosition(owner, first, pageEntry(t, 5, 50), positionEpoch))
			assert.Zero(t, requireDetail(t, h, owner, second).RememberedPageCount)
		},
	}}
}
