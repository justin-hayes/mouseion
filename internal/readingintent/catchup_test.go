package readingintent

import (
	bytesbuffer "bytes"
	"context"
	"errors"
	"log"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeCatchUpStore serves the Book index, each owner's reading state, and one
// detail per Book. A Book in details is loaded whatever its index entry; a
// missing detail is not found. generated names the Books whose current content
// revision already has a generated Library file.
type fakeCatchUpStore struct {
	books          []domain.Book
	details        map[string]domain.MyBook
	generated      map[string]bool
	loadErr        error
	listErr        error
	loaded         []string
	projected      []string
	generatedCalls []string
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

func (f *fakeCatchUpStore) HasCurrentGeneratedLibraryFile(_ context.Context, owner, bookID string) (bool, error) {
	f.generatedCalls = append(f.generatedCalls, owner+"/"+bookID)
	return f.generated[owner+"/"+bookID], nil
}

// catchUpPreparation records every Book the catch-up submits.
type catchUpPreparation struct {
	books []domain.MyBook
}

func (r *catchUpPreparation) Prepare(_ context.Context, _ string, book domain.MyBook) Submission {
	r.books = append(r.books, book)
	return Submission{Kind: SubmissionQueued, Book: book}
}

// catchUpGeneration records every Book the catch-up asks for a device file.
type catchUpGeneration struct {
	books  []string
	handle domain.ClassicalGenerationHandle
	err    error
}

func (g *catchUpGeneration) SubmitClassicalGeneration(_ context.Context, _, bookID string) (domain.ClassicalGenerationHandle, error) {
	g.books = append(g.books, bookID)
	return g.handle, g.err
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
	generation := &catchUpGeneration{handle: domain.ClassicalGenerationHandle{JobID: 11, Queued: true}}
	catchUp := NewCatchUp(store, preparation, generation)

	require.NoError(t, catchUp.Run(context.Background()))
	require.NoError(t, catchUp.RunGeneration(context.Background()))

	require.Len(t, preparation.books, 1, "only the unprepared Book reaches preparation")
	assert.Equal(t, "prepared", preparation.books[0].Book.ID)
	assert.Equal(t, []string{"analysed"}, generation.books, "the prepared Book with an analysis in effect gets generation")
	assert.Equal(t, []string{"owner/prepared", "owner/analysed", "owner/removed", "owner/prepared", "owner/analysed", "owner/removed"}, store.loaded,
		"each sweep loads every indexed Book, including a removed one")
	assert.Equal(t, []string{"owner", "owner"}, store.projected, "each sweep loads the owner's reading state once for all their Books")
}

func TestCatchUpQueuesGenerationForAPreparedClassicalBook(t *testing.T) {
	t.Parallel()
	book := analyzedBook()
	book.Book.ID = "prepared"
	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("prepared")},
		details: map[string]domain.MyBook{"owner/prepared": book},
	}
	generation := &catchUpGeneration{handle: domain.ClassicalGenerationHandle{JobID: 11, Queued: true}}
	catchUp := NewCatchUp(store, &catchUpPreparation{}, generation)

	require.NoError(t, catchUp.RunGeneration(context.Background()))

	assert.Equal(t, []string{"prepared"}, generation.books, "a prepared classical Book gets a generation submission")
	assert.Equal(t, []string{"owner/prepared"}, store.generatedCalls, "the catch-up checks for an existing generated file first")
}

func TestCatchUpSkipsGenerationWhenTheBookIsNotEligible(t *testing.T) {
	t.Parallel()
	withdrawn := analyzedBook()
	withdrawn.Book.ID = "withdrawn"
	withdrawn.ReadingUnit.Withdrawn = true
	epub := analyzedBook()
	epub.Book.ID = "epub"
	epub.ReadingUnit = nil
	hasFile := analyzedBook()
	hasFile.Book.ID = "has-file"
	unprepared := classicalBook()
	unprepared.Book.ID = "unprepared"

	store := &fakeCatchUpStore{
		books: []domain.Book{bookIdentity("withdrawn"), bookIdentity("epub"), bookIdentity("has-file"), bookIdentity("unprepared")},
		details: map[string]domain.MyBook{
			"owner/withdrawn": withdrawn, "owner/epub": epub, "owner/has-file": hasFile, "owner/unprepared": unprepared,
		},
		generated: map[string]bool{"owner/has-file": true},
	}
	generation := &catchUpGeneration{handle: domain.ClassicalGenerationHandle{JobID: 1, Queued: true}}
	catchUp := NewCatchUp(store, &catchUpPreparation{}, generation)

	require.NoError(t, catchUp.RunGeneration(context.Background()))

	assert.Empty(t, generation.books, "a withdrawn, EPUB, already-generated, or unprepared Book queues no generation")
}

func TestCatchUpSkipsGenerationWhenAJobIsAlreadyQueued(t *testing.T) {
	t.Parallel()
	book := analyzedBook()
	book.Book.ID = "queued"
	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("queued")},
		details: map[string]domain.MyBook{"owner/queued": book},
	}
	generation := &catchUpGeneration{handle: domain.ClassicalGenerationHandle{JobID: 9, Queued: true}}
	catchUp := NewCatchUp(store, &catchUpPreparation{}, generation)

	require.NoError(t, catchUp.RunGeneration(context.Background()))

	require.Len(t, generation.books, 1, "the catch-up submits once; River's ensure-once reuses the live job")
}

