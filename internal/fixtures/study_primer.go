package fixtures

// Contract status: contractual. Primer batches and their cards must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088, ADR 0178).

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// SeedStudyPrimerSignals gives the language a Primer span, so a browser fixture
// can offer Primer batches. The zero value, which is what an unseeded language
// has, offers none.
func (s *Store) SeedStudyPrimerSignals(owner, language, bookID string, words map[domain.StudyItem]domain.StudyPrimerSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.studyPrimerSignals == nil {
		s.studyPrimerSignals = map[string]domain.StudyPrimerSignals{}
	}
	signals := domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: bookID}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{}}
	for item, signal := range words {
		signals.Words[domain.WordItem(canonicalization.NormalizeLanguage(language), item.CanonicalLemma, item.UPOS, item.LexicalDiscriminator)] = signal
	}
	s.studyPrimerSignals[primerSignalsKey(owner, language)] = signals
}

func primerSignalsKey(owner, language string) string {
	return owner + "\x00" + canonicalization.NormalizeLanguage(language)
}

// StudyPrimerSignals is the seeded Primer span of the language's Primer source
// Book (ADR 0178 §3, ADR 0190 §2). The fixture records no Started Book Reading
// position, so a language with no seeded span has no Primer words; the seeded
// signals are returned whatever span is asked for.
func (s *Store) StudyPrimerSignals(_ context.Context, owner, language string, _ int) (domain.StudyPrimerSignals, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	signals := s.studyPrimerSignals[primerSignalsKey(owner, language)]
	signals.Words = maps.Clone(signals.Words)
	return signals, nil
}

// IdentityLookupCounts counts the seeded resolved Lookups for the asked-for
// words in the language. The fixture has no Book analysis behind a Lookup, so
// only a seeded resolution counts; an identity with none is absent.
func (s *Store) IdentityLookupCounts(_ context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	wanted := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		identity.Language = language
		wanted[identity] = true
	}
	counts := make(map[domain.StudyItem]int64)
	for _, stored := range s.lookups {
		if stored.owner != owner || !stored.resolution.Resolved {
			continue
		}
		for _, identity := range resolvedLookupIdentities(stored.resolution) {
			if canonicalization.NormalizeLanguage(identity.Language) != language {
				continue
			}
			item := domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
			if wanted[item] {
				counts[item]++
			}
		}
	}
	return counts, nil
}

// resolvedLookupIdentities are the word identities a resolved Lookup names: its
// own, and each word of the Multiword token it resolved to.
func resolvedLookupIdentities(resolution domain.LookupResolution) []domain.LookupIdentity {
	var identities []domain.LookupIdentity
	if resolution.Identity != nil {
		identities = append(identities, *resolution.Identity)
	}
	for _, word := range resolution.Words {
		if word.Identity != nil {
			identities = append(identities, *word.Identity)
		}
	}
	return identities
}

// primerScenarioWords are the words the browser Primer scenario primes: common
// German nouns the fixture dictionary gives an article and plural, in the order
// the seeded span ranks them.
var primerScenarioWords = []domain.StudyItem{
	domain.WordItem("de", "tisch", "NOUN", ""),
	domain.WordItem("de", "fenster", "NOUN", ""),
	domain.WordItem("de", "garten", "NOUN", ""),
	domain.WordItem("de", "blume", "NOUN", ""),
	domain.WordItem("de", "brot", "NOUN", ""),
	domain.WordItem("de", "fisch", "NOUN", ""),
	domain.WordItem("de", "katze", "NOUN", ""),
	domain.WordItem("de", "licht", "NOUN", ""),
	domain.WordItem("de", "mond", "NOUN", ""),
	domain.WordItem("de", "wald", "NOUN", ""),
	domain.WordItem("de", "wasser", "NOUN", ""),
	domain.WordItem("de", "stadt", "NOUN", ""),
}

