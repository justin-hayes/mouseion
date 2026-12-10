package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyPrimerSource is the Book a language's Primer words come from and where
// its upcoming text starts (ADR 0178 §3): the Current reading when it is in the
// language, otherwise the Started Book the language read most recently. An
// empty BookID means the language has no Primer source Book, or its Book has no
// current analysis with ready counts, so it has no Primer words.
func (s *PostgresStore) StudyPrimerSource(ctx context.Context, owner, language string) (domain.StudyPrimerSource, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return domain.StudyPrimerSource{}, nil
	}
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.StudyPrimerSource{}, err
	}
	started, current := studyReadingBooks(projection, language)
	books := make([]domain.StudyPrimerBook, len(started))
	for i, book := range started {
		books[i] = domain.StudyPrimerBook{BookID: book.BookID, LastRead: book.LastRead}
	}
	book := domain.StudyPrimerSourceBook(current, books)
	if book == "" {
		return domain.StudyPrimerSource{}, nil
	}
	starts, err := s.studyReadingStarts(ctx, owner, language, []studyStartedBook{{BookID: book}})
	if err != nil {
		return domain.StudyPrimerSource{}, err
	}
	start, ok := starts[book]
	if !ok {
		// No current completed analysis with ready counts, so no upcoming text.
		return domain.StudyPrimerSource{}, nil
	}
	return domain.StudyPrimerSource{BookID: book, StartOffset: start.Offset, StartSentence: start.Sentence}, nil
}

// StudyPrimerSignals reads the Primer horizon of a language's Primer source
// Book: each effective vocabulary identity's count within the next PrimerHorizon
// word tokens and the position of its first occurrence there, counted as
// Upcoming text counts (ADR 0178 §3). It reuses the Upcoming text's start and
// counting rule and stores nothing.
func (s *PostgresStore) StudyPrimerSignals(ctx context.Context, owner, language string) (domain.StudyPrimerSignals, error) {
	source, err := s.StudyPrimerSource(ctx, owner, language)
	if err != nil || source.BookID == "" {
		return domain.StudyPrimerSignals{BookID: source.BookID}, err
	}
	signals := domain.StudyPrimerSignals{
		BookID: source.BookID,
		Words:  map[domain.StudyItem]domain.StudyPrimerSignal{},
	}
	if err := s.countPrimerBook(ctx, owner, canonicalization.NormalizeLanguage(language), source, signals.Words); err != nil {

		return domain.StudyPrimerSignals{}, err
	}
	return signals, nil
}

// countPrimerBook counts the source Book's next PrimerHorizon word tokens in
// keyset pages, recording each identity's count and the position of its first
// occurrence. It stops as soon as the horizon's tokens are counted, so it never
// reads the rest of the Book.
func (s *PostgresStore) countPrimerBook(ctx context.Context, owner, language string, source domain.StudyPrimerSource, words map[domain.StudyItem]domain.StudyPrimerSignal) error {
	start := studyUpcomingStart{Offset: source.StartOffset, Sentence: source.StartSentence}
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	for tokens < domain.PrimerHorizon {
		rows, err := s.upcomingPage(ctx, owner, language, source.BookID, start, afterSentence, afterToken)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.pool, owner, source.BookID); err != nil {
				return err
			}
			loaded = true
		}
		tokens = countPrimerRows(words, language, structure, rows, tokens)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < upcomingPageSize {
			return nil
		}
	}
	return nil
}

// countPrimerRows counts a page's effective word tokens from the tokens already
// counted and returns the new count, stopping at the Primer horizon. A counted
// token whose identity is new records the position it was counted at.
func countPrimerRows(words map[domain.StudyItem]domain.StudyPrimerSignal, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens int) int {
	for _, occurrence := range rows {
		if tokens >= domain.PrimerHorizon {
			break
		}
		item, counted := upcomingOccurrenceIdentity(language, structure, occurrence)
		if !counted {
			continue
		}
		signal := words[item]
		if signal.Count == 0 {
			signal.First = tokens
		}
		signal.Count++
		words[item] = signal
		tokens++
	}
	return tokens
}

