package epub

import (
	"context"
	"math"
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

func TestImportBytesReportsInvalidAndOversizeFiles(t *testing.T) {
	ctx := context.Background()
	t.Run("invalid EPUB", func(t *testing.T) {
		importer := &recordingImporter{}
		_, err := ImportBytes(ctx, importer, "o", "de", "", LocalFile{Content: []byte("not an EPUB"), Size: int64(len("not an EPUB")), RetainedLimit: math.MaxInt64})
		require.ErrorIs(t, err, ErrInvalidEPUB)
		assert.False(t, importer.called)
	})
	t.Run("over the retained limit", func(t *testing.T) {
		data := fixtureDirectory(t, "testfixtures/faust-excerpt")
		importer := &recordingImporter{}
		_, err := ImportBytes(ctx, importer, "o", "de", "", LocalFile{Content: data, Size: int64(len(data)), RetainedLimit: 1})
		require.ErrorIs(t, err, ErrRetainedSizeLimit)
		assert.False(t, importer.called)
	})
}

func TestImportBytesComputesDigestsWhenAbsent(t *testing.T) {
	data := fixtureDirectory(t, "testfixtures/faust-excerpt")
	importer := &bookImporter{}
	_, err := ImportBytes(context.Background(), importer, "o", "de", "book-1", LocalFile{Content: data, Size: int64(len(data))})
	require.NoError(t, err)
	assert.Equal(t, "book-1", importer.bookID)
	assert.Equal(t, domain.EPUBContentDigest(data), importer.got.CatalogDigest)
	assert.Equal(t, download.PartialMD5Of(data), importer.got.DocumentDigest)
	assert.Equal(t, int64(len(data)), importer.got.CatalogSize)
}

func TestImportBytesRejectsABookForAnImporterThatCannotPromote(t *testing.T) {
	data := fixtureDirectory(t, "testfixtures/faust-excerpt")
	_, err := ImportBytes(context.Background(), &recordingImporter{}, "o", "de", "book-1", LocalFile{Content: data, Size: int64(len(data))})
	require.ErrorIs(t, err, ErrBookPromotionUnsupported)
}
