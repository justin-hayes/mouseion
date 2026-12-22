package webapp

import (
	"context"
	"net/http"
)

// corpusHeldPage serves /{language}/corpus/held, the Discarded and Marked known
// page (ADR 0208 §4): the language's complete held lists with their actions.
func (h *Handler) corpusHeldPage(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	queryCtx, cancel := context.WithTimeout(r.Context(), h.interactiveReadTimeout())
	defer cancel()
	language, _ := activeStudyLanguageForContext(r.Context())
	discards, knownMarks := h.corpusHeldLists(r, queryCtx, u.ID, language)
	render(w, r, CorpusHeldPageView(u, h.csrf(w, r), language, discards, knownMarks))
}
