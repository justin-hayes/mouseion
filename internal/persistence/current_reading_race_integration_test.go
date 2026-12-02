//go:build integration

package persistence

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	currentReadingRaceLemma   = "race-lemma"
	currentReadingRaceTimeout = 30 * time.Second
)

// raceCurrentReadingTransitions releases every transition at once and returns
// their errors in argument order. The race, not the fixture setup, is bounded
// so a transition that blocks forever fails the test instead of hanging the
// suite.
func raceCurrentReadingTransitions(t *testing.T, ctx context.Context, transitions ...func(context.Context) error) []error {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, currentReadingRaceTimeout)
	defer cancel()
	start := make(chan struct{})
	errs := make([]error, len(transitions))
	var wait sync.WaitGroup
	wait.Add(len(transitions))
	for i, transition := range transitions {
		go func() {
			defer wait.Done()
			<-start
			errs[i] = transition(ctx)
		}()
	}
	close(start)
	done := make(chan struct{})
	go func() {
		wait.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		require.FailNow(t, "concurrent current-reading transitions did not finish", ctx.Err().Error())
	}
	return errs
}

// requireOneRaceWinner asserts exactly one transition succeeded and returns its
// index. Every loser must fail with one of the allowed errors.
func requireOneRaceWinner(t *testing.T, errs []error, allowedLoserErrs ...error) int {
	t.Helper()
	winner := -1
	for i, err := range errs {
		if err == nil {
			require.Equal(t, -1, winner, "more than one transition won: %v", errs)
			winner = i
		}
	}
	require.NotEqual(t, -1, winner, "no transition won: %v", errs)
	for i, err := range errs {
		if i == winner {
			continue
		}
		matched := false
		for _, allowed := range allowedLoserErrs {
			matched = matched || errors.Is(err, allowed)
		}
		require.True(t, matched, "loser %d failed with an unexpected error: %v", i, err)
	}
	return winner
}

// requireCurrentReadingStateConsistent asserts the language holds at most one
// Current reading.
func requireCurrentReadingStateConsistent(t *testing.T, ctx context.Context, store *PostgresStore, owner string) domain.CurrentReading {
	t.Helper()
	var currentRows int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM primary_goals WHERE owner_id=$1 AND language='de'`, owner).Scan(&currentRows))
	require.LessOrEqual(t, currentRows, 1, "more than one Current reading for the language")
	return domain.CurrentReading{OwnerID: owner, Language: "de", BookID: currentReadingRoleBook(t, ctx, store, owner, "de")}
}

// currentReadingRoleBook reads the retired Current reading role directly. The
// role still exists until its own ticket, but GetCurrentReading now returns the
// reading state projection's answer instead.
func currentReadingRoleBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, language string) string {
	t.Helper()
	var book string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT COALESCE((SELECT book_id::text FROM primary_goals WHERE owner_id=$1 AND language=$2),'')`, owner, language).Scan(&book))
	return book
}

// seedCurrentReadingRole records the retired Current reading role for the Book,
// so the transitions that still act on it have a reading.
func seedCurrentReadingRole(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, bookID string) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,$2,$3) ON CONFLICT (owner_id,language) DO UPDATE SET book_id=EXCLUDED.book_id`, owner, language, bookID)
	require.NoError(t, err)
}

// requireCompletions asserts how many completions Reading history holds for the
// Book, and that the Book's disposition is the one Finish or End leaves.
func requireCompletions(t *testing.T, ctx context.Context, store *PostgresStore, owner, bookID string, want int) {
	t.Helper()
	var completions int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM reading_history WHERE owner_id=$1 AND language='de' AND book_id=$2`, owner, bookID).Scan(&completions))
	assert.Equal(t, want, completions, "completions recorded")
	disposition := domain.BookDispositionToRead
	if want > 0 {
		disposition = domain.BookDispositionInbox
	}
	assert.Equal(t, disposition, mustBookDisposition(t, store, owner, bookID))
}

type currentReadingRaceFixture struct {
	owner string
	books []domain.Book
}

// newCurrentReadingRaceFixture creates bookCount analyzed To Read German Books.
func newCurrentReadingRaceFixture(t *testing.T, ctx context.Context, store *PostgresStore, name string, bookCount int) currentReadingRaceFixture {
	t.Helper()
	owner, err := store.CreateUser(ctx, name, false)
	require.NoError(t, err)
	fixture := currentReadingRaceFixture{owner: owner.ID}
	for i := range bookCount {
		suffix := name + "-" + string(rune('a'+i))
		book, source := createReadingFixture(t, ctx, store, owner.ID, suffix)
		makeAnalyzedToReadBook(t, ctx, store, book, source)
		fixture.books = append(fixture.books, book)
	}
	return fixture
}

func TestConcurrentCurrentReadingEndAndFinishKeepOneWinner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	fixture := newCurrentReadingRaceFixture(t, ctx, store, "race-end-finish", 1)
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, fixture.owner, fixture.books[0].ID)
	require.NoError(t, err)
	initial := fixture.books[0]

	const endIndex, finishIndex = 0, 1
	errs := raceCurrentReadingTransitions(t, ctx,
		func(ctx context.Context) error {
			return store.EndCurrentReading(ctx, fixture.owner, "de")
		},
		func(ctx context.Context) error {
			_, err := store.FinishCurrentReading(ctx, fixture.owner, "de")
			return err
		},
	)
	// The loser finds no current reading.
	winner := requireOneRaceWinner(t, errs, ErrNotFound)

	current := requireCurrentReadingStateConsistent(t, ctx, store, fixture.owner)
	assert.Empty(t, current.BookID, "the winning transition ended the Current reading")
	switch winner {
	case endIndex:
		requireCompletions(t, ctx, store, fixture.owner, initial.ID, 0)
	case finishIndex:
		requireCompletions(t, ctx, store, fixture.owner, initial.ID, 1)
	}
}

func TestConcurrentCurrentReadingFinishesRecordOneCompletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, Migrate)
	store := openIntegrationStore(t, ctx, databaseURL)
	fixture := newCurrentReadingRaceFixture(t, ctx, store, "race-finish-finish", 1)
	_, err := store.Pool().Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, fixture.owner, fixture.books[0].ID)
	require.NoError(t, err)

	finish := func(ctx context.Context) error {
		_, err := store.FinishCurrentReading(ctx, fixture.owner, "de")
		return err
	}
	errs := raceCurrentReadingTransitions(t, ctx, finish, func(ctx context.Context) error { return finish(ctx) })
	requireOneRaceWinner(t, errs, ErrNotFound)
	requireCompletions(t, ctx, store, fixture.owner, fixture.books[0].ID, 1)
}
