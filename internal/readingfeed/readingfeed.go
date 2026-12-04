// Package readingfeed serves the Reading feed: an OPDS 1.2 catalog of the
// learner's Reading Books that have a Library file, and those files, for
// KOReader on a Device (ADR 0144). It sits behind webauth.RequireDeviceBasic, which puts
// the owner in the request context.
package readingfeed

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

// PageSize is how many Books one acquisition page lists.
const PageSize = 50

const maxPage = 100000 // keeps the offset within an int32

const (
	rootPath = webauth.OPDSPrefix
	// The retired To Read and Read sections, kept only to redirect a catalog
	// that was added at one of their addresses.
	toReadPath = webauth.OPDSPrefix + "/to-read"
	readPath   = webauth.OPDSPrefix + "/read"
)

// Store is what the feed reads.
type Store interface {
	ListReadingFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error)
	// ReadingProjection is the reading state projection the feed labels each
	// Book from (ADR 0153).
	ReadingProjection(ctx context.Context, owner string) (domain.ReadingProjection, error)
	GetCurrentLibraryFile(ctx context.Context, owner, bookID string) (domain.ReadingFeedFile, error)
	GetActiveBookCoverResource(ctx context.Context, owner, bookID string) (domain.BookCoverResource, error)
}

// Files locates a Library file on the volume by its SHA-256.
type Files interface {
	Path(sha256 string) (string, error)
}

// Handler serves the feed routes.
type Handler struct {
	store Store
	files Files
	now   func() time.Time
}

// New returns the feed handler. It serves the full /opds paths, so mount it
// without stripping the prefix.
func New(store Store, files Files) http.Handler {
	return newHandler(store, files, time.Now)
}

func newHandler(store Store, files Files, now func() time.Time) http.Handler {
	h := &Handler{store: store, files: files, now: now}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+rootPath, h.root)
	mux.HandleFunc("GET "+rootPath+"/{$}", h.root)
	mux.HandleFunc("GET "+toReadPath, redirectToRoot)
	mux.HandleFunc("GET "+readPath, redirectToRoot)
	mux.HandleFunc("GET "+rootPath+"/books/{id}/file", h.file)
	mux.HandleFunc("GET "+rootPath+"/books/{id}/cover", h.cover)
	// Anything else, whatever its method, is outside the feed.
	mux.Handle(rootPath+"/", http.NotFoundHandler())
	return mux
}

func (h *Handler) owner(w http.ResponseWriter, r *http.Request) (string, bool) {
	device, ok := webauth.DeviceFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return "", false
	}
	return device.OwnerID, true
}

// redirectToRoot sends a retired section address, with or without ?page=, to
// the one list. It runs behind RequireDeviceBasic, so only a Device sees it.
func redirectToRoot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, rootPath, http.StatusMovedPermanently)
}

