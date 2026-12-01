package persistence

import (
	"context"
	"errors"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordHighlights stores the batch's Highlights under the owner's Document
// digests on behalf of the Device, in one transaction. A Highlight with the
// same digest and key as one already stored replaces it. The batch's documents
// are registered first, so a document seen only through the plugin is listed as
// Unlinked. A Highlight of a dismissed digest is dropped and counted as
// accepted, so the plugin does not resend it. Highlights need no Document
// link: they follow the digest, so unlinking moves no data. The batch's
// deletes follow its upserts, so an upsert and a delete of one key in a batch
// leave nothing; a delete counts only a Highlight it removed, so one of an
// absent Highlight is a no-op.
func (s *PostgresStore) RecordHighlights(ctx context.Context, ownerID, deviceID string, batch domain.HighlightBatch, at time.Time) (receipt domain.HighlightReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.HighlightReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.Documents); err != nil {
		return domain.HighlightReceipt{}, err
	}
	dismissed := map[string]bool{}
	for _, h := range batch.Upserts {
		drop, err := digestDismissed(ctx, q, dismissed, ownerID, h.Digest)
		if err != nil {
			return domain.HighlightReceipt{}, err
		}
		if !drop {
			if err := storeHighlight(ctx, q, ownerID, deviceID, h, at); err != nil {
				return domain.HighlightReceipt{}, err
			}
		}
		receipt.Upserted++
	}
	for _, d := range batch.Deletes {
		removed, err := q.DeleteHighlight(ctx, sqlcgen.DeleteHighlightParams{Owner: ownerID, Document: d.Digest, Key: d.Key})
		if err != nil {
			return domain.HighlightReceipt{}, err
		}
		receipt.Deleted += int(removed)
	}
	if err := s.queueDigestHighlightResolutions(ctx, tx, ownerID, batch.Digests()...); err != nil {
		return domain.HighlightReceipt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.HighlightReceipt{}, err
	}
	return receipt, nil
}

// BookHighlights lists the Highlights of the owner's Book's linked digests in
// reading order: limit of them after skipping offset, and whether more follow.
func (s *PostgresStore) BookHighlights(ctx context.Context, ownerID, bookID string, offset, limit int) (domain.BookHighlightsPage, error) {
	rows, err := s.queries().ListBookHighlights(ctx, sqlcgen.ListBookHighlightsParams{Owner: ownerID, Book: bookID})
	if err != nil {
		return domain.BookHighlightsPage{}, err
	}
	all := make([]domain.BookHighlight, 0, len(rows))
	for _, row := range rows {
		all = append(all, domain.BookHighlight{
			Digest: row.DocumentDigest, Key: row.Key, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			Pos0: row.Pos0, Pos1: row.Pos1, Text: row.Text, TextEdited: row.TextEdited,
			Note: row.Note, Chapter: row.Chapter, Drawer: row.Drawer, Color: row.Color,
			DeviceName: row.DeviceName, Resolution: highlightResolution(row),
		})
	}
	page := domain.PageBookHighlights(all, offset, limit)
	for i := range page.Highlights {
		study, found, err := s.highlightStudy(ctx, ownerID, bookID, page.Highlights[i].Resolution)
		if err != nil {
			return domain.BookHighlightsPage{}, err
		}
		if found {
			page.Highlights[i].Study = &study
		}
	}
	return page, nil
}

// highlightStudy is where a resolved Highlight's study link opens: its first
// covered sentence, the words its span covers there, and whether the sentence
// overlaps a speaker label (ADR 0103). It reports false for an unresolved
// Highlight, or when the sentence has no word under the span.
func (s *PostgresStore) highlightStudy(ctx context.Context, ownerID, bookID string, resolution domain.HighlightResolution) (domain.HighlightStudy, bool, error) {
	if !resolution.Resolved || len(resolution.Sentences) == 0 {
		return domain.HighlightStudy{}, false, nil
	}
	sentence := resolution.Sentences[0]
	rows, err := s.queries().ListHighlightStudyWords(ctx, sqlcgen.ListHighlightStudyWordsParams{
		Owner: ownerID, Book: bookID, AnalysisRun: resolution.AnalysisRunID, UnitID: resolution.Unit,
		SentenceOrdinal: sentence, SpanStart: int64(resolution.Span.Start), SpanEnd: int64(resolution.Span.End),
	})
	if err != nil {
		return domain.HighlightStudy{}, false, err
	}
	var words []domain.HighlightWord
	var multiwords []domain.MultiwordRange
	for _, row := range rows {
		if row.TokenOrdinal.Valid {
			words = append(words, domain.HighlightWord{Ordinal: row.TokenOrdinal.Int64, Surface: row.Surface.String, Punctuation: row.Upos.String == "PUNCT"})
			multiwords = append(multiwords, domain.MultiwordRange{First: row.MultiwordFirst.Int64, Last: row.MultiwordLast.Int64, WrittenForm: row.MultiwordWrittenForm.String})
		}
	}
	words = domain.CollapseMultiwordHighlightWords(words, multiwords)
	target, through, ok := domain.HighlightStudyWords(words)
	if len(rows) == 0 || !ok {
		return domain.HighlightStudy{}, false, nil
	}
	structure, err := LoadSnapshotStructure(ctx, s.pool, ownerID, rows[0].SourceMaterialID, rows[0].SnapshotID)
	if err != nil {
		return domain.HighlightStudy{}, false, err
	}
	return domain.HighlightStudy{
		Sentence: sentence, Target: target.Ordinal, Through: through.End(), Surface: target.Surface,
		Unavailable: speakerLabelOverlap(structure, resolution.Unit, rows[0].SentenceStart, rows[0].SentenceEnd),
	}, true, nil
}

// highlightResolution reads a listed Highlight's resolution.
func highlightResolution(row sqlcgen.ListBookHighlightsRow) domain.HighlightResolution {
	switch {
	case !row.Tried:
		return domain.HighlightResolution{}
	case !row.Resolved:
		return domain.HighlightResolution{Tried: true, Reason: domain.HighlightUnresolvedReason(row.Reason)}
	}
	return domain.HighlightResolution{
		Tried: true, Resolved: true, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID, Unit: row.UnitID,
		Span: domain.LookupSpan{Start: int(row.SpanStart), End: int(row.SpanEnd)}, Sentences: row.Sentences,
	}
}

// storeHighlight stores the Highlight, replacing the one with its digest and key.
// An edit clears the previous resolution, which the upsert would otherwise keep
// because it keeps the Highlight's id, so the edited Highlight resolves again.
// The upsert comes first: it takes the Highlight's row lock, so a resolution job
// holding the row finishes before the clear and what it stored is cleared too.
func storeHighlight(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, h domain.Highlight, at time.Time) error {
	if err := q.UpsertHighlight(ctx, sqlcgen.UpsertHighlightParams{
		Owner: ownerID, Document: h.Digest, Key: h.Key, Device: deviceID,
		CreatedAt: h.CreatedAt, UpdatedAt: h.UpdatedAt, Pos0: h.Pos0, Pos1: h.Pos1,
		Text: h.Text, TextEdited: h.TextEdited, Note: h.Note, Chapter: h.Chapter,
		Drawer: h.Drawer, Color: h.Color, ReceivedAt: at,
	}); err != nil {
		return err
	}
	return q.ClearHighlightResolutionByKey(ctx, sqlcgen.ClearHighlightResolutionByKeyParams{Owner: ownerID, Document: h.Digest, Key: h.Key})
}
