package epub

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
)

type recordingImporter struct {
	got    AcquisitionContent
	bookID string
	called bool
}

func (r *recordingImporter) ImportForAcquisition(_ context.Context, _, _ string, a AcquisitionContent) (ImportResult, error) {
	r.got, r.called = a, true
	return ImportResult{}, nil
}

type bookImporter struct{ recordingImporter }

func (r *bookImporter) ImportForAcquisitionForBook(_ context.Context, _, _, bookID string, a AcquisitionContent) (ImportResult, error) {
	r.got, r.bookID, r.called = a, bookID, true
	return ImportResult{}, nil
}

func TestImportLocalFileReportsMissingAndInvalidFiles(t *testing.T) {
	ctx := context.Background()
	t.Run("missing file", func(t *testing.T) {
		_, err := ImportLocalFile(ctx, &recordingImporter{}, "o", "de", "", LocalFile{Path: filepath.Join(t.TempDir(), "missing")})
		require.ErrorContains(t, err, "retain local EPUB")
	})
	t.Run("invalid EPUB", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "invalid.epub")
		require.NoError(t, os.WriteFile(path, []byte("not an EPUB"), 0o600))
		importer := &recordingImporter{}
		_, err := ImportLocalFile(ctx, importer, "o", "de", "", LocalFile{Path: path, Size: int64(len("not an EPUB")), RetainedLimit: math.MaxInt64})
		require.ErrorIs(t, err, ErrInvalidEPUB)
		assert.False(t, importer.called)
	})
}

func TestImportLocalFileComputesDigestsWhenAbsent(t *testing.T) {
	data := fixtureDirectory(t, "testfixtures/faust-excerpt")
	path := filepath.Join(t.TempDir(), "book.epub")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	importer := &bookImporter{}
	_, err := ImportLocalFile(context.Background(), importer, "o", "de", "book-1", LocalFile{Path: path, Size: int64(len(data))})
	require.NoError(t, err)
	assert.Equal(t, "book-1", importer.bookID)
	assert.Equal(t, domain.EPUBContentDigest(data), importer.got.CatalogDigest)
	assert.Equal(t, download.PartialMD5Of(data), importer.got.DocumentDigest)
	assert.Equal(t, int64(len(data)), importer.got.CatalogSize)
}

func TestImportLocalFileRejectsABookForAnImporterThatCannotPromote(t *testing.T) {
	data := fixtureDirectory(t, "testfixtures/faust-excerpt")
	path := filepath.Join(t.TempDir(), "book.epub")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	_, err := ImportLocalFile(context.Background(), &recordingImporter{}, "o", "de", "book-1", LocalFile{Path: path, Size: int64(len(data))})
	require.ErrorIs(t, err, ErrBookPromotionUnsupported)
}
