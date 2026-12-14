package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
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

// StudyPrimerSignals reads the Primer span of a language's Primer source Book:
// each effective vocabulary identity's count within the next span word tokens
// and the position of its first occurrence there, counted as Upcoming text
// counts (ADR 0178 §3, ADR 0190 §2). It reuses the Upcoming text's start and
// counting rule and stores nothing.
func (s *PostgresStore) StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error) {
	source, err := s.StudyPrimerSource(ctx, owner, language)
	if err != nil || source.BookID == "" {
		return domain.StudyPrimerSignals{Source: source}, err
	}
	signals := domain.StudyPrimerSignals{
		Source: source,
		Words:  map[domain.StudyItem]domain.StudyPrimerSignal{},
	}
	if err := s.countPrimerBook(ctx, owner, canonicalization.NormalizeLanguage(language), source, span, signals.Words); err != nil {
		return domain.StudyPrimerSignals{}, err
	}
	return signals, nil
}

// countPrimerBook counts the source Book's next span word tokens in keyset
// pages, recording each identity's count and the position of its first
// occurrence. It stops as soon as the span's tokens are counted, so it never
// reads the rest of the Book.
func (s *PostgresStore) countPrimerBook(ctx context.Context, owner, language string, source domain.StudyPrimerSource, span int, words map[domain.StudyItem]domain.StudyPrimerSignal) error {
	start := studyUpcomingStart{Offset: source.StartOffset, Sentence: source.StartSentence}
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	for tokens < span {
		pageSize := upcomingPageSize(span - tokens)
		rows, err := s.upcomingPage(ctx, owner, language, source.BookID, start, afterSentence, afterToken, pageSize)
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
		tokens = countPrimerRows(words, language, structure, rows, tokens, span)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < pageSize {
			return nil
		}
	}
	return nil
}

// countPrimerRows counts a page's effective word tokens from the tokens already
// counted and returns the new count, stopping at the span. A counted token whose
// identity is new records the position it was counted at.
func countPrimerRows(words map[domain.StudyItem]domain.StudyPrimerSignal, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens, span int) int {
	for _, occurrence := range rows {
		if tokens >= span {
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
func (s *PostgresStore) TakeStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	if len(words) == 0 || !validUUID(batchID) {
		return domain.StudyPrimerBatch{}, ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	var batch domain.StudyPrimerBatch
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		batch, err = decideStudyPrimerBatch(ctx, sqlcgen.New(tx), owner, language, now, batchLimit, batchID, domain.StudyPrimerBatchTaken)
		if err != nil {
			return err
		}
		return insertStudyPrimerCards(ctx, sqlcgen.New(tx), owner, language, batch.ID, words)
	})
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	return batch, nil
}

// StartStudyPrimerSession records a Primer session and its cards. The session is
// written taken with the span the learner chose, in word tokens, and both
// timestamps are the start, since starting is the decision to take it
// (ADR 0190 §3, §10). Cards are one per ready ranked word, in rank order, with
// no size cap. A session with no ready word is still recorded: the learner
// chose a span, and the session view says nothing is ready yet.
func (s *PostgresStore) StartStudyPrimerSession(ctx context.Context, owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	language = canonicalization.NormalizeLanguage(language)
	var batch domain.StudyPrimerBatch
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		row, err := sqlcgen.New(tx).InsertStudyPrimerSession(ctx, sqlcgen.InsertStudyPrimerSessionParams{
			Owner: owner, Language: language, StudyDay: day, Span: span, Now: now.UTC(),
		})
		if err != nil {
			return fmt.Errorf("insert study primer session: %w", err)
		}
		batch = studyPrimerBatchFromRow(row)
		return insertStudyPrimerCards(ctx, sqlcgen.New(tx), owner, language, batch.ID, words)
	})
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	return batch, nil
}

