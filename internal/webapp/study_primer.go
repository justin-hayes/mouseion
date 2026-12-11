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
	ShowAnswer      bool
	Headword        string
	Gloss           string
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

// primerDay is the learner, language and Study day one Primer read serves.
type primerDay struct {
	Owner, Language string
	Day             string
}

// newPrimerDay is the day's Primer read.
func newPrimerDay(owner, language string, now time.Time) primerDay {
	return primerDay{Owner: owner, Language: language, Day: domain.StudyDay(now)}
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
	ctx, store, day := r.Context(), h.services.Store.Study, newPrimerDay(owner, view.Language, now)
	cards, err := h.loadStudyPrimerCards(ctx, day)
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
	ledger, err := store.StudyPrimerBatchLedger(ctx, owner, day.Language, day.Day)
	if err != nil {
		return false, err
	}
	if !domain.StudyPrimerBatchOfferable(ledger, view.Status) {
		return false, nil
	}
	batch, err := h.primerOfferBatch(ctx, day, progress)
	if err != nil {
		return false, err
	}
	if len(batch) == 0 {
		return false, nil
	}
	recorded, err := store.RecordStudyPrimerBatchOffer(ctx, owner, day.Language, day.Day, now)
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
func (h *Handler) loadStudyPrimerCards(ctx context.Context, day primerDay) ([]domain.StudyPrimerCard, error) {
	store := h.services.Store.Study
	cards, err := store.ListStudyPrimerCards(ctx, day.Owner, day.Language, day.Day)
	if err != nil {
		return nil, err
	}
	if len(cards) == 0 {
		return cards, nil
	}
	discards, err := store.ListStudyDiscards(ctx, day.Owner, day.Language)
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
		CardID: card.ID, BatchID: card.BatchID,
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
	headword, entry, found := h.studyCitationHeadword(ctx, language, card.StudyItem)
	if !found {
		return headword, ""
	}
	return headword, studyFormsLine(language, card.UPOS, lemmadisplay.Format(language, card.CanonicalLemma, card.UPOS), entry)
}

// studyCitationHeadword is a word's citation headword, with its article for a
// noun the dictionary index gives one for, and the entry it read it from. It
// reports false when there is no dictionary entry, so a caller that shows forms
// reads nothing twice.
func (h *Handler) studyCitationHeadword(ctx context.Context, language string, item domain.StudyItem) (string, enrichment.LexicalEntry, bool) {
	headword := lemmadisplay.Format(language, item.CanonicalLemma, item.UPOS)
	if h.services.Dictionary == nil || item.IsIdiom() || !studyFormsApply(language, item.UPOS) {
		return headword, enrichment.LexicalEntry{}, false
	}
	entry, found, err := h.services.Dictionary.Lookup(ctx, enrichment.LexicalLookupRequest{
		Language: language, CanonicalLemma: item.CanonicalLemma, UPOS: item.UPOS,
	})
	if err != nil {
		log.Printf("mouseion: look up citation forms: %v", err)
		return headword, enrichment.LexicalEntry{}, false
	}
	if !found {
		return headword, enrichment.LexicalEntry{}, false
	}
	if strings.EqualFold(strings.TrimSpace(item.UPOS), "NOUN") {
		if article := strings.TrimSpace(entry.Article); article != "" {
			headword = withArticle(article, headword)
		}
	}
	return headword, entry, true
}

// primerOfferBatch is the Primer batch Today would offer now: the ranked Primer
// words whose Study material is ready, up to PrimerBatchSize. It reads no
// stored state but the facts the store returns. A language with no Primer source
// Book, no ready word, or every word filtered out offers nothing.
func (h *Handler) primerOfferBatch(ctx context.Context, day primerDay, progress []domain.StudyProgress) ([]domain.StudyBatchItem, error) {
	store := h.services.Store.Study
	signals, err := store.StudyPrimerSignals(ctx, day.Owner, day.Language)
	if err != nil {
		return nil, err
	}
	if signals.Source.BookID == "" || len(signals.Words) == 0 {
		return nil, nil
	}
	material, err := store.ListCurrentStudyMaterial(ctx, day.Owner, day.Language)
	if err != nil {
		return nil, err
	}
	facts, err := h.primerFacts(ctx, day, progress, signals, material)
	if err != nil {
		return nil, err
	}
	return primerReadyBatch(domain.StudyPrimerWords(facts), material), nil
}

// primerFacts builds the facts Primer selection reads for one language.
func (h *Handler) primerFacts(ctx context.Context, day primerDay, progress []domain.StudyProgress, signals domain.StudyPrimerSignals, material []domain.StudyMaterial) (domain.StudyPrimerFacts, error) {
	store := h.services.Store.Study
	identities := make([]domain.StudyItem, 0, len(signals.Words))
	for item := range signals.Words {
		identities = append(identities, item)
	}
	lookupIdentities := make([]domain.LookupIdentity, len(identities))
	for i, item := range identities {
		lookupIdentities[i] = item.LookupIdentity()
	}
	encounters, err := store.IdentityEncounters(ctx, day.Owner, lookupIdentities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	lookups, err := store.IdentityLookupCounts(ctx, day.Owner, day.Language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	above, err := h.aboveStudyFrequencyFloorItems(ctx, day.Owner, day.Language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	held, discarded, err := h.studyHolds(ctx, day.Owner, day.Language)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	// Primer selection reads only candidate occurrence counts across the
	// language's Books, never the language-wide reading signals (#3677).
	candidates, err := store.ListStudyCandidatesAmong(ctx, day.Owner, day.Language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	cards, err := store.ListStudyPrimerCardRecords(ctx, day.Owner, day.Language)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	return domain.StudyPrimerFactsOf(domain.StudyPrimerEvidence{
		Signals:    signals,
		Stream:     domain.StudyStream{Candidates: candidates},
		Encounters: encounters,
		Lookups:    lookups,
		TooRare:    primerTooRare(identities, above),
		Progress:   progress,
		Held:       held,
		Discarded:  discarded,
		Cards:      cards,
		StudyDay:   day.Day,
		States:     primerMaterialStates(material),
	}), nil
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

// primerTooRare names the words below the Study frequency floor: every asked-for
// word the floor read did not keep.
func primerTooRare(identities, above []domain.StudyItem) map[domain.StudyItem]bool {
	kept := make(map[domain.StudyItem]bool, len(above))
	for _, identity := range above {
		kept[identity] = true
	}
	tooRare := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		if !kept[identity] {
			tooRare[identity] = true
		}
	}
	return tooRare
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
// recording an offer, so the Study overview's work-left rule can include it. A
// day at its cap, or a language with no ready Primer word left, holds nothing.
func (h *Handler) primerToday(ctx context.Context, day primerDay, status domain.StudyStatus, progress []domain.StudyProgress) (domain.StudyPrimerToday, error) {
	if !studyPrimerLanguageEligible(day.Language) {
		return domain.StudyPrimerToday{}, nil
	}
	store := h.services.Store.Study
	cards, err := h.loadStudyPrimerCards(ctx, day)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	if _, ok := domain.NextStudyPrimerCard(cards); ok {
		return domain.StudyPrimerToday{CardsOutstanding: true}, nil
	}
	ledger, err := store.StudyPrimerBatchLedger(ctx, day.Owner, day.Language, day.Day)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	if !domain.StudyPrimerBatchOfferable(ledger, status) {
		return domain.StudyPrimerToday{}, nil
	}
	batch, err := h.primerOfferBatch(ctx, day, progress)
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
	batch, err := h.primerOfferBatch(r.Context(), newPrimerDay(owner, language, now), progress)
	if err != nil {
		fail(w, err)
		return
	}
	if len(batch) == 0 {
		redirect(w, r, back)
		return
	}
	_, err = store.TakeStudyPrimerBatch(r.Context(), owner, language, now, domain.PrimerBatchesPerDay, batchID, batch)
	primerFormOutcome(w, r, back, err)
}

// declinePrimerBatch declines Today's Primer batch. It writes no card. The
// batch used one of the day's places, so Today offers the next batch while the
// day has one left, and is Done once its offers are exhausted (ADR 0178 §4, §7).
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
	err := h.services.Store.Study.DeclineStudyPrimerBatch(r.Context(), owner, language, now, domain.PrimerBatchesPerDay, batchID)
	primerFormOutcome(w, r, back, err)
}

// primerFormOutcome sends a Primer form's outcome back to the page it came
// from. An offer already answered or gone, and a day whose cap refuses one, all
// change nothing; any other failure is reported.
func primerFormOutcome(w http.ResponseWriter, r *http.Request, back string, err error) {
	switch {
	case err == nil, errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrStudyBatchLimit):
		redirect(w, r, back)
	default:
		fail(w, err)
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
// it later in its batch, Got it completes it. It touches no Study progress; the
// stored card decides whether the answer is the first, so no form flag says.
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
	owner, now := user(r).ID, h.now()
	err := h.services.Store.Study.AnswerStudyPrimerCard(r.Context(), owner, language, cardID, answer, now)
	primerFormOutcome(w, r, back, err)
}
