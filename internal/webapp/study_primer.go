package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// primerBatchStore is the day's Primer batches: the signals an offer is chosen
// from, the day's ledger, and the writes that record, take and decline a batch
// (ADR 0178 §3-4).
type primerBatchStore interface {
	// StudyPrimerSignals is the Primer span of the language's Primer source
	// Book: each word's count and first position within the next span word
	// tokens (ADR 0178 §3, ADR 0190 §2).
	StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error)
	// StudyPrimerBatchLedger is the day's Primer batches by outcome.
	// RecordStudyPrimerBatchOffer returns the day's open offer, recording one
	// when none is open, and TakeStudyPrimerBatch marks it taken and writes its
	// cards. DeclineStudyPrimerBatch marks it declined. The take and decline
	// carry the day's cap; domain.ErrStudyBatchLimit means it is reached.
	StudyPrimerBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error)
	RecordStudyPrimerBatchOffer(ctx context.Context, owner, language, studyDay string, now time.Time) (domain.StudyPrimerBatch, error)
	TakeStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error)
	DeclineStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string) error
}

// primerCardStore is a taken batch's cards: the day's cards and every card
// record across Study days, recording an answer, and the Already-known answer
// with its undo (ADR 0178 §5, ADR 0190 §5).
type primerCardStore interface {
	// ListStudyPrimerCards is the cards of the language's taken Primer batches
	// on a Study day, oldest batch first. ListStudyPrimerCardRecords is every
	// card of the language with its batch's Study day and first answer, the
	// facts Primer selection takes from the card rows across Study days
	// (ADR 0178 §5). AnswerStudyPrimerCard records one card's first answer, or
	// a later one; a completed card is domain.ErrStudyStale.
	// PreScreenStudyPrimerCard records Already known on an untouched card, and
	// ClearStudyPrimerCardFirstAnswer is its immediate undo;
	// StudyPrimerCardUndoable reports the card while that undo is offered
	// (ADR 0190 §5, §10).
	ListStudyPrimerCards(ctx context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error)
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	AnswerStudyPrimerCard(ctx context.Context, owner, language, cardID string, answer domain.StudyGrade, now time.Time) error
	PreScreenStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) error
	ClearStudyPrimerCardFirstAnswer(ctx context.Context, owner, language, cardID string, now time.Time) error
	StudyPrimerCardUndoable(ctx context.Context, owner, language, cardID string) (domain.StudyPrimerCard, bool, error)
}

// primerReadingStore is the reading evidence Primer selection reads: the
// learner's encounters and Lookup counts, the candidate occurrence counts, the
// words in study, the material and its Gloss, the New-word reason, the words a
// report holds or the learner discarded, and the frequency floor (ADR 0160,
// ADR 0178 §3). Its embedded seams are the reads it shares with other Study
// pages.
type primerReadingStore interface {
	// IdentityEncounters and IdentityLookupCounts are the two facts Primer
	// selection reads of the learner's reading.
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
	IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error)
	// ListStudyCandidatesAmong is the candidate read alone for the given
	// identities, without the language-wide reading signals: Primer selection
	// reads only candidate occurrence counts across the language's Books,
	// never the reading signals (#3677).
	ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	// GetStudyMaterial reads the material a card's Gloss comes from;
	// ListCurrentStudyMaterial is the language's current material, whose ready
	// state an offer is chosen from.
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	studyReasonStore
	studyHoldsStore
	studyFrequencyStore
}

// primerDiscardStore is a Primer card's discard (ADR 0146 §4, ADR 0178 §5):
// the learner's answer that Study never offers the word. It is keyed by
// vocabulary identity: priming writes no Study progress, so the discard removes
// none and Undo only lifts it. Reading the language's discards, which take a
// discarded word out of the rest of its batch, is a read of its own
// (primerDayCardsStore).
type primerDiscardStore interface {
	DiscardStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) (domain.StudyDiscard, error)
}

// primerSessionStore is a Primer session: starting one, reading one by the ID
// starting it returned, and its cards (ADR 0190 §3, §10). A session is never
// inferred as "the latest".
type primerSessionStore interface {
	// StartStudyPrimerSession records a session taken with the chosen span and
	// its cards: every ready ranked word, in rank order, with no size cap.
	StartStudyPrimerSession(ctx context.Context, owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error)
	// StudyPrimerSession is one named session; anything else is
	// domain.ErrNotFound.
	StudyPrimerSession(ctx context.Context, owner, language, batchID string) (domain.StudyPrimerBatch, error)
	// StudyPrimerSessionCards is that session's cards in rank order.
	StudyPrimerSessionCards(ctx context.Context, owner, language, batchID string) ([]domain.StudyPrimerCard, error)
}

