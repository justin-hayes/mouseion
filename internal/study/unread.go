package study

import "context"

// unreadParts is where each Started Book's unread part starts, by Book, in
// Book-absolute offsets. Study material is never prepared from one: a new word
// or Idiom waits until its position moves past a passing sentence (spec #3261).
// A Book absent from the map is not restricted: On hold, Read and To Read Books
// are unaffected, and a Book with no current analysis contributes no sentence
// anyway.
type unreadParts map[string]int64

// readUnreadParts reads the language's Started Books' unread starts. Only new
// material reads it: a refresh keeps its pinned occurrence.
func readUnreadParts(ctx context.Context, store MaterialStore, owner, language string) (unreadParts, error) {
	parts, err := store.StudyUnreadParts(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	byBook := make(unreadParts, len(parts))
	for _, part := range parts {
		byBook[part.BookID] = part.StartBookOffset
	}
	return byBook, nil
}

// unreadAt reports whether an offset in a Book lies at or after the Book's
// unread-part start, where Study material must not quote it. A Book that is not
// Started has no unread part here.
func (u unreadParts) unreadAt(bookID string, offset int64) bool {
	start, ok := u[bookID]
	return ok && offset >= start
}
