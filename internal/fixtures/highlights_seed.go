package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// seededAt is the fixed time the Highlight seed links its Document at, so the
// canned state is deterministic (ADR 0033).
var seededAt = time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC)

// SeedBookHighlights links the Document digest to the Book and stores the
// Highlights as sent by a Device named deviceName, for browser scenarios.
func (s *Store) SeedBookHighlights(owner, bookID, digest, deviceName string, highlights []domain.Highlight) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, seededAt)
	for _, h := range highlights {
		h.Digest = digest
		s.highlights = append(s.highlights, fixtureHighlight{owner: owner, deviceID: deviceID, highlight: h})
	}
}
