package fixtures

// Contract status: contractual. Primer sessions and their cards must match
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
// can prime from it. The zero value, which is what an unseeded language has,
// offers none.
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
	facts := s.resolvedLookupFactsLocked(owner, language)
	counts := make(map[domain.StudyItem]int64)
	for _, identity := range identities {
		identity.Language = language
		if count := facts[identity]; count > 0 {
			counts[identity] = count
		}
	}
	return counts, nil
}

// resolvedLookupFactsLocked counts each resolved Lookup word identity of the
// learner in the language. Primer's Lookup counts and Screening's pre-screen
// cancel both read this one fact; the rule they decide with stays in domain.
// The fixture has no Book analysis behind a Lookup, so only a seeded resolution
// counts. The caller holds s.mu.
func (s *Store) resolvedLookupFactsLocked(owner, language string) map[domain.StudyItem]int64 {
	language = canonicalization.NormalizeLanguage(language)
	facts := make(map[domain.StudyItem]int64)
	for _, stored := range s.lookups {
		if stored.owner != owner || !stored.resolution.Resolved {
			continue
		}
		for _, identity := range resolvedLookupIdentities(stored.resolution) {
			if canonicalization.NormalizeLanguage(identity.Language) != language {
				continue
			}
			facts[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)]++
		}
	}
	return facts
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

// SeedPrimingScenario gives German twelve ready Primer words in a seeded Primer
// span, so the Priming browser spec can choose a span and start a session. The
// Study page links to Priming with the source Book and the default span's count,
// and a session serves the words it holds.
func (s *Store) SeedPrimingScenario(owner string) error {
	return s.seedPrimerScenarioWords(owner, primerScenarioWords)
}

// seedPrimerScenarioWords seeds ready Study material and Primer span signals
// for the given words, in rank order: the first seed ranks highest and every
// word comes up at least UpcomingMinCount times.
func (s *Store) seedPrimerScenarioWords(owner string, words []domain.StudyItem) error {
	ctx := context.Background()
	signals := make(map[domain.StudyItem]domain.StudyPrimerSignal, len(words))
	for i, item := range words {
		id, created, err := s.ReserveStudyMaterial(ctx, owner, item)
		if err != nil {
			return err
		}
		if created {
			if err := s.RecordStudyMaterialReady(ctx, owner, id, s.fixtureStudyContent(owner, item)); err != nil {
				return err
			}
		}
		signals[item] = domain.StudyPrimerSignal{Count: len(words) - i + 1, First: i}
	}
	s.SeedStudyPrimerSignals(owner, "de", BookID, signals)
	return nil
}

// StartStudyPrimerSession records a Primer session and its cards: taken with the
// span the learner chose, both timestamps its start. The cards are one per
// qualifying ranked word, in rank order, with no size cap; a ready word records
// its material and an unready word records none (ADR 0191 §2, §6, §8). A session
// with no qualifying word is still recorded (ADR 0190 §3, §10).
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

