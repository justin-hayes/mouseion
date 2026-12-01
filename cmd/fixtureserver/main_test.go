package main

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedDueReviewsIfRequested(t *testing.T) {
	now := time.Now()
	t.Run("seeds the number of reviews the browser spec asks for", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "3")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Equal(t, 3, due)
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Zero(t, due)
	})
}

func TestSeedDeviceCompletion(t *testing.T) {
	t.Run("seeds a Device completion for a To Read Book", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "1")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		require.Equal(t, 1, book.CompletionCount)
		assert.Equal(t, domain.ReadingCompletionDevice, book.LatestCompletionSource)
		assert.Equal(t, "Palma", book.LatestCompletionDeviceName)
		assert.Equal(t, domain.MyBookBucketRead, book.WorkflowBucket())
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		assert.Zero(t, book.CompletionCount)
	})
}

func TestSeedBookReadSpans(t *testing.T) {
	store := fixtures.NewStore()

	seedBookReadSpans(store)

	spans, err := store.BookReadSpans(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
	require.NoError(t, err)
	require.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanAnotherFile, Count: 8},
		{Reason: domain.ReadSpanTooCoarse, Count: 4},
	}, spans.Unplaced, "the pending span is not counted")
}

func TestSeedReadSpanDevices(t *testing.T) {
	t.Run("seeds an outdated and a current reading Device", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "1")
		store := fixtures.NewStore()
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(store, devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		ids, err := store.DevicesWithoutReadSpans(context.Background(), fixtures.OwnerID, time.Now().Add(-7*24*time.Hour))
		require.NoError(t, err)
		for _, device := range list {
			if device.Username == "fixture-kobo-old-plugin" {
				require.Equal(t, []string{device.ID}, ids)
			}
		}
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "")
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(fixtures.NewStore(), devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}