// SeedPrimerScenario gives German twelve ready Primer words in a seeded Primer
// span, so the browser spec can take two batches (ten words, then two) and
// answer the first batch's cards.
func (s *Store) SeedPrimerScenario(owner string) error {
	ctx := context.Background()
	signals := make(map[domain.StudyItem]domain.StudyPrimerSignal, len(primerScenarioWords))
	for i, item := range primerScenarioWords {
		id, created, err := s.ReserveStudyMaterial(ctx, owner, item)
		if err != nil {
			return err
		}
		if created {
			if err := s.RecordStudyMaterialReady(ctx, owner, id, s.fixtureStudyContent(owner, item)); err != nil {
				return err
			}
		}
		// Every word comes up at least UpcomingMinCount times, so every seeded
		// word is a Primer word; the first seed ranks highest.
		signals[item] = domain.StudyPrimerSignal{Count: len(primerScenarioWords) - i + 1, First: i}
	}
	s.SeedStudyPrimerSignals(owner, "de", BookID, signals)
	return nil
}

// SeedPrimingScenario gives German the same twelve ready Primer words as
// SeedPrimerScenario, for the Priming browser spec: the Study page links to
// Priming with the source Book and the default span's count, and a session
// serves the words it holds.
func (s *Store) SeedPrimingScenario(owner string) error {
	return s.SeedPrimerScenario(owner)
}

// StudyPrimerBatchLedger reports Today's Primer batches offered, taken and
// declined on a Study day. A Primer session has a span and takes no part: the
// ledger is Today's alone (ADR 0190 §1, §10).
func (s *Store) StudyPrimerBatchLedger(_ context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger := domain.StudyPrimerBatchLedger{StudyDay: studyDay}
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID != owner || batch.Language != canonicalization.NormalizeLanguage(language) || batch.StudyDay != studyDay || batch.Span != 0 {
			continue
		}
		ledger.Offered++
		switch batch.Outcome {
		case domain.StudyPrimerBatchOffered:
		case domain.StudyPrimerBatchTaken:
			ledger.Taken++
		case domain.StudyPrimerBatchDeclined:
			ledger.Declined++
		}
	}
	return ledger, nil
}

// RecordStudyPrimerBatchOffer returns the day's open Today offer, recording one
// when none is open. Showing the same offer again changes nothing. A session is
// never on offer (ADR 0190 §10).
func (s *Store) RecordStudyPrimerBatchOffer(_ context.Context, owner, language, studyDay string, now time.Time) (domain.StudyPrimerBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.StudyDay == studyDay &&
			batch.Outcome == domain.StudyPrimerBatchOffered && batch.Span == 0 {
			return batch, nil
		}
	}
	batch := domain.StudyPrimerBatch{
		ID:        fmt.Sprintf("fixture-primer-batch-%d", len(s.studyPrimerBatches)+1),
		OwnerID:   owner,
		Language:  language,
		StudyDay:  studyDay,
		Outcome:   domain.StudyPrimerBatchOffered,
		OfferedAt: now.UTC(),
	}
	s.studyPrimerBatches = append(s.studyPrimerBatches, batch)
	return batch, nil
}

// TakeStudyPrimerBatch marks the day's offered batch taken and writes one card
// per word, in the order given.
func (s *Store) TakeStudyPrimerBatch(_ context.Context, owner, language string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	if len(words) == 0 {
		return domain.StudyPrimerBatch{}, errNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, err := s.decidePrimerBatchLocked(owner, language, now, batchLimit, batchID, domain.StudyPrimerBatchTaken)
	if err != nil {
		return domain.StudyPrimerBatch{}, err
	}
	s.appendPrimerCardsLocked(batch, words)
	return batch, nil
}

// StartStudyPrimerSession records a Primer session and its cards: taken with the
// span the learner chose, both timestamps its start. The cards are one per ready
// ranked word, in rank order, with no size cap; a session with no ready word is
// still recorded (ADR 0190 §3, §10).
func (s *Store) StartStudyPrimerSession(_ context.Context, owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	batch := domain.StudyPrimerBatch{
		ID:         fmt.Sprintf("fixture-primer-session-%d", len(s.studyPrimerSessions)+1),
		OwnerID:    owner,
		Language:   language,
		StudyDay:   domain.StudyDay(now),
		Outcome:    domain.StudyPrimerBatchTaken,
		Span:       span,
		OfferedAt:  now.UTC(),
		AnsweredAt: now.UTC(),
	}
	s.studyPrimerSessions = append(s.studyPrimerSessions, batch)
	s.appendPrimerCardsLocked(batch, words)
	return batch, nil
}

// StudyPrimerSession reads one named session. A batch that is not the learner's,
// not in the language, or not started as a session is errNotFound.
func (s *Store) StudyPrimerSession(_ context.Context, owner, language, batchID string) (domain.StudyPrimerBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, batch := range s.studyPrimerSessions {
		if batch.OwnerID == owner && batch.Language == canonicalization.NormalizeLanguage(language) && batch.ID == batchID {
			return batch, nil
		}
	}
	return domain.StudyPrimerBatch{}, errNotFound
}

// StudyPrimerSessionCards returns one named session's cards in rank order. A
// batch that is not the learner's, not in the language, or not a session is
// errNotFound; a session whose words were none ready holds no cards.
func (s *Store) StudyPrimerSessionCards(ctx context.Context, owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	if _, err := s.StudyPrimerSession(ctx, owner, language, batchID); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var cards []domain.StudyPrimerCard
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && card.BatchID == batchID {
			cards = append(cards, card)
		}
	}
	sort.SliceStable(cards, func(i, j int) bool {
		if cards[i].Position != cards[j].Position {
			return cards[i].Position < cards[j].Position
		}
		return cards[i].ID < cards[j].ID
	})
	return cards, nil
}