// StudyPrimerBatchLedger reports the Primer batches taken and declined on a
// Study day, and the ones merely offered. A day with none is the zero ledger.
func (s *PostgresStore) StudyPrimerBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error) {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyPrimerBatchLedger{}, err
	}
	row, err := sqlcgen.New(s.pool).GetStudyPrimerBatchLedger(ctx, sqlcgen.GetStudyPrimerBatchLedgerParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), StudyDay: day,
	})
	if err != nil {
		return domain.StudyPrimerBatchLedger{}, fmt.Errorf("get study primer batch ledger: %w", err)
	}
	return domain.StudyPrimerBatchLedger{
		StudyDay: studyDay, Offered: row.Offered, Taken: row.Taken, Declined: row.Declined,
	}, nil
}

// RecordStudyPrimerBatchOffer records the batch Today is offering, returning it.
// One open offer per owner, language and Study day is kept: showing the same
// offer again returns it rather than recording another.
func (s *PostgresStore) RecordStudyPrimerBatchOffer(ctx context.Context, owner, language, studyDay string, now time.Time) (domain.StudyPrimerBatch, error) {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	language = canonicalization.NormalizeLanguage(language)
	var batch domain.StudyPrimerBatch
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.LockOpenStudyPrimerBatch(ctx, sqlcgen.LockOpenStudyPrimerBatchParams{Owner: owner, Language: language, StudyDay: day})
		if err == nil {
			batch = studyPrimerBatchFromRow(row)
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock open study primer batch: %w", err)
		}
		row, err = q.InsertStudyPrimerBatch(ctx, sqlcgen.InsertStudyPrimerBatchParams{Owner: owner, Language: language, StudyDay: day, Now: now.UTC()})
		if err != nil {
			return fmt.Errorf("insert study primer batch: %w", err)
		}
		batch = studyPrimerBatchFromRow(row)
		return nil
	})
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	return batch, nil
}

// TakeStudyPrimerBatch marks the day's offered batch taken and writes one card
// per word, in the order given, as its position. It returns the taken batch. A
// batch that is no longer on offer, or is not the learner's, is ErrNotFound;
// domain.ErrStudyBatchLimit means the day's cap is reached. A batch with no
// words is ErrNotFound: taking it would introduce nothing.
func (s *PostgresStore) TakeStudyPrimerBatch(ctx context.Context, owner, language, studyDay string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	if len(words) == 0 || !validUUID(batchID) {
		return domain.StudyPrimerBatch{}, ErrNotFound
	}
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	language = canonicalization.NormalizeLanguage(language)
	var batch domain.StudyPrimerBatch
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := studyPrimerBatchHasRoom(ctx, q, owner, language, day, batchLimit); err != nil {
			return err
		}
		row, err := q.TakeStudyPrimerBatch(ctx, sqlcgen.TakeStudyPrimerBatchParams{
			Now: now.UTC(), Owner: owner, ID: batchID, Language: language, BatchLimit: batchLimit,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("take study primer batch: %w", err)
		}
		batch = studyPrimerBatchFromRow(row)
		return insertStudyPrimerCards(ctx, q, owner, language, batch.ID, words)
	})
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	return batch, nil
}

// studyPrimerBatchHasRoom reports whether the day has fewer Primer batches
// taken or declined than the limit. domain.ErrStudyBatchLimit means it does
// not.
func studyPrimerBatchHasRoom(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, limit int) error {
	ledger, err := q.GetStudyPrimerBatchLedger(ctx, sqlcgen.GetStudyPrimerBatchLedgerParams{Owner: owner, Language: language, StudyDay: day})
	if err != nil {
		return fmt.Errorf("get study primer batch ledger: %w", err)
	}
	if ledger.Taken+ledger.Declined >= limit {
		return domain.ErrStudyBatchLimit
	}
	return nil
}

