package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"cmp"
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
// latest report for the digest was already Finished or already took Finished
// back. A Book whose status goes back to reading and is finished again records a
// second completion. A Reading or On hold report withdraws that Device's most
// recent completion for the Book only when it was observed after the Finished
// report and its status date is within one day of that report's, so a mistaken
// tap leaves no completion and a later reread keeps it; a Book left with no
// completion returns to To Read and the Current reading role is not restored.
//
// A backfill Finished report records a completion dated noon UTC on its status
// date, with the same effects, when the Book has no completion on or after that
// date; the batch's received backfill reports are applied after it is stored,
// oldest status date first. A backfill report of another status, an unlinked
// digest and a Book outside Reading record nothing here; a report stored while
// its digest was unlinked is applied when the digest links. A report is applied
// at most once, so relinking never replays one.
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
	var receivedBackfill []fixtureBookStatusReport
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
			if report.Status == domain.BookStatusComplete {
				receivedBackfill = append(receivedBackfill, stored)
			}
			continue
		}
		s.applyStoredReportIfLinkedLocked(stored)
	}
	// Apply only the backfill reports this batch received, oldest status date
	// first. A report whose digest is still unlinked stays unapplied for the
	// link, and a report held while its Book was outside Reading stays held.
	sortBackfillReports(receivedBackfill)
	for _, report := range receivedBackfill {
		s.applyStoredReportIfLinkedLocked(report)
	}
	return receipt
}

// applyStoredReportIfLinkedLocked applies the report when its digest is linked
// to a Book; an unlinked digest waits for the link to apply it. Callers hold
// s.mu.
func (s *Store) applyStoredReportIfLinkedLocked(report fixtureBookStatusReport) {
	if s.reportLinkedLocked(report) {
		s.applyBookStatusReportLocked(report)
	}
}

// applyBookStatusReportLocked applies one stored report to the Book its digest
// is linked to: a live Finished report records a Device completion, a live
// Reading or On hold report withdraws that Device's most recent one, and a
// backfill Finished report records a completion dated noon UTC on its status
// date unless the Book already has a completion on or after it. Live recording
// and a link that applies the digest's stored reports both go through it, so
// the withdrawal and backfill rules apply whichever stored the report. Callers
// hold s.mu.
func (s *Store) applyBookStatusReportLocked(report fixtureBookStatusReport) {
	switch {
	case report.backfill:
		if report.status == domain.BookStatusComplete {
			s.applyBackfillBookStatusCompletionLocked(report)
		}
	case report.status == domain.BookStatusComplete:
		s.applyBookStatusCompletionLocked(report)
	case report.status == domain.BookStatusReading || report.status == domain.BookStatusAbandoned:
		s.withdrawBookStatusCompletionLocked(report)
	}
	// The report has been considered against its linked Book, so no later link
	// applies it again.
	s.appliedBookStatusReports[report.id] = true
}

// reportLinkedLocked reports whether the report's digest is linked to any Book.
// Callers hold s.mu.
func (s *Store) reportLinkedLocked(report fixtureBookStatusReport) bool {
	_, linked := s.linkedBookLocked(report.owner, report.digest)
	return linked
}

