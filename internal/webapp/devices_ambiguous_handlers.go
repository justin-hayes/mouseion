package webapp

import "net/http"

// resolveAmbiguousDocument links the learner's ambiguous document to the Book
// they chose. Only a learner's choice links it, and only to a Book that carries
// the digest: any other Book, another learner's Book and a digest that is not
// ambiguous are not found; a linked digest is refused with its reason.
func (h *Handler) resolveAmbiguousDocument(w http.ResponseWriter, r *http.Request) {
	h.linkChosenBook(w, r, h.services.Store.AmbiguousDocuments.ResolveAmbiguousDocument)
}

// loadAmbiguousDocuments fills the ambiguous documents section.
func (h *Handler) loadAmbiguousDocuments(r *http.Request, owner string) (AmbiguousDocumentsView, error) {
	documents, err := h.services.Store.AmbiguousDocuments.ListAmbiguousDocuments(r.Context(), owner)
	if err != nil || len(documents) == 0 {
		return AmbiguousDocumentsView{}, err
	}
	return ambiguousDocumentsView(documents, h.now()), nil
}
