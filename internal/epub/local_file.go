package epub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
)

// DefaultRetainedLimit bounds the Retained EPUB derived from an EPUB file.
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

// LocalFile is an EPUB file's bytes together with the identity it arrived with.
// Size is required. Digest and DocumentDigest identify the file; when empty
// they are computed from the bytes.
type LocalFile struct {
	Content []byte
	Size    int64
	// Digest is the SHA-256 content digest of the file (domain.EPUBContentDigest).
	Digest string
	// DocumentDigest is KOReader's partial MD5 of the file (ADR 0142).
	DocumentDigest string
	// DocumentDigestOrigin is where the file came from (domain.DocumentDigestOrigin*).
	DocumentDigestOrigin domain.DocumentDigestOrigin
	// RetainedLimit bounds the Retained EPUB; zero uses DefaultRetainedLimit.
	RetainedLimit int64
}

// ImportBytes turns an EPUB file's bytes into a Book's content revision: it
// derives the Retained EPUB (ADR 0109) through random access, records the
// file's digests (ADR 0142) and imports it. A non-empty bookID imports for
// that My Books Book, otherwise for the owner. Failure to retain over the
// limit is ErrRetainedSizeLimit; failures of the import itself are
// ImportError.
func ImportBytes(ctx context.Context, importer AcquisitionImporter, ownerID, language, bookID string, file LocalFile) (ImportResult, error) {
	limit := file.RetainedLimit
	if limit == 0 {
		limit = DefaultRetainedLimit
	}
	retained, err := Retain(bytes.NewReader(file.Content), file.Size, limit)
	if errors.Is(err, ErrRetainedSizeLimit) {
		return ImportResult{}, ErrRetainedSizeLimit
	}
	if err != nil {
		return ImportResult{}, fmt.Errorf("epub: retain EPUB bytes: %w", err)
	}
	digest, documentDigest := file.Digest, file.DocumentDigest
	if digest == "" || documentDigest == "" {
		digest, documentDigest = hashBytes(file.Content)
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

// hashBytes computes both digests of an EPUB held in memory.
func hashBytes(data []byte) (string, string) {
	sum := sha256.Sum256(data)
	return domain.EPUBContentDigestFromHash(sum), download.PartialMD5Of(data)
}
