package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// Every Study action and known-mark Undo transaction takes its locks in one
// order: the learner's language-wide Study action lock, then each word's
// Study progress in the order domain.StudyKnownMarkWords sorts them, then the
// held rows, then the Daily plan. A grade takes the Study action lock, then one
// word's progress and then the plan; a Discard takes it, then the word's
// progress, held row and plan; a report takes it, then the word's progress,
// report and plan. No two wait on each other in a cycle, and the language-wide
// lock keeps an Undo's later-action check and its reversal free of any other
// Study action.

// MarkStudyWordsKnown holds each word the learner marks known (ADR 0206 §3, §4,
// §7): in one transaction it inserts a Marked known study_discard row for each
// word with no held row, removes its active plan entries for today with reason
// marked_known, and records one mark event under a fresh batch ID with the
// entries it removed. A row's own Mark of one Discarded word replaces that
// Discard in place, keeping its hold start and saved progress (ADR 0206 §6); a
// page's bulk Mark skips a Discarded word, even when it is the only one
// checked, and counts it in SkippedDiscarded. A word already Marked known is
// skipped, and Count is the number of words marked. A word in study keeps its
// Study progress.
//
//nolint:gocognit // each word's row, event and plan removal commit in one transaction with the batch's skip count.
func (s *PostgresStore) MarkStudyWordsKnown(ctx context.Context, owner, language string, words []domain.StudyItem, scope domain.StudyKnownMarkScope, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	items := domain.StudyKnownMarkWords(language, words)
	batch := domain.StudyKnownMarkBatch{
		ID: uuid.NewString(), Language: language, Action: domain.StudyKnownMarkActionMark, RecordedAt: now,
	}
	replace := scope.ReplacesDiscard(len(items))
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyKnownMarkWordsTx(ctx, q, owner, language, items); err != nil {
			return err
		}
		for _, item := range items {
			event, marked, skippedDiscard, err := markStudyWordKnownTx(ctx, q, owner, batch.ID, item, replace, now)
			if err != nil {
				return err
			}
			if skippedDiscard {
				batch.SkippedDiscarded++
			}
			if !marked {
				continue
			}
			if batch.Count == 0 {
				batch.RecordedAt = event.RecordedAt
			}
			batch.Items = append(batch.Items, item)
			batch.Count++
		}
		return nil
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}

// markStudyWordKnownTx marks one word known in the batch: it replaces the
// word's Discard when replace allows, inserts a Marked known row when the word
// is not held, or skips a held word, reporting whether the skipped word is
// Discarded. A marked word loses today's active plan entries, which its event
// names.
func markStudyWordKnownTx(ctx context.Context, q *sqlcgen.Queries, owner, batchID string, item domain.StudyItem, replace bool, now time.Time) (sqlcgen.StudyKnownMarkEvent, bool, bool, error) {
	held, err := q.LockStudyDiscardOfIdentity(ctx, sqlcgen.LockStudyDiscardOfIdentityParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: item.Language,
		CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	heldSince, replaced := now, false
	var prior pgtype.Timestamptz
	switch {
	case err == nil && held.Disposition == string(domain.StudyDiscardDiscarded) && replace:
		row, err := q.MarkStudyDiscardKnown(ctx, sqlcgen.MarkStudyDiscardKnownParams{Owner: owner, ID: held.ID})
		if err != nil {
			return sqlcgen.StudyKnownMarkEvent{}, false, false, fmt.Errorf("mark study discard known: %w", err)
		}
		heldSince, replaced = row.DiscardedAt.UTC(), true
		prior = pgtype.Timestamptz{Time: held.DispositionAt.UTC(), Valid: true}
	case err == nil:
		return sqlcgen.StudyKnownMarkEvent{}, false, held.Disposition == string(domain.StudyDiscardDiscarded), nil
	case !errors.Is(err, pgx.ErrNoRows):
		return sqlcgen.StudyKnownMarkEvent{}, false, false, fmt.Errorf("lock held row for known mark: %w", err)
	default:
		_, err := q.InsertStudyKnownMark(ctx, sqlcgen.InsertStudyKnownMarkParams{
			Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
			Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator, DiscardedAt: now,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			// A Discard of the word committed since the held-row read.
			return sqlcgen.StudyKnownMarkEvent{}, false, false, nil
		}
		if err != nil {
			return sqlcgen.StudyKnownMarkEvent{}, false, false, fmt.Errorf("insert study known mark: %w", err)
		}
	}
	event, err := insertStudyKnownMarkEventTx(ctx, q, owner, batchID, item, replaced, heldSince, prior, now)
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, false, false, err
	}
	return event, true, false, nil
}

// insertStudyKnownMarkEventTx removes the marked word's active entries from
// today's plan and records its mark event naming them.
func insertStudyKnownMarkEventTx(ctx context.Context, q *sqlcgen.Queries, owner, batchID string, item domain.StudyItem, replaced bool, heldSince time.Time, prior pgtype.Timestamptz, now time.Time) (sqlcgen.StudyKnownMarkEvent, error) {
	removed, err := removeStudyDayPlanRecognitionItemsForIdentityReturningTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, now)
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, err
	}
	if removed == nil {
		removed = []string{}
	}
	event, err := q.InsertStudyKnownMarkEvent(ctx, sqlcgen.InsertStudyKnownMarkEventParams{
		Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		ReplacedDiscard: replaced, HeldSince: heldSince, OccurredAt: now,
		RemovedPlanItemIds: removed, PriorDispositionAt: prior,
	})
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, fmt.Errorf("insert study known mark event: %w", err)
	}
	return event, nil
}

