package persistence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// RecordLookups stores the batch's Lookups under the owner's Document digests
// on behalf of the Device, in one transaction. A Lookup with the same digest,
// word and looked-up time as one already stored is a duplicate and stores
// nothing. The batch's documents are registered first, so a document seen only
// through the plugin is listed as Unlinked. A Lookup of a digest the owner
// dismissed is dropped and counted as accepted, so the plugin does not resend
// it. Lookups need no Document link: they follow the digest, so unlinking moves
// no data.
func (s *PostgresStore) RecordLookups(ctx context.Context, ownerID, deviceID string, batch domain.LookupBatch, at time.Time) (receipt domain.LookupReceipt, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.LookupReceipt{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	if err := s.registerAndAnchorPluginDocuments(ctx, tx, ownerID, deviceID, batch.Documents); err != nil {
		return domain.LookupReceipt{}, err
	}
	receipt, err = storeLookupBatch(ctx, q, ownerID, deviceID, batch, at)
	if err != nil {
		return domain.LookupReceipt{}, err
	}
	if err := s.queueDigestLookupResolutions(ctx, tx, ownerID, batch.Digests()...); err != nil {
		return domain.LookupReceipt{}, err
	}
	if err := s.queueDigestHighlightResolutions(ctx, tx, ownerID, batch.Digests()...); err != nil {
		return domain.LookupReceipt{}, err // registering a document may have linked a digest with Highlights waiting
	}
	// Study planning is queued by the resolution job, after the new Lookups are
	// resolved: a plan that ran here could read the old Lookup counts.
	if err := tx.Commit(ctx); err != nil {
		return domain.LookupReceipt{}, err
	}
	return receipt, nil
}

// storeLookupBatch stores the batch's Lookups. It reads the dismissed flag once
// per digest.
func storeLookupBatch(ctx context.Context, q *sqlcgen.Queries, ownerID, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	var receipt domain.LookupReceipt
	dismissed := map[string]bool{}
	for _, l := range batch.Lookups {
		drop, err := digestDismissed(ctx, q, dismissed, ownerID, l.Digest)
		if err != nil {
			return domain.LookupReceipt{}, err
		}
		if drop {
			receipt.Accepted++
			continue
		}
		stored, err := q.InsertLookup(ctx, sqlcgen.InsertLookupParams{
			Owner: ownerID, Document: l.Digest, Device: deviceID, Word: l.Word, Selection: l.Selection,
			ContextBefore: l.ContextBefore, ContextAfter: l.ContextAfter, LookedUpAt: l.LookedUpAt, ReceivedAt: at,
		})
		if err != nil {
			return domain.LookupReceipt{}, err
		}
		if stored == 0 {
			receipt.Duplicates++
		} else {
			receipt.Accepted++
		}
	}
	return receipt, nil
}

// BookLookups lists the Lookups of the owner's Book's linked digests, one card
// per looked-up occurrence: newest first, limit of them after skipping offset,
// and whether more follow. Repeats of one occurrence are one card, which takes
// its date, Device and raw strings from its newest Lookup. A resolved Lookup's
// occurrence is the token it resolved to in the Book's current analysis; one
// with no token is keyed by its digest, selection and context. A resolved
// occurrence that names no word is left out, so a later Lemma correction brings
// it back. The list is read whole and merged, filtered and paged here, because
// the merge and the word depend on the resolution the Book's current analysis
// gives.
func (s *PostgresStore) BookLookups(ctx context.Context, ownerID, bookID string, offset, limit int) (domain.BookLookupsPage, error) {
	rows, err := s.queries().ListBookLookups(ctx, sqlcgen.ListBookLookupsParams{Owner: ownerID, Book: bookID})
	if err != nil {
		return domain.BookLookupsPage{}, err
	}
	structure, err := bookLookupStructure(ctx, s.pool, ownerID, bookID)
	if err != nil {
		return domain.BookLookupsPage{}, err
	}
	merged := make([]domain.BookLookup, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		resolution := lookupResolution(structure, row)
		key := bookLookupOccurrenceKey(row, resolution)
		if seen[key] {
			continue
		}
		seen[key] = true
		if resolution.Resolved && row.MultiwordFirstWord >= 0 {
			if resolution.Words, err = lookupMultiwordWords(ctx, s.queries(), structure, ownerID, bookID, row); err != nil {
				return domain.BookLookupsPage{}, err
			}
		}
		merged = append(merged, domain.BookLookup{
			Digest: row.DocumentDigest, Word: row.Word, Selection: row.Selection,
			ContextBefore: row.ContextBefore, ContextAfter: row.ContextAfter, LookedUpAt: row.LookedUpAt,
			DeviceName: row.DeviceName, Resolution: resolution,
		})
	}
	// A resolved occurrence with no word is not listed; unresolved and not-yet-
	// tried Lookups stay. Drop them before the page is cut so pages stay full.
	merged = slices.DeleteFunc(merged, func(lookup domain.BookLookup) bool { return !lookup.Resolution.Listed() })
	if offset > len(merged) {
		offset = len(merged)
	}
	merged = merged[offset:]
	page := domain.BookLookupsPage{More: len(merged) > limit}
	if page.More {
		merged = merged[:limit]
	}
	page.Lookups = merged
	return page, nil
}

// bookLookupOccurrenceKey is what makes two listed Lookups one occurrence: the
// token a resolved Lookup names in the Book's current analysis, or for one with
// no token its digest, selection and context. The looked-up word is never part
// of the key, because a dictionary retry changes it (spec #3598).
func bookLookupOccurrenceKey(row sqlcgen.ListBookLookupsRow, resolution domain.LookupResolution) string {
	if resolution.Resolved {
		return fmt.Sprintf("occurrence\x00%s\x00%s\x00%s\x00%d\x00%d", row.AnalysisRunID, row.CorpusID, row.UnitID, row.SentenceOrdinal, row.TokenOrdinal)
	}
	return "lookup\x00" + row.DocumentDigest + "\x00" + row.Selection + "\x00" + row.ContextBefore + "\x00" + row.ContextAfter
}

// registerPluginDocuments registers the batch's documents in digest order, so
// two batches that overlap lock rows alike.
func registerPluginDocuments(ctx context.Context, q *sqlcgen.Queries, owner, deviceID string, documents []domain.PluginDocument) error {
	sorted := slices.SortedFunc(slices.Values(documents), func(a, b domain.PluginDocument) int { return strings.Compare(a.Digest, b.Digest) })
	for _, document := range sorted {
		if err := registerPluginDocument(ctx, q, owner, deviceID, document); err != nil {
			return err
		}
	}
	return nil
}

// registerAndAnchorPluginDocuments registers the batch's documents and queues,
// in the caller's transaction, the anchoring of the Book each one is linked to
// and the placement of its Read spans.
func (s *PostgresStore) registerAndAnchorPluginDocuments(ctx context.Context, tx pgx.Tx, owner, deviceID string, documents []domain.PluginDocument) error {
	// Registering may link a digest, and linking applies its stored Book
	// statuses to learner state. Take the same first learner-state lock before
	// any Document row.
	if err := lockLemmaReviewLearnerState(ctx, tx, owner); err != nil {
		return err
	}
	if err := registerPluginDocuments(ctx, sqlcgen.New(tx), owner, deviceID, documents); err != nil {
		return err
	}
	if err := s.queuePluginDocumentAnchors(ctx, tx, owner, documents); err != nil {
		return err
	}
	return s.queuePluginDocumentReadSpans(ctx, tx, owner, documents)
}

// digestDismissed reports whether the owner dismissed the digest, asking the
// database once per digest and remembering the answer in cache.
func digestDismissed(ctx context.Context, q *sqlcgen.Queries, cache map[string]bool, owner, digest string) (bool, error) {
	if dismissed, known := cache[digest]; known {
		return dismissed, nil
	}
	dismissed, err := q.KosyncDocumentDismissed(ctx, sqlcgen.KosyncDocumentDismissedParams{Owner: owner, Document: digest})
	if err != nil {
		return false, err
	}
	cache[digest] = dismissed
	return dismissed, nil
}
