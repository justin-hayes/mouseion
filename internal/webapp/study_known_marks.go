package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// knownBatchParam names the Mark or Unmark batch whose Undo a page offers
// (ADR 0206 §8).
const knownBatchParam = "known_batch"

// knownMarkScopeField names what a Mark as known form applies to: "row" for
// a row's own control, anything else for the checked rows of the page
// (ADR 0206 §6, §8).
const knownMarkScopeField = "scope"

// knownMarkOffer is the Undo offer of a Mark or Unmark batch on a Vocabulary
// or held-items list page (ADR 0206 §8): the batch, its notice and the list
// address Undo returns to.
type knownMarkOffer struct {
	BatchID  string
	Language string
	Notice   string
	Back     string
}

// knownMarkBatchNotice names a batch when the page has no other notice.
func knownMarkBatchNotice(batch domain.StudyKnownMarkBatch) string {
	noun := "words"
	if batch.Count == 1 {
		noun = "word"
	}
	if batch.Action == domain.StudyKnownMarkActionUnmark {
		return fmt.Sprintf("Unmarked %d %s.", batch.Count, noun)
	}
	return fmt.Sprintf("Marked %d %s known.", batch.Count, noun)
}

// loadKnownMarkOffer reads the batch a list page was asked to offer Undo of.
// It is absent unless the batch is the learner's, in the page's study language,
// and no later Study action followed it (ADR 0206 §8).
func (h *Handler) loadKnownMarkOffer(ctx context.Context, owner, batchID, language string) (knownMarkOffer, bool, error) {
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return knownMarkOffer{}, false, nil
	}
	batch, undoable, err := h.services.Store.Study.StudyKnownMarkBatchUndoable(ctx, owner, batchID)
	if err != nil {
		return knownMarkOffer{}, false, err
	}
	if !undoable || batch.ID == "" || batch.Language != language {
		return knownMarkOffer{}, false, nil
	}
	return knownMarkOffer{
		BatchID: batch.ID, Language: batch.Language, Notice: knownMarkBatchNotice(batch),
	}, true, nil
}

// knownMarkSubmission is a validated Mark as known or Unmark form: the words
// it names and the scope the form posted.
type knownMarkSubmission struct {
	items []domain.StudyItem
	scope domain.StudyKnownMarkScope
	// back is the validated, trimmed list address the action returns to, reused
	// for the redirect so raw form whitespace cannot fall back to Reading.
	back string
}

// knownMarkRefusal is why a Mark as known or Unmark form was refused before
// anything was written: the status, what to tell the learner, and the list
// address that recovers.
type knownMarkRefusal struct {
	status     int
	message    string
	back       string
	navigation NavigationContext
}

// markStudyKnown records the learner's Mark as known on one word or the
// checked words of one page of the Vocabulary or held list (ADR 0206 §3, §4,
// §7, §8; ADR 0208 §3). The form is bound to the list it came from: back names
// the Vocabulary or held address, and every posted word must be a row of that
// page at its revision in the list's language, or nothing is written. A row's
// own control posts scope=row and may replace the word's Discard; the bulk
// control's Mark skips Discarded words even when one row is checked. The
// redirect to back names the action's batch so the page offers Undo when at
// least one word applied, and reports Discarded words skipped even when nothing
// applied.
func (h *Handler) markStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	submission, ok := h.knownMarkSubmission(w, r, language, domain.StudyKnownMarkActionMark)
	if !ok {
		return
	}
	batch, err := h.services.Store.Study.MarkStudyWordsKnown(r.Context(), user(r).ID, language, submission.items, submission.scope, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	redirectAfterKnownMark(w, r, submission.back, batch, studyKnownMarkNotice(language, batch))
}

// unmarkStudyKnown records the learner's Unmark on one word or the checked
// words of one page of the Vocabulary or held list (ADR 0206 §5, §7, §8, §9;
// ADR 0208 §3). It binds the form to its list as Mark as known does; the store
// applies only to posted Marked known words and skips the rest. Unmarking ends
// the hold, moving a studied word's due date later by the time it was held, and
// redirects back to the list with a notice that Study can offer the word again
// and the action's batch so the page offers Undo when at least one word
// applied.
func (h *Handler) unmarkStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	submission, ok := h.knownMarkSubmission(w, r, language, domain.StudyKnownMarkActionUnmark)
	if !ok {
		return
	}
	batch, err := h.services.Store.Study.UnmarkStudyWords(r.Context(), user(r).ID, language, submission.items, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	redirectAfterKnownMark(w, r, submission.back, batch, studyKnownMarkNotice(language, batch))
}

