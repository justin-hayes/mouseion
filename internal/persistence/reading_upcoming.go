package persistence

import (
	"context"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyReadingSignals reads the reading facts that place a language's new words
// in tiers (spec #3261): every word's resolved Lookup count across the
// language's Books, the Current reading's upcoming word-token counts by
// effective vocabulary identity, every other Started Book's counts, and where
// every Started Book's unread part starts. It reuses the reading-state projection
// for the buckets, the Last reads and the Current reading, and the resolved
// Position anchors for the reading position, all in one call. No Device data
// changes Study progress or scheduling.
func (s *PostgresStore) StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error) {
	language = canonicalization.NormalizeLanguage(language)
	signals := domain.StudyReadingSignals{UpcomingCurrent: map[domain.StudyItem]int{}, LookupCounts: map[domain.StudyItem]int{}}
	if language == "" {
		return signals, nil
	}
	// Tier 4 needs no Started Book: a Lookup in a Read or To Read Book still
	// counts.
	lookups, err := languageLookupCounts(ctx, s.pool, owner, language)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	signals.LookupCounts = lookups
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	started, current := studyReadingBooks(projection, language)
	signals.CurrentBookID = current
	if len(started) == 0 {
		return signals, nil
	}
	starts, err := s.appendStudyUnreadParts(ctx, owner, language, started, &signals)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	for _, book := range started {
		from, ok := starts[book.BookID]
		if !ok {
			// No current completed analysis with ready counts yet.
			continue
		}
		if book.BookID == current {
			if err := s.countUpcomingBook(ctx, owner, language, book.BookID, from, signals.UpcomingCurrent); err != nil {
				return domain.StudyReadingSignals{}, err
			}
			continue
		}
		counts := map[domain.StudyItem]int{}
		if err := s.countUpcomingBook(ctx, owner, language, book.BookID, from, counts); err != nil {
			return domain.StudyReadingSignals{}, err
		}
		signals.UpcomingOther = append(signals.UpcomingOther, domain.StudyBookUpcoming{BookID: book.BookID, LastRead: book.LastRead, Counts: counts})
	}
	return signals, nil
}

// StudyTierBook is the Book that earned an item's reading tier (spec #3261):
// the Current reading for tiers 1 and 2, the Book whose upcoming text placed a
// tier-3 item, and "" when the item's tier has no Book preference. It reads the
// same signals and placement the stream orders by, so the Book matches the
// reason the card shows.
func (s *PostgresStore) StudyTierBook(ctx context.Context, owner string, item domain.StudyItem) (string, error) {
	if item.IsIdiom() {
		return "", nil
	}
	signals, err := s.StudyReadingSignals(ctx, owner, item.Language)
	if err != nil {
		return "", err
	}
	return domain.StudyPlacementOf(item, signals).BookID, nil
}

// studyStartedBook is one Started Book in the Study language, with the Last read
// that breaks a tier-3 tie.
type studyStartedBook struct {
	BookID   string
	LastRead *time.Time
}

// studyReadingBooks are the Started Books in the language and its Current
// reading, from the reading-state projection.
func studyReadingBooks(projection domain.ReadingProjection, language string) (started []studyStartedBook, current string) {
	for _, book := range projection.Books {
		if book.Language == language && book.Bucket == domain.ReadingBucketStarted {
			started = append(started, studyStartedBook{BookID: book.BookID, LastRead: book.LastRead})
		}
	}
	for _, candidate := range projection.Current {
		if candidate.Language == language {
			current = candidate.BookID
		}
	}
	return started, current
}

// StudyUnreadParts reads every Started Book's unread-part start in the
// language, with no horizon: the part after the Book's Reading position, which
// Study material must not quote (spec #3261). A Started Book with no placed
// anchor in its current analysis is unread in full. Only a Started Book
// contributes: an On hold, Read or To Read Book is unrestricted.
func (s *PostgresStore) StudyUnreadParts(ctx context.Context, owner, language string) ([]domain.StudyUnreadPart, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return nil, err
	}
	started, _ := studyReadingBooks(projection, language)
	if len(started) == 0 {
		return nil, nil
	}
	parts, _, err := s.studyUnreadStarts(ctx, owner, language, started)
	return parts, err
}

