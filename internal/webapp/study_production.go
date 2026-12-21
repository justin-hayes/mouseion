package webapp

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// A Production card is Today's cloze (ADR 0166, ticket #3506): a Mature
// word's sentence with the word blanked, the sentence's translation below it
// and the part of speech below that. The learner recalls the word, shows the
// answer and grades Again or Got it; a grade writes only the word's Production
// progress, never Study progress or the review log.

// studyProductionCardView is one Production card.
type studyProductionCardView struct {
	cardFace
	// ProgressID is the word's Study progress, which the grade names; Reps is
	// its production rep count as shown, so a double tap grades once.
	ProgressID string
	// MaterialID names the word's Study material the card was rendered from,
	// so a form answers the material context it displayed.
	MaterialID string
	Reps       int64
	// ContextKind and ContextID name the sentence the card showed, so the log
	// records it: the material always, a Review context when one was chosen.
	ContextKind string
	ContextID   string
	// PlanKind marks a Production card served from Today's daily plan, so its
	// grade completes or counts that entry (ADR 0193 §5).
	PlanKind string
	// StudyReps is the word's Study progress rep count, which a Discard
	// compares, distinct from Reps (the production rep count a grade names).
	StudyReps int64
	// DiscardLabel is the Discard control's label, "Discard <word> (<part of
	// speech>) everywhere", and is empty where Discard is not offered: on the
	// card of an item already held. DiscardName and DiscardPartOfSpeech name
	// the item on the Never study control; both are empty where Discard is not
	// offered.
	DiscardLabel, DiscardName, DiscardPartOfSpeech string
	// MarkKnownLabel is the Mark as known control's label, "Mark <word> (<part
	// of speech>) as known everywhere", and is empty where it is not offered:
	// on the card of a held word. MarkKnownName and MarkKnownPartOfSpeech name
	// the item on the Mark as known control.
	MarkKnownLabel, MarkKnownName, MarkKnownPartOfSpeech string
	// ProductionChoice is the answer side's Don't practise producing control
	// (ADR 0192 §4).
	ProductionChoice *productionChoiceActionView
	// PlanID and PlanItemID name the daily plan entry the card was served from.
	// ReportToken is the signed cue of the card's report form, binding the
	// shown sentence and state, so a stale or tampered report writes nothing.
	PlanID, PlanItemID string
	ReportToken        string
}

// moreMenu builds a Production card's More menu view from the card's fields.
// A Production card is always a word item, so its More menu holds production
// choice, Discard and Report.
func (c studyProductionCardView) moreMenu() studyMoreMenuView {
	return studyMoreMenuView{
		CardType:         domain.StudyCardProduction,
		ItemKind:         domain.StudyItemWord,
		ProductionChoice: c.ProductionChoice,
		DiscardLabel:     c.DiscardLabel,
		MarkKnownLabel:   c.MarkKnownLabel,
		ReportLabel:      studyReportActionLabel(c.Headword, c.PartOfSpeech, false),
	}
}

// newStudyProductionCardView builds the card from the word, the sentence the
// rotation chose and its Production progress. A zero Production progress is a
// first attempt, whose Reps is 0.
func newStudyProductionCardView(language string, candidate domain.StudyProductionCandidate, sentence domain.StudyProductionSentence, showAnswer bool) *studyProductionCardView {
	face := newCardFace(language, candidate.Progress, sentence.Sentence, sentence.TargetWord, sentence.SentenceTranslation, sentence.SentenceTranslationTargets, showAnswer)
	face.Gloss = sentence.Gloss
	discardName, discardPartOfSpeech := studyDiscardParts(language, candidate.Progress)
	markKnownName, markKnownPartOfSpeech := studyMarkKnownParts(language, candidate.Progress)
	return &studyProductionCardView{
		cardFace: face, ProgressID: candidate.Progress.ID, MaterialID: candidate.Progress.MaterialID,
		Reps:        candidate.Production.Memory.Reps,
		ContextKind: string(sentence.ContextKind), ContextID: sentence.ReviewContextID,
		StudyReps:    candidate.Progress.Memory.Reps,
		DiscardLabel: studyDiscardLabel(language, candidate.Progress),
		DiscardName:  discardName, DiscardPartOfSpeech: discardPartOfSpeech,
		MarkKnownLabel: studyMarkKnownLabel(language, candidate.Progress),
		MarkKnownName:  markKnownName, MarkKnownPartOfSpeech: markKnownPartOfSpeech,
	}
}

