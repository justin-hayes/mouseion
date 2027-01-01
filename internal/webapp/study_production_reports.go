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
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/studyrules"
)

// The source of a report form: a recognition card or a Production card, so the
// shared report route validates the card the form came from.
const (
	studyReportSourceRecognition = "recognition"
	studyReportSourceProduction  = "production"
)

// studyProductionReportCue is the signed payload of a Production card's report
// form: the card state and sentence the learner was shown. Every field is
// checked against the rendered card and current state before a report writes.
type studyProductionReportCue struct {
	Owner           string `json:"owner"`
	Language        string `json:"language"`
	ProgressID      string `json:"progress"`
	StudyReps       int64  `json:"study_reps"`
	ProductionReps  int64  `json:"production_reps"`
	MaterialID      string `json:"material"`
	ContextKind     string `json:"context_kind"`
	ContextID       string `json:"context_id,omitempty"`
	BookID          string `json:"book"`
	CorpusID        string `json:"corpus"`
	SentenceOrdinal int64  `json:"sentence_ordinal"`
	TokenOrdinal    int64  `json:"token_ordinal"`
	StudyDayShown   string `json:"study_day,omitempty"`
	PlanKind        string `json:"plan_kind"`
}

// studyProductionReportCueKey returns the process-local key that signs report
// cue tokens, generated once with crypto/rand. A restart losing it only drops
// open cards' report forms.
func (h *Handler) studyProductionReportCueKey() ([]byte, error) {
	h.productionReportCueOnce.Do(func() {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			h.productionReportCueErr = err
			return
		}
		h.productionReportCueKey = key
	})
	if h.productionReportCueErr != nil {
		return nil, h.productionReportCueErr
	}
	return h.productionReportCueKey, nil
}

