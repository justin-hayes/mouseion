//go:build integration

package persistence_test

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStoringAGeneratedLibraryFileWritesItsTextRanges proves the ranges are
// written against the generated file's own row, in the same transaction.
func TestStoringAGeneratedLibraryFileWritesItsTextRanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	revision := f.createContentRevision(t, ctx)
	pushed, err := f.push(ctx, "Faust", "aa")
	require.NoError(t, err)

	_, err = f.store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: f.owner, BookID: pushed.BookID,
		SHA256: strings.Repeat("bb", 32), DocumentDigest: strings.Repeat("d", 32), Size: 10,
		ContentRevisionID: revision, GeneratorVersion: "test-generator",
		TextRanges: []domain.LibraryFileTextRange{
			{SpineIndex: 2, StartOffset: 0, EndOffset: 10},
			{SpineIndex: 3, StartOffset: 10, EndOffset: 25},
		},
	})
	require.NoError(t, err)

	rows, err := f.store.Pool().Query(ctx, `SELECT ltr.spine_index, ltr.start_offset, ltr.end_offset
		FROM library_file_text_ranges ltr
		JOIN library_files lf ON lf.id = ltr.library_file_id
		WHERE lf.owner_id = $1 AND lf.book_id = $2 AND lf.provenance = 'generated'
		ORDER BY ltr.spine_index`, f.owner, pushed.BookID)
	require.NoError(t, err)
	defer rows.Close()
	var ranges []domain.LibraryFileTextRange
	for rows.Next() {
		var textRange domain.LibraryFileTextRange
		require.NoError(t, rows.Scan(&textRange.SpineIndex, &textRange.StartOffset, &textRange.EndOffset))
		ranges = append(ranges, textRange)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []domain.LibraryFileTextRange{
		{SpineIndex: 2, StartOffset: 0, EndOffset: 10},
		{SpineIndex: 3, StartOffset: 10, EndOffset: 25},
	}, ranges)
}

// TestAPushedLibraryFileHasNoTextRanges proves a Calibre push never records
// ranges: they belong to generated files only.
func TestAPushedLibraryFileHasNoTextRanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	f := newPushFailureFixture(t, ctx)
	pushed, err := f.push(ctx, "Faust", "aa")
	require.NoError(t, err)

	var count int
	require.NoError(t, f.store.Pool().QueryRow(ctx, `SELECT count(*)
		FROM library_file_text_ranges ltr
		JOIN library_files lf ON lf.id = ltr.library_file_id
		WHERE lf.owner_id = $1 AND lf.book_id = $2`, f.owner, pushed.BookID).Scan(&count))
	assert.Zero(t, count)
}