// studyProductionCandidates builds the Production candidates for the given
// words from one read of each Production input: the language's Production
// progress and each word's last production use, the current Study material and
// its position, the used Review contexts the page already read, and the
// candidates' language frequency for the Production band (ADR 0192).
func (h *Handler) studyProductionCandidates(ctx context.Context, store studyProductionCandidateStore, owner, language string, progress []domain.StudyProgress, contexts []domain.ReviewContext, readText []domain.StudyBookReadText) ([]domain.StudyProductionCandidate, []domain.ProductionProgress, error) {
	production, err := store.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	material, err := store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	positions, err := h.studyProductionPositions(ctx, store, owner, language)
	if err != nil {
		return nil, nil, err
	}
	uses, err := h.studyProductionUses(ctx, store, owner, language, production)
	if err != nil {
		return nil, nil, err
	}
	choices, err := h.studyProductionChoices(ctx, store, owner, language)
	if err != nil {
		return nil, nil, err
	}
	retired, err := h.studyProductionRetired(ctx, store, owner, progress)
	if err != nil {
		return nil, nil, err
	}
	table := h.studyFrequencyTable(store, language)
	inputs := newStudyProductionInputs(material, positions, contexts, production, uses, readText, table, choices)
	inputs.retired = retired
	identities, usable := inputs.prospectiveSentences(progress)
	loaded, err := loadProductionSentences(ctx, store, owner, usable)
	if err != nil {
		return nil, nil, err
	}
	inputs.usable = blankableProductionSentencesByProgress(usable, loaded)
	if table != nil && len(identities) > 0 {
		forms, err := h.studyFrequencyForms(ctx, store, owner, language, identities)
		if err != nil {
			return nil, nil, err
		}
		inputs.forms = forms
	}
	candidates := make([]domain.StudyProductionCandidate, 0, len(progress))
	for _, item := range progress {
		if candidate, ok := inputs.candidate(item); ok {
			candidates = append(candidates, candidate)
		}
	}
	return candidates, production, nil
}

// studyProductionReadStore is the language's Production progress a grade's
// memory is read from.
type studyProductionReadStore interface {
	ListStudyProduction(ctx context.Context, owner, language string) ([]domain.ProductionProgress, error)
}

// studyProductionRetiredStore reads the occurrences an Unsuitable-context
// report retired for one word identity, so a retired sentence never cues a
// Production card in either role.
type studyProductionRetiredStore interface {
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
}

// studyProductionRetired reads each progress word's retired occurrences once
// per vocabulary identity, keyed by progress ID.
func (h *Handler) studyProductionRetired(ctx context.Context, store studyProductionRetiredStore, owner string, progress []domain.StudyProgress) (map[string][]domain.StudyOccurrenceRef, error) {
	retired := make(map[string][]domain.StudyOccurrenceRef, len(progress))
	byIdentity := map[domain.StudyItem][]domain.StudyOccurrenceRef{}
	for _, item := range progress {
		refs, ok := byIdentity[item.StudyItem]
		if !ok {
			var err error
			refs, err = store.ListRetiredStudyOccurrencesOfWord(ctx, owner, item.StudyItem)
			if err != nil {
				return nil, err
			}
			byIdentity[item.StudyItem] = refs
		}
		retired[item.ID] = refs
	}
	return retired, nil
}

