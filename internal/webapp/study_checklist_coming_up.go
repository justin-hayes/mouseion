package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyChecklistComingUpPicker is the Coming-up source's span picker: the
// language's source Book and the spans it offers, each with one word count of
// every qualifying Primer word in that span, ready or not, and the default
// preselected (ADR 0191 §2, §9).
type studyChecklistComingUpPicker struct {
	HasBook bool
	Spans   []studyChecklistSpanView
}

// studyChecklistSpanView is one span on the Coming-up picker: its word-token
// span, its approximate page count, how many qualifying Primer words it holds
// and whether it is the preselected default.
type studyChecklistSpanView struct {
	Span, Pages, Words int
	Selected           bool
}

// studyChecklistComingUpPageView is the Coming-up source's own page: the same
// picker the Checklist landing shows.
type studyChecklistComingUpPageView struct {
	Language, LanguageLabel string
	BookTitle               string
	Picker                  studyChecklistComingUpPicker
	// NoWords reports that the last start chose a span with no qualifying word.
	NoWords bool
}

// studyChecklistComingUpSessionView is one Coming-up session: during the
// Checklist-pages phase Checklist is set and the shared Checklist page renders;
// otherwise Page carries the card step's focus-layout facts.
type studyChecklistComingUpSessionView struct {
	Checklist *studyChecklistPageView
	Page      studyPageView
	Skipped   int
}

// studyChecklistComingUp serves /{language}/study/checklist/coming-up: the
// Coming-up source's span picker, computed afresh from the Reading position. A
// language that does not offer Coming up goes to the Checklist landing when
// Most common is offered, otherwise to its Study page.
func (h *Handler) studyChecklistComingUp(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.ComingUp {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return
	}
	if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
		fail(w, err)
		return
	}
	bookTitle, _, picker, err := h.loadStudyChecklistComingUp(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	view := studyChecklistComingUpPageView{
		Language: language, LanguageLabel: label, BookTitle: bookTitle, Picker: picker,
		NoWords: r.URL.Query().Get("notice") == studyChecklistNoWordsNotice,
	}
	render(w, r, StudyChecklistComingUp(user(r), h.csrf(w, r), view))
}

// studyChecklistSourceRefusalPath is where a request for a source the
// language no longer offers goes: the Checklist landing when another source is
// offered, otherwise Study (ADR 0191 §1-§2).
func studyChecklistSourceRefusalPath(language string, sources domain.StudyChecklistSources) string {
	if sources.MostCommon || sources.ComingUp {
		return studyLanguagePath(pageKindStudyChecklist, language)
	}
	return studyLanguagePath(pageKindStudy, language)
}

// loadStudyChecklistComingUp reads the Coming-up source's source Book and
// picker. Each span's count uses the one shared qualification rule: every
// ranked Primer word in the span, ready or not, except one already tried
// without a passing sentence against the current source.
func (h *Handler) loadStudyChecklistComingUp(ctx context.Context, store studyChecklistComingUpStore, owner, language string) (string, int, studyChecklistComingUpPicker, error) {
	picker := studyChecklistComingUpPicker{}
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return "", 0, picker, err
	}
	day := newPrimerDay(owner, language)
	bookTitle := ""
	defaultWords := 0
	for _, span := range domain.StudyPrimerSpans {
		signals, words, _, err := h.primerSpanSelection(ctx, store, day, progress, span)
		if err != nil {
			return "", 0, picker, err
		}
		if signals.Source.BookID == "" {
			return "", 0, studyChecklistComingUpPicker{}, nil
		}
		if !picker.HasBook {
			picker.HasBook = true
			bookTitle = h.studyBookTitle(ctx, owner, signals.Source.BookID)
		}
		spanView := studyChecklistSpanView{
			Span: span, Pages: domain.StudyPrimerSpanPages(span), Words: len(words),
			Selected: span == domain.PrimerSpanDefault,
		}
		picker.Spans = append(picker.Spans, spanView)
		if span == domain.PrimerSpanDefault {
			defaultWords = len(words)
		}
	}
	if !picker.HasBook {
		return "", 0, picker, nil
	}
	return bookTitle, defaultWords, picker, nil
}

