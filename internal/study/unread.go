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

// readingEvidence is the reading state one preparation attempt was made
// against: the Started Books' unread-part starts and the language's current
// analyses. A waiting item records its fingerprint, so planning skips it until
// that evidence changes (spec #3261, issue #3314).
type readingEvidence struct {
	unread   unreadParts
	analyses []domain.StudyAnalysisRef
}

// fingerprint identifies the evidence, whatever the order of its parts.
func (e readingEvidence) fingerprint() string {
	return domain.StudyReadingEvidenceFingerprint(e.unread, e.analyses)
}

// readingEvidenceReader reads the whole evidence: the unread-part starts and
// the language's current analyses.
type readingEvidenceReader interface {
	unreadPartStore
	StudyCurrentAnalyses(ctx context.Context, owner, language string) ([]domain.StudyAnalysisRef, error)
}

// readReadingEvidence reads the reading state once, before a preparation
// attempt decides its sentence, so a waiting item records the evidence it was
// actually tried against rather than a state that moved during the attempt.
func readReadingEvidence(ctx context.Context, store readingEvidenceReader, owner, language string) (readingEvidence, error) {
	unread, err := readUnreadParts(ctx, store, owner, language)
	if err != nil {
		return readingEvidence{}, err
	}
	analyses, err := store.StudyCurrentAnalyses(ctx, owner, language)
	if err != nil {
		return readingEvidence{}, err
	}
	return readingEvidence{unread: unread, analyses: analyses}, nil
}

// unreadAt reports whether an offset in a Book lies at or after the Book's
// unread-part start, where Study material must not quote it. It applies the
// one boundary rule the web app and planning use (domain.UnreadStudyOffset).
func (u unreadParts) unreadAt(bookID string, offset int64) bool {
	return domain.UnreadStudyOffset(u, bookID, offset)
}