// lockStudyActionScopeTx takes the learner's language-wide Study action lock.
// Every Study write and every Undo whose later-action check it guards takes
// this lock before any row lock, so no later Study action commits between a
// known-mark or discard Undo's check and its reversal, and bulk actions never
// wait on each other's rows (ADR 0206 §8).
func lockStudyActionScopeTx(ctx context.Context, q *sqlcgen.Queries, owner, language string) error {
	if err := q.LockStudyKnownMarkScope(ctx, sqlcgen.LockStudyKnownMarkScopeParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	}); err != nil {
		return fmt.Errorf("lock study action scope: %w", err)
	}
	return nil
}

// lockStudyActionScopeForProgressTx takes the learner's language-wide Study
// action lock for the language of the named progress row, when the row exists.
// A missing row has no language to lock, and the caller's own read reports it.
func lockStudyActionScopeForProgressTx(ctx context.Context, q *sqlcgen.Queries, owner, progressID string) error {
	row, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: progressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read study progress language: %w", err)
	}
	return lockStudyActionScopeTx(ctx, q, owner, row.Language)
}

// lockStudyKnownMarkWordsTx takes the learner's language-wide Study action
// lock and then each word's Study progress, in the order items are sorted,
// before any held row or plan is touched.
func lockStudyKnownMarkWordsTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, items []domain.StudyItem) error {
	if err := lockStudyActionScopeTx(ctx, q, owner, language); err != nil {
		return err
	}
	for _, item := range items {
		if _, _, err := lockStudyProgressOfWordTx(ctx, q, owner, item); err != nil {
			return err
		}
	}
	return nil
}

// lockStudyProgressOfWordTx locks the word's Study progress, reporting whether
// it has any.
func lockStudyProgressOfWordTx(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem) (sqlcgen.StudyProgress, bool, error) {
	row, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: item.Language,
		CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.StudyProgress{}, false, nil
	}
	if err != nil {
		return sqlcgen.StudyProgress{}, false, fmt.Errorf("lock study progress for known mark: %w", err)
	}
	return row, true, nil
}

