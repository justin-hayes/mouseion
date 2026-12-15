package webapp

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyProductionChoiceUndoParam names the signed undo offer an exclude choice
// returns with, shown above the next card.
const studyProductionChoiceUndoParam = "production-undo"

// studyProductionChoiceUndoView is the Undo offer of a "Don't practise
// producing" choice, shown above the next card: the signed token, the word it
// names, and the hidden fields that return the learner to the card they were
// on.
type studyProductionChoiceUndoView struct {
	Token string
	Name  string
	// Answer, Card, Production, ContextKind and ContextID preserve the page
	// and card the learner was on when they undo.
	Answer                       bool
	Card, ContextKind, ContextID string
	Production                   bool
}

// productionChoiceUndoPayload is the signed payload of a Production choice
// undo token. UpdatedAt and PreviousChosenAt are exact RFC3339Nano times.
type productionChoiceUndoPayload struct {
	Owner                string `json:"owner"`
	Language             string `json:"language"`
	ID                   string `json:"id"`
	UpdatedAt            string `json:"updated_at"`
	PreviousChoice       string `json:"previous_choice,omitempty"`
	PreviousChosenAt     string `json:"previous_chosen_at,omitempty"`
	ItemKind             string `json:"item_kind,omitempty"`
	CanonicalLemma       string `json:"canonical_lemma,omitempty"`
	UPOS                 string `json:"upos,omitempty"`
	LexicalDiscriminator string `json:"lexical_discriminator,omitempty"`
}

// studyProductionChoiceUndoKey returns the process-local key that signs undo
// tokens, generated once with crypto/rand. A restart losing it only drops
// outstanding undo offers.
func (h *Handler) studyProductionChoiceUndoKey() ([]byte, error) {
	h.productionChoiceUndoOnce.Do(func() {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			h.productionChoiceUndoErr = err
			return
		}
		h.productionChoiceUndoKey = key
	})
	if h.productionChoiceUndoErr != nil {
		return nil, h.productionChoiceUndoErr
	}
	return h.productionChoiceUndoKey, nil
}

