package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Notices and refusals the Devices page shows after linking, keyed by the
// notice or error query value so no free text travels in the URL.
const (
	documentLinkedNotice    = "Document linked. Its position now shows on the Book."
	documentAlreadyLinked   = "That document is already linked to a Book."
	documentNoBookChosen    = "Choose a Book to link the document to."
	documentLinkedNoticeKey = "linked"

	documentDismissedNotice    = "Document dismissed. KOReader keeps syncing it, but it no longer shows here."
	documentDismissedNoticeKey = "dismissed"
)

var devicesRefusalCopy = map[string]string{
	"already-linked": documentAlreadyLinked,
	"no-book":        documentNoBookChosen,
}

// linkUnlinkedDocument links the learner's Unlinked document to the Book they
// chose. A digest nobody pushed, a Book outside their Reading and another
// learner's Book are not found; a linked digest is refused with its reason.
func (h *Handler) linkUnlinkedDocument(w http.ResponseWriter, r *http.Request) {
	h.linkChosenBook(w, r, h.services.Store.UnlinkedDocuments.LinkUnlinkedDocument)
}

// linkChosenBook reads the Book the learner chose, links the digest in the path
// to it with link and answers the way the Devices page expects: not found,
// a refusal or the linked notice.
func (h *Handler) linkChosenBook(w http.ResponseWriter, r *http.Request, link func(ctx context.Context, owner, digest, bookID string) error) {
	if !h.checkCSRF(w, r) {
		return
	}
	bookID := r.FormValue("book_id")
	if bookID == "" {
		redirect(w, r, "/devices?"+url.Values{"error": {"no-book"}}.Encode())
		return
	}
	err := link(r.Context(), user(r).ID, r.PathValue("digest"), bookID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrDocumentAlreadyLinked):
		redirect(w, r, "/devices?"+url.Values{"error": {"already-linked"}}.Encode())
	case err != nil:
		fail(w, err)
	default:
		h.queueLookupResolution(r, user(r).ID, r.PathValue("digest"))
		redirect(w, r, "/devices?"+url.Values{"notice": {documentLinkedNoticeKey}}.Encode())
	}
}

// queueLookupResolution queues the resolution of the Lookups of a digest that was
// just linked. A failure is logged: the link is made, and the next start queues
// what is missing.
func (h *Handler) queueLookupResolution(r *http.Request, owner, digest string) {
	if h.services.LookupResolution == nil {
		return
	}
	if err := h.services.LookupResolution.EnqueueLookupResolution(r.Context(), owner, []string{digest}); err != nil {
		log.Printf("mouseion: queue Lookup resolution after linking a document: %v", err)
	}
}

// loadUnlinkedDocuments fills the Unlinked documents section: the owner's
// Unlinked documents and the Books in their Reading to link them to.
func (h *Handler) loadUnlinkedDocuments(r *http.Request, owner string) (UnlinkedDocumentsView, error) {
	documents, err := h.services.Store.UnlinkedDocuments.ListUnlinkedDocuments(r.Context(), owner)
	if err != nil || len(documents) == 0 {
		return UnlinkedDocumentsView{}, err
	}
	books, err := h.services.Store.Reading.ListMyBooksWithEvidence(r.Context(), owner)
	if err != nil {
		return UnlinkedDocumentsView{}, err
	}
	return unlinkedDocumentsView(documents, books, h.now()), nil
}

// dismissUnlinkedDocument hides the learner's Unlinked document from the list.
// The push keeps updating the stored progress; it just never links. A digest
// nobody pushed, another learner's, a linked one and a dismissed one are not
// found.
func (h *Handler) dismissUnlinkedDocument(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	err := h.services.Store.UnlinkedDocuments.DismissUnlinkedDocument(r.Context(), user(r).ID, r.PathValue("digest"), h.now())
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		fail(w, err)
	default:
		redirect(w, r, "/devices?"+url.Values{"notice": {documentDismissedNoticeKey}}.Encode())
	}
}
