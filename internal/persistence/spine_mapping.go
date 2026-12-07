package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// spineMapping maps a Book's current generated Library file to the slice of its
// one Reading unit's text each spine file holds (#3395). It answers the question
// every Device-data resolver asks: is this Document digest the current generated
// file's, and if so, which rune span of the unit text does this spine index
// hold? A spine file that holds no unit text — the title page, the imprint, the
// colophon, or an index no file has — has no slice, and a digest that is not the
// current file's has no mapping. A pushed or EPUB-prepared Book has no mapping
// either: its spine item is its unit.
type spineMapping struct {
	digest string
	// sha256 names the current file's bytes on the Library file volume.
	sha256 string
	slices map[int]domain.LibraryFileTextRange
}

// current reports whether digest is the current generated Library file's digest.
func (m spineMapping) current(digest string) bool {
	return digest != "" && digest == m.digest
}

// slice is the rune span of the unit text the spine index holds for digest. ok
// is false when digest is not the current generated file's or the spine file
// holds no unit text, so a caller cannot take a stale file's slice.
func (m spineMapping) slice(digest string, spineIndex int) (domain.LibraryFileTextRange, bool) {
	if !m.current(digest) {
		return domain.LibraryFileTextRange{}, false
	}
	textRange, ok := m.slices[spineIndex]
	return textRange, ok
}

// currentGeneratedSpineMapping reads the Book's current generated Library file
// and the slice of the unit text each of its text spine files holds, once per
// job. A Book without a current generated file has an empty mapping, so every
// digest is unmapped; a generated file from another content revision is
// superseded and maps nothing (ADR 0163 decisions 12 and 14).
func currentGeneratedSpineMapping(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (spineMapping, error) {
	file, err := q.GetCurrentGeneratedLibraryFile(ctx, sqlcgen.GetCurrentGeneratedLibraryFileParams{Owner: owner, Book: bookID})
	if errors.Is(err, pgx.ErrNoRows) {
		return spineMapping{}, nil
	}
	if err != nil {
		return spineMapping{}, fmt.Errorf("read the current generated Library file of Book %s: %w", bookID, err)
	}
	rows, err := q.ListLibraryFileTextRanges(ctx, file.ID)
	if err != nil {
		return spineMapping{}, fmt.Errorf("list the text ranges of Library file %s: %w", file.ID, err)
	}
	mapping := spineMapping{digest: file.DocumentDigest, sha256: file.Sha256, slices: make(map[int]domain.LibraryFileTextRange, len(rows))}
	for _, row := range rows {
		mapping.slices[row.SpineIndex] = domain.LibraryFileTextRange{
			SpineIndex:  row.SpineIndex,
			StartOffset: row.StartOffset,
			EndOffset:   row.EndOffset,
		}
	}
	return mapping, nil
}
