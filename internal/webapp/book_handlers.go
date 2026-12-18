package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/conllu"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (h *Handler) bookCover(w http.ResponseWriter, r *http.Request) {
	bookID := strings.TrimSpace(r.PathValue("id"))
	if bookID == "" {
		http.NotFound(w, r)
		return
	}
	resource, err := h.services.Store.Shell.GetActiveBookCoverResource(r.Context(), user(r).ID, bookID)
	if errors.Is(err, domain.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		if errors.Is(err, domain.ErrObjectRead) {
			// The row exists but its image could not be read from the object
			// store (a missing object or a store outage). Answer 503 so a client
			// does not cache a broken image or receive an empty 200 (ADR 0199 §8).
			log.Printf("mouseion: read cover: %v", err)
			http.Error(w, "cover unavailable", http.StatusServiceUnavailable)
			return
		}
		fail(w, err)
		return
	}
	serveCoverImage(w, r, "book-cover", resource.MediaType, resource.ContentHash, resource.Bytes)
}

func (h *Handler) bookDetail(w http.ResponseWriter, r *http.Request, owner, id string) (domain.MyBook, bool) {
	return h.loadBookDetail(w, r, owner, id, h.services.Store.MyBooks.GetBookDetail)
}

// bookDetailWithChapter is bookDetail for the Book detail page, whose Reading
// position shows the chapter.
func (h *Handler) bookDetailWithChapter(w http.ResponseWriter, r *http.Request, owner, id string) (domain.MyBook, bool) {
	return h.loadBookDetail(w, r, owner, id, h.services.Store.MyBooks.GetBookDetailWithChapter)
}

func (h *Handler) loadBookDetail(w http.ResponseWriter, r *http.Request, owner, id string, get func(context.Context, string, string) (domain.MyBook, error)) (domain.MyBook, bool) {
	if strings.TrimSpace(id) == "" {
		http.NotFound(w, r)
		return domain.MyBook{}, false
	}
	detail, err := get(r.Context(), owner, id)
	if errors.Is(err, domain.ErrNotFound) {
		http.NotFound(w, r)
		return domain.MyBook{}, false
	}
	if err != nil {
		fail(w, err)
		return domain.MyBook{}, false
	}
	return detail, true
}

func (h *Handler) analysisResult(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	detail, ok := h.bookDetail(w, r, u.ID, r.PathValue("id"))
	if !ok {
		return
	}
	if detail.Acquired == nil {
		http.NotFound(w, r)
		return
	}
	book := *detail.Acquired
	if !analysisReadyForReading(book) {
		http.NotFound(w, r)
		return
	}
	runID := r.PathValue("runID")
	if book.AnalysisRunID != runID {
		http.NotFound(w, r)
		return
	}
	h.annotateBookToReadLanguage(r.Context(), u.ID, bookStudyLanguage(detail), &detail)
	if detail.WorkflowBucket() != domain.MyBookBucketToRead {
		http.NotFound(w, r)
		return
	}
	redirect(w, r, readingBookURLForBook(detail))
}

// bookAnalysisExport streams the Book's published analysis as a CoNLL-U
// download. It is offered, and served, only when the Book has a published
// analysis, and only to the learner who owns the Book.
func (h *Handler) bookAnalysisExport(w http.ResponseWriter, r *http.Request) {
	u := user(r)
	detail, ok := h.bookDetail(w, r, u.ID, r.PathValue("id"))
	if !ok {
		return
	}
	if h.services.Store.AnalysisExport == nil || !analysisExportOffered(detail) {
		http.NotFound(w, r)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/plain; charset=utf-8")
	header.Set("Content-Disposition", analysisDownloadDisposition(myBookDisplayTitle(detail)))
	header.Set("Cache-Control", "private, no-cache")
	body := &startedWriter{ResponseWriter: w}
	out := conllu.NewWriter(body)
	err := h.services.Store.AnalysisExport.ExportBookAnalysis(r.Context(), u.ID, detail.Book.ID, out)
	if err == nil {
		err = out.Close()
	}
	if err == nil {
		return
	}
	if body.started {
		// The status is already sent. Aborting the response leaves the client a
		// failed download instead of a complete-looking truncated file.
		log.Printf("mouseion: export analysis of book %s: %v", detail.Book.ID, err)
		panic(http.ErrAbortHandler)
	}
	// Nothing has gone out, so the learner gets a plain error, never a file.
	header.Del("Content-Disposition")
	switch {
	case errors.Is(err, domain.ErrNotFound):
		// The analysis was withdrawn after the offer check.
		http.NotFound(w, r)
	case errors.Is(err, domain.ErrAnalysisExportEmpty):
		http.Error(w, "This Book's analysis has no words to export. Open the Book's Analysis section and update or retry the analysis, then download again.", http.StatusConflict)
	default:
		log.Printf("mouseion: export analysis of book %s: %v", detail.Book.ID, err)
		http.Error(w, "The analysis could not be exported and nothing was downloaded. Try again; if it keeps failing, retry the Book's analysis.", http.StatusInternalServerError)
	}
}

// startedWriter records whether any byte of the response body has gone out,
// which decides between an error response and aborting the download.
type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (s *startedWriter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		s.started = true
	}
	return s.ResponseWriter.Write(p)
}

// analysisExportOffered reports whether the Book has a published analysis to
// download.
func analysisExportOffered(book domain.MyBook) bool {
	return book.Acquired != nil && analysisReadyForReading(*book.Acquired)
}

const maxAnalysisDownloadNameRunes = 150

// analysisDownloadDisposition names the download after the Book, with a plain
// ASCII filename for simple clients and the full UTF-8 name (RFC 6266) for the
// rest.
func analysisDownloadDisposition(title string) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return ' '
		}
		return r
	}, title)), " ")
	if runes := []rune(name); len(runes) > maxAnalysisDownloadNameRunes {
		name = strings.TrimSpace(string(runes[:maxAnalysisDownloadNameRunes]))
	}
	if name == "" {
		name = "book"
	}
	name += ".conllu"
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
