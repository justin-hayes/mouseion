package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
)

// primerCardStore is a Primer card's history and answers: every card record
// across sessions, recording an answer, and the Already-known answer with its
// undo (ADR 0178 §5, ADR 0190 §5).
type primerCardStore interface {
	// ListStudyPrimerCardRecords is every card of the language with its
	// session's Study day and first answer, the facts Primer selection takes
	// from the card rows across Study days (ADR 0178 §5).
	// AnswerStudyPrimerCard records one card's first answer, or a later one; a
	// completed card is domain.ErrStudyStale.
	// PreScreenStudyPrimerCard records Already known on an untouched card, and
	// ClearStudyPrimerCardFirstAnswer is its immediate undo;
	// StudyPrimerCardUndoable reports the card while that undo is offered
	// (ADR 0190 §5, §10).
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	AnswerStudyPrimerCard(ctx context.Context, owner, language, cardID string, answer domain.StudyGrade, now time.Time) error
	PreScreenStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) error
	RevealStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) error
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
	// state a session's words are chosen from.
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	studyReasonStore
	studyHoldsStore
	studyFrequencyStore
}

// primerDiscardStore is a Primer card's discard (ADR 0146 §4, ADR 0178 §5):
// the learner's answer that Study never offers the word. It is keyed by
// vocabulary identity: priming writes no Study progress, so the discard removes
// none and Undo only lifts it.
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
// language's card records and answers; the reading evidence selection reads; a
// Primer session (ADR 0190 §3); and a card's discard. Helpers take only the
// seam they call, and the Study store embeds the aggregate, so wiring still
// passes one value (ADR 0088). No interface grows past ten entries.
type primerStore interface {
	primerCardStore
	primerReadingStore
	primerOfferStore
	primerDiscardStore
	primerSessionStore
}

// studyPrimerCardView is a Primer card: the word and its notes, never a
// sentence. The front is the citation headword (with its article where the
// dictionary gives one) and why the word is coming up; the back is the
// material's Gloss, the part-of-speech line and the dictionary forms line.
type studyPrimerCardView struct {
	CardID, BatchID string
	ShowAnswer      bool
	// OfferAlreadyKnown reports that the card has no first answer and no
	// recorded turn, so its front offers Already known. A repeat front (an Again
	// answer) still shows the word but does not offer the claim again, and a
	// turned card's back never does (ADR 0190 §5, §10).
	OfferAlreadyKnown bool
	Headword          string
	Gloss             string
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

// primerDay is the learner and language one Primer read serves.
type primerDay struct {
	Owner, Language string
}

// newPrimerDay is the day's Primer read.
func newPrimerDay(owner, language string) primerDay {
	return primerDay{Owner: owner, Language: language}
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
		// The server records the turn, so the back stays shown across a reload
		// and Already known is refused after it (ADR 0190 §5, §10).
		ShowAnswer:        !card.RevealedAt.IsZero(),
		OfferAlreadyKnown: card.FirstAnswer == "" && card.RevealedAt.IsZero(),
		Headword:          headword, Gloss: material.Gloss, Forms: forms,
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

// primerOfferStore is what choosing a session's words takes: the span it ranks
// and the language's current material, read through the selection facts.
type primerOfferStore interface {
	StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	primerSelectionStore
}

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
		States:     primerMaterialStates(material),
	}), nil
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

// discardStudyPrimerCard records the learner's discard of the word whose Primer
// card they were shown (ADR 0146, ADR 0178 §5). It is keyed by vocabulary
// identity and claims no knowledge: no Study progress or review-log row is
// written. The word leaves the rest of its session and nothing replaces it; the
// next card offers Undo, which lifts the discard and returns the card to the
// session. A card answered or no longer the learner's changes nothing more than a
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
// it later in its session, Got it completes it, and Already known pre-screens the
// word (ADR 0190 §5). It touches no Study progress; the stored card decides
// whether the answer is the first, so no form flag says. Already known is
// refused once the card has been turned: the form carries the rendered view and
// must say the front, and the store's write refuses a recorded turn as well as
// every answered card.
// A form scoped to a session carries its ID, and a card that is not in that
// session changes nothing (ADR 0190 §3). Already known is a Priming action, so
// it takes only a session-scoped form: a form with no session changes nothing.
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
	sessionBack, scoped, sessionOK := h.studySessionFormBack(r.Context(), store, owner, language, r)
	if answer == domain.StudyPrimerAnswerAlreadyKnown && !scoped {
		redirect(w, r, back)
		return
	}
	if scoped {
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

// revealStudyPrimerCard records that the learner turned a Primer card's front,
// so the back stays shown and Already known is refused afterwards (ADR 0190 §5,
// §10). The server, not the client, observes the turn: the posted card must
// belong to the learner's session, and the store refuses a completed or
// pre-screened card. A stale or foreign session goes back to the span choice,
// and a card that moved on changes nothing more than a stale grade does.
func (h *Handler) revealStudyPrimerCard(store primerAnswerStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid reveal", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	back, scoped, sessionOK := h.studySessionFormBack(r.Context(), store, owner, language, r)
	if !scoped || !sessionOK {
		redirect(w, r, studyPrimingPath(language))
		return
	}
	err := store.RevealStudyPrimerCard(r.Context(), owner, language, cardID, now)
	primerFormOutcome(w, r, back, err)
}

// undoPreScreenStudyPrimerCard reverses an Already-known answer while its Undo
// is offered: it clears the first answer and its time, so the card is offered
// again (ADR 0190 §5, §10). Like a stale grade, a refused Undo changes nothing:
// the learner is sent back to the page, and a second tap changes nothing. The
// offer belongs to a Priming session that holds the card, so a form with no
// session, or one that does not hold the card, changes nothing.
func (h *Handler) undoPreScreenStudyPrimerCard(store primerAnswerStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid undo", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	back, scoped, sessionOK := h.studySessionFormBack(r.Context(), store, owner, language, r)
	if !scoped || !sessionOK {
		redirect(w, r, studyPrimingPath(language))
		return
	}
	err := store.ClearStudyPrimerCardFirstAnswer(r.Context(), owner, language, cardID, now)
	primerFormOutcome(w, r, back, err)
}

// primerFormOutcome sends a Primer form's outcome back to the page it came
// from. A card already answered or gone changes nothing; any other failure is
// reported.
func primerFormOutcome(w http.ResponseWriter, r *http.Request, back string, err error) {
	switch {
	case err == nil, errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}
