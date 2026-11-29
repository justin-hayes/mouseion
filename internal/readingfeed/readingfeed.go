// Package readingfeed serves the Reading feed: an OPDS 1.2 catalog of the
// learner's Reading Books that have a Library file, and those files, for
// KOReader on a Device (ADR 0144). It sits behind webauth.NewOPDS, which puts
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
	rootPath   = webauth.OPDSPrefix
	toReadPath = webauth.OPDSPrefix + "/to-read"
	readPath   = webauth.OPDSPrefix + "/read"
)

// Store is what the feed reads.
type Store interface {
	ListToReadFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error)
	ListReadFeedBooks(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error)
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
	mux.HandleFunc("GET "+toReadPath, h.toRead)
	mux.HandleFunc("GET "+readPath, h.read)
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

func (h *Handler) root(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.owner(w, r); !ok {
		return
	}
	feed := newFeed("urn:mouseion:reading-feed", "Mouseion", h.now(), navigationKind, rootPath)
	feed.Links = append(feed.Links, link{Rel: "up", Href: rootPath, Type: navigationType})
	feed.Entries = []entry{{
		ID: "urn:mouseion:reading-feed:to-read", Title: "To Read", Updated: formatTime(h.now()),
		Content: &text{Type: "text", Value: "Books to read with a file"},
		Links:   []link{{Rel: "subsection", Href: toReadPath, Type: acquisitionType}},
	}, {
		ID: "urn:mouseion:reading-feed:read", Title: "Read", Updated: formatTime(h.now()),
		Content: &text{Type: "text", Value: "Books you have read, with a file"},
		Links:   []link{{Rel: "subsection", Href: readPath, Type: acquisitionType}},
	}}
	writeFeed(w, navigationType, feed)
}

func (h *Handler) toRead(w http.ResponseWriter, r *http.Request) {
	h.acquisition(w, r, "to-read", "To Read", toReadPath, h.store.ListToReadFeedBooks)
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	h.acquisition(w, r, "read", "Read", readPath, h.store.ListReadFeedBooks)
}

type lister func(ctx context.Context, owner string, offset, limit int) ([]domain.ReadingFeedBook, error)

// acquisition serves one page of a Reading feed section at path.
func (h *Handler) acquisition(w http.ResponseWriter, r *http.Request, slug, title, path string, list lister) {
	owner, ok := h.owner(w, r)
	if !ok {
		return
	}
	page, ok := pageNumber(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	books, err := list(r.Context(), owner, (page-1)*PageSize, PageSize+1)
	if err != nil {
		log.Printf("opds: list %s: %v", slug, err)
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
	feed := newFeed("urn:mouseion:reading-feed:"+slug, title, newest(books, h.now()), acquisitionKind, pageHref(path, page))
	feed.Links = append(feed.Links, link{Rel: "up", Href: rootPath, Type: navigationType})
	if page > 1 {
		feed.Links = append(feed.Links, link{Rel: "previous", Href: pageHref(path, page-1), Type: acquisitionType})
	}
	if hasNext {
		feed.Links = append(feed.Links, link{Rel: "next", Href: pageHref(path, page+1), Type: acquisitionType})
	}
	for _, b := range books {
		feed.Entries = append(feed.Entries, bookEntry(b))
	}
	writeFeed(w, acquisitionType, feed)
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
	if errors.Is(err, persistence.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("opds: get library file: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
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