// applyStoredBookStatusesLocked applies the owner's stored Book status reports
// of the digest that were never applied to the Book a new link just joined,
// oldest first, so a status the plugin reported before the link takes effect
// when the learner links it. Each live report goes through the same rule as a
// newly arrived one and is then marked applied, so an unlink and relink can
// never replay it; the digest's stored backfill Finished reports follow, oldest
// status date first. Callers hold s.mu.
func (s *Store) applyStoredBookStatusesLocked(owner, digest string) {
	var live []fixtureBookStatusReport
	for _, stored := range s.bookStatusReports {
		if stored.owner == owner && stored.digest == digest && !stored.backfill && !s.appliedBookStatusReports[stored.id] {
			live = append(live, stored)
		}
	}
	// Observed time is the order the statuses changed, and the received time
	// breaks a tie; the stable sort keeps reports received together in the
	// order they were stored.
	slices.SortStableFunc(live, func(left, right fixtureBookStatusReport) int {
		return cmp.Or(left.observedAt.Compare(right.observedAt), left.received.Compare(right.received))
	})
	for _, stored := range live {
		s.applyBookStatusReportLocked(stored)
	}
	s.applyStoredBackfillBookStatusesLocked(owner, digest)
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
	if s.deviceTookFinishedBackLocked(report) {
		// The learner marked the Book reading or On hold after this Finished
		// report was noticed, so it is a late report of a status already taken
		// back, not a new completion.
		return
	}
	s.recordDeviceCompletionLocked(report, bookID, book, domain.BookStatusCompletionTime(report.statusDate, report.observedAt))
}

// deviceTookFinishedBackLocked reports whether the Device reported the digest as
// Reading or On hold after this Finished report was observed and within one day
// of its status date. Callers hold s.mu.
func (s *Store) deviceTookFinishedBackLocked(report fixtureBookStatusReport) bool {
	for _, stored := range s.bookStatusReports {
		if stored.owner != report.owner || stored.deviceID != report.deviceID || stored.digest != report.digest {
			continue
		}
		if stored.status != domain.BookStatusReading && stored.status != domain.BookStatusAbandoned {
			continue
		}
		if stored.observedAt.After(report.observedAt) && withinOneDay(stored.statusDate, report.statusDate) {
			return true
		}
	}
	return false
}

// applyStoredBackfillBookStatusesLocked applies the owner's digest's stored
// backfill Finished reports that were never applied, oldest status date first.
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
		s.applyBookStatusReportLocked(report)
	}
}

// unappliedBackfillReportLocked reports whether report is a backfill Finished
// report the fixture has not applied.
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
// on or after the status date.
func (s *Store) applyBackfillBookStatusCompletionLocked(report fixtureBookStatusReport) {
	bookID, linked := s.linkedBookLocked(report.owner, report.digest)
	if !linked {
		return
	}
	book, inReading := s.bookInReadingLocked(report.owner, bookID)
	if !inReading {
		return
	}
	if s.bookHasCompletionOnOrAfterDateLocked(report.owner, bookID, report.statusDate) {
		return
	}
	s.recordDeviceCompletionLocked(report, bookID, book, domain.BookStatusBackfillCompletionTime(report.statusDate))
}

