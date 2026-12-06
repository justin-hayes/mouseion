package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ResolveBookPositionAnchorsWithPlanning anchors every progress_sync Position
// report of the Book that has a unit anchor from its chapter and no position
// anchor yet, or one from an earlier analysis (which it replaces), to the
// sentence of the Book's current analysis its xpointer falls in. A report whose
// xpointer is matched to a character (exact or unwrapped), or to the start of an
// element of its path, gets the sentence there; any other report that names a
// unit keeps that unit alone. A report that anchors to no
// unit, as one for another file, a non-linear item, or a classical Book's
// generated Library file, has no anchor: a stale one from an earlier analysis is
// deleted and the report keeps its stored fraction.
// Anchoring twice changes nothing, so a retry after a failure repeats only what
// was not stored; and when the Book's analysis changes while it runs, it stores
// nothing, since the new analysis queues its own run. In the same transaction
// after the anchors are stored, it queues Study planning for a Started Book when
// enqueue is not nil. The plan is therefore always inserted after the position it
// must read, and a crash cannot leave the position stored with no plan.
func ResolveBookPositionAnchorsWithPlanning(ctx context.Context, pool *pgxpool.Pool, owner, bookID string, now time.Time, place PositionPlacer, enqueue StudyPlanningEnqueuer) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil || !hasAnalysis {
			return err
		}
		reports, err := q.ListBookReportsToAnchor(ctx, sqlcgen.ListBookReportsToAnchorParams{Owner: owner, Book: bookID})
		if err != nil || len(reports) == 0 {
			return err
		}
		anchoring, err := newPositionAnchoring(ctx, q, owner, bookID, current, place)
		if err != nil {
			return err
		}
		anchors, unplaced, err := anchoring.anchorAll(ctx, reports, owner, bookID, now)
		if err != nil {
			return err
		}
		if err := storeAnchorsIfCurrent(ctx, q, owner, bookID, current.AnalysisRunID, anchors, unplaced); err != nil {
			return err
		}
		return queueStartedBookStudyPlanningTx(ctx, tx, owner, bookID, enqueue)
	})
}

// storeAnchorsIfCurrent stores the anchors, and deletes the stale ones of the
// reports that no longer name a unit, unless the Book's analysis changed since
// they were made: the new analysis queues its own run.
func storeAnchorsIfCurrent(ctx context.Context, q *sqlcgen.Queries, owner, bookID, analysisRun string, anchors []sqlcgen.PutPositionAnchorParams, unplaced []int64) error {
	again, _, err := currentAnalysisForLookups(ctx, q, owner, bookID)
	if err != nil || again.AnalysisRunID != analysisRun {
		return err
	}
	for _, anchor := range anchors {
		if _, err := q.PutPositionAnchor(ctx, anchor); err != nil {
			return fmt.Errorf("store a position anchor: %w", err)
		}
	}
	for _, report := range unplaced {
		if err := q.DeleteStalePositionAnchor(ctx, sqlcgen.DeleteStalePositionAnchorParams{Owner: owner, Book: bookID, Report: report, AnalysisRun: analysisRun}); err != nil {
			return fmt.Errorf("delete a stale position anchor: %w", err)
		}
	}
	return nil
}

// PositionPlacer places an xpointer in a unit's text: the offset and sentence for
// a matched one, or the unit alone. epub.PlacePosition is the production one; the
// persistence package cannot import epub, whose tests import it.
type PositionPlacer func(data []byte, spineIndex uint64, xpointer string, contract int, unitText string, sentences []domain.SentenceSpan) (domain.PositionPlace, error)

// positionAnchoring is what anchoring a Book's reports reads: the current
// analysis, the revision's bytes and the chapter units, once, and each unit's
// text and sentences the first time a report needs them.
type positionAnchoring struct {
	q         *sqlcgen.Queries
	owner     string
	current   sqlcgen.GetBookCurrentAnalysisForLookupsRow
	source    sqlcgen.GetBookPositionAnchorSourceRow
	generated map[string]bool // Document digests of generated classical Library files
	text      domain.ChapterText
	units     map[string]unitAnchorText
	place     PositionPlacer
}

// unitAnchorText is a unit's stored text and its analysed sentences.
type unitAnchorText struct {
	text      string
	sentences []domain.SentenceSpan
}