// StudyPrimerSession reads one named Primer session. A batch that is not the
// learner's, is not in the language, or was not started as a session is
// ErrNotFound. Sessions are addressed by the ID starting them returned, never
// as "the latest" (ADR 0190 §3).
func (s *PostgresStore) StudyPrimerSession(ctx context.Context, owner, language, batchID string) (domain.StudyPrimerBatch, error) {
	if !validUUID(batchID) {
		return domain.StudyPrimerBatch{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyPrimerSession(ctx, sqlcgen.GetStudyPrimerSessionParams{
		Owner: owner, ID: batchID, Language: canonicalization.NormalizeLanguage(language),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyPrimerBatch{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyPrimerBatch{}, fmt.Errorf("get study primer session: %w", err)
	}
	return studyPrimerBatchFromRow(row), nil
}

// StudyPrimerSessionCards returns one named session's cards in rank order. A
// batch that is not the learner's, is not in the language, or was not started
// as a session is ErrNotFound; a session whose words were none ready holds no
// cards.
func (s *PostgresStore) StudyPrimerSessionCards(ctx context.Context, owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	if _, err := s.StudyPrimerSession(ctx, owner, language, batchID); err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.pool).ListStudyPrimerSessionCards(ctx, sqlcgen.ListStudyPrimerSessionCardsParams{
		Owner: owner, Batch: batchID, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer session cards: %w", err)
	}
	cards := make([]domain.StudyPrimerCard, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, studyPrimerCardFromRow(row))
	}
	return cards, nil
}

// decideStudyPrimerBatch marks the day's offered batch with its outcome, under
// the day's cap on batches taken or declined. One query serves both decisions,
// so the cap and the offer rules are checked in one place. No row updated is
// either an offer that is gone or the day's cap reached: the batch's own
// outcome tells the two apart.
func decideStudyPrimerBatch(ctx context.Context, q *sqlcgen.Queries, owner, language string, now time.Time, batchLimit int, batchID string, outcome domain.StudyPrimerBatchOutcome) (domain.StudyPrimerBatch, error) {
	row, err := q.DecideStudyPrimerBatch(ctx, sqlcgen.DecideStudyPrimerBatchParams{
		Outcome: string(outcome), Now: now.UTC(), Owner: owner, ID: batchID, Language: language, BatchLimit: batchLimit,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		existing, getErr := q.GetStudyPrimerBatch(ctx, sqlcgen.GetStudyPrimerBatchParams{Owner: owner, ID: batchID, Language: language})
		if getErr == nil && existing.Outcome == string(domain.StudyPrimerBatchOffered) {
			return domain.StudyPrimerBatch{}, domain.ErrStudyBatchLimit
		}
		return domain.StudyPrimerBatch{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyPrimerBatch{}, fmt.Errorf("decide study primer batch: %w", err)
	}
	return studyPrimerBatchFromRow(row), nil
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
			CanonicalLemma: word.CanonicalLemma, Upos: string(word.UPOS), LexicalDiscriminator: word.LexicalDiscriminator,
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
func (s *PostgresStore) DeclineStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string) error {
	if !validUUID(batchID) {
		return ErrNotFound
	}
	_, err := decideStudyPrimerBatch(ctx, sqlcgen.New(s.pool), owner, canonicalization.NormalizeLanguage(language), now, batchLimit, batchID, domain.StudyPrimerBatchDeclined)
	return err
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
	if card.GotItAt.Valid || (card.FirstAnswer.Valid && card.FirstAnswer.String == string(domain.StudyPrimerAnswerAlreadyKnown)) {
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
			StudyItem: domain.WordItem(row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator),
			StudyDay:  row.StudyDay.Time.Format(time.DateOnly),
		}
		if row.FirstAnswer.Valid {
			record.FirstAnswer, _ = domain.ParseStudyPrimerAnswer(row.FirstAnswer.String)
		}
		records = append(records, record)
	}
	return records, nil
}

// AnswerStudyPrimerCard records a card's answer: the first answer when it has
// none, otherwise a later one. A later Again is not stored as an answer; it
// moves the card to its batch's end, which is the whole of the reorder. The
// stored card decides which answer it is, so the form trusts no state the caller
// rendered; a completed card, a pre-screened card, or one that is not the
// learner's or not in the language, changes no row and is domain.ErrStudyStale
// or ErrNotFound. Already known is a first answer of its own
// (PreScreenStudyPrimerCard), and a pre-screened card is never graded until its
// undo clears the answer (ADR 0190 §5).
func (s *PostgresStore) AnswerStudyPrimerCard(ctx context.Context, owner, language, cardID string, answer domain.StudyGrade, now time.Time) error {
	if !validUUID(cardID) {
		return ErrNotFound
	}
	if _, ok := domain.ParseStudyGrade(string(answer)); !ok {
		return fmt.Errorf("answer study primer card: unknown grade %q", answer)
	}
	q := s.queries()
	rows, err := q.AnswerStudyPrimerCard(ctx, sqlcgen.AnswerStudyPrimerCardParams{
		Answer: string(answer), AnsweredAt: now.UTC(),
		Owner: owner, ID: cardID, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return fmt.Errorf("answer study primer card: %w", err)
	}
	if rows == 0 {
		return primerCardWriteOutcome(ctx, q, owner, cardID, "answer study primer card")
	}
	return nil
}

// PreScreenStudyPrimerCard records a card's first answer Already known, which
// pre-screens its word (ADR 0190 §5, §10). It claims nothing: no Study progress,
// review-log row or coverage changes. Only an untouched card takes it, so a card
// already turned and answered, or answered at all, is domain.ErrStudyStale; one
// that is not the learner's is ErrNotFound. It leaves GotItAt null: Already
// known completes the card without it.
func (s *PostgresStore) PreScreenStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) error {
	if !validUUID(cardID) {
		return ErrNotFound
	}
	q := s.queries()
	rows, err := q.PreScreenStudyPrimerCard(ctx, sqlcgen.PreScreenStudyPrimerCardParams{
		AnsweredAt: now.UTC(), Owner: owner, ID: cardID, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return fmt.Errorf("pre-screen study primer card: %w", err)
	}
	if rows == 0 {
		return primerCardWriteOutcome(ctx, q, owner, cardID, "pre-screen study primer card")
	}
	return nil
}

// ClearStudyPrimerCardFirstAnswer is the immediate Undo of an Already-known
// answer: it clears the first answer and its time together, so the card is
// offered again (ADR 0190 §5, §10). Only a card still answered Already known and
// not completed changes a row; anything else is domain.ErrStudyStale, and a card
// that is not the learner's is ErrNotFound.
func (s *PostgresStore) ClearStudyPrimerCardFirstAnswer(ctx context.Context, owner, language, cardID string, now time.Time) error {
	if !validUUID(cardID) {
		return ErrNotFound
	}
	q := s.queries()
	rows, err := q.ClearStudyPrimerCardFirstAnswer(ctx, sqlcgen.ClearStudyPrimerCardFirstAnswerParams{
		Now: now.UTC(), Owner: owner, ID: cardID, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return fmt.Errorf("clear study primer card first answer: %w", err)
	}
	if rows == 0 {
		return primerCardWriteOutcome(ctx, q, owner, cardID, "clear study primer card first answer")
	}
	return nil
}

// primerCardWriteOutcome turns a Primer card write's zero rows into its cause: a
// card that is not the learner's is ErrNotFound, anything else is
// domain.ErrStudyStale. write names the failed write for the wrapped error.
func primerCardWriteOutcome(ctx context.Context, q *sqlcgen.Queries, owner, cardID, write string) error {
	if _, err := q.GetStudyPrimerCard(ctx, sqlcgen.GetStudyPrimerCardParams{Owner: owner, ID: cardID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("%s: %w", write, err)
	}
	return domain.ErrStudyStale
}

// StudyPrimerCardUndoable returns the learner's card while its Already-known
// Undo is offered: its first answer is Already known and it is not completed, so
// the undo won't change a card that moved on. A card that is not the learner's,
// not in the language or no longer undoable is not found here, so a stale Undo
// offer simply disappears.
func (s *PostgresStore) StudyPrimerCardUndoable(ctx context.Context, owner, language, cardID string) (domain.StudyPrimerCard, bool, error) {
	if !validUUID(cardID) {
		return domain.StudyPrimerCard{}, false, nil
	}
	row, err := s.queries().GetStudyPrimerCard(ctx, sqlcgen.GetStudyPrimerCardParams{Owner: owner, ID: cardID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyPrimerCard{}, false, nil
	}
	if err != nil {
		return domain.StudyPrimerCard{}, false, fmt.Errorf("get study primer card: %w", err)
	}
	card := studyPrimerCardFromRow(row)
	if card.Language != canonicalization.NormalizeLanguage(language) ||
		card.FirstAnswer != domain.StudyPrimerAnswerAlreadyKnown || !card.GotItAt.IsZero() {
		return domain.StudyPrimerCard{}, false, nil
	}
	return card, true, nil
}

// studyPrimerAlreadyKnownAmong is the raw Already-known answer among the given
// words: the first input of the Pre-screened-word definition (ADR 0190 §5, §10).
// It reads every asked word in one query, batched over the candidates.
func (s *PostgresStore) studyPrimerAlreadyKnownAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	alreadyKnown := make(map[domain.StudyItem]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	uposes := make([]string, 0, len(identities))
	discriminators := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		lemmas = append(lemmas, identity.CanonicalLemma)
		uposes = append(uposes, string(identity.UPOS))
		discriminators = append(discriminators, identity.LexicalDiscriminator)
	}
	if len(lemmas) == 0 {
		return alreadyKnown, nil
	}
	language = canonicalization.NormalizeLanguage(language)
	rows, err := s.queries().ListStudyPrimerAlreadyKnownIdentities(ctx, sqlcgen.ListStudyPrimerAlreadyKnownIdentitiesParams{
		Owner: owner, Language: language, Lemmas: lemmas, Uposes: uposes, Discriminators: discriminators,
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer already-known identities: %w", err)
	}
	for _, row := range rows {
		alreadyKnown[domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)] = true
	}
	return alreadyKnown, nil
}

// studyPrimerBatchFromRow reads a stored Primer batch.
func studyPrimerBatchFromRow(row sqlcgen.StudyPrimerBatch) domain.StudyPrimerBatch {
	outcome, _ := domain.ParseStudyPrimerBatchOutcome(row.Outcome)
	batch := domain.StudyPrimerBatch{
		ID: row.ID, OwnerID: row.OwnerID, Language: row.Language,
		StudyDay: row.StudyDay.Time.Format(time.DateOnly), Outcome: outcome, OfferedAt: row.OfferedAt,
	}
	if row.Span.Valid {
		batch.Span = int(row.Span.Int32)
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
		StudyItem:  domain.WordItem(row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator),
		MaterialID: row.MaterialID, Position: row.Position,
	}
	if row.FirstAnswer.Valid {
		card.FirstAnswer, _ = domain.ParseStudyPrimerAnswer(row.FirstAnswer.String)
	}
	if row.FirstAnsweredAt.Valid {
		card.FirstAnsweredAt = row.FirstAnsweredAt.Time
	}
	if row.GotItAt.Valid {
		card.GotItAt = row.GotItAt.Time
	}
	return card
}
