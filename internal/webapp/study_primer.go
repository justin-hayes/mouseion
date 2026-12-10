package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// studyPrimerLanguageEligible reports whether a language gets Primer batches:
// the modern-language provider route only, never a source-evidence language,
// whose Primer cards are deferred (ADR 0178 §3).
func studyPrimerLanguageEligible(language string) bool {
	return !cardpolicy.For(language).SourceEvidence
}

// studyPrimerOfferView is a Primer batch Today offers: its recorded batch and
// how many words it holds. The learner takes or declines it with one tap.
type studyPrimerOfferView struct {
	BatchID string
	Words   int
}

// studyPrimerCardView is a Primer card: the word and its notes, never a
// sentence. The front is the citation headword (with its article where the
// dictionary gives one) and why the word is coming up; the back is the
// material's Gloss, the part-of-speech line and the dictionary forms line.
type studyPrimerCardView struct {
	CardID, BatchID string
	// First is true while the card has no first answer, so a repeated tap can
	// be refused.
	First      bool
	ShowAnswer bool
	Headword   string
	Gloss      string
	// PartOfSpeech is the word's part of speech under its headword; Forms is
	// the dictionary forms line. Both are empty where the language or index
	// gives none.
	PartOfSpeech string
	Forms        string
	Reason       *studyCardReason
	// DiscardName and DiscardPartOfSpeech name the word on the Discard control.
	// A Primer card always offers Discard: its word is never in study, held or
	// discarded (ADR 0178 §5).
	DiscardName, DiscardPartOfSpeech string
}

// loadStudyPrimer serves Today's Primer step: the next card of a taken batch,
// or a batch on offer. It reports whether it served something. Reviews come
// first, so the caller reaches it only once the finish line is reached. A taken
// batch's cards are served whatever the language's Study status is now: the
// learner started them while Acquiring (ADR 0178 §4, §5).
func (h *Handler) loadStudyPrimer(r *http.Request, owner string, view *studyPageView, progress []domain.StudyProgress, now time.Time) (bool, error) {
	if !studyPrimerLanguageEligible(view.Language) {
		// Source-evidence languages' Primer cards are deferred (ADR 0178 §3).
		return false, nil
	}
	ctx, store, day := r.Context(), h.services.Store.Study, domain.StudyDay(now)
	cards, err := h.loadStudyPrimerCards(ctx, owner, view.Language, now)
	if err != nil {
		return false, err
	}
	if card, ok := domain.NextStudyPrimerCard(cards); ok {
		if err := h.loadStudyPrimerCard(r, owner, view, card); err != nil {
			return false, err
		}
		total, answered, current := domain.StudyPrimerBatchProgress(cards, card.ID)
		view.PrimerBatch = &studyBatchProgressView{Total: total, Answered: answered, Current: current}
		return true, nil
	}
	ledger, err := store.StudyPrimerBatchLedger(ctx, owner, view.Language, day)
	if err != nil {
		return false, err
	}
	if !domain.StudyPrimerBatchOfferable(ledger, view.Status) {
		return false, nil
	}
	batch, err := h.primerOfferBatch(ctx, owner, view.Language, progress, now)
	if err != nil {
		return false, err
	}
	if len(batch) == 0 {
		return false, nil
	}
	recorded, err := store.RecordStudyPrimerBatchOffer(ctx, owner, view.Language, day, now)
	if err != nil {
		return false, err
	}
	view.PrimerOffer = &studyPrimerOfferView{BatchID: recorded.ID, Words: len(batch)}
	return true, nil
}

// loadStudyPrimerCards reads the day's Primer cards without the words the
// learner discarded: a discard takes the word out of the rest of its batch, and
// nothing replaces it (ADR 0146 §4, ADR 0178 §5). Undo deletes the discard, and
// the card returns where it was.
func (h *Handler) loadStudyPrimerCards(ctx context.Context, owner, language string, now time.Time) ([]domain.StudyPrimerCard, error) {
	store, day := h.services.Store.Study, domain.StudyDay(now)
	cards, err := store.ListStudyPrimerCards(ctx, owner, language, day)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return cards, nil
	}
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return domain.StudyPrimerCardsWithoutDiscards(cards, discards), nil
}