func newPositionAnchoring(ctx context.Context, q *sqlcgen.Queries, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, place PositionPlacer) (*positionAnchoring, error) {
	source, err := q.GetBookPositionAnchorSource(ctx, sqlcgen.GetBookPositionAnchorSourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the revision of analysis %s: %w", current.AnalysisRunID, err)
	}
	digests, err := q.ListBookRevisionDocumentDigests(ctx, sqlcgen.ListBookRevisionDocumentDigestsParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("list the Document digests of analysis %s: %w", current.AnalysisRunID, err)
	}
	rows, err := q.ListChapterUnitsForSnapshot(ctx, sqlcgen.ListChapterUnitsForSnapshotParams{Owner: owner, Snapshot: current.SnapshotID})
	if err != nil {
		return nil, fmt.Errorf("list the units of analysis %s: %w", current.AnalysisRunID, err)
	}
	units, err := chapterUnits(rows)
	if err != nil {
		return nil, err
	}
	generated, err := generatedLibraryFileDocumentDigests(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	return &positionAnchoring{
		q: q, owner: owner, current: current, source: source, generated: generated,
		text:  domain.ChapterText{Analysed: true, DocumentDigests: digests, Units: units},
		units: map[string]unitAnchorText{}, place: place,
	}, nil
}

// anchorAll is the anchors of the reports that name a unit, each stamped with its
// Book and the time, and the IDs of the reports that name none.
func (a *positionAnchoring) anchorAll(ctx context.Context, reports []sqlcgen.ListBookReportsToAnchorRow, owner, bookID string, now time.Time) (anchors []sqlcgen.PutPositionAnchorParams, unplaced []int64, err error) {
	for _, report := range reports {
		anchor, anchored, err := a.anchor(ctx, report)
		if err != nil {
			return nil, nil, err
		}
		if !anchored {
			unplaced = append(unplaced, report.ID)
			continue
		}
		anchor.Owner, anchor.Book, anchor.ResolvedAt = owner, bookID, now
		anchors = append(anchors, anchor)
	}
	return anchors, unplaced, nil
}

// anchor is the anchor of one report, and false when the report names no unit.
// The report's own fields are left to the caller.
func (a *positionAnchoring) anchor(ctx context.Context, report sqlcgen.ListBookReportsToAnchorRow) (sqlcgen.PutPositionAnchorParams, bool, error) {
	// A classical Book's generated Library file spreads one Reading unit over
	// many spine files, so its xpointer cannot anchor to the unit. The report
	// keeps its stored fraction and is left unplaced until per-file matching
	// (#3395).
	if a.generated[report.DocumentDigest] {
		return sqlcgen.PutPositionAnchorParams{}, false, nil
	}
	chapter, err := domain.AnchorChapter(domain.ChapterReport{Source: domain.PositionSourceProgressSync, Digest: report.DocumentDigest, Progress: report.Progress}, &a.text)
	if domain.IsChapterRefusal(err) {
		return sqlcgen.PutPositionAnchorParams{}, false, nil
	}
	if err != nil {
		return sqlcgen.PutPositionAnchorParams{}, false, err
	}
	unit, err := a.unit(ctx, chapter.UnitID)
	if err != nil {
		return sqlcgen.PutPositionAnchorParams{}, false, err
	}
	anchor := sqlcgen.PutPositionAnchorParams{
		AnalysisRun: a.current.AnalysisRunID, Corpus: a.current.CorpusID, Unit: chapter.UnitID,
		Precision: string(domain.PositionPrecisionUnit), Report: report.ID,
	}
	spine, err := domain.ParseDocFragment(report.Progress)
	if err != nil {
		return anchor, true, nil //nolint:nilerr // AnchorChapter parsed it already; a unit anchor is all there is
	}
	place, err := a.place(a.source.Content, spine, report.Progress, a.source.SchemaVersion, unit.text, unit.sentences)
	if err != nil {
		return sqlcgen.PutPositionAnchorParams{}, false, fmt.Errorf("locate position %q: %w", report.Progress, err)
	}
	if place.Precision != domain.PositionPrecisionUnit {
		anchor.Precision = string(place.Precision)
		anchor.UnitOffset = pgtype.Int8{Valid: true, Int64: place.Offset}
		anchor.SentenceOrdinal = pgtype.Int8{Valid: true, Int64: place.Ordinal}
	}
	return anchor, true, nil
}

// unit is the stored text and sentences of one unit of the analysed snapshot.
func (a *positionAnchoring) unit(ctx context.Context, unitID string) (unitAnchorText, error) {
	if unit, ok := a.units[unitID]; ok {
		return unit, nil
	}
	text, err := a.q.GetSnapshotUnitText(ctx, sqlcgen.GetSnapshotUnitTextParams{Owner: a.owner, Source: a.current.SourceMaterialID, Snapshot: a.current.SnapshotID, Unit: unitID})
	if err != nil {
		return unitAnchorText{}, fmt.Errorf("read the text of unit %s: %w", unitID, err)
	}
	rows, err := a.q.ListUnitSentences(ctx, sqlcgen.ListUnitSentencesParams{Owner: a.owner, AnalysisRun: a.current.AnalysisRunID, Corpus: a.current.CorpusID, Unit: unitID})
	if err != nil {
		return unitAnchorText{}, fmt.Errorf("read the sentences of unit %s: %w", unitID, err)
	}
	unit := unitAnchorText{text: text, sentences: make([]domain.SentenceSpan, len(rows))}
	for i, row := range rows {
		unit.sentences[i] = domain.SentenceSpan{Ordinal: row.SentenceOrdinal, Text: row.SentenceText, Start: row.StartOffset, End: row.EndOffset}
	}
	a.units[unitID] = unit
	return unit, nil
}

// attachReadingSentence sets the sentence the report the position was read from
// (reportID, the Book's latest) is anchored to
// on the Reading position, when its anchor is for the Book's current analysis and
// names one.
func (s *PostgresStore) attachReadingSentence(ctx context.Context, owner, bookID string, reportID int64, position *domain.ReadingPosition) error {
	row, err := s.queries().GetReportSentence(ctx, sqlcgen.GetReportSentenceParams{Owner: owner, Book: bookID, Report: reportID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the sentence of Book %s's position: %w", bookID, err)
	}
	position.Sentence = &domain.PositionSentence{Text: row.SentenceText, Ordinal: row.SentenceOrdinal, Precision: domain.PositionPrecision(row.Precision)}
	return nil
}

// PositionAnchorTarget is a Book with Position reports still to anchor. Revision
// says how many, the newest of them and the analysis they anchor to, so a report
// that arrives later is a different target from one already queued.
type PositionAnchorTarget struct {
	OwnerID, BookID string
	Revision        string
}

func positionAnchorRevision(pending, latest int64, analysisRun string) string {
	return fmt.Sprintf("%d@%d@%s", pending, latest, analysisRun)
}

// BookPositionAnchorTargetTx is the Book's anchoring target in the caller's
// transaction, and whether it has reports to anchor.
func BookPositionAnchorTargetTx(ctx context.Context, tx pgx.Tx, owner, bookID string) (PositionAnchorTarget, bool, error) {
	row, err := sqlcgen.New(tx).CountBookReportsToAnchor(ctx, sqlcgen.CountBookReportsToAnchorParams{Owner: owner, Book: bookID})
	if err != nil {
		return PositionAnchorTarget{}, false, fmt.Errorf("count the reports of Book %s to anchor: %w", bookID, err)
	}
	if row.Pending == 0 {
		return PositionAnchorTarget{}, false, nil
	}
	return PositionAnchorTarget{OwnerID: owner, BookID: bookID, Revision: positionAnchorRevision(row.Pending, row.Latest, row.AnalysisRun)}, true, nil
}

// ListBooksWithReportsToAnchor lists every Book with a Position report that has
// no anchor.
func ListBooksWithReportsToAnchor(ctx context.Context, pool *pgxpool.Pool) ([]PositionAnchorTarget, error) {
	rows, err := sqlcgen.New(pool).ListBooksWithReportsToAnchor(ctx)
	if err != nil {
		return nil, fmt.Errorf("find Books with reports to anchor: %w", err)
	}
	targets := make([]PositionAnchorTarget, len(rows))
	for i, row := range rows {
		targets[i] = PositionAnchorTarget{OwnerID: row.OwnerID, BookID: row.BookID, Revision: positionAnchorRevision(row.Pending, row.Latest, row.AnalysisRun)}
	}
	return targets, nil
}

// PositionAnchorEnqueuer queues the anchoring of one Book's Position reports in
// the caller's transaction. analysis.EnqueuePositionAnchorsTx is the production
// one. planStudy says whether a placed anchor should queue Study planning: a
// push that moved the position does, a push at the stored position does not.
type PositionAnchorEnqueuer func(ctx context.Context, tx pgx.Tx, owner, bookID string, planStudy bool) error

// SetPositionAnchorEnqueuer makes a push that adds a report to a linked digest
// queue the Book's anchoring in its own transaction, so a crash never leaves the
// report stored with no job.
func (s *PostgresStore) SetPositionAnchorEnqueuer(enqueue PositionAnchorEnqueuer) {
	s.enqueuePositionAnchors = enqueue
}

// queueDigestPositionAnchors queues, in the caller's transaction, the anchoring
// of the Book the digest is linked to. A digest linked to no Book added no
// report, so it queues nothing.
func (s *PostgresStore) queueDigestPositionAnchors(ctx context.Context, tx pgx.Tx, owner, digest string, planStudy bool) error {
	if s.enqueuePositionAnchors == nil {
		return nil
	}
	bookID, err := sqlcgen.New(tx).GetDocumentLinkBook(ctx, sqlcgen.GetDocumentLinkBookParams{Owner: owner, Document: digest})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find the Book of a pushed document: %w", err)
	}
	return s.enqueuePositionAnchors(ctx, tx, owner, bookID, planStudy)
}

// queuePluginDocumentAnchors queues, in the caller's transaction, the anchoring
// of the Book each registered document is linked to. Registering a document
// links it automatically when one Book carries it, and a push stored earlier
// then becomes that Book's report; a document linked already, or to no Book,
// queues nothing new.
func (s *PostgresStore) queuePluginDocumentAnchors(ctx context.Context, tx pgx.Tx, owner string, documents []domain.PluginDocument) error {
	for _, document := range documents {
		if err := s.queueDigestPositionAnchors(ctx, tx, owner, document.Digest, true); err != nil {
			return err
		}
	}
	return nil
}
