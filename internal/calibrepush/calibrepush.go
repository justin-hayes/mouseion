// Package calibrepush is the server side of a push from Calibre: it accepts a
// multipart request carrying a book's metadata and EPUB, keeps the EPUB as a
// Library file, creates the To Read Book, and submits its preparation
// (ADR 0144).
package calibrepush

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/bookcover"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

const (
	// MaxEPUBBytes is the largest EPUB a push accepts, as for a Catalog file.
	MaxEPUBBytes = int64(512 << 20)
	// maxMetadataBytes bounds the JSON metadata part on its own.
	maxMetadataBytes = int64(1 << 20)
	// maxCoverBytes is the most a cover image may be before normalization, as
	// for a Catalog cover (ADR 0077: 8 MiB); a larger cover is dropped.
	maxCoverBytes = int64(8 << 20)
	// maxBodyMargin is added to the EPUB limit to bound the whole body: room
	// for the metadata and a cover at their limits, so a cover within its
	// limit never trips the body bound.
	maxBodyMargin = maxMetadataBytes + maxCoverBytes + 1<<20
	epubMimetype  = "application/epub+zip"

	// authorSeparator joins Calibre's authors into the Book's author display value.
	authorSeparator = " & "
)

// Refusal codes a push answers with, each creating nothing (ADR 0144).
const (
	reasonFileTooLarge     = "file_too_large"
	reasonNotEPUB          = "not_epub"
	reasonAmbiguousBook    = "ambiguous_book"
	reasonLanguageMissing  = "language_missing"
	reasonLanguageMultiple = "language_multiple"
	reasonLanguageEnglish  = "language_english"
	reasonLanguageNotReady = "language_not_ready"
	reasonLanguageUnknown  = "language_unknown"
	// reasonLanguageChangedCurrent refuses a push that would change the language
	// of the Book the learner is currently reading.
	reasonLanguageChangedCurrent = "language_changed_current"
)

var calibreUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Store is the persistence a push needs; *persistence.PostgresStore implements it.
type Store interface {
	PushCalibreBook(context.Context, domain.CalibrePushBook) (domain.CalibrePushResult, error)
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	// LibraryFileReferenced reports whether any Library file row names the SHA-256.
	LibraryFileReferenced(context.Context, string) (bool, error)
}

// Preparer submits a Book's preparation: the reading-intent seam.
type Preparer interface {
	Prepare(context.Context, string, domain.MyBook) readingintent.Submission
}

// Service accepts pushes.
type Service struct {
	Store        Store
	Preparation  Preparer
	Capabilities analyzer.CapabilityProvider
	Files        libraryfile.Dir
	// TempDir is where the pushed EPUB streams before it is accepted. Empty
	// uses the system temporary directory.
	TempDir string
	// MaxEPUBBytes overrides the EPUB size limit; zero keeps MaxEPUBBytes.
	MaxEPUBBytes int64
}

func (s *Service) epubLimit() int64 {
	if s.MaxEPUBBytes > 0 {
		return s.MaxEPUBBytes
	}
	return MaxEPUBBytes
}

type metadata struct {
	UUID          string   `json:"uuid"`
	Title         string   `json:"title"`
	Authors       []string `json:"authors"`
	Languages     []string `json:"languages"`
	AsRead        bool     `json:"as_read"`
	PluginVersion string   `json:"plugin_version"`
}

type pushed struct {
	path           string
	sha256         string
	documentDigest string
	size           int64
}

