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
	at       time.Time
	accepted bool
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
// store reads them. Counted reports are progress sync pushes and Read spans,
// the newest of either being the Device's latest report. A Book without a
// current analysis or a pushed current Library file names no Device.
func (s *Store) BookOldCopyDevices(_ context.Context, owner, bookID string) (domain.BookOldCopyDevices, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	file, ok := s.libraryFiles[fixtureBookKey(owner, bookID)]
	if !ok || file.generated {
		return domain.BookOldCopyDevices{}, nil
	}
	generation := s.analysisGenerationLocked(owner, bookID)
	if generation == 0 {
		return domain.BookOldCopyDevices{}, nil
	}
	linked := s.oldCopyLinkedDigestsLocked(owner, bookID)
	accepted := make(map[string]bool, len(file.acceptedDigests))
	for _, digest := range file.acceptedDigests {
		accepted[digest] = true
	}
	reports := s.oldCopyReportsLocked(owner, bookID, linked, accepted)
	latest, latestAccepted, old := oldCopyReportTimes(reports)
	anotherFile := s.oldCopyAnotherFileCountsLocked(owner, generation, linked)
	return domain.BookOldCopyDevices{Devices: oldCopyNamedDevices(
		file.becameCurrent, latest, latestAccepted, old, s.deviceNames, anotherFile,
	)}, nil
}

// oldCopyNamedDevices picks the Devices whose latest report is an unaccepted
// digest newer than becameCurrent, named and ordered by Device name.
func oldCopyNamedDevices(becameCurrent time.Time, latest, latestAccepted, old map[string]time.Time, deviceNames map[string]string, anotherFile map[string]int) []domain.BookOldCopyDevice {
	type line struct {
		deviceID string
		device   domain.BookOldCopyDevice
	}
	var lines []line
	for deviceID, oldAt := range old {
		latestAt := latest[deviceID]
		if !oldAt.Equal(latestAt) || !oldAt.After(becameCurrent) {
			continue
		}
		if acceptedAt, ok := latestAccepted[deviceID]; ok && !acceptedAt.Before(latestAt) {
			continue
		}
		name := deviceNames[deviceID]
		if name == "" {
			continue
		}
		lines = append(lines, line{deviceID: deviceID, device: domain.BookOldCopyDevice{
			Name: name, LastReportAt: oldAt, AnotherFileReadSpans: anotherFile[deviceID],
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

// oldCopyReportsLocked is the Book's progress sync reports and Read spans whose
// digest is linked to the Book. Callers hold s.mu.
func (s *Store) oldCopyReportsLocked(owner, bookID string, linked, accepted map[string]bool) []fixtureOldCopyReport {
	var reports []fixtureOldCopyReport
	for _, report := range s.positionReports {
		if report.owner != owner || report.bookID != bookID || report.source != domain.PositionSourceProgressSync ||
			report.deviceRef == "" || !linked[report.digest] {
			continue
		}
		reports = append(reports, fixtureOldCopyReport{
			deviceID: report.deviceRef, at: report.recordedAt, accepted: accepted[report.digest],
		})
	}
	for _, stored := range s.readSpans {
		if stored.owner != owner || stored.deviceID == "" || !linked[stored.span.Digest] {
			continue
		}
		reports = append(reports, fixtureOldCopyReport{
			deviceID: stored.deviceID, at: stored.received, accepted: accepted[stored.span.Digest],
		})
	}
	return reports
}

// oldCopyReportTimes returns, per Device, the latest report time, the latest
// accepted report time and the latest unaccepted report time.
func oldCopyReportTimes(reports []fixtureOldCopyReport) (latest, latestAccepted, old map[string]time.Time) {
	latest, latestAccepted, old = map[string]time.Time{}, map[string]time.Time{}, map[string]time.Time{}
	for _, report := range reports {
		updateLatestTime(latest, report.deviceID, report.at)
		if report.accepted {
			updateLatestTime(latestAccepted, report.deviceID, report.at)
			continue
		}
		updateLatestTime(old, report.deviceID, report.at)
	}
	return latest, latestAccepted, old
}

// updateLatestTime keeps the newest time for a Device in times.
func updateLatestTime(times map[string]time.Time, deviceID string, at time.Time) {
	if current, ok := times[deviceID]; !ok || at.After(current) {
		times[deviceID] = at
	}
}

// oldCopyAnotherFileCountsLocked counts each Device's Read spans unplaced as
// another file in the current analysis, as BookReadSpans counts them. Callers
// hold s.mu.
func (s *Store) oldCopyAnotherFileCountsLocked(owner string, generation int, linked map[string]bool) map[string]int {
	placed := map[string]bool{}
	for _, placement := range s.readSpanPlacements {
		if placement.analysis == generation && placement.reason == "" {
			placed[placement.spanID] = true
		}
	}
	counts := map[string]int{}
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
		counts[span.deviceID]++
	}
	return counts
}
