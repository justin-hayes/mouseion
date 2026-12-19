package webapp

import (
	"context"
	"log"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// loadUnmatchedVerseLayout judges a Book's current text for Unmatched verse
// layout (spec #4245). Only a v2 snapshot under the base Markup convention
// with no checked Source structure update candidate is judged, and no unit
// texts are loaded when a gate fails. A failed read is logged and the Book page
// still serves.
func (h *Handler) loadUnmatchedVerseLayout(ctx context.Context, owner string, detail *domain.MyBook) {
	if h.services.Store.SnapshotText == nil || detail.Acquired == nil || detail.SnapshotConvention == nil {
		return
	}
	convention := detail.SnapshotConvention
	if convention.SnapshotID == "" ||
		convention.SchemaVersion != domain.ExtractedUnitsSchemaVersionV2 ||
		convention.MatchedConvention.Identity != "" ||
		detail.Acquired.SourceStructureUpdate != nil {
		return
	}
	texts, err := h.services.Store.SnapshotText.SnapshotSelectedUnitTexts(ctx, owner, detail.Acquired.Source.ID, convention.SnapshotID)
	if err != nil {
		log.Printf("mouseion: read the snapshot selected unit texts: %v", err)
		return
	}
	units := make([]domain.UnmatchedVerseLayoutUnit, len(texts))
	for index, text := range texts {
		units[index] = domain.UnmatchedVerseLayoutUnit{Text: text, Selected: true}
	}
	result := domain.UnmatchedVerseLayout(units)
	if result.Judged {
		detail.UnmatchedVerseLayout = &result
	}
}
