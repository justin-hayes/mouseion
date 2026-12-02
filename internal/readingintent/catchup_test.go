package readingintent

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCatchUpStore serves the Book index, each owner's reading state, and one
// detail per Book. A Book in details is loaded whatever its index entry; a
// missing detail is not found.
type fakeCatchUpStore struct {
	books     []domain.Book
	details   map[string]domain.MyBook
	loadErr   error
	listErr   error
	loaded    []string
	projected []string
}

func (f *fakeCatchUpStore) ListBooksInReading(context.Context) ([]domain.Book, error) {
	return f.books, f.listErr
}

func (f *fakeCatchUpStore) ReadingProjection(_ context.Context, owner string) (domain.ReadingProjection, error) {
	f.projected = append(f.projected, owner)
	return domain.ReadingProjection{}, nil
}

func (f *fakeCatchUpStore) GetBookDetailInProjection(_ context.Context, owner, bookID string, _ domain.ReadingProjection) (domain.MyBook, error) {
	f.loaded = append(f.loaded, owner+"/"+bookID)
	if f.loadErr != nil {
		return domain.MyBook{}, f.loadErr
	}
	book, ok := f.details[owner+"/"+bookID]
	if !ok {
		return domain.MyBook{}, domain.ErrNotFound
	}
	return book, nil
}

// catchUpPreparation records every Book the catch-up submits.
type catchUpPreparation struct {
	books []domain.MyBook
}

func (r *catchUpPreparation) Prepare(_ context.Context, _ string, book domain.MyBook) Submission {
	r.books = append(r.books, book)
	return Submission{Kind: SubmissionQueued, Book: book}
}

func bookIdentity(id string) domain.Book {
	return domain.Book{ID: id, OwnerID: "owner"}
}

func TestCatchUpPreparesOnlyBooksWithoutCurrentAnalysis(t *testing.T) {
	t.Parallel()
	preparedBook, analysedBook := classicalBook(), analyzedBook()
	preparedBook.Book.ID, analysedBook.Book.ID = "prepared", "analysed"
	store := &fakeCatchUpStore{
		books: []domain.Book{bookIdentity("prepared"), bookIdentity("analysed"), bookIdentity("removed")},
		details: map[string]domain.MyBook{
			"owner/prepared": preparedBook,
			"owner/analysed": analysedBook,
		},
	}
	preparation := &catchUpPreparation{}
	catchUp := NewCatchUp(store, preparation)

	require.NoError(t, catchUp.Run(context.Background()))

	require.Len(t, preparation.books, 1, "only the unprepared Book reaches preparation")
	assert.Equal(t, "prepared", preparation.books[0].Book.ID)
	assert.Equal(t, []string{"owner/prepared", "owner/analysed", "owner/removed"}, store.loaded, "every indexed Book is loaded, including a removed one")
	assert.Equal(t, []string{"owner"}, store.projected, "the owner's reading state is loaded once for all their Books")
}

func TestCatchUpKeepsGoingAfterABookLoadFailure(t *testing.T) {
	t.Parallel()
	ready := classicalBook()
	ready.Book.ID = "ready"
	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("broken"), bookIdentity("ready")},
		details: map[string]domain.MyBook{"owner/ready": ready},
	}
	preparation := &catchUpPreparation{}
	catchUp := NewCatchUp(&failingDetailStore{store: store, err: errors.New("database unavailable")}, preparation)

	require.NoError(t, catchUp.Run(context.Background()), "one Book's load failure never stops the rest")
	require.Len(t, preparation.books, 1)
	assert.Equal(t, "ready", preparation.books[0].Book.ID)
}

// failingDetailStore fails the first detail read and delegates the rest.
type failingDetailStore struct {
	store *fakeCatchUpStore
	err   error
	fail  bool
}

func (f *failingDetailStore) ListBooksInReading(ctx context.Context) ([]domain.Book, error) {
	return f.store.ListBooksInReading(ctx)
}

func (f *failingDetailStore) ReadingProjection(ctx context.Context, owner string) (domain.ReadingProjection, error) {
	return f.store.ReadingProjection(ctx, owner)
}

func (f *failingDetailStore) GetBookDetailInProjection(ctx context.Context, owner, bookID string, projection domain.ReadingProjection) (domain.MyBook, error) {
	if !f.fail {
		f.fail = true
		return domain.MyBook{}, f.err
	}
	return f.store.GetBookDetailInProjection(ctx, owner, bookID, projection)
}

func TestCatchUpReturnsIndexFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	catchUp := NewCatchUp(&fakeCatchUpStore{listErr: boom}, &catchUpPreparation{})

	err := catchUp.Run(context.Background())

	require.ErrorIs(t, err, boom)
}

func TestCatchUpRequiresItsCollaborators(t *testing.T) {
	t.Parallel()
	require.Error(t, (&CatchUp{}).Run(context.Background()))
	require.Error(t, NewCatchUp(&fakeCatchUpStore{}, nil).Run(context.Background()))
}