// knownMarkSubmission reads and validates a Mark as known or Unmark form
// before anything is written. A refused form is answered with an explanation
// and a way back to the list; ok is false then.
func (h *Handler) knownMarkSubmission(w http.ResponseWriter, r *http.Request, language, action string) (knownMarkSubmission, bool) {
	submission, refusal := h.readKnownMarkSubmission(r, language, action)
	if refusal != nil {
		renderStatus(w, r, refusal.status, KnownMarkRefusedPage(user(r), h.csrf(w, r), *refusal))
		return knownMarkSubmission{}, false
	}
	return submission, true
}

func (h *Handler) readKnownMarkSubmission(r *http.Request, language, action string) (knownMarkSubmission, *knownMarkRefusal) {
	corpusBack := studyKnownMarksBack(language)
	if err := r.ParseForm(); err != nil {
		return knownMarkSubmission{}, &knownMarkRefusal{http.StatusBadRequest, "The form could not be read. Nothing was changed.", corpusBack, NavigationCorpus}
	}
	back := strings.TrimSpace(r.FormValue("back"))
	vocabularyBack, isVocabulary := safeVocabularyBack(back, language)
	heldBack, isHeld := safeCorpusKnownMarkBack(back, language)
	switch {
	case isVocabulary:
	case isHeld && action == domain.StudyKnownMarkActionUnmark:
	default:
		return knownMarkSubmission{}, &knownMarkRefusal{http.StatusBadRequest, "This form did not come from a word list in this language. Nothing was changed.", corpusBack, NavigationCorpus}
	}
	recovery, normalizedBack := corpusBack, corpusBack
	switch {
	case isVocabulary:
		recovery, normalizedBack = vocabularyBack, vocabularyBack
	case isHeld:
		recovery, normalizedBack = heldBack, heldBack
	}
	items, scope, refusal := readKnownMarkWords(r, language, recovery, NavigationCorpus)
	if refusal != nil {
		return knownMarkSubmission{}, refusal
	}
	if isVocabulary {
		if refusal := h.vocabularyKnownMarkPageCheck(r, language, vocabularyBack, r.Form["word"]); refusal != nil {
			return knownMarkSubmission{}, refusal
		}
	}
	return knownMarkSubmission{items: items, scope: scope, back: normalizedBack}, nil
}

// readKnownMarkWords reads a Mark as known or Unmark form's words and scope,
// refusing an empty or oversized selection, a row control naming more than one
// word, or a malformed word.
func readKnownMarkWords(r *http.Request, language, recovery string, navigation NavigationContext) ([]domain.StudyItem, domain.StudyKnownMarkScope, *knownMarkRefusal) {
	words := r.Form["word"]
	switch {
	case len(words) == 0:
		return nil, "", &knownMarkRefusal{http.StatusBadRequest, "Select at least one word. Nothing was changed.", recovery, navigation}
	case len(words) > domain.VocabularyBrowsePageSize:
		return nil, "", &knownMarkRefusal{http.StatusBadRequest, fmt.Sprintf("Select at most %d words, one page of the list. Nothing was changed.", domain.VocabularyBrowsePageSize), recovery, navigation}
	}
	scope := domain.StudyKnownMarkPage
	if r.FormValue(knownMarkScopeField) == string(domain.StudyKnownMarkRow) {
		scope = domain.StudyKnownMarkRow
	}
	if scope == domain.StudyKnownMarkRow && len(words) != 1 {
		return nil, "", &knownMarkRefusal{http.StatusBadRequest, "A row's own control names one word. Nothing was changed.", recovery, navigation}
	}
	items := make([]domain.StudyItem, 0, len(words))
	seen := make(map[string]struct{}, len(words))
	for _, word := range words {
		if _, duplicate := seen[word]; duplicate {
			return nil, "", &knownMarkRefusal{http.StatusBadRequest, "A selected word could not be read. Nothing was changed.", recovery, navigation}
		}
		seen[word] = struct{}{}
		item, ok := studyKnownMarkWord(language, word)
		if !ok {
			return nil, "", &knownMarkRefusal{http.StatusBadRequest, "A selected word could not be read. Nothing was changed.", recovery, navigation}
		}
		items = append(items, item)
	}
	return items, scope, nil
}

