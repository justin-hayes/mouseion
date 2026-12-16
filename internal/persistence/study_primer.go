package persistence

import (
	"context"
	"fmt"
	"time"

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

// StudyPrimerSignals reads the Primer span of a language's Primer source Book:
// each effective vocabulary identity's count within the next span word tokens
// and the position of its first occurrence there, counted as Upcoming text
// counts (ADR 0178 §3, ADR 0190 §2). It reuses the Upcoming text's start and
// counting rule and stores nothing.
func (s *PostgresStore) StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error) {
	source, err := s.StudyPrimerSource(ctx, owner, language)
	if err != nil || source.BookID == "" {
		return domain.StudyPrimerSignals{Source: source}, err
	}
	signals := domain.StudyPrimerSignals{
		Source: source,
		Words:  map[domain.StudyItem]domain.StudyPrimerSignal{},
	}
	if err := s.countPrimerBook(ctx, owner, canonicalization.NormalizeLanguage(language), source, span, signals.Words); err != nil {
		return domain.StudyPrimerSignals{}, err
	}
	return signals, nil
}

// countPrimerBook counts the source Book's next span word tokens in keyset
// pages, recording each identity's count and the position of its first
// occurrence. It stops as soon as the span's tokens are counted, so it never
// reads the rest of the Book.
func (s *PostgresStore) countPrimerBook(ctx context.Context, owner, language string, source domain.StudyPrimerSource, span int, words map[domain.StudyItem]domain.StudyPrimerSignal) error {
	start := studyUpcomingStart{Offset: source.StartOffset, Sentence: source.StartSentence}
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	for tokens < span {
		pageSize := upcomingPageSize(span - tokens)
		rows, err := s.upcomingPage(ctx, owner, language, source.BookID, start, afterSentence, afterToken, pageSize)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.dbtx(), owner, source.BookID); err != nil {
				return err
			}
			loaded = true
		}
		tokens = countPrimerRows(words, language, structure, rows, tokens, span)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < pageSize {
			return nil
		}
	}
	return nil
}

// countPrimerRows counts a page's effective word tokens from the tokens already
// counted and returns the new count, stopping at the span. A counted token whose
// identity is new records the position it was counted at.
func countPrimerRows(words map[domain.StudyItem]domain.StudyPrimerSignal, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens, span int) int {
	for _, occurrence := range rows {
		if tokens >= span {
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

// ListStudyPrimerCardRecords reads every Primer card of the language with its
// batch's Study day and first answer: the inputs selection takes from the card
// rows across Study days (ADR 0178 §5). One read serves a whole plan, so a plan
// never reads per word. Cards belong to taken batches, so a declined batch
// contributes none.
func (s *PostgresStore) ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	rows, err := s.queries().ListStudyPrimerCardRecords(ctx, sqlcgen.ListStudyPrimerCardRecordsParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer card records: %w", err)
	}
	records := make([]domain.StudyPrimerCardRecord, 0, len(rows))
	for _, row := range rows {
		record := domain.StudyPrimerCardRecord{
			StudyItem: domain.WordItem(row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator),
			StudyDay:  row.StudyDay.Time.Format(time.DateOnly),
		}
		if row.FirstAnswer.Valid {
			record.FirstAnswer, _ = domain.ParseStudyPrimerAnswer(row.FirstAnswer.String)
		}
		records = append(records, record)
	}
	return records, nil
}

// studyPrimerAlreadyKnownAmong is the raw Already-known answer among the given
// words: the first input of the Pre-screened-word definition (ADR 0190 §5, §10).
// It reads every asked word in one query, batched over the candidates.
func (s *PostgresStore) studyPrimerAlreadyKnownAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	alreadyKnown := make(map[domain.StudyItem]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	uposes := make([]string, 0, len(identities))
	discriminators := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		lemmas = append(lemmas, identity.CanonicalLemma)
		uposes = append(uposes, string(identity.UPOS))
		discriminators = append(discriminators, identity.LexicalDiscriminator)
	}
	if len(lemmas) == 0 {
		return alreadyKnown, nil
	}
	language = canonicalization.NormalizeLanguage(language)
	rows, err := s.queries().ListStudyPrimerAlreadyKnownIdentities(ctx, sqlcgen.ListStudyPrimerAlreadyKnownIdentitiesParams{
		Owner: owner, Language: language, Lemmas: lemmas, Uposes: uposes, Discriminators: discriminators,
	})
	if err != nil {
		return nil, fmt.Errorf("list study primer already-known identities: %w", err)
	}
	for _, row := range rows {
		alreadyKnown[domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)] = true
	}
	return alreadyKnown, nil
}
