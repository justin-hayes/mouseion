//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBookUpcomingWordsReturnsCountsFirstOccurrencesAndStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "upcoming-browse-read")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:browse"
	f := newUpcomingBook(t, ctx, store, owner.ID, "browse", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "browse", "zeta beta beta alpha", 0, 20)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "zeta beta", noun("zeta", 0, 4), noun("beta", 5, 9)),
			upcomingSentence(unit, 1, 10, "beta alpha", noun("beta", 10, 14), noun("alpha", 15, 20)),
		})

	text, err := store.BookUpcomingWords(ctx, owner.ID, "de", f.book.ID)
	require.NoError(t, err)
	assert.Zero(t, text.StartOffset)
	assert.Zero(t, text.StartSentence)
	assert.Equal(t, domain.StudyUpcomingWord{Count: 1, First: 0}, text.Words[f.word("zeta")])
	assert.Equal(t, domain.StudyUpcomingWord{Count: 2, First: 1}, text.Words[f.word("beta")])
	assert.Equal(t, domain.StudyUpcomingWord{Count: 1, First: 3}, text.Words[f.word("alpha")])

	start := f.anchorAt(1, domain.PositionPrecisionExact)
	anchored, err := store.BookUpcomingWords(ctx, owner.ID, "de", f.book.ID)
	require.NoError(t, err)
	assert.Equal(t, start, anchored.StartOffset)
	assert.Equal(t, int64(1), anchored.StartSentence)
	assert.NotContains(t, anchored.Words, f.word("zeta"))
	assert.Equal(t, domain.StudyUpcomingWord{Count: 1, First: 0}, anchored.Words[f.word("beta")])
	assert.Equal(t, domain.StudyUpcomingWord{Count: 1, First: 1}, anchored.Words[f.word("alpha")])

	missing, err := store.BookUpcomingWords(ctx, owner.ID, "de", uuid.NewString())
	require.NoError(t, err)
	assert.Zero(t, missing.StartOffset)
	assert.Empty(t, missing.Words)
	noLanguage, err := store.BookUpcomingWords(ctx, owner.ID, "", f.book.ID)
	require.NoError(t, err)
	assert.Empty(t, noLanguage.Words)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.BookUpcomingWords(cancelled, owner.ID, "de", f.book.ID)
	require.Error(t, err, "a cancelled read returns its error")
}