// vocabularyKnownMarkPageCheck binds a Vocabulary list's Mark as known or
// Unmark to the list it came from (ADR 0208 §3; decisions G6): the Vocabulary
// address still parses and names an available list, its page and evidence
// revision still load, and every posted word is a row of that page. Any
// mismatch refuses the whole submission.
func (h *Handler) vocabularyKnownMarkPageCheck(r *http.Request, language, back string, words []string) *knownMarkRefusal {
	page, fresh, refusal := h.vocabularyBackCheck(r, language, back)
	if refusal != nil {
		return refusal
	}
	return knownMarkRowsRefusal(words, page.Rows, fresh, NavigationCorpus)
}

// vocabularyBackCheck parses and validates a Vocabulary back address against
// the list the Vocabulary GET would serve: strict query parsing, syntax, Book
// options in the submitted language, Coming up availability, the loaded page
// and its evidence revision. It returns the loaded page, fresh first-page
// recovery address, and a refusal when the address or list cannot be used.
func (h *Handler) vocabularyBackCheck(r *http.Request, language, back string) (domain.VocabularyBrowsePage, string, *knownMarkRefusal) {
	parsed, err := url.Parse(back)
	if err != nil {
		return domain.VocabularyBrowsePage{}, "", &knownMarkRefusal{http.StatusBadRequest, "This form did not come from a word list. Nothing was changed.", studyKnownMarksBack(language), NavigationCorpus}
	}
	values, queryErr := url.ParseQuery(parsed.RawQuery)
	if queryErr != nil {
		address, _, _ := parseVocabularyAddress(values)
		address.Page = 1
		address.Revision = ""
		address.Row = ""
		fresh := vocabularyURL(language, address)
		return domain.VocabularyBrowsePage{}, fresh, &knownMarkRefusal{http.StatusBadRequest, "This word list's address is not valid. Nothing was changed.", fresh, NavigationCorpus}
	}
	address, problem, _ := parseVocabularyAddress(values)
	freshAddress := address
	freshAddress.Page = 1
	freshAddress.Revision = ""
	freshAddress.Row = ""
	fresh := vocabularyURL(language, freshAddress)
	if problem != vocabularyReady {
		return domain.VocabularyBrowsePage{}, fresh, &knownMarkRefusal{http.StatusBadRequest, "This word list's address is not valid. Nothing was changed.", fresh, NavigationCorpus}
	}
	owner := user(r).ID
	readCtx, cancel := context.WithTimeout(r.Context(), h.interactiveReadTimeout())
	defer cancel()
	options, err := h.services.Store.VocabularyBooks.ListVocabularyBrowseBooks(readCtx, owner, language)
	if err != nil {
		return domain.VocabularyBrowsePage{}, fresh, &knownMarkRefusal{http.StatusServiceUnavailable, "The word list could not be loaded to check the selection. Nothing was changed. Go back and try again.", back, NavigationCorpus}
	}
	if problem, _ := validateVocabularyBooks(address, options); problem != vocabularyReady {
		recovery := vocabularyClearBooksURL(vocabularyView{Language: language, Address: address})
		return domain.VocabularyBrowsePage{}, recovery, &knownMarkRefusal{http.StatusNotFound, "Those Books are not available. Nothing was changed.", recovery, NavigationCorpus}
	}
	if address.Upcoming && !vocabularyComingUpOffered(address, options) {
		recovery := vocabularyUpcomingRecoveryURL(vocabularyView{Language: language, Address: address})
		return domain.VocabularyBrowsePage{}, recovery, &knownMarkRefusal{http.StatusBadRequest, "The Coming up view is not available. Nothing was changed.", recovery, NavigationCorpus}
	}
	page, problem, _ := h.loadVocabularyAddress(r.Context(), owner, language, address)
	if problem != vocabularyReady {
		return domain.VocabularyBrowsePage{}, fresh, &knownMarkRefusal{http.StatusServiceUnavailable, "The word list could not be loaded to check the selection. Nothing was changed. Go back and try again.", back, NavigationCorpus}
	}
	if problem, _ := vocabularyPageCheck(address, page); problem != vocabularyReady || address.Revision != page.CorpusRevision {
		return domain.VocabularyBrowsePage{}, fresh, &knownMarkRefusal{http.StatusConflict, "This word list changed since the page was loaded. Nothing was changed. Open the list again and choose the words there.", fresh, NavigationCorpus}
	}
	return page, fresh, nil
}

