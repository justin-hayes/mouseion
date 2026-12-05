package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// DocumentUnlinkStore lists the learner's confirmed Document links and
// unlinks one.
type DocumentUnlinkStore interface {
	// ListConfirmedDocumentLinks lists the owner's confirmed Document links,
	// oldest link first.
	ListConfirmedDocumentLinks(ctx context.Context, owner string) ([]domain.ConfirmedDocumentLink, error)
	// UnlinkDocument deletes the owner's confirmed link of the digest to the
	// Book and the Book's progress_sync reports of that digest. An automatic
	// link, an unknown link and another owner's link are domain.ErrNotFound.
	UnlinkDocument(ctx context.Context, owner, bookID, digest string) error
}

const (
	documentUnlinkedNotice    = "Document unlinked. Its positions were removed from the Book, and it is listed under Unlinked documents again."
	documentUnlinkedNoticeKey = "unlinked"
)

// unlinkDocumentURL is where a confirmed Document link's Unlink form posts.
// unlinkDocumentConfirmation and dismissDocumentConfirmation say what changes,
// what remains and whether the action can be undone (doc/design/components.md,
// Confirmation).
const (
	unlinkDocumentConfirmation  = "This removes the positions that came through the link from the Book and lists the document under Unlinked documents again. The Book and its other positions remain. You can undo it by linking the document again, which restores only its latest position."
	dismissDocumentConfirmation = "This hides the document from Devices for good. KOReader keeps syncing it, but its positions never reach a Book and it is never listed again. The Books and positions you have stay. This cannot be undone."
)

func unlinkDocumentURL(bookID, digest string) string {
	return "/library/books/" + url.PathEscape(bookID) + "/links/" + url.PathEscape(digest) + "/unlink"
}

// unlinkDocument unlinks a confirmed Document link and removes the positions
// that came through it. An automatic link, an unknown one and another
// learner's are not found. The form returns to the Book's detail page when it
// came from there (return_to names it) and to Devices otherwise, so return_to
// is never an open redirect.
func (h *Handler) unlinkDocument(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	bookID := r.PathValue("id")
	err := h.services.Store.DocumentUnlinks.UnlinkDocument(r.Context(), user(r).ID, bookID, r.PathValue("digest"))
	switch {
	case errors.Is(err, domain.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		fail(w, err)
	case r.FormValue("return_to") == bookDetailURL(bookID):
		redirect(w, r, bookDetailURL(bookID)+"?"+url.Values{"message": {documentUnlinkedNotice}}.Encode())
	default:
		redirect(w, r, documentsBackURL(r.FormValue("documents"), url.Values{"notice": {documentUnlinkedNoticeKey}}))
	}
}

// ConfirmedLinksView is the confirmed links section of the Devices page.
type ConfirmedLinksView struct {
	Rows []ConfirmedLinkRow
}

// ConfirmedLinkRow is one confirmed Document link as the Devices page shows it.
type ConfirmedLinkRow struct {
	Digest, ShortDigest, BookID, BookTitle, DeviceName string
	LastPushAt                                         time.Time
	Age                                                string
}

func confirmedLinkBookTitle(row ConfirmedLinkRow) string {
	if row.BookTitle == "" {
		return "A Book"
	}
	return row.BookTitle
}

func (h *Handler) loadConfirmedLinks(r *http.Request, owner string) (ConfirmedLinksView, error) {
	links, err := h.services.Store.DocumentUnlinks.ListConfirmedDocumentLinks(r.Context(), owner)
	if err != nil {
		return ConfirmedLinksView{}, err
	}
	now := h.now()
	view := ConfirmedLinksView{Rows: make([]ConfirmedLinkRow, len(links))}
	for i, link := range links {
		view.Rows[i] = ConfirmedLinkRow{
			Digest: link.Digest, ShortDigest: shortDigest(link.Digest), BookID: link.BookID, BookTitle: link.BookTitle,
			DeviceName: link.DeviceName, LastPushAt: link.LastPushAt,
		}
		if !link.LastPushAt.IsZero() {
			view.Rows[i].Age = positionAge(link.LastPushAt, now)
		}
	}
	return view, nil
}
