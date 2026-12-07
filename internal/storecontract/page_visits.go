package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// PageVisitStore is the statistics surface under test: Page visits kept under a
// Document digest, idempotent on owner, digest, page and start, and summed for a
// Book through its linked digests.
type PageVisitStore interface {
	// RecordPageVisits stores the batch's Page visits under the owner's Document
	// digests on behalf of the Device and counts the new and duplicate ones.
	RecordPageVisits(owner, deviceID string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error)
	// BookReadingTime is the owner's Book's Reading time over its linked digests
	// and how many Page visits it sums.
	BookReadingTime(owner, bookID string) (domain.BookReadingTime, error)
	// BookReadingDays is the owner's Book's Reading days: limit days after
	// skipping offset, newest first, with the day count and the last day.
	BookReadingDays(owner, bookID string, offset, limit int) (domain.BookReadingDays, error)
	// LanguageReadingDays is the owner's Reading time in the language per
	// Reading day, oldest first, for the Page visits that started in
	// [since, until), over every Book of the language with a linked digest.
	LanguageReadingDays(owner, language string, since, until time.Time) ([]domain.ReadingDayTime, error)
}

func visitAt(page, seconds int, start time.Time) domain.PageVisit {
	return domain.PageVisit{Digest: kosyncDigest, Page: page, TotalPages: 100, Start: start, Duration: seconds}
}

func recordVisits(t *testing.T, h Harness, owner, device string, visits ...domain.PageVisit) domain.PageVisitReceipt {
	t.Helper()
	receipt, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: kosyncDigest, Title: "Faust", Authors: "Goethe", Language: "de", Pages: 100}},
		Visits:    visits,
	}, positionEpoch)
	require.NoError(t, err)
	return receipt
}

func readingTime(t *testing.T, h Harness, owner, bookID string) domain.BookReadingTime {
	t.Helper()
	got, err := h.PageVisits().BookReadingTime(owner, bookID)
	require.NoError(t, err)
	return got
}

func readingDays(t *testing.T, h Harness, owner, bookID string, offset, limit int) domain.BookReadingDays {
	t.Helper()
	got, err := h.PageVisits().BookReadingDays(owner, bookID, offset, limit)
	require.NoError(t, err)
	return got
}

// berlinTime is a wall-clock time in Europe/Berlin in 2026, the zone Reading days are
// counted in.
func berlinTime(t *testing.T, month time.Month, day, hour, minute int) time.Time {
	t.Helper()
	zone, err := time.LoadLocation(domain.StudyTimeZone)
	require.NoError(t, err)
	return time.Date(2026, month, day, hour, minute, 0, 0, zone)
}

