package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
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
// latest report for the digest was already Finished. A later Reading or On hold
// report withdraws that Device's most recent completion for the Book, returning
// the Book to To Read when none remain; the Current reading role is not
// restored. A backfill report, an unlinked digest and a Book outside Reading
// record nothing.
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
		switch {
		case report.Status == domain.BookStatusComplete && !report.Backfill:
			s.applyBookStatusCompletionLocked(stored)
		case report.Status == domain.BookStatusReading || report.Status == domain.BookStatusAbandoned:
			s.withdrawBookStatusCompletionLocked(stored)
		}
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
	language := normalizeFixtureLanguage(book.Book.LanguageTag)
	if language == "" {
		return
	}
	s.readingHistory[s.nextReadingHistoryKeyLocked(report.owner, language)] = domain.ReadingCompletion{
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

// withdrawBookStatusCompletionLocked takes back the completion a Finished
// report from the same Device recorded for the Book the digest is linked to, as
// the Postgres store does: only that Device's most recent Device completion
// goes, and a Book left with no completion at all returns to To Read. The
// Current reading role is not restored.
func (s *Store) withdrawBookStatusCompletionLocked(report fixtureBookStatusReport) {
	bookID, linked := s.linkedBookLocked(report.owner, report.digest)
	if !linked {
		return
	}
	key, found := s.latestDeviceCompletionKeyLocked(report.owner, bookID, report.deviceID)
	if !found {
		return
	}
	delete(s.readingHistory, key)
	if s.fixtureBookHasHistoryLocked(report.owner, bookID) {
		return
	}
	s.dispositions[fixtureDispositionKey(report.owner, bookID)] = domain.BookDispositionToRead
}

// latestDeviceCompletionKeyLocked is the key of the Device's most recent
// completion for the Book, ordered as the Postgres query orders them. Two
// completions of the same time keep a stable order by key, since a fixture
// completion has no id Postgres would order by.
func (s *Store) latestDeviceCompletionKeyLocked(owner, bookID, deviceID string) (string, bool) {
	var latestKey string
	var latest domain.ReadingCompletion
	found := false
	for key, completion := range s.readingHistory {
		if completion.OwnerID != owner || completion.BookID != bookID || completion.DeviceID != deviceID ||
			completion.Source != domain.ReadingCompletionDevice {
			continue
		}
		if !found || completion.CompletedAt.After(latest.CompletedAt) ||
			(completion.CompletedAt.Equal(latest.CompletedAt) && key > latestKey) {
			latestKey, latest, found = key, completion, true
		}
	}
	return latestKey, found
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
