package persistence

import (
	"context"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ReadingProjection gathers the stored facts of the owner's Books in Reading in
// one round of queries and returns the reading state projection (ADR 0153):
// membership, completions, the Book status reports of linked Document digests,
// and the Page visits that give each Reading day's Reading time.
func (s *PostgresStore) ReadingProjection(ctx context.Context, owner string) (domain.ReadingProjection, error) {
	return loadReadingProjection(ctx, s.queries(), owner)
}

// loadReadingProjection is ReadingProjection over any query set, so a caller
// inside a transaction reads the same facts it holds locks against.
func loadReadingProjection(ctx context.Context, q *sqlcgen.Queries, owner string) (domain.ReadingProjection, error) {
	books, err := q.ListReadingProjectionBooks(ctx, owner)
	if err != nil {
		return domain.ReadingProjection{}, fmt.Errorf("load Books in Reading: %w", err)
	}
	facts := domain.ReadingFacts{Books: make([]domain.BookReadingFacts, 0, len(books))}
	index := make(map[string]int, len(books))
	for _, book := range books {
		index[book.BookID] = len(facts.Books)
		facts.Books = append(facts.Books, domain.BookReadingFacts{
			BookID:    book.BookID,
			Language:  book.Language,
			Classical: book.Classical,
		})
	}
	if err := appendReadingCompletions(ctx, q, owner, index, facts.Books); err != nil {
		return domain.ReadingProjection{}, err
	}
	if err := appendReadingStatusReports(ctx, q, owner, index, facts.Books); err != nil {
		return domain.ReadingProjection{}, err
	}
	if err := appendReadingSpans(ctx, q, owner, index, facts.Books); err != nil {
		return domain.ReadingProjection{}, err
	}
	return domain.ProjectReadingState(facts), nil
}

func appendReadingCompletions(ctx context.Context, q *sqlcgen.Queries, owner string, index map[string]int, books []domain.BookReadingFacts) error {
	completions, err := q.ListReadingProjectionCompletions(ctx, owner)
	if err != nil {
		return fmt.Errorf("load Reading completions: %w", err)
	}
	for _, completion := range completions {
		i, ok := index[completion.BookID]
		if !ok {
			continue
		}
		books[i].Completions = append(books[i].Completions, domain.ReadingCompletion{
			CompletedAt: completion.CompletedAt,
			Source:      domain.ReadingCompletionSource(completion.Source),
			DeviceID:    completion.DeviceID,
		})
	}
	return nil
}

func appendReadingStatusReports(ctx context.Context, q *sqlcgen.Queries, owner string, index map[string]int, books []domain.BookReadingFacts) error {
	reports, err := q.ListReadingProjectionStatusReports(ctx, owner)
	if err != nil {
		return fmt.Errorf("load Book status reports: %w", err)
	}
	for _, report := range reports {
		i, ok := index[report.BookID]
		if !ok {
			continue
		}
		statusDate := ""
		if report.StatusDate.Valid {
			statusDate = report.StatusDate.Time.Format(time.DateOnly)
		}
		books[i].StatusReports = append(books[i].StatusReports, domain.BookStatusReport{
			Digest:     report.DocumentDigest,
			DeviceID:   report.DeviceID,
			Status:     domain.BookStatus(report.Status),
			StatusDate: statusDate,
			ObservedAt: report.ObservedAt,
		})
	}
	return nil
}

func appendReadingSpans(ctx context.Context, q *sqlcgen.Queries, owner string, index map[string]int, books []domain.BookReadingFacts) error {
	spans, err := q.ListReadingProjectionDaySpans(ctx, sqlcgen.ListReadingProjectionDaySpansParams{
		Zone: domain.StudyTimeZone, StartHour: domain.StudyDayStartHour, Owner: owner,
	})
	if err != nil {
		return fmt.Errorf("load Reading day spans: %w", err)
	}
	for _, span := range spans {
		i, ok := index[span.BookID]
		if !ok {
			continue
		}
		books[i].Spans = append(books[i].Spans, domain.ReadingDaySpan{
			Day:       span.Day.Time.Format(time.DateOnly),
			StartDate: span.StartDate.Time.Format(time.DateOnly),
			Total:     time.Duration(span.Seconds) * time.Second,
			LatestEnd: span.LatestEnd,
		})
	}
	return nil
}

// readingBucket is the projection's bucket for one Book, when it is in Reading.
func readingBucket(projection domain.ReadingProjection, bookID string) domain.ReadingBucket {
	for _, book := range projection.Books {
		if book.BookID == bookID {
			return book.Bucket
		}
	}
	return ""
}

// readingCurrentBookIDs is the projection's Current reading in each language,
// keyed by Book ID.
func readingCurrentBookIDs(projection domain.ReadingProjection) map[string]bool {
	current := make(map[string]bool, len(projection.Current))
	for _, candidate := range projection.Current {
		current[candidate.BookID] = true
	}
	return current
}

// readingLastReads is the projection's Last read for each Book that has one,
// keyed by Book ID.
func readingLastReads(projection domain.ReadingProjection) map[string]*time.Time {
	lastReads := make(map[string]*time.Time, len(projection.Books))
	for _, book := range projection.Books {
		if book.LastRead != nil {
			lastReads[book.BookID] = book.LastRead
		}
	}
	return lastReads
}
