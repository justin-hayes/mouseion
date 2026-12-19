//go:build integration

package persistence_test

import (
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/require"
)

const (
	// oldCopyOldDigest is the Document digest of the Book's superseded content
	// revision; the current revision does not accept it.
	oldCopyOldDigest = "11111111111111111111111111111111"
	// oldCopyAcceptedOldDigest is an unchanged Library file's digest that the
	// current revision accepts beside its own file.
	oldCopyAcceptedOldDigest = "22222222222222222222222222222222"
	// oldCopyCurrentDigest is the Document digest of the Book's current Library
	// file and current content revision.
	oldCopyCurrentDigest = "33333333333333333333333333333333"
	// oldCopyOtherDigest is another old copy a Device may have read and that
	// the current revision does not accept.
	oldCopyOtherDigest = "44444444444444444444444444444444"
)

// oldCopyFixture is a Book with two content revisions: a superseded revision
// carrying oldCopyOldDigest and a current revision carrying oldCopyCurrentDigest
// and accepting oldCopyAcceptedOldDigest. The current Library file became
// current at becameCurrent.
type oldCopyFixture struct {
	h             *postgresHarness
	owner, book   string
	revision, run string
	becameCurrent time.Time
}

// newOldCopyBook builds the old-copy Book and its current content revision
// without a current Library file yet.
func newOldCopyBook(t *testing.T) *oldCopyFixture {
	t.Helper()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	book := h.SeedBook(t, owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{
		DocumentDigest: oldCopyOldDigest,
		Units:          []storecontract.UnitSeed{{SpineIndex: 0, Title: "One"}},
	}})
	f := &oldCopyFixture{h: h, owner: owner, book: book, becameCurrent: time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC)}
	pool := h.store.Pool()
	var sourceID, oldRun string
	require.NoError(t, pool.QueryRow(h.ctx, `
SELECT source_material_id::text, analysis_run_id::text
  FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2`, owner, book).Scan(&sourceID, &oldRun))
	require.NoError(t, pool.QueryRow(h.ctx, `
INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content_object_key, full_text)
SELECT owner_id, source_material_id, 0, 'legacy:old-copy-replacement', content_object_key, full_text
  FROM source_content_revisions
 WHERE owner_id = $1 AND revision_id = (SELECT content_revision_id FROM analysis_runs WHERE owner_id = $1 AND id = $2)
RETURNING revision_id::text`, owner, oldRun).Scan(&f.revision))
	_, err := pool.Exec(h.ctx, `UPDATE source_materials SET current_content_revision_id = $3 WHERE owner_id = $1 AND id = $2`, owner, sourceID, f.revision)
	require.NoError(t, err)
	_, err = pool.Exec(h.ctx, `UPDATE analysis_runs SET content_revision_id = $3 WHERE owner_id = $1 AND id = $2`, owner, oldRun, f.revision)
	require.NoError(t, err)
	h.SeedBookAnalysis(t, owner, book)
	require.NoError(t, h.store.FillContentRevisionDocumentDigest(h.ctx, owner, f.revision, oldCopyCurrentDigest, domain.DocumentDigestOriginLibraryFile))
	require.NoError(t, h.store.FillContentRevisionDocumentDigest(h.ctx, owner, f.revision, oldCopyAcceptedOldDigest, domain.DocumentDigestOriginLibraryFile))
	require.NoError(t, pool.QueryRow(h.ctx, `
SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2`, owner, book).Scan(&f.run))
	return f
}

// insertPushedCurrentLibraryFile makes the Book's current Library file the
// pushed file for its current content revision, which became current at
// becameCurrent.
func (f *oldCopyFixture) insertPushedCurrentLibraryFile(t *testing.T) {
	t.Helper()
	library, err := f.h.store.CreateCalibreLibrary(f.h.ctx, f.owner, "Shelf", "old-copy-shelf-"+strings.ReplaceAll(f.owner, "-", ""), "key-hash")
	require.NoError(t, err)
	_, err = f.h.store.Pool().Exec(f.h.ctx, `
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id, received_at, became_current_at)
VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, $7, $8)`,
		f.owner, f.book, strings.Repeat("a", 64), oldCopyCurrentDigest, library.ID, f.revision,
		f.becameCurrent.Add(-time.Hour), f.becameCurrent)
	require.NoError(t, err)
}

