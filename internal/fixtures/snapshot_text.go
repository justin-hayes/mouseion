package fixtures

// Contract status: contractual. The fixture store has no extracted snapshot,
// so no selected unit texts are available.

import "context"

// CurrentSnapshotSelectedUnitTexts reports no selected unit texts: the fixture
// store has no extracted snapshot.
func (s *Store) CurrentSnapshotSelectedUnitTexts(context.Context, string, string) ([]string, error) {
	return []string{}, nil
}