// root serves one page of the whole Reading feed as an acquisition feed.
func (h *Handler) root(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	page, ok := pageNumber(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	books, err := h.store.ListReadingFeedBooks(r.Context(), owner, (page-1)*PageSize, PageSize+1)
	if err != nil {
		log.Printf("opds: list reading feed: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	hasNext := len(books) > PageSize
	if hasNext {
		books = books[:PageSize]
	}
	if page > 1 && len(books) == 0 {
		http.NotFound(w, r)
		return
	}
	projection, err := h.store.ReadingProjection(r.Context(), owner)
	if err != nil {
		log.Printf("opds: load reading state projection: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	labels := readingFeedLabels(projection)
	feed := newFeed("urn:mouseion:reading-feed", "Mouseion", newest(books, h.now()), pageHref(rootPath, page))
	feed.Links = append(feed.Links, link{Rel: "up", Href: rootPath, Type: acquisitionType})
	if page > 1 {
		feed.Links = append(feed.Links, link{Rel: "previous", Href: pageHref(rootPath, page-1), Type: acquisitionType})
	}
	if hasNext {
		feed.Links = append(feed.Links, link{Rel: "next", Href: pageHref(rootPath, page+1), Type: acquisitionType})
	}
	for _, b := range labelledFeedBooks(books, labels) {
		feed.Entries = append(feed.Entries, bookEntry(b))
	}
	writeFeed(w, acquisitionType, feed)
}

// readingFeedLabels names each Book in Reading by its bucket, except that the
// one Current reading across all study languages keeps the name learners know
// it by. A Book the projection does not know gets no label.
func readingFeedLabels(projection domain.ReadingProjection) map[string]string {
	labels := make(map[string]string, len(projection.Books))
	for _, book := range projection.Books {
		labels[book.BookID] = book.Bucket.Label()
	}
	if current := projection.CurrentAcrossLanguages; current != nil {
		labels[current.BookID] = "Currently reading"
	}
	return labels
}

// labelledFeedBooks keeps the Books the projection knows and labels each with
// its bucket. A Book removed between the feed read and the projection read is
// absent from the projection, so it adds no unlabelled entry.
func labelledFeedBooks(books []domain.ReadingFeedBook, labels map[string]string) []domain.ReadingFeedBook {
	labelled := make([]domain.ReadingFeedBook, 0, len(books))
	for _, b := range books {
		label, ok := labels[b.ID]
		if !ok {
			continue
		}
		b.Status = label
		labelled = append(labelled, b)
	}
	return labelled
}

// pageNumber reads ?page=, which defaults to 1; anything else that is not a
// positive integer is not a page of the feed.
func pageNumber(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("page")
	if raw == "" {
		return 1, true
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil && n >= 1 && n <= maxPage
}

// newest is the latest update among the Books, or fallback for an empty page.
func newest(books []domain.ReadingFeedBook, fallback time.Time) time.Time {
	if len(books) == 0 {
		return fallback
	}
	latest := books[0].UpdatedAt
	for _, b := range books[1:] {
		if b.UpdatedAt.After(latest) {
			latest = b.UpdatedAt
		}
	}
	return latest
}

func pageHref(path string, page int) string {
	if page == 1 {
		return path
	}
	return path + "?page=" + strconv.Itoa(page)
}

func fileHref(bookID string) string { return rootPath + "/books/" + bookID + "/file" }

func coverHref(bookID string) string { return rootPath + "/books/" + bookID + "/cover" }

// cover serves the Book's cover for exactly the Books the file route serves:
// the feed's membership check runs first, so a Book outside the feed is a 404
// here whatever its cover. The cover read repeats the active-membership test
// in its own query, so a removal cannot race it.
func (h *Handler) cover(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := h.store.GetCurrentLibraryFile(r.Context(), owner, id); err != nil {
		h.notFoundOrFail(w, r, "get library file", err)
		return
	}
	cover, err := h.store.GetActiveBookCoverResource(r.Context(), owner, id)
	if err != nil {
		h.notFoundOrFail(w, r, "get cover", err)
		return
	}
	etag := `"` + strings.ReplaceAll(cover.ContentHash, `"`, "") + `"`
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Type", cover.MediaType)
	http.ServeContent(w, r, "cover", time.Time{}, bytes.NewReader(cover.Bytes))
}

func (h *Handler) notFoundOrFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, persistence.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	log.Printf("opds: %s: %v", what, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func (h *Handler) file(w http.ResponseWriter, r *http.Request) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	file, err := h.store.GetCurrentLibraryFile(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		h.notFoundOrFail(w, r, "get library file", err)
		return
	}
	f, err := h.open(file.SHA256)
	if err != nil {
		// The row is current but the volume lacks the file; the feed lists it
		// without checking, so the route owns the answer.
		log.Printf("opds: open library file %s: %v", file.SHA256, err)
		http.NotFound(w, r)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			log.Printf("opds: close library file: %v", err)
		}
	}()
	w.Header().Set("Content-Type", epubType)
	w.Header().Set("Content-Disposition", contentDisposition(downloadName(file.Author, file.Title)))
	w.Header().Set("ETag", `"`+file.SHA256+`"`)
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, "", time.Time{}, f)
}

func (h *Handler) open(sha256 string) (*os.File, error) {
	path, err := h.files.Path(sha256)
	if err != nil {
		return nil, err
	}
	return os.Open(path) //nolint:gosec // the path is built from a validated hex SHA-256 under the Library file directory
}

// downloadName is "Author - Title.epub" with every character a filesystem or a
// header could trip on removed, kept to a sensible length.
func downloadName(author, title string) string {
	name := clean(title)
	if a := clean(author); a != "" {
		name = a + " - " + name
	}
	if name == "" {
		name = "book"
	}
	runes := []rune(name)
	if len(runes) > maxNameRunes {
		name = strings.TrimSpace(string(runes[:maxNameRunes]))
	}
	return name + ".epub"
}

const maxNameRunes = 150

// contentDisposition names the download with a plain ASCII filename for simple
// clients and the full UTF-8 name (RFC 6266) for the rest. The name holds no
// quote or backslash: clean removed them.
func contentDisposition(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r > unicode.MaxASCII {
			return '_'
		}
		return r
	}, name)
	value := `attachment; filename="` + ascii + `"`
	if ascii != name {
		value += "; filename*=UTF-8''" + url.PathEscape(name)
	}
	return value
}

func clean(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Trim(strings.Join(strings.Fields(b.String()), " "), ". ")
}
