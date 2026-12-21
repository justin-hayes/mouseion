package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// MarkStudyWordsKnown holds each word the learner marks known (ADR 0206 §3, §4,
// §7): in one transaction it inserts a Marked known study_discard row for each
// word with no held row, removes its active plan entries for today with reason
// marked_known, and records one mark event under a fresh batch ID. A single
// word whose held row is a Discard replaces that Discard in place, keeping its
// hold start and saved progress (ADR 0206 §6); a word with any other held row
// (already Marked known, or Discarded in a batch of more than one word) is
// skipped, and Count is the number of words marked. Items names the marked
// words in recorded order, and SkippedDiscarded counts the posted Discarded
// words a batch of more than one word skipped. A word in study keeps its Study
// progress.
//
//nolint:gocognit // the hold, plan removal and event commit together.
func (s *PostgresStore) MarkStudyWordsKnown(ctx context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	batchID := uuid.NewString()
	batch := domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionMark, RecordedAt: now,
	}
	single := len(words) == 1
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		for _, word := range words {
			if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
				continue
			}
			item := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
			// Lock the word's progress, if any, before the plan row or held row,
			// the order every plan and hold mutation follows.
			_, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
				Owner: owner, ItemKind: "word", Language: item.Language,
				CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock study progress for known mark: %w", err)
			}
			heldSince := now
			replaced := false
			if single {
				row, err := q.MarkStudyDiscardKnown(ctx, sqlcgen.MarkStudyDiscardKnownParams{
					DispositionAt: now, Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
					Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				})
				switch {
				case err == nil:
					replaced = true
					heldSince = row.DiscardedAt.UTC()
				case errors.Is(err, pgx.ErrNoRows):
				default:
					return fmt.Errorf("mark study discard known: %w", err)
				}
			}
			if !replaced {
				inserted, skipped, err := insertKnownMarkOrSkip(ctx, q, owner, item, now, single)
				if err != nil {
					return err
				}
				if !inserted {
					batch.SkippedDiscarded += skipped
					continue
				}
			}
			if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, now); err != nil {
				return err
			}
			event, err := q.InsertStudyKnownMarkEvent(ctx, sqlcgen.InsertStudyKnownMarkEventParams{
				Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				ReplacedDiscard: replaced, HeldSince: heldSince, OccurredAt: now,
			})
			if err != nil {
				return fmt.Errorf("insert study known mark event: %w", err)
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

// insertKnownMarkOrSkip inserts one word's Marked known row, or reports why a
// held row made the mark skip it. A held Discard in a batch of more than one
// word is counted as one skipped Discarded word for the batch's notice
// (ADR 0206 §8).
func insertKnownMarkOrSkip(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, now time.Time, single bool) (inserted bool, skippedDiscarded int, err error) {
	_, err = q.InsertStudyKnownMark(ctx, sqlcgen.InsertStudyKnownMarkParams{
		Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		DiscardedAt: now,
	})
	if err == nil {
		return true, 0, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, 0, fmt.Errorf("insert study known mark: %w", err)
	}
	if single {
		return false, 0, nil
	}
	existing, err := q.LockStudyDiscardOfIdentity(ctx, sqlcgen.LockStudyDiscardOfIdentityParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: item.Language,
		CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, fmt.Errorf("lock skipped study discard: %w", err)
	}
	if existing.Disposition == string(domain.StudyDiscardDiscarded) {
		return false, 1, nil
	}
	return false, 0, nil
}

// MarkStudyCardKnown holds the word whose card, an introduction or a review,
// the learner marked known (ADR 0206 §10, §4, §5). The progress is locked
// first, as a grade locks it, so a card answered or replaced since it was
// shown is domain.ErrStudyStale and an unknown card is domain.ErrNotFound. A
// held word is ignored with no row written. When the card is the word's
// introduction, its never-graded progress is removed and its material and
// introduced time are saved on the Marked known row so Undo restores them; a
// word with graded reviews keeps its progress and is held. Today's active plan
// entries for the identity leave with reason marked_known and one mark event
// is recorded under a fresh batch ID.
func (s *PostgresStore) MarkStudyCardKnown(ctx context.Context, owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	if !validUUID(record.ProgressID) {
		return domain.StudyKnownMarkBatch{}, ErrNotFound
	}
	var batch domain.StudyKnownMarkBatch
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		batch, err = markStudyCardKnown(ctx, sqlcgen.New(tx), owner, record)
		return err
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}

//nolint:gocognit // the card checks, progress removal, hold, plan removal and event commit together.
func markStudyCardKnown(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyKnownMarkBatch{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("lock study progress for known card mark: %w", err)
	}
	progress := studyProgressFromRow(row)
	markedAt := record.MarkedAt.UTC()
	ignored := domain.StudyKnownMarkBatch{Language: progress.Language, Action: domain.StudyKnownMarkActionMark}
	if progress.IsIdiom() || progress.Withdrawn ||
		progress.Memory.Reps != record.ExpectedReps || (record.MaterialID != "" && progress.MaterialID != record.MaterialID) {
		return domain.StudyKnownMarkBatch{}, domain.ErrStudyStale
	}
	if progress.ItemKind != domain.StudyItemWord {
		return domain.StudyKnownMarkBatch{}, domain.ErrStudyStale
	}
	params := sqlcgen.LockStudyDiscardOfIdentityParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language,
		CanonicalLemma: progress.CanonicalLemma, Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
	}
	// A held card (already Marked known or Discarded) is ignored as it stands.
	if _, err := q.LockStudyDiscardOfIdentity(ctx, params); err == nil {
		return ignored, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("lock held row for known card mark: %w", err)
	}
	insert := sqlcgen.InsertStudyKnownMarkParams{
		Owner: owner, Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
		DiscardedAt: markedAt, DispositionAt: markedAt,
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
	if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, progress.Language, item, domain.StudyDayPlanRemovedMarkedKnown, markedAt); err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	event, err := q.InsertStudyKnownMarkEvent(ctx, sqlcgen.InsertStudyKnownMarkEventParams{
		Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		ReplacedDiscard: false, HeldSince: markedAt, OccurredAt: markedAt,
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, fmt.Errorf("insert study known mark event: %w", err)
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: item.Language, Action: domain.StudyKnownMarkActionMark,
		Count: 1, Items: []domain.StudyItem{item}, RecordedAt: event.RecordedAt,
	}, nil
}

// UnmarkStudyWords ends the hold on each Marked known word (ADR 0206 §5, §7):
// in one transaction it deletes the word's Marked known row, moves a word in
// study's due date later by the time it was held, and records one unmark event
// under a fresh batch ID with the held-since time and the due shift applied. A
// word without a Marked known row (including a Discarded word) is skipped, and a
// word whose Marked known row kept removed introduction progress gains no
// progress back, so it is a new-word candidate again.
//
//nolint:gocognit // the hold, due shift and event commit together.
func (s *PostgresStore) UnmarkStudyWords(ctx context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	batchID := uuid.NewString()
	batch := domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionUnmark, RecordedAt: now,
	}
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		for _, word := range words {
			if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
				continue
			}
			item := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
			kept, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
				Owner: owner, ItemKind: "word", Language: item.Language,
				CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			hasProgress := err == nil
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock study progress for known unmark: %w", err)
			}
			row, err := q.DeleteStudyKnownMarkOfIdentity(ctx, sqlcgen.DeleteStudyKnownMarkOfIdentityParams{
				Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("delete study known mark: %w", err)
			}
			var dueShift pgtype.Interval
			if hasProgress {
				shift, err := moveRestoredStudyDue(ctx, q, owner, kept, studyDiscardFromRow(row), now)
				if err != nil {
					return err
				}
				dueShift = pgtype.Interval{Microseconds: shift.Microseconds(), Valid: true}
			}
			event, err := q.InsertStudyKnownUnmarkEvent(ctx, sqlcgen.InsertStudyKnownUnmarkEventParams{
				Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				HeldSince: row.DiscardedAt, DueShift: dueShift, OccurredAt: now,
			})
			if err != nil {
				return fmt.Errorf("insert study known unmark event: %w", err)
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
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{
		Owner: owner, Language: batch.Language, Since: batch.RecordedAt,
		Report: nullableUUIDArg(""), Discard: nullableUUIDArg(""), KnownMarkBatch: uuidArg(batch.ID),
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, false, fmt.Errorf("study action since: %w", err)
	}
	return batch, !acted, nil
}

// UndoStudyKnownMarkBatch reverses exactly one mark or unmark batch as if it
// never happened (ADR 0206 §8): a mark deletes its Marked known row or puts a
// replaced Discard back with its hold start, an unmark re-holds the word with
// its held-since time, moves its due date back by the recorded shift and
// removes today's active plan entries with reason marked_known, and each
// mark's plan entries restored in place on the same Study day only. The
// batch's events are deleted. It is domain.ErrStudyStale once another Study
// action of the learner in the language followed the batch, and
// domain.ErrNotFound when the batch is missing or foreign.
//
//nolint:gocognit // the lock, window check, event reversal and delete commit together.
func (s *PostgresStore) UndoStudyKnownMarkBatch(ctx context.Context, owner, batchID string, now time.Time) error {
	if !validUUID(batchID) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		events, err := q.LockStudyKnownMarkEventsByBatch(ctx, sqlcgen.LockStudyKnownMarkEventsByBatchParams{Owner: owner, BatchID: batchID})
		if err != nil {
			return fmt.Errorf("lock study known mark events: %w", err)
		}
		if len(events) == 0 {
			return ErrNotFound
		}
		batch := studyKnownMarkBatchFromEvents(events)
		acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{
			Owner: owner, Language: batch.Language, Since: batch.RecordedAt,
			Report: nullableUUIDArg(""), Discard: nullableUUIDArg(""), KnownMarkBatch: uuidArg(batchID),
		})
		if err != nil {
			return fmt.Errorf("study action since: %w", err)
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
// word's progress is locked first, the order every hold and plan mutation
// follows.
func undoStudyKnownMarkEvent(ctx context.Context, q *sqlcgen.Queries, owner string, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	item := domain.WordItem(event.Language, event.CanonicalLemma, domain.UPOS(event.Upos), event.LexicalDiscriminator)
	params := sqlcgen.LockStudyProgressOfIdentityParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: item.Language,
		CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	}
	kept, err := q.LockStudyProgressOfIdentity(ctx, params)
	hasProgress := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lock study progress for known mark undo: %w", err)
	}
	switch event.Action {
	case domain.StudyKnownMarkActionMark:
		return undoStudyKnownMark(ctx, q, owner, item, event, now)
	case domain.StudyKnownMarkActionUnmark:
		return undoStudyKnownUnmark(ctx, q, owner, item, kept, hasProgress, event, now)
	default:
		return fmt.Errorf("undo study known mark: unknown action %q", event.Action)
	}
}

