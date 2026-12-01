package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"cmp"
	"context"
	"slices"
	"strconv"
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
// back to reading and is finished again records a second completion. A backfill
// report, an unlinked digest and a Book outside Reading record nothing.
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
		s.applyBookStatusReportLocked(stored)
	}
	return receipt
}

// applyBookStatusReportLocked applies one stored report to the Book its digest
// is linked to, with the same effects a newly arrived one has: a live Finished
// report records a Device completion, and a backfill report records nothing
// yet. Live recording and a link that applies the digest's stored reports both
// go through it, so a later ticket's Reading/On hold withdrawal and backfill
// rule belong here and apply whichever stored the report. Callers hold s.mu.
func (s *Store) applyBookStatusReportLocked(report fixtureBookStatusReport) {
	switch {
	case report.status == domain.BookStatusComplete && !report.backfill:
		s.applyBookStatusCompletionLocked(report)
	}
}

// applyStoredBookStatusesLocked applies the owner's stored Book status reports
// of the digest to the Book a new link just joined, oldest first, so a status
// the plugin reported before the link takes effect when the learner links it.
// Each report goes through the same rule as a live report. Callers hold s.mu.
func (s *Store) applyStoredBookStatusesLocked(owner, digest string) {
	var reports []fixtureBookStatusReport
	for _, stored := range s.bookStatusReports {
		if stored.owner == owner && stored.digest == digest {
			reports = append(reports, stored)
		}
	}
	// Observed time is the order the statuses changed, and the received time
	// breaks a tie; the stable sort keeps reports received together in the
	// order they were stored.
	slices.SortStableFunc(reports, func(left, right fixtureBookStatusReport) int {
		return cmp.Or(left.observedAt.Compare(right.observedAt), left.received.Compare(right.received))
	})
	for _, stored := range reports {
		s.applyBookStatusReportLocked(stored)
	}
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
	language := normalizeFixtureLanguage(book.Book.LanguageTag)
	if language == "" {
		return
	}
	s.readingHistory[fixtureReadingHistoryKey(report.owner, language, len(s.readingHistory))] = domain.ReadingCompletion{
		OwnerID: report.owner, Language: language, BookID: bookID,
		CompletedAt: domain.BookStatusCompletionTime(report.statusDate, report.observedAt),
		Source:      domain.ReadingCompletionDevice, DeviceID: report.deviceID,
	}
	s.dispositions[fixtureDispositionKey(report.owner, bookID)] = domain.BookDispositionInbox
	key := fixtureGoalKey(report.owner, language)
	if current, ok := s.currentReadings[key]; ok && current.BookID == bookID {
		delete(s.currentReadings, key)
	}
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
