package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestFixtureBookOldCopyDevicesNamesOnlyOutOfDateDevices(t *testing.T) {
	store := NewStore()
	became := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)
	const oldDigest = "11111111111111111111111111111111"
	const acceptedOldDigest = "22222222222222222222222222222222"
	const currentDigest = "33333333333333333333333333333333"
	store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, became, false, currentDigest, acceptedOldDigest)

	// Palma pushed the old copy and then read it, so the Read spans are its
	// latest report; both spans are another file.
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, oldDigest, "Palma", []SeededReadSpan{
		{Span: fixturePlacedSpan(0), Received: became.Add(2 * time.Hour), Reason: domain.ReadSpanAnotherFile},
		{Span: fixturePlacedSpan(1), Received: became.Add(2 * time.Hour), Reason: domain.ReadSpanAnotherFile},
	})
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Palma",
		domain.KosyncPush{Document: oldDigest, Progress: "p", Percentage: 0.5, Device: "Palma", DeviceID: "palma"}, became.Add(time.Hour)))
	// Tablet reports only progress sync.
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, oldDigest, "Tablet", nil)
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Tablet",
		domain.KosyncPush{Document: oldDigest, Progress: "p", Percentage: 0.5, Device: "Tablet", DeviceID: "tablet"}, became.Add(3*time.Hour)))
	// Kobo's report predates the current Library file.
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, oldDigest, "Kobo", []SeededReadSpan{
		{Span: fixturePlacedSpan(2), Received: became.Add(-time.Hour), Reason: domain.ReadSpanAnotherFile},
	})
	// Boox reports the current accepted file; Kindle an accepted unchanged one.
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, currentDigest, "Boox", nil)
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Boox",
		domain.KosyncPush{Document: currentDigest, Progress: "p", Percentage: 0.5, Device: "Boox", DeviceID: "boox"}, became.Add(90*time.Minute)))
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, acceptedOldDigest, "Kindle", nil)
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Kindle",
		domain.KosyncPush{Document: acceptedOldDigest, Progress: "p", Percentage: 0.5, Device: "Kindle", DeviceID: "kindle"}, became.Add(100*time.Minute)))
	// Nook reported the old copy, then the current file: the notice clears.
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, oldDigest, "Nook", nil)
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Nook",
		domain.KosyncPush{Document: oldDigest, Progress: "p", Percentage: 0.5, Device: "Nook", DeviceID: "nook"}, became.Add(50*time.Minute)))
	require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Nook",
		domain.KosyncPush{Document: currentDigest, Progress: "p", Percentage: 0.5, Device: "Nook", DeviceID: "nook"}, became.Add(5*time.Hour)))

	devices, err := store.BookOldCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)
	require.NoError(t, err)
	require.Len(t, devices.Devices, 2)
	require.Equal(t, domain.BookOldCopyDevice{
		Name: "Palma", LastReportAt: became.Add(2 * time.Hour), AnotherFileReadSpans: 2,
	}, devices.Devices[0])
	require.Equal(t, domain.BookOldCopyDevice{
		Name: "Tablet", LastReportAt: became.Add(3 * time.Hour),
	}, devices.Devices[1])
}

func TestFixtureBookOldCopyDevicesNeedsACurrentPushedLibraryFileAndAnalysis(t *testing.T) {
	store := NewStore()
	became := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)
	const digest = "11111111111111111111111111111111"
	store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Palma", []SeededReadSpan{
		{Span: fixturePlacedSpan(0), Received: became.Add(2 * time.Hour), Reason: domain.ReadSpanAnotherFile},
	})

	t.Run("no current Library file", func(t *testing.T) {
		devices, err := store.BookOldCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)
		require.NoError(t, err)
		require.Empty(t, devices.Devices)
	})
	t.Run("a generated Library file", func(t *testing.T) {
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, became, true)
		devices, err := store.BookOldCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)
		require.NoError(t, err)
		require.Empty(t, devices.Devices)
	})
	t.Run("no current analysis", func(t *testing.T) {
		const unanalysedBook = "fixture-no-analysis-book"
		store.SeedBookCurrentLibraryFile(OwnerID, unanalysedBook, became, false)
		store.SeedBookReadSpans(OwnerID, unanalysedBook, digest, "Palma", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: became.Add(2 * time.Hour), Reason: domain.ReadSpanAnotherFile},
		})
		devices, err := store.BookOldCopyDevices(t.Context(), OwnerID, unanalysedBook)
		require.NoError(t, err)
		require.Empty(t, devices.Devices)
	})
}
