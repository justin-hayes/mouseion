package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/studycard"
	"github.com/justin-hayes/mouseion/internal/studyrules"
)

// studyReportsView is the Reported words page of one study language.
type studyReportsView struct {
	Language string
	Reports  []studyReportEntry
}

// studyReportEntry is one open Wrong-word report: the word, the reported
// sentence with its target word marked, the Book, the date and the note.
type studyReportEntry struct {
	ID, Word              string
	Before, Target, After string
	Marked                bool
	BookTitle, Date, Note string
	// RemediationPath opens the remediation screen on the reported occurrence;
	// it is empty when the Book has left the library.
	RemediationPath string
}

// studyReports serves /{language}/study/reports: the learner's open Wrong-word
// reports in the study language, oldest first (ADR 0135 §2).
func (h *Handler) studyReports(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, _ := activeStudyLanguageForContext(r.Context())
	view := studyReportsView{Language: language}
	if h.services.StudyAvailable(language) {
		if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
			fail(w, err)
			return
		}
		reports, err := h.services.Store.Study.ListOpenStudyReports(r.Context(), owner, language, domain.StudyReportWrongWord)
		if err != nil {
			fail(w, err)
			return
		}
		entries, err := h.studyReportEntries(r.Context(), owner, language, reports)
		if err != nil {
			fail(w, err)
			return
		}
		view.Reports = entries
	}
	render(w, r, StudyReportsPage(user(r), h.csrf(w, r), view))
}

