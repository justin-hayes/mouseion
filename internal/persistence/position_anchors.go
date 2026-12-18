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
	"github.com/justin-hayes/mouseion/internal/objectstore"
)

// ResolveBookPositionAnchorsWithPlanning anchors every progress_sync Position
// report of the Book that has a unit anchor from its chapter and no position
// anchor yet, or one from an earlier analysis (which it replaces), to the
// sentence of the Book's current analysis its xpointer falls in. A report whose
// xpointer is matched to a character (exact or unwrapped), or to the start of an
// element of its path, gets the sentence there; any other report that names a
// unit keeps that unit alone. A report from the Book's current generated
// classical Library file anchors to the sentence at its xpointer's character in
// that spine file's slice of the unit's text, which the classical locator
// matches; a report from a superseded generated file keeps its unit alone. A
// report that anchors to no unit, as one for another file or a non-linear item,
// has no anchor: a stale one from an earlier analysis is deleted and the report
// keeps its stored fraction. catchUp also retries a report from the current
// generated classical Library file that anchored only to its unit, whose bytes
// may have been missing, so restoring the file lets the startup catch-up anchor
// it after all.
// Anchoring twice changes nothing, so a retry after a failure repeats only what
// was not stored; and when the Book's analysis changes while it runs, it stores
// nothing, since the new analysis queues its own run. In the same transaction
// after the anchors are stored, it queues Study planning for a Started Book when
// enqueue is not nil. The plan is therefore always inserted after the position it
// must read, and a crash cannot leave the position stored with no plan.
func resolveBookPositionAnchorsWithPlanning(ctx context.Context, pool *pgxpool.Pool, objects objectstore.Store, owner, bookID string, catchUp bool, now time.Time, locators PositionAnchoringLocators, enqueue StudyPlanningEnqueuer) error {
	return withTx(ctx, pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		current, hasAnalysis, err := currentAnalysisForLookups(ctx, q, owner, bookID)
		if err != nil || !hasAnalysis {
			return err
		}
		reports, err := q.ListBookReportsToAnchor(ctx, sqlcgen.ListBookReportsToAnchorParams{Owner: owner, Book: bookID, CatchUp: catchUp})
		if err != nil || len(reports) == 0 {
			return err
		}
		anchoring, err := newPositionAnchoring(ctx, q, objects, owner, bookID, current, locators)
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

// PositionPlacer places an xpointer in a unit's text under the snapshot's
// extraction contract and matched Markup convention: the offset and sentence for
// a matched one, or the unit alone. epub.PlacePosition is the production one; the
// persistence package cannot import epub, whose tests import it.
type PositionPlacer func(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string, sentences []domain.SentenceSpan) (domain.PositionPlace, error)

// ClassicalPositionPlacer places an xpointer in the slice of the unit text one
// generated classical Library file's spine file holds: the file's bytes, the
// spine index, the xpointer, the slice's text and where it starts in the unit,
// and the unit's sentences. epub.PlaceClassicalPosition is the production one.
type ClassicalPositionPlacer func(data []byte, spineIndex uint64, xpointer, sliceText string, sliceStart int64, sentences []domain.SentenceSpan) (domain.PositionPlace, error)

// LibraryFileReader reads one Library file's bytes by its SHA-256 from the
// object store. libraryfile.Store.Read is the production one.
type LibraryFileReader func(ctx context.Context, sha256 string) ([]byte, error)

// PositionAnchoringLocators are how anchoring reads a report's text: the EPUB
// locator for a pushed or EPUB-prepared Book's file, the classical locator for a
// generated one, and the Library file store a generated file's bytes come from.
// A locator or reader left nil places nothing, so a caller without a Library
// file store leaves a classical Book's reports at unit precision.
type PositionAnchoringLocators struct {
	Place           PositionPlacer
	PlaceClassical  ClassicalPositionPlacer
	ReadLibraryFile LibraryFileReader
}

// positionAnchoring is what anchoring a Book's reports reads: the current
// analysis, the revision's bytes and the chapter units, once, and each unit's
// text and sentences the first time a report needs them. It also holds the
// current generated Library file's spine mapping, so a report from it anchors
// inside its spine file's slice.
type positionAnchoring struct {
	q             *sqlcgen.Queries
	owner         string
	current       sqlcgen.GetBookCurrentAnalysisForLookupsRow
	source        sqlcgen.GetBookPositionAnchorSourceRow
	sourceContent []byte          // the revision's bytes, fetched once from the bucket or bytea fallback
	generated     map[string]bool // Document digests of generated classical Library files
	spine         spineMapping    // the current generated file's spine slices
	text          domain.ChapterText
	units         map[string]unitAnchorText
	locators      PositionAnchoringLocators
	generatedFile generatedFileCache // the current generated file's bytes, read at most once
}

// unitAnchorText is a unit's stored text and its analysed sentences.
type unitAnchorText struct {
	text      string
	sentences []domain.SentenceSpan
}

func newPositionAnchoring(ctx context.Context, q *sqlcgen.Queries, objects objectstore.Store, owner, bookID string, current sqlcgen.GetBookCurrentAnalysisForLookupsRow, locators PositionAnchoringLocators) (*positionAnchoring, error) {
	source, err := q.GetBookPositionAnchorSource(ctx, sqlcgen.GetBookPositionAnchorSourceParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("read the revision of analysis %s: %w", current.AnalysisRunID, err)
	}
	content, err := loadSourceContent(ctx, objects, source.ContentObjectKey, source.Content)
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
	spine, err := currentGeneratedSpineMapping(ctx, q, owner, bookID)
	if err != nil {
		return nil, err
	}
	return &positionAnchoring{
		q: q, owner: owner, current: current, source: source, sourceContent: content, generated: generated, spine: spine,
		text:          domain.ChapterText{Analysed: true, DocumentDigests: digests, Units: units},
		units:         map[string]unitAnchorText{},
		locators:      locators,
		generatedFile: generatedFileCache{sha256: spine.sha256, reader: locators.ReadLibraryFile},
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
	// A classical Book's generated Library file spreads its one Reading unit
	// over many spine files: the current file's xpointer anchors inside its
	// spine file's slice, and a superseded file's digest anchors nothing and
	// keeps its stored fraction (ADR 0163 decisions 12 and 14).
	if a.spine.current(report.DocumentDigest) {
		return a.anchorClassical(ctx, report)
	}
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
	place, err := a.locators.Place(a.sourceContent, spine, report.Progress, a.source.SchemaVersion, positionAnchorSourceConvention(a.source), unit.text, unit.sentences)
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

// anchorClassical is the anchor of a report from the Book's current generated
// classical Library file. The file holds the Book's one Reading unit, so the
// report names a slice of that unit's text rather than a unit: the classical
// locator finds the xpointer's character in the slice, and the report anchors
// to the sentence there. A report that names no spine file, a spine file that
// holds no unit text, a stored range outside the unit text and a file the
// locator cannot place each keep the unit alone.
func (a *positionAnchoring) anchorClassical(ctx context.Context, report sqlcgen.ListBookReportsToAnchorRow) (sqlcgen.PutPositionAnchorParams, bool, error) {
	if len(a.text.Units) != 1 {
		return sqlcgen.PutPositionAnchorParams{}, false, nil
	}
	unitID := a.text.Units[0].ID
	unit, err := a.unit(ctx, unitID)
	if err != nil {
		return sqlcgen.PutPositionAnchorParams{}, false, err
	}
	anchor := sqlcgen.PutPositionAnchorParams{
		AnalysisRun: a.current.AnalysisRunID, Corpus: a.current.CorpusID, Unit: unitID,
		Precision: string(domain.PositionPrecisionUnit), Report: report.ID,
	}
	spine, err := domain.ParseDocFragment(report.Progress)
	if err != nil {
		return anchor, true, nil //nolint:nilerr // the report names no spine file; a unit anchor is all there is
	}
	textRange, ok := a.spine.slice(report.DocumentDigest, int(spine)) //nolint:gosec // a spine index has at most nine digits
	if !ok {
		return anchor, true, nil
	}
	slice, ok := unitTextSlice([]rune(unit.text), textRange)
	if !ok {
		// A stored range outside the unit text is a broken file, never a guess.
		return anchor, true, nil
	}
	if a.locators.PlaceClassical == nil {
		return anchor, true, nil
	}
	data, err := a.generatedFile.bytes(ctx)
	if err != nil {
		return sqlcgen.PutPositionAnchorParams{}, false, err
	}
	if len(data) == 0 {
		return anchor, true, nil
	}
	place, err := a.locators.PlaceClassical(data, spine, report.Progress, string(slice), textRange.StartOffset, unit.sentences)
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

// ResolveBookPositionAnchorsWithPlanning anchors the Book's Position reports on
// the store's pool, so analysis reaches it through the store instead of holding
// a pool (ADR 0185 §3).
func (s *PostgresStore) ResolveBookPositionAnchorsWithPlanning(ctx context.Context, owner, bookID string, catchUp bool, now time.Time, locators PositionAnchoringLocators, enqueue StudyPlanningEnqueuer) error {
	return resolveBookPositionAnchorsWithPlanning(ctx, s.pool, s.objects, owner, bookID, catchUp, now, locators, enqueue)
}

// ListBooksWithReportsToAnchor lists the Books with Position reports to anchor
// on the store's pool, so analysis reaches it through the store (ADR 0185 §3).
func (s *PostgresStore) ListBooksWithReportsToAnchor(ctx context.Context) ([]PositionAnchorTarget, error) {
	return ListBooksWithReportsToAnchor(ctx, s.pool)
}
