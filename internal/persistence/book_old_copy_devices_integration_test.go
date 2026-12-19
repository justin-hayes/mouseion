//go:build integration

package persistence_test

import (
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/assert"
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

func newOldCopyFixture(t *testing.T) *oldCopyFixture {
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
	library, err := h.store.CreateCalibreLibrary(h.ctx, owner, "Shelf", "old-copy-shelf-"+strings.ReplaceAll(owner, "-", ""), "key-hash")
	require.NoError(t, err)
	_, err = pool.Exec(h.ctx, `
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id, received_at, became_current_at)
VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, $7, $8)`,
		owner, book, strings.Repeat("a", 64), oldCopyCurrentDigest, library.ID, f.revision,
		f.becameCurrent.Add(-time.Hour), f.becameCurrent)
	require.NoError(t, err)
	return f
}

func (f *oldCopyFixture) push(t *testing.T, device, digest string, at time.Time) {
	t.Helper()
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, device, domain.KosyncPush{
		Document: digest, Progress: "p", Percentage: 0.5, Device: "Device", DeviceID: "device",
	}, at))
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
	require.Len(t, devices.Devices, 3)
	assert.Equal(t, "Ereader", devices.Devices[0].Name)
	assert.True(t, devices.Devices[0].LastReportAt.Equal(f.becameCurrent.Add(4*time.Hour)))
	assert.Equal(t, 1, devices.Devices[0].AnotherFileReadSpans)
	assert.Equal(t, "Palma", devices.Devices[1].Name)
	assert.True(t, devices.Devices[1].LastReportAt.Equal(f.becameCurrent.Add(2*time.Hour)))
	assert.Equal(t, 2, devices.Devices[1].AnotherFileReadSpans)
	assert.Equal(t, "Tablet", devices.Devices[2].Name)
	assert.True(t, devices.Devices[2].LastReportAt.Equal(f.becameCurrent.Add(3*time.Hour)))
	assert.Zero(t, devices.Devices[2].AnotherFileReadSpans)
}

func TestBookOldCopyDevicesNeedsACurrentPushedLibraryFileAndAnalysis(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	device := h.SeedDevice(t, owner, "Palma")
	book := h.SeedBook(t, owner, storecontract.BookSeed{Text: &storecontract.BookTextSeed{
		DocumentDigest: oldCopyOldDigest,
		Units:          []storecontract.UnitSeed{{SpineIndex: 0, Title: "One"}},
	}})
	f := &oldCopyFixture{h: h, owner: owner, book: book}
	f.push(t, device, oldCopyOldDigest, time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC))

	t.Run("a Book with no current Library file names no Device", func(t *testing.T) {
		devices, err := h.store.BookOldCopyDevices(h.ctx, owner, book)
		require.NoError(t, err)
		assert.Empty(t, devices.Devices)
	})

	var revision string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `
SELECT r.content_revision_id::text
  FROM book_current_analyses p
  JOIN analysis_runs r ON r.owner_id = p.owner_id AND r.id = p.analysis_run_id
 WHERE p.owner_id = $1 AND p.book_id = $2`, owner, book).Scan(&revision))
	_, err := h.store.Pool().Exec(h.ctx, `
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, content_revision_id, became_current_at, provenance, generator_version)
VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, 'generated', 'classical-epub/1')`,
		owner, book, strings.Repeat("b", 64), oldCopyOldDigest, revision, time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	t.Run("a classical Book with a generated Library file names no Device", func(t *testing.T) {
		devices, err := h.store.BookOldCopyDevices(h.ctx, owner, book)
		require.NoError(t, err)
		assert.Empty(t, devices.Devices)
	})
}

func TestBookOldCopyDevicesWithoutACurrentAnalysisNamesNoDevice(t *testing.T) {
	t.Parallel()
	h := newDirectPostgresHarness(t)
	owner := h.Seeds().Owner()
	device := h.SeedDevice(t, owner, "Palma")
	book := h.SeedBook(t, owner, storecontract.BookSeed{Unanalysed: true, Text: &storecontract.BookTextSeed{
		DocumentDigest: oldCopyOldDigest,
		Units:          []storecontract.UnitSeed{{SpineIndex: 0, Title: "One"}},
	}})
	f := &oldCopyFixture{h: h, owner: owner, book: book}
	f.push(t, device, oldCopyOldDigest, time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC))
	var revision string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `
SELECT current_content_revision_id::text FROM source_materials WHERE owner_id = $1 AND book_id = $2`, owner, book).Scan(&revision))
	library, err := h.store.CreateCalibreLibrary(h.ctx, owner, "Shelf", "no-analysis-shelf", "key-hash")
	require.NoError(t, err)
	_, err = h.store.Pool().Exec(h.ctx, `
INSERT INTO library_files(owner_id, book_id, state, sha256, document_digest, size_bytes, calibre_library_id, content_revision_id, became_current_at)
VALUES ($1, $2, 'current', $3, $4, 10, $5, $6, $7)`,
		owner, book, strings.Repeat("c", 64), oldCopyCurrentDigest, library.ID, revision, time.Date(2026, time.February, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	devices, err := h.store.BookOldCopyDevices(h.ctx, owner, book)
	require.NoError(t, err)
	assert.Empty(t, devices.Devices)
}
