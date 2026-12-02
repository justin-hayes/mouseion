//go:build integration

package persistence_test

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const linkTestDigest = "0123456789abcdef0123456789abcdef"

func TestADismissedDocumentIsNotLinkedByAPush(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	device := h.SeedDevice(t, owner, "Kobo")
	bookID := h.Seeds().SeedBook(t, owner, storecontract.BookSeed{})
	h.SeedBookDocumentDigest(t, owner, bookID, linkTestDigest)
	push := domain.KosyncPush{Document: linkTestDigest, Progress: "p", Percentage: 0.5, Device: "PocketBook", DeviceID: "PB"}
	at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

	// Another Book carries the digest too, so the first push links nothing.
	other := h.Seeds().SeedBook(t, owner, storecontract.BookSeed{})
	h.SeedBookDocumentDigest(t, owner, other, linkTestDigest)
	require.NoError(t, h.store.RecordKosyncPush(h.ctx, owner, device, push, at))
	_, err := h.store.Pool().Exec(h.ctx, `UPDATE kosync_documents SET dismissed_at = now() WHERE owner_id = $1`, owner)
	require.NoError(t, err)
	deleted, err := h.store.Pool().Exec(h.ctx, `DELETE FROM source_content_revisions r WHERE r.owner_id = $1
  AND r.source_material_id IN (SELECT id FROM source_materials WHERE book_id = $2)
  AND EXISTS (SELECT 1 FROM source_content_revision_document_digests d WHERE d.owner_id = r.owner_id AND d.revision_id = r.revision_id AND d.document_digest = $3)`, owner, other, linkTestDigest)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted.RowsAffected(), "the second carrier's revision is gone")

	// One Book carries the digest now, but the learner dismissed it.
	require.NoError(t, h.store.RecordKosyncPush(h.ctx, owner, device, push, at.Add(time.Hour)))
	var links, reports int
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM document_links WHERE owner_id = $1`, owner).Scan(&links))
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id = $1`, owner).Scan(&reports))
	assert.Zero(t, links)
	assert.Zero(t, reports)
}

func TestARevokedDeviceKeepsItsReports(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	device := h.SeedDevice(t, owner, "Old Kobo")
	bookID := h.Seeds().SeedBook(t, owner, storecontract.BookSeed{})
	h.SeedBookDocumentDigest(t, owner, bookID, linkTestDigest)
	push := domain.KosyncPush{Document: linkTestDigest, Progress: "p", Percentage: 0.5, Device: "PocketBook", DeviceID: "PB"}
	require.NoError(t, h.store.RecordKosyncPush(h.ctx, owner, device, push, time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)))
	require.NoError(t, h.store.RevokeDevice(h.ctx, owner, device, time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)))

	detail, err := h.store.GetBookDetail(h.ctx, owner, bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingPosition)
	assert.Equal(t, "Old Kobo", detail.ReadingPosition.DeviceName)
}

func TestAStatisticsReportNeedsADigestAndADevice(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	device := h.SeedDevice(t, owner, "Palma")
	bookID := h.Seeds().SeedBook(t, owner, storecontract.BookSeed{})
	const insert = `INSERT INTO reading_position_reports (owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, reading_day)
		VALUES ($1, $2, 'statistics', 0.5, now(), $3, $4, '2026-09-21')`
	pool := h.store.Pool()

	t.Run("a complete report is stored", func(t *testing.T) {
		_, err := pool.Exec(h.ctx, insert, owner, bookID, device, linkTestDigest)
		require.NoError(t, err)
	})
	t.Run("a report without a digest is rejected", func(t *testing.T) {
		_, err := pool.Exec(h.ctx, insert, owner, bookID, device, nil)
		require.Error(t, err)
	})
	t.Run("a report without a Device is rejected", func(t *testing.T) {
		_, err := pool.Exec(h.ctx, insert, owner, bookID, nil, linkTestDigest+"x")
		require.Error(t, err)
	})
}

// newDirectPostgresHarness is newPostgresHarness with its concrete type, for
// tests that reach the store itself.
func newDirectPostgresHarness(t *testing.T) *postgresHarness {
	t.Helper()
	h, ok := newPostgresHarness(t).(*postgresHarness)
	require.True(t, ok)
	return h
}
