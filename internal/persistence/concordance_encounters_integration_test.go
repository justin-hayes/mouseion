//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// seedStudiedLookupReadSpan gives a studied lookup Book one counting Read span
// over its first end rune offsets, started an hour ago.
func seedStudiedLookupReadSpan(t *testing.T, ctx context.Context, store *PostgresStore, owner, device string, book studiedLookupBook, end int64) {
	t.Helper()
	testutil.SeedBookReadSpan(t, ctx, store.Pool(), owner, device, book.bookID, book.runID, book.corpusID, book.unitID, 0, end, time.Now().UTC().Add(-time.Hour))
}

// TestStudyConcordanceLookupOmitEncountersSkipsEncounterHistory holds that a
// lemma lookup with OmitEncounters returns the same occurrences, order and
// paging as the same lookup without it, while marking no met occurrences and
// carrying no Encounter summaries.
func TestStudyConcordanceLookupOmitEncountersSkipsEncounterHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-concordance-omit-encounters")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-concordance-omit-encounters-device", "keyhash")
	require.NoError(t, err)

	words := make([]string, 30)
	for i := range words {
		words[i] = "haus"
	}
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Omit encounters", "studyomitencounters", "studyomitencountersdigest", words...)
	seedStudiedLookupReadSpan(t, ctx, store, owner.ID, device.ID, book, int64(len([]rune(strings.Join(words, " ")))))

	read := func(omit bool, page int) domain.ConcordanceResult {
		t.Helper()
		result, err := store.ListVocabularyConcordance(ctx, owner.ID, "de", domain.ConcordanceLookup{
			Language: "de", Term: "haus", Match: domain.ConcordanceMatchLemma,
			Priority: domain.ConcordancePriorityNone, Page: page, OmitEncounters: omit,
		})
		require.NoError(t, err)
		return result
	}
	comparePage := func(baseline, omitted domain.ConcordanceResult) {
		t.Helper()
		require.Equal(t, baseline.Page, omitted.Page)
		require.Equal(t, baseline.HasPrevious, omitted.HasPrevious)
		require.Equal(t, baseline.HasNext, omitted.HasNext)
		require.Equal(t, baseline.Revision, omitted.Revision)
		require.Equal(t, baseline.Match, omitted.Match)
		require.Equal(t, baseline.Term, omitted.Term)
		require.Equal(t, baseline.Forms, omitted.Forms)
		require.Equal(t, baseline.TocHidden, omitted.TocHidden)
		require.Equal(t, baseline.Continued, omitted.Continued)
		require.Empty(t, omitted.EncounterSummaries)
		require.Len(t, baseline.Occurrences, len(omitted.Occurrences))
		for i := range baseline.Occurrences {
			require.False(t, baseline.Occurrences[i].LastMet.IsZero(), "baseline occurrence %d is marked as met", i)
			require.True(t, omitted.Occurrences[i].LastMet.IsZero(), "omitted occurrence %d carries no mark", i)
			baseline.Occurrences[i].LastMet = omitted.Occurrences[i].LastMet
		}
		require.Equal(t, baseline.Occurrences, omitted.Occurrences, "omitting encounters leaves occurrences and order unchanged")
	}

	baseline, omitted := read(false, 1), read(true, 1)
	require.Len(t, baseline.Occurrences, 25)
	require.True(t, baseline.HasNext, "the first page has a next page")
	require.NotEmpty(t, baseline.EncounterSummaries, "the baseline lookup has Encounter summaries")
	require.Positive(t, baseline.EncounterSummaries[0].Count)
	comparePage(baseline, omitted)

	baseline, omitted = read(false, 2), read(true, 2)
	require.Len(t, baseline.Occurrences, 5)
	require.False(t, baseline.HasNext, "the second page has no next page")
	comparePage(baseline, omitted)
}

// TestReadByYouWithOmitEncountersBehavesAsReadByYouAlone holds that
// OmitEncounters is ignored when ReadByYou is set: that filter needs the
// history to decide membership, so its result is unchanged.
func TestReadByYouWithOmitEncountersBehavesAsReadByYouAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "read-by-you-omit-encounters")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "read-by-you-omit-encounters-device", "keyhash")
	require.NoError(t, err)

	words := []string{"haus", "buch", "haus", "haus", "haus"}
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Read by you", "readbyyouomitencounters", "readbyyouomitencountersdigest", words...)
	seedStudiedLookupReadSpan(t, ctx, store, owner.ID, device.ID, book, int64(len([]rune(words[0]))))

	read := func(omit bool) domain.ConcordanceResult {
		t.Helper()
		result, err := store.ListVocabularyConcordance(ctx, owner.ID, "de", domain.ConcordanceLookup{
			Language: "de", Term: "haus", Match: domain.ConcordanceMatchLemma,
			Priority: domain.ConcordancePriorityNone, Page: 1, ReadByYou: true, OmitEncounters: omit,
		})
		require.NoError(t, err)
		return result
	}
	readByYou := read(false)
	require.NotEmpty(t, readByYou.Occurrences, "the fixture's read occurrence is returned")
	require.NotEmpty(t, readByYou.EncounterSummaries, "ReadByYou carries the Encounter summary")
	require.Positive(t, readByYou.EncounterSummaries[0].Count)
	require.Equal(t, readByYou, read(true), "OmitEncounters is ignored when ReadByYou is set")
}
