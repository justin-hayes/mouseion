//go:build integration && budget

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyReadingSignalsBudget is how long the language-wide reading signals may
// take on a library of several novel-length Started Books. The read is the input
// of every batch offer and every planning run, and of the New-word reason per
// card shown; it must stay interactive (spec #3261, Further Notes). Before the
// horizon bound it measured about 3.1 s for four 100,000-token Books on a
// 16-core machine, nearly all of it reading the rest of each Book once. Reading
// only to the horizon in keyset pages brought it to about 0.19 s; the budget
// keeps a loaded CI machine's headroom while still catching a return to a read
// per Book.
const studyReadingSignalsBudget = 500 * time.Millisecond

// TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks seeds four Started
// Books of about 100,000 tokens each, the shape of a learner's open novels, and
// holds that the language-wide read, the tier Book read and the stream ordering
// stay interactive. Before the batched read, the store ran one query per Started
// Book and recomputed each placement per comparison.
func TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "reading-signals-scale", false)
	require.NoError(t, err)
	books := seedReadingSignalsScale(t, ctx, store, owner.ID)

	started := time.Now()
	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	signalsElapsed := time.Since(started)
	require.NoError(t, err)
	require.Len(t, signals.Unread, len(books), "every Started Book contributes an unread start")
	require.Len(t, signals.UpcomingOther, len(books)-1)
	assert.NotEmpty(t, signals.UpcomingCurrent)
	t.Logf("StudyReadingSignals over %d books (%d tokens) took %s", len(books), len(books)*readingSignalsScaleLibrary.units*readingSignalsScaleLibrary.sentencesPerUnit*10, signalsElapsed)
	assert.Less(t, signalsElapsed, studyReadingSignalsBudget)

	var item domain.StudyItem
	for identity, count := range signals.UpcomingCurrent {
		if count >= domain.UpcomingMinCount {
			item = identity
			break
		}
	}
	require.NotEmpty(t, item)
	started = time.Now()
	tierBook, err := store.StudyTierBook(ctx, owner.ID, item)
	tierElapsed := time.Since(started)
	require.NoError(t, err)
	assert.Equal(t, books[0], tierBook, "a tier-2 word names the Current reading")
	t.Logf("StudyTierBook took %s", tierElapsed)
	assert.Less(t, tierElapsed, studyReadingSignalsBudget)

	candidates, err := store.ListStudyCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	started = time.Now()
	order := domain.OrderStudyStream(candidates, signals)
	orderElapsed := time.Since(started)
	require.Len(t, order.Candidates, len(candidates))
	t.Logf("OrderStudyStream over %d candidates took %s", len(candidates), orderElapsed)
	assert.Less(t, orderElapsed, studyReadingSignalsBudget)
}
