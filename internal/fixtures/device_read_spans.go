package fixtures

// Contract status: contractual.

import (
	"context"
	"time"
)

// DevicesWithoutReadSpans lists the owner's Devices that sent Page visits in
// the window but no Read span in it, as the Postgres store reads them: the
// window counts a Page visit and a Read span by when the server received it.
func (s *Store) DevicesWithoutReadSpans(_ context.Context, owner string, since time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var deviceIDs []string
	seen := map[string]bool{}
	for _, stored := range s.pageVisits {
		if stored.owner != owner || stored.received.Before(since) || seen[stored.deviceID] {
			continue
		}
		seen[stored.deviceID] = true
		if !s.hasReadSpanSinceLocked(owner, stored.deviceID, since) {
			deviceIDs = append(deviceIDs, stored.deviceID)
		}
	}
	return deviceIDs, nil
}

func (s *Store) hasReadSpanSinceLocked(owner, deviceID string, since time.Time) bool {
	for _, stored := range s.readSpans {
		if stored.owner == owner && stored.deviceID == deviceID && !stored.received.Before(since) {
			return true
		}
	}
	return false
}
