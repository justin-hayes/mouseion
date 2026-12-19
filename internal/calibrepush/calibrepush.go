// Package calibrepush is the server side of a push from Calibre: it accepts a
// multipart request carrying a book's metadata and EPUB, keeps the EPUB as a
// Library file, creates the To Read Book, and submits its preparation
// (ADR 0144).
package calibrepush

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/bookcover"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/webauth"
)

const (
	// MaxEPUBBytes is the largest EPUB a push accepts: the most the server
	// keeps (epub.DefaultRetainedLimit), so no accepted file can later fail as
	// oversize.
	MaxEPUBBytes = epub.DefaultRetainedLimit
	// maxMetadataBytes bounds the JSON metadata part on its own.
	maxMetadataBytes = int64(1 << 20)
	// maxCoverBytes is the most a cover image may be before normalization, as
	// for a Catalog cover (ADR 0077: 8 MiB); a larger cover is dropped.
	maxCoverBytes = int64(8 << 20)
	// maxBodyMargin is added to the EPUB limit to bound the whole body: room
	// for the metadata and a cover at their limits, so a cover within its
	// limit never trips the body bound.
	maxBodyMargin = maxMetadataBytes + maxCoverBytes + 1<<20

	// authorSeparator joins Calibre's authors into the Book's author display value.
	authorSeparator = " & "
)

// Refusal codes a push answers with, each creating nothing (ADR 0144).
const (
	reasonFileTooLarge     = "file_too_large"
	reasonNotEPUB          = "not_epub"
	reasonLanguageMissing  = "language_missing"
	reasonLanguageMultiple = "language_multiple"
	reasonLanguageEnglish  = "language_english"
	reasonLanguageNotReady = "language_not_ready"
	reasonLanguageUnknown  = "language_unknown"
	// reasonMainTextUndeclared refuses a new file with no Main text decision
	// (ADR 0205 §2).
	reasonMainTextUndeclared = "main_text_undeclared"
	// reasonNotExtractable refuses a new file Mouseion cannot extract at all,
	// whatever its confirmation says.
	reasonNotExtractable = "not_extractable"
)

var calibreUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Store is the persistence a push needs; *persistence.PostgresStore implements it.
type Store interface {
	PushCalibreBook(context.Context, domain.CalibrePushBook) (domain.CalibrePushResult, error)
	GetBookDetail(context.Context, string, string) (domain.MyBook, error)
	CurrentPushedLibraryFileSHA256(context.Context, string, string) (string, bool, error)
}

// Preparer submits a Book's preparation: the reading-intent seam.
type Preparer interface {
	Prepare(context.Context, string, domain.MyBook) readingintent.Submission
}

// libraryFileStore is the Library file seam a push writes: it stores the
// uploaded EPUB and returns its SHA-256.
type libraryFileStore interface {
	Put(context.Context, []byte) (string, error)
}

// Service accepts pushes.
type Service struct {
	Store        Store
	Preparation  Preparer
	Capabilities analyzer.CapabilityProvider
	Files        libraryFileStore
	// MaxEPUBBytes overrides the EPUB size limit; zero keeps MaxEPUBBytes.
	MaxEPUBBytes int64
	// Clock supplies the push time when a confirmed push records it.
	Clock func() time.Time
}

func (s *Service) epubLimit() int64 {
	if s.MaxEPUBBytes > 0 {
		return s.MaxEPUBBytes
	}
	return MaxEPUBBytes
}

type metadata struct {
	UUID              string   `json:"uuid"`
	Title             string   `json:"title"`
	Authors           []string `json:"authors"`
	Languages         []string `json:"languages"`
	PluginVersion     string   `json:"plugin_version"`
	MainTextConfirmed bool     `json:"main_text_confirmed"`
}

type pushed struct {
	content        []byte
	documentDigest string
	size           int64
}

