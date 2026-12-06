package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// generatedLibraryFileDocumentDigests is the set of the Book's Document digests
// that belong to Library files Mouseion generated, current or superseded. A
// current generated file names its provenance; a superseded one has no row left,
// but a classical Book's content revisions keep their digests in their accepted
// sets, including an old revision after a source-pin change. A Book with no
// Reading unit gets only the provenance rows, so a pushed file that shares the
// Book is never mistaken for a generated one.
func generatedLibraryFileDocumentDigests(ctx context.Context, q *sqlcgen.Queries, owner, bookID string) (map[string]bool, error) {
	digests, err := q.ListBookGeneratedLibraryFileDocumentDigests(ctx, sqlcgen.ListBookGeneratedLibraryFileDocumentDigestsParams{Owner: owner, Book: bookID})
	if err != nil {
		return nil, fmt.Errorf("list the generated Library files of Book %s: %w", bookID, err)
	}
	generated := make(map[string]bool, len(digests))
	for _, digest := range digests {
		generated[digest] = true
	}
	return generated, nil
}