// primerStore is the aggregate the Primer handler group holds (ADR 0178): the
// day's batch ledger and its offer, take and decline; the batch's cards and
// card records; answering or discarding a card; the reading evidence selection
// reads; and a Primer session (ADR 0190 §3). Helpers take only the seam they
// call — the shared primerToday reads through primerReadStore, for example, and
// answerPrimerCard writes through primerAnswerStore — and the Study store
// embeds the aggregate, so wiring still passes one value (ADR 0088). No
// interface grows past ten entries.
type primerStore interface {
	primerBatchStore
	primerCardStore
	primerReadingStore
	primerDiscardStore
	primerSessionStore
}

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

// session clears the Study day, so a Primer session's selection does not apply
// Today's "already in a batch today" rule: a session holds every ready word in
// its span, even one another session held today (ADR 0190 §3). Retiring and
// discarding still apply, because they do not depend on the day.
func (d primerDay) session() primerDay {
	d.Day = ""
	return d
}

// loadStudyPrimer serves Today's Primer step: the next card of a taken batch,
// or a batch on offer. It reports whether it served something. Reviews come
// first, so the caller reaches it only once the finish line is reached. A taken
// batch's cards are served whatever the language's Study status is now: the
// learner started them while Acquiring (ADR 0178 §4, §5).
func (h *Handler) loadStudyPrimer(r *http.Request, store primerStore, owner string, view *studyPageView, progress []domain.StudyProgress, now time.Time) (bool, error) {
	if !studyPrimerLanguageEligible(view.Language) {
		// Source-evidence languages' Primer cards are deferred (ADR 0178 §3).
		return false, nil
	}
	ctx, day := r.Context(), newPrimerDay(owner, view.Language, now)
	cards, err := h.loadStudyPrimerCards(ctx, store, day)
	if err != nil {
		return false, err
	}
	if card, ok := domain.NextStudyPrimerCard(cards); ok {
		if err := h.loadStudyPrimerCard(r, store, owner, view, card); err != nil {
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
	batch, err := h.primerOfferBatch(ctx, store, day, progress)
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

// primerDayCardsStore is what reading a day's Primer cards takes: the day's
// cards and the language's discards, which take a discarded word out of the
// rest of its batch (ADR 0146 §4, ADR 0178 §5).
type primerDayCardsStore interface {
	ListStudyPrimerCards(ctx context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error)
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
}

// loadStudyPrimerCards reads the day's Primer cards without the words the
// learner discarded: a discard takes the word out of the rest of its batch, and
// nothing replaces it (ADR 0146 §4, ADR 0178 §5). Undo deletes the discard, and
// the card returns where it was.
func (h *Handler) loadStudyPrimerCards(ctx context.Context, store primerDayCardsStore, day primerDay) ([]domain.StudyPrimerCard, error) {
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

// primerCardViewStore is what a Primer card's Gloss-only view reads: the Study
// material its Gloss comes from and the New-word reason (ADR 0178 §5).
type primerCardViewStore interface {
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	studyReasonStore
}

// loadStudyPrimerCard fills a Primer card's Gloss-only view. It reads the Study
// material for its Gloss and the dictionary index for the article and forms; it
// never reads the material's sentence, translation, alignment or Book.
func (h *Handler) loadStudyPrimerCard(r *http.Request, store primerCardViewStore, owner string, view *studyPageView, card domain.StudyPrimerCard) error {
	ctx := r.Context()
	material, err := store.GetStudyMaterial(ctx, owner, card.MaterialID)
	if err != nil {
		return err
	}
	headword, forms := h.studyPrimerCardForms(ctx, view.Language, card)
	reason, hasReason, err := h.studyWordReason(ctx, store, owner, view.Language, card.StudyItem)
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
	if strings.EqualFold(strings.TrimSpace(string(item.UPOS)), "NOUN") {
		if article := strings.TrimSpace(entry.Article); article != "" {
			headword = withArticle(article, headword)
		}
	}
	return headword, entry, true
}

// primerSelectionStore is the reading evidence Primer selection reads: the
// learner's encounters and Lookup counts, the candidate occurrence counts, the
// card records, the words a report holds or the learner discarded, and the
// frequency floor (ADR 0160, ADR 0178 §3).
type primerSelectionStore interface {
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
	IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error)
	ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error)
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	studyHoldsStore
	studyFrequencyStore
}

// primerOfferStore is what choosing an offer takes: the span it ranks and the
// language's current material, read through the selection facts.
type primerOfferStore interface {
	StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	primerSelectionStore
}

// primerTodaySpan is Today's fixed Primer horizon, in word tokens. Today keeps
// the horizon it has always had while Priming replaces it on its own surface
// (ADR 0190 §1-§2).
const primerTodaySpan = 5000

// primerSpanSelection is one span's ranked Primer words and the material that
// can serve them, with the signals the source Book's span gave. A language with
// no Primer source Book, or one whose span names no word, selects nothing.
func (h *Handler) primerSpanSelection(ctx context.Context, store primerOfferStore, day primerDay, progress []domain.StudyProgress, span int) (domain.StudyPrimerSignals, []domain.StudyPrimerWord, []domain.StudyMaterial, error) {
	signals, err := store.StudyPrimerSignals(ctx, day.Owner, day.Language, span)
	if err != nil {
		return domain.StudyPrimerSignals{}, nil, nil, err
	}
	if signals.Source.BookID == "" || len(signals.Words) == 0 {
		return signals, nil, nil, nil
	}
	material, err := store.ListCurrentStudyMaterial(ctx, day.Owner, day.Language)
	if err != nil {
		return signals, nil, nil, err
	}
	facts, err := h.primerFacts(ctx, store, day, progress, signals, material)
	if err != nil {
		return signals, nil, nil, err
	}
	return signals, domain.StudyPrimerWords(facts), material, nil
}

// primerOfferBatch is the Primer batch Today would offer now: the ranked Primer
// words whose Study material is ready, up to PrimerBatchSize. It reads no
// stored state but the facts the store returns. A language with no Primer source
// Book, no ready word, or every word filtered out offers nothing.
func (h *Handler) primerOfferBatch(ctx context.Context, store primerOfferStore, day primerDay, progress []domain.StudyProgress) ([]domain.StudyBatchItem, error) {
	_, words, material, err := h.primerSpanSelection(ctx, store, day, progress, primerTodaySpan)
	if err != nil || len(words) == 0 {
		return nil, err
	}
	return primerReadyBatch(words, material), nil
}

// primerFacts builds the facts Primer selection reads for one language.
func (h *Handler) primerFacts(ctx context.Context, store primerSelectionStore, day primerDay, progress []domain.StudyProgress, signals domain.StudyPrimerSignals, material []domain.StudyMaterial) (domain.StudyPrimerFacts, error) {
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
	above, err := h.aboveStudyFrequencyFloorItems(ctx, store, day.Owner, day.Language, identities)
	if err != nil {
		return domain.StudyPrimerFacts{}, err
	}
	held, discarded, err := h.studyHolds(ctx, store, day.Owner, day.Language)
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
	items := domain.StudyPrimerSessionItems(words, material)
	if len(items) > domain.PrimerBatchSize {
		items = items[:domain.PrimerBatchSize]
	}
	return items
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

// primerReadStore is the read-only Primer state Today's work-left answer needs:
// the day's ledger and cards and the offer's selection reads. A caller that
// only asks whether Primer work is left, from this family or another, takes
// none of the family's writes.
type primerReadStore interface {
	StudyPrimerBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error)
	primerDayCardsStore
	primerOfferStore
}

// primerToday is what the day's Primer step holds for Today, read without
// recording an offer, so the Study overview's work-left rule can include it. A
// day at its cap, or a language with no ready Primer word left, holds nothing.
func (h *Handler) primerToday(ctx context.Context, store primerReadStore, day primerDay, status domain.StudyStatus, progress []domain.StudyProgress) (domain.StudyPrimerToday, error) {
	if !studyPrimerLanguageEligible(day.Language) {
		return domain.StudyPrimerToday{}, nil
	}
	cards, err := h.loadStudyPrimerCards(ctx, store, day)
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
	batch, err := h.primerOfferBatch(ctx, store, day, progress)
	if err != nil {
		return domain.StudyPrimerToday{}, err
	}
	return domain.StudyPrimerToday{OfferOnHand: len(batch) > 0}, nil
}

// primerTakeStore is what taking a batch takes: the learner's progress, the
// offer's selection reads, and the write that marks it taken.
type primerTakeStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	TakeStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error)
	primerOfferStore
}

