package persistence

import (
	"context"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyPrimerSource is the Book a language's Primer words come from and where
// its upcoming text starts (ADR 0178 §3): the Current reading when it is in the
// language, otherwise the Started Book the language read most recently. An
// empty BookID means the language has no Primer source Book, or its Book has no
// current analysis with ready counts, so it has no Primer words.
func (s *PostgresStore) StudyPrimerSource(ctx context.Context, owner, language string) (domain.StudyPrimerSource, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return domain.StudyPrimerSource{}, nil
	}
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.StudyPrimerSource{}, err
	}
	started, current := studyReadingBooks(projection, language)
	books := make([]domain.StudyPrimerBook, len(started))
	for i, book := range started {
		books[i] = domain.StudyPrimerBook{BookID: book.BookID, LastRead: book.LastRead}
	}
	book := domain.StudyPrimerSourceBook(current, books)
	if book == "" {
		return domain.StudyPrimerSource{}, nil
	}
	starts, err := s.studyReadingStarts(ctx, owner, language, []studyStartedBook{{BookID: book}})
	if err != nil {
		return domain.StudyPrimerSource{}, err
	}
	start, ok := starts[book]
	if !ok {
		// No current completed analysis with ready counts, so no upcoming text.
		return domain.StudyPrimerSource{}, nil
	}
	return domain.StudyPrimerSource{BookID: book, StartOffset: start.Offset, StartSentence: start.Sentence}, nil
}

// StudyPrimerSignals reads the Primer horizon of a language's Primer source
// Book: each effective vocabulary identity's count within the next PrimerHorizon
// word tokens and the position of its first occurrence there, counted as
// Upcoming text counts (ADR 0178 §3). It reuses the Upcoming text's start and
// counting rule and stores nothing.
func (s *PostgresStore) StudyPrimerSignals(ctx context.Context, owner, language string) (domain.StudyPrimerSignals, error) {
	source, err := s.StudyPrimerSource(ctx, owner, language)
	if err != nil || source.BookID == "" {
		return domain.StudyPrimerSignals{BookID: source.BookID}, err
	}
	signals := domain.StudyPrimerSignals{
		BookID: source.BookID,
		Words:  map[domain.StudyItem]domain.StudyPrimerSignal{},
	}
	if err := s.countPrimerBook(ctx, owner, canonicalization.NormalizeLanguage(language), source, signals.Words); err != nil {

		return domain.StudyPrimerSignals{}, err
	}
	return signals, nil
}

// countPrimerBook counts the source Book's next PrimerHorizon word tokens in
// keyset pages, recording each identity's count and the position of its first
// occurrence. It stops as soon as the horizon's tokens are counted, so it never
// reads the rest of the Book.
func (s *PostgresStore) countPrimerBook(ctx context.Context, owner, language string, source domain.StudyPrimerSource, words map[domain.StudyItem]domain.StudyPrimerSignal) error {
	start := studyUpcomingStart{Offset: source.StartOffset, Sentence: source.StartSentence}
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	for tokens < domain.PrimerHorizon {
		rows, err := s.upcomingPage(ctx, owner, language, source.BookID, start, afterSentence, afterToken)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.pool, owner, source.BookID); err != nil {
				return err
			}
			loaded = true
		}
		tokens = countPrimerRows(words, language, structure, rows, tokens)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < upcomingPageSize {
			return nil
		}
	}
	return nil
}

// countPrimerRows counts a page's effective word tokens from the tokens already
// counted and returns the new count, stopping at the Primer horizon. A counted
// token whose identity is new records the position it was counted at.
func countPrimerRows(words map[domain.StudyItem]domain.StudyPrimerSignal, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens int) int {
	for _, occurrence := range rows {
		if tokens >= domain.PrimerHorizon {
			break
		}
		item, counted := upcomingOccurrenceIdentity(language, structure, occurrence)
		if !counted {
			continue
		}
		signal := words[item]
		if signal.Count == 0 {
			signal.First = tokens
		}
		signal.Count++
		words[item] = signal
		tokens++
	}
	return tokens
}