// studyChecklistComingUpPath is the Coming-up source's own address in a
// language.
func studyChecklistComingUpPath(language string) string {
	return studyLanguagePath(pageKindStudyChecklistComingUp, language)
}

// studyChecklistNoWordsNotice is the Coming-up notice shown when a start chose
// a span holding no qualifying word.
const studyChecklistNoWordsNotice = "no-words"

// studyChecklistComingUpSessionPath is one Coming-up session's address: the
// canonical Checklist session view, carrying the ID starting it returned.
func studyChecklistComingUpSessionPath(language, sessionID string) string {
	return studyBackWith(studyLanguagePath(pageKindStudyChecklistComingUpSession, language),
		url.Values{studyPrimerSessionParam: {sessionID}}.Encode())
}

// startStudyChecklistComingUp records the session the learner started from the
// Coming-up picker: one taken ledger row with the chosen span, and its cards,
// every qualifying word in rank order whether or not its material is ready. A
// ready word records its material and an unready word records none. A longer
// span queues preparation for its unready words once. A selected span holding
// no qualifying word records nothing and returns to the Coming-up picker with
// a notice (ADR 0191 §2, §6, §7).
func (h *Handler) startStudyChecklistComingUp(store studyChecklistComingUpStartStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	span, spanOK := domain.ParseStudyPrimerSpan(r.FormValue("span"))
	if !spanOK {
		http.Error(w, "invalid span", http.StatusBadRequest)
		return
	}
	owner, now := user(r).ID, h.now()
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.ComingUp {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return
	}
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	_, words, material, err := h.primerSpanSelection(r.Context(), store, newPrimerDay(owner, language), progress, span)
	if err != nil {
		fail(w, err)
		return
	}
	if len(words) == 0 {
		redirect(w, r, studyChecklistComingUpPath(language)+"?"+url.Values{"notice": {studyChecklistNoWordsNotice}}.Encode())
		return
	}
	batch, err := store.StartStudyPrimerSession(r.Context(), owner, language, span, now, domain.StudyPrimerSessionItems(words, material))
	if err != nil {
		fail(w, err)
		return
	}
	if span > domain.PrimerSpanDefault {
		if err := h.services.Study.EnqueuePrimerPreparation(r.Context(), owner, language, span); err != nil {
			fail(w, err)
			return
		}
	}
	redirect(w, r, studyChecklistComingUpSessionPath(language, batch.ID))
}

// studyChecklistComingUpEligible reads the session's currently eligible Primer
// words for its span, using the one Primer qualification rule, and the
// language's current material. A language with no current source Book has no
// eligible words; the card step still reads current material so a waiting card
// is served once preparation makes its material ready (ADR 0191 §6).
func (h *Handler) studyChecklistComingUpEligible(ctx context.Context, store studyChecklistComingUpStore, owner, language string, span int) (map[domain.StudyItem]bool, domain.StudyPrimerSignals, []domain.StudyMaterial, error) {
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, domain.StudyPrimerSignals{}, nil, err
	}
	signals, words, material, err := h.primerSpanSelection(ctx, store, newPrimerDay(owner, language), progress, span)
	if err != nil {
		return nil, domain.StudyPrimerSignals{}, nil, err
	}
	if material == nil {
		material, err = store.ListCurrentStudyMaterial(ctx, owner, language)
		if err != nil {
			return nil, domain.StudyPrimerSignals{}, nil, err
		}
	}
	eligible := make(map[domain.StudyItem]bool, len(words))
	for _, word := range words {
		eligible[word.StudyItem] = true
	}
	return eligible, signals, material, nil
}

