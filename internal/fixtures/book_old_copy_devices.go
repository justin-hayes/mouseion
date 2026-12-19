package fixtures

// Contract status: illustrative. Shared canned state for the browser
// acceptance harness.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureLibraryFile is a Book's current Library file for Book detail's
// old-copy Device notice: when it became current, whether Mouseion generated
// it, and the Document digests the Book's current content revision accepts.
type fixtureLibraryFile struct {
	becameCurrent   time.Time
	generated       bool
	acceptedDigests []string
}

// fixtureOldCopyReport is one progress sync report or Read span linked to a
// Book, with whether the current content revision accepts its digest.
type fixtureOldCopyReport struct {
	deviceID string
	digest   string
	at       time.Time
	accepted bool
}

// fixtureOldCopySpanKey names a Device's Read spans of one Document digest.
type fixtureOldCopySpanKey struct {
	deviceID string
	digest   string
}

// SeedBookCurrentLibraryFile records the owner's Book's current Library file,
// when it became current, whether it is generated, and the Document digests the
// Book's current content revision accepts, for the old-copy Device notice.
func (s *Store) SeedBookCurrentLibraryFile(owner, bookID string, becameCurrent time.Time, generated bool, acceptedDigests ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.libraryFiles == nil {
		s.libraryFiles = map[string]fixtureLibraryFile{}
	}
	s.libraryFiles[fixtureBookKey(owner, bookID)] = fixtureLibraryFile{
		becameCurrent: becameCurrent, generated: generated, acceptedDigests: slices.Clone(acceptedDigests),
	}
}

// BookOldCopyDevices is the owner's Devices whose latest report linked to the
// Book came after its current Library file became current under a Document
// digest the Book's current content revision does not accept, as the Postgres
// store reads them. Counted reports are progress sync pushes (including the
// stored push for a linked digest) and Read spans, the newest of either being
// the Device's latest report. A Book without a pushed current Library file or
// with a generated one names no Device; without a current analysis a named
// Device's another-file count is 0.
func (s *Store) BookOldCopyDevices(_ context.Context, owner, bookID string) (domain.BookOldCopyDevices, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, ok := s.libraryFiles[fixtureBookKey(owner, bookID)]
	if !ok || file.generated {
		return domain.BookOldCopyDevices{}, nil
	}
	generation := s.analysisGenerationLocked(owner, bookID)
	linked := s.oldCopyLinkedDigestsLocked(owner, bookID)
	accepted := make(map[string]bool, len(file.acceptedDigests))
	for _, digest := range file.acceptedDigests {
		accepted[digest] = true
	}
	reports := s.oldCopyReportsLocked(owner, bookID, linked, accepted)
	anotherFile := s.oldCopyAnotherFileCountsLocked(owner, generation, linked)
	return domain.BookOldCopyDevices{Devices: oldCopyNamedDevices(
		file.becameCurrent, reports, s.deviceNames, anotherFile,
	)}, nil
}

// oldCopyNamedDevices picks the Devices whose latest report is an unaccepted
// digest newer than becameCurrent, named and ordered by Device name.
func oldCopyNamedDevices(becameCurrent time.Time, reports []fixtureOldCopyReport, deviceNames map[string]string, anotherFile map[fixtureOldCopySpanKey]int) []domain.BookOldCopyDevice {
	latest := oldCopyLatestReports(reports)
	type line struct {
		deviceID string
		device   domain.BookOldCopyDevice
	}
	var lines []line
	for deviceID, report := range latest {
		if report.accepted || !report.at.After(becameCurrent) {
			continue
		}
		name := deviceNames[deviceID]
		if name == "" {
			continue
		}
		lines = append(lines, line{deviceID: deviceID, device: domain.BookOldCopyDevice{
			Name:                 name,
			LastReportAt:         report.at,
			AnotherFileReadSpans: anotherFile[fixtureOldCopySpanKey{deviceID: deviceID, digest: report.digest}],
		}})
	}
	slices.SortFunc(lines, func(a, b line) int {
		if c := strings.Compare(a.device.Name, b.device.Name); c != 0 {
			return c
		}
		return strings.Compare(a.deviceID, b.deviceID)
	})
	devices := make([]domain.BookOldCopyDevice, 0, len(lines))
	for _, ledger := range lines {
		devices = append(devices, ledger.device)
	}
	return devices
}