func TestCatchUpKeepsGoingAfterAGenerationFailure(t *testing.T) {
	t.Parallel()
	broken, ready := analyzedBook(), analyzedBook()
	broken.Book.ID, ready.Book.ID = "broken", "ready"
	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("broken"), bookIdentity("ready")},
		details: map[string]domain.MyBook{"owner/broken": broken, "owner/ready": ready},
	}
	generation := &failingGeneration{err: errors.New("database unavailable")}
	catchUp := NewCatchUp(store, &catchUpPreparation{}, generation)

	require.NoError(t, catchUp.RunGeneration(context.Background()), "one Book's generation failure never stops the rest")
	assert.Equal(t, []string{"broken", "ready"}, generation.books)
}

// failingGeneration fails the first submission and delegates the rest.
type failingGeneration struct {
	err   error
	fail  bool
	books []string
}

func (f *failingGeneration) SubmitClassicalGeneration(_ context.Context, _, bookID string) (domain.ClassicalGenerationHandle, error) {
	f.books = append(f.books, bookID)
	if !f.fail {
		f.fail = true
		return domain.ClassicalGenerationHandle{}, f.err
	}
	return domain.ClassicalGenerationHandle{JobID: 2, Queued: true}, nil
}

func TestCatchUpKeepsGoingAfterAGeneratedFileReadFailure(t *testing.T) {
	t.Parallel()
	broken, ready := analyzedBook(), analyzedBook()
	broken.Book.ID, ready.Book.ID = "broken", "ready"
	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("broken"), bookIdentity("ready")},
		details: map[string]domain.MyBook{"owner/broken": broken, "owner/ready": ready},
	}
	generation := &catchUpGeneration{handle: domain.ClassicalGenerationHandle{JobID: 2, Queued: true}}
	catchUp := NewCatchUp(&failingGeneratedFileStore{store: store, err: errors.New("database unavailable")}, &catchUpPreparation{}, generation)

	require.NoError(t, catchUp.RunGeneration(context.Background()))
	assert.Equal(t, []string{"ready"}, generation.books, "one Book's generated-file read failure never stops the rest")
}

// failingGeneratedFileStore fails the first generated-file read and delegates
// the rest.
type failingGeneratedFileStore struct {
	store *fakeCatchUpStore
	err   error
	fail  bool
}

func (f *failingGeneratedFileStore) ListBooksInReading(ctx context.Context) ([]domain.Book, error) {
	return f.store.ListBooksInReading(ctx)
}

func (f *failingGeneratedFileStore) ReadingProjection(ctx context.Context, owner string) (domain.ReadingProjection, error) {
	return f.store.ReadingProjection(ctx, owner)
}

func (f *failingGeneratedFileStore) GetBookDetailInProjection(ctx context.Context, owner, bookID string, projection domain.ReadingProjection) (domain.MyBook, error) {
	return f.store.GetBookDetailInProjection(ctx, owner, bookID, projection)
}

func (f *failingGeneratedFileStore) HasCurrentGeneratedLibraryFile(ctx context.Context, owner, bookID string) (bool, error) {
	if !f.fail {
		f.fail = true
		return false, f.err
	}
	return f.store.HasCurrentGeneratedLibraryFile(ctx, owner, bookID)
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
	catchUp := NewCatchUp(&failingDetailStore{store: store, err: errors.New("database unavailable")}, preparation, &catchUpGeneration{})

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

func (f *failingDetailStore) HasCurrentGeneratedLibraryFile(ctx context.Context, owner, bookID string) (bool, error) {
	return f.store.HasCurrentGeneratedLibraryFile(ctx, owner, bookID)
}

func TestCatchUpReturnsIndexFailure(t *testing.T) {
	t.Parallel()
	boom := errors.New("database unavailable")
	catchUp := NewCatchUp(&fakeCatchUpStore{listErr: boom}, &catchUpPreparation{}, &catchUpGeneration{})

	err := catchUp.Run(context.Background())

	require.ErrorIs(t, err, boom)
}

func TestCatchUpRequiresItsCollaborators(t *testing.T) {
	t.Parallel()
	require.Error(t, (&CatchUp{}).Run(context.Background()))
	require.Error(t, NewCatchUp(&fakeCatchUpStore{}, nil, &catchUpGeneration{}).Run(context.Background()))
	require.Error(t, (&CatchUp{}).RunGeneration(context.Background()))
	require.Error(t, NewCatchUp(&fakeCatchUpStore{}, &catchUpPreparation{}, nil).RunGeneration(context.Background()))
}

// unknownSubmissionPreparation reports a kind no current code produces, so the
// catch-up's fall-through is exercised.
type unknownSubmissionPreparation struct{}

func (unknownSubmissionPreparation) Prepare(context.Context, string, domain.MyBook) Submission {
	return Submission{Kind: SubmissionKind(99)}
}

// TestCatchUpLogsAnUnknownSubmissionKind pins the fall-through: a kind this
// build does not know is logged, never silently queued.
func TestCatchUpLogsAnUnknownSubmissionKind(t *testing.T) {
	var logged bytesbuffer.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(previous) })

	store := &fakeCatchUpStore{
		books:   []domain.Book{bookIdentity("book-1")},
		details: map[string]domain.MyBook{"owner/book-1": {Book: bookIdentity("book-1")}},
	}
	catchUp := NewCatchUp(store, unknownSubmissionPreparation{}, nil)
	require.NoError(t, catchUp.Run(context.Background()))
	assert.Contains(t, logged.String(), "kind=99")
}
