package storecontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statisticsLinkScenarios pin the statistics Position reports a Document link
// starts with: one per Reading day of the digest's stored visits, however the
// link is made.
func statisticsLinkScenarios() []Scenario {
	day := func(t *testing.T, d, hour int) time.Time {
		t.Helper()
		return berlinTime(t, time.November, d, hour, 0)
	}
	// twoDays stores visits on the 18th (two, the later at 20:00) and the 20th,
	// whose last visit is at 03:00 on the 21st, still the 20th.
	twoDays := func(t *testing.T, h Harness, owner, device string) {
		t.Helper()
		recordVisits(t, h, owner, device, visitAt(10, 30, day(t, 18, 9)), visitAt(35, 60, day(t, 18, 20)), visitAt(60, 30, day(t, 20, 9)), visitAt(70, 30, day(t, 21, 3)))
	}
	return []Scenario{{
		Name: "an automatic link by push turns the stored visits into one report per Reading day",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			twoDays(t, h, owner, device)
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, bookID), "an unlinked digest has no reports")

			pushDocument(t, h, owner, device, "/body/DocFragment[1]", 0.05, day(t, 17, 9))

			assert.Equal(t, 3, h.Kosync().PositionReportCount(t, owner, bookID), "the push and the two Reading days")
			requireStatisticsPosition(t, h, bookID, 0.7, day(t, 21, 3).Add(30*time.Second))
		},
	}, {
		Name: "a confirmed link turns the stored visits into one report per Reading day",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			twoDays(t, h, owner, device)

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.7, day(t, 21, 3).Add(30*time.Second))
		},
	}, {
		Name: "resolving an ambiguous digest turns the stored visits into one report per Reading day",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			first, second := seedAmbiguousDigest(t, h, owner, kosyncDigest)
			twoDays(t, h, owner, device)

			require.NoError(t, h.Unlinked().ResolveAmbiguousDocument(owner, kosyncDigest, second))

			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, second))
			assert.Zero(t, h.Kosync().PositionReportCount(t, owner, first))
			requireStatisticsPosition(t, h, second, 0.7, day(t, 21, 3).Add(30*time.Second))
		},
	}, {
		Name: "an automatic link when a plugin batch registers the digest turns the stored visits into reports",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			twoDays(t, h, owner, device)
			h.Seeds().SeedBookDocumentDigest(t, owner, bookID, kosyncDigest)

			recordVisits(t, h, owner, device, visitAt(10, 30, day(t, 18, 9)))

			assert.Equal(t, 2, h.Kosync().PositionReportCount(t, owner, bookID), "the resent visit is a duplicate, so only the link made the reports")
			requireStatisticsPosition(t, h, bookID, 0.7, day(t, 21, 3).Add(30*time.Second))
		},
	}, {
		Name: "a link of a digest with no stored visits adds no statistics report",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})

			confirmDocumentLink(t, h, owner, device, bookID, kosyncDigest, 0.4, positionEpoch)

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID), "the push only")
		},
	}, {
		Name: "a newer manual entry stays the position after the link",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			twoDays(t, h, owner, device)
			require.NoError(t, h.Positions().RecordManualPosition(owner, bookID, fractionEntry(0.9), day(t, 25, 9)))

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			requirePosition(t, h, bookID, 0.9)
			assert.Equal(t, 3, h.Kosync().PositionReportCount(t, owner, bookID))
			require.NoError(t, h.Positions().WithdrawManualPosition(owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.7, day(t, 21, 3).Add(30*time.Second))
		},
	}, {
		Name: "another owner's stored visits of the digest make no report on link",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			bookID := seedBook(t, h, BookSeed{})
			recordVisits(t, h, other, otherDevice, visitAt(60, 30, day(t, 20, 9)))
			recordVisits(t, h, owner, device, visitAt(20, 30, day(t, 19, 9)))

			require.NoError(t, h.Unlinked().LinkUnlinkedDocument(owner, kosyncDigest, bookID))

			assert.Equal(t, 1, h.Kosync().PositionReportCount(t, owner, bookID))
			requireStatisticsPosition(t, h, bookID, 0.2, day(t, 19, 9).Add(30*time.Second))
		},
	}}
}