type answer struct {
	Result string `json:"result,omitempty"`
	BookID string `json:"book_id,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ServeHTTP handles POST /calibre/v1/books. The caller wraps it in
// webauth.RequireCalibre.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	identity, ok := webauth.CalibreFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, answer{Error: "unauthorized"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.epubLimit()+maxBodyMargin)
	meta, file, cover, status, refusal := s.receive(r)
	if file.path != "" {
		defer removeQuietly(file.path)
	}
	switch {
	case refusal != "":
		if refusal == reasonFileTooLarge {
			drain(r)
		}
		respond(w, http.StatusUnprocessableEntity, answer{Reason: refusal})
		return
	case status != 0:
		respond(w, status, answer{Error: "bad request"})
		return
	}
	language, refusal, err := s.language(r.Context(), meta.Languages)
	switch {
	case err != nil:
		log.Printf("calibre push: language readiness: %v", err)
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return
	case refusal != "":
		respond(w, http.StatusUnprocessableEntity, answer{Reason: refusal})
		return
	}
	result, alreadyKept, err := s.keepAndRecord(r.Context(), identity, meta, language, file, cover)
	switch {
	case errors.Is(err, errKeepFile):
		log.Printf("calibre push: keep Library file: %v", err)
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return
	case err != nil && !alreadyKept:
		s.discardUnreferenced(context.WithoutCancel(r.Context()), file.sha256)
	}
	switch {
	case errors.Is(err, domain.ErrCalibreBookAmbiguous):
		respond(w, http.StatusUnprocessableEntity, answer{Reason: reasonAmbiguousBook})
		return
	case errors.Is(err, domain.ErrCalibreLanguageChangedCurrent):
		respond(w, http.StatusUnprocessableEntity, answer{Reason: reasonLanguageChangedCurrent})
		return
	}
	if err != nil {
		log.Printf("calibre push: create Book: %v", err)
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return
	}
	detached := context.WithoutCancel(r.Context())
	if result.SupersededSHA256 != "" {
		s.discardUnreferenced(detached, result.SupersededSHA256)
	}
	// A new Book needs preparation, a Book with a new file does too, and so does
	// a restored one whose earlier preparation never finished. Any other repeat
	// push of its own file creates no content revision and no job.
	if result.Outcome == domain.CalibrePushAdded || result.Outcome == domain.CalibrePushNewFile || result.Restored {
		s.prepare(detached, identity.OwnerID, result.BookID, result.Restored, result.Outcome != domain.CalibrePushRestored)
	}
	respond(w, http.StatusOK, answer{Result: string(result.Outcome), BookID: result.BookID})
}

var errKeepFile = errors.New("keep Library file")

// keepAndRecord keeps the pushed file and records the push that references it.
// Deletions of Library files wait until the row is committed, so a file another
// push found already kept is never removed before this push references it.
func (s *Service) keepAndRecord(ctx context.Context, identity auth.CalibreIdentity, meta metadata, language string, file pushed, cover *domain.PushedCover) (result domain.CalibrePushResult, alreadyKept bool, err error) {
	defer s.Files.HoldForPush()()
	alreadyKept = s.Files.Has(file.sha256)
	if err := s.Files.Keep(file.path, file.sha256); err != nil {
		return result, alreadyKept, errors.Join(errKeepFile, err)
	}
	result, err = s.Store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID:          identity.OwnerID,
		CalibreLibraryID: identity.Library.ID,
		CalibreUUID:      strings.ToLower(meta.UUID),
		Title:            strings.TrimSpace(meta.Title),
		Author:           strings.Join(meta.Authors, authorSeparator),
		Language:         language,
		AsRead:           meta.AsRead,
		Cover:            cover,
		File:             domain.LibraryFile{SHA256: file.sha256, DocumentDigest: file.documentDigest, Size: file.size},
	})
	return result, alreadyKept, err
}

// discardUnreferenced removes a Library file this push placed or replaced
// unless a Library file row (another Book, or another learner's, since files
// are shared by SHA-256) references it. The check and the removal wait for any
// push in flight, so they cannot race an identical concurrent push.
func (s *Service) discardUnreferenced(ctx context.Context, sha256 string) {
	if err := s.Files.RemoveUnreferenced(ctx, sha256, s.Store.LibraryFileReferenced); err != nil {
		log.Printf("calibre push: discard Library file: %v", err)
	}
}

// received is what the multipart body held.
type received struct {
	meta     metadata
	haveMeta bool
	file     pushed
	cover    *domain.PushedCover
	// coverSeen is set by the first cover part; a repeated part is ignored.
	coverSeen bool
}

// receive reads the multipart body: the metadata part first, then the EPUB
// streamed to a temporary file, and the optional cover, which is normalized
// and dropped when unusable. It returns an HTTP status for a malformed request
// or a refusal reason; the returned file names a temporary file the caller
// removes.
func (s *Service) receive(r *http.Request) (meta metadata, file pushed, cover *domain.PushedCover, status int, refusal string) {
	reader, err := r.MultipartReader()
	if err != nil {
		return meta, file, nil, http.StatusBadRequest, ""
	}
	var got received
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil {
			status, err = s.readPart(part, &got)
		}
		if err != nil {
			return got.meta, got.file, nil, bodyErrorStatus(err), bodyErrorRefusal(err)
		}
		if status != 0 {
			return got.meta, got.file, nil, status, ""
		}
	}
	if !got.haveMeta || got.file.path == "" {
		return got.meta, got.file, nil, http.StatusBadRequest, ""
	}
	return got.meta, got.file, got.cover, 0, checkEPUB(got.file.path)
}

// readPart takes one part into got. A non-zero status rejects the request; an
// error is a failed read of the body.
func (s *Service) readPart(part *multipart.Part, got *received) (status int, err error) {
	switch part.FormName() {
	case "metadata":
		if got.haveMeta {
			return http.StatusBadRequest, nil
		}
		got.haveMeta = true
		got.meta, status = readMetadata(part)
		return status, nil
	case "epub":
		if !got.haveMeta || got.file.path != "" {
			return http.StatusBadRequest, nil
		}
		got.file, err = s.stream(part)
		return 0, err
	case "cover":
		if got.coverSeen {
			_, err = io.Copy(io.Discard, part)
			return 0, err
		}
		got.coverSeen = true
		got.cover, err = readCover(part)
		return 0, err
	default:
		_, err = io.Copy(io.Discard, part)
		return 0, err
	}
}

// readCover reads and normalizes the cover part under the Catalog cover bounds
// (ADR 0077, ADR 0130). An oversize, undecodable or unsupported image yields
// nil: the push still succeeds without a cover. A failed read of the body is
// an error.
func readCover(part *multipart.Part) (cover *domain.PushedCover, err error) {
	raw, err := io.ReadAll(io.LimitReader(part, maxCoverBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > maxCoverBytes {
		_, err = io.Copy(io.Discard, part)
		return nil, err
	}
	// An unusable image is dropped, not a failed push: cover stays nil.
	if normalized, mediaType, width, height, contentHash, normalizeErr := bookcover.Normalize(raw); normalizeErr == nil {
		cover = &domain.PushedCover{MediaType: mediaType, ContentHash: contentHash, Bytes: normalized, Width: width, Height: height}
	}
	return cover, nil
}

var errFileTooLarge = errors.New("calibrepush: EPUB over the size limit")

func bodyErrorStatus(err error) int {
	if bodyErrorRefusal(err) != "" {
		return 0
	}
	return http.StatusBadRequest
}

func bodyErrorRefusal(err error) string {
	var tooLarge *http.MaxBytesError
	if errors.Is(err, errFileTooLarge) || errors.As(err, &tooLarge) {
		return reasonFileTooLarge
	}
	return ""
}

func readMetadata(part *multipart.Part) (metadata, int) {
	var meta metadata
	body, err := io.ReadAll(io.LimitReader(part, maxMetadataBytes+1))
	if err != nil || int64(len(body)) > maxMetadataBytes {
		return meta, http.StatusBadRequest
	}
	if err := json.Unmarshal(body, &meta); err != nil {
		return meta, http.StatusBadRequest
	}
	if !calibreUUID.MatchString(meta.UUID) || strings.TrimSpace(meta.Title) == "" {
		return meta, http.StatusBadRequest
	}
	return meta, 0
}

// stream writes the EPUB part to a temporary file, hashing it as it goes. The
// returned file names the temporary file even on error, so the caller removes it.
func (s *Service) stream(part *multipart.Part) (file pushed, err error) {
	limit := s.epubLimit()
	out, err := os.CreateTemp(s.TempDir, "calibre-push-*.epub")
	if err != nil {
		return file, err
	}
	file.path = out.Name()
	sum, partial := sha256.New(), download.NewPartialMD5()
	written, copyErr := io.Copy(io.MultiWriter(out, sum, partial), io.LimitReader(part, limit+1))
	if closeErr := out.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return file, copyErr
	}
	if written > limit {
		return file, errFileTooLarge
	}
	file.sha256 = hex.EncodeToString(sum.Sum(nil))
	file.documentDigest = partial.Sum()
	file.size = written
	return file, nil
}

// checkEPUB is the cheap check at push: a ZIP whose first entry is `mimetype`
// holding application/epub+zip. Anything deeper is the import's job.
func checkEPUB(path string) string {
	if ok, err := firstEntryIsMimetype(path); err != nil || !ok {
		return reasonNotEPUB
	}
	return ""
}

func firstEntryIsMimetype(path string) (ok bool, err error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, archive.Close()) }()
	if len(archive.File) == 0 || archive.File[0].Name != "mimetype" {
		return false, nil
	}
	entry, err := archive.File[0].Open()
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, entry.Close()) }()
	body, err := io.ReadAll(io.LimitReader(entry, int64(len(epubMimetype))+1))
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(body)) == epubMimetype, nil
}

// language maps the pushed ISO 639-2 codes to the Book language and checks it
// is non-English and ready for analysis.
func (s *Service) language(ctx context.Context, codes []string) (language, refusal string, err error) {
	switch len(codes) {
	case 0:
		return "", reasonLanguageMissing, nil
	case 1:
	default:
		return "", reasonLanguageMultiple, nil
	}
	language, ok := languageForCode(codes[0])
	switch {
	case !ok:
		return "", reasonLanguageUnknown, nil
	case language == "en":
		return "", reasonLanguageEnglish, nil
	}
	capabilities, err := s.Capabilities.GetCapabilities(ctx)
	if err != nil {
		return "", "", err
	}
	if capability, found := capabilities.Language(language); !found || !capability.Ready {
		return "", reasonLanguageNotReady, nil
	}
	return language, "", nil
}

// prepare submits the Book's preparation through the reading-intent seam. With
// onlyUnprepared, a Book that already has a source is left alone unless a new
// file is waiting; with sameFile (the restoring push brought no new file), a
// prepared Book is left alone whatever waits. The push is already accepted; a
// submission that could not start is logged and recovered with Retry on the
// Book in Reading.
func (s *Service) prepare(ctx context.Context, owner, bookID string, onlyUnprepared, sameFile bool) {
	book, err := s.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		log.Printf("calibre push: load Book owner=%s book=%s: %s", strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
		return
	}
	if onlyUnprepared && book.Acquired != nil && (sameFile || !book.HasPendingLibraryFile) {
		return
	}
	if submission := s.Preparation.Prepare(ctx, owner, book); submission.Kind != readingintent.SubmissionQueued {
		log.Printf("calibre push: preparation not queued owner=%s book=%s kind=%d", strconv.Quote(owner), strconv.Quote(bookID), submission.Kind)
	}
}

// drain discards the rest of the request body, up to the body bound, so a
// client still sending the refused file reads the answer instead of a reset
// connection.
func drain(r *http.Request) {
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		log.Printf("calibre push: discard the refused upload: %v", err)
	}
}

func respond(w http.ResponseWriter, status int, body answer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("calibre push: write response: %v", err)
	}
}

func removeQuietly(path string) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("calibre push: remove temporary file: %v", err)
	}
}
