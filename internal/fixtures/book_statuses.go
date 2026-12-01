package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureBookStatusReport is one stored Book status report, the Device that
// sent it and when the server received it.
type fixtureBookStatusReport struct {
	id              string
	owner, deviceID string
	digest          string
	status          domain.BookStatus
	statusDate      time.Time
	observedAt      time.Time
	backfill        bool
	received        time.Time
}

// nextBookStatusReportID names a new Book status report. Callers hold s.mu.
func (s *Store) nextBookStatusReportID() string {
	return "book-status-report-" + strconv.Itoa(len(s.bookStatusReports)+1)
}

// RecordBookStatuses stores the batch's Book status reports as the Postgres
// store does: one report per owner, Device, digest, status, status date and
// observed time, the rest duplicates. The batch's documents are registered
// first, so a document seen only through its status is listed as Unlinked.
//
// A live Finished report for a digest linked to a Book in Reading records a
// Reading completion with the effects Finish has today, unless the Device's
// latest report for the digest was already Finished. A Book whose status goes
// back to reading and is finished again records a second completion.
//
// A backfill Finished report records a completion dated noon UTC on its status
// date, with the same effects, when the Book has no completion on or after that
// date; the batch's backfill reports are applied after the batch is stored,
// oldest status date first. A backfill report of another status, an unlinked
// digest and a Book outside Reading record nothing here; an unlinked digest's
// backfill reports are applied when it links.
func (s *Store) RecordBookStatuses(_ context.Context, owner, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordBookStatusesLocked(owner, deviceID, batch, at), nil
}