// studyProductionUsesStore is a Production card's sentence rotation: each
// progress's sentences and when the card last showed each.
type studyProductionUsesStore interface {
	ListStudyProductionSentenceUses(ctx context.Context, owner, language string) (map[string][]domain.StudyProductionSentenceUse, error)
}

// studyProductionCandidateStore is what choosing Production candidates reads:
// the language's Production progress, its current Study material and the
// material's place in its Book, each progress's sentence uses, and the Study
// frequency floor's table and forms reads.
type studyProductionCandidateStore interface {
	studyProductionReadStore
	studyProductionUsesStore
	studyProductionRetiredStore
	studyCurrentMaterialStore
	StudyMaterialPlacementStore
	studyFrequencyStore
	studyProductionChoiceReadStore
	studySentencesStore
}

// studyProductionPositions is where each current Study material's introducing
// occurrence sits in its Book now. The set-based read is always made: a
// material whose sentence the current analysis no longer holds has no position,
// so the domain refuses it (CONTEXT.md, Read text).
func (h *Handler) studyProductionPositions(ctx context.Context, store StudyMaterialPlacementStore, owner, language string) (map[string]domain.StudyMaterialPosition, error) {
	return store.ListStudyMaterialPositions(ctx, owner, language)
}

// studyProductionUses is each Production progress's sentences and their last
// production use, read only when the language has Production progress.
func (h *Handler) studyProductionUses(ctx context.Context, store studyProductionUsesStore, owner, language string, production []domain.ProductionProgress) (map[string][]domain.StudyProductionSentenceUse, error) {
	if len(production) == 0 {
		return map[string][]domain.StudyProductionSentenceUse{}, nil
	}
	return store.ListStudyProductionSentenceUses(ctx, owner, language)
}

// studyProductionInputs is the once-read data every Production candidate is
// built from.
type studyProductionInputs struct {
	material   map[string]domain.StudyMaterial
	positions  map[string]domain.StudyMaterialPosition
	contexts   map[string][]domain.ReviewContext
	production map[string]domain.ProductionProgress
	uses       map[string][]domain.StudyProductionSentenceUse
	readText   []domain.StudyBookReadText
	table      domain.StudyFrequencyTable
	forms      map[domain.StudyItem][]string
	choices    map[domain.StudyItem]domain.StudyProductionChoice
	retired    map[string][]domain.StudyOccurrenceRef
	usable     map[string][]domain.StudyProductionSentence
}

// newStudyProductionInputs indexes the reads by word.
func newStudyProductionInputs(material []domain.StudyMaterial, positions map[string]domain.StudyMaterialPosition, contexts []domain.ReviewContext, production []domain.ProductionProgress, uses map[string][]domain.StudyProductionSentenceUse, readText []domain.StudyBookReadText, table domain.StudyFrequencyTable, choices map[domain.StudyItem]domain.StudyProductionChoice) studyProductionInputs {
	inputs := studyProductionInputs{
		material:   make(map[string]domain.StudyMaterial, len(material)),
		positions:  positions,
		contexts:   make(map[string][]domain.ReviewContext, len(contexts)),
		production: make(map[string]domain.ProductionProgress, len(production)),
		uses:       uses,
		readText:   readText,
		table:      table,
		choices:    choices,
	}
	for _, item := range material {
		inputs.material[item.ID] = item
	}
	for _, item := range production {
		inputs.production[item.ProgressID] = item
	}
	for _, reviewContext := range contexts {
		inputs.contexts[reviewContext.ProgressID] = append(inputs.contexts[reviewContext.ProgressID], reviewContext)
	}
	return inputs
}

// sentences is the word's usable blankable sentences, if it has a current
// Study material and at least one. A sentence the card cannot blank would give
// the answer away.
func (in studyProductionInputs) sentences(item domain.StudyProgress) ([]domain.StudyProductionSentence, bool) {
	material, ok := in.material[item.MaterialID]
	if !ok {
		return nil, false
	}
	sentences := domain.StudyProductionSentences(material, in.positions[item.MaterialID], in.contexts[item.ID], in.readText, in.retired[item.ID])
	return sentences, len(sentences) > 0
}