type answer struct {
	Result string `json:"result,omitempty"`
	BookID string `json:"book_id,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

type acceptedPush struct {
	identity auth.CalibreIdentity
	meta     metadata
	file     pushed
	cover    *domain.PushedCover
	language string
}

// ServeHTTP handles POST /calibre/v1/books. The caller wraps it in
// webauth.RequireCalibre.
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	accepted, ok := s.acceptRequest(w, r, true)
	if !ok {
		return
	}
	result, refusal, err := s.recordPush(r.Context(), accepted.identity, accepted.meta, accepted.language, accepted.file, accepted.cover)
	switch {
	case err != nil:
		if errors.Is(err, errKeepFile) {
			log.Printf("calibre push: keep Library file: %v", err)
		} else {
			log.Printf("calibre push: record push: %v", err)
		}
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return
	case refusal != "":
		respond(w, http.StatusUnprocessableEntity, answer{Reason: refusal})
		return
	}
	detached := context.WithoutCancel(r.Context())
	// A new Book needs preparation, and a Book with a new file does too. Any
	// other repeat push of its own file creates no content revision and no job.
	if result.Outcome == domain.CalibrePushAdded || result.Outcome == domain.CalibrePushNewFile {
		s.prepare(detached, accepted.identity.OwnerID, result.BookID)
	}
	respond(w, http.StatusOK, answer{Result: string(result.Outcome), BookID: result.BookID})
}

// ServeCheck handles POST /calibre/v1/books/check: the write-free Push check
// (ADR 0205 §7). It applies the push's body limit, container check and language
// checks, ignoring any cover part, then reports the file's Main text decision
// and whether its bytes equal the Book's current Library file without creating
// a Book, keeping a file or submitting a job.
func (s *Service) ServeCheck(w http.ResponseWriter, r *http.Request) {
	accepted, ok := s.acceptRequest(w, r, false)
	if !ok {
		return
	}
	report, err := s.checkPush(r.Context(), accepted.identity.OwnerID, accepted.meta.UUID, accepted.file.content)
	if err != nil {
		log.Printf("calibre check: current Library file: %v", err)
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return
	}
	respond(w, http.StatusOK, report)
}

// acceptRequest applies the request handling the push and the Push check share:
// authentication, the body bound, multipart parsing (keeping or discarding the
// cover), the malformed-request and refusal responses, and the language checks.
// It returns ok=false once it has answered the request itself.
func (s *Service) acceptRequest(w http.ResponseWriter, r *http.Request, keepCover bool) (accepted acceptedPush, ok bool) {
	identity, ok := webauth.CalibreFromContext(r.Context())
	if !ok {
		respond(w, http.StatusUnauthorized, answer{Error: "unauthorized"})
		return acceptedPush{}, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.epubLimit()+maxBodyMargin)
	meta, file, cover, status, refusal := s.receive(r, keepCover)
	switch {
	case refusal != "":
		if refusal == reasonFileTooLarge {
			drain(r)
			respond(w, http.StatusRequestEntityTooLarge, answer{Reason: refusal})
			return acceptedPush{}, false
		}
		respond(w, http.StatusUnprocessableEntity, answer{Reason: refusal})
		return acceptedPush{}, false
	case status != 0:
		respond(w, status, answer{Error: "bad request"})
		return acceptedPush{}, false
	}
	language, refusal, err := s.language(r.Context(), meta.Languages)
	switch {
	case err != nil:
		log.Printf("calibre push: language readiness: %v", err)
		respond(w, http.StatusInternalServerError, answer{Error: "server error"})
		return acceptedPush{}, false
	case refusal != "":
		respond(w, http.StatusUnprocessableEntity, answer{Reason: refusal})
		return acceptedPush{}, false
	}
	return acceptedPush{identity: identity, meta: meta, file: file, cover: cover, language: language}, true
}

// recordPush applies the Main text guard (ADR 0205 §2) and records the push. A
// push whose bytes equal the Book's current Library file relies on the
// same-bytes exemption, which the store revalidates under its write lock; if
// the current file changed first, the file is decided as a new one instead.
func (s *Service) recordPush(ctx context.Context, identity auth.CalibreIdentity, meta metadata, language string, file pushed, cover *domain.PushedCover) (domain.CalibrePushResult, string, error) {
	currentSHA, found, err := s.Store.CurrentPushedLibraryFileSHA256(ctx, identity.OwnerID, strings.ToLower(meta.UUID))
	if err != nil {
		return domain.CalibrePushResult{}, "", err
	}
	if found && currentSHA == sha256Hex(file.content) {
		result, err := s.keepAndRecord(ctx, identity, meta, language, file, cover, nil, true)
		if !errors.Is(err, domain.ErrCurrentLibraryFileChanged) {
			return result, "", err
		}
	}
	confirmedAt, refusal, err := s.mainTextGuard(file.content, meta.MainTextConfirmed)
	if err != nil || refusal != "" {
		return domain.CalibrePushResult{}, refusal, err
	}
	result, err := s.keepAndRecord(ctx, identity, meta, language, file, cover, confirmedAt, false)
	return result, "", err
}

// mainTextGuard decides whether a file that is new for its Book may be pushed
// (ADR 0205 §§1–5): a file Mouseion cannot extract is refused first, whatever
// the confirmation says, and then an extractable file without a Main text
// decision is refused unless confirmed. It returns the refusal reason, or ""
// when the push may proceed, and the confirmation time to record when the file
// was confirmed.
func (s *Service) mainTextGuard(content []byte, confirmed bool) (confirmedAt *time.Time, refusal string, err error) {
	report := epub.CheckPush(content)
	if !report.Extractable {
		return nil, reasonNotExtractable, nil
	}
	if report.MainTextDecision == epub.MainTextDecisionNone && !confirmed {
		return nil, reasonMainTextUndeclared, nil
	}
	if confirmed {
		if s.Clock == nil {
			return nil, "", errors.New("calibrepush: Clock is required to record a Main text confirmation")
		}
		now := s.Clock().UTC()
		return &now, "", nil
	}
	return nil, "", nil
}

// checkPush reports what a push would decide for the file and whether its
// bytes are the Book's current Library file (ADR 0205 §2, §7).
func (s *Service) checkPush(ctx context.Context, ownerID, calibreUUID string, content []byte) (epub.PushCheck, error) {
	report := epub.CheckPush(content)
	currentSHA, found, err := s.Store.CurrentPushedLibraryFileSHA256(ctx, ownerID, strings.ToLower(calibreUUID))
	if err != nil {
		return epub.PushCheck{}, err
	}
	report.SameAsCurrentLibraryFile = found && currentSHA == sha256Hex(content)
	return report, nil
}

var errKeepFile = errors.New("keep Library file")

// keepAndRecord keeps the pushed file as an object and records the push that
// references it. An object is written before the row committing the reference
// (ADR 0199 §5); a failed push leaves at most an orphan for the sweep, never a
// dangling reference. A push relying on the same-current-file exemption skips
// the object write because the Book's current file already names those bytes.
func (s *Service) keepAndRecord(ctx context.Context, identity auth.CalibreIdentity, meta metadata, language string, file pushed, cover *domain.PushedCover, confirmedAt *time.Time, requireCurrent bool) (domain.CalibrePushResult, error) {
	sha := sha256Hex(file.content)
	if !requireCurrent {
		put, err := s.Files.Put(ctx, file.content)
		if err != nil {
			return domain.CalibrePushResult{}, errors.Join(errKeepFile, err)
		}
		sha = put
	}
	return s.Store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID:          identity.OwnerID,
		CalibreLibraryID: identity.Library.ID,
		CalibreUUID:      strings.ToLower(meta.UUID),
		Title:            strings.TrimSpace(meta.Title),
		Author:           strings.Join(meta.Authors, authorSeparator),
		Language:         language,
		Cover:            cover,
		File: domain.LibraryFile{
			SHA256: sha, DocumentDigest: file.documentDigest, Size: file.size,
			MainTextConfirmedAt: confirmedAt,
		},
		RequireCurrentLibraryFile: requireCurrent,
	})
}

// sha256Hex is the lower-case hex SHA-256 that names a Library file object.
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// received is what the multipart body held.
type received struct {
	meta     metadata
	haveMeta bool
	file     pushed
	haveFile bool
	cover    *domain.PushedCover
	// coverSeen is set by the first cover part; a repeated part is ignored.
	coverSeen bool
}

// receive reads the multipart body: the metadata part first, then the EPUB
// into memory, and the optional cover when keepCover is set; a discarded cover
// or unusable cover part is drained. It returns an HTTP status for a malformed
// request or a refusal reason.
func (s *Service) receive(r *http.Request, keepCover bool) (meta metadata, file pushed, cover *domain.PushedCover, status int, refusal string) {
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
			status, err = s.readPart(part, &got, keepCover)
		}
		if err != nil {
			return got.meta, got.file, nil, bodyErrorStatus(err), bodyErrorRefusal(err)
		}
		if status != 0 {
			return got.meta, got.file, nil, status, ""
		}
	}
	if !got.haveMeta || !got.haveFile {
		return got.meta, got.file, nil, http.StatusBadRequest, ""
	}
	return got.meta, got.file, got.cover, 0, checkEPUB(got.file.content)
}

// readPart takes one part into got. A non-zero status rejects the request; an
// error is a failed read of the body.
func (s *Service) readPart(part *multipart.Part, got *received, keepCover bool) (status int, err error) {
	switch part.FormName() {
	case "metadata":
		if got.haveMeta {
			return http.StatusBadRequest, nil
		}
		got.haveMeta = true
		got.meta, status = readMetadata(part)
		return status, nil
	case "epub":
		if !got.haveMeta || got.haveFile {
			return http.StatusBadRequest, nil
		}
		got.file, err = s.readEPUB(part)
		if err == nil {
			got.haveFile = true
		}
		return 0, err
	case "cover":
		if got.coverSeen || !keepCover {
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

// readEPUB reads the EPUB part into memory, bounded by the size limit, and
// records its size and Document digest.
func (s *Service) readEPUB(part *multipart.Part) (file pushed, err error) {
	limit := s.epubLimit()
	data, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		return file, err
	}
	if int64(len(data)) > limit {
		return file, errFileTooLarge
	}
	file.content = data
	file.documentDigest = download.PartialMD5Of(data)
	file.size = int64(len(data))
	return file, nil
}

// checkEPUB is the cheap check at push: the import's own container check (a
// ZIP with a mimetype entry holding application/epub+zip, in any position).
// Anything deeper is the import's job.
func checkEPUB(data []byte) (refusal string) {
	if epub.CheckContainer(bytes.NewReader(data), int64(len(data))) != nil {
		return reasonNotEPUB
	}
	return ""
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

// prepare submits the Book's preparation through the reading-intent seam. A
// push that added a Book or brought a new file submits it. The push is already
// accepted; a submission that could not start is logged and recovered with
// Retry on the Book in Reading.
func (s *Service) prepare(ctx context.Context, owner, bookID string) {
	book, err := s.Store.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		log.Printf("calibre push: load Book owner=%s book=%s: %s", strconv.Quote(owner), strconv.Quote(bookID), strconv.Quote(err.Error()))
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

func respond(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("calibre push: write response: %v", err)
	}
}