// loadStudyPrimerCard fills a Primer card's Gloss-only view. It reads the Study
// material for its Gloss and the dictionary index for the article and forms; it
// never reads the material's sentence, translation, alignment or Book.
func (h *Handler) loadStudyPrimerCard(r *http.Request, owner string, view *studyPageView, card domain.StudyPrimerCard) error {
	ctx := r.Context()
	material, err := h.services.Store.Study.GetStudyMaterial(ctx, owner, card.MaterialID)
	if err != nil {
		return err
	}
	headword, forms := h.studyPrimerCardForms(ctx, view.Language, card)
	reason, hasReason, err := h.studyWordReason(ctx, owner, view.Language, card.StudyItem)
	if err != nil {
		return err
	}
	discardName, discardPartOfSpeech := studyDiscardName(view.Language, card.StudyItem)
	primer := &studyPrimerCardView{
		CardID: card.ID, BatchID: card.BatchID, First: card.FirstAnswer == "",
		ShowAnswer: r.URL.Query().Get("answer") == "1",
		Headword:   headword, Gloss: material.Gloss, Forms: forms,
		DiscardName: discardName, DiscardPartOfSpeech: discardPartOfSpeech,
	}
	if hasReason {
		primer.Reason = &reason
	}
	if !card.IsIdiom() && card.UPOS != "" {
		primer.PartOfSpeech = capitalized(concordancePartOfSpeechName(card.UPOS))
	}
	view.PrimerCard = primer
	return nil
}

// studyPrimerCardForms are the card's citation headword with its article (for a
// noun the dictionary index gives one for) and its dictionary forms line. No
// dictionary, no entry, or a failed read leaves the bare headword and no forms.
func (h *Handler) studyPrimerCardForms(ctx context.Context, language string, card domain.StudyPrimerCard) (headword, forms string) {
	headword = lemmadisplay.Format(language, card.CanonicalLemma, card.UPOS)
	if h.services.Dictionary == nil || card.IsIdiom() || !studyFormsApply(language, card.UPOS) {
		return headword, ""
	}
	entry, found, err := h.services.Dictionary.Lookup(ctx, enrichment.LexicalLookupRequest{
		Language: language, CanonicalLemma: card.CanonicalLemma, UPOS: card.UPOS,
	})
	if err != nil {
		log.Printf("mouseion: look up Primer card forms: %v", err)
		return headword, ""
	}
	if !found {
		return headword, ""
	}
	forms = studyFormsLine(language, card.UPOS, headword, entry)
	if strings.EqualFold(strings.TrimSpace(card.UPOS), "NOUN") {
		if article := strings.TrimSpace(entry.Article); article != "" {
			headword = withArticle(article, headword)
		}
	}
	return headword, forms
}