// appendPrimerCardsLocked writes one card per word, in the order given, as its
// position. The caller holds s.mu.
func (s *Store) appendPrimerCardsLocked(batch domain.StudyPrimerBatch, words []domain.StudyBatchItem) {
	for position, word := range words {
		s.studyPrimerCards = append(s.studyPrimerCards, domain.StudyPrimerCard{
			ID:         fmt.Sprintf("fixture-primer-card-%d", len(s.studyPrimerCards)+1),
			OwnerID:    batch.OwnerID,
			BatchID:    batch.ID,
			StudyItem:  domain.WordItem(batch.Language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator),
			MaterialID: word.MaterialID,
			Position:   position,
		})
	}
}

// DeclineStudyPrimerBatch marks the day's offered batch declined. It writes no
// card.
func (s *Store) DeclineStudyPrimerBatch(_ context.Context, owner, language string, now time.Time, batchLimit int, batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.decidePrimerBatchLocked(owner, language, now, batchLimit, batchID, domain.StudyPrimerBatchDeclined)
	return err
}

// decidePrimerBatchLocked marks the day's offered batch with its outcome, under
// the day's cap on batches taken or declined. The caller holds s.mu.
func (s *Store) decidePrimerBatchLocked(owner, language string, now time.Time, batchLimit int, batchID string, outcome domain.StudyPrimerBatchOutcome) (domain.StudyPrimerBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	index := s.openPrimerBatchIndexLocked(owner, language, batchID)
	if index < 0 {
		return domain.StudyPrimerBatch{}, errNotFound
	}
	if s.primerDecidedLocked(owner, language, s.studyPrimerBatches[index].StudyDay) >= batchLimit {
		return domain.StudyPrimerBatch{}, domain.ErrStudyBatchLimit
	}
	batch := &s.studyPrimerBatches[index]
	batch.Outcome = outcome
	batch.AnsweredAt = now.UTC()
	return *batch, nil
}

// openPrimerBatchIndexLocked is the index of Today's offered batch, or -1. The
// caller holds s.mu.
func (s *Store) openPrimerBatchIndexLocked(owner, language, batchID string) int {
	for i, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.ID == batchID &&
			batch.Outcome == domain.StudyPrimerBatchOffered && batch.Span == 0 {
			return i
		}
	}
	return -1
}

// primerDecidedLocked counts the day's taken and declined Today batches. A
// session takes no part (ADR 0190 §10). The caller holds s.mu.
func (s *Store) primerDecidedLocked(owner, language, studyDay string) int {
	decided := 0
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.StudyDay == studyDay &&
			batch.Span == 0 && batch.Outcome != domain.StudyPrimerBatchOffered {
			decided++
		}
	}
	return decided
}

