package persistence

import (
	"context"
	"errors"
	"fmt"
	"slices"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// attachReadingPosition sets the Book's Reading position when the detail row
// has one. It arrives in the detail query itself.
func attachReadingPosition(book *domain.MyBook, row sqlcgen.GetMyBookDetailRow) {
	if !row.HasReadingPosition {
		return
	}
	position := domain.ReadingPosition{Fraction: row.PositionFraction, Source: domain.PositionSource(row.PositionSource), DeviceName: row.PositionDeviceName, RecordedAt: row.PositionRecordedAt}
	book.ReadingPosition = &position
}

// attachReadingChapter derives the chapter the Book's latest report points
// into and sets it, or its refusal, on the Reading position, and quotes the
// sentence the report is anchored to when its anchor names one. Only
// GetBookDetailWithChapter calls it, so the lists and Study never load an
// anchor. The text read is the Book's current content revision; its units are
// loaded only when an analysis is in effect and the report is for that very
// file, and nothing is read for a report that could not anchor.
func (s *PostgresStore) attachReadingChapter(ctx context.Context, owner string, book *domain.MyBook, row sqlcgen.GetMyBookDetailRow) error {
	position := book.ReadingPosition
	if position == nil {
		return nil
	}
	report := domain.ChapterReport{Source: position.Source, Digest: row.PositionDocumentDigest, Progress: row.PositionProgress}
	if err := report.LocationRefusal(); err != nil {
		return domain.SetPositionChapter(position, domain.ChapterAnchor{}, err)
	}
	var text *domain.ChapterText
	if book.Acquired != nil && book.Acquired.Source.ContentRevisionID != "" {
		revisionText, err := s.chapterText(ctx, owner, book.Acquired.Source, report.Digest, book.Classification().AnalysisInEffect())
		if err != nil {
			return err
		}
		text = &revisionText
	}
	chapter, err := domain.AnchorChapter(report, text)
	if err := domain.SetPositionChapter(position, chapter, err); err != nil {
		return err
	}
	// The sentence comes from the report's anchor, not from the chapter. A
	// classical Book's generated Library file spreads its one unit over many
	// spine files, so its report names no unit and the chapter is refused, but
	// its anchor still names the sentence the position is in.
	return s.attachReadingSentence(ctx, owner, book.Book.ID, row.PositionReportID, position)
}

// chapterText is the text of the Book's source the report is read against:
// carrying no units unless an analysis is in effect and the report's digest is
// one the revision accepts, since they could not anchor it.
func (s *PostgresStore) chapterText(ctx context.Context, owner string, source domain.SourceMaterial, reportDigest string, analysed bool) (domain.ChapterText, error) {
	digests, err := s.queries().ListContentRevisionDocumentDigests(ctx, sqlcgen.ListContentRevisionDocumentDigestsParams{Owner: owner, Revision: source.ContentRevisionID})
	if err != nil {
		return domain.ChapterText{}, err
	}
	text := domain.ChapterText{Analysed: analysed, DocumentDigests: digests}
	if !analysed || reportDigest == "" || !slices.Contains(digests, reportDigest) || source.ContentSnapshotID == "" {
		return text, nil
	}
	rows, err := s.queries().ListChapterUnitsForSnapshot(ctx, sqlcgen.ListChapterUnitsForSnapshotParams{Owner: owner, Snapshot: source.ContentSnapshotID})
	if err != nil {
		return domain.ChapterText{}, err
	}
	if text.Units, err = chapterUnits(rows); err != nil {
		return domain.ChapterText{}, err
	}
	return text, nil
}

// chapterUnits is the units of a snapshot the chapter is read from.
func chapterUnits(rows []sqlcgen.ListChapterUnitsForSnapshotRow) ([]domain.ExtractedUnit, error) {
	units := make([]domain.ExtractedUnit, 0, len(rows))
	for _, row := range rows {
		order, orderErr := checked.Uint64FromInt64(row.UnitOrder)
		spine, spineErr := checked.Uint64FromInt64(row.SpineIndex)
		if err := errors.Join(orderErr, spineErr); err != nil {
			return nil, fmt.Errorf("invalid unit position: %w", err)
		}
		units = append(units, domain.ExtractedUnit{ID: row.UnitID, Order: order, SpineIndex: spine, Title: row.Title, TitleSource: row.TitleSource, ManifestID: row.ManifestID})
	}
	return units, nil
}