// prospectiveSentences are each progress word's usable blankable sentences, by
// progress ID, and the distinct identities whose Corpus forms the Production
// band reads in one batch before the candidates are built.
func (in studyProductionInputs) prospectiveSentences(progress []domain.StudyProgress) ([]domain.StudyItem, map[string][]domain.StudyProductionSentence) {
	identities := make([]domain.StudyItem, 0, len(progress))
	usable := make(map[string][]domain.StudyProductionSentence, len(progress))
	seen := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		sentences, ok := in.sentences(item)
		if !ok {
			continue
		}
		usable[item.ID] = sentences
		if seen[item.StudyItem] {
			continue
		}
		seen[item.StudyItem] = true
		identities = append(identities, item.StudyItem)
	}
	return identities, usable
}

// candidate is one word's Production candidate: its eligibility, usable
// sentences and the last production use of each. ok is false when the word has
// no usable sentence or no longer practises production.
func (in studyProductionInputs) candidate(item domain.StudyProgress) (domain.StudyProductionCandidate, bool) {
	sentences, ok := in.usable[item.ID]
	if !ok {
		return domain.StudyProductionCandidate{}, false
	}
	eligibility := domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(item.StudyItem, in.forms[item.StudyItem], in.table),
		Choice:        in.choices[item.StudyItem],
	}
	if !domain.StudyProductionEligible(item, eligibility) {
		return domain.StudyProductionCandidate{}, false
	}
	production := in.production[item.ID]
	return domain.StudyProductionCandidate{
		Progress: item, Production: production, Eligibility: eligibility,
		Sentences: sentences, Uses: in.uses[production.ID],
	}, true
}

// loadProductionSentences reads the persisted sentences of every candidate
// Production sentence in one read per corpus, so blankability is judged on the
// same occurrence anchor the card will mark.
func loadProductionSentences(ctx context.Context, store studySentencesStore, owner string, usable map[string][]domain.StudyProductionSentence) (map[sentenceKey]analyzer.Sentence, error) {
	keys := make([]sentenceKey, 0)
	for _, sentences := range usable {
		for _, sentence := range sentences {
			keys = append(keys, sentenceKey{corpusID: sentence.CorpusID, sentenceOrdinal: sentence.SentenceOrdinal})
		}
	}
	return loadSentencesByCorpus(ctx, store, owner, keys)
}

// blankableProductionSentencesByProgress keeps, per progress, the sentences
// the card can blank with the same anchored occurrence it will reveal, so the
// blank never covers a different word from the answer.
func blankableProductionSentencesByProgress(usable map[string][]domain.StudyProductionSentence, loaded map[sentenceKey]analyzer.Sentence) map[string][]domain.StudyProductionSentence {
	kept := make(map[string][]domain.StudyProductionSentence, len(usable))
	for progressID, sentences := range usable {
		filtered := blankableProductionSentences(sentences, loaded)
		if len(filtered) > 0 {
			kept[progressID] = filtered
		}
	}
	return kept
}

// blankableProductionSentences keeps the sentences whose target the card can
// mark whole under its own occurrence anchor (ADR 0198), so the blank never
// covers a different word from the one the answer reveals.
func blankableProductionSentences(sentences []domain.StudyProductionSentence, loaded map[sentenceKey]analyzer.Sentence) []domain.StudyProductionSentence {
	kept := make([]domain.StudyProductionSentence, 0, len(sentences))
	for _, sentence := range sentences {
		loadedSentence, found := loaded[sentenceKey{corpusID: sentence.CorpusID, sentenceOrdinal: sentence.SentenceOrdinal}]
		face := cardFace{}
		applyCardOccurrence(&face, sentence.Sentence, loadedSentence, found, sentence.TokenOrdinal, sentence.TargetWord, sentence.MatchedTokenOrdinals)
		if face.Marked || len(face.Segments) > 0 {
			kept = append(kept, sentence)
		}
	}
	return kept
}

