package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	secondDigest = "fedcba9876543210fedcba9876543210"
	thirdDigest  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

// recordDigestVisits records visits under a digest, with the statistics
// document the plugin sends for it.
func recordDigestVisits(t *testing.T, h Harness, owner, device, digest string, visits ...domain.PageVisit) {
	t.Helper()
	for i := range visits {
		visits[i].Digest = digest
	}
	_, err := h.PageVisits().RecordPageVisits(owner, device, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Faust", Authors: "Goethe", Language: "de", Pages: 100}},
		Visits:    visits,
	}, positionEpoch)
	require.NoError(t, err)
}

func languageReadingDays(t *testing.T, h Harness, owner, language string, since, until time.Time) []domain.ReadingDayTime {
	t.Helper()
	got, err := h.PageVisits().LanguageReadingDays(owner, language, since, until)
	require.NoError(t, err)
	return got
}

// languageReadingDayScenarios pin a language's Reading time per Reading day: it
// spans the language's Books through their Document links, counts a removed
// Book, and leaves out other languages, unlinked Documents, other owners and
// visits outside the window.
func languageReadingDayScenarios() []Scenario {
	return []Scenario{{
		Name: "a language's Reading days sum its Books' visits per Berlin day, oldest first, and leave out other languages, unlinked documents and the rest of the window",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			german := seedBook(t, h, BookSeed{})
			secondGerman := seedBook(t, h, BookSeed{})
			italian := seedBook(t, h, BookSeed{Language: "it"})
			confirmDocumentLink(t, h, owner, device, german, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, owner, device, secondGerman, secondDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, owner, device, italian, thirdDigest, 0.5, positionEpoch)
			recordDigestVisits(t, h, owner, device, kosyncDigest,
				visitAt(1, 60, berlinTime(t, time.March, 10, 12, 0)),
				visitAt(2, 120, berlinTime(t, time.March, 12, 12, 0)),
				visitAt(3, 999, berlinTime(t, time.March, 9, 12, 0)),
				visitAt(4, 999, berlinTime(t, time.March, 13, 5, 0)))
			recordDigestVisits(t, h, owner, device, secondDigest, visitAt(1, 30, berlinTime(t, time.March, 10, 20, 0)))
			recordDigestVisits(t, h, owner, device, thirdDigest, visitAt(1, 600, berlinTime(t, time.March, 10, 12, 0)))
			recordDigestVisits(t, h, owner, device, "00000000000000000000000000000000", visitAt(1, 600, berlinTime(t, time.March, 11, 12, 0)))

			got := languageReadingDays(t, h, owner, "de", berlinTime(t, time.March, 10, 5, 0), berlinTime(t, time.March, 13, 5, 0))

			assert.Equal(t, []domain.ReadingDayTime{
				{Day: "2026-03-10", Total: 90 * time.Second},
				{Day: "2026-03-12", Total: 2 * time.Minute},
			}, got, "days without Reading time are absent")
			assert.Equal(t, []domain.ReadingDayTime{{Day: "2026-03-10", Total: 10 * time.Minute}},
				languageReadingDays(t, h, owner, "it", berlinTime(t, time.March, 10, 5, 0), berlinTime(t, time.March, 13, 5, 0)))
		},
	}, {
		Name: "a visit at 02:00 Berlin time counts for the previous Reading day",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			book := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, book, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, owner, device,
				visitAt(1, 60, berlinTime(t, time.March, 11, 2, 0)),
				visitAt(2, 120, berlinTime(t, time.March, 11, 4, 59)),
				visitAt(3, 240, berlinTime(t, time.March, 11, 5, 0)))

			got := languageReadingDays(t, h, owner, "de", berlinTime(t, time.March, 10, 5, 0), berlinTime(t, time.March, 12, 5, 0))

			assert.Equal(t, []domain.ReadingDayTime{
				{Day: "2026-03-10", Total: 3 * time.Minute},
				{Day: "2026-03-11", Total: 4 * time.Minute},
			}, got)
		},
	}, {
		Name: "a Book removed from Reading still counts in its language's Reading days",
		Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			book := seedBook(t, h, BookSeed{})
			confirmDocumentLink(t, h, owner, device, book, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, owner, device, visitAt(1, 60, berlinTime(t, time.March, 10, 12, 0)))
			require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, book))

			got := languageReadingDays(t, h, owner, "de", berlinTime(t, time.March, 10, 5, 0), berlinTime(t, time.March, 11, 5, 0))

			assert.Equal(t, []domain.ReadingDayTime{{Day: "2026-03-10", Total: time.Minute}}, got)
		},
	}, {
		Name: "a language's Reading days are the owner's own and empty without Reading time",
		Run: func(t *testing.T, h Harness) {
			owner, other := h.Seeds().Owner(), h.Seeds().OtherOwner()
			device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
			otherDevice := h.Kosync().SeedDevice(t, other, kosyncDeviceName)
			book := seedBook(t, h, BookSeed{})
			otherBook := h.Seeds().SeedBook(t, other, BookSeed{})
			confirmDocumentLink(t, h, owner, device, book, kosyncDigest, 0.5, positionEpoch)
			confirmDocumentLink(t, h, other, otherDevice, otherBook, kosyncDigest, 0.5, positionEpoch)
			recordVisits(t, h, other, otherDevice, visitAt(1, 900, berlinTime(t, time.March, 10, 12, 0)))
			since, until := berlinTime(t, time.March, 10, 5, 0), berlinTime(t, time.March, 11, 5, 0)

			assert.Empty(t, languageReadingDays(t, h, owner, "de", since, until), "another owner's visits are not the owner's")
			assert.Len(t, languageReadingDays(t, h, other, "de", since, until), 1)
		},
	}}
}
