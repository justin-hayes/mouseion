//go:build integration

package webapp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const webOldCopyDigest = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"

// seedCurrentLibraryFile records the Book's current pushed Library file,
// carrying lookupsDigest, which became current at became.
func (s *readSpansSetup) seedCurrentLibraryFile(t *testing.T, became time.Time) {
	t.Helper()
	library, err := s.store.CreateCalibreLibrary(t.Context(), s.alice.ID, "Shelf", "old-copy-"+s.book.ID[:8], "key-hash")
	require.NoError(t, err)
	_, err = s.store.Pool().Exec(t.Context(), `
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id, received_at, became_current_at)
VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, $7, $8)`,
		s.alice.ID, s.book.ID, strings.Repeat("a", 64), lookupsDigest, library.ID, s.source.ContentRevisionID,
		became.Add(-time.Hour), became)
	require.NoError(t, err)
}

// seedOldCopyDevice links the old digest to the Book, pushes it from a Device
// named name at pushedAt, and stores count Read spans of the old digest received
// at receivedAt and unplaced as another file in the current analysis.
func (s *readSpansSetup) seedOldCopyDevice(t *testing.T, name string, pushedAt, receivedAt time.Time, count int) {
	t.Helper()
	device, err := s.store.CreateDevice(t.Context(), s.alice.ID, name, "web-old-copy-"+strings.ToLower(name), "key-hash")
	require.NoError(t, err)
	push := domain.KosyncPush{Document: webOldCopyDigest, Progress: "p", Percentage: 0.5, Device: name, DeviceID: name}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, device.ID, push, pushedAt))
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, webOldCopyDigest, s.book.ID))
	for i := range count {
		var spanID string
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds, received_at)
VALUES ($1, $2, $3, $4, $5, $6, 30, $6)
RETURNING id::text`,
			s.alice.ID, webOldCopyDigest, device.ID,
			fmt.Sprintf("/body/DocFragment[2]/body/p[1]/text().%d", i),
			fmt.Sprintf("/body/DocFragment[2]/body/p[1]/text().%d", i+5),
			receivedAt).Scan(&spanID))
		_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, reason)
VALUES ($1, $2, $3)`, spanID, s.runID, domain.ReadSpanAnotherFile)
		require.NoError(t, err)
	}
}

func TestBookDetailNamesOldCopyDevices(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	became := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)

	t.Run("shows no notice before a Device reports an old copy", func(t *testing.T) {
		detail := s.detail(t)
		require.NotContains(t, detail, "data-old-copy-devices")
		require.NotContains(t, detail, "/devices#preparing-epubs")
	})

	s.seedCurrentLibraryFile(t, became)
	s.seedOldCopyDevice(t, "Kobo", became.Add(time.Hour), became.Add(2*time.Hour), 2)
	detail := s.detail(t)

	t.Run("shows the old-copy notice", func(t *testing.T) {
		require.Contains(t, detail, `id="book-detail-old-copy-devices"`)
		require.Contains(t, detail, `data-old-copy-devices`)
	})
	t.Run("names Kobo with its last report date and Read span count", func(t *testing.T) {
		require.Contains(t, detail, "Kobo is reading an older copy of this Book.")
		require.Contains(t, detail, `Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (2 Read spans).`)
	})
	t.Run("shows the shared instructions and guide link", func(t *testing.T) {
		require.Contains(t, detail, `href="/devices#preparing-epubs"`)
		require.Contains(t, detail, "Download the Book again from the Reading feed")
		require.Contains(t, detail, "in KOReader reset the book")
	})
	t.Run("keeps the existing unplaced Read spans explanation", func(t *testing.T) {
		require.Contains(t, detail, `data-read-spans-unplaced`)
		require.Contains(t, detail, "another file (2)")
	})
}

func TestBookDetailNamesAProgressSyncOnlyOldCopyDeviceWithoutReadSpans(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	became := time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)
	s.seedCurrentLibraryFile(t, became)
	s.seedOldCopyDevice(t, "Tablet", became.Add(time.Hour), became.Add(time.Hour), 0)
	detail := s.detail(t)

	t.Run("renders the card when only the notice exists", func(t *testing.T) {
		require.Contains(t, detail, `id="book-detail-reading-share"`)
	})
	t.Run("names Tablet with no Read spans", func(t *testing.T) {
		require.Contains(t, detail, "Tablet is reading an older copy of this Book.")
		require.Contains(t, detail, "(0 Read spans).")
	})
	t.Run("links the guide", func(t *testing.T) {
		require.Contains(t, detail, `href="/devices#preparing-epubs"`)
	})
	t.Run("shows no Read spans line when there are no unplaced spans", func(t *testing.T) {
		require.NotContains(t, detail, `id="book-detail-read-spans"`)
	})
}
