package webapp

import (
	"net/http"
	"slices"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// resolveAmbiguousDocument links the learner's ambiguous document to the Book
// they chose. Only a learner's choice links it. A digest several Books carry
// links only to one of them; a digest statistics report under several titles
// links to any Book in their Reading. Any other Book, another learner's Book
// and a digest that is not ambiguous are not found; a linked digest is refused
// with its reason.
func (h *Handler) resolveAmbiguousDocument(w http.ResponseWriter, r *http.Request) {
	h.linkChosenBook(w, r, h.services.Store.AmbiguousDocuments.ResolveAmbiguousDocument)
}

// loadAmbiguousDocuments fills the ambiguous documents section.
func (h *Handler) loadAmbiguousDocuments(r *http.Request, owner string) (AmbiguousDocumentsView, error) {
	documents, err := h.services.Store.AmbiguousDocuments.ListAmbiguousDocuments(r.Context(), owner)
	if err != nil || len(documents) == 0 {
		return AmbiguousDocumentsView{}, err
	}
	var books []domain.MyBook
	if slices.ContainsFunc(documents, func(document domain.AmbiguousDocument) bool { return document.TitleAmbiguous }) {
		if books, err = h.services.Store.Reading.ListMyBooksWithEvidence(r.Context(), owner); err != nil {
			return AmbiguousDocumentsView{}, err
		}
	}
	return ambiguousDocumentsView(documents, books, h.now()), nil
}