// MarkStudyCardKnown holds the word whose card, an introduction or a review,
// the learner marked known (ADR 0206 §10, §4, §5). The progress is locked
// first, as a grade locks it, so a card answered or replaced since it was
// shown is domain.ErrStudyStale, while material refreshed to another material
// of the same word counts (ADR 0193 §B3), and an unknown card, or one of
// another language, is domain.ErrNotFound. A held word is ignored with no row
// written.
// When the card is the word's introduction, its never-graded progress is
// removed and its material and introduced time are saved on the Marked known
// row so Undo restores them; a word with graded reviews keeps its progress and
// is held. Today's active plan entries for the identity leave with reason
// marked_known and one mark event naming them is recorded under a fresh batch
// ID.
func (s *PostgresStore) MarkStudyCardKnown(ctx context.Context, owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	record.Language = canonicalization.NormalizeLanguage(record.Language)
	if !validUUID(record.ProgressID) || record.Language == "" {
		return domain.StudyKnownMarkBatch{}, ErrNotFound
	}
	var batch domain.StudyKnownMarkBatch
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyActionScopeTx(ctx, q, owner, record.Language); err != nil {
			return err
		}
		var err error
		batch, err = markStudyCardKnown(ctx, q, owner, record)
		return err
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}

// refuseStaleStudyCardMark rejects a mark of a card that is not a word, was
// answered or withdrawn since it was shown, or names unknown, another word's
// or replaced material. Material refreshed to another material of the same
// word counts (ADR 0193 §B3).
func refuseStaleStudyCardMark(ctx context.Context, q *sqlcgen.Queries, owner string, progress domain.StudyProgress, record domain.StudyKnownMarkRecord) error {
	if progress.ItemKind != domain.StudyItemWord ||
		domain.StudyCardStale(progress, record.ExpectedReps, "", domain.StudyCardMaterialExact, false, false) {
		return domain.ErrStudyStale
	}
	return refuseStaleStudyAnswerMaterial(ctx, q, owner, progress, record.MaterialID)
}

func markStudyCardKnown(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyKnownMarkBatch{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("lock study progress for known card mark: %w", err)
	}
	progress := studyProgressFromRow(row)
	if progress.Language != record.Language {
		return domain.StudyKnownMarkBatch{}, ErrNotFound
	}
	markedAt := record.MarkedAt.UTC()
	if err := refuseStaleStudyCardMark(ctx, q, owner, progress, record); err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	params := sqlcgen.LockStudyDiscardOfIdentityParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language,
		CanonicalLemma: progress.CanonicalLemma, Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
	}
	ignored := domain.StudyKnownMarkBatch{Language: progress.Language, Action: domain.StudyKnownMarkActionMark}
	// A held card (already Marked known or Discarded) is ignored as it stands.
	if _, err := q.LockStudyDiscardOfIdentity(ctx, params); err == nil {
		return ignored, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("lock held row for known card mark: %w", err)
	}
	insert := sqlcgen.InsertStudyKnownMarkParams{
		Owner: owner, Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator, DiscardedAt: markedAt,
	}
	if progress.Memory.Reps == 0 {
		removed, err := q.DeleteUnreviewedStudyProgress(ctx, sqlcgen.DeleteUnreviewedStudyProgressParams{Owner: owner, ID: record.ProgressID})
		if err != nil {
			return domain.StudyKnownMarkBatch{}, fmt.Errorf("remove unreviewed study progress for known mark: %w", err)
		}
		if removed > 0 {
			insert.ProgressMaterialID = uuidArg(progress.MaterialID)
			insert.ProgressIntroducedAt = pgtype.Timestamptz{Time: progress.IntroducedAt.UTC(), Valid: true}
		}
	}
	if _, err := q.InsertStudyKnownMark(ctx, insert); errors.Is(err, pgx.ErrNoRows) {
		return ignored, nil
	} else if err != nil {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("insert study known mark for card: %w", err)
	}
	batchID := uuid.NewString()
	item := domain.WordItem(progress.Language, progress.CanonicalLemma, progress.UPOS, progress.LexicalDiscriminator)
	event, err := insertStudyKnownMarkEventTx(ctx, q, owner, batchID, item, false, markedAt, pgtype.Timestamptz{}, markedAt)
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: item.Language, Action: domain.StudyKnownMarkActionMark,
		Count: 1, Items: []domain.StudyItem{item}, RecordedAt: event.RecordedAt,
	}, nil
}