// knownMarkRowsRefusal refuses a Vocabulary page submission naming any word
// that is not a row of the loaded page.
func knownMarkRowsRefusal(words []string, rows []domain.VocabularyBrowseRow, fresh string, navigation NavigationContext) *knownMarkRefusal {
	for _, word := range words {
		if !browseRowsContainRow(rows, word) {
			return &knownMarkRefusal{http.StatusConflict, "A selected word is not on this page of the list any more. Nothing was changed. Open the list again and choose the words there.", fresh, navigation}
		}
	}
	return nil
}

// safeVocabularyBack reads a Corpus Vocabulary address: a local
// /{language}/corpus/vocabulary path in the submitted language, optionally
// queried, with no fragment or encoded path, so a back field is never an open
// redirect or a link to another page (decisions G7).
func safeVocabularyBack(raw, language string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if language == "" {
		return "", false
	}
	if parsed.IsAbs() || parsed.Host != "" || parsed.User != nil ||
		parsed.Opaque != "" || parsed.RawPath != "" || parsed.Fragment != "" {
		return "", false
	}
	if parsed.Path != "/"+language+"/corpus/vocabulary" {
		return "", false
	}
	return parsed.String(), true
}

// studyKnownMarkNotice names what a Mark or Unmark batch did (ADR 0206 §8).
// A batch of one names the word and its part of speech, and a batch of several
// counts them; a Mark that skipped Discarded words says how many, even when it
// applied to nothing, and an action that applied to nothing says so without
// offering Undo.
func studyKnownMarkNotice(language string, batch domain.StudyKnownMarkBatch) string {
	unmark := batch.Action == domain.StudyKnownMarkActionUnmark
	var notice string
	switch {
	case batch.Count == 0 && unmark:
		notice = "No words to unmark"
	case batch.Count == 0:
		notice = "No words to mark"
	case batch.Count == 1 && len(batch.Items) == 1:
		headword, partOfSpeech := studyDiscardName(language, batch.Items[0])
		if unmark {
			notice = fmt.Sprintf("Unmarked %s (%s); Study can offer it again.", headword, partOfSpeech)
		} else {
			notice = fmt.Sprintf("Marked %s (%s) known everywhere in %s.", headword, partOfSpeech, englishLanguageName(language))
		}
	case unmark:
		notice = fmt.Sprintf("Unmarked %d words", batch.Count)
	default:
		notice = fmt.Sprintf("Marked %d words known", batch.Count)
	}
	if !unmark && batch.SkippedDiscarded > 0 {
		if !strings.HasSuffix(notice, ".") {
			notice += "."
		}
		notice += fmt.Sprintf(" %d Discarded %s skipped", batch.SkippedDiscarded, pluralWords(batch.SkippedDiscarded))
	}
	return notice
}

// pluralWords is "word" for one and "words" otherwise.
func pluralWords(n int) string {
	if n == 1 {
		return "word"
	}
	return "words"
}

// redirectAfterKnownMark sends the learner back to the validated list address
// with its notice and the batch whose Undo the page offers (ADR 0206 §8). An
// action that applied to nothing names no batch, so the page offers no Undo.
func redirectAfterKnownMark(w http.ResponseWriter, r *http.Request, back string, batch domain.StudyKnownMarkBatch, notice string) {
	values := url.Values{"message": {notice}}
	if batch.Count > 0 && batch.ID != "" {
		values.Set(knownBatchParam, batch.ID)
	}
	redirectWithQuery(w, r, back, values)
}

// knownMarkReceiptNotice is the one-time notice a list page shows: a notice
// that came with a Mark or Unmark batch is shown only while that batch's
// receipt is valid, so revisiting an old receipt address shows nothing, and
// any other notice is shown as it came (ADR 0206 §8).
func knownMarkReceiptNotice(query url.Values, offered bool) string {
	if strings.TrimSpace(query.Get(knownBatchParam)) != "" && !offered {
		return ""
	}
	return query.Get("message")
}

