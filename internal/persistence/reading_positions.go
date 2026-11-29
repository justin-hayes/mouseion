package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordManualPosition records the learner's own Position report for a Book in
// their Reading. The Book's Reading position is its latest report by recorded
// time, with insertion order breaking ties. A Book outside the owner's Reading,
// or another owner's, is ErrNotFound. Recording changes no disposition and no
// Current reading.
func (s *PostgresStore) RecordManualPosition(ctx context.Context, owner, bookID string, entry domain.PositionEntry, recordedAt time.Time) error {
	if owner == "" || bookID == "" {
		return errors.New("persistence: reading position identity is incomplete")
	}
	params := sqlcgen.InsertManualPositionReportParams{
		Fraction: entry.Fraction, RecordedAt: recordedAt, Owner: owner, Book: bookID,
	}
	if entry.Place != nil {
		params.Page, params.PageCount = int4Arg(entry.Place.Page), int4Arg(entry.Place.Count)
	}
	inserted, err := s.queries().InsertManualPositionReport(ctx, params)
	if err != nil {
		return err
	}
	if inserted == 0 {
		return ErrNotFound
	}
	return nil
}

// attachReadingPosition sets the Book's Reading position when the detail row
// has one, with its page place, and the page count remembered for the next
// entry. Both arrive in the detail query itself.
func attachReadingPosition(book *domain.MyBook, row sqlcgen.GetMyBookDetailRow) {
	book.RememberedPageCount = row.RememberedPageCount
	if !row.HasReadingPosition {
		return
	}
	position := domain.ReadingPosition{Fraction: row.PositionFraction, Source: domain.PositionSource(row.PositionSource), DeviceName: row.PositionDeviceName, RecordedAt: row.PositionRecordedAt}
	if row.PositionPage.Valid && row.PositionPageCount.Valid {
		position.Place = &domain.PagePlace{Page: int(row.PositionPage.Int32), Count: int(row.PositionPageCount.Int32)}
	}
	book.ReadingPosition = &position
}

// attachReadingChapter derives the chapter the Book's latest Device report
// points into and sets it, or its refusal, on the Reading position. It runs on
// the Book detail read only, so the lists never load an anchor. The text read
// is the Book's current content revision; its units are loaded only when an
// analysis is in effect and the report is for that very file.
func (s *PostgresStore) attachReadingChapter(ctx context.Context, owner string, book *domain.MyBook, row sqlcgen.GetMyBookDetailRow) error {
	position := book.ReadingPosition
	if position == nil || position.Source != domain.PositionSourceProgressSync {
		return nil
	}
	report := domain.ChapterReport{Source: position.Source, Digest: row.PositionDocumentDigest, Progress: row.PositionProgress}
	var text *domain.ChapterText
	if book.Acquired != nil && book.Acquired.Source.ContentRevisionID != "" {
		revisionText, err := s.chapterText(ctx, owner, book.Acquired.Source, report.Digest, book.Classification().AnalysisInEffect())
		if err != nil {
			return err
		}
		text = &revisionText
	}
	chapter, refusal := domain.AnchorChapter(report, text)
	if refusal == nil {
		position.Chapter = &chapter
		return nil
	}
	reason, ok := errors.AsType[domain.ChapterRefusalError](refusal)
	if !ok {
		return refusal
	}
	position.ChapterRefusal = reason
	return nil
}

// chapterText is the text of the Book's source the report is read against:
// carrying no units unless an analysis is in effect and the report's digest is
// the revision's, since they could not anchor it.
func (s *PostgresStore) chapterText(ctx context.Context, owner string, source domain.SourceMaterial, reportDigest string, analysed bool) (domain.ChapterText, error) {
	digest, err := s.queries().GetContentRevisionDocumentDigest(ctx, sqlcgen.GetContentRevisionDocumentDigestParams{Owner: owner, Revision: source.ContentRevisionID})
	if err != nil {
		return domain.ChapterText{}, err
	}
	text := domain.ChapterText{Analysed: analysed, DocumentDigest: digest}
	if !analysed || digest == "" || digest != reportDigest || source.ContentSnapshotID == "" {
		return text, nil
	}
	rows, err := s.queries().ListChapterUnitsForSnapshot(ctx, sqlcgen.ListChapterUnitsForSnapshotParams{Owner: owner, Snapshot: source.ContentSnapshotID})
	if err != nil {
		return domain.ChapterText{}, err
	}
	for _, row := range rows {
		order, orderErr := checked.Uint64FromInt64(row.UnitOrder)
		spine, spineErr := checked.Uint64FromInt64(row.SpineIndex)
		if err := errors.Join(orderErr, spineErr); err != nil {
			return domain.ChapterText{}, fmt.Errorf("invalid unit position: %w", err)
		}
		text.Units = append(text.Units, domain.ExtractedUnit{ID: row.UnitID, Order: order, SpineIndex: spine, Title: row.Title, TitleSource: row.TitleSource})
	}
	return text, nil
}

// WithdrawManualPosition deletes the Book's latest Position report when it is
// manual, so the previous report becomes the Reading position again. A Book
// outside the owner's Reading, or another owner's, is ErrNotFound; no report is
// domain.ErrNothingToUndo; a latest report that is not manual is
// domain.ErrLatestPositionNotManual. No other report is ever deleted.
func (s *PostgresStore) WithdrawManualPosition(ctx context.Context, owner, bookID string) (err error) {
	if owner == "" || bookID == "" {
		return errors.New("persistence: reading position identity is incomplete")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// The Book lock serializes withdrawals and Remove, so the membership check,
	// the delete and the refusal reason describe one consistent state.
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
		return err
	}
	inReading, err := q.BookInOwnersReading(ctx, sqlcgen.BookInOwnersReadingParams{Owner: owner, Book: bookID})
	if err != nil {
		return err
	}
	if !inReading {
		return ErrNotFound
	}
	deleted, err := q.DeleteLatestManualPositionReport(ctx, sqlcgen.DeleteLatestManualPositionReportParams{Owner: owner, Book: bookID})
	if err != nil {
		return err
	}
	if deleted > 0 {
		return tx.Commit(ctx)
	}
	_, err = q.GetLatestPositionReport(ctx, sqlcgen.GetLatestPositionReportParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNothingToUndo
	}
	if err != nil {
		return err
	}
	return domain.ErrLatestPositionNotManual
}
