package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyReadText reads every Book's Read text in the language, with no horizon,
// so Study material and Review contexts quote only text the learner has read
// (spec #3349). The rule itself is domain.StudyReadTextOf; the store reads its
// inputs: each Book's placed Read spans and the sentences of its current
// analysis.
func (s *PostgresStore) StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	return s.studyReadText(ctx, owner, language)
}

// studyReadText reads the language's Read text from every Book in the language
// with a current analysis, whether or not its Browse counts are ready: a Book
// Study cannot quote from has no Read text, and listing it lets the reading
// evidence notice when it gains a span. It reads the spans and sentences of
// every such Book in two batched queries, then applies the one rule.
func (s *PostgresStore) studyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error) {
	rows, err := s.queries().ListStudyReadTextBooks(ctx, sqlcgen.ListStudyReadTextBooksParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("read the language's current analyses: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	analyses := make([]domain.StudyAnalysisRef, 0, len(rows))
	books := make([]string, 0, len(rows))
	for _, row := range rows {
		analyses = append(analyses, domain.StudyAnalysisRef{BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID})
		books = append(books, row.BookID)
	}
	pieces, err := s.queries().ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{
		Owner: owner, Books: books,
	})
	if err != nil {
		return nil, fmt.Errorf("read the placed Read spans of the language's Books: %w", err)
	}
	sentences, err := s.queries().ListReadSpanSentenceCandidatesForBooks(ctx, sqlcgen.ListReadSpanSentenceCandidatesForBooksParams{
		Owner: owner, Books: books,
	})
	if err != nil {
		return nil, fmt.Errorf("read the sentences the language's Read spans touch: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	counts, err := s.studyReadSentenceCounts(ctx, owner, spans)
	if err != nil {
		return nil, err
	}
	return domain.StudyReadTextOf(studyReadInputs(analyses, spans, sentences, counts)), nil
}

// studyReadSentenceCounts reads how many sentences each Book with a Read span
// holds, so the rule knows when all of them are Read text. Books without a span
// have no Read text and need no count.
func (s *PostgresStore) studyReadSentenceCounts(ctx context.Context, owner string, spans map[string][]domain.EncounterSpan) (map[string]int, error) {
	books := make([]string, 0, len(spans))
	for bookID, bookSpans := range spans {
		if len(bookSpans) > 0 {
			books = append(books, bookID)
		}
	}
	if len(books) == 0 {
		return map[string]int{}, nil
	}
	rows, err := s.queries().ListStudyBookSentenceCounts(ctx, sqlcgen.ListStudyBookSentenceCountsParams{Owner: owner, Books: books})
	if err != nil {
		return nil, fmt.Errorf("count the sentences of the language's Read Books: %w", err)
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.BookID] = int(row.SentenceCount)
	}
	return counts, nil
}

// studyReadInputs is each Book's input to the Read text rule. Every eligible
// Book is listed, even when it has no span, so a Book without counting spans
// has no Read text rather than being unrestricted.
func studyReadInputs(analyses []domain.StudyAnalysisRef, spans map[string][]domain.EncounterSpan, sentences []sqlcgen.ListReadSpanSentenceCandidatesForBooksRow, counts map[string]int) []domain.StudyReadBook {
	sentencesByBook := make(map[string][]domain.StudyReadSentence, len(analyses))
	for _, row := range sentences {
		sentencesByBook[row.BookID] = append(sentencesByBook[row.BookID], domain.StudyReadSentence{
			Unit: row.UnitID, Start: row.SentenceStart, End: row.SentenceEnd, BookStart: row.UnitStartOffset,
		})
	}
	inputs := make([]domain.StudyReadBook, 0, len(analyses))
	for _, analysis := range analyses {
		inputs = append(inputs, domain.StudyReadBook{
			BookID:        analysis.BookID,
			Spans:         spans[analysis.BookID],
			Sentences:     sentencesByBook[analysis.BookID],
			SentenceCount: counts[analysis.BookID],
		})
	}
	return inputs
}
