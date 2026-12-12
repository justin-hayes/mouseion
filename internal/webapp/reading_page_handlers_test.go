package webapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// readingViewReadingStore is the Reading read model buildReadingView walks, and
// lets a test fail the Current reading's Book read.
type readingViewReadingStore struct {
	ReadingStore
	current domain.CurrentReading
	books   []domain.SourceMaterialSummary
	bookErr error
}

func (s readingViewReadingStore) GetCurrentReadingAcrossLanguages(context.Context, string) (domain.CurrentReading, error) {
	return s.current, nil
}

func (s readingViewReadingStore) ListSourceMaterials(context.Context, string) ([]domain.SourceMaterialSummary, error) {
	return s.books, nil
}

func (s readingViewReadingStore) GetBook(context.Context, string, string) (domain.Book, error) {
	return domain.Book{}, s.bookErr
}

// readingViewMyBooksStore fails the Reading-position read addReadingPosition
// makes once the hero's Book is in the index.
type readingViewMyBooksStore struct {
	MyBooksStore
	positionErr error
}

func (s readingViewMyBooksStore) GetBookDetailWithChapter(context.Context, string, string) (domain.MyBook, error) {
	return domain.MyBook{}, s.positionErr
}

func readingViewHandler(store StoreDependencies, now time.Time) *Handler {
	return &Handler{services: Services{Clock: func() time.Time { return now }, Store: store}}
}

// A Current reading whose Book the read model does not carry and whose Book
// read fails leaves the page with the error instead of a half-built hero.
func TestBuildReadingViewReportsAFailedCurrentBookRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 12, 9, 0, 0, 0, time.UTC)
	current := domain.CurrentReading{OwnerID: "owner", BookID: "missing", CreatedAt: now, UpdatedAt: now}
	h := readingViewHandler(StoreDependencies{
		Reading: readingViewReadingStore{current: current, bookErr: errors.New("book read failed")},
	}, now)

	_, err := h.buildReadingView(t.Context(), "owner", nil)
	require.ErrorContains(t, err, "book read failed")
}

// A failed Reading-position read after the hero's Book is found leaves the page
// with the error instead of a hero with no position.
func TestBuildReadingViewReportsAFailedReadingPositionRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.December, 12, 9, 0, 0, 0, time.UTC)
	current := domain.CurrentReading{OwnerID: "owner", BookID: "present", CreatedAt: now, UpdatedAt: now}
	book := domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "present", OwnerID: "owner"}}
	h := readingViewHandler(StoreDependencies{
		Reading: readingViewReadingStore{current: current, books: []domain.SourceMaterialSummary{book}},
		MyBooks: readingViewMyBooksStore{positionErr: errors.New("position read failed")},
	}, now)

	_, err := h.buildReadingView(t.Context(), "owner", nil)
	require.ErrorContains(t, err, "position read failed")
}