func newOldCopyFixture(t *testing.T) *oldCopyFixture {
	t.Helper()
	f := newOldCopyBook(t)
	f.insertPushedCurrentLibraryFile(t)
	return f
}

func (f *oldCopyFixture) push(t *testing.T, device, digest string, at time.Time) {
	t.Helper()
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, device, domain.KosyncPush{
		Document: digest, Progress: "p", Percentage: 0.5, Device: "Device", DeviceID: "device",
	}, at))
}

// linkManually records a pre-cutoff push of digest from device and confirms
// its link to the Book, so the digest is linked without being carried by a
// source revision.
func (f *oldCopyFixture) linkManually(t *testing.T, device, digest string) {
	t.Helper()
	f.push(t, device, digest, f.becameCurrent.Add(-3*time.Hour))
	require.NoError(t, f.h.store.LinkUnlinkedDocument(f.h.ctx, f.owner, digest, f.book))
}

// spans stores a batch of Read spans of digest from device received at at and
// places each with its reason in the Book's current analysis.
func (f *oldCopyFixture) spans(t *testing.T, device, digest string, at time.Time, reasons ...domain.ReadSpanUnplacedReason) {
	t.Helper()
	spans := make([]domain.ReadSpan, 0, len(reasons))
	reasonsByXPointer := make(map[string]domain.ReadSpanUnplacedReason, len(reasons))
	for i, reason := range reasons {
		xpointer := "/body/DocFragment[2]/body/p[" + strings.Repeat("1", i+1) + "]/text().0"
		reasonsByXPointer[xpointer] = reason
		spans = append(spans, domain.ReadSpan{
			Digest:        digest,
			StartXPointer: xpointer,
			EndXPointer:   "/body/DocFragment[2]/body/p[" + strings.Repeat("1", i+1) + "]/text().40",
			Start:         at.Add(time.Duration(i) * time.Second), Duration: 30,
		})
	}
	_, err := f.h.store.RecordReadSpans(f.h.ctx, f.owner, device, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: digest, Title: "Probe", Authors: "Goethe"}},
		Spans:     spans,
	}, at)
	require.NoError(t, err)
	for _, span := range spans {
		reason := reasonsByXPointer[span.StartXPointer]
		if reason == "" {
			continue
		}
		var id string
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT s.id::text FROM read_spans s
 WHERE s.owner_id = $1 AND s.device_id = $2 AND s.document_digest = $3 AND s.start_xpointer = $4`,
			f.owner, device, digest, span.StartXPointer).Scan(&id))
		_, err := f.h.store.Pool().Exec(f.h.ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, reason)
VALUES ($1, $2, NULL, NULL, $3)`, id, f.run, reason)
		require.NoError(t, err)
	}
}

