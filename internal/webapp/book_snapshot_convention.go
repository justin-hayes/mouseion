package webapp

import (
	"context"
	"errors"
	"log"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// loadBookSnapshotConvention reads the current snapshot's identity, schema
// version and matched Markup convention onto the Book detail read. A Book
// without a current snapshot or a store that cannot answer leaves
// SnapshotConvention nil, so no Markup convention row shows. A failed read is
// logged and the Book page still serves.
func (h *Handler) loadBookSnapshotConvention(ctx context.Context, owner string, detail *domain.MyBook) {
	if h.services.Store.SnapshotConvention == nil || detail.Acquired == nil {
		return
	}
	convention, err := h.services.Store.SnapshotConvention.CurrentSnapshotConvention(ctx, owner, detail.Acquired.Source.ID)
	if errors.Is(err, domain.ErrExtractedUnitsUnavailable) {
		return
	}
	if err != nil {
		log.Printf("mouseion: read the snapshot convention: %v", err)
		return
	}
	detail.SnapshotConvention = &convention
}