func (s *Store) recordBookStatusesLocked(owner, deviceID string, batch domain.BookStatusBatch, at time.Time) domain.BookStatusReceipt {
	for _, document := range batch.PluginDocuments() {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.BookStatusReceipt
	var backfillDigests []string
	for _, report := range batch.Statuses {
		statusDate, err := time.Parse(time.DateOnly, report.StatusDate)
		if err != nil {
			continue
		}
		if s.hasBookStatusReportLocked(owner, deviceID, report, statusDate) {
			receipt.Duplicates++
			continue
		}
		stored := fixtureBookStatusReport{
			id: s.nextBookStatusReportID(), owner: owner, deviceID: deviceID, digest: report.Digest,
			status: report.Status, statusDate: statusDate, observedAt: report.ObservedAt, backfill: report.Backfill, received: at,
		}
		s.bookStatusReports = append(s.bookStatusReports, stored)
		receipt.Accepted++
		if report.Backfill {
			if report.Status == domain.BookStatusComplete && !slices.Contains(backfillDigests, report.Digest) {
				backfillDigests = append(backfillDigests, report.Digest)
			}
			continue
		}
		if report.Status == domain.BookStatusComplete {
			s.applyBookStatusCompletionLocked(stored)
		}
	}
	for _, digest := range backfillDigests {
		s.applyStoredBackfillBookStatusesLocked(owner, digest)
	}
	return receipt
}

func (s *Store) hasBookStatusReportLocked(owner, deviceID string, report domain.BookStatusReport, statusDate time.Time) bool {
	for _, stored := range s.bookStatusReports {
		if stored.owner == owner && stored.deviceID == deviceID && stored.digest == report.Digest &&
			stored.status == report.Status && stored.statusDate.Equal(statusDate) && stored.observedAt.Equal(report.ObservedAt) {
			return true
		}
	}
	return false
}

// previousBookStatusLocked is the Device's latest report for the digest before
// observedAt, so a re-sent status can be told from a reread.
func (s *Store) previousBookStatusLocked(owner, deviceID, digest string, observedAt time.Time) (fixtureBookStatusReport, bool) {
	var latest fixtureBookStatusReport
	found := false
	for _, stored := range s.bookStatusReports {
		if stored.owner != owner || stored.deviceID != deviceID || stored.digest != digest || !stored.observedAt.Before(observedAt) {
			continue
		}
		if !found || stored.observedAt.After(latest.observedAt) {
			latest, found = stored, true
		}
	}
	return latest, found
}

// applyBookStatusCompletionLocked records the completion a live Finished report
// produces, in the same steps as the Postgres transaction: insert the
// completion, set the Inbox disposition and clear the Current reading role.
func (s *Store) applyBookStatusCompletionLocked(report fixtureBookStatusReport) {
	bookID, linked := s.linkedBookLocked(report.owner, report.digest)
	if !linked {
		return
	}
	book, inReading := s.bookInReadingLocked(report.owner, bookID)
	if !inReading {
		return
	}
	if previous, ok := s.previousBookStatusLocked(report.owner, report.deviceID, report.digest, report.observedAt); ok &&
		previous.status == domain.BookStatusComplete {
		return
	}
	s.recordDeviceCompletionLocked(report, bookID, book, domain.BookStatusCompletionTime(report.statusDate, report.observedAt))
}

// ApplyBackfillBookStatuses applies the backfill Finished reports stored before
// the backfill rule existed: every such report no completion names yet, oldest
// status date first, and reports how many completions it recorded. Running it
// again records nothing, because a completion names the report that produced
// it.
func (s *Store) ApplyBackfillBookStatuses(_ context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var pending []fixtureBookStatusReport
	for _, report := range s.bookStatusReports {
		if s.unappliedBackfillReportLocked(report) {
			pending = append(pending, report)
		}
	}
	sortBackfillReports(pending)
	applied := 0
	for _, report := range pending {
		if s.applyBackfillBookStatusCompletionLocked(report) {
			applied++
		}
	}
	return applied, nil
}

// applyStoredBackfillBookStatusesLocked applies the owner's digest's stored
// backfill Finished reports with no completion yet, oldest status date first.
// Callers hold s.mu.
func (s *Store) applyStoredBackfillBookStatusesLocked(owner, digest string) {
	var pending []fixtureBookStatusReport
	for _, report := range s.bookStatusReports {
		if report.owner == owner && report.digest == digest && s.unappliedBackfillReportLocked(report) {
			pending = append(pending, report)
		}
	}
	sortBackfillReports(pending)
	for _, report := range pending {
		s.applyBackfillBookStatusCompletionLocked(report)
	}
}

// unappliedBackfillReportLocked reports whether report is a backfill Finished
// report whose completion the fixture has not recorded.
func (s *Store) unappliedBackfillReportLocked(report fixtureBookStatusReport) bool {
	return report.backfill && report.status == domain.BookStatusComplete && !s.appliedBookStatusReports[report.id]
}

// sortBackfillReports orders reports as the Postgres queries do: oldest status
// date first, then when the plugin saw the change, then the report ID.
func sortBackfillReports(reports []fixtureBookStatusReport) {
	slices.SortFunc(reports, func(left, right fixtureBookStatusReport) int {
		if !left.statusDate.Equal(right.statusDate) {
			if left.statusDate.Before(right.statusDate) {
				return -1
			}
			return 1
		}
		if !left.observedAt.Equal(right.observedAt) {
			if left.observedAt.Before(right.observedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(left.id, right.id)
	})
}

// applyBackfillBookStatusCompletionLocked records the completion one stored
// backfill Finished report produces: noon UTC on its status date, with Finish's
// effects. It records nothing when the digest is not linked to a Book in
// Reading, the Book has no Book language, or the Book already has a completion
// on or after the status date. It reports whether it recorded a completion.
func (s *Store) applyBackfillBookStatusCompletionLocked(report fixtureBookStatusReport) bool {
	bookID, linked := s.linkedBookLocked(report.owner, report.digest)
	if !linked {
		return false
	}
	book, inReading := s.bookInReadingLocked(report.owner, bookID)
	if !inReading {
		return false
	}
	if s.bookHasCompletionOnOrAfterDateLocked(report.owner, bookID, report.statusDate) {
		return false
	}
	return s.recordDeviceCompletionLocked(report, bookID, book, domain.BookStatusBackfillCompletionTime(report.statusDate))
}

// recordDeviceCompletionLocked records the completion a stored report produces,
// in the same steps as the Postgres transaction, and marks the report applied.
// Callers hold s.mu.
func (s *Store) recordDeviceCompletionLocked(report fixtureBookStatusReport, bookID string, book domain.MyBook, completedAt time.Time) bool {
	language := normalizeFixtureLanguage(book.Book.LanguageTag)
	if language == "" {
		return false
	}
	s.readingHistory[fixtureReadingHistoryKey(report.owner, language, len(s.readingHistory))] = domain.ReadingCompletion{
		OwnerID: report.owner, Language: language, BookID: bookID,
		CompletedAt: completedAt,
		Source:      domain.ReadingCompletionDevice, DeviceID: report.deviceID,
	}
	s.appliedBookStatusReports[report.id] = true
	s.dispositions[fixtureDispositionKey(report.owner, bookID)] = domain.BookDispositionInbox
	key := fixtureGoalKey(report.owner, language)
	if current, ok := s.currentReadings[key]; ok && current.BookID == bookID {
		delete(s.currentReadings, key)
	}
	return true
}

// bookHasCompletionOnOrAfterDateLocked reports whether the Book has a
// completion on or after the status date, compared by UTC calendar day as the
// Postgres query compares them. Callers hold s.mu.
func (s *Store) bookHasCompletionOnOrAfterDateLocked(owner, bookID string, statusDate time.Time) bool {
	onOrAfter := func(completedAt time.Time) bool {
		completed := completedAt.UTC()
		return !completed.Truncate(24 * time.Hour).Before(statusDate.UTC().Truncate(24 * time.Hour))
	}
	if imported, ok := s.importedHistory[fixtureDispositionKey(owner, bookID)]; ok && onOrAfter(imported.CompletedAt) {
		return true
	}
	for _, completion := range s.readingHistory {
		if completion.OwnerID == owner && completion.BookID == bookID && onOrAfter(completion.CompletedAt) {
			return true
		}
	}
	return false
}

// SeedStoredBookStatusReport stores one Book status report as the first reporter
// did, without applying the backfill rule, so a scenario can prove the startup
// catch-up applies reports stored before the rule existed.
func (s *Store) SeedStoredBookStatusReport(owner, deviceID string, report domain.BookStatusReport) {
	s.mu.Lock()
	defer s.mu.Unlock()
	statusDate, err := time.Parse(time.DateOnly, report.StatusDate)
	if err != nil {
		return
	}
	s.bookStatusReports = append(s.bookStatusReports, fixtureBookStatusReport{
		id: s.nextBookStatusReportID(), owner: owner, deviceID: deviceID, digest: report.Digest,
		status: report.Status, statusDate: statusDate, observedAt: report.ObservedAt, backfill: report.Backfill, received: report.ObservedAt,
	})
}

// bookInReadingLocked is the Book when it has a persisted disposition and
// active My Books membership, the condition the Postgres link query applies.
func (s *Store) bookInReadingLocked(owner, bookID string) (domain.MyBook, bool) {
	key := fixtureDispositionKey(owner, bookID)
	if _, persisted := s.dispositions[key]; !persisted {
		return domain.MyBook{}, false
	}
	for _, book := range s.myBooksForOwner(owner) {
		if book.Book.ID == bookID {
			return book, true
		}
	}
	return domain.MyBook{}, false
}

// SeedBookDeviceCompletion links the digest to the Book and records a Finished
// Book status from a Device named deviceName, for browser scenarios. It goes
// through the recording path a real report takes, so the completion and the
// Device name a learner sees come from the same code.
func (s *Store) SeedBookDeviceCompletion(owner, bookID, digest, deviceID, deviceName, statusDate string, observedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, observedAt)
	s.recordBookStatusesLocked(owner, deviceID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Fixture Book", Authors: "Fixture Author"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusComplete, StatusDate: statusDate, ObservedAt: observedAt,
		}},
	}, observedAt)
}