// studyReportEntries renders each open report's sentence and Book for the
// Reported words page, anchoring each sentence on the report's source
// occurrence (ADR 0198).
func (h *Handler) studyReportEntries(ctx context.Context, owner, language string, reports []domain.StudyReport) ([]studyReportEntry, error) {
	titles := h.studyReportBookTitles(ctx, owner, reports)
	loaded, err := h.loadReportSentences(ctx, owner, reports)
	if err != nil {
		return nil, err
	}
	entries := make([]studyReportEntry, 0, len(reports))
	for _, report := range reports {
		entry := studyReportEntry{
			ID: report.ID, Word: lemmadisplay.Format(language, report.CanonicalLemma, report.UPOS),
			BookTitle: titles[report.Source.BookID], Date: domain.StudyDay(report.CreatedAt), Note: report.Note,
		}
		if titles[report.Source.BookID] != studyReportMissingBook {
			entry.RemediationPath = studyRemediationPath(report.ID)
		}
		if report.IsIdiom() {
			entry.Before, entry.Target, entry.After, entry.Marked = markTarget(report.Sentence, report.TargetWord)
		} else {
			loadedSentence, found := loaded[sentenceKey{corpusID: report.Source.CorpusID, sentenceOrdinal: report.Source.SentenceOrdinal}]
			entry.Before, entry.Target, entry.After, entry.Marked = anchoredTargetText(report.Sentence, loadedSentence, found, report.Source.TokenOrdinal, report.TargetWord)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// studyReportMissingBook names a Book that has left the library.
const studyReportMissingBook = "A Book no longer in your library"

// loadReportSentences reads the corpus sentences the open reports name, once
// per corpus, so every report's sentence marks its own source occurrence.
func (h *Handler) loadReportSentences(ctx context.Context, owner string, reports []domain.StudyReport) (map[sentenceKey]analyzer.Sentence, error) {
	keys := make([]sentenceKey, 0, len(reports))
	for _, report := range reports {
		if report.IsIdiom() {
			continue
		}
		keys = append(keys, sentenceKey{corpusID: report.Source.CorpusID, sentenceOrdinal: report.Source.SentenceOrdinal})
	}
	return loadSentencesByCorpus(ctx, h.services.Store.Study, owner, keys)
}

// studyReportBookTitles names the Books the reports' occurrences are in. A Book
// that has left the library is named as such.
func (h *Handler) studyReportBookTitles(ctx context.Context, owner string, reports []domain.StudyReport) map[string]string {
	titles := map[string]string{}
	for _, report := range reports {
		bookID := report.Source.BookID
		if _, done := titles[bookID]; done {
			continue
		}
		titles[bookID] = studyReportMissingBook
		if book, err := h.services.Store.Reading.GetBook(ctx, owner, bookID); err == nil && strings.TrimSpace(book.Title) != "" {
			titles[bookID] = book.Title
		}
	}
	return titles
}

// reportStudyCard records the learner's report of the card they were shown. A
// reported review is not graded: no grade, review-log row or schedule change is
// written. A Wrong-word report advances to the next card. An
// Unsuitable-context report retires the shown sentence and shows the reported
// card once more, so the learner can see what was reported (decision on Undo,
// ADR 0135 §3); on the introducing sentence it replaces the word's context,
// while a Review-context report leaves the material and shows the next Review
// context on the next review (ADR 0157 §12). A repeat of the same report is
// recognised first and returns it before the card is admitted. An unknown card
// is looked up once more, in case another tab recorded the repeat after the
// first lookup, and is otherwise a 404, a conflict included; a stale form or
// another open report on the same material returns to Today without writing
// (the store compares the card's material and reps under the word's lock).
func (h *Handler) reportStudyCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	source := strings.TrimSpace(r.FormValue("source"))
	switch source {
	case studyReportSourceProduction:
		h.reportStudyProductionCard(w, r, language, back)
		return
	case "", studyReportSourceRecognition:
	default:
		renderStatus(w, r, http.StatusBadRequest, StudyReportInvalidPage(user(r), h.csrf(w, r), language))
		return
	}
	kind, kindOK := domain.ParseStudyReportKind(r.FormValue("kind"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	note, noteOK := domain.CleanStudyReportNote(r.FormValue("note"))
	// A page that predates Review contexts sends no kind; it showed the
	// introducing sentence.
	rawContextKind := strings.TrimSpace(r.FormValue("context_kind"))
	contextKind, contextKindOK := domain.ParseReviewContextKind(rawContextKind)
	if rawContextKind == "" {
		contextKind, contextKindOK = domain.ReviewContextIntroducing, true
	}
	contextID := strings.TrimSpace(r.FormValue("context_id"))
	if !kindOK || !contextKindOK || repsErr != nil || reps < 0 || progressID == "" || !noteOK ||
		(contextKind == domain.ReviewContextReview) != (contextID != "") {
		renderStatus(w, r, http.StatusBadRequest, StudyReportInvalidPage(user(r), h.csrf(w, r), language))
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	material := strings.TrimSpace(r.FormValue("material"))
	// A repeat of a report that stands on the same cue is that report, whatever
	// the word has become since: a double tap is harmless (story 50). Another
	// cue on the same material is a conflict, answered only for a known card.
	existing, conflict, err := h.recognitionReportOpenReport(r.Context(), store, owner, language, progressID, material, contextID, kind)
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
		Action: studyrules.CardActionReport, CardType: domain.StudyCardRecognition,
		ProgressID: progressID, StudyReps: reps, MaterialID: material,
		ContextKind: contextKind, ContextID: contextID,
		PlanKind:      domain.StudyDayPlanItemKind(strings.TrimSpace(r.FormValue("plan_kind"))),
		StudyDayShown: studyDayShown(r),
	})
	if err != nil {
		fail(w, err)
		return
	}
	if decision.Outcome == studyrules.CardUnknown {
		// Another tab may have recorded the report after the first lookup and
		// removed a never-graded word's progress: answer that repeat, else 404.
		h.answerRecognitionReportAfterUnknown(w, r, store, owner, language, back, progressID, material, contextID, kind, now)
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
	report, err := store.CreateStudyReport(r.Context(), owner, domain.StudyReportRecord{
		ProgressID: progressID, MaterialID: material, ExpectedReps: reps, Kind: kind, Note: note, CreatedAt: now,
		ContextKind: contextKind, ReviewContextID: contextID,
	})
	switch {
	case err == nil:
		h.redirectAfterReport(w, r, back, report, owner, language, now)
	case errors.Is(err, domain.ErrStudyStale) || errors.Is(err, domain.ErrNotFound):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// recognitionReportStore is what recognising a repeated or conflicting
// recognition report reads: the open report on its material, and the material
// or Review contexts its shown sentence cue can name.
type recognitionReportStore interface {
	GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
}

// answerRecognitionReportAfterUnknown looks once more for the report another
// tab may have recorded after the first lookup, answering that repeat or a 404
// when the card is unknown.
func (h *Handler) answerRecognitionReportAfterUnknown(w http.ResponseWriter, r *http.Request, store recognitionReportStore, owner, language, back, progressID, material, contextID string, kind domain.StudyReportKind, now time.Time) {
	existing, _, err := h.recognitionReportOpenReport(r.Context(), store, owner, language, progressID, material, contextID, kind)
	if err != nil {
		fail(w, err)
		return
	}
	if existing != nil {
		h.redirectAfterReport(w, r, back, *existing, owner, language, now)
		return
	}
	http.NotFound(w, r)
}

// recognitionReportOpenReport finds the open report a recognition report would
// repeat or conflict with: an exact repeat returns the report, another cue is
// a conflict that changes nothing.
func (h *Handler) recognitionReportOpenReport(ctx context.Context, store recognitionReportStore, owner, language, progressID, material, contextID string, kind domain.StudyReportKind) (*domain.StudyReport, bool, error) {
	repeated, err := store.GetOpenStudyReportOfMaterial(ctx, owner, material, kind)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	matches, err := h.recognitionReportCueMatches(ctx, store, owner, language, progressID, material, contextID, repeated)
	if err != nil {
		return nil, false, err
	}
	if !matches {
		return nil, true, nil
	}
	return &repeated, false, nil
}

// recognitionReportCueMatches reports whether an open report repeats the
// recognition card's material and shown sentence cue exactly: its material or
// Review context occurrence.
func (h *Handler) recognitionReportCueMatches(ctx context.Context, store recognitionReportStore, owner, language, progressID, material, contextID string, report domain.StudyReport) (bool, error) {
	if contextID == "" {
		source, err := store.GetStudyMaterial(ctx, owner, material)
		if errors.Is(err, domain.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return domain.StudyReportMatchesCue(report, material, source.Source()), nil
	}
	contexts, err := store.ListStudyReviewContexts(ctx, owner, language, progressID)
	if err != nil {
		return false, err
	}
	for _, reviewContext := range contexts {
		if reviewContext.ID == contextID {
			return domain.StudyReportMatchesCue(report, material, reviewContext.Source()), nil
		}
	}
	return false, nil
}

// redirectAfterReport sends the learner on after a report: an Unsuitable-context
// report stays on its card with Undo, any other goes to the next card or, when
// the report emptied the plan, to the overview with today's completion message
// (ADR 0195 §1).
func (h *Handler) redirectAfterReport(w http.ResponseWriter, r *http.Request, back string, report domain.StudyReport, owner, language string, now time.Time) {
	if report.Kind == domain.StudyReportUnsuitableContext {
		redirect(w, r, studyBackAfterReport(back, report))
		return
	}
	h.redirectToStudyBackOrCompletion(w, r, h.services.Store.Study, owner, language, domain.StudyDay(now), back)
}

// studyBackAfterReport is where a report returns on its own page: an
// Unsuitable-context report's page shows the reported card with Undo, any other
// report's page serves the next card.
func studyBackAfterReport(back string, report domain.StudyReport) string {
	if report.Kind == domain.StudyReportUnsuitableContext {
		return studyBackWith(back, url.Values{studyReportedParam: {report.ID}}.Encode())
	}
	return back
}

// studyReportedParam names the report whose card the Study page shows once more
// after an Unsuitable-context report.
const studyReportedParam = "reported"

// studyReportedView is the card of an Unsuitable-context report, shown after
// the report with its answer side: the sentence, Gloss and translation that were
// rejected. The word has already been replaced; the next card is a Next away.
// Undo sits beside Next.
type studyReportedView struct {
	cardFace
	ReportID string
	// ReviewContext is true when the reported sentence was a Review context
	// rather than the word's Study material: nothing is re-introduced, and the
	// next Mature review uses another context (ADR 0157 §12).
	ReviewContext bool
}

// loadReportedCard reads the report the Study page was asked to show once more.
// It is nothing unless the report is the learner's open Unsuitable-context
// report in this language.
func (h *Handler) loadReportedCard(r *http.Request, owner string, view *studyPageView) error {
	id := strings.TrimSpace(r.URL.Query().Get(studyReportedParam))
	if id == "" {
		return nil
	}
	report, err := h.services.Store.Study.GetStudyReport(r.Context(), owner, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if report.Kind != domain.StudyReportUnsuitableContext || !report.Open() || report.Language != view.Language || report.ProgressID == "" {
		return nil
	}
	undoable, err := h.services.Store.Study.StudyReportUndoable(r.Context(), owner, id)
	if err != nil {
		return err
	}
	if !undoable {
		return nil
	}
	face := cardFace{
		ShowAnswer: true, Headword: lemmadisplay.Format(view.Language, report.CanonicalLemma, report.UPOS),
		Gloss: report.Gloss, Translation: report.SentenceTranslation,
	}
	if report.IsIdiom() {
		face.Before, face.Target, face.After, face.Marked = markTarget(report.Sentence, report.TargetWord)
		face.TranslationHTML = studycard.HighlightEnglishTargets(report.SentenceTranslation, nil, "")
		face.markIdiom(report.Sentence, idiomForms(report.TargetWord))
	} else {
		loaded, found, err := loadCardSentence(r.Context(), h.services.Store.Study, owner, report.Source.CorpusID, report.Source.SentenceOrdinal)
		if err != nil {
			return err
		}
		face.Before, face.Target, face.After, face.Marked = anchoredTargetText(report.Sentence, loaded, found, report.Source.TokenOrdinal, report.TargetWord)
	}
	h.loadCardSource(r.Context(), owner, view.Language, report.Source.BookID, &face)
	reviewContext, err := h.reportOnReviewContext(r.Context(), owner, report)
	if err != nil {
		return err
	}
	view.Reported = &studyReportedView{cardFace: face, ReportID: report.ID, ReviewContext: reviewContext}
	return nil
}

// reportOnReviewContext reports whether the report's sentence was a Review
// context rather than the word's Study material. The two occurrences are
// compared in the Book's current analysis, so a relocated sentence is still the
// same one.
func (h *Handler) reportOnReviewContext(ctx context.Context, owner string, report domain.StudyReport) (bool, error) {
	material, err := h.services.Store.Study.GetStudyMaterial(ctx, owner, report.MaterialID)
	if err != nil {
		return false, err
	}
	materialSource, err := h.locatedStudyOccurrence(ctx, owner, material.Source())
	if err != nil {
		return false, err
	}
	reportedSource, err := h.locatedStudyOccurrence(ctx, owner, report.Source)
	if err != nil {
		return false, err
	}
	return materialSource != reportedSource, nil
}

// locatedStudyOccurrence completes an occurrence with the locator that finds it
// in the Book's current analysis, or returns it unchanged when the token is
// gone.
func (h *Handler) locatedStudyOccurrence(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	located, err := h.services.Store.Study.StudyOccurrenceLocator(ctx, owner, ref)
	if errors.Is(err, domain.ErrNotFound) {
		return ref, nil
	}
	if err != nil {
		return domain.StudyOccurrenceRef{}, err
	}
	return located, nil
}