// takePrimerBatch takes Today's Primer batch: it marks the offer taken and
// writes the batch's cards from the words selected now. It introduces nothing
// into study.
func (h *Handler) takePrimerBatch(store primerTakeStore, w http.ResponseWriter, r *http.Request) {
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
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	batch, err := h.primerOfferBatch(r.Context(), store, newPrimerDay(owner, language, now), progress)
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

// primerDeclineStore is the one write declining a batch makes.
type primerDeclineStore interface {
	DeclineStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string) error
}

// declinePrimerBatch declines Today's Primer batch. It writes no card. The
// batch used one of the day's places, so Today offers the next batch while the
// day has one left, and is Done once its offers are exhausted (ADR 0178 §4, §7).
func (h *Handler) declinePrimerBatch(store primerDeclineStore, w http.ResponseWriter, r *http.Request) {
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
	err := store.DeclineStudyPrimerBatch(r.Context(), owner, language, now, domain.PrimerBatchesPerDay, batchID)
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
func (h *Handler) discardStudyPrimerCard(store primerDiscardStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	if sessionBack, scoped, sessionOK := h.studySessionFormBack(r.Context(), h.services.Store.Study, owner, language, r); scoped {
		if !sessionOK {
			redirect(w, r, studyPrimingPath(language))
			return
		}
		back = sessionBack
	}
	discard, err := store.DiscardStudyPrimerCard(r.Context(), owner, language, cardID, now)
	switch {
	case err == nil:
		redirectAfterDiscard(w, r, back, discard)
	case errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// primerAnswerStore is the writes answering a Primer card makes, the read that
// offers the Already-known undo, and the session read that checks the card
// belongs to the session a form names.
type primerAnswerStore interface {
	primerCardStore
	primerSessionStore
}

// answerPrimerCard records the learner's answer to a Primer card: Again shows
// it later in its batch, Got it completes it, and Already known pre-screens the
// word (ADR 0190 §5). It touches no Study progress; the stored card decides
// whether the answer is the first, so no form flag says. Already known is
// refused once the card has been turned: the form carries the rendered view and
// must say the front, and the store's write refuses every answered card anyway.
// A form scoped to a session carries its ID, and a card that is not in that
// session changes nothing (ADR 0190 §3).
func (h *Handler) answerPrimerCard(store primerAnswerStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	answer, answerOK := domain.ParseStudyPrimerAnswer(r.FormValue("grade"))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if !answerOK || cardID == "" {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	if sessionBack, scoped, sessionOK := h.studySessionFormBack(r.Context(), store, owner, language, r); scoped {
		if !sessionOK {
			redirect(w, r, studyPrimingPath(language))
			return
		}
		back = sessionBack
	}
	if answer == domain.StudyPrimerAnswerAlreadyKnown {
		if r.FormValue(studyPrimerTurnedParam) != studyPrimerFrontValue {
			// A turned card shows the Gloss, so Already known is no recognition
			// claim any more (ADR 0190 §5).
			redirect(w, r, back)
			return
		}
		err := store.PreScreenStudyPrimerCard(r.Context(), owner, language, cardID, now)
		if err == nil {
			redirect(w, r, studyBackWith(back, url.Values{studyPreScreenedParam: {cardID}}.Encode()))
			return
		}
		primerFormOutcome(w, r, back, err)
		return
	}
	grade, _ := answer.Grade()
	err := store.AnswerStudyPrimerCard(r.Context(), owner, language, cardID, grade, now)
	primerFormOutcome(w, r, back, err)
}

// undoPreScreenStudyPrimerCard reverses an Already-known answer while its Undo
// is offered: it clears the first answer and its time, so the card is offered
// again (ADR 0190 §5, §10). Like a stale grade, a refused Undo changes nothing:
// the learner is sent back to the page, and a second tap changes nothing.
func (h *Handler) undoPreScreenStudyPrimerCard(store primerAnswerStore, w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid undo", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	if sessionBack, scoped, sessionOK := h.studySessionFormBack(r.Context(), store, owner, language, r); scoped {
		if !sessionOK {
			redirect(w, r, studyPrimingPath(language))
			return
		}
		back = sessionBack
	}
	err := store.ClearStudyPrimerCardFirstAnswer(r.Context(), owner, language, cardID, now)
	primerFormOutcome(w, r, back, err)
}
