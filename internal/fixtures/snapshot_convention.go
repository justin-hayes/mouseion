package fixtures

// Contract status: contractual. The fixture store has no extracted snapshot,
// so no current snapshot convention is available.

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// CurrentSnapshotConvention reports no current snapshot: the fixture store has
// no extracted snapshot to name a Markup convention from.
func (s *Store) CurrentSnapshotConvention(context.Context, string, string) (domain.SnapshotConvention, error) {
	return domain.SnapshotConvention{}, domain.ErrExtractedUnitsUnavailable
}