// studyChecklistComingUpSession serves /{language}/study/checklist/coming-up/session:
// one named Coming-up session, derived server-side into its Checklist-pages
// phase or its card step. While any eligible unchecked card remains it serves
// the next Checklist page of up to 40 cards; once none remains it serves the
// checked cohort as Primer cards with "N of M" progress. A missing, foreign or
// non-session ID goes to the Coming-up picker with no write.
func (h *Handler) studyChecklistComingUpSession(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	if !h.requireStudyChecklistComingUp(w, r, owner, language) {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get(studyPrimerSessionParam))
	batch, ok := h.loadStudyChecklistComingUpPageSession(w, r, owner, language, sessionID)
	if !ok {
		return
	}
	if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
		fail(w, err)
		return
	}
	rawCards, err := h.services.Store.Study.StudyPrimerSessionCards(r.Context(), owner, language, batch.ID)
	if err != nil {
		fail(w, err)
		return
	}
	eligible, signals, material, err := h.studyChecklistComingUpEligible(r.Context(), h.services.Store.Study, owner, language, batch.Span)
	if err != nil {
		fail(w, err)
		return
	}
	if !domain.StudyPrimerCardStepReady(rawCards, eligible) {
		h.renderStudyChecklistComingUpChecklistPage(w, r, language, label, batch, rawCards, eligible)
		return
	}
	h.serveStudyChecklistComingUpCardStep(w, r, owner, language, label, batch, rawCards, material, signals)
}

// requireStudyChecklistComingUp checks the language offers Coming up, sending
// an unoffered request to the Checklist landing or Study with no write.
func (h *Handler) requireStudyChecklistComingUp(w http.ResponseWriter, r *http.Request, owner, language string) bool {
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return false
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.ComingUp {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return false
	}
	return true
}

// loadStudyChecklistComingUpPageSession reads the named session for its view; a
// missing, foreign or non-session ID goes to the Coming-up picker with no write.
func (h *Handler) loadStudyChecklistComingUpPageSession(w http.ResponseWriter, r *http.Request, owner, language, sessionID string) (domain.StudyPrimerBatch, bool) {
	batch, err := h.services.Store.Study.StudyPrimerSession(r.Context(), owner, language, sessionID)
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, studyChecklistComingUpPath(language))
		return domain.StudyPrimerBatch{}, false
	}
	if err != nil {
		fail(w, err)
		return domain.StudyPrimerBatch{}, false
	}
	return batch, true
}

// renderStudyChecklistComingUpChecklistPage renders the session's next
// Checklist page.
func (h *Handler) renderStudyChecklistComingUpChecklistPage(w http.ResponseWriter, r *http.Request, language, label string, batch domain.StudyPrimerBatch, rawCards []domain.StudyPrimerCard, eligible map[domain.StudyItem]bool) {
	page := domain.NextStudyPrimerChecklistPage(rawCards, eligible)
	total := 0
	for _, card := range rawCards {
		if card.CheckedAt.IsZero() && eligible[card.StudyItem] {
			total++
		}
	}
	checklist := h.studyChecklistComingUpPageView(r, language, label, batch, page, total)
	render(w, r, StudyChecklistComingUpSession(user(r), h.csrf(w, r), studyChecklistComingUpSessionView{Checklist: &checklist}))
}

// serveStudyChecklistComingUpCardStep renders a session's card step over its
// checked Not-yet cohort: ready cards before waiting ones, with the count of
// waiting cards still being prepared, and "N of M" progress over the cohort
// after dropped waiting words leave it (ADR 0191 §6).
func (h *Handler) serveStudyChecklistComingUpCardStep(w http.ResponseWriter, r *http.Request, owner, language, label string, batch domain.StudyPrimerBatch, rawCards []domain.StudyPrimerCard, material []domain.StudyMaterial, signals domain.StudyPrimerSignals) {
	stepCards, err := h.studyChecklistComingUpStepCards(r.Context(), h.services.Store.Study, owner, language, rawCards)
	if err != nil {
		fail(w, err)
		return
	}
	queue := domain.StudyPrimerCardStepQueue(stepCards, material, signals.Source)
	view := studyChecklistComingUpSessionView{
		Skipped: screeningSkipped(r),
		Page: studyPageView{
			Language: language, LanguageLabel: label,
			PrimerSessionID: batch.ID, PrimerSessionSpan: batch.Span, PrimerSessionTotal: len(rawCards),
			PrimerSessionPreparing: len(queue.Waiting),
		},
	}
	if err := h.loadPrimerReportedCard(r, owner, language, rawCards, &view.Page); err != nil {
		fail(w, err)
		return
	}
	if view.Page.PrimerReported != nil {
		view.Page.PrimerSessionPreparing = 0
	}
	if err := h.loadDiscardedOffer(r, owner, &view.Page); err != nil {
		fail(w, err)
		return
	}
	if view.Page.PrimerReported == nil {
		if err := h.loadStudyChecklistComingUpNextCard(r, h.services.Store.Study, owner, language, &view.Page, queue); err != nil {
			fail(w, err)
			return
		}
	}
	if studyChecklistComingUpFinished(len(rawCards), view.Page) {
		redirect(w, r, studyCompletionURL(studyCompletionChecklist, language))
		return
	}
	view.Page.SourceNotices = h.pageSourceNotices(r.Context(), h.services.Store.Study, owner, view.Page)
	render(w, r, StudyChecklistComingUpSession(user(r), h.csrf(w, r), view))
}

