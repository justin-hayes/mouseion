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

// StudyPrimerBatchLedger reports the Primer batches offered, taken and declined
// on a Study day.
func (s *Store) StudyPrimerBatchLedger(_ context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger := domain.StudyPrimerBatchLedger{StudyDay: studyDay}
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID != owner || batch.Language != canonicalization.NormalizeLanguage(language) || batch.StudyDay != studyDay {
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

// RecordStudyPrimerBatchOffer returns the day's open offer, recording one when
// none is open. Showing the same offer again changes nothing.
func (s *Store) RecordStudyPrimerBatchOffer(_ context.Context, owner, language, studyDay string, now time.Time) (domain.StudyPrimerBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.StudyDay == studyDay && batch.Outcome == domain.StudyPrimerBatchOffered {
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
	for position, word := range words {
		s.studyPrimerCards = append(s.studyPrimerCards, domain.StudyPrimerCard{
			ID:         fmt.Sprintf("fixture-primer-card-%d", len(s.studyPrimerCards)+1),
			OwnerID:    owner,
			BatchID:    batchID,
			StudyItem:  domain.WordItem(batch.Language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator),
			MaterialID: word.MaterialID,
			Position:   position,
		})
	}
	return batch, nil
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

// openPrimerBatchIndexLocked is the index of the offered batch, or -1. The
// caller holds s.mu.
func (s *Store) openPrimerBatchIndexLocked(owner, language, batchID string) int {
	for i, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.ID == batchID && batch.Outcome == domain.StudyPrimerBatchOffered {
			return i
		}
	}
	return -1
}

// primerDecidedLocked counts the day's taken and declined batches. The caller
// holds s.mu.
func (s *Store) primerDecidedLocked(owner, language, studyDay string) int {
	decided := 0
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID == owner && batch.Language == language && batch.StudyDay == studyDay &&
			batch.Outcome != domain.StudyPrimerBatchOffered {
			decided++
		}
	}
	return decided
}

// ListStudyPrimerCards returns the cards of the language's taken Primer batches
// on the Study day, oldest batch first and in position order.
func (s *Store) ListStudyPrimerCards(_ context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batches := s.takenPrimerBatchesLocked(owner, canonicalization.NormalizeLanguage(language), studyDay)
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
// Study days (ADR 0178 §5). A declined batch has no cards.
func (s *Store) ListStudyPrimerCardRecords(_ context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batches := s.takenPrimerBatchesLocked(owner, canonicalization.NormalizeLanguage(language), "")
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
// keyed by ID. An empty studyDay takes every day. The caller holds s.mu.
func (s *Store) takenPrimerBatchesLocked(owner, language, studyDay string) map[string]domain.StudyPrimerBatch {
	batches := map[string]domain.StudyPrimerBatch{}
	for _, batch := range s.studyPrimerBatches {
		if batch.OwnerID != owner || batch.Language != language || batch.Outcome != domain.StudyPrimerBatchTaken {
			continue
		}
		if studyDay != "" && batch.StudyDay != studyDay {
			continue
		}
		batches[batch.ID] = batch
	}
	return batches
}

// AnswerStudyPrimerCard records a card's first answer, or a later one. A later
// Again is not stored as an answer; it moves the card to its batch's end. A card
// already completed is domain.ErrStudyStale; another learner's card is
// errNotFound.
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
		card.FirstAnswer = answer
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
