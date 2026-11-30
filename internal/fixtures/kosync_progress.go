package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// kosyncKey names one owner's progress for a Document digest.
type kosyncKey struct{ owner, document string }

// fixtureKosyncDocument is the last push for a Document digest and the Device
// that sent it.
type fixtureKosyncDocument struct {
	progress  domain.KosyncProgress
	deviceRef string
	// metadata is the title, authors and filename the pushes sent; a push that
	// sent none of a field keeps its stored value.
	metadata domain.KosyncMetadata
	// dismissed is set when the learner dismissed the Unlinked document; a push
	// never links a dismissed digest.
	dismissed bool
}

// pushed is true once a push stored progress; a document only the KOReader
// plugin registered has none.
func (d fixtureKosyncDocument) pushed() bool { return !d.progress.PushedAt.IsZero() }

// RecordKosyncPush stores a push as the owner's last progress for its Document
// digest. Last write wins, as in the Postgres store. The push then reaches the
// Book the digest is linked to as a report; an unlinked digest that exactly one
// of the owner's Books carries is linked to it first.
func (s *Store) RecordKosyncPush(_ context.Context, owner, deviceID string, push domain.KosyncPush, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordKosyncPushLocked(owner, deviceID, push, at)
	return nil
}

// recordKosyncPushLocked is RecordKosyncPush for callers holding s.mu.
func (s *Store) recordKosyncPushLocked(owner, deviceID string, push domain.KosyncPush, at time.Time) {
	if s.kosyncProgress == nil {
		s.kosyncProgress = map[kosyncKey]fixtureKosyncDocument{}
	}
	key := kosyncKey{owner, push.Document}
	stored := s.kosyncProgress[key]
	dismissed := stored.dismissed
	s.kosyncProgress[key] = fixtureKosyncDocument{
		dismissed: dismissed,
		metadata:  mergeKosyncMetadata(stored.metadata, push.Metadata),
		progress: domain.KosyncProgress{
			Document: push.Document, Progress: push.Progress, Percentage: push.Percentage,
			Device: push.Device, DeviceID: push.DeviceID, PushedAt: at,
		},
		deviceRef: deviceID,
	}
	if book, linked := s.linkedBookLocked(owner, push.Document); linked {
		s.thinPushReportLocked(owner, book, deviceID, at)
		s.addPushReportLocked(owner, book, key)
		return
	}
	if dismissed {
		return
	}
	if books := s.booksCarryingDigestLocked(owner, push.Document); len(books) == 1 && !s.titleAmbiguous(owner, push.Document) {
		s.thinPushReportLocked(owner, books[0], deviceID, at)
		s.linkDocumentLocked(owner, push.Document, books[0], domain.LinkAutomatic, at)
	}
}

// registerKosyncDocumentLocked registers a document the KOReader plugin saw, as
// the Postgres store does: no progress, the plugin's title and authors where
// kosync sent none, and the registering Device on a new row. A document that is
// not linked and not dismissed, and that exactly one of the owner's Books
// carries, is linked to it. Callers hold s.mu.
func (s *Store) registerKosyncDocumentLocked(owner, deviceID string, document domain.PluginDocument, at time.Time) {
	if s.kosyncProgress == nil {
		s.kosyncProgress = map[kosyncKey]fixtureKosyncDocument{}
	}
	key := kosyncKey{owner, document.Digest}
	stored, exists := s.kosyncProgress[key]
	if !exists {
		stored.deviceRef = deviceID
	}
	stored.metadata = mergeKosyncMetadata(domain.KosyncMetadata{Title: document.Title, Authors: document.Authors}, stored.metadata)
	s.kosyncProgress[key] = stored
	if _, linked := s.linkedBookLocked(owner, document.Digest); linked || stored.dismissed {
		return
	}
	if books := s.booksCarryingDigestLocked(owner, document.Digest); len(books) == 1 && !s.titleAmbiguous(owner, document.Digest) {
		s.linkDocumentLocked(owner, document.Digest, books[0], domain.LinkAutomatic, at)
	}
}

// KosyncProgress returns the owner's last push for the Document digest, or
// domain.ErrNotFound when nothing was pushed.
func (s *Store) KosyncProgress(_ context.Context, owner, document string) (domain.KosyncProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.kosyncProgress[kosyncKey{owner, document}]
	if !ok || !doc.pushed() {
		return domain.KosyncProgress{}, domain.ErrNotFound
	}
	return doc.progress, nil
}

// thinPushReportLocked deletes the Book's latest report when the push from the
// Device at the server time replaces it (domain.PushReplacesLatestReport), as
// the Postgres store does before it adds the push's report. Callers hold s.mu.
func (s *Store) thinPushReportLocked(owner, bookID, deviceID string, at time.Time) {
	i := s.latestPositionReportLocked(owner, bookID, func(fixturePositionReport) bool { return true })
	if i < 0 {
		return
	}
	latest := s.positionReports[i]
	if domain.PushReplacesLatestReport(domain.LatestPositionReport{Source: latest.source, DeviceID: latest.deviceRef, RecordedAt: latest.recordedAt}, deviceID, at) {
		s.positionReports = slices.Delete(s.positionReports, i, i+1)
	}
}

// PositionReportCount is the number of Position reports of the owner's Book.
func (s *Store) PositionReportCount(owner, bookID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, report := range s.positionReports {
		if report.owner == owner && report.bookID == bookID {
			count++
		}
	}
	return count
}

// addPushReportLocked records the stored push as a progress_sync report of the
// Book at the push's own time. The fraction is held to six decimals, as the
// Postgres column holds it. Callers hold s.mu.
func (s *Store) addPushReportLocked(owner, bookID string, key kosyncKey) {
	doc, ok := s.kosyncProgress[key]
	if !ok || !doc.pushed() {
		return
	}
	fraction := math.Round(doc.progress.Percentage*1e6) / 1e6
	s.positionReports = append(s.positionReports, fixturePositionReport{
		owner: owner, bookID: bookID, entry: domain.PositionEntry{Fraction: fraction},
		recordedAt: doc.progress.PushedAt, source: domain.PositionSourceProgressSync, deviceRef: doc.deviceRef,
		digest: key.document, progress: doc.progress.Progress,
	})
}

// booksCarryingDigestLocked is the distinct Books of the owner with a content
// revision carrying the digest, in order. Callers hold s.mu.
func (s *Store) booksCarryingDigestLocked(owner, digest string) []string {
	var books []string
	for _, carried := range s.bookDocumentDigests {
		if carried.owner == owner && carried.digest == digest && !slices.Contains(books, carried.bookID) {
			books = append(books, carried.bookID)
		}
	}
	slices.Sort(books)
	return books
}

// titleAmbiguous reports whether statistics report the owner's digest under
// several titles, which keeps it from linking automatically. Callers hold s.mu.
func (s *Store) titleAmbiguous(owner, digest string) bool {
	_, ambiguous := s.titleAmbiguousLocked(owner, digest)
	return ambiguous
}

// mergeKosyncMetadata keeps the stored value of every field the push left
// empty, as the Postgres upsert does.
func mergeKosyncMetadata(stored, pushed domain.KosyncMetadata) domain.KosyncMetadata {
	return domain.KosyncMetadata{
		Title:    cmp.Or(pushed.Title, stored.Title),
		Authors:  cmp.Or(pushed.Authors, stored.Authors),
		Filename: cmp.Or(pushed.Filename, stored.Filename),
	}
}
