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
			if structure, err = bookLookupStructure(ctx, s.dbtx(), owner, source.BookID); err != nil {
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

// StartStudyPrimerSession records a Primer session and its cards. The session is
// written taken with the span the learner chose, in word tokens, and both
// timestamps are the start, since starting is the decision to take it
// (ADR 0190 §3, §10). Cards are one per qualifying ranked word, in rank order,
// with no size cap (ADR 0191 §2, §6): a ready word records its material, and an
// unready word records none. A session with no qualifying word is still
// recorded.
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
	row, err := s.queries().GetStudyPrimerSession(ctx, sqlcgen.GetStudyPrimerSessionParams{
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
// as a session is ErrNotFound; a session started with no qualifying word holds
// no cards. A card whose material is not ready yet reads with an empty
// MaterialID.
func (s *PostgresStore) StudyPrimerSessionCards(ctx context.Context, owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	if _, err := s.StudyPrimerSession(ctx, owner, language, batchID); err != nil {
		return nil, err
	}
	return listStudyPrimerSessionCards(ctx, s.queries(), owner, canonicalization.NormalizeLanguage(language), batchID)
}

// TakeStudyPrimerCardMaterial records the card's word's current ready Study
// material on a card that holds none yet (ADR 0191 §6, §8). A card that
// already holds material keeps it, and one whose word has no current ready
// material is returned unchanged so it remains waiting. A card that is not the
// learner's or not in the language is ErrNotFound.
func (s *PostgresStore) TakeStudyPrimerCardMaterial(ctx context.Context, owner, language, cardID string, now time.Time) (domain.StudyPrimerCard, error) {
	if !validUUID(cardID) {
		return domain.StudyPrimerCard{}, ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	var card domain.StudyPrimerCard
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.LockStudyPrimerCard(ctx, sqlcgen.LockStudyPrimerCardParams{Owner: owner, ID: cardID, Language: language})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study primer card: %w", err)
		}
		card = studyPrimerCardFromRow(row)
		if card.MaterialID != "" {
			return nil
		}
		updated, err := q.TakeStudyPrimerCardMaterial(ctx, sqlcgen.TakeStudyPrimerCardMaterialParams{
			Now: now.UTC(), Owner: owner, ID: cardID, Language: language,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("take study primer card material: %w", err)
		}
		card = studyPrimerCardFromRow(updated)
		return nil
	})
	if err != nil {
		return domain.StudyPrimerCard{}, err
	}
	return card, nil
}

// listStudyPrimerSessionCards reads a session's cards on the caller's query
// layer, so a confirmation transaction reads the cards it is about to change.
func listStudyPrimerSessionCards(ctx context.Context, q *sqlcgen.Queries, owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	rows, err := q.ListStudyPrimerSessionCards(ctx, sqlcgen.ListStudyPrimerSessionCardsParams{
		Owner: owner, Batch: batchID, Language: language,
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

// RecordStudyPrimerChecklistPage confirms one Coming-up Checklist page in one
// transaction (ADR 0191 §3, §8): the session must be the learner's, in the
// language and taken; every posted card must belong to it and be unchecked.
// Each posted card is rechecked against current Primer eligibility; an
// ineligible card is left untouched and counted in skipped. Every eligible
// card gets checked_at; one left Already known also gets the pre-screen first
// answer and its time; one Discarded gets the existing identity-keyed discard
// (Discard wins over Not yet); one Not yet stays unanswered. No Study progress,
// Already-known event or review-log row is written. A card already checked or
// the session missing, foreign or not a session is ErrStudyStale or
// ErrNotFound.
func (s *PostgresStore) RecordStudyPrimerChecklistPage(ctx context.Context, owner, language, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Cards) == 0 {
		return 0, nil
	}
	if !validUUID(sessionID) {
		return 0, ErrNotFound
	}
	notYet, discarded := cardIDSet(answer.NotYet), cardIDSet(answer.Discarded)
	skipped := 0
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		session, cardsByID, identities, err := lockStudyPrimerChecklistSession(ctx, q, owner, language, sessionID, answer.Cards)
		if err != nil {
			return err
		}
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		eligible, err := txStore.primerChecklistEligibleAmong(ctx, owner, language, identities)
		if err != nil {
			return err
		}
		skipped, err = writeStudyPrimerChecklistPage(ctx, q, owner, language, session.ID, cardsByID, answer, eligible, notYet, discarded)
		return err
	})
	if err != nil {
		return 0, err
	}
	return skipped, nil
}

// cardIDSet is the set of the given card IDs.
func cardIDSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// lockStudyPrimerChecklistSession locks the named session in the confirmation
// transaction and checks every posted card belongs to it and is unchecked.
func lockStudyPrimerChecklistSession(ctx context.Context, q *sqlcgen.Queries, owner, language, sessionID string, cardIDs []string) (domain.StudyPrimerBatch, map[string]domain.StudyPrimerCard, []domain.StudyItem, error) {
	sessionRow, err := q.LockStudyPrimerSession(ctx, sqlcgen.LockStudyPrimerSessionParams{
		Owner: owner, ID: sessionID, Language: language,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyPrimerBatch{}, nil, nil, ErrNotFound
	}
	if err != nil {
		return domain.StudyPrimerBatch{}, nil, nil, fmt.Errorf("lock study primer session: %w", err)
	}
	session := studyPrimerBatchFromRow(sessionRow)
	cards, err := listStudyPrimerSessionCards(ctx, q, owner, language, session.ID)
	if err != nil {
		return domain.StudyPrimerBatch{}, nil, nil, err
	}
	cardsByID := make(map[string]domain.StudyPrimerCard, len(cards))
	for _, card := range cards {
		cardsByID[card.ID] = card
	}
	identities, err := validatePrimerChecklistCards(cardsByID, cardIDs)
	return session, cardsByID, identities, err
}

// validatePrimerChecklistCards checks the posted card IDs are unchecked cards
// of the session and returns their word identities.
func validatePrimerChecklistCards(cardsByID map[string]domain.StudyPrimerCard, cardIDs []string) ([]domain.StudyItem, error) {
	seen := make(map[string]bool, len(cardIDs))
	identities := make([]domain.StudyItem, 0, len(cardIDs))
	for _, cardID := range cardIDs {
		card, ok := cardsByID[cardID]
		if !ok {
			return nil, ErrNotFound
		}
		if seen[cardID] || !card.CheckedAt.IsZero() {
			return nil, domain.ErrStudyStale
		}
		seen[cardID] = true
		identities = append(identities, card.StudyItem)
	}
	return identities, nil
}

// writeStudyPrimerChecklistPage writes the confirmed cards, counting the
// ineligible ones left untouched.
func writeStudyPrimerChecklistPage(ctx context.Context, q *sqlcgen.Queries, owner, language, sessionID string, cardsByID map[string]domain.StudyPrimerCard, answer domain.StudyPrimerChecklistAnswer, eligible map[domain.StudyItem]bool, notYet, discarded map[string]bool) (int, error) {
	skipped := 0
	for _, cardID := range answer.Cards {
		card := cardsByID[cardID]
		if !eligible[card.StudyItem] {
			skipped++
			continue
		}
		if err := writeStudyPrimerChecklistCard(ctx, q, owner, language, sessionID, card, answer.AnsweredAt, discarded[cardID], notYet[cardID]); err != nil {
			return 0, err
		}
	}
	return skipped, nil
}

// writeStudyPrimerChecklistCard records one confirmed card and any Discard.
func writeStudyPrimerChecklistCard(ctx context.Context, q *sqlcgen.Queries, owner, language, sessionID string, card domain.StudyPrimerCard, answeredAt time.Time, discard, notYet bool) error {
	rows, err := q.RecordStudyPrimerChecklistCard(ctx, sqlcgen.RecordStudyPrimerChecklistCardParams{
		CheckedAt: answeredAt.UTC(), AlreadyKnown: !discard && !notYet,
		Owner: owner, ID: card.ID, Batch: sessionID, Language: language,
	})
	if err != nil {
		return fmt.Errorf("record study primer checklist card: %w", err)
	}
	if rows == 0 {
		return domain.ErrStudyStale
	}
	if discard {
		return screeningWriteDiscard(ctx, q, owner, language, card.StudyItem, answeredAt)
	}
	return nil
}

// primerChecklistEligibleAmong rechecks the posted session words inside the
// confirmation transaction against current Primer eligibility, using the one
// domain rule. The session established that each word comes up in its span;
// the check is whether the learner's state still qualifies it as a Primer word.
func (s *PostgresStore) primerChecklistEligibleAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	eligible := make(map[domain.StudyItem]bool, len(identities))
	asked := primerChecklistAsked(identities, language)
	if len(asked) == 0 {
		return eligible, nil
	}
	facts, material, source, err := s.primerChecklistFacts(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	for _, word := range domain.StudyPrimerQualifyingWords(domain.StudyPrimerWords(facts), material, source) {
		eligible[word.StudyItem] = true
	}
	return eligible, nil
}

// primerChecklistAsked normalizes and deduplicates the posted words for the
// language.
func primerChecklistAsked(identities []domain.StudyItem, language string) []domain.StudyItem {
	asked := make([]domain.StudyItem, 0, len(identities))
	seen := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		identity = domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
		if identity.IsIdiom() || seen[identity] {
			continue
		}
		seen[identity] = true
		asked = append(asked, identity)
	}
	return asked
}

// primerChecklistFacts reads the facts Primer eligibility needs for the posted
// words of a session.
func (s *PostgresStore) primerChecklistFacts(ctx context.Context, owner, language string, asked []domain.StudyItem) (domain.StudyPrimerFacts, []domain.StudyMaterial, domain.StudyPrimerSource, error) {
	source, err := s.StudyPrimerSource(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	signals := domain.StudyPrimerSignals{Source: source, Words: make(map[domain.StudyItem]domain.StudyPrimerSignal, len(asked))}
	lookupIdentities := make([]domain.LookupIdentity, len(asked))
	for i, item := range asked {
		signals.Words[item] = domain.StudyPrimerSignal{Count: domain.UpcomingMinCount}
		lookupIdentities[i] = item.LookupIdentity()
	}
	encounters, err := s.IdentityEncounters(ctx, owner, lookupIdentities)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	lookups, err := s.IdentityLookupCounts(ctx, owner, language, asked)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	tooRare, err := s.primerChecklistTooRare(ctx, owner, language, asked)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	held, discarded, err := s.primerChecklistHolds(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, asked)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	cards, err := s.ListStudyPrimerCardRecords(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, nil, source, err
	}
	facts := domain.StudyPrimerFactsOf(domain.StudyPrimerEvidence{
		Signals: signals, Stream: domain.StudyStream{Candidates: candidates},
		Encounters: encounters, Lookups: lookups, TooRare: tooRare, Progress: progress,
		Held: held, Discarded: discarded, Cards: cards, States: studyMaterialStates(material),
	})
	return facts, material, source, nil
}

// primerChecklistTooRare names the posted words below the Study frequency floor.
func (s *PostgresStore) primerChecklistTooRare(ctx context.Context, owner, language string, asked []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	tooRare := make(map[domain.StudyItem]bool)
	table := s.StudyFrequencyTable(language)
	if table == nil {
		return tooRare, nil
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	for _, identity := range asked {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			tooRare[identity] = true
		}
	}
	return tooRare, nil
}

// primerChecklistHolds names the posted language's open-report-held and
// discarded words.
func (s *PostgresStore) primerChecklistHolds(ctx context.Context, owner, language string) (held, discarded []domain.StudyItem, err error) {
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	return domain.StudyHeldIdentities(reports), domain.StudyDiscardedIdentities(discards), nil
}

// studyMaterialStates maps each current material's word to its state.
func studyMaterialStates(material []domain.StudyMaterial) map[domain.StudyItem]domain.StudyMaterialState {
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		states[item.StudyItem] = item.State
	}
	return states
}

// insertStudyPrimerCards writes one card per word, in the order given, as its
// position. A word with no material, or no valid material ID, records a null
// material_id (ADR 0191 §6, §8).
func insertStudyPrimerCards(ctx context.Context, q *sqlcgen.Queries, owner, language, batchID string, words []domain.StudyBatchItem) error {
	for position, word := range words {
		var material pgtype.UUID
		if validUUID(word.MaterialID) {
			material = uuidArg(word.MaterialID)
		}
		if _, err := q.InsertStudyPrimerCard(ctx, sqlcgen.InsertStudyPrimerCardParams{
			Owner: owner, Batch: batchID, Language: language,
			CanonicalLemma: word.CanonicalLemma, Upos: string(word.UPOS), LexicalDiscriminator: word.LexicalDiscriminator,
			Material: material, Position: position,
		}); err != nil {
			return fmt.Errorf("insert study primer card: %w", err)
		}
	}
	return nil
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
	rows, err := s.queries().ListStudyPrimerCardRecords(ctx, sqlcgen.ListStudyPrimerCardRecordsParams{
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

// RevealStudyPrimerCard records that the learner turned a Primer card's front, so
// its back stays shown and Already known is refused afterwards (ADR 0190 §5,
// §10). A card answered Again may be turned again when it repeats; one answered
// Already known or Got it changes no row and is domain.ErrStudyStale, and one
// that is not the learner's is ErrNotFound. A repeat keeps the turn's first
// time.
func (s *PostgresStore) RevealStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) error {
	if !validUUID(cardID) {
		return ErrNotFound
	}
	q := s.queries()
	rows, err := q.RevealStudyPrimerCard(ctx, sqlcgen.RevealStudyPrimerCardParams{
		RevealedAt: now.UTC(), Owner: owner, ID: cardID, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return fmt.Errorf("reveal study primer card: %w", err)
	}
	if rows == 0 {
		return primerCardWriteOutcome(ctx, q, owner, cardID, "reveal study primer card")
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
		MaterialID: uuidString(row.MaterialID), Position: row.Position,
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
	if row.RevealedAt.Valid {
		card.RevealedAt = row.RevealedAt.Time
	}
	if row.CheckedAt.Valid {
		card.CheckedAt = row.CheckedAt.Time
	}
	return card
}