// primerOfferBatch is the Primer batch Today would offer now: the ranked Primer
// words whose Study material is ready, up to PrimerBatchSize. It reads no
// stored state but the facts the store returns. A language with no Primer source
// Book, no ready word, or every word filtered out offers nothing.
func (h *Handler) primerOfferBatch(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyBatchItem, error) {
	store := h.services.Store.Study
	signals, err := store.StudyPrimerSignals(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if signals.BookID == "" || len(signals.Words) == 0 {
		return nil, nil
	}
	material, err := store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	facts, err := h.primerFacts(ctx, owner, language, progress, now, signals, material)
	if err != nil {
		return nil, err
	}
	return primerReadyBatch(domain.StudyPrimerWords(facts), material), nil
}

// primerFacts builds the facts Primer selection reads for one language.
func (h *Handler) primerFacts(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time, signals domain.StudyPrimerSignals, material []domain.StudyMaterial) (domain.StudyPrimerFacts, error) {
	store := h.services.Store.Study
	identities := make([]domain.StudyItem, 0, len(signals.Words))
	for item := range signals.Words {
		identities = append(identities, item)
	}
	lookupIdentities := make([]domain.LookupIdentity, len(identities))
	for i, item := range identities {
		lookupIdentities[i] = item.LookupIdentity()
	}
	encounters, err := store.IdentityEncounters(ctx, owner, lookupIdentities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	lookups, err := store.IdentityLookupCounts(ctx, owner, language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	above, err := h.aboveStudyFrequencyFloorItems(ctx, owner, language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	kept := make(map[domain.StudyItem]bool, len(above))
	for _, identity := range above {
		kept[identity] = true
	}
	unoffered, err := h.studyUnoffered(ctx, owner, language)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	stream, err := store.GetStudyStreamAmong(ctx, owner, language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	cards, err := store.ListStudyPrimerCards(ctx, owner, language, domain.StudyDay(now))
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	return domain.StudyPrimerFacts{
		Signals:      signals,
		Occurrences:  primerOccurrences(stream),
		Met:          primerMet(encounters),
		LookedUp:     primerLookedUp(lookups),
		TooRare:      primerTooRare(identities, kept),
		InStudy:      primerInStudy(progress),
		Held:         primerItemSet(unoffered),
		Discarded:    primerItemSet(unoffered),
		Retired:      map[domain.StudyItem]bool{},
		InBatchToday: primerInBatch(cards),
		States:       primerMaterialStates(material),
	}, nil
}

// primerReadyBatch is the ready words in rank order, up to PrimerBatchSize. A
// material record that is not ready, or a word with none, is passed over.
func primerReadyBatch(words []domain.StudyPrimerWord, material []domain.StudyMaterial) []domain.StudyBatchItem {
	ready := make(map[domain.StudyItem]domain.StudyBatchItem, len(material))
	for _, item := range material {
		if item.State == domain.StudyMaterialReady {
			ready[item.StudyItem] = domain.StudyBatchItem{StudyItem: item.StudyItem, MaterialID: item.ID}
		}
	}
	batch := make([]domain.StudyBatchItem, 0, domain.PrimerBatchSize)
	for _, word := range words {
		item, ok := ready[word.StudyItem]
		if !word.Ready || !ok {
			continue
		}
		batch = append(batch, item)
		if len(batch) == domain.PrimerBatchSize {
			break
		}
	}
	return batch
}

// primerOccurrences is each candidate's count across the language's Books, the
// first key of ADR 0156's tier-5 order.
func primerOccurrences(stream domain.StudyStream) map[domain.StudyItem]int64 {
	occurrences := make(map[domain.StudyItem]int64, len(stream.Candidates))
	for _, candidate := range stream.Candidates {
		occurrences[candidate.StudyItem] = candidate.Occurrences
	}
	return occurrences
}

// primerMet names the words the learner's reading met at least once.
func primerMet(encounters map[domain.LookupIdentity]domain.EncounterStats) map[domain.StudyItem]bool {
	met := make(map[domain.StudyItem]bool, len(encounters))
	for identity, stats := range encounters {
		if stats.Count > 0 {
			met[domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] = true
		}
	}
	return met
}

// primerLookedUp names the words with at least one resolved Lookup.
func primerLookedUp(lookups map[domain.StudyItem]int64) map[domain.StudyItem]bool {
	lookedUp := make(map[domain.StudyItem]bool, len(lookups))
	for item, count := range lookups {
		if count > 0 {
			lookedUp[item] = true
		}
	}
	return lookedUp
}

// primerTooRare names the words below the Study frequency floor.
func primerTooRare(identities []domain.StudyItem, kept map[domain.StudyItem]bool) map[domain.StudyItem]bool {
	tooRare := make(map[domain.StudyItem]bool)
	for _, identity := range identities {
		if !kept[identity] {
			tooRare[identity] = true
		}
	}
	return tooRare
}

// primerInStudy names the words the learner has Study progress in.
func primerInStudy(progress []domain.StudyProgress) map[domain.StudyItem]bool {
	inStudy := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		inStudy[item.StudyItem] = true
	}
	return inStudy
}

// primerItemSet is the set of the given items.
func primerItemSet(items []domain.StudyItem) map[domain.StudyItem]bool {
	set := make(map[domain.StudyItem]bool, len(items))
	for _, item := range items {
		set[item] = true
	}
	return set
}

// primerInBatch names the words already in a taken Primer batch today.
func primerInBatch(cards []domain.StudyPrimerCard) map[domain.StudyItem]bool {
	inBatch := make(map[domain.StudyItem]bool, len(cards))
	for _, card := range cards {
		inBatch[card.StudyItem] = true
	}
	return inBatch
}

// primerMaterialStates is each word's current Study material state.
func primerMaterialStates(material []domain.StudyMaterial) map[domain.StudyItem]domain.StudyMaterialState {
	states := make(map[domain.StudyItem]domain.StudyMaterialState, len(material))
	for _, item := range material {
		states[item.StudyItem] = item.State
	}
	return states
}

// primerToday is what the day's Primer step holds for Today, read without
// recording an offer, so the Study overview's work-left rule can include it.
func (h *Handler) primerToday(ctx context.Context, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time) (domain.StudyPrimerToday, error) {
	if !studyPrimerLanguageEligible(language) {
		return domain.StudyPrimerToday{}, nil
	}
	store, day := h.services.Store.Study, domain.StudyDay(now)
	cards, err := h.loadStudyPrimerCards(ctx, owner, language, now)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	if _, ok := domain.NextStudyPrimerCard(cards); ok {
		return domain.StudyPrimerToday{CardsOutstanding: true}, nil
	}
	ledger, err := store.StudyPrimerBatchLedger(ctx, owner, language, day)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	if !domain.StudyPrimerBatchOfferable(ledger, status) {
		return domain.StudyPrimerToday{}, nil
	}
	batch, err := h.primerOfferBatch(ctx, owner, language, progress, now)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	return domain.StudyPrimerToday{OfferOnHand: len(batch) > 0}, nil
}

// takePrimerBatch takes Today's Primer batch: it marks the offer taken and
// writes the batch's cards from the words selected now. It introduces nothing
// into study.
func (h *Handler) takePrimerBatch(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	batchID := strings.TrimSpace(r.FormValue("batch"))
	if batchID == "" {
		redirect(w, r, back)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	batch, err := h.primerOfferBatch(r.Context(), owner, language, progress, now)
	if err != nil {
		fail(w, err)
		return
	}
	if len(batch) == 0 {
		redirect(w, r, back)
		return
	}
	_, err = store.TakeStudyPrimerBatch(r.Context(), owner, language, domain.StudyDay(now), now, domain.PrimerBatchesPerDay, batchID, batch)
	switch {
	case errors.Is(err, domain.ErrStudyBatchLimit), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	case err != nil:
		fail(w, err)
	default:
		redirect(w, r, back)
	}
}

// declinePrimerBatch declines Today's Primer batch. It writes no card and ends
// Today's Primer offers for the day, so Today moves on to new words.
func (h *Handler) declinePrimerBatch(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	batchID := strings.TrimSpace(r.FormValue("batch"))
	if batchID == "" {
		redirect(w, r, back)
		return
	}
	owner, now := user(r).ID, h.now()
	err := h.services.Store.Study.DeclineStudyPrimerBatch(r.Context(), owner, language, domain.PrimerBatchesPerDay, batchID, now)
	switch {
	case errors.Is(err, domain.ErrStudyBatchLimit), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	case err != nil:
		fail(w, err)
	default:
		redirect(w, r, back)
	}
}

// discardStudyPrimerCard records the learner's discard of the word whose Primer
// card they were shown (ADR 0146, ADR 0178 §5). It is keyed by vocabulary
// identity and claims no knowledge: no Study progress or review-log row is
// written. The word leaves the rest of its batch and nothing replaces it; the
// next card offers Undo, which lifts the discard and returns the card to the
// batch. A card answered or no longer the learner's changes nothing more than a
// stale grade does.
func (h *Handler) discardStudyPrimerCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	discard, err := h.services.Store.Study.DiscardStudyPrimerCard(r.Context(), user(r).ID, language, cardID, h.now())
	switch {
	case err == nil:
		redirectAfterDiscard(w, r, back, discard)
	case errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// answerPrimerCard records the learner's answer to a Primer card: Again shows
// it later in its batch, Got it completes it. It touches no Study progress.
func (h *Handler) answerPrimerCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	answer, answerOK := domain.ParseStudyGrade(r.FormValue("grade"))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if !answerOK || cardID == "" {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	first := r.FormValue("first") == "1"
	owner, now := user(r).ID, h.now()
	err := h.services.Store.Study.AnswerStudyPrimerCard(r.Context(), owner, language, cardID, answer, first, now)
	switch {
	case errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	case err != nil:
		fail(w, err)
	default:
		redirect(w, r, back)
	}
}
