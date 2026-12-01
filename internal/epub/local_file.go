package epub

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
)

// DefaultRetainedLimit bounds the Retained EPUB of a local EPUB file.
const DefaultRetainedLimit = int64(100 << 20)

// ErrBookPromotionUnsupported reports an importer that cannot import for a
// selected Book.
var ErrBookPromotionUnsupported = errors.New("epub: selected acquisition book cannot be promoted")

// AcquisitionImporter imports an acquisition for the owner.
type AcquisitionImporter interface {
	ImportForAcquisition(context.Context, string, string, AcquisitionContent) (ImportResult, error)
}

// AcquisitionImporterForBook imports an acquisition into a selected Book.
type AcquisitionImporterForBook interface {
	ImportForAcquisitionForBook(context.Context, string, string, string, AcquisitionContent) (ImportResult, error)
}

// ImportError marks a failure of the import itself, as opposed to reading or
// retaining the file, so callers can classify the two apart.
type ImportError struct{ Err error }

func (e ImportError) Error() string { return e.Err.Error() }
func (e ImportError) Unwrap() error { return e.Err }

// LocalFile is an EPUB file on disk. Size is required. Digest and
// DocumentDigest identify the file; when empty they are computed by reading
// the file, so a caller that already hashed it while streaming skips the
// second pass.
type LocalFile struct {
	Path string
	Size int64
	// Digest is the SHA-256 content digest of the file (domain.EPUBContentDigest).
	Digest string
	// DocumentDigest is KOReader's partial MD5 of the file (ADR 0142).
	DocumentDigest string
	// DocumentDigestOrigin is where the file came from (domain.DocumentDigestOrigin*);
	// empty means a Catalog file.
	DocumentDigestOrigin string
	// RetainedLimit bounds the Retained EPUB; zero uses DefaultRetainedLimit.
	RetainedLimit int64
}

// ImportLocalFile turns an EPUB file on disk into a Book's content revision:
// it derives the Retained EPUB (ADR 0109) through random access, records the
// file's digests (ADR 0142) and imports it. A non-empty bookID imports for
// that My Books Book, otherwise for the owner. The file is not removed.
// Failure to retain over the limit is ErrRetainedSizeLimit; failures of the
// import itself are ImportError.
func ImportLocalFile(ctx context.Context, importer AcquisitionImporter, ownerID, language, bookID string, file LocalFile) (ImportResult, error) {
	limit := file.RetainedLimit
	if limit == 0 {
		limit = DefaultRetainedLimit
	}
	retained, err := retainLocalFile(file.Path, file.Size, limit)
	if err != nil {
		return ImportResult{}, err
	}
	digest, documentDigest := file.Digest, file.DocumentDigest
	if digest == "" || documentDigest == "" {
		digest, documentDigest, err = hashLocalFile(file.Path)
		if err != nil {
			return ImportResult{}, err
		}
	}
	acquisition := AcquisitionContent{
		Content:              retained.Content,
		CatalogDigest:        digest,
		DocumentDigest:       documentDigest,
		DocumentDigestOrigin: file.DocumentDigestOrigin,
		CatalogSize:          file.Size,
		SlimmingVersion:      retained.SlimmingVersion,
		Removed:              retained.Removed,
	}
	var result ImportResult
	if bookID != "" {
		forBook, ok := importer.(AcquisitionImporterForBook)
		if !ok {
			return ImportResult{}, ErrBookPromotionUnsupported
		}
		result, err = forBook.ImportForAcquisitionForBook(ctx, ownerID, language, bookID, acquisition)
	} else {
		result, err = importer.ImportForAcquisition(ctx, ownerID, language, acquisition)
	}
	if err != nil {
		return ImportResult{}, ImportError{Err: err}
	}
	return result, nil
}

func retainLocalFile(path string, size, limit int64) (RetainedEPUB, error) {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return RetainedEPUB{}, fmt.Errorf("epub: retain local EPUB: %w", err)
	}
	retained, retainErr := Retain(file, size, limit)
	closeErr := file.Close()
	if errors.Is(retainErr, ErrRetainedSizeLimit) {
		return RetainedEPUB{}, ErrRetainedSizeLimit
	}
	if retainErr != nil {
		return RetainedEPUB{}, fmt.Errorf("epub: retain local EPUB: %w", retainErr)
	}
	if closeErr != nil {
		return RetainedEPUB{}, fmt.Errorf("epub: close local EPUB: %w", closeErr)
	}
	return retained, nil
}

// hashLocalFile streams the file once for both digests.
func hashLocalFile(path string) (string, string, error) {
	file, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", "", fmt.Errorf("epub: digest local EPUB: %w", err)
	}
	sha := sha256.New()
	partial := download.NewPartialMD5()
	_, copyErr := io.Copy(io.MultiWriter(sha, partial), file)
	if closeErr := file.Close(); copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		return "", "", fmt.Errorf("epub: digest local EPUB: %w", copyErr)
	}
	var sum [sha256.Size]byte
	copy(sum[:], sha.Sum(nil))
	return domain.EPUBContentDigestFromHash(sum), partial.Sum(), nil
}