// signStudyProductionChoiceUndo builds the signed undo token for an effective
// exclude choice: owner, language, row ID, exact updated_at, previous choice
// and previous chosen_at.
func (h *Handler) signStudyProductionChoiceUndo(owner, language string, change domain.StudyProductionChoiceChange) (string, error) {
	key, err := h.studyProductionChoiceUndoKey()
	if err != nil {
		return "", err
	}
	payload := productionChoiceUndoPayload{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
		ID: change.Current.ID, UpdatedAt: change.Current.UpdatedAt.UTC().Format(time.RFC3339Nano),
		PreviousChoice: string(change.PreviousChoice),
	}
	if change.Current.CanonicalLemma != "" {
		payload.ItemKind = change.Current.ItemKind.String()
		payload.CanonicalLemma = change.Current.CanonicalLemma
		payload.UPOS = string(change.Current.UPOS)
		payload.LexicalDiscriminator = change.Current.LexicalDiscriminator
	}
	if change.PreviousChoice != "" {
		payload.PreviousChosenAt = change.PreviousChosenAt.UTC().Format(time.RFC3339Nano)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(data)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + signature, nil
}

// verifyStudyProductionChoiceUndoToken checks a signed undo token in constant
// time and returns the receipt it carries.
func (h *Handler) verifyStudyProductionChoiceUndoToken(token string) (owner, language string, receipt domain.StudyProductionChoiceReceipt, ok bool) {
	payloadPart, signaturePart, found := strings.Cut(token, ".")
	if !found || payloadPart == "" || signaturePart == "" || strings.Contains(signaturePart, ".") {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	key, err := h.studyProductionChoiceUndoKey()
	if err != nil {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	if !validStudyProductionUndoSignature(key, payloadPart, signaturePart) {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	payload, decoded := decodeStudyProductionUndoPayload(payloadPart)
	if !decoded {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	return studyProductionUndoReceiptFromPayload(payload)
}

// validStudyProductionUndoSignature checks the token's MAC in constant time.
func validStudyProductionUndoSignature(key []byte, payloadPart, signaturePart string) bool {
	signature, err := base64.RawURLEncoding.DecodeString(signaturePart)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payloadPart))
	return hmac.Equal(signature, mac.Sum(nil))
}

// decodeStudyProductionUndoPayload reads the signed JSON payload and checks
// its required fields.
func decodeStudyProductionUndoPayload(payloadPart string) (productionChoiceUndoPayload, bool) {
	data, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return productionChoiceUndoPayload{}, false
	}
	var payload productionChoiceUndoPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return productionChoiceUndoPayload{}, false
	}
	if payload.Owner == "" || payload.Language == "" || payload.ID == "" || payload.UpdatedAt == "" {
		return productionChoiceUndoPayload{}, false
	}
	return payload, true
}

// studyProductionUndoReceiptFromPayload parses the payload's exact times and
// previous choice into a store receipt.
func studyProductionUndoReceiptFromPayload(payload productionChoiceUndoPayload) (owner, language string, receipt domain.StudyProductionChoiceReceipt, ok bool) {
	updatedAt, err := time.Parse(time.RFC3339Nano, payload.UpdatedAt)
	if err != nil {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	receipt = domain.StudyProductionChoiceReceipt{ID: payload.ID, ExpectedUpdatedAt: updatedAt}
	if payload.CanonicalLemma != "" {
		itemKind, kindOK := domain.ParseStudyItemKind(payload.ItemKind)
		if !kindOK {
			return "", "", domain.StudyProductionChoiceReceipt{}, false
		}
		receipt.StudyItem = domain.StudyItem{
			ItemKind: itemKind, Language: canonicalization.NormalizeLanguage(payload.Language),
			CanonicalLemma: payload.CanonicalLemma, UPOS: domain.UPOS(payload.UPOS),
			LexicalDiscriminator: payload.LexicalDiscriminator,
		}
	}
	if payload.PreviousChoice == "" {
		if payload.PreviousChosenAt != "" {
			return "", "", domain.StudyProductionChoiceReceipt{}, false
		}
		return payload.Owner, payload.Language, receipt, true
	}
	previous, valid := domain.ParseStudyProductionChoice(payload.PreviousChoice)
	if !valid || payload.PreviousChosenAt == "" {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	previousChosenAt, err := time.Parse(time.RFC3339Nano, payload.PreviousChosenAt)
	if err != nil {
		return "", "", domain.StudyProductionChoiceReceipt{}, false
	}
	receipt.PreviousChoice, receipt.PreviousChosenAt = previous, previousChosenAt
	return payload.Owner, payload.Language, receipt, true
}

// undoStudyProductionChoice reverses the learner's exclude choice while its
// Undo is offered (ADR 0192 §4). A stale, missing or invalid token changes
// nothing and returns the learner to the page they came from; a store failure
// is a server error. The returned page preserves the card and answer it was
// posted from.
func (h *Handler) undoStudyProductionChoice(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner := user(r).ID
	token := strings.TrimSpace(r.FormValue("undo_token"))
	tokenOwner, tokenLanguage, receipt, valid := h.verifyStudyProductionChoiceUndoToken(token)
	if !valid || tokenOwner != owner || canonicalization.NormalizeLanguage(tokenLanguage) != language {
		redirect(w, r, studyProductionChoiceUndoBack(r, back))
		return
	}
	err := h.services.Store.Study.UndoStudyProductionChoice(r.Context(), owner, language, receipt)
	switch {
	case err == nil:
		if restoreErr := h.restoreStudyProductionPlanAfterChoiceUndo(r, owner, language, receipt); restoreErr != nil {
			fail(w, restoreErr)
			return
		}
		redirect(w, r, studyProductionChoiceUndoBack(r, back))
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, studyProductionChoiceUndoBack(r, back))
	default:
		fail(w, err)
	}
}

// restoreStudyProductionPlanAfterChoiceUndo clears a same-day ineligible
// Production plan tombstone when the undone choice makes the word eligible
// again.
func (h *Handler) restoreStudyProductionPlanAfterChoiceUndo(r *http.Request, owner, language string, receipt domain.StudyProductionChoiceReceipt) error {
	store := h.services.Store.Study
	if store == nil || receipt.StudyItem.CanonicalLemma == "" {
		return nil
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		return err
	}
	current := findStudyProgressByIdentity(progress, receipt.StudyItem)
	if current == nil {
		return nil
	}
	eligibility, err := h.studyProductionEligibility(r.Context(), store, owner, language, current.StudyItem)
	if err != nil {
		return err
	}
	if !domain.StudyProductionEligible(*current, eligibility) {
		return nil
	}
	usable, err := h.studyProductionWordHasUsableCard(r.Context(), store, owner, language, *current)
	if err != nil || !usable {
		return err
	}
	return store.RestoreIneligibleStudyDayPlanProductionItem(r.Context(), owner, language, current.StudyItem, h.now())
}

func (h *Handler) studyProductionWordHasUsableCard(ctx context.Context, store StudyStore, owner, language string, current domain.StudyProgress) (bool, error) {
	contexts, err := store.ListStudyReviewContexts(ctx, owner, language, current.ID)
	if err != nil {
		return false, err
	}
	readText, err := store.StudyReadText(ctx, owner, language)
	if err != nil {
		return false, err
	}
	candidates, _, err := h.studyProductionCandidates(ctx, store, owner, language, []domain.StudyProgress{current}, contexts, readText)
	if err != nil {
		return false, err
	}
	for _, candidate := range candidates {
		if candidate.Progress.ID == current.ID {
			return true, nil
		}
	}
	return false, nil
}

func findStudyProgressByIdentity(progress []domain.StudyProgress, identity domain.StudyItem) *domain.StudyProgress {
	for i := range progress {
		if progress[i].ItemKind == identity.ItemKind && progress[i].CanonicalLemma == identity.CanonicalLemma &&
			progress[i].UPOS == identity.UPOS && progress[i].LexicalDiscriminator == identity.LexicalDiscriminator {
			return &progress[i]
		}
	}
	return nil
}

// studyProductionChoiceUndoBack rebuilds the page the Undo form was posted
// from, keeping the card and revealed answer it showed.
func studyProductionChoiceUndoBack(r *http.Request, back string) string {
	query := url.Values{}
	if r.FormValue("answer") == "1" {
		query.Set("answer", "1")
	}
	if studyKeepGoingOf(r.Form) {
		query.Set(studyKeepGoingParam, studyKeepGoingOn)
		addStudyProductionChoiceUndoKeepGoingQuery(r, query)
	}
	return studyBackWith(back, query.Encode())
}

// addStudyProductionChoiceUndoKeepGoingQuery keeps the Keep going card and
// revealed Production sentence the Undo form was posted from.
func addStudyProductionChoiceUndoKeepGoingQuery(r *http.Request, query url.Values) {
	if card := strings.TrimSpace(r.FormValue("card")); card != "" {
		query.Set(studyKeepGoingCardParam, card)
	}
	if r.FormValue(studyProductionRevealParam) != studyProductionRevealOn {
		return
	}
	query.Set(studyProductionRevealParam, studyProductionRevealOn)
	if kind, ok := domain.ParseReviewContextKind(strings.TrimSpace(r.FormValue("context_kind"))); ok {
		query.Set("context_kind", string(kind))
	}
	if id := strings.TrimSpace(r.FormValue("context_id")); id != "" {
		query.Set("context_id", id)
	}
}

// loadStudyProductionChoiceUndo reads the Production choice undo offer a Study
// page was asked to show: the signed token must verify for the learner and
// language, and the store must still offer Undo for its receipt. It runs after
// the page's card is loaded, so the form preserves the card and answer rendered
// beneath the notice. Reading the page, querying Undoable and revealing a card
// are not Study actions and do not close the offer.
func (h *Handler) loadStudyProductionChoiceUndo(r *http.Request, owner string, view *studyPageView) error {
	token := strings.TrimSpace(r.URL.Query().Get(studyProductionChoiceUndoParam))
	if token == "" {
		return nil
	}
	tokenOwner, tokenLanguage, receipt, valid := h.verifyStudyProductionChoiceUndoToken(token)
	if !valid || tokenOwner != owner || canonicalization.NormalizeLanguage(tokenLanguage) != view.Language {
		return nil
	}
	record, undoable, err := h.services.Store.Study.StudyProductionChoiceUndoable(r.Context(), owner, view.Language, receipt)
	if err != nil {
		return err
	}
	if !undoable || record.Language != view.Language {
		return nil
	}
	headword, partOfSpeech := studyDiscardName(view.Language, record.StudyItem)
	undo := &studyProductionChoiceUndoView{
		Token: token, Name: headword + " (" + partOfSpeech + ")",
	}
	query := r.URL.Query()
	// The card rendered beneath the notice is the one Undo returns to, not
	// necessarily the card the incoming URL named.
	switch {
	case view.Card != nil:
		undo.Answer = view.Card.ShowAnswer
		if view.KeepGoing {
			undo.Card = view.Card.ProgressID
		}
	case view.Production != nil:
		undo.Answer = view.Production.ShowAnswer
		if view.KeepGoing {
			undo.Card = view.Production.ProgressID
			undo.Production = true
			undo.ContextKind = view.Production.ContextKind
			undo.ContextID = view.Production.ContextID
		}
	default:
		// No card is rendered beneath it (Today idle or Keep going Done), so
		// keep the page's own marker.
		undo.Answer = query.Get("answer") == "1"
		if view.KeepGoing {
			undo.Card = strings.TrimSpace(query.Get(studyKeepGoingCardParam))
			undo.Production = query.Get(studyProductionRevealParam) == studyProductionRevealOn
			undo.ContextKind = strings.TrimSpace(query.Get("context_kind"))
			undo.ContextID = strings.TrimSpace(query.Get("context_id"))
		}
	}
	view.ProductionChoiceUndo = undo
	return nil
}

// AnswerValue is the hidden answer field's value: "1" when the card beneath
// the notice was revealed.
func (u *studyProductionChoiceUndoView) AnswerValue() string {
	if u.Answer {
		return "1"
	}
	return ""
}
