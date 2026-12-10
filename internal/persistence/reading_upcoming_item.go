package persistence

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyPlacement is the tier a word is placed in by the reading signals (spec
// #3261), the same placement domain.StudyPlacementOf gives from
// StudyReadingSignals, for the new-word reason on an introduction card. It counts
// only the word in each Started Book's upcoming text instead of every identity,
// so its cost follows the horizon and not the page: the reading-order
// start, the horizon and every counted token's identity are the ones
// StudyReadingSignals applies. The stream's ordering still needs every
// identity's count and reads StudyReadingSignals.
func (s *PostgresStore) StudyPlacement(ctx context.Context, owner string, item domain.StudyItem) (domain.StudyPlacement, error) {
	language := canonicalization.NormalizeLanguage(item.Language)
	signals := domain.StudyReadingSignals{UpcomingCurrent: map[domain.StudyItem]int{}, LookupCounts: map[domain.StudyItem]int{}}
	if language == "" || item.IsIdiom() {
		return domain.StudyPlacementOf(item, signals), nil
	}
	lookups, err := languageLookupCounts(ctx, s.pool, owner, language)
	if err != nil {
		return domain.StudyPlacement{}, err
	}
	signals.LookupCounts = lookups
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.StudyPlacement{}, err
	}
	started, current := studyReadingBooks(projection, language)
	signals.CurrentBookID = current
	if len(started) == 0 {
		return domain.StudyPlacementOf(item, signals), nil
	}
	starts, err := s.studyReadingStarts(ctx, owner, language, started)
	if err != nil {
		return domain.StudyPlacement{}, err
	}
	found, read, err := s.countUpcomingItemBooks(ctx, owner, language, started, starts, item)
	if err != nil {
		return domain.StudyPlacement{}, err
	}
	for i, book := range started {
		if !read[i] {
			continue
		}
		counts := map[domain.StudyItem]int{}
		if found[i] > 0 {
			counts[item] = found[i]
		}
		if book.BookID == current {
			signals.UpcomingCurrent = counts
			continue
		}
		signals.UpcomingOther = append(signals.UpcomingOther, domain.StudyBookUpcoming{BookID: book.BookID, LastRead: book.LastRead, Counts: counts})
	}
	return domain.StudyPlacementOf(item, signals), nil
}

// countUpcomingItemBooks counts how often the word comes up in each Started
// Book's upcoming text, by position in started, and which Books were read (a Book
// with no current completed analysis with ready counts yet is not). Each Book's
// count is an independent read, so the Books are read at once (#3677).
func (s *PostgresStore) countUpcomingItemBooks(ctx context.Context, owner, language string, started []studyStartedBook, starts map[string]studyUpcomingStart, item domain.StudyItem) (found []int, read []bool, err error) {
	found = make([]int, len(started))
	read = make([]bool, len(started))
	var group errgroup.Group
	group.SetLimit(upcomingReadConcurrency)
	for i, book := range started {
		start, ok := starts[book.BookID]
		if !ok {
			continue
		}
		read[i] = true
		group.Go(func() error {
			count, err := s.countUpcomingItem(ctx, owner, language, book.BookID, start, item)
			found[i] = count
			return err
		})
	}
	return found, read, group.Wait()
}

// upcomingMinPage is the fewest tokens a page reads while the horizon has room:
// a page's fixed cost is the same however few rows it returns, so the tail of
// the horizon is read in one page, not a run of ever smaller ones.
const upcomingMinPage = 5000

// upcomingPageSize is how many tokens one page reads while the horizon still has
// room for the given number of word tokens. Some tokens do not count (a
// person's name, an exclusion, a stopword), so a page reads a quarter past the
// room, which usually reaches the horizon in one page. A page never reads the
// 20,000 tokens a fixed size would: the Primer's 5,000-token horizon needs a
// quarter of that (#3677).
func upcomingPageSize(room int) int {
	return max(room+room/4, upcomingMinPage)
}

// countUpcomingItem counts how often the word comes up in one Book's upcoming
// text. It walks the same horizon as countUpcomingBook, the next
// domain.UpcomingHorizon word tokens, and reads pages only as long as the horizon
// still has room, so it stops as soon as the horizon is reached.
func (s *PostgresStore) countUpcomingItem(ctx context.Context, owner, language, bookID string, start studyUpcomingStart, item domain.StudyItem) (int, error) {
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens, count := 0, 0
	for tokens < domain.UpcomingHorizon {
		pageSize := upcomingPageSize(domain.UpcomingHorizon - tokens)
		rows, err := s.queries().ListStudyUpcomingOccurrencePage(ctx, sqlcgen.ListStudyUpcomingOccurrencePageParams{
			Owner: owner, Book: bookID, Language: language,
			FromOffset: start.Offset, FromSentence: start.Sentence,
			AfterSentence: afterSentence, AfterToken: afterToken, PageSize: pageSize,
		})
		if err != nil {
			return 0, fmt.Errorf("read the word's upcoming text: %w", err)
		}
		if len(rows) == 0 {
			return count, nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.pool, owner, bookID); err != nil {
				return 0, err
			}
			loaded = true
		}
		tokens, count = countUpcomingItemRows(structure, language, item, rows, tokens, count)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < pageSize {
			return count, nil
		}
	}
	return count, nil
}

// countUpcomingItemRows counts a page's effective word tokens from the tokens
// already counted, and the word's among them, and stops at the horizon.
func countUpcomingItemRows(structure domain.SnapshotStructure, language string, item domain.StudyItem, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens, count int) (int, int) {
	for _, row := range rows {
		if tokens >= domain.UpcomingHorizon {
			break
		}
		identity := lookupIdentity(structure, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos,
			Dependency: row.Dependency, LexicalDiscriminator: row.LexicalDiscriminator,
			CorrectedLemma: row.CorrectedLemma, Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		})
		if identity == nil || identity.Language != language {
			continue
		}
		tokens++
		if domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator) == item {
			count++
		}
	}
	return tokens, count
}