// appendStudyUnreadParts reads every Started Book's upcoming start and adds its
// unread part to the signals. It returns each Book's start, by Book ID.
func (s *PostgresStore) appendStudyUnreadParts(ctx context.Context, owner, language string, started []studyStartedBook, signals *domain.StudyReadingSignals) (map[string]int64, error) {
	parts, startByBook, err := s.studyUnreadStarts(ctx, owner, language, started)
	if err != nil {
		return nil, err
	}
	signals.Unread = append(signals.Unread, parts...)
	return startByBook, nil
}

// studyUnreadStarts reads the reading-order start of each Started Book's
// upcoming and unread text, and the same starts by Book.
func (s *PostgresStore) studyUnreadStarts(ctx context.Context, owner, language string, started []studyStartedBook) ([]domain.StudyUnreadPart, map[string]int64, error) {
	books := make([]string, len(started))
	for i, book := range started {
		books[i] = book.BookID
	}
	starts, err := s.queries().ListStudyReadingStarts(ctx, sqlcgen.ListStudyReadingStartsParams{Owner: owner, Language: language, Books: books})
	if err != nil {
		return nil, nil, fmt.Errorf("read the Started Books' reading positions: %w", err)
	}
	parts := make([]domain.StudyUnreadPart, 0, len(starts))
	startByBook := make(map[string]int64, len(starts))
	for _, start := range starts {
		startByBook[start.BookID] = start.StartBookOffset
		parts = append(parts, domain.StudyUnreadPart{BookID: start.BookID, StartBookOffset: start.StartBookOffset})
	}
	return parts, startByBook, nil
}

// countUpcomingBook counts one Book's upcoming words from its reading start. It
// reads nothing when the Book has no current completed analysis with ready
// counts yet.
func (s *PostgresStore) countUpcomingBook(ctx context.Context, owner, language, bookID string, from int64, counts map[domain.StudyItem]int) error {
	upcoming, err := s.queries().ListStudyUpcomingOccurrences(ctx, sqlcgen.ListStudyUpcomingOccurrencesParams{Owner: owner, Book: bookID, Language: language, FromOffset: from})
	if err != nil {
		return fmt.Errorf("read the Book's upcoming text: %w", err)
	}
	structure, err := bookLookupStructure(ctx, s.pool, owner, bookID)
	if err != nil {
		return err
	}
	countUpcomingWords(counts, language, structure, upcoming)
	return nil
}

// countUpcomingWords counts the effective vocabulary identities of the Book's
// upcoming text, up to UpcomingHorizon word tokens. A token whose effective
// identity does not count (an exclusion, a non-vocabulary token, a person entity
// without a correction, a speaker label) does not use the horizon up.
func countUpcomingWords(counts map[domain.StudyItem]int, language string, structure domain.SnapshotStructure, occurrences []sqlcgen.ListStudyUpcomingOccurrencesRow) {
	tokens := 0
	for _, occurrence := range occurrences {
		if tokens >= domain.UpcomingHorizon {
			return
		}
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: occurrence.UnitID, TokenStart: occurrence.TokenStart, TokenEnd: occurrence.TokenEnd,
			Language: occurrence.Language, CanonicalLemma: occurrence.CanonicalLemma, UPOS: occurrence.Upos,
			Dependency: occurrence.Dependency, LexicalDiscriminator: occurrence.LexicalDiscriminator,
			Headword: occurrence.Headword, CorrectedLemma: occurrence.CorrectedLemma,
			Excluded: occurrence.Excluded, InPersonEntity: occurrence.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			continue
		}
		tokens++
		item := domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
		counts[item]++
	}
}
