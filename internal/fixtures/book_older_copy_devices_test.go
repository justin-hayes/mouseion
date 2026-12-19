package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestFixtureBookOlderCopyDevices(t *testing.T) {
	becameCurrent := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)
	const digest = "22222222222222222222222222222222"
	const accepted = "33333333333333333333333333333333"

	t.Run("names a Device reading an unaccepted digest received after the file became current", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, accepted)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
			{Span: fixturePlacedSpan(1), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanTooCoarse},
			{Span: fixturePlacedSpan(2), Received: becameCurrent.Add(time.Hour), Pending: true},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Equal(t, []domain.OlderCopyDevice{{
			DeviceID: "seeded-device-Boox", DeviceName: "Boox",
			LastReportAt: becameCurrent.Add(time.Hour), UnplacedReadSpans: 1,
		}}, devices)
	})

	t.Run("returns nothing when the current revision accepts the digest", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, digest)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Empty(t, devices)
	})

	t.Run("returns nothing when the report predates the file", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, accepted)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(-time.Minute), Reason: domain.ReadSpanAnotherFile},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Empty(t, devices)
	})

	t.Run("returns nothing for a generated Library file", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, true, accepted)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Empty(t, devices)
	})

	t.Run("counts only Read spans from the latest report's digest", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, accepted)
		const other = "44444444444444444444444444444444"
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
			{Span: fixturePlacedSpan(1), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
		})
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, other, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(2), Received: becameCurrent.Add(2 * time.Hour), Reason: domain.ReadSpanAnotherFile},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Len(t, devices, 1)
		require.Equal(t, becameCurrent.Add(2*time.Hour), devices[0].LastReportAt)
		require.Equal(t, 1, devices[0].UnplacedReadSpans)
	})

	t.Run("names a progress-sync only Device with no Read spans", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, accepted)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Tablet", nil)
		push := domain.KosyncPush{Document: digest, Progress: "p", Percentage: 0.5, Device: "Tablet", DeviceID: "tablet"}
		require.NoError(t, store.RecordKosyncPush(t.Context(), OwnerID, "seeded-device-Tablet", push, becameCurrent.Add(time.Hour)))

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Len(t, devices, 1)
		require.Equal(t, "Tablet", devices[0].DeviceName)
		require.Equal(t, becameCurrent.Add(time.Hour), devices[0].LastReportAt)
		require.Zero(t, devices[0].UnplacedReadSpans)
	})

	t.Run("orders Devices by their latest report newest first", func(t *testing.T) {
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, LemmaFlagBookID, becameCurrent, false, accepted)
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Slow", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour)},
		})
		store.SeedBookReadSpans(OwnerID, LemmaFlagBookID, digest, "Fast", []SeededReadSpan{
			{Span: fixturePlacedSpan(1), Received: becameCurrent.Add(3 * time.Hour)},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, LemmaFlagBookID)

		require.NoError(t, err)
		require.Len(t, devices, 2)
		require.Equal(t, []string{"Fast", "Slow"}, []string{devices[0].DeviceName, devices[1].DeviceName})
	})

	t.Run("stays listed with no Read spans when the Book has no current analysis", func(t *testing.T) {
		const unanalysedBook = "fixture-no-analysis-book"
		store := NewStore()
		store.SeedBookCurrentLibraryFile(OwnerID, unanalysedBook, becameCurrent, false, accepted)
		store.SeedBookReadSpans(OwnerID, unanalysedBook, digest, "Boox", []SeededReadSpan{
			{Span: fixturePlacedSpan(0), Received: becameCurrent.Add(time.Hour), Reason: domain.ReadSpanAnotherFile},
		})

		devices, err := store.BookOlderCopyDevices(t.Context(), OwnerID, unanalysedBook)

		require.NoError(t, err)
		require.Len(t, devices, 1)
		require.Equal(t, "Boox", devices[0].DeviceName)
		require.Zero(t, devices[0].UnplacedReadSpans)
	})
}
