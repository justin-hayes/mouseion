package study

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readText is every Book's Read text, as half-open ranges in its current
// analysis. Neither Study material nor a Review context is prepared from
// outside it: a new word or Idiom waits until a passing sentence enters it
// (spec #3261), and a Review context comes only from a read sentence (#3287). A
// Book with no ranges has no Read text, whatever its bucket (spec #3349).
type readText []domain.StudyBookReadText

// readTextStore reads every Book's Read text in the language.
type readTextStore interface {
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
}

// readReadText reads the language's Read text. New material and Review contexts
// read it; a material refresh keeps its pinned occurrence.
func readReadText(ctx context.Context, store readTextStore, owner, language string) (readText, error) {
	books, err := store.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return readText(books), nil
}

// readingEvidence is the reading state one preparation attempt was made
// against: every Book's Read text and the language's current analyses. A
// waiting item records its fingerprint, so planning skips it until that
// evidence changes (spec #3261, issue #3314).
type readingEvidence struct {
	readText readText
	analyses []domain.StudyAnalysisRef
}

// fingerprint identifies the evidence, whatever the order of its parts.
func (e readingEvidence) fingerprint() string {
	return domain.StudyReadingEvidenceFingerprint(e.readText, e.analyses)
}

// readingEvidenceReader reads the whole evidence: every Book's Read text and
// the language's current analyses.
type readingEvidenceReader interface {
	readTextStore
	StudyCurrentAnalyses(ctx context.Context, owner, language string) ([]domain.StudyAnalysisRef, error)
}

// readReadingEvidence reads the reading state once, before a preparation
// attempt decides its sentence, so a waiting item records the evidence it was
// actually tried against rather than a state that moved during the attempt.
func readReadingEvidence(ctx context.Context, store readingEvidenceReader, owner, language string) (readingEvidence, error) {
	read, err := readReadText(ctx, store, owner, language)
	if err != nil {
		return readingEvidence{}, err
	}
	analyses, err := store.StudyCurrentAnalyses(ctx, owner, language)
	if err != nil {
		return readingEvidence{}, err
	}
	return readingEvidence{readText: read, analyses: analyses}, nil
}

// inReadText reports whether an offset in a Book lies in the Book's Read text,
// where Study material may quote it. It applies the one Read text rule the web
// app and planning use (domain.InStudyReadText). A nil Read text is no
// restriction: Fluency stays outside the no-spoiler rule (ADR 0156).
func (r readText) inReadText(bookID string, offset int64) bool {
	if r == nil {
		return true
	}
	return domain.InStudyReadText(r, bookID, offset)
}