// TakeStudyPrimerCardMaterial records the card's word's current ready Study
// material on a card that holds none yet (ADR 0191 §6, §8). A card that already
// holds material keeps it, and one whose word has no current ready material is
// returned unchanged so it remains waiting. A card that is not the learner's or
// not in the language is errNotFound.
func (s *Store) TakeStudyPrimerCardMaterial(_ context.Context, owner, language, cardID string, _ time.Time) (domain.StudyPrimerCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != language {
		return domain.StudyPrimerCard{}, errNotFound
	}
	if card.MaterialID != "" {
		return *card, nil
	}
	for _, item := range s.studyMaterial {
		if item.OwnerID != owner || item.Language != language || s.studySuperseded[item.ID] || item.IsRefresh() {
			continue
		}
		if item.State == domain.StudyMaterialReady && !item.IsIdiom() && item.StudyItem == card.StudyItem {
			card.MaterialID = item.ID
			return *card, nil
		}
	}
	return *card, nil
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
// session's Study day and first answer, the inputs Primer selection reads across
// Study days (ADR 0178 §5). A first-showing Got it retires the word (ADR 0190
// §7).
func (s *Store) ListStudyPrimerCardRecords(_ context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyPrimerCardRecordsLocked(owner, canonicalization.NormalizeLanguage(language)), nil
}

// listStudyPrimerCardRecordsLocked is ListStudyPrimerCardRecords for a caller
// holding s.mu.
func (s *Store) listStudyPrimerCardRecordsLocked(owner, language string) []domain.StudyPrimerCardRecord {
	sessions := make(map[string]domain.StudyPrimerBatch, len(s.studyPrimerSessions))
	for _, session := range s.studyPrimerSessions {
		if session.OwnerID == owner && session.Language == language {
			sessions[session.ID] = session
		}
	}
	var records []domain.StudyPrimerCardRecord
	for _, card := range s.studyPrimerCards {
		session, ok := sessions[card.BatchID]
		if card.OwnerID != owner || !ok {
			continue
		}
		records = append(records, domain.StudyPrimerCardRecord{
			StudyItem: card.StudyItem, StudyDay: session.StudyDay, FirstAnswer: card.FirstAnswer,
		})
	}
	return records
}

// RecordStudyPrimerChecklistPage confirms one Coming-up Checklist page with
// the fixture store's transitions, in one critical section (ADR 0191 §3, §8).
// The session must be the learner's, in the language and taken; every posted
// card must belong to it and be unchecked. Each posted card is rechecked
// against current Primer eligibility with the one domain rule: an ineligible
// card is left untouched and counted in skipped. Every eligible card gets
// checked_at; one left Already known also gets the pre-screen first answer and
// its time; one Discarded gets the existing identity-keyed discard (Discard
// wins over Not yet); one Not yet stays unanswered. No Study progress,
// Already-known event or review-log row is written.
func (s *Store) RecordStudyPrimerChecklistPage(_ context.Context, owner, language, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Cards) == 0 {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session, found := s.studyPrimerSessionLocked(owner, language, sessionID)
	if !found {
		return 0, errNotFound
	}
	cardsByID := s.primerChecklistCardsLocked(owner, session.ID)
	identities, err := validateFixturePrimerChecklistCards(s.studyPrimerCards, cardsByID, answer.Cards)
	if err != nil {
		return 0, err
	}
	eligible := s.primerChecklistEligibleLocked(owner, language, identities)
	notYet, discarded := fixtureCardIDSet(answer.NotYet), fixtureCardIDSet(answer.Discarded)
	skipped, confirmed := 0, 0
	for _, cardID := range answer.Cards {
		card := &s.studyPrimerCards[cardsByID[cardID]]
		if !eligible[card.StudyItem] {
			skipped++
			continue
		}
		confirmed++
		s.confirmPrimerChecklistCardLocked(owner, card, answer.AnsweredAt, discarded[cardID], notYet[cardID])
	}
	if confirmed > 0 {
		s.noteStudyActionLocked(owner, language)
	}
	return skipped, nil
}

// studyPrimerSessionLocked is the learner's named taken session with a span.
// The caller holds s.mu.
func (s *Store) studyPrimerSessionLocked(owner, language, sessionID string) (domain.StudyPrimerBatch, bool) {
	for _, candidate := range s.studyPrimerSessions {
		if candidate.OwnerID == owner && candidate.Language == language && candidate.ID == sessionID && candidate.Session() {
			return candidate, true
		}
	}
	return domain.StudyPrimerBatch{}, false
}

// primerChecklistCardsLocked indexes a session's cards by ID into s.studyPrimerCards.
// The caller holds s.mu.
func (s *Store) primerChecklistCardsLocked(owner, batchID string) map[string]int {
	cardsByID := make(map[string]int)
	for i := range s.studyPrimerCards {
		card := &s.studyPrimerCards[i]
		if card.OwnerID == owner && card.BatchID == batchID {
			cardsByID[card.ID] = i
		}
	}
	return cardsByID
}

// validateFixturePrimerChecklistCards checks the posted card IDs are unchecked
// cards of the session and returns their word identities.
func validateFixturePrimerChecklistCards(cards []domain.StudyPrimerCard, cardsByID map[string]int, cardIDs []string) ([]domain.StudyItem, error) {
	seen := make(map[string]bool, len(cardIDs))
	identities := make([]domain.StudyItem, 0, len(cardIDs))
	for _, cardID := range cardIDs {
		index, ok := cardsByID[cardID]
		if !ok {
			return nil, errNotFound
		}
		if seen[cardID] || !cards[index].CheckedAt.IsZero() {
			return nil, domain.ErrStudyStale
		}
		seen[cardID] = true
		identities = append(identities, cards[index].StudyItem)
	}
	return identities, nil
}

// fixtureCardIDSet is the set of the given card IDs.
func fixtureCardIDSet(ids []string) map[string]bool {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// confirmPrimerChecklistCardLocked writes one confirmed card's checked_at and
// its user answer. The caller holds s.mu.
func (s *Store) confirmPrimerChecklistCardLocked(owner string, card *domain.StudyPrimerCard, at time.Time, discard, notYet bool) {
	card.CheckedAt = at.UTC()
	if discard {
		s.discardPrimerChecklistWordLocked(owner, card, at)
		return
	}
	if notYet {
		return
	}
	card.FirstAnswer = domain.StudyPrimerAnswerAlreadyKnown
	if card.FirstAnsweredAt.IsZero() {
		card.FirstAnsweredAt = at.UTC()
	}
}

// discardPrimerChecklistWordLocked applies the existing identity-keyed discard
// for a Checklist Discard, keeping a standing discard. The caller holds s.mu.
func (s *Store) discardPrimerChecklistWordLocked(owner string, card *domain.StudyPrimerCard, at time.Time) {
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == card.StudyItem {
			return
		}
	}
	s.storeStudyDiscardLocked(domain.StudyDiscard{
		ID:      fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1),
		OwnerID: owner, StudyItem: card.StudyItem, DiscardedAt: at.UTC(),
	})
}