func TestBookOldCopyDevices(t *testing.T) {
	t.Parallel()
	f := newOldCopyFixture(t)

	palma := f.h.SeedDevice(t, f.owner, "Palma")
	tablet := f.h.SeedDevice(t, f.owner, "Tablet")
	ereader := f.h.SeedDevice(t, f.owner, "Ereader")
	kobo := f.h.SeedDevice(t, f.owner, "Kobo")
	boox := f.h.SeedDevice(t, f.owner, "Boox")
	kindle := f.h.SeedDevice(t, f.owner, "Kindle")
	nook := f.h.SeedDevice(t, f.owner, "Nook")

	// Palma pushed the old copy and then read it, so the Read spans are its
	// latest report; both spans are another file.
	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))
	f.spans(t, palma, oldCopyOldDigest, f.becameCurrent.Add(2*time.Hour), domain.ReadSpanAnotherFile, domain.ReadSpanAnotherFile)
	// Tablet reports only progress sync, with no Read spans.
	f.push(t, tablet, oldCopyOldDigest, f.becameCurrent.Add(3*time.Hour))
	// Ereader reports only a Read span.
	f.spans(t, ereader, oldCopyOldDigest, f.becameCurrent.Add(4*time.Hour), domain.ReadSpanAnotherFile)
	// Kobo's reports predate the current Library file, and one span is not
	// counted because the current analysis does not include it as another file.
	f.push(t, kobo, oldCopyOldDigest, f.becameCurrent.Add(-time.Hour))
	f.spans(t, kobo, oldCopyOldDigest, f.becameCurrent.Add(-30*time.Minute), domain.ReadSpanAnotherFile)
	// Boox reports the current accepted Library file.
	f.push(t, boox, oldCopyCurrentDigest, f.becameCurrent.Add(90*time.Minute))
	// Kindle reports an accepted unchanged file's digest.
	f.push(t, kindle, oldCopyAcceptedOldDigest, f.becameCurrent.Add(100*time.Minute))
	// Nook reported the old copy, then the current file: the notice clears.
	f.push(t, nook, oldCopyOldDigest, f.becameCurrent.Add(50*time.Minute))
	f.push(t, nook, oldCopyCurrentDigest, f.becameCurrent.Add(5*time.Hour))

	devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	require.Len(t, devices.Devices, 3, "only the out-of-date Devices are named")
	for i, tt := range []struct {
		name string
		want domain.BookOldCopyDevice
	}{
		{name: "names Ereader with its Read span", want: domain.BookOldCopyDevice{Name: "Ereader", LastReportAt: f.becameCurrent.Add(4 * time.Hour), AnotherFileReadSpans: 1}},
		{name: "names Palma with its two Read spans", want: domain.BookOldCopyDevice{Name: "Palma", LastReportAt: f.becameCurrent.Add(2 * time.Hour), AnotherFileReadSpans: 2}},
		{name: "names Tablet from progress sync alone", want: domain.BookOldCopyDevice{Name: "Tablet", LastReportAt: f.becameCurrent.Add(3 * time.Hour)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := devices.Devices[i]
			got.LastReportAt = got.LastReportAt.UTC()
			require.Equal(t, tt.want, got)
		})
	}
}

func TestBookOldCopyDevicesCountsOnlyReadSpansFromTheLatestCopy(t *testing.T) {
	t.Parallel()
	f := newOldCopyFixture(t)
	palma := f.h.SeedDevice(t, f.owner, "Palma")
	f.linkManually(t, palma, oldCopyOtherDigest)

	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))
	f.spans(t, palma, oldCopyOldDigest, f.becameCurrent.Add(2*time.Hour), domain.ReadSpanAnotherFile, domain.ReadSpanAnotherFile)
	f.push(t, palma, oldCopyOtherDigest, f.becameCurrent.Add(3*time.Hour))
	f.spans(t, palma, oldCopyOtherDigest, f.becameCurrent.Add(4*time.Hour), domain.ReadSpanAnotherFile, domain.ReadSpanAnotherFile, domain.ReadSpanAnotherFile)

	devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	require.Len(t, devices.Devices, 1)
	t.Run("names Palma by its latest report", func(t *testing.T) {
		require.Equal(t, "Palma", devices.Devices[0].Name)
		require.True(t, f.becameCurrent.Add(4*time.Hour).Equal(devices.Devices[0].LastReportAt))
	})
	t.Run("counts only the three Read spans of the latest digest", func(t *testing.T) {
		require.Equal(t, 3, devices.Devices[0].AnotherFileReadSpans)
	})
}