// presentStudyProductionCard builds a Production card: its face, sentence
// marks, forms and Don't practise producing control.
func (h *Handler) presentStudyProductionCard(r *http.Request, store studySentencesStore, owner string, view *studyPageView, candidate domain.StudyProductionCandidate, sentence domain.StudyProductionSentence, showAnswer bool) error {
	view.Production = newStudyProductionCardView(view.Language, candidate, sentence, showAnswer)
	loaded, found, err := loadCardSentence(r.Context(), store, owner, sentence.CorpusID, sentence.SentenceOrdinal)
	if err != nil {
		return err
	}
	applyCardOccurrence(&view.Production.cardFace, sentence.Sentence, loaded, found, sentence.TokenOrdinal, sentence.TargetWord, sentence.MatchedTokenOrdinals)
	h.loadCardForms(r.Context(), view.Language, candidate.Progress, &view.Production.cardFace)
	headword, partOfSpeech := studyDiscardName(view.Language, candidate.Progress.StudyItem)
	view.Production.ProductionChoice = &productionChoiceActionView{
		ProgressID: candidate.Progress.ID, Choice: string(domain.StudyProductionExclude),
		Source: studyProductionChoiceSourceProduction, Headword: headword, PartOfSpeech: partOfSpeech,
	}
	return nil
}

// studyProductionRevealParam marks a request from a Production card: the page
// shows that card's sentence, not the recognition card the selector would
// choose for the same word, revealed when it is a Show answer.
const (
	studyProductionRevealParam = "production"
	studyProductionRevealOn    = "1"
)

// studyProductionReveals reports whether the request names a Production card.
// Its Show answer and a card return both carry the marker and the card's
// identity.
func studyProductionReveals(r *http.Request) bool {
	return r.URL.Query().Get(studyProductionRevealParam) == studyProductionRevealOn
}

// productionSentenceNamed finds the usable sentence a Production card's Show
// answer names: the material for introducing, the Review context otherwise.
func productionSentenceNamed(sentences []domain.StudyProductionSentence, kind domain.ReviewContextKind, contextID string) (domain.StudyProductionSentence, bool) {
	for _, sentence := range sentences {
		if sentence.ContextKind == kind && sentence.ReviewContextID == contextID {
			return sentence, true
		}
	}
	return domain.StudyProductionSentence{}, false
}

// productionFrontSegments is the front of a Production card: every span the
// answer marks is a separate segment, so each gets its own blank and hidden
// word pair. Authorial line breaks stay structure, as on the recognition card.
func productionFrontSegments(face cardFace) []sourceTextSegment {
	if len(face.Segments) > 0 {
		return sentenceSourceSegments(face.Segments)
	}
	return sourceSentenceSegments(face.Before, face.Target, face.After, face.Marked)
}

// productionTarget is the front sentence's target view: every marked span shows
// a blank of the same width with the word present but hidden beside it, so Show
// answer fills the blank in place.
func productionTarget(showAnswer bool) sourceTargetView {
	return func(text string) templ.Component {
		return studyProductionTarget(text, showAnswer)
	}
}