// insertStudyPrimerCards writes one card per word, in the order given, as its
// position. A word with no valid material leaves no card; the rest still do.
func insertStudyPrimerCards(ctx context.Context, q *sqlcgen.Queries, owner, language, batchID string, words []domain.StudyBatchItem) error {
	for position, word := range words {
		if !validUUID(word.MaterialID) {
			continue
		}
		if _, err := q.InsertStudyPrimerCard(ctx, sqlcgen.InsertStudyPrimerCardParams{
			Owner: owner, Batch: batchID, Language: language,
			CanonicalLemma: word.CanonicalLemma, Upos: word.UPOS, LexicalDiscriminator: word.LexicalDiscriminator,
			Material: word.MaterialID, Position: position,
		}); err != nil {
			return fmt.Errorf("insert study primer card: %w", err)
		}
	}
	return nil
}

// DeclineStudyPrimerBatch marks the day's offered batch declined. It writes no
// card. domain.ErrStudyBatchLimit means the day's cap is reached; a batch no
// longer on offer, or not the learner's, is ErrNotFound.
func (s *PostgresStore) DeclineStudyPrimerBatch(ctx context.Context, owner, language string, batchLimit int, batchID string, now time.Time) error {
	if !validUUID(batchID) {
		return ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	q := sqlcgen.New(s.pool)
	_, err := q.DeclineStudyPrimerBatch(ctx, sqlcgen.DeclineStudyPrimerBatchParams{
		Now: now.UTC(), Owner: owner, ID: batchID, Language: language, BatchLimit: batchLimit,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// The offer is gone, or the day's cap refuses it. The batch's own
		// outcome tells the two apart.
		row, getErr := q.GetStudyPrimerBatch(ctx, sqlcgen.GetStudyPrimerBatchParams{Owner: owner, ID: batchID, Language: language})
		if getErr == nil && row.Outcome == string(domain.StudyPrimerBatchOffered) {
			return domain.ErrStudyBatchLimit
		}
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("decline study primer batch: %w", err)
	}
	return nil
}

// ListStudyPrimerCards returns the cards of the language's taken Primer batches
// on the Study day, oldest batch first and in position order.
func (s *PostgresStore) ListStudyPrimerCards(ctx context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error) {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.pool).ListStudyPrimerCards(ctx, sqlcgen.ListStudyPrimerCardsParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), StudyDay: day,
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer cards: %w", err)
	}
	cards := make([]domain.StudyPrimerCard, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, studyPrimerCardFromRow(row))
	}
	return cards, nil
}

// DiscardStudyPrimerCard records the learner's discard of a word from its
// Primer card, by the word's vocabulary identity like any discard (ADR 0146,
// ADR 0178 §5). Priming writes no Study progress, so the discard removes none:
// it names the word, and Undo deletes it to return the card to the batch. A
// card that is not the learner's, or is not in the language, is ErrNotFound; a
// card already completed is domain.ErrStudyStale, and a repeat is the same
// discard.
func (s *PostgresStore) DiscardStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) (domain.StudyDiscard, error) {
	if !validUUID(cardID) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	q := sqlcgen.New(s.pool)
	card, err := q.GetStudyPrimerCard(ctx, sqlcgen.GetStudyPrimerCardParams{Owner: owner, ID: cardID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("get study primer card: %w", err)
	}
	if card.Language != canonicalization.NormalizeLanguage(language) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	if card.GotItAt.Valid {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	created, err := q.InsertStudyDiscard(ctx, sqlcgen.InsertStudyDiscardParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: card.Language,
		CanonicalLemma: card.CanonicalLemma, Upos: card.Upos, LexicalDiscriminator: card.LexicalDiscriminator,
		DiscardedAt: now.UTC(),
	})
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("insert study discard: %w", err)
	}
	return studyDiscardFromRow(created), nil
}

