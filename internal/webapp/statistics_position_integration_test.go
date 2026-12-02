//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// statisticsStart is 14:13 UTC on 21 September 2026, mid-afternoon in Berlin.
const statisticsStart = 1790000000

// linkedByStatistics puts Alice's Book in Reading and links lookupsDigest to it
// without any push: the plugin registers the digest and Alice links it.
func (s *lookupsSetup) linkedByStatistics(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
}

func (s *lookupsSetup) statisticsReportCount(t *testing.T, owner string) int {
	t.Helper()
	var count int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM reading_position_reports WHERE owner_id=$1 AND source='statistics'`, owner).Scan(&count))
	return count
}

func TestVisitsGiveALinkedBookAStatisticsPositionOnBookDetail(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 30, statisticsStart, 60), visit(lookupsDigest, 150, statisticsStart+600, 60)))
	require.Equal(t, http.StatusOK, status, body)

	detail := s.aliceDetail(t, "")
	t.Run("Book detail shows the day's last visit as a statistics position", func(t *testing.T) {
		assert.Contains(t, detail, `data-reading-position="50"`)
		assert.Contains(t, detail, "from Palma statistics,")
		assert.NotContains(t, detail, "entered by you")
	})
	t.Run("a statistics position cannot be undone", func(t *testing.T) {
		assert.NotContains(t, detail, "Undo last entry")
	})
	t.Run("the report stores the Reading day and fraction", func(t *testing.T) {
		var day string
		var fraction float64
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT reading_day::text, fraction::float8 FROM reading_position_reports WHERE owner_id=$1 AND source='statistics'`, s.alice.ID).Scan(&day, &fraction))
		assert.Equal(t, "2026-09-21", day)
		assert.InDelta(t, 0.5, fraction, 1e-9)
	})
}

func TestALaterBatchOfTheSameDayReplacesTheStatisticsPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)

	status, body = s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 240, statisticsStart+1200, 60)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	assert.Contains(t, s.aliceDetail(t, ""), `data-reading-position="80"`)

	status, body = s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 3, statisticsStart-3600, 60)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	assert.Contains(t, s.aliceDetail(t, ""), `data-reading-position="80"`, "a late upload of an earlier visit does not displace the day's last")
}

func TestANewerPushOrManualEntryOutranksAStatisticsPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)

	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.7, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `data-reading-position="70"`)
	assert.Contains(t, detail, "from Palma, ")
	assert.NotContains(t, detail, "statistics,")

	require.NoError(t, s.store.RecordManualPosition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.PositionEntry{Fraction: 0.9}, time.Now().Add(time.Minute)))
	assert.Contains(t, s.aliceDetail(t, ""), "entered by you")
}

func TestStatisticsPositionsAreOwnerIsolated(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)

	status, body := s.postVisits(t, s.bobUser, auth.DeviceKey(lookupsPassword), visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)

	assert.Zero(t, s.statisticsReportCount(t, s.alice.ID), "Bob's visits of the digest are not Alice's")
	assert.Zero(t, s.statisticsReportCount(t, s.bob.ID), "Bob linked nothing")

	status, body = s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	assert.Zero(t, s.statisticsReportCount(t, s.bob.ID))
}

func TestALateUploadDoesNotDisplaceANewerPushOrManualEntry(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)
	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.7, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 30, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `data-reading-position="70"`)
	assert.NotContains(t, detail, "statistics,")

	require.NoError(t, s.store.RecordManualPosition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.PositionEntry{Fraction: 0.9}, time.Now().Add(time.Minute)))
	status, body = s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 60, statisticsStart+600, 60)))
	require.Equal(t, http.StatusOK, status, body)
	detail = s.aliceDetail(t, "")
	assert.Contains(t, detail, "entered by you")
	assert.NotContains(t, detail, "statistics,")
}

func TestLinkingADigestTurnsItsStoredVisitsIntoAPositionPerReadingDay(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest,
		visit(lookupsDigest, 30, statisticsStart, 60), visit(lookupsDigest, 150, statisticsStart+600, 60), visit(lookupsDigest, 20, statisticsStart-2*86400, 60)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Zero(t, s.statisticsReportCount(t, s.alice.ID), "an Unlinked digest has no position")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))

	assert.Equal(t, 2, s.statisticsReportCount(t, s.alice.ID))
	assert.Contains(t, s.aliceDetail(t, ""), `data-reading-position="50"`)
}

func TestUnlinkingAConfirmedLinkRemovesItsStatisticsPositionsAndRelinkingRestoresThem(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.linkedByStatistics(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 30, statisticsStart, 60), visit(lookupsDigest, 150, statisticsStart+600, 60)))
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, s.aliceDetail(t, ""), "from Palma statistics,")
	require.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.aliceBook.ID, lookupsDigest))

	assert.Zero(t, s.statisticsReportCount(t, s.alice.ID))
	assert.NotContains(t, s.aliceDetail(t, ""), "statistics,")
	assert.Equal(t, 2, s.storedVisits(t), "the visits stay under the digest")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))

	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	assert.Contains(t, s.aliceDetail(t, ""), `data-reading-position="50"`)
}

func TestAPushThatLinksADigestAutomaticallyGivesItsStoredVisitsAStatisticsPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)
	require.Zero(t, s.statisticsReportCount(t, s.alice.ID), "no Book carries the digest yet")
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest, domain.DocumentDigestOriginCatalogFile))

	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.1, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Unix(statisticsStart, 0).Add(-72*time.Hour)))

	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `data-reading-position="50"`)
	assert.Contains(t, detail, "from Palma statistics,")
}

func TestPluginRegistrationThatLinksADigestAutomaticallyGivesItsBatchAStatisticsPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest, domain.DocumentDigestOriginCatalogFile))

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 150, statisticsStart, 60)))
	require.Equal(t, http.StatusOK, status, body)

	assert.Equal(t, 1, s.statisticsReportCount(t, s.alice.ID))
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `data-reading-position="50"`)
	assert.Contains(t, detail, "from Palma statistics,")
}
