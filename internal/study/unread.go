package study

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// unreadParts is where each Started Book's unread part starts, in Book-absolute
// offsets. Neither Study material nor a Review context is prepared from one: a
// new word or Idiom waits until its position moves past a passing sentence
// (spec #3261), and a Review context comes only from a read sentence (#3287). A
// Book absent from the parts is not restricted: On hold, Read and To Read Books
// are unaffected, and a Book with no current analysis contributes no sentence
// anyway.
type unreadParts []domain.StudyUnreadPart

// unreadPartStore reads every Started Book's unread-part start.
type unreadPartStore interface {
	StudyUnreadParts(ctx context.Context, owner, language string) ([]domain.StudyUnreadPart, error)
}

// readUnreadParts reads the language's Started Books' unread starts. New
// material and Review contexts read it; a material refresh keeps its pinned
// occurrence.
func readUnreadParts(ctx context.Context, store unreadPartStore, owner, language string) (unreadParts, error) {
	parts, err := store.StudyUnreadParts(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return unreadParts(parts), nil
}

// unreadAt reports whether an offset in a Book lies at or after the Book's
// unread-part start, where Study material must not quote it. It applies the
// one boundary rule the web app and planning use (domain.UnreadStudyOffset).
func (u unreadParts) unreadAt(bookID string, offset int64) bool {
	return domain.UnreadStudyOffset(u, bookID, offset)
}