// ListStudyPrimerCardRecords reads every Primer card of the language with its
// batch's Study day and first answer: the inputs selection takes from the card
// rows across Study days (ADR 0178 §5). One read serves a whole plan, so a plan
// never reads per word. Cards belong to taken batches, so a declined batch
// contributes none.
func (s *PostgresStore) ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyPrimerCardRecords(ctx, sqlcgen.ListStudyPrimerCardRecordsParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer card records: %w", err)
	}
	records := make([]domain.StudyPrimerCardRecord, 0, len(rows))
	for _, row := range rows {
		record := domain.StudyPrimerCardRecord{
			StudyItem: domain.WordItem(row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator),
			StudyDay:  row.StudyDay.Time.Format(time.DateOnly),
		}
		if row.FirstAnswer.Valid {
			record.FirstAnswer, _ = domain.ParseStudyGrade(row.FirstAnswer.String)
		}
		records = append(records, record)
	}
	return records, nil
}

// AnswerStudyPrimerCard records a card's answer: the first answer on its first
// showing, or a later Got it. A later Again is not stored as an answer; it
// moves the card to its batch's end, which is the whole of the reorder. first
// says the caller rendered an unanswered card, so a repeated tap is
// domain.ErrStudyStale; a card that is not the learner's, or is not in the
// language, is ErrNotFound.
func (s *PostgresStore) AnswerStudyPrimerCard(ctx context.Context, owner, language, cardID string, answer domain.StudyGrade, first bool, now time.Time) error {
	if !validUUID(cardID) {
		return ErrNotFound
	}
	if _, ok := domain.ParseStudyGrade(string(answer)); !ok {
		return fmt.Errorf("answer study primer card: unknown grade %q", answer)
	}
	q := sqlcgen.New(s.pool)
	rows, err := q.AnswerStudyPrimerCard(ctx, sqlcgen.AnswerStudyPrimerCardParams{
		Answer: pgtype.Text{String: string(answer), Valid: true}, AnsweredAt: now.UTC(),
		Owner: owner, ID: cardID, Language: canonicalization.NormalizeLanguage(language), First: first,
	})
	if err != nil {
		return fmt.Errorf("answer study primer card: %w", err)
	}
	if rows == 0 {
		if _, err := q.GetStudyPrimerCard(ctx, sqlcgen.GetStudyPrimerCardParams{Owner: owner, ID: cardID}); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("get study primer card: %w", err)
		}
		return domain.ErrStudyStale
	}
	return nil
}

// studyPrimerBatchFromRow reads a stored Primer batch.
func studyPrimerBatchFromRow(row sqlcgen.StudyPrimerBatch) domain.StudyPrimerBatch {
	outcome, _ := domain.ParseStudyPrimerBatchOutcome(row.Outcome)
	batch := domain.StudyPrimerBatch{
		ID: row.ID, OwnerID: row.OwnerID, Language: row.Language,
		StudyDay: row.StudyDay.Time.Format(time.DateOnly), Outcome: outcome, OfferedAt: row.OfferedAt,
	}
	if row.AnsweredAt.Valid {
		batch.AnsweredAt = row.AnsweredAt.Time
	}
	return batch
}

// studyPrimerCardFromRow reads a stored Primer card.
func studyPrimerCardFromRow(row sqlcgen.StudyPrimerCard) domain.StudyPrimerCard {
	card := domain.StudyPrimerCard{
		ID: row.ID, OwnerID: row.OwnerID, BatchID: row.BatchID,
		StudyItem:  domain.WordItem(row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator),
		MaterialID: row.MaterialID, Position: row.Position,
	}
	if row.FirstAnswer.Valid {
		card.FirstAnswer, _ = domain.ParseStudyGrade(row.FirstAnswer.String)
	}
	if row.FirstAnsweredAt.Valid {
		card.FirstAnsweredAt = row.FirstAnsweredAt.Time
	}
	if row.GotItAt.Valid {
		card.GotItAt = row.GotItAt.Time
	}
	return card
}