// primerChecklistEligibleLocked rechecks posted session words against current
// Primer eligibility using the one domain rule. The caller holds s.mu.
func (s *Store) primerChecklistEligibleLocked(owner, language string, identities []domain.StudyItem) map[domain.StudyItem]bool {
	eligible := make(map[domain.StudyItem]bool, len(identities))
	asked := fixturePrimerChecklistAsked(identities, language)
	if len(asked) == 0 {
		return eligible
	}
	source := s.studyPrimerSignals[primerSignalsKey(owner, language)].Source
	material := s.primerChecklistMaterialLocked(owner, language)
	facts := s.primerChecklistFactsLocked(owner, language, asked, source, material)
	for _, word := range domain.StudyPrimerQualifyingWords(domain.StudyPrimerWords(facts), material, source) {
		eligible[word.StudyItem] = true
	}
	return eligible
}

// fixturePrimerChecklistAsked normalizes and deduplicates the posted words.
func fixturePrimerChecklistAsked(identities []domain.StudyItem, language string) []domain.StudyItem {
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

// primerChecklistFactsLocked reads the facts Primer eligibility needs for the
// posted words of a session. The caller holds s.mu.
func (s *Store) primerChecklistFactsLocked(owner, language string, asked []domain.StudyItem, source domain.StudyPrimerSource, material []domain.StudyMaterial) domain.StudyPrimerFacts {
	signals := domain.StudyPrimerSignals{Source: source, Words: make(map[domain.StudyItem]domain.StudyPrimerSignal, len(asked))}
	lookupIdentities := make([]domain.LookupIdentity, len(asked))
	wanted := make(map[domain.StudyItem]bool, len(asked))
	for i, item := range asked {
		signals.Words[item] = domain.StudyPrimerSignal{Count: domain.UpcomingMinCount}
		lookupIdentities[i] = item.LookupIdentity()
		wanted[item] = true
	}
	return domain.StudyPrimerFactsOf(domain.StudyPrimerEvidence{
		Signals:    signals,
		Stream:     domain.StudyStream{Candidates: s.primerChecklistCandidatesLocked(owner, language, wanted)},
		Encounters: s.identityEncountersLocked(owner, lookupIdentities),
		Lookups:    s.primerChecklistLookupsLocked(owner, language, asked),
		TooRare:    s.primerChecklistTooRareLocked(owner, language, asked),
		Progress:   s.primerChecklistProgressLocked(owner, language),
		Held:       domain.StudyHeldIdentities(s.primerChecklistReportsLocked(owner, language)),
		Discarded:  domain.StudyDiscardedIdentities(s.primerChecklistDiscardsLocked(owner, language)),
		Cards:      s.listStudyPrimerCardRecordsLocked(owner, language),
		States:     fixtureMaterialStates(material),
	})
}

// primerChecklistLookupsLocked reads the asked words' resolved Lookup counts.
// The caller holds s.mu.
func (s *Store) primerChecklistLookupsLocked(owner, language string, asked []domain.StudyItem) map[domain.StudyItem]int64 {
	lookupFacts := s.resolvedLookupFactsLocked(owner, language)
	lookups := make(map[domain.StudyItem]int64, len(asked))
	for _, item := range asked {
		if count := lookupFacts[item]; count > 0 {
			lookups[item] = count
		}
	}
	return lookups
}

// primerChecklistTooRareLocked names the asked words below the Study frequency
// floor. The caller holds s.mu.
func (s *Store) primerChecklistTooRareLocked(owner, language string, asked []domain.StudyItem) map[domain.StudyItem]bool {
	tooRare := make(map[domain.StudyItem]bool)
	table := s.StudyFrequencyTable(language)
	if table == nil {
		return tooRare
	}
	forms := s.studyFrequencyFormsLocked(owner, language, asked)
	for _, identity := range asked {
		if domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
			tooRare[identity] = true
		}
	}
	return tooRare
}