// UnmarkStudyWords ends the hold on each Marked known word (ADR 0206 §5, §7):
// in one transaction it deletes the word's Marked known row, moves a word in
// study's due date later by the time it was held, and records one unmark event
// under a fresh batch ID with the held-since time, the due shift applied and
// the deleted row's own disposition time and saved introduction progress. A
// word without a Marked known row (including a Discarded word) is skipped, and
// a word whose Marked known row kept removed introduction progress gains no
// progress back, so it is a new-word candidate again.
func (s *PostgresStore) UnmarkStudyWords(ctx context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	items := domain.StudyKnownMarkWords(language, words)
	batch := domain.StudyKnownMarkBatch{
		ID: uuid.NewString(), Language: language, Action: domain.StudyKnownMarkActionUnmark, RecordedAt: now,
	}
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyKnownMarkWordsTx(ctx, q, owner, language, items); err != nil {
			return err
		}
		for _, item := range items {
			event, unmarked, err := unmarkStudyWordTx(ctx, q, owner, batch.ID, item, now)
			if err != nil {
				return err
			}
			if !unmarked {
				continue
			}
			if batch.Count == 0 {
				batch.RecordedAt = event.RecordedAt
			}
			batch.Items = append(batch.Items, item)
			batch.Count++
		}
		return nil
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}

// unmarkStudyWordTx unmarks one word in the batch, reporting false for a word
// that is not Marked known.
func unmarkStudyWordTx(ctx context.Context, q *sqlcgen.Queries, owner, batchID string, item domain.StudyItem, now time.Time) (sqlcgen.StudyKnownMarkEvent, bool, error) {
	kept, keptOK, err := lockStudyProgressOfWordTx(ctx, q, owner, item)
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, false, err
	}
	row, err := q.DeleteStudyKnownMarkOfIdentity(ctx, sqlcgen.DeleteStudyKnownMarkOfIdentityParams{
		Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.StudyKnownMarkEvent{}, false, nil
	}
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, false, fmt.Errorf("delete study known mark: %w", err)
	}
	var dueShift pgtype.Interval
	if keptOK {
		shift, err := moveRestoredStudyDue(ctx, q, owner, kept, studyDiscardFromRow(row), now)
		if err != nil {
			return sqlcgen.StudyKnownMarkEvent{}, false, err
		}
		dueShift = pgtype.Interval{Microseconds: shift.Microseconds(), Valid: true}
	}
	event, err := q.InsertStudyKnownUnmarkEvent(ctx, sqlcgen.InsertStudyKnownUnmarkEventParams{
		Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		HeldSince: row.DiscardedAt, DueShift: dueShift, OccurredAt: now,
		PriorDispositionAt: row.DispositionAt, ProgressMaterialID: row.ProgressMaterialID, ProgressIntroducedAt: row.ProgressIntroducedAt,
	})
	if err != nil {
		return sqlcgen.StudyKnownMarkEvent{}, false, fmt.Errorf("insert study known unmark event: %w", err)
	}
	return event, true, nil
}

// StudyKnownMarkBatchUndoable returns the learner's mark or unmark batch when
// Undo is still offered: the batch's events exist for the learner and no other
// Study action in the language followed its recorded time, ignoring the batch
// itself (ADR 0206 §8). A missing, foreign or invalid batch is not offered.
func (s *PostgresStore) StudyKnownMarkBatchUndoable(ctx context.Context, owner, batchID string) (domain.StudyKnownMarkBatch, bool, error) {
	if !validUUID(batchID) {
		return domain.StudyKnownMarkBatch{}, false, nil
	}
	q := sqlcgen.New(s.pool)
	events, err := q.ListStudyKnownMarkEventsByBatch(ctx, sqlcgen.ListStudyKnownMarkEventsByBatchParams{Owner: owner, BatchID: batchID})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, false, fmt.Errorf("list study known mark events: %w", err)
	}
	if len(events) == 0 {
		return domain.StudyKnownMarkBatch{}, false, nil
	}
	batch := studyKnownMarkBatchFromEvents(events)
	acted, err := studyKnownMarkActionSince(ctx, q, owner, batch)
	if err != nil {
		return domain.StudyKnownMarkBatch{}, false, err
	}
	return batch, !acted, nil
}