// ListStudyPrimerCards returns the cards of the language's taken Today Primer
// batches on the Study day, oldest batch first and in position order. A session
// has a span and is not served as a Today batch (ADR 0190 §10).
func (s *Store) ListStudyPrimerCards(_ context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batches := s.takenPrimerBatchesLocked(owner, canonicalization.NormalizeLanguage(language), studyDay, true)
	var cards []domain.StudyPrimerCard
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && batches[card.BatchID].ID != "" {
			cards = append(cards, card)
		}
	}
	sort.SliceStable(cards, func(i, j int) bool {
		left, right := batches[cards[i].BatchID], batches[cards[j].BatchID]
		if !left.OfferedAt.Equal(right.OfferedAt) {
			return left.OfferedAt.Before(right.OfferedAt)
		}
		if cards[i].BatchID != cards[j].BatchID {
			return cards[i].BatchID < cards[j].BatchID
		}
		return cards[i].Position < cards[j].Position
	})
	return cards, nil
}

// DiscardStudyPrimerCard records the learner's discard of a word from its
// Primer card, by the word's vocabulary identity. Priming writes no Study
// progress, so the discard removes none; Undo deletes it and the card returns
// to its batch. A card not the learner's, or not in the language, is
// errNotFound; a card already completed is domain.ErrStudyStale.
func (s *Store) DiscardStudyPrimerCard(_ context.Context, owner, language, cardID string, now time.Time) (domain.StudyDiscard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != language {
		return domain.StudyDiscard{}, errNotFound
	}
	if card.Complete() {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == card.StudyItem {
			return discard, nil
		}
	}
	discard := domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: card.StudyItem,
		DiscardedAt: now.UTC(),
	}
	s.noteStudyActionLocked(owner, language)
	s.storeStudyDiscardLocked(discard)
	return discard, nil
}

// ListStudyPrimerCardRecords returns every Primer card of the language with its
// batch's Study day and first answer, the inputs Primer selection reads across
// Study days (ADR 0178 §5). A Today batch and a session both contribute: a
// first-showing Got it retires the word in either (ADR 0190 §7).
func (s *Store) ListStudyPrimerCardRecords(_ context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batches := s.takenPrimerBatchesLocked(owner, canonicalization.NormalizeLanguage(language), "", false)
	var records []domain.StudyPrimerCardRecord
	for _, card := range s.studyPrimerCards {
		batch, ok := batches[card.BatchID]
		if card.OwnerID != owner || !ok {
			continue
		}
		records = append(records, domain.StudyPrimerCardRecord{
			StudyItem: card.StudyItem, StudyDay: batch.StudyDay, FirstAnswer: card.FirstAnswer,
		})
	}
	return records, nil
}

// takenPrimerBatchesLocked is the learner's taken batches in the language,
// keyed by ID. An empty studyDay takes every day. todayOnly takes Today's
// batches alone, leaving sessions out. The caller holds s.mu.
func (s *Store) takenPrimerBatchesLocked(owner, language, studyDay string, todayOnly bool) map[string]domain.StudyPrimerBatch {
	batches := map[string]domain.StudyPrimerBatch{}
	add := func(batch domain.StudyPrimerBatch) {
		if batch.OwnerID != owner || batch.Language != language || batch.Outcome != domain.StudyPrimerBatchTaken {
			return
		}
		if studyDay != "" && batch.StudyDay != studyDay {
			return
		}
		batches[batch.ID] = batch
	}
	for _, batch := range s.studyPrimerBatches {
		if !todayOnly || batch.Span == 0 {
			add(batch)
		}
	}
	if !todayOnly {
		for _, batch := range s.studyPrimerSessions {
			add(batch)
		}
	}
	return batches
}