// undoStudyKnownMarkBatch reverses one Mark or Unmark batch while its Undo is
// offered (ADR 0206 §8). A forged CSRF is 403 and an unserved language is 404;
// a batch that is missing or another learner's is 404; a back that is not a
// word list this learner can return to is refused before the batch's Undo state
// is checked; a batch no later Study action left undoable is 409. On success it
// returns to back with "Undone.".
func (h *Handler) undoStudyKnownMarkBatch(w http.ResponseWriter, r *http.Request) {
	language, ok := h.studyFormLanguage(w, r)
	if !ok {
		return
	}
	owner, batchID := user(r).ID, r.PathValue("batch")
	batch, undoable, err := h.services.Store.Study.StudyKnownMarkBatchUndoable(r.Context(), owner, batchID)
	if err != nil {
		fail(w, err)
		return
	}
	if batch.ID == "" || batch.Language != language {
		http.NotFound(w, r)
		return
	}
	back := strings.TrimSpace(r.FormValue("back"))
	studyBack := studyLanguagePath(pageKindStudy, batch.Language)
	normalizedBack, refusal := knownMarkUndoBack(back, batch.Language, studyBack)
	if refusal != nil {
		renderStatus(w, r, refusal.status, KnownMarkRefusedPage(user(r), h.csrf(w, r), *refusal))
		return
	}
	if !undoable {
		http.Error(w, "This action can no longer be undone.", http.StatusConflict)
		return
	}
	if err := h.services.Store.Study.UndoStudyKnownMarkBatch(r.Context(), owner, batchID, h.now()); err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			http.NotFound(w, r)
		case errors.Is(err, domain.ErrStudyStale):
			http.Error(w, "This action can no longer be undone.", http.StatusConflict)
		default:
			fail(w, err)
		}
		return
	}
	if back == studyBack {
		redirect(w, r, studyBackWith(back, url.Values{"message": {studyUndoneNotice}}.Encode()))
		return
	}
	redirectWithQuery(w, r, normalizedBack, url.Values{"message": {studyUndoneNotice}})
}

// knownMarkUndoBack validates an Undo's back field before the write: the
// Study page the batch came from, or the language's Vocabulary or held page.
// Malformed query encoding, another language's Corpus address, retired
// addresses and a Book detail address are refused.
func knownMarkUndoBack(back, language, studyBack string) (string, *knownMarkRefusal) {
	refusal := &knownMarkRefusal{http.StatusBadRequest, "This form did not come from a word list in this language. Nothing was changed.", studyKnownMarksBack(language), NavigationCorpus}
	if back == studyBack {
		return back, nil
	}
	if vocabularyBack, ok := safeVocabularyBack(back, language); ok {
		if values, valid := strictKnownMarkBackQuery(vocabularyBack); valid {
			if _, problem, _ := parseVocabularyAddress(values); problem == vocabularyReady {
				return vocabularyBack, nil
			}
		}
		return "", refusal
	}
	if heldBack, ok := safeCorpusKnownMarkBack(back, language); ok {
		return heldBack, nil
	}
	return "", refusal
}

// strictKnownMarkBackQuery returns a back address's query values only when its
// encoding parses strictly.
func strictKnownMarkBackQuery(back string) (url.Values, bool) {
	parsed, err := url.Parse(back)
	if err != nil {
		return nil, false
	}
	values, err := url.ParseQuery(parsed.RawQuery)
	return values, err == nil
}

// studyUndoneNotice is the notice a page shows after a Mark or Unmark batch's
// Undo (ADR 0206 §8).
const studyUndoneNotice = "Undone."

// studyKnownMarkIdiomKey names an Idiom identity in a word field. Idioms are
// never listed on the word list (they cannot be marked); the routes accept one
// only to skip it rather than reject the form.
const studyKnownMarkIdiomKey = "IDIOM"

// studyKnownMarkWord reads a Browse row key (UPOS:lemma[:discriminator]) as a
// word identity, or IDIOM:<headword> as an Idiom identity the store skips. A
// missing separator, an empty UPOS, or an empty lemma is refused. The
// discriminator may contain colons.
func studyKnownMarkWord(language, key string) (domain.StudyItem, bool) {
	upos, rest, ok := strings.Cut(key, ":")
	if !ok || rest == "" {
		return domain.StudyItem{}, false
	}
	if upos == studyKnownMarkIdiomKey {
		return domain.IdiomItem(language, rest), true
	}
	if upos == "" {
		return domain.StudyItem{}, false
	}
	lemma, discriminator, _ := strings.Cut(rest, ":")
	if lemma == "" {
		return domain.StudyItem{}, false
	}
	item := domain.WordItem(language, lemma, domain.UPOS(upos), discriminator)
	if item.IsIdiom() || item.UPOS == "" || item.CanonicalLemma == "" {
		return domain.StudyItem{}, false
	}
	return item, true
}
