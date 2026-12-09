//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAMultiwordLookupCountsTowardsEachWordItListsOnce holds spec #3611: a
// Lookup of a Multiword token (zum = zu + buch, which share its span) counts
// once towards each of its words that has an effective identity, in the
// persistence read every consumer shares: the language-wide counts that order
// Study, the per-identity counts and the Study evidence page's Lookup events.
func TestAMultiwordLookupCountsTowardsEachWordItListsOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "multiword-lookup-counts")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "multiword-lookup-counts-palma", "keyhash")
	require.NoError(t, err)

	const digest = "multiwordlookupcounts"
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Multiword", "multiword-counts", digest, "zu", "buch", "haus")
	// zu and buch are the two words of the Multiword token zum: the second
	// shares the first's span, as the analyzer reports a token's words.
	zu := book.tokens["zu"][0]
	_, err = store.Pool().Exec(ctx, `UPDATE corpus_tokens SET start_offset=$3, end_offset=$4
		WHERE owner_id=$1 AND corpus_id=$2 AND sentence_ordinal=0 AND token_ordinal=1`, owner.ID, book.corpusID, zu.start, zu.end)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO corpus_multiword_tokens
		(owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, written_form, start_offset, end_offset)
		VALUES ($1, $2, $3, 0, 0, 1, 'zum', $4, $5)`, owner.ID, book.runID, book.corpusID, zu.start, zu.end)
	require.NoError(t, err)
	book.tokens["zum"] = book.tokens["zu"]

	first := time.Now().UTC().Truncate(time.Second).Add(-3 * time.Hour)
	older, newer := first, first.Add(time.Minute)
	recordLookups(t, ctx, store, owner.ID, device.ID, digest,
		domain.Lookup{Word: "zum", LookedUpAt: older},
		domain.Lookup{Word: "zum", LookedUpAt: newer},
		domain.Lookup{Word: "Haus", LookedUpAt: first.Add(2 * time.Minute)})
	resolveLookup(t, ctx, store, owner.ID, digest, "zum", book)
	resolveLookup(t, ctx, store, owner.ID, digest, "Haus", book)

	zuItem := domain.WordItem("de", "zu", "NOUN", "")
	buchItem := domain.WordItem("de", "buch", "NOUN", "")
	tuchItem := domain.WordItem("de", "tuch", "NOUN", "")
	hausItem := domain.WordItem("de", "haus", "NOUN", "")

	languageCounts := func(t *testing.T) map[domain.StudyItem]int {
		t.Helper()
		counts, err := languageLookupCounts(ctx, store.Pool(), owner.ID, "de")
		require.NoError(t, err)
		return counts
	}
	identityCounts := func(t *testing.T) map[domain.LookupIdentity]int64 {
		t.Helper()
		counts, err := identityLookupCounts(ctx, store.Pool(), owner.ID, "de", []domain.LookupIdentity{
			{Language: "de", CanonicalLemma: "zu", UPOS: "NOUN"},
			{Language: "de", CanonicalLemma: "buch", UPOS: "NOUN"},
			{Language: "de", CanonicalLemma: "tuch", UPOS: "NOUN"},
		})
		require.NoError(t, err)
		return counts
	}
	evidenceLookups := func(t *testing.T) map[domain.StudyItem]domain.StudyEvidenceEvent {
		t.Helper()
		facts, err := store.StudyEvidence(ctx, owner.ID, "de")
		require.NoError(t, err)
		events := map[domain.StudyItem]domain.StudyEvidenceEvent{}
		for _, event := range facts.Events {
			if event.Kind == domain.StudyEvidenceLookup {
				require.NotContains(t, events, event.Identity, "one Lookup event per word and occurrence")
				events[event.Identity] = event
			}
		}
		return events
	}

	t.Run("two words with identities count once each, however many Lookups name the occurrence", func(t *testing.T) {
		counts := languageCounts(t)
		assert.Equal(t, 1, counts[zuItem])
		assert.Equal(t, 1, counts[buchItem])
		assert.Equal(t, 1, counts[hausItem], "a Lookup outside a Multiword token counts as before")
		assert.Equal(t, map[domain.LookupIdentity]int64{
			{Language: "de", CanonicalLemma: "zu", UPOS: "NOUN"}:   1,
			{Language: "de", CanonicalLemma: "buch", UPOS: "NOUN"}: 1,
		}, identityCounts(t))

		events := evidenceLookups(t)
		require.Len(t, events, 3)
		assert.True(t, events[zuItem].At.Equal(newer), "an event takes the occurrence's newest Lookup time")
		assert.True(t, events[buchItem].At.Equal(newer))
		assert.Equal(t, "zu", events[zuItem].Surface, "each word keeps its own surface")
	})

	t.Run("an exclusion on the token's span removes its first word, and the other still counts", func(t *testing.T) {
		correctLookup(t, ctx, store, owner.ID, book, zu, "", true)
		counts := languageCounts(t)
		assert.NotContains(t, counts, zuItem, "a word with no identity counts towards nothing")
		assert.Equal(t, 1, counts[buchItem])
		assert.Equal(t, map[domain.LookupIdentity]int64{{Language: "de", CanonicalLemma: "buch", UPOS: "NOUN"}: 1}, identityCounts(t))
		events := evidenceLookups(t)
		assert.NotContains(t, events, zuItem)
		assert.True(t, events[buchItem].At.Equal(newer))
		_, err := store.Pool().Exec(ctx, `DELETE FROM occurrence_lemma_corrections WHERE owner_id=$1`, owner.ID)
		require.NoError(t, err)
	})

	t.Run("a Lemma correction moves the first word's count to the corrected identity", func(t *testing.T) {
		correctLookup(t, ctx, store, owner.ID, book, zu, "tuch", false)
		counts := languageCounts(t)
		assert.NotContains(t, counts, zuItem)
		assert.Equal(t, 1, counts[tuchItem])
		assert.Equal(t, 1, counts[buchItem])
		assert.Equal(t, map[domain.LookupIdentity]int64{
			{Language: "de", CanonicalLemma: "tuch", UPOS: "NOUN"}: 1,
			{Language: "de", CanonicalLemma: "buch", UPOS: "NOUN"}: 1,
		}, identityCounts(t))
		_, err := store.Pool().Exec(ctx, `DELETE FROM occurrence_lemma_corrections WHERE owner_id=$1`, owner.ID)
		require.NoError(t, err)
	})

	t.Run("words sharing one identity count it once", func(t *testing.T) {
		_, err := store.Pool().Exec(ctx, `UPDATE corpus_tokens SET canonical_lemma='zu'
			WHERE owner_id=$1 AND corpus_id=$2 AND sentence_ordinal=0 AND token_ordinal=1`, owner.ID, book.corpusID)
		require.NoError(t, err)
		assert.Equal(t, 1, languageCounts(t)[zuItem], "an occurrence counts once towards an identity")
	})
}