// studyKnownMarkActionSince reports whether another Study action of the
// learner in the batch's language followed the batch.
func studyKnownMarkActionSince(ctx context.Context, q *sqlcgen.Queries, owner string, batch domain.StudyKnownMarkBatch) (bool, error) {
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{
		Owner: owner, Language: batch.Language, Since: batch.RecordedAt,
		Report: nullableUUIDArg(""), Discard: nullableUUIDArg(""), KnownMarkBatch: uuidArg(batch.ID),
	})
	if err != nil {
		return false, fmt.Errorf("study action since: %w", err)
	}
	return acted, nil
}

// UndoStudyKnownMarkBatch reverses exactly one mark or unmark batch as if it
// never happened (ADR 0206 §8): a mark deletes its Marked known row or puts a
// replaced Discard back with its own disposition time and restores, in place,
// exactly the plan entries it removed on the same Study day; an unmark puts the
// Marked known row back as it found it, moves its due date back by the
// recorded shift and removes today's active plan entries with reason
// marked_known. The batch's events are deleted, so the undone action no longer
// closes an earlier Undo. The later-action check runs under the learner's
// language-wide known-mark lock and every word's progress lock, so nothing
// else of the batch's can change between the check and the reversal; a word
// whose held row is not what the batch left is domain.ErrStudyStale, as is a
// batch another Study action of the learner in the language followed.
// domain.ErrNotFound means the batch is missing or foreign.
//
//nolint:gocognit // the locked later-action check, exact reversal and event deletion commit together.
func (s *PostgresStore) UndoStudyKnownMarkBatch(ctx context.Context, owner, batchID string, now time.Time) error {
	if !validUUID(batchID) {
		return ErrNotFound
	}
	now = now.UTC()
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		params := sqlcgen.ListStudyKnownMarkEventsByBatchParams{Owner: owner, BatchID: batchID}
		events, err := q.ListStudyKnownMarkEventsByBatch(ctx, params)
		if err != nil {
			return fmt.Errorf("list study known mark events: %w", err)
		}
		if len(events) == 0 {
			return ErrNotFound
		}
		batch := studyKnownMarkBatchFromEvents(events)
		if err := lockStudyKnownMarkWordsTx(ctx, q, owner, batch.Language, domain.StudyKnownMarkWords(batch.Language, batch.Items)); err != nil {
			return err
		}
		// Read again under the lock: a concurrent Undo of the same batch has
		// committed or not started.
		if events, err = q.ListStudyKnownMarkEventsByBatch(ctx, params); err != nil {
			return fmt.Errorf("list study known mark events: %w", err)
		}
		if len(events) == 0 {
			return ErrNotFound
		}
		acted, err := studyKnownMarkActionSince(ctx, q, owner, batch)
		if err != nil {
			return err
		}
		if acted {
			return domain.ErrStudyStale
		}
		for _, event := range events {
			if err := undoStudyKnownMarkEvent(ctx, q, owner, event, now); err != nil {
				return err
			}
		}
		if _, err := q.DeleteStudyKnownMarkEventsByBatch(ctx, sqlcgen.DeleteStudyKnownMarkEventsByBatchParams{Owner: owner, BatchID: batchID}); err != nil {
			return fmt.Errorf("delete study known mark events: %w", err)
		}
		return nil
	})
}

// studyKnownMarkBatchFromEvents describes one batch from its oldest event.
func studyKnownMarkBatchFromEvents(events []sqlcgen.StudyKnownMarkEvent) domain.StudyKnownMarkBatch {
	items := make([]domain.StudyItem, 0, len(events))
	for _, event := range events {
		items = append(items, domain.WordItem(event.Language, event.CanonicalLemma, domain.UPOS(event.Upos), event.LexicalDiscriminator))
	}
	batch := domain.StudyKnownMarkBatch{
		ID: events[0].BatchID, Language: events[0].Language, Action: events[0].Action,
		Count: len(events), Items: items, RecordedAt: events[0].RecordedAt,
	}
	for _, event := range events[1:] {
		if event.RecordedAt.Before(batch.RecordedAt) {
			batch.RecordedAt = event.RecordedAt
		}
	}
	return batch
}