// undoStudyKnownMark drops a mark's held row or restores a Discard it replaced,
// restores the introduction progress its row saved, and restores today's plan
// entries the mark removed in place.
func undoStudyKnownMark(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	if event.ReplacedDiscard {
		if err := q.RestoreStudyDiscardFromKnownMark(ctx, sqlcgen.RestoreStudyDiscardFromKnownMarkParams{
			DispositionAt: event.HeldSince.UTC(), Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
			Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		}); err != nil {
			return fmt.Errorf("restore study discard from known mark: %w", err)
		}
		return restoreStudyDayPlanItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, event.OccurredAt, now)
	}
	row, err := q.DeleteStudyKnownMarkOfIdentity(ctx, sqlcgen.DeleteStudyKnownMarkOfIdentityParams{
		Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("delete study known mark: %w", err)
	}
	if err == nil {
		if err := restoreDiscardedStudyWord(ctx, q, owner, row); err != nil {
			return err
		}
	}
	return restoreStudyDayPlanItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, event.OccurredAt, now)
}

// undoStudyKnownUnmark re-inserts the Marked known row with its held-since
// time, moves a studied word's due date back by the recorded shift, and
// removes today's active plan entries with reason marked_known.
func undoStudyKnownUnmark(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, kept sqlcgen.StudyProgress, hasProgress bool, event sqlcgen.StudyKnownMarkEvent, now time.Time) error {
	if err := q.ReinsertStudyKnownMark(ctx, sqlcgen.ReinsertStudyKnownMarkParams{
		Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
		Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		HeldSince: event.HeldSince.UTC(),
	}); err != nil {
		return fmt.Errorf("reinsert study known mark: %w", err)
	}
	if event.DueShift.Valid && hasProgress {
		due := studyProgressFromRow(kept).Memory.Due.Add(-studyDueShift(event.DueShift)).UTC()
		if err := q.UpdateStudyProgressDue(ctx, sqlcgen.UpdateStudyProgressDueParams{Owner: owner, ID: kept.ID, Due: due}); err != nil {
			return fmt.Errorf("move study due: %w", err)
		}
	}
	return removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, now)
}

// studyDueShift reads the due-date shift stored in an unmark event.
func studyDueShift(interval pgtype.Interval) time.Duration {
	return time.Duration(interval.Microseconds)*time.Microsecond + time.Duration(interval.Days)*24*time.Hour
}