// signStudyProductionReportCue builds the signed cue token for the Production
// card a handler is rendering: its owner, language, word and plan state, and
// the sentence occurrence it showed.
func (h *Handler) signStudyProductionReportCue(owner string, view studyPageView, sentence domain.StudyProductionSentence) (string, error) {
	key, err := h.studyProductionReportCueKey()
	if err != nil {
		return "", err
	}
	payload := studyProductionReportCue{
		Owner: owner, Language: canonicalization.NormalizeLanguage(view.Language),
		ProgressID: view.Production.ProgressID, StudyReps: view.Production.StudyReps,
		ProductionReps: view.Production.Reps, MaterialID: view.Production.MaterialID,
		ContextKind: view.Production.ContextKind, ContextID: view.Production.ContextID,
		BookID: sentence.BookID, CorpusID: sentence.CorpusID,
		SentenceOrdinal: sentence.SentenceOrdinal, TokenOrdinal: sentence.TokenOrdinal,
		StudyDayShown: view.StudyDay, PlanKind: view.Production.PlanKind,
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

// verifyStudyProductionReportCueToken checks a signed report cue token in
// constant time and returns the cue it carries.
func (h *Handler) verifyStudyProductionReportCueToken(token string) (studyProductionReportCue, bool) {
	payloadPart, signaturePart, found := strings.Cut(token, ".")
	if !found || payloadPart == "" || signaturePart == "" || strings.Contains(signaturePart, ".") {
		return studyProductionReportCue{}, false
	}
	key, err := h.studyProductionReportCueKey()
	if err != nil {
		return studyProductionReportCue{}, false
	}
	if !validStudyProductionUndoSignature(key, payloadPart, signaturePart) {
		return studyProductionReportCue{}, false
	}
	data, err := base64.RawURLEncoding.DecodeString(payloadPart)
	if err != nil {
		return studyProductionReportCue{}, false
	}
	var cue studyProductionReportCue
	if err := json.Unmarshal(data, &cue); err != nil {
		return studyProductionReportCue{}, false
	}
	if !cue.valid() {
		return studyProductionReportCue{}, false
	}
	return cue, true
}

// valid reports whether the cue names every required part of a Production card.
// A missing Study day is valid: same-day rules apply (spec #4483, Study day
// shown).
func (cue studyProductionReportCue) valid() bool {
	if cue.Owner == "" || cue.Language == "" || cue.ProgressID == "" || cue.StudyReps <= 0 ||
		cue.ProductionReps < 0 || cue.MaterialID == "" || cue.BookID == "" || cue.CorpusID == "" {
		return false
	}
	kind, ok := domain.ParseReviewContextKind(cue.ContextKind)
	if !ok || (kind == domain.ReviewContextReview) != (cue.ContextID != "") {
		return false
	}
	return cue.PlanKind == string(domain.StudyDayPlanProductionReview) || cue.PlanKind == string(domain.StudyDayPlanFirstProduction)
}

// studyProductionReportRequest is one parsed, cue-checked Production report
// form: the fields the learner submitted and the signed cue they matched.
type studyProductionReportRequest struct {
	kind           domain.StudyReportKind
	note           string
	progressID     string
	reps           int64
	productionReps int64
	materialID     string
	contextKind    domain.ReviewContextKind
	contextID      string
	studyDayShown  string
	planKind       domain.StudyDayPlanItemKind
	cue            studyProductionReportCue
	cueSource      domain.StudyOccurrenceRef
}

// parseStudyProductionReportRequest parses a Production report form and checks
// every field against its signed cue token. ok is false for a malformed form or
// a token that does not match the fields, which the route renders as its
// invalid report page.
func (h *Handler) parseStudyProductionReportRequest(r *http.Request, owner, language string) (studyProductionReportRequest, bool) {
	kind, kindOK := domain.ParseStudyReportKind(r.FormValue("kind"))
	note, noteOK := domain.CleanStudyReportNote(r.FormValue("note"))
	progressID := strings.TrimSpace(r.FormValue("progress"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	productionReps, productionRepsErr := strconv.ParseInt(r.FormValue("production_reps"), 10, 64)
	materialID := strings.TrimSpace(r.FormValue("material"))
	rawContextKind := strings.TrimSpace(r.FormValue("context_kind"))
	contextKind, contextKindOK := domain.ParseReviewContextKind(rawContextKind)
	if rawContextKind == "" {
		contextKind, contextKindOK = domain.ReviewContextIntroducing, true
	}
	contextID := strings.TrimSpace(r.FormValue("context_id"))
	planKind := domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind")))
	studyDay := studyDayShown(r)
	token := strings.TrimSpace(r.FormValue("cue_token"))
	if !kindOK || !noteOK || progressID == "" || repsErr != nil || reps <= 0 ||
		productionRepsErr != nil || productionReps < 0 || materialID == "" || !contextKindOK ||
		(contextKind == domain.ReviewContextReview) != (contextID != "") ||
		(planKind != domain.StudyDayPlanProductionReview && planKind != domain.StudyDayPlanFirstProduction) ||
		token == "" {
		return studyProductionReportRequest{}, false
	}
	cue, valid := h.verifyStudyProductionReportCueToken(token)
	if !valid || cue.Owner != owner || cue.Language != canonicalization.NormalizeLanguage(language) ||
		cue.ProgressID != progressID || cue.StudyReps != reps || cue.ProductionReps != productionReps ||
		cue.MaterialID != materialID || cue.ContextKind != string(contextKind) || cue.ContextID != contextID ||
		cue.StudyDayShown != studyDay || cue.PlanKind != string(planKind) {
		return studyProductionReportRequest{}, false
	}
	return studyProductionReportRequest{
		kind: kind, note: note, progressID: progressID, reps: reps, productionReps: productionReps,
		materialID: materialID, contextKind: contextKind, contextID: contextID,
		studyDayShown: studyDay, planKind: planKind,
		cue: cue, cueSource: domain.StudyOccurrenceRef{
			BookID: cue.BookID, CorpusID: cue.CorpusID, SentenceOrdinal: cue.SentenceOrdinal, TokenOrdinal: cue.TokenOrdinal,
		},
	}, true
}

// reportStudyProductionCard records the learner's report of the Production
// card they were shown: Wrong word (holds the word) or Unsuitable context
// (retires the shown Review context, or re-introduces the word when it showed
// the Study material). The signed cue token must match the posted fields and
// the card still being the one served. A repeat of the same report is
// recognised first and returns it before the card is admitted; an unknown card
// is a 404, a conflict included; a stale form or another open report on the
// same material returns to Today without writing.
func (h *Handler) reportStudyProductionCard(w http.ResponseWriter, r *http.Request, language, back string) {
	owner := user(r).ID
	req, ok := h.parseStudyProductionReportRequest(r, owner, language)
	if !ok {
		renderStatus(w, r, http.StatusBadRequest, StudyReportInvalidPage(user(r), h.csrf(w, r), language))
		return
	}
	store, now := h.services.Store.Study, h.now()
	// A repeat is looked for before progress (the report may have removed the
	// word's progress), so a standing repeat is recognised even when the card
	// is unknown. A conflict is only answered for a known card.
	existing, conflict, err := h.productionReportOpenReport(r.Context(), store, owner, language, req)
	if err != nil {
		fail(w, err)
		return
	}
	if existing != nil {
		h.redirectAfterReport(w, r, back, *existing, owner, language, now)
		return
	}
	decision, err := studyrules.AdmitCard(r.Context(), store, h.ensureStudyDayPlan, studyrules.CardInput{
		OwnerID: owner, Language: language, Now: now,
		Action: studyrules.CardActionReport, CardType: domain.StudyCardProduction,
		ProgressID: req.progressID, StudyReps: req.reps, ProductionReps: req.productionReps,
		MaterialID:  req.materialID,
		ContextKind: req.contextKind, ContextID: req.contextID,
		PlanKind: req.planKind, StudyDayShown: req.studyDayShown,
	})
	if err != nil {
		fail(w, err)
		return
	}
	if decision.Outcome == studyrules.CardUnknown {
		http.NotFound(w, r)
		return
	}
	if conflict {
		redirect(w, r, back)
		return
	}
	if decision.Outcome != studyrules.CardAdmitted {
		redirect(w, r, back)
		return
	}
	cueValid, err := h.productionReportCueContextValid(r.Context(), store, owner, language, decision.Progress, req)
	if err != nil {
		fail(w, err)
		return
	}
	if !cueValid {
		redirect(w, r, back)
		return
	}
	record := domain.StudyReportRecord{
		ProgressID: req.progressID, MaterialID: req.materialID, ExpectedReps: req.reps, Kind: req.kind, Note: req.note,
		CreatedAt: now, ContextKind: req.contextKind, ReviewContextID: req.contextID,
		ExpectedProductionReps: &req.productionReps, StudyDayShown: req.studyDayShown,
	}
	if entry := decision.Entry; entry != nil {
		record.PlanID = decision.Plan.ID
		record.PlanItemID = entry.ID
		record.PlanKind = entry.Kind
	}
	report, err := store.CreateStudyReport(r.Context(), owner, record)
	switch {
	case err == nil:
		h.redirectAfterReport(w, r, back, report, owner, language, now)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// productionReportOpenStore is what the Production report's repeat/conflict
// lookup reads: the open report on a material and the word identity a
// Wrong-word report is matched by.
type productionReportOpenStore interface {
	GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
}

// productionReportWrongWordStore is the narrower seam the Wrong-word repeat
// lookup takes.
type productionReportWrongWordStore interface {
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
}

// productionReportOpenReport finds the open report a Production report would
// repeat or conflict with: a Wrong-word report of the material's word
// identity, or an Unsuitable-context report on the material. An exact repeat
// returns the report; an open report with another sentence cue is a conflict.
func (h *Handler) productionReportOpenReport(ctx context.Context, store productionReportOpenStore, owner, language string, req studyProductionReportRequest) (*domain.StudyReport, bool, error) {
	if req.kind == domain.StudyReportWrongWord {
		return productionReportWrongWordOpenReport(ctx, store, owner, language, req)
	}
	report, err := store.GetOpenStudyReportOfMaterial(ctx, owner, req.materialID, req.kind)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	repeated, conflict := studyReportRepeatOrConflict(report, req.materialID, req.cueSource)
	return repeated, conflict, nil
}

// productionReportWrongWordOpenReport finds the open Wrong-word report of the
// material's word, resolving the word identity from the material so a report
// repeated after the word's progress is gone still returns its report.
func productionReportWrongWordOpenReport(ctx context.Context, store productionReportWrongWordStore, owner, language string, req studyProductionReportRequest) (*domain.StudyReport, bool, error) {
	material, err := store.GetStudyMaterial(ctx, owner, req.materialID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	reports, err := store.ListOpenStudyReports(ctx, owner, language, req.kind)
	if err != nil {
		return nil, false, err
	}
	for i := range reports {
		if reports[i].StudyItem != material.StudyItem {
			continue
		}
		report, conflict := studyReportRepeatOrConflict(reports[i], req.materialID, req.cueSource)
		return report, conflict, nil
	}
	return nil, false, nil
}

// studyReportRepeatOrConflict resolves an open report a card's report would
// repeat: an exact repeat returns that report, while another cue is a conflict
// that changes nothing.
func studyReportRepeatOrConflict(report domain.StudyReport, materialID string, cue domain.StudyOccurrenceRef) (*domain.StudyReport, bool) {
	if domain.StudyReportMatchesCue(report, materialID, cue) {
		return &report, false
	}
	return nil, true
}

// productionReportCueContextStore is what the Production report's sentence-cue
// check reads: a word's Review contexts, and its material and retired
// occurrences.
type productionReportCueContextStore interface {
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
}

// productionReportReviewContextStore is the Review-context seam the cue check
// takes for a Review context.
type productionReportReviewContextStore interface {
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
}

// productionReportMaterialCueStore is the material seam the cue check takes for
// a Study material sentence.
type productionReportMaterialCueStore interface {
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
}

// productionReportCueContextValid reports whether the sentence the cue names
// is the word's and may be reported: a used, agreeing, unretired Review context
// of the word, or its current material whose sentence is not retired.
func (h *Handler) productionReportCueContextValid(ctx context.Context, store productionReportCueContextStore, owner, language string, current domain.StudyProgress, req studyProductionReportRequest) (bool, error) {
	if req.contextKind == domain.ReviewContextReview {
		return h.productionReviewContextCueValid(ctx, store, owner, language, current, req)
	}
	return h.productionMaterialCueValid(ctx, store, owner, current, req)
}

func (h *Handler) productionReviewContextCueValid(ctx context.Context, store productionReportReviewContextStore, owner, language string, current domain.StudyProgress, req studyProductionReportRequest) (bool, error) {
	contexts, err := store.ListStudyReviewContexts(ctx, owner, language, current.ID)
	if err != nil {
		return false, err
	}
	for _, reviewContext := range contexts {
		if reviewContext.ID != req.contextID {
			continue
		}
		return reviewContext.Used && reviewContext.Agreement == domain.LearnedMeaningAgrees &&
			!reviewContext.Retired && reviewContext.Source().SameCueOccurrence(req.cueSource), nil
	}
	return false, nil
}

func (h *Handler) productionMaterialCueValid(ctx context.Context, store productionReportMaterialCueStore, owner string, current domain.StudyProgress, req studyProductionReportRequest) (bool, error) {
	material, err := store.GetStudyMaterial(ctx, owner, req.materialID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if material.StudyItem != current.StudyItem || !material.Source().SameCueOccurrence(req.cueSource) {
		return false, nil
	}
	retired, err := store.ListRetiredStudyOccurrencesOfWord(ctx, owner, current.StudyItem)
	if err != nil {
		return false, err
	}
	return !domain.RetiredStudyOccurrence(retired, material.Source()), nil
}