// pageVisitScenarios pin the Page visit store: every visit kept, a resend
// idempotent, and a Book's Reading time that of its linked digests.
func pageVisitScenarios() []Scenario {
	return []Scenario{{
		Name: "a recorded batch sums into the Reading time of the linked Book",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)

			receipt := recordVisits(t, h, owner, device, visitAt(1, 30, positionEpoch), visitAt(2, 90, positionEpoch.Add(time.Minute)))

			assert.Equal(t, domain.PageVisitReceipt{Accepted: 2}, receipt)
			assert.Equal(t, domain.BookReadingTime{Total: 2 * time.Minute, Visits: 2}, readingTime(t, h, owner, bookID))
		},
	}, {
		Name: "resending a Page visit is a duplicate and the same page later is a second visit",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			visit := visitAt(1, 30, positionEpoch)
			require.Equal(t, domain.PageVisitReceipt{Accepted: 1}, recordVisits(t, h, owner, device, visit))

			assert.Equal(t, domain.PageVisitReceipt{Duplicates: 1}, recordVisits(t, h, owner, device, visit), "the same visit again")
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 1}, recordVisits(t, h, owner, device, visitAt(1, 30, positionEpoch.Add(time.Hour))), "the same page later")
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 1}, recordVisits(t, h, owner, device, visitAt(2, 30, positionEpoch)), "another page at the same time")
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 1, Duplicates: 1}, recordVisits(t, h, owner, device, visit, visitAt(3, 30, positionEpoch)), "a mixed batch")

			assert.Equal(t, 4, readingTime(t, h, owner, bookID).Visits)
			assert.Equal(t, 2*time.Minute, readingTime(t, h, owner, bookID).Total, "a duplicate adds no time")
		},
	}, {
		Name: "Reading time follows the Document link: kept before it, gone when it is removed",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordVisits(t, h, owner, device, visitAt(1, 60, positionEpoch))
			assert.Zero(t, readingTime(t, h, owner, bookID).Visits, "an unlinked digest's visits belong to no Book")

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			assert.Equal(t, time.Minute, readingTime(t, h, owner, bookID).Total)

			require.NoError(t, h.Unlinks().UnlinkDocument(owner, bookID, kosyncDigest))
			assert.Zero(t, readingTime(t, h, owner, bookID).Visits)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))
			assert.Equal(t, time.Minute, readingTime(t, h, owner, bookID).Total, "unlinking moved no data")
		},
	}, {
		Name: "a Book with two linked digests sums both",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			second := "fedcba9876543210fedcba9876543210"
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, owner, device, bookID, second, 0.5, positionEpoch)
			recordVisits(t, h, owner, device, visitAt(1, 60, positionEpoch))
			other := visitAt(1, 120, positionEpoch)
			other.Digest = second
			_, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
				Documents: []domain.PageVisitDocument{{Digest: second, Title: "Faust"}}, Visits: []domain.PageVisit{other},
			}, positionEpoch)
			require.NoError(t, err)

			assert.Equal(t, domain.BookReadingTime{Total: 3 * time.Minute, Visits: 2}, readingTime(t, h, owner, bookID))
		},
	}, {
		Name: "Page visits of a dismissed digest are dropped and counted as accepted",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "pushed", 0.5, positionEpoch)
			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)

			receipt := recordVisits(t, h, owner, device, visitAt(1, 30, positionEpoch), visitAt(2, 30, positionEpoch))

			// The contract cannot read a dismissed digest's visits (no Book can link
			// it); the Postgres integration test counts the stored rows.
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 2}, receipt)
		},
	}, {
		Name: "a dismissed digest's statistics are dropped, counted as accepted, and the data kept is not touched",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			pushDocument(t, h, owner, device, "pushed", 0.5, positionEpoch)
			recordVisits(t, h, owner, device, visitAt(1, 30, positionEpoch))
			h.Seeds().SeedDismissedDocument(t, owner, kosyncDigest)

			receipt, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
				Documents: []domain.PageVisitDocument{{Digest: kosyncDigest, Title: "Hamlet", Authors: "Shakespeare"}},
				Visits:    []domain.PageVisit{visitAt(2, 30, positionEpoch)},
			}, positionEpoch.Add(time.Hour))

			require.NoError(t, err)
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 1}, receipt)
			// The statistics documents are not readable through the contract; the
			// Postgres integration test and the fixtures test count them.
			assert.Empty(t, unlinkedDigests(t, h, owner))
		},
	}, {
		Name: "Reading time is the owner's own",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, owner, device, visitAt(1, 60, positionEpoch))
			receipt := recordVisits(t, h, other, otherDevice, visitAt(1, 600, positionEpoch))
			assert.Equal(t, domain.PageVisitReceipt{Accepted: 1}, receipt, "another owner's identical visit is not a duplicate")

			assert.Equal(t, time.Minute, readingTime(t, h, owner, bookID).Total)
			assert.Zero(t, readingTime(t, h, other, bookID).Visits, "another owner cannot read the Book's Reading time")
		},
	}, {
		Name: "a Book with no Page visits has no Reading time",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})

			assert.Equal(t, domain.BookReadingTime{}, readingTime(t, h, owner, bookID))
		},
	}, {
		Name: "Reading days total each Berlin day from 05:00 over two linked digests, newest first",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			second := "fedcba9876543210fedcba9876543210"
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, owner, device, bookID, second, 0.5, positionEpoch)
			recordVisits(t, h, owner, device,
				visitAt(1, 60, berlinTime(t, time.March, 10, 4, 59)),
				visitAt(2, 120, berlinTime(t, time.March, 10, 5, 0)),
				visitAt(3, 30, berlinTime(t, time.March, 11, 0, 30)))
			other := visitAt(1, 600, berlinTime(t, time.March, 10, 23, 0))
			other.Digest = second
			_, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
				Documents: []domain.PageVisitDocument{{Digest: second, Title: "Faust"}}, Visits: []domain.PageVisit{other},
			}, positionEpoch)
			require.NoError(t, err)

			got := readingDays(t, h, owner, bookID, 0, 10)

			assert.Equal(t, 2, got.Count)
			assert.Equal(t, "2026-03-10", got.Last)
			assert.False(t, got.More)
			assert.Equal(t, []domain.ReadingDayTime{
				{Day: "2026-03-10", Total: 12*time.Minute + 30*time.Second},
				{Day: "2026-03-09", Total: time.Minute},
			}, got.Days)
		},
	}, {
		Name: "Reading days page newest first and report whether more follow",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, owner, device,
				visitAt(1, 60, berlinTime(t, time.March, 1, 12, 0)),
				visitAt(2, 120, berlinTime(t, time.March, 2, 12, 0)),
				visitAt(3, 180, berlinTime(t, time.March, 3, 12, 0)))

			first := readingDays(t, h, owner, bookID, 0, 2)
			assert.Equal(t, 3, first.Count)
			assert.Equal(t, "2026-03-03", first.Last)
			assert.True(t, first.More)
			assert.Equal(t, []domain.ReadingDayTime{{Day: "2026-03-03", Total: 3 * time.Minute}, {Day: "2026-03-02", Total: 2 * time.Minute}}, first.Days)

			second := readingDays(t, h, owner, bookID, 2, 2)
			assert.False(t, second.More)
			assert.Equal(t, []domain.ReadingDayTime{{Day: "2026-03-01", Total: time.Minute}}, second.Days)

			past := readingDays(t, h, owner, bookID, 4, 2)
			assert.Equal(t, 3, past.Count, "the count does not depend on the page")
			assert.Empty(t, past.Days)
			assert.False(t, past.More)
		},
	}, {
		Name: "Reading days cross daylight-saving changes and stay the owner's own",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, owner, device,
				visitAt(1, 10, berlinTime(t, time.March, 29, 4, 30)),
				visitAt(2, 20, berlinTime(t, time.March, 29, 5, 30)),
				visitAt(3, 30, berlinTime(t, time.October, 25, 4, 30)),
				visitAt(4, 40, berlinTime(t, time.October, 25, 5, 30)))
			recordVisits(t, h, other, otherDevice, visitAt(1, 900, berlinTime(t, time.March, 29, 5, 30)))

			got := readingDays(t, h, owner, bookID, 0, 10)

			assert.Equal(t, []domain.ReadingDayTime{
				{Day: "2026-10-25", Total: 40 * time.Second},
				{Day: "2026-10-24", Total: 30 * time.Second},
				{Day: "2026-03-29", Total: 20 * time.Second},
				{Day: "2026-03-28", Total: 10 * time.Second},
			}, got.Days)
			assert.Equal(t, domain.BookReadingDays{}, readingDays(t, h, other, bookID, 0, 10), "another owner cannot read the Book's Reading days")
		},
	}, {
		Name: "a Book with no Page visits has no Reading days",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedBook(t, h, BookSeed{})

			assert.Equal(t, domain.BookReadingDays{}, readingDays(t, h, owner, bookID, 0, 10))
		},
	}}
}