// AnswerStudyPrimerCard records a card's first answer, or a later one. A later
// Again is not stored as an answer; it moves the card to its batch's end. A card
// already completed, or pre-screened Already known, is domain.ErrStudyStale;
// another learner's card is errNotFound.
func (s *Store) AnswerStudyPrimerCard(_ context.Context, owner, language, cardID string, answer domain.StudyGrade, now time.Time) error {
	if _, ok := domain.ParseStudyGrade(string(answer)); !ok {
		return fmt.Errorf("answer study primer card: unknown grade %q", answer)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil {
		return errNotFound
	}
	if card.Language != language {
		return errNotFound
	}
	if card.Complete() {
		return domain.ErrStudyStale
	}
	first := card.FirstAnswer == ""
	if first {
		card.FirstAnswer = domain.StudyPrimerAnswer(answer)
		card.FirstAnsweredAt = now.UTC()
	}
	if answer == domain.StudyGradeGotIt {
		card.GotItAt = now.UTC()
	}
	if !first && answer == domain.StudyGradeAgain {
		// A later Again is not stored as an answer; it only reorders the
		// batch, so the card moves behind its other repeats.
		card.Position = s.primerNextPositionLocked(owner, card.BatchID)
	}
	return nil
}

// PreScreenStudyPrimerCard records a card's first answer Already known, which
// pre-screens its word (ADR 0190 §5, §10). Only an untouched card takes it; an
// answered or completed card is domain.ErrStudyStale, and another learner's or
// another language's card is errNotFound. GotItAt stays zero: Already known
// completes the card without it.
func (s *Store) PreScreenStudyPrimerCard(_ context.Context, owner, language, cardID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != language {
		return errNotFound
	}
	if card.FirstAnswer != "" || !card.FirstAnsweredAt.IsZero() || !card.GotItAt.IsZero() {
		return domain.ErrStudyStale
	}
	card.FirstAnswer = domain.StudyPrimerAnswerAlreadyKnown
	card.FirstAnsweredAt = now.UTC()
	return nil
}

// ClearStudyPrimerCardFirstAnswer is the immediate Undo of an Already-known
// answer: it clears the answer and its time together, so the card is offered
// again (ADR 0190 §5, §10). A card no longer answered Already known is
// domain.ErrStudyStale; another learner's or another language's card is
// errNotFound.
func (s *Store) ClearStudyPrimerCardFirstAnswer(_ context.Context, owner, language, cardID string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != language {
		return errNotFound
	}
	if card.FirstAnswer != domain.StudyPrimerAnswerAlreadyKnown || !card.GotItAt.IsZero() {
		return domain.ErrStudyStale
	}
	card.FirstAnswer = ""
	card.FirstAnsweredAt = time.Time{}
	return nil
}

// StudyPrimerCardUndoable returns the learner's card while its Already-known
// Undo is offered: its first answer is Already known and it is not completed.
// Anything else is not found, so a stale Undo offer simply disappears.
func (s *Store) StudyPrimerCardUndoable(_ context.Context, owner, language, cardID string) (domain.StudyPrimerCard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != canonicalization.NormalizeLanguage(language) ||
		card.FirstAnswer != domain.StudyPrimerAnswerAlreadyKnown || !card.GotItAt.IsZero() {
		return domain.StudyPrimerCard{}, false, nil
	}
	return *card, true, nil
}

// primerNextPositionLocked is one past the batch's last card position. The
// caller holds s.mu.
func (s *Store) primerNextPositionLocked(owner, batchID string) int {
	next := 0
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && card.BatchID == batchID && card.Position >= next {
			next = card.Position + 1
		}
	}
	return next
}

// studyPrimerCardLocked is the learner's card with the ID, or nil. The caller
// holds s.mu.
func (s *Store) studyPrimerCardLocked(owner, cardID string) *domain.StudyPrimerCard {
	for i := range s.studyPrimerCards {
		if s.studyPrimerCards[i].OwnerID == owner && s.studyPrimerCards[i].ID == cardID {
			return &s.studyPrimerCards[i]
		}
	}
	return nil
}

// primerSignalPlacement is where the seeded Primer span places a word for a
// card's reason: tier 2 (upcoming in the Current reading), naming the source
// Book. A word with no seeded signal is tier 5.
func (s *Store) primerSignalPlacement(owner, language string, item domain.StudyItem) domain.StudyPlacement {
	s.mu.Lock()
	defer s.mu.Unlock()
	signals := s.studyPrimerSignals[primerSignalsKey(owner, language)]
	signal, ok := signals.Words[item]
	if !ok || signals.Source.BookID == "" {
		return domain.StudyPlacementOf(item, domain.StudyReadingSignals{})
	}
	return domain.StudyPlacement{
		Tier:          domain.StudyTierUpcomingCurrent,
		UpcomingCount: signal.Count,
		BookID:        signals.Source.BookID,
	}
}