func TestBookOldCopyDevicesKeepsAStoredPushAfterThinningAndUnlinking(t *testing.T) {
	t.Parallel()
	f := newOldCopyFixture(t)
	palma := f.h.SeedDevice(t, f.owner, "Palma")
	f.linkManually(t, palma, oldCopyOtherDigest)
	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))
	// A second linked digest from the same Device within five minutes thins
	// the old copy's report, and unlinking the second digest deletes its own.
	f.push(t, palma, oldCopyOtherDigest, f.becameCurrent.Add(time.Hour+time.Minute))
	require.NoError(t, f.h.store.UnlinkDocument(f.h.ctx, f.owner, f.book, oldCopyOtherDigest))

	var reports int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT count(*) FROM reading_position_reports WHERE owner_id = $1 AND book_id = $2`,
		f.owner, f.book).Scan(&reports))
	require.Zero(t, reports, "the thinning and unlink leave no Book Position report")

	devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	require.Len(t, devices.Devices, 1)
	t.Run("names Palma from the linked digest's stored push", func(t *testing.T) {
		require.Equal(t, "Palma", devices.Devices[0].Name)
		require.True(t, f.becameCurrent.Add(time.Hour).Equal(devices.Devices[0].LastReportAt))
	})
	t.Run("counts no Read spans", func(t *testing.T) {
		require.Zero(t, devices.Devices[0].AnotherFileReadSpans)
	})
}

func TestBookOldCopyDevicesNamesTheDeviceWithoutACurrentAnalysis(t *testing.T) {
	t.Parallel()
	f := newOldCopyFixture(t)
	palma := f.h.SeedDevice(t, f.owner, "Palma")
	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))
	f.spans(t, palma, oldCopyOldDigest, f.becameCurrent.Add(2*time.Hour), domain.ReadSpanAnotherFile, domain.ReadSpanAnotherFile)
	_, err := f.h.store.Pool().Exec(f.h.ctx, `
DELETE FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2`, f.owner, f.book)
	require.NoError(t, err)

	devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	require.Len(t, devices.Devices, 1)
	t.Run("names Palma", func(t *testing.T) {
		require.Equal(t, "Palma", devices.Devices[0].Name)
		require.True(t, f.becameCurrent.Add(2*time.Hour).Equal(devices.Devices[0].LastReportAt))
	})
	t.Run("counts no Read spans without a current analysis", func(t *testing.T) {
		require.Zero(t, devices.Devices[0].AnotherFileReadSpans)
	})
}

func TestBookOldCopyDevicesNeedsACurrentPushedLibraryFile(t *testing.T) {
	t.Parallel()
	f := newOldCopyBook(t)
	palma := f.h.SeedDevice(t, f.owner, "Palma")
	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))

	devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
	require.NoError(t, err)
	t.Run("a Book with no current Library file names no Device", func(t *testing.T) {
		require.Empty(t, devices.Devices)
	})
}

func TestBookOldCopyDevicesExcludesAGeneratedCurrentLibraryFile(t *testing.T) {
	t.Parallel()
	f := newOldCopyFixture(t)
	palma := f.h.SeedDevice(t, f.owner, "Palma")
	f.push(t, palma, oldCopyOldDigest, f.becameCurrent.Add(time.Hour))

	t.Run("names the Device while the current Library file is pushed", func(t *testing.T) {
		devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
		require.NoError(t, err)
		require.Len(t, devices.Devices, 1)
		got := devices.Devices[0]
		got.LastReportAt = got.LastReportAt.UTC()
		require.Equal(t, domain.BookOldCopyDevice{
			Name: "Palma", LastReportAt: f.becameCurrent.Add(time.Hour),
		}, got)
	})

	_, err := f.h.store.Pool().Exec(f.h.ctx, `
UPDATE library_files
   SET provenance = 'generated', generator_version = 'classical-epub/1', calibre_library_id = NULL
 WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, f.owner, f.book)
	require.NoError(t, err)

	t.Run("names no Device when the current Library file is generated", func(t *testing.T) {
		devices, err := f.h.store.BookOldCopyDevices(f.h.ctx, f.owner, f.book)
		require.NoError(t, err)
		require.Empty(t, devices.Devices)
	})
}