// studyChecklistComingUpFinished reports whether a Coming-up session has
// finished: it is a real session with cards (not a zero-card empty entry), no
// card is left to serve or still being prepared, and no actionable Discard or
// Primer report Undo is on screen (ADR 0195 §1). The card step is only entered
// once no eligible unchecked card remains.
func studyChecklistComingUpFinished(cardCount int, view studyPageView) bool {
	return cardCount > 0 && view.Discarded == nil && view.PrimerReported == nil && view.PrimerCard == nil && view.PrimerSessionPreparing == 0
}

// studyRetiredMaterialStore is the narrow read that names the materials an
// Unsuitable-context report retired, so a Primer card step leaves a reported
// card out of its cohort and Undo returns it.
type studyRetiredMaterialStore interface {
	ListRetiredStudyMaterialIDs(ctx context.Context, owner string, materialIDs []string) (map[string]bool, error)
}

// primerCardStepCohortStore is what the Coming-up card step's cohort reads:
// the words an open Wrong-word report holds or the learner discarded, and the
// stored materials a report retired.
type primerCardStepCohortStore interface {
	studyHoldsStore
	studyRetiredMaterialStore
}

// studyChecklistComingUpStepCards reads the session's card-step cohort: its
// checked cards that are not unoffered (held or discarded) and whose stored
// material has not been retired by an Unsuitable-context report (domain
// StudyPrimerCardStepCards). Serving the card step and guarding a card action
// share this one loader.
func (h *Handler) studyChecklistComingUpStepCards(ctx context.Context, store primerCardStepCohortStore, owner, language string, rawCards []domain.StudyPrimerCard) ([]domain.StudyPrimerCard, error) {
	reports, err := store.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := store.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	retiredMaterials, err := h.retiredPrimerCardMaterials(ctx, store, owner, rawCards)
	if err != nil {
		return nil, err
	}
	return domain.StudyPrimerCardStepCards(rawCards, domain.StudyUnofferedIdentities(reports, discards), retiredMaterials), nil
}

// retiredPrimerCardMaterials reads which of the session cards' stored materials
// a non-undone Unsuitable-context report retired.
func (h *Handler) retiredPrimerCardMaterials(ctx context.Context, store studyRetiredMaterialStore, owner string, cards []domain.StudyPrimerCard) (map[string]bool, error) {
	seen := map[string]bool{}
	ids := make([]string, 0, len(cards))
	for _, card := range cards {
		if card.MaterialID == "" || seen[card.MaterialID] {
			continue
		}
		seen[card.MaterialID] = true
		ids = append(ids, card.MaterialID)
	}
	if len(ids) == 0 {
		return map[string]bool{}, nil
	}
	return store.ListRetiredStudyMaterialIDs(ctx, owner, ids)
}