// primerChecklistCandidatesLocked keeps the asked words' candidates.
// The caller holds s.mu.
func (s *Store) primerChecklistCandidatesLocked(owner, language string, wanted map[domain.StudyItem]bool) []domain.StudyCandidate {
	var candidates []domain.StudyCandidate
	for _, candidate := range s.listStudyCandidatesLocked(owner, language) {
		if wanted[candidate.StudyItem] {
			candidates = append(candidates, candidate)
		}
	}
	return candidates
}

// primerChecklistReportsLocked reads the language's open Wrong-word reports.
// The caller holds s.mu.
func (s *Store) primerChecklistReportsLocked(owner, language string) []domain.StudyReport {
	return s.openStudyReportsLocked(func(r domain.StudyReport) bool {
		return r.OwnerID == owner && r.Language == language && r.Kind == domain.StudyReportWrongWord
	})
}

// primerChecklistDiscardsLocked reads the language's discards.
// The caller holds s.mu.
func (s *Store) primerChecklistDiscardsLocked(owner, language string) []domain.StudyDiscard {
	var discards []domain.StudyDiscard
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.Language == language {
			discards = append(discards, discard)
		}
	}
	return discards
}

// primerChecklistProgressLocked reads the language's Study progress.
// The caller holds s.mu.
func (s *Store) primerChecklistProgressLocked(owner, language string) []domain.StudyProgress {
	var progress []domain.StudyProgress
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.Language == language {
			progress = append(progress, item)
		}
	}
	return progress
}

// primerChecklistMaterialLocked reads the language's current material.
// The caller holds s.mu.
func (s *Store) primerChecklistMaterialLocked(owner, language string) []domain.StudyMaterial {
	material := make([]domain.StudyMaterial, 0, len(s.studyMaterial))
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.Language == language && !s.studySuperseded[item.ID] && !item.IsRefresh() {
			material = append(material, item)
		}
	}
	return material
}

// fixtureMaterialStates maps each current material's word to its state.
func fixtureMaterialStates(material []domain.StudyMaterial) map[domain.StudyItem]domain.StudyMaterialState {
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		states[item.StudyItem] = item.State
	}
	return states
}

// AnswerStudyPrimerCard records a card's first answer, or a later one. A later
// Again is not stored as an answer; it moves the card to its session's end. A card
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
	if answer == domain.StudyGradeAgain {
		// The repeat starts on the front again, so its turn is cleared.
		card.RevealedAt = time.Time{}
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
	if card.FirstAnswer != "" || !card.FirstAnsweredAt.IsZero() || !card.GotItAt.IsZero() || !card.RevealedAt.IsZero() {
		return domain.ErrStudyStale
	}
	card.FirstAnswer = domain.StudyPrimerAnswerAlreadyKnown
	card.FirstAnsweredAt = now.UTC()
	return nil
}

// RevealStudyPrimerCard records that the learner turned a card's front, so the
// back stays shown and Already known is refused afterwards (ADR 0190 §5, §10).
// A card answered Again starts its repeat on the front and may be turned again;
// a card answered Already known or Got it is not turned. A repeat keeps the
// turn's first time.
func (s *Store) RevealStudyPrimerCard(_ context.Context, owner, language, cardID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	card := s.studyPrimerCardLocked(owner, cardID)
	if card == nil || card.Language != language {
		return errNotFound
	}
	if card.FirstAnswer == domain.StudyPrimerAnswerAlreadyKnown || !card.GotItAt.IsZero() {
		return domain.ErrStudyStale
	}
	if card.RevealedAt.IsZero() {
		card.RevealedAt = now.UTC()
	}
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