// gradeStudyProductionCard records the learner's grade for the Production card
// they were shown. It schedules the word's Production progress, creating it on
// the first grade, and appends the production review log naming the sentence
// shown; it never writes Study progress or the review log. A Today form also
// names its daily plan entry, which is completed or counted in the same
// transaction; a stale or duplicate card returns without writing anything.
func (h *Handler) gradeStudyProductionCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	req, invalid := parseStudyProductionGradeRequest(r)
	if invalid != "" {
		http.Error(w, invalid, http.StatusBadRequest)
		return
	}
	if h.services.StudyScheduler == nil {
		fail(w, errors.New("study scheduler is not configured"))
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, req.progressID)
	if current == nil {
		redirect(w, r, back)
		return
	}
	if req.materialID != "" && req.materialID != current.MaterialID {
		redirect(w, r, back)
		return
	}
	target, ok, err := h.studyProductionGradePlanTarget(r.Context(), owner, language, *current, req, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		redirect(w, r, back)
		return
	}
	record, ok, err := h.buildStudyProductionGradeRecord(r.Context(), store, owner, language, now, *current, req, target)
	if err != nil {
		fail(w, err)
		return
	}
	if !ok {
		redirect(w, r, back)
		return
	}
	err = store.RecordStudyProductionGrade(r.Context(), owner, record)
	switch {
	case err == nil:
		h.redirectAfterPlanAnswer(w, r, store, owner, language, domain.StudyDay(now), back, true)
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyProductionGradeRequest is the parsed form of a Production card.
type studyProductionGradeRequest struct {
	grade       domain.StudyGrade
	reps        int64
	progressID  string
	contextKind domain.ReviewContextKind
	contextID   string
	planKind    domain.StudyDayPlanItemKind
	materialID  string
}

func parseStudyProductionGradeRequest(r *http.Request) (studyProductionGradeRequest, string) {
	grade, gradeOK := domain.ParseStudyGrade(r.FormValue("grade"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if !gradeOK || repsErr != nil || reps < 0 || progressID == "" {
		return studyProductionGradeRequest{}, "invalid grade"
	}
	// A page that predates the sentence rotation sends no kind; it showed the
	// Study material.
	contextKind, kindOK := domain.ParseReviewContextKind(strings.TrimSpace(r.FormValue("context_kind")))
	if !kindOK {
		contextKind = domain.ReviewContextIntroducing
	}
	contextID := strings.TrimSpace(r.FormValue("context_id"))
	if (contextKind == domain.ReviewContextReview) != (contextID != "") {
		return studyProductionGradeRequest{}, "invalid context"
	}
	return studyProductionGradeRequest{
		grade: grade, reps: reps, progressID: progressID, contextKind: contextKind, contextID: contextID,
		planKind:   domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind"))),
		materialID: strings.TrimSpace(r.FormValue("material")),
	}, ""
}

type studyProductionGradePlanTarget struct {
	planID, itemID string
	kind           domain.StudyDayPlanItemKind
}

func (h *Handler) studyProductionGradePlanTarget(ctx context.Context, owner, language string, current domain.StudyProgress, req studyProductionGradeRequest, now time.Time) (studyProductionGradePlanTarget, bool, error) {
	if req.planKind == "" {
		return studyProductionGradePlanTarget{}, false, nil
	}
	return h.studyProductionPlanTargetForKind(ctx, owner, language, current, req, now)
}

func (h *Handler) studyProductionPlanTargetForKind(ctx context.Context, owner, language string, current domain.StudyProgress, req studyProductionGradeRequest, now time.Time) (studyProductionGradePlanTarget, bool, error) {
	if req.planKind != domain.StudyDayPlanProductionReview && req.planKind != domain.StudyDayPlanFirstProduction {
		return studyProductionGradePlanTarget{}, false, nil
	}
	plan, err := h.ensureStudyDayPlan(ctx, owner, language, now)
	if err != nil {
		return studyProductionGradePlanTarget{}, false, err
	}
	entry, found := activeStudyDayPlanProduction(plan, current, req.planKind)
	if !found {
		return studyProductionGradePlanTarget{}, false, nil
	}
	return studyProductionGradePlanTarget{planID: plan.ID, itemID: entry.ID, kind: req.planKind}, true, nil
}

func (h *Handler) buildStudyProductionGradeRecord(ctx context.Context, store StudyStore, owner, language string, now time.Time, current domain.StudyProgress, req studyProductionGradeRequest, target studyProductionGradePlanTarget) (domain.StudyProductionGradeRecord, bool, error) {
	eligibility, err := h.studyProductionEligibility(ctx, store, owner, language, current.StudyItem)
	if err != nil {
		return domain.StudyProductionGradeRecord{}, false, err
	}
	if !domain.StudyProductionEligible(current, eligibility) {
		return domain.StudyProductionGradeRecord{}, false, nil
	}
	before, productionOK, err := productionMemoryForGrade(ctx, store, owner, language, req.progressID, req.reps, now)
	if err != nil || !productionOK {
		return domain.StudyProductionGradeRecord{}, false, err
	}
	after, err := h.services.StudyScheduler.Schedule(before, req.grade, now)
	if err != nil {
		return domain.StudyProductionGradeRecord{}, false, err
	}
	return domain.StudyProductionGradeRecord{
		ProgressID: req.progressID, ExpectedReps: req.reps, MaterialID: req.materialID,
		Grade: req.grade, ReviewedAt: now, StudyDay: domain.StudyDay(now),
		After: after, ContextKind: req.contextKind, ReviewContextID: req.contextID,
		PlanID: target.planID, PlanItemID: target.itemID, PlanItemKind: target.kind,
	}, true, nil
}

// activeStudyDayPlanProduction finds the plan's active incomplete Production
// entry of the kind for the word's identity.
func activeStudyDayPlanProduction(plan domain.StudyDayPlan, current domain.StudyProgress, kind domain.StudyDayPlanItemKind) (domain.StudyDayPlanItem, bool) {
	for _, item := range plan.Items {
		if item.Kind != kind || !item.CompletedAt.IsZero() || !item.RemovedAt.IsZero() {
			continue
		}
		if studyItemSameIdentity(item.Item, current.StudyItem) {
			return item, true
		}
	}
	return domain.StudyDayPlanItem{}, false
}

func studyItemSameIdentity(a, b domain.StudyItem) bool {
	return a.ItemKind == b.ItemKind && a.CanonicalLemma == b.CanonicalLemma &&
		a.UPOS == b.UPOS && a.LexicalDiscriminator == b.LexicalDiscriminator
}

// studyProductionEligibilityStore is what the grade path's eligibility read
// takes: the language's frequency table and forms, and its Production choices.
type studyProductionEligibilityStore interface {
	studyFrequencyStore
	studyProductionChoiceReadStore
}

// studyProductionEligibility is the word's Production eligibility from its
// latest Production choice and, when it has none, its language frequency: the
// language's table and the identity's Corpus forms, read in one singleton call.
// A choice decides without reading frequency; a language without frequency
// data reads no forms and has zero mass, outside the Production band (ADR 0192
// §2, §3).
func (h *Handler) studyProductionEligibility(ctx context.Context, store studyProductionEligibilityStore, owner, language string, identity domain.StudyItem) (domain.StudyProductionEligibility, error) {
	choices, err := h.studyProductionChoices(ctx, store, owner, language)
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	choice := choices[identity]
	if choice != "" {
		return domain.StudyProductionEligibility{Choice: choice}, nil
	}
	table := h.studyFrequencyTable(store, language)
	if table == nil {
		return domain.StudyProductionEligibility{}, nil
	}
	forms, err := h.studyFrequencyForms(ctx, store, owner, language, []domain.StudyItem{identity})
	if err != nil {
		return domain.StudyProductionEligibility{}, err
	}
	return domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(identity, forms[identity], table),
	}, nil
}

// productionMemoryForGrade is the production memory the grade schedules from: the
// word's stored one, or a new memory for a first attempt. ok is false when the
// card was shown with another rep count, so a repeated tap grades once.
func productionMemoryForGrade(ctx context.Context, store studyProductionReadStore, owner, language, progressID string, reps int64, now time.Time) (domain.StudyMemory, bool, error) {
	production, err := store.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return domain.StudyMemory{}, false, err
	}
	for _, item := range production {
		if item.ProgressID != progressID {
			continue
		}
		if item.Memory.Reps != reps {
			return domain.StudyMemory{}, false, nil
		}
		return item.Memory, true, nil
	}
	if reps != 0 {
		return domain.StudyMemory{}, false, nil
	}
	return domain.NewProductionMemory(now), true, nil
}
