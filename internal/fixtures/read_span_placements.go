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

// fixtureReadSpanPlacement is where a Read span was placed, or why it could not
// be, against one analysis generation.
type fixtureReadSpanPlacement struct {
	spanID   string
	analysis int
	reason   domain.ReadSpanUnplacedReason
}

// BookReadSpans is the owner's Book's Read spans with no placed piece in its
// current analysis, by reason, as the Postgres store reads them, and its spans
// waiting for an analysis when it has none. A span with at least one placed
// piece is not counted; one wholly outside the analysed text is.
func (s *Store) BookReadSpans(_ context.Context, owner, bookID string) (domain.BookReadSpans, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	generation := s.analysisGenerationLocked(owner, bookID)
	linked := map[string]bool{}
	for _, link := range s.documentLinks {
		if link.owner == owner && link.bookID == bookID {
			linked[link.digest] = true
		}
	}
	placed := map[string]bool{}
	for _, placement := range s.readSpanPlacements {
		if placement.analysis == generation && placement.reason == "" {
			placed[placement.spanID] = true
		}
	}
	counts := map[domain.ReadSpanUnplacedReason]int{}
	for _, placement := range s.readSpanPlacements {
		if s.countsUnplacedLocked(owner, placement, generation, linked, placed) {
			counts[placement.reason]++
		}
	}
	reasons := make([]domain.ReadSpanUnplacedReason, 0, len(counts))
	for reason := range counts {
		reasons = append(reasons, reason)
	}
	slices.SortFunc(reasons, func(a, b domain.ReadSpanUnplacedReason) int {
		return strings.Compare(string(a), string(b))
	})
	spans := domain.BookReadSpans{Unplaced: make([]domain.ReadSpanUnplacedCount, 0, len(reasons))}
	for _, reason := range reasons {
		spans.Unplaced = append(spans.Unplaced, domain.ReadSpanUnplacedCount{Reason: reason, Count: counts[reason]})
	}
	return spans, nil
}

// countsUnplacedLocked reports whether a placement's reason explains a span
// with no placed piece in the Book's current analysis. A no_analysis row counts
// only while the Book has no analysis. Callers hold s.mu.
func (s *Store) countsUnplacedLocked(owner string, placement fixtureReadSpanPlacement, generation int, linked, placed map[string]bool) bool {
	if placement.reason == "" {
		return false
	}
	if generation == 0 {
		if placement.analysis != 0 || placement.reason != domain.ReadSpanNoAnalysis {
			return false
		}
	} else if placement.analysis != generation || placed[placement.spanID] {
		return false
	}
	span, ok := s.readSpanLocked(owner, placement.spanID)
	return ok && linked[span.span.Digest]
}

// readSpanLocked is the owner's stored Read span by ID. Callers hold s.mu.
func (s *Store) readSpanLocked(owner, id string) (fixtureReadSpan, bool) {
	for _, stored := range s.readSpans {
		if stored.owner == owner && stored.id == id {
			return stored, true
		}
	}
	return fixtureReadSpan{}, false
}

// SeededReadSpan is a Read span a browser scenario seeds. A Pending span has no
// placement at all; otherwise Reason is why it is unplaced, and empty means it
// is placed in the Book's current analysis.
type SeededReadSpan struct {
	Span    domain.ReadSpan
	Reason  domain.ReadSpanUnplacedReason
	Pending bool
	// Received is when the server received the span; zero leaves it unset.
	Received time.Time
}

// SeedBookReadSpans links the Document digest to the Book and stores the Read
// spans as sent by a Device named deviceName, with the placements browser
// scenarios show. The Book's current analysis is the one they are placed
// against.
func (s *Store) SeedBookReadSpans(owner, bookID, digest, deviceName string, spans []SeededReadSpan) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, time.Now())
	generation := s.analysisGenerationLocked(owner, bookID)
	for _, seeded := range spans {
		span := seeded.Span
		span.Digest = digest
		id := s.nextReadSpanID()
		s.readSpans = append(s.readSpans, fixtureReadSpan{id: id, owner: owner, deviceID: deviceID, span: span, received: seeded.Received})
		if seeded.Pending {
			continue
		}
		s.readSpanPlacements = append(s.readSpanPlacements, fixtureReadSpanPlacement{spanID: id, analysis: generation, reason: seeded.Reason})
	}
}