// recordDeviceCompletionLocked records the completion a stored report produces,
// in the same steps as the Postgres transaction, and remembers the report that
// produced it. Callers hold s.mu.
func (s *Store) recordDeviceCompletionLocked(report fixtureBookStatusReport, bookID string, book domain.MyBook, completedAt time.Time) {
	language := normalizeFixtureLanguage(book.Book.LanguageTag)
	if language == "" {
		return
	}
	key := s.nextReadingHistoryKeyLocked(report.owner, language)
	s.readingHistory[key] = domain.ReadingCompletion{
		OwnerID: report.owner, Language: language, BookID: bookID,
		CompletedAt: completedAt,
		Source:      domain.ReadingCompletionDevice, DeviceID: report.deviceID,
	}
	s.completionReports[key] = report.id
	s.dispositions[fixtureDispositionKey(report.owner, bookID)] = domain.BookDispositionInbox
	goal := fixtureGoalKey(report.owner, language)
	if current, ok := s.currentReadings[goal]; ok && current.BookID == bookID {
		delete(s.currentReadings, goal)
	}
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

// withdrawBookStatusCompletionLocked takes back the completion a Finished
// report from the same Device recorded for the Book the digest is linked to, as
// the Postgres store does: only that Device's most recent completion whose
// report was observed before this report goes, and only when the report's
// status date is within one day of the Finished report's. A Book left with no
// completion at all returns to To Read. The Current reading role is not
// restored.
func (s *Store) withdrawBookStatusCompletionLocked(report fixtureBookStatusReport) {
	bookID, linked := s.linkedBookLocked(report.owner, report.digest)
	if !linked {
		return
	}
	if _, inReading := s.bookInReadingLocked(report.owner, bookID); !inReading {
		// A Book outside Reading records nothing, so a status taken back there
		// leaves its completion alone.
		return
	}
	key, finished, found := s.latestDeviceCompletionLocked(report.owner, bookID, report.deviceID, report.observedAt)
	if !found {
		return
	}
	if !withinOneDay(report.statusDate, finished.statusDate) {
		// Marking the Book reading or On hold long after finishing is a reread:
		// the completion stays and finishing again adds a second one.
		return
	}
	delete(s.readingHistory, key)
	delete(s.completionReports, key)
	if s.fixtureBookHasHistoryLocked(report.owner, bookID) {
		return
	}
	s.dispositions[fixtureDispositionKey(report.owner, bookID)] = domain.BookDispositionToRead
}

// latestDeviceCompletionLocked is the key and producing report of the Device's
// most recent completion for the Book whose report was observed before
// observedAt, ordered as the Postgres query orders them. A report takes back
// only a completion it was observed after, so arrival order does not matter.
// Two completions of the same time keep a stable order by key, since a fixture
// completion has no id Postgres would order by. Callers hold s.mu.
func (s *Store) latestDeviceCompletionLocked(owner, bookID, deviceID string, observedAt time.Time) (string, fixtureBookStatusReport, bool) {
	var latestKey string
	var latest domain.ReadingCompletion
	var latestReport fixtureBookStatusReport
	found := false
	for key, completion := range s.readingHistory {
		if completion.OwnerID != owner || completion.BookID != bookID || completion.DeviceID != deviceID ||
			completion.Source != domain.ReadingCompletionDevice {
			continue
		}
		report, ok := s.completionReportLocked(key)
		if !ok || !report.observedAt.Before(observedAt) {
			continue
		}
		if !found || completion.CompletedAt.After(latest.CompletedAt) ||
			(completion.CompletedAt.Equal(latest.CompletedAt) && key > latestKey) {
			latestKey, latest, latestReport, found = key, completion, report, true
		}
	}
	return latestKey, latestReport, found
}

// completionReportLocked is the Book status report a Reading completion names,
// and whether the fixture recorded one. Callers hold s.mu.
func (s *Store) completionReportLocked(key string) (fixtureBookStatusReport, bool) {
	id, recorded := s.completionReports[key]
	if !recorded {
		return fixtureBookStatusReport{}, false
	}
	for _, report := range s.bookStatusReports {
		if report.id == id {
			return report, true
		}
	}
	return fixtureBookStatusReport{}, false
}

// withinOneDay reports whether two calendar dates are at most one day apart:
// the window in which taking Finished back is a mistaken tap rather than a
// reread.
func withinOneDay(left, right time.Time) bool {
	diff := left.Sub(right)
	return diff >= -24*time.Hour && diff <= 24*time.Hour
}

// bookInReadingLocked is the Book when it has active My Books membership: only
// membership keeps a Book in Reading (ADR 0153).
func (s *Store) bookInReadingLocked(owner, bookID string) (domain.MyBook, bool) {
	if !s.fixtureBookActiveLocked(owner, bookID) {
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

// SeedBookStatus links the Document digest to the Book and records one live Book
// status from a Device, for browser scenarios. It goes through the recording
// path a real report takes, so the bucket and the Current reading come from the
// same projection the server uses.
func (s *Store) SeedBookStatus(owner, bookID, digest, deviceID, statusDate string, status domain.BookStatus, observedAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, observedAt)
	s.recordBookStatusesLocked(owner, deviceID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Fixture Book", Authors: "Fixture Author"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: status, StatusDate: statusDate, ObservedAt: observedAt,
		}},
	}, observedAt)
}