// undoStudyKnownMarkEvent reverses one event's held row and plan effect. The
// word's progress is already locked.
func undoStudyKnownMarkEvent(ctx context.Context, q *sqlcgen.Queries, owner string, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	item := domain.WordItem(event.Language, event.CanonicalLemma, domain.UPOS(event.Upos), event.LexicalDiscriminator)
	switch event.Action {
	case domain.StudyKnownMarkActionMark:
		return undoStudyKnownMark(ctx, q, owner, item, event, now)
	case domain.StudyKnownMarkActionUnmark:
		return undoStudyKnownUnmark(ctx, q, owner, item, event, now)
	default:
		return fmt.Errorf("undo study known mark: unknown action %q", event.Action)
	}
}

// undoStudyKnownMark drops a mark's held row or restores a Discard it replaced,
// restores the introduction progress its row saved, and restores in place the
// plan entries the mark removed. A word that is no longer Marked known is
// domain.ErrStudyStale.
//
//nolint:nestif // a mark either puts its replaced Discard back or drops its row and restores saved introduction progress.
func undoStudyKnownMark(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	if event.ReplacedDiscard {
		dispositionAt := event.HeldSince.UTC()
		if event.PriorDispositionAt.Valid {
			dispositionAt = event.PriorDispositionAt.Time.UTC()
		}
		rows, err := q.RestoreStudyDiscardFromKnownMark(ctx, sqlcgen.RestoreStudyDiscardFromKnownMarkParams{
			DispositionAt: dispositionAt, Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
			Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		})
		if err != nil {
			return fmt.Errorf("restore study discard from known mark: %w", err)
		}
		if rows == 0 {
			return domain.ErrStudyStale
		}
	} else {
		row, err := q.DeleteStudyKnownMarkOfIdentity(ctx, sqlcgen.DeleteStudyKnownMarkOfIdentityParams{
			Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
			Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrStudyStale
		}
		if err != nil {
			return fmt.Errorf("delete study known mark: %w", err)
		}
		if err := restoreDiscardedStudyWord(ctx, q, owner, row); err != nil {
			return err
		}
	}
	return restoreStudyDayPlanItemsByIDTx(ctx, q, owner, item.Language, event.RemovedPlanItemIds, domain.StudyDayPlanRemovedMarkedKnown, event.OccurredAt, now)
}

// undoStudyKnownUnmark puts the Marked known row back as the unmark found it,
// moves a studied word's due date back by the recorded shift, and removes
// today's active plan entries with reason marked_known. A word held again since,
// or a shifted word with no progress left, is domain.ErrStudyStale.
func undoStudyKnownUnmark(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	dispositionAt := event.HeldSince.UTC()
	if event.PriorDispositionAt.Valid {
		dispositionAt = event.PriorDispositionAt.Time.UTC()
	}
	rows, err := q.ReinsertStudyKnownMark(ctx, sqlcgen.ReinsertStudyKnownMarkParams{
		Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		HeldSince: event.HeldSince.UTC(), DispositionAt: dispositionAt,
		ProgressMaterialID: event.ProgressMaterialID, ProgressIntroducedAt: event.ProgressIntroducedAt,
	})
	if err != nil {
		return fmt.Errorf("reinsert study known mark: %w", err)
	}
	if rows == 0 {
		return domain.ErrStudyStale
	}
	if event.DueShift.Valid {
		kept, keptOK, err := lockStudyProgressOfWordTx(ctx, q, owner, item)
		if err != nil {
			return err
		}
		if !keptOK {
			return domain.ErrStudyStale
		}
		due := studyProgressFromRow(kept).Memory.Due.Add(-studyDueShift(event.DueShift)).UTC()
		if err := q.UpdateStudyProgressDue(ctx, sqlcgen.UpdateStudyProgressDueParams{Owner: owner, ID: kept.ID, Due: due}); err != nil {
			return fmt.Errorf("move study due: %w", err)
		}
	}
	return removeStudyDayPlanRecognitionItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, now)
}

// studyDueShift reads the due-date shift stored in an unmark event.
func studyDueShift(interval pgtype.Interval) time.Duration {
	return time.Duration(interval.Microseconds)*time.Microsecond + time.Duration(interval.Days)*24*time.Hour
}