// loadPrimerReportedCard reads the Primer Unsuitable-context report a session
// page was asked to show once more: the learner's open, undoable material-only
// report in this language whose material belongs to a card of the session. It
// never reads a sentence, translation or source Book.
func (h *Handler) loadPrimerReportedCard(r *http.Request, owner, language string, cards []domain.StudyPrimerCard, view *studyPageView) error {
	id := strings.TrimSpace(r.URL.Query().Get(studyReportedParam))
	if id == "" {
		return nil
	}
	store := h.services.Store.Study
	report, err := store.GetStudyReport(r.Context(), owner, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if report.Kind != domain.StudyReportUnsuitableContext || !report.Open() || report.Language != language || report.ProgressID != "" {
		return nil
	}
	undoable, err := store.StudyReportUndoable(r.Context(), owner, id)
	if err != nil {
		return err
	}
	if !undoable {
		return nil
	}
	for _, card := range cards {
		if card.MaterialID != "" && card.MaterialID == report.MaterialID {
			view.PrimerReported = &studyPrimerReportedView{ReportID: report.ID, CardID: card.ID}
			return nil
		}
	}
	return nil
}

// primerCardStepStore is what serving a card step's next card reads: taking a
// waiting card's material and the card's Gloss (ADR 0191 §6).
type primerCardStepStore interface {
	primerCardViewStore
	TakeStudyPrimerCardMaterial(ctx context.Context, owner, language, cardID string, now time.Time) (domain.StudyPrimerCard, error)
}

// loadStudyChecklistComingUpNextCard fills the card step's card and progress
// when the queue has a ready card to serve. A ready card with no material yet
// takes its word's current ready material first, recorded on its row in the
// same request (ADR 0191 §6).
func (h *Handler) loadStudyChecklistComingUpNextCard(r *http.Request, store primerCardStepStore, owner, language string, view *studyPageView, queue domain.StudyPrimerCardQueue) error {
	card, ok := domain.NextStudyPrimerCard(queue.Ready)
	if !ok {
		return nil
	}
	if card.MaterialID == "" {
		taken, err := store.TakeStudyPrimerCardMaterial(r.Context(), owner, language, card.ID, h.now())
		if err != nil {
			return err
		}
		card = taken
		if card.MaterialID == "" {
			// The material stopped being ready between read and take; the card
			// remains waiting.
			view.PrimerSessionPreparing++
			return nil
		}
	}
	if err := h.loadStudyPrimerCard(r, store, owner, view, card); err != nil {
		return err
	}
	total, answered, current := domain.StudyPrimerBatchProgress(queue.Cohort, card.ID)
	view.PrimerBatch = &studyProgressView{Total: total, Answered: answered, Current: current}
	return nil
}

// studyChecklistComingUpPageView builds the shared Checklist page for a
// Coming-up session's next page. Card IDs are the form keys.
func (h *Handler) studyChecklistComingUpPageView(r *http.Request, language, label string, batch domain.StudyPrimerBatch, page []domain.StudyPrimerCard, total int) studyChecklistPageView {
	view := studyChecklistPageView{
		Language: language, LanguageLabel: label,
		Title:       "Checklist",
		Description: "Words coming up in the reading ahead, to meet before you read them.",
		Heading:     "Coming up",
		Note:        "Words you leave Already known become Pre-screened words: they enter study when you first meet them in your reading.",
		Action:      "/study/checklist/coming-up/confirm",
		Session:     batch.ID,
		Total:       total,
		Skipped:     screeningSkipped(r),
		EmptyTitle:  "No words left to check",
		EmptyBody:   "You have checked every word in this session. Starting again works out a fresh session from where you are reading now.",
	}
	for _, card := range page {
		word := h.studyScreeningWordView(r.Context(), language, card.StudyItem)
		view.Words = append(view.Words, studyChecklistWordView{
			Key: card.ID, Headword: word.Headword, PartOfSpeech: word.PartOfSpeech,
			DiscardHeadword: word.DiscardHeadword, DiscardPartOfSpeech: word.DiscardPartOfSpeech,
		})
	}
	return view
}

// confirmStudyChecklistComingUp records a confirmed Coming-up Checklist page in
// one transaction, then sends the learner to the canonical session with the
// next Checklist page, the card step or the end, carrying skipped=N when a
// stale word was left untouched. A malformed page is 400; a foreign or missing
// session goes to the Coming-up picker; a stale page writes nothing.
func (h *Handler) confirmStudyChecklistComingUp(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, user(r).ID, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.ComingUp {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	answer, parseErr := parseStudyPrimerChecklistAnswer(r.Form, sessionID)
	if parseErr != nil {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	answer.AnsweredAt = h.now()
	skipped, err := h.services.Store.Study.RecordStudyPrimerChecklistPage(r.Context(), user(r).ID, language, sessionID, answer)
	switch {
	case err == nil:
		target := studyChecklistComingUpSessionPath(language, sessionID)
		if skipped > 0 {
			target = studyBackWith(target, "skipped="+strconv.Itoa(skipped))
		}
		redirect(w, r, target)
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, studyChecklistComingUpSessionPath(language, sessionID))
	case errors.Is(err, domain.ErrNotFound):
		redirect(w, r, studyChecklistComingUpPath(language))
	default:
		fail(w, err)
	}
}

// errStudyPrimerChecklistAnswer rejects a checklist page the browser could not
// have posted.
var errStudyPrimerChecklistAnswer = errors.New("webapp: invalid Coming-up Checklist answer")

// parseStudyPrimerChecklistAnswer reads a Coming-up Checklist page's posted
// card IDs and per-card answers. Every posted card is a form key; Not yet and
// Discard values must be cards on the page, with no repeats, and at most one
// Checklist page of cards. A session field is required.
func parseStudyPrimerChecklistAnswer(form url.Values, sessionID string) (domain.StudyPrimerChecklistAnswer, error) {
	if sessionID == "" {
		return domain.StudyPrimerChecklistAnswer{}, errStudyPrimerChecklistAnswer
	}
	cards := form["word"]
	if len(cards) == 0 || len(cards) > domain.ScreeningPageSize {
		return domain.StudyPrimerChecklistAnswer{}, errStudyPrimerChecklistAnswer
	}
	onPage := make(map[string]bool, len(cards))
	cleanCards := make([]string, 0, len(cards))
	for _, card := range cards {
		if card == "" || strings.TrimSpace(card) != card || onPage[card] {
			return domain.StudyPrimerChecklistAnswer{}, errStudyPrimerChecklistAnswer
		}
		onPage[card] = true
		cleanCards = append(cleanCards, card)
	}
	answersOnPage := func(values []string) ([]string, error) {
		seen := make(map[string]bool, len(values))
		answers := make([]string, 0, len(values))
		for _, value := range values {
			if value == "" || !onPage[value] || seen[value] {
				return nil, errStudyPrimerChecklistAnswer
			}
			seen[value] = true
			answers = append(answers, value)
		}
		return answers, nil
	}
	notYet, err := answersOnPage(form["not_yet"])
	if err != nil {
		return domain.StudyPrimerChecklistAnswer{}, err
	}
	discarded, err := answersOnPage(form["discard"])
	if err != nil {
		return domain.StudyPrimerChecklistAnswer{}, err
	}
	return domain.StudyPrimerChecklistAnswer{Cards: cleanCards, NotYet: notYet, Discarded: discarded}, nil
}

// answerStudyChecklistComingUpCard records one Primer card's grade in a
// Coming-up session's card step. A card action never bypasses the Checklist
// pages: the card must belong to the named session, be checked and in its
// checked cohort, and the session must be in its card step; otherwise nothing is
// written and the learner goes to the canonical session (or picker). The old
// Primer grade endpoint is a wrapper; Already known is refused there (ADR 0191
// §6).
func (h *Handler) answerStudyChecklistComingUpCard(store primerStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	cardID := strings.TrimSpace(r.FormValue("card"))
	gradeName := r.FormValue("grade")
	if gradeName == string(domain.StudyPrimerAnswerAlreadyKnown) {
		// Already known is answered on the Checklist page now (ADR 0191 §6).
		redirect(w, r, h.studyPrimerSessionFallback(language, sessionID))
		return
	}
	answer, answerOK := domain.ParseStudyPrimerAnswer(gradeName)
	if !answerOK || cardID == "" {
		http.Error(w, "invalid answer", http.StatusBadRequest)
		return
	}
	grade, _ := answer.Grade()
	back, ok := h.guardStudyChecklistComingUpCard(store, w, r, language, sessionID, cardID)
	if !ok {
		return
	}
	err := store.AnswerStudyPrimerCard(r.Context(), user(r).ID, language, cardID, grade, h.now())
	primerFormOutcome(w, r, back, err)
}

// revealStudyChecklistComingUpCard records that the learner turned a Primer
// card's front in a Coming-up session's card step, guarded like every card
// action.
func (h *Handler) revealStudyChecklistComingUpCard(store primerStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid reveal", http.StatusBadRequest)
		return
	}
	back, ok := h.guardStudyChecklistComingUpCard(store, w, r, language, sessionID, cardID)
	if !ok {
		return
	}
	err := store.RevealStudyPrimerCard(r.Context(), user(r).ID, language, cardID, h.now())
	primerFormOutcome(w, r, back, err)
}

// discardStudyChecklistComingUpCard records the learner's discard of a Primer
// card's word in a Coming-up session's card step, guarded like every card
// action, and returns with the shared Discard Undo offered on the next card.
func (h *Handler) discardStudyChecklistComingUpCard(store primerStore, w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	cardID := strings.TrimSpace(r.FormValue("card"))
	if cardID == "" {
		http.Error(w, "invalid discard", http.StatusBadRequest)
		return
	}
	back, ok := h.guardStudyChecklistComingUpCard(store, w, r, language, sessionID, cardID)
	if !ok {
		return
	}
	discard, err := store.DiscardStudyPrimerCard(r.Context(), user(r).ID, language, cardID, h.now())
	switch {
	case err == nil:
		redirectAfterDiscard(w, r, back, discard)
	case errors.Is(err, domain.ErrStudyStale), errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// studyPrimerSessionFallback is where a scoped Primer form returns when it
// carries a session: the canonical session, or the Coming-up picker when it
// carries no session.
func (h *Handler) studyPrimerSessionFallback(language, sessionID string) string {
	if sessionID == "" {
		return studyChecklistComingUpPath(language)
	}
	return studyChecklistComingUpSessionPath(language, sessionID)
}

// guardStudyChecklistComingUpCard verifies a card action's session, card
// ownership and phase: the session belongs to the learner in the language, the
// card is in it, checked and in the card-step cohort, and no eligible unchecked
// card remains (the card step has begun). When the guard refuses it answers
// with a redirect and changes nothing; it returns the canonical session path
// when the action may proceed.
func (h *Handler) guardStudyChecklistComingUpCard(store primerStore, w http.ResponseWriter, r *http.Request, language, sessionID, cardID string) (string, bool) {
	owner := user(r).ID
	if sessionID == "" {
		redirect(w, r, studyChecklistComingUpPath(language))
		return "", false
	}
	back := studyChecklistComingUpSessionPath(language, sessionID)
	batch, err := store.StudyPrimerSession(r.Context(), owner, language, sessionID)
	if errors.Is(err, domain.ErrNotFound) {
		redirect(w, r, studyChecklistComingUpPath(language))
		return "", false
	}
	if err != nil {
		fail(w, err)
		return "", false
	}
	rawCards, err := store.StudyPrimerSessionCards(r.Context(), owner, language, batch.ID)
	if err != nil {
		fail(w, err)
		return "", false
	}
	if !slices.ContainsFunc(rawCards, func(card domain.StudyPrimerCard) bool { return card.ID == cardID }) {
		redirect(w, r, back)
		return "", false
	}
	eligible, signals, material, err := h.studyChecklistComingUpEligible(r.Context(), store, owner, language, batch.Span)
	if err != nil {
		fail(w, err)
		return "", false
	}
	if !domain.StudyPrimerCardStepReady(rawCards, eligible) {
		redirect(w, r, back)
		return "", false
	}
	stepCards, err := h.studyChecklistComingUpStepCards(r.Context(), store, owner, language, rawCards)
	if err != nil {
		fail(w, err)
		return "", false
	}
	queue := domain.StudyPrimerCardStepQueue(stepCards, material, signals.Source)
	if !slices.ContainsFunc(queue.Ready, func(card domain.StudyPrimerCard) bool {
		return card.ID == cardID && card.MaterialID != ""
	}) {
		redirect(w, r, back)
		return "", false
	}
	return back, true
}
