package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureReadSpan is one stored Read span, the Device that sent it and when
// the server received it.
type fixtureReadSpan struct {
	id              string
	owner, deviceID string
	span            domain.ReadSpan
	received        time.Time
}

// nextReadSpanID names a new Read span. Callers hold s.mu.
func (s *Store) nextReadSpanID() string {
	return "read-span-" + strconv.Itoa(len(s.readSpans)+1)
}

// RecordReadSpans stores the batch's Read spans as the Postgres store does: one
// span per owner, Device, digest, start time and start xpointer, the rest
// duplicates. The batch's documents are registered first, so a document seen
// only through the plugin is listed as Unlinked.
func (s *Store) RecordReadSpans(_ context.Context, owner, deviceID string, batch domain.ReadSpanBatch, at time.Time) (domain.ReadSpanReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, document := range batch.PluginDocuments() {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.ReadSpanReceipt
	for _, span := range batch.Spans {
		if s.hasReadSpanLocked(owner, deviceID, span) {
			receipt.Duplicates++
			continue
		}
		s.readSpans = append(s.readSpans, fixtureReadSpan{id: s.nextReadSpanID(), owner: owner, deviceID: deviceID, span: span, received: at})
		receipt.Accepted++
	}
	return receipt, nil
}

func (s *Store) hasReadSpanLocked(owner, deviceID string, span domain.ReadSpan) bool {
	for _, stored := range s.readSpans {
		if stored.owner == owner && stored.deviceID == deviceID &&
			stored.span.Digest == span.Digest && stored.span.Start.Equal(span.Start) &&
			stored.span.StartXPointer == span.StartXPointer {
			return true
		}
	}
	return false
}
