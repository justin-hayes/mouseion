package webapp

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// markStudyKnown records the learner's Mark as known on one word of a Book's
// Words in this book list (ADR 0206 §3, §4, §7). The word is the row key
// browseRowKey(upos, canonicalLemma, lexicalDiscriminator); exactly one is
// accepted, and an empty lemma, empty UPOS or Idiom is a bad request. The
// handler does not require the identity to occur in the Corpus: a mark on an
// absent identity is harmless and only the learner's.
func (h *Handler) markStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	item, ok := studyKnownMarkRequestWord(w, r, language)
	if !ok {
		return
	}
	if _, err := h.services.Store.Study.MarkStudyWordsKnown(r.Context(), user(r).ID, language, []domain.StudyItem{item}, h.now()); err != nil {
		fail(w, err)
		return
	}
	headword, partOfSpeech := studyDiscardName(language, item)
	notice := fmt.Sprintf("Marked %s (%s) known everywhere in %s.", headword, partOfSpeech, englishLanguageName(language))
	bookActionRedirect(w, r, "", "message", notice)
}

// unmarkStudyKnown records the learner's Unmark on one word of a Book's Words
// in this book list (ADR 0206 §5, §7). It accepts the same word key and
// refusals as Mark as known: exactly one word, and an empty lemma, empty UPOS or
// Idiom is a bad request. Unmarking ends the hold, moving a studied word's due
// date later by the time it was held, and redirects back to the list with a
// notice that Study can offer the word again.
func (h *Handler) unmarkStudyKnown(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	item, ok := studyKnownMarkRequestWord(w, r, language)
	if !ok {
		return
	}
	if _, err := h.services.Store.Study.UnmarkStudyWords(r.Context(), user(r).ID, language, []domain.StudyItem{item}, h.now()); err != nil {
		fail(w, err)
		return
	}
	headword, partOfSpeech := studyDiscardName(language, item)
	notice := fmt.Sprintf("Unmarked %s (%s); Study can offer it again.", headword, partOfSpeech)
	bookActionRedirect(w, r, "", "message", notice)
}

// studyKnownMarkRequestWord reads the one word a Mark as known or Unmark form
// posts. A malformed form, a missing or repeated word, or a malformed word key
// is a bad request.
func studyKnownMarkRequestWord(w http.ResponseWriter, r *http.Request, language string) (domain.StudyItem, bool) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return domain.StudyItem{}, false
	}
	words := r.Form["word"]
	if len(words) != 1 {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return domain.StudyItem{}, false
	}
	item, ok := studyKnownMarkWord(language, words[0])
	if !ok {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return domain.StudyItem{}, false
	}
	return item, true
}

// studyKnownMarkWord reads a Browse row key (UPOS:lemma[:discriminator]) as a
// word identity. A missing separator, an empty UPOS (an Idiom has none), or an
// empty lemma is refused. The discriminator may contain colons.
func studyKnownMarkWord(language, key string) (domain.StudyItem, bool) {
	upos, rest, ok := strings.Cut(key, ":")
	if !ok || upos == "" || rest == "" {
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
