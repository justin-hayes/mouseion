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
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return
	}
	words := r.Form["word"]
	if len(words) != 1 {
		http.Error(w, "invalid word", http.StatusBadRequest)
		return
	}
	item, ok := studyKnownMarkWord(language, words[0])
	if !ok {
		http.Error(w, "invalid word", http.StatusBadRequest)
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