// oldCopyLatestReports returns each Device's latest report: the newest time,
// an accepted digest over an unaccepted one on a tie, and a higher digest on a
// further tie, as the Postgres read orders them.
func oldCopyLatestReports(reports []fixtureOldCopyReport) map[string]fixtureOldCopyReport {
	latest := map[string]fixtureOldCopyReport{}
	for _, report := range reports {
		current, ok := latest[report.deviceID]
		if !ok || oldCopyReportAfter(report, current) {
			latest[report.deviceID] = report
		}
	}
	return latest
}

// oldCopyReportAfter reports whether a sorts after b as a Device's latest
// report.
func oldCopyReportAfter(a, b fixtureOldCopyReport) bool {
	if !a.at.Equal(b.at) {
		return a.at.After(b.at)
	}
	if a.accepted != b.accepted {
		return a.accepted
	}
	return a.digest > b.digest
}

// oldCopyLinkedDigestsLocked is the Document digests linked to the Book.
// Callers hold s.mu.
func (s *Store) oldCopyLinkedDigestsLocked(owner, bookID string) map[string]bool {
	linked := map[string]bool{}
	for _, link := range s.documentLinks {
		if link.owner == owner && link.bookID == bookID {
			linked[link.digest] = true
		}
	}
	return linked
}

// oldCopyReportsLocked is the Book's progress sync reports, stored progress
// pushes and Read spans whose digest is linked to the Book. Callers hold s.mu.
func (s *Store) oldCopyReportsLocked(owner, bookID string, linked, accepted map[string]bool) []fixtureOldCopyReport {
	var reports []fixtureOldCopyReport
	for _, report := range s.positionReports {
		if report.owner != owner || report.bookID != bookID || report.source != domain.PositionSourceProgressSync ||
			report.deviceRef == "" || !linked[report.digest] {
			continue
		}
		reports = append(reports, fixtureOldCopyReport{
			deviceID: report.deviceRef, digest: report.digest, at: report.recordedAt, accepted: accepted[report.digest],
		})
	}
	for key, doc := range s.kosyncProgress {
		if key.owner != owner || !doc.pushed() || doc.deviceRef == "" || !linked[key.document] {
			continue
		}
		reports = append(reports, fixtureOldCopyReport{
			deviceID: doc.deviceRef, digest: key.document, at: doc.progress.PushedAt, accepted: accepted[key.document],
		})
	}
	for _, stored := range s.readSpans {
		if stored.owner != owner || stored.deviceID == "" || !linked[stored.span.Digest] {
			continue
		}
		reports = append(reports, fixtureOldCopyReport{
			deviceID: stored.deviceID, digest: stored.span.Digest, at: stored.received, accepted: accepted[stored.span.Digest],
		})
	}
	return reports
}

// oldCopyAnotherFileCountsLocked counts each Device's Read spans of each
// Document digest unplaced as another file in the current analysis, as
// BookReadSpans counts them. Callers hold s.mu.
func (s *Store) oldCopyAnotherFileCountsLocked(owner string, generation int, linked map[string]bool) map[fixtureOldCopySpanKey]int {
	counts := map[fixtureOldCopySpanKey]int{}
	if generation == 0 {
		return counts
	}
	placed := map[string]bool{}
	for _, placement := range s.readSpanPlacements {
		if placement.analysis == generation && placement.reason == "" {
			placed[placement.spanID] = true
		}
	}
	for _, placement := range s.readSpanPlacements {
		if placement.reason != domain.ReadSpanAnotherFile {
			continue
		}
		if !s.countsUnplacedLocked(owner, placement, generation, linked, placed) {
			continue
		}
		span, ok := s.readSpanLocked(owner, placement.spanID)
		if !ok {
			continue
		}
		counts[fixtureOldCopySpanKey{deviceID: span.deviceID, digest: span.span.Digest}]++
	}
	return counts
}
