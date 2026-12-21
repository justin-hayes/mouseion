package webapp

import (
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

// markStudyKnown records the learner's Mark as known on one or up to a page of
// words of a Book's Words in this book list (ADR 0206 §3, §4, §7, §8). Each
// word is the row key browseRowKey(upos, canonicalLemma,
// lexicalDiscriminator); one to VocabularyBrowsePageSize are accepted, while
// none, more than a page, or a malformed key (including an empty lemma or
// empty UPOS) is a bad request. An Idiom key (IDIOM:<headword>) is accepted
// and skipped by the store because Idioms cannot be marked. The handler does
// not require an identity to occur in the Corpus: a mark on an absent identity
// is harmless and only the learner's. The redirect to back names the action's
// batch so the page offers Undo when at least one word applied (ADR 0206 §8).
func (h *Handler) markStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	items, ok := studyKnownMarkRequestWords(w, r, language)
	if !ok {
		return
	}
	batch, err := h.services.Store.Study.MarkStudyWordsKnown(r.Context(), user(r).ID, language, items, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	redirectAfterKnownMark(w, r, batch, studyKnownMarkNotice(language, batch))
}

// unmarkStudyKnown records the learner's Unmark on one or up to a page of words
// of a Book's Words in this book list (ADR 0206 §5, §7, §8). It accepts the
// same keys and refusals as Mark as known; the store applies only to posted
// Marked known words and skips the rest. Unmarking ends the hold, moving a
// studied word's due date later by the time it was held, and redirects back to
// the list with a notice that Study can offer the word again and the action's
// batch so the page offers Undo when at least one word applied.
func (h *Handler) unmarkStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	items, ok := studyKnownMarkRequestWords(w, r, language)
	if !ok {
		return
	}
	batch, err := h.services.Store.Study.UnmarkStudyWords(r.Context(), user(r).ID, language, items, h.now())
	if err != nil {
		fail(w, err)
		return
	}
	redirectAfterKnownMark(w, r, batch, studyKnownMarkNotice(language, batch))
}

// studyKnownMarkNotice names what a Mark or Unmark batch did (ADR 0206 §8).
// A batch of one names the word and its part of speech, and a batch of several
// counts them; a Mark that skipped Discarded words says how many, and an
// action that applied to nothing says so without offering Undo.
func studyKnownMarkNotice(language string, batch domain.StudyKnownMarkBatch) string {
	unmark := batch.Action == domain.StudyKnownMarkActionUnmark
	if batch.Count == 0 {
		if unmark {
			return "No words to unmark"
		}
		return "No words to mark"
	}
	var notice string
	switch {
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
		if strings.HasSuffix(notice, ".") {
			notice += fmt.Sprintf(" %d Discarded words skipped", batch.SkippedDiscarded)
		} else {
			notice += fmt.Sprintf(". %d Discarded words skipped", batch.SkippedDiscarded)
		}
	}
	return notice
}

// redirectAfterKnownMark sends the learner back to the list with its notice
// and the batch whose Undo the page offers (ADR 0206 §8). An action that
// applied to nothing names no batch, so the page offers no Undo.
func redirectAfterKnownMark(w http.ResponseWriter, r *http.Request, batch domain.StudyKnownMarkBatch, notice string) {
	values := url.Values{"message": {notice}}
	if batch.Count > 0 && batch.ID != "" {
		values.Set(knownBatchParam, batch.ID)
	}
	bookActionRedirectWith(w, r, "", values)
}

// undoStudyKnownMarkBatch reverses one Mark or Unmark batch while its Undo is
// offered (ADR 0206 §8). A forged CSRF is 403 and an unserved language is 404;
// a batch that is missing or another learner's is 404; a batch no later Study
// action left undoable is 409. On success it returns to back with "Undone".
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
	back := strings.TrimSpace(r.FormValue("back"))
	if back == studyLanguagePath(pageKindStudy, batch.Language) {
		redirect(w, r, studyBackWith(back, url.Values{"message": {"Undone."}}.Encode()))
		return
	}
	bookActionRedirect(w, r, "", "message", "Undone.")
}

// studyKnownMarkIdiomKey names an Idiom identity in a word field. Idioms are
// never listed on the word list (they cannot be marked); the routes accept one
// only to skip it rather than reject the form.
const studyKnownMarkIdiomKey = "IDIOM"

// studyKnownMarkRequestWords reads the words a Mark as known or Unmark form
// posts (ADR 0206 §8): one to VocabularyBrowsePageSize values, each a row key.
// A malformed form, no word, more than a page of words, or a malformed key is
// a bad request.
func studyKnownMarkRequestWords(w http.ResponseWriter, r *http.Request, language string) ([]domain.StudyItem, bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return nil, false
	}
	words := r.Form["word"]
	if len(words) < 1 || len(words) > domain.VocabularyBrowsePageSize {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return nil, false
	}
	items := make([]domain.StudyItem, 0, len(words))
	for _, word := range words {
		item, ok := studyKnownMarkWord(language, word)
		if !ok {
			http.Error(w, "invalid word", http.StatusBadRequest)
			return nil, false
		}
		items = append(items, item)
	}
	return items, true
}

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
