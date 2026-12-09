//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studiedLookupBook is one Book seeded with a linked digest and corpus tokens,
// enough for a Lookup to resolve against its current analysis.
type studiedLookupBook struct {
	bookID, runID, corpusID, unitID string
	tokens                          map[string][]studiedLookupToken
}

// studiedLookupToken is where one word's token sits in the Book's only
// sentence.
type studiedLookupToken struct {
	ordinal, start, end int64
}

// seedStudiedLookupBook creates an analyzed German Book of one sentence with
// the given words, links digest to it, and returns what a resolution needs. A
// word named twice has two occurrences.
func seedStudiedLookupBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, title, suffix, digest string, words ...string) studiedLookupBook {
	t.Helper()
	const unitID = "epub-unit-v1:0:chapter"
	sentence := ""
	tokens := make(map[string][]studiedLookupToken, len(words))
	seeded := make([]concordanceToken, 0, len(words))
	for ordinal, word := range words {
		if ordinal > 0 {
			sentence += " "
		}
		start := int64(len([]rune(sentence)))
		end := start + int64(len([]rune(word)))
		sentence += word
		tokens[word] = append(tokens[word], studiedLookupToken{ordinal: int64(ordinal), start: start, end: end})
		seeded = append(seeded, concordanceToken{Surface: word, Lemma: word, Upos: "NOUN", Dependency: "root", Start: start, End: end})
	}
	book, source := createConcordanceBook(t, ctx, store, owner, title, suffix,
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", sentence, 0, uint64(len([]rune(sentence))))})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unitID, Ordinal: 0, Text: sentence, Start: 0, End: int64(len([]rune(sentence))), Tokens: seeded,
	}})
	_, err := store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner, digest, book.ID)
	require.NoError(t, err)
	corpusID := corpusIDForSource(t, ctx, store, owner, source.ID)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM corpora WHERE owner_id=$1 AND id=$2`, owner, corpusID).Scan(&runID))
	return studiedLookupBook{bookID: book.ID, runID: runID, corpusID: corpusID, unitID: unitID, tokens: tokens}
}

// recordLookups stores a batch through the real write path, so a duplicate in
// it is declined there.
func recordLookups(t *testing.T, ctx context.Context, store *PostgresStore, owner, device, digest string, lookups ...domain.Lookup) domain.LookupReceipt {
	t.Helper()
	for i := range lookups {
		lookups[i].Digest = digest
	}
	receipt, err := store.RecordLookups(ctx, owner, device, domain.LookupBatch{
		Documents: []domain.PluginDocument{{Digest: digest, Title: digest}},
		Lookups:   lookups,
	}, time.Now().UTC())
	require.NoError(t, err)
	return receipt
}

// resolveLookup resolves every stored Lookup of one word in a Book to its first
// occurrence in the current analysis.
func resolveLookup(t *testing.T, ctx context.Context, store *PostgresStore, owner, digest, word string, book studiedLookupBook) {
	t.Helper()
	resolveLookupAt(t, ctx, store, owner, digest, word, 0, book)
}

// resolveLookupAt resolves every stored Lookup of one word in a Book to its
// occurrence-th occurrence in the current analysis, so two Lookups of one word
// can be placed at one occurrence or at two.
func resolveLookupAt(t *testing.T, ctx context.Context, store *PostgresStore, owner, digest, word string, occurrence int, book studiedLookupBook) {
	t.Helper()
	token := book.tokens[strings.ToLower(word)][occurrence]
	rows, err := store.Pool().Query(ctx, `SELECT id::text FROM lookups WHERE owner_id=$1 AND document_digest=$2 AND word=$3`, owner, digest, word)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var lookupID string
		require.NoError(t, rows.Scan(&lookupID))
		_, err := store.Pool().Exec(ctx, `INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
			VALUES ($1, $2, $3, $4, $5, 0, $6)`, lookupID, book.runID, book.unitID, token.start, token.end, token.ordinal)
		require.NoError(t, err)
	}
	require.NoError(t, rows.Err())
}

// correctLookup records a lemma correction or an exclusion on one of a Book's
// tokens.
func correctLookup(t *testing.T, ctx context.Context, store *PostgresStore, owner string, book studiedLookupBook, token studiedLookupToken, lemma string, excluded bool) {
	t.Helper()
	if excluded {
		_, err := store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections
			(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, excluded, canonical_lemma, normalization_profile, normalization_version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, true, NULL, NULL, NULL)`, owner, book.bookID, book.corpusID, book.runID, book.unitID, token.start, token.end)
		require.NoError(t, err)
		return
	}
	_, err := store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections
		(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, canonical_lemma, normalization_profile, normalization_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '', '')`, owner, book.bookID, book.corpusID, book.runID, book.unitID, token.start, token.end, lemma)
	require.NoError(t, err)
}

// TestStudyReadingSignalsCountsResolvedLookupsAcrossTheLanguage holds tier 4's
// read: every resolved Lookup of the language counts by effective identity,
// across every Book including Read and To Read ones, with no time window. An
// unresolved Lookup, an excluded occurrence and a Lookup whose occurrence was
// corrected to another lemma count nothing for the word looked up. A duplicate
// Lookup stores once, and repeats of one occurrence count once.
func TestStudyReadingSignalsCountsResolvedLookupsAcrossTheLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-lookups")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-lookups-palma", "keyhash")
	require.NoError(t, err)

	toRead := seedStudiedLookupBook(t, ctx, store, owner.ID, "To Read", "to-read", "studylookupstoread", "haus", "hund", "dach")
	read := seedStudiedLookupBook(t, ctx, store, owner.ID, "Read", "read", "studylookupsread", "haus", "baum")
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_status_reports (owner_id, device_id, document_digest, status, status_date, observed_at)
		VALUES ($1, $2, 'studylookupsread', 'complete', $3, now())`, owner.ID, device.ID, time.Now().UTC().Format(time.DateOnly))
	require.NoError(t, err)

	first := time.Now().UTC().Truncate(time.Second).Add(-4 * time.Hour)
	// Two Lookups of Haus in the To Read Book; the second is a duplicate.
	toReadReceipt := recordLookups(t, ctx, store, owner.ID, device.ID, "studylookupstoread",
		domain.Lookup{Word: "Haus", LookedUpAt: first},
		domain.Lookup{Word: "Haus", LookedUpAt: first},
		domain.Lookup{Word: "Haus", LookedUpAt: first.Add(time.Minute)},
		domain.Lookup{Word: "Hund", LookedUpAt: first.Add(2 * time.Minute)},
		domain.Lookup{Word: "Geist", LookedUpAt: first.Add(3 * time.Minute)},
		domain.Lookup{Word: "Dach", LookedUpAt: first.Add(4 * time.Minute)})
	assert.Equal(t, domain.LookupReceipt{Accepted: 5, Duplicates: 1}, toReadReceipt)
	// One Lookup of Haus in the Read Book.
	recordLookups(t, ctx, store, owner.ID, device.ID, "studylookupsread",
		domain.Lookup{Word: "Haus", LookedUpAt: first.Add(5 * time.Minute)},
		domain.Lookup{Word: "Baum", LookedUpAt: first.Add(6 * time.Minute)})

	resolveLookup(t, ctx, store, owner.ID, "studylookupstoread", "Haus", toRead)
	resolveLookup(t, ctx, store, owner.ID, "studylookupsread", "Haus", read)
	resolveLookup(t, ctx, store, owner.ID, "studylookupstoread", "Hund", toRead)
	resolveLookup(t, ctx, store, owner.ID, "studylookupsread", "Baum", read)
	resolveLookup(t, ctx, store, owner.ID, "studylookupstoread", "Dach", toRead)
	// Geist stays unresolved.
	// Hund was corrected to Haus, so the Lookup counts for Haus.
	correctLookup(t, ctx, store, owner.ID, toRead, toRead.tokens["hund"][0], "haus", false)
	// The excluded Baum counts for nothing.
	correctLookup(t, ctx, store, owner.ID, read, read.tokens["baum"][0], "", true)
	// Dach was corrected to Gebäude, so the Lookup counts for Gebäude alone.
	correctLookup(t, ctx, store, owner.ID, toRead, toRead.tokens["dach"][0], "gebäude", false)

	projection, err := store.ReadingProjection(ctx, owner.ID)
	require.NoError(t, err)
	buckets := map[string]domain.ReadingBucket{}
	for _, book := range projection.Books {
		buckets[book.BookID] = book.Bucket
	}
	assert.Equal(t, domain.ReadingBucketToRead, buckets[toRead.bookID])
	assert.Equal(t, domain.ReadingBucketRead, buckets[read.bookID], "a completed Book status makes the Book Read")

	signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 3, signals.LookupCounts[domain.WordItem("de", "haus", "NOUN", "")],
		"the To Read Book's two Haus Lookups are one occurrence, the Read Book's is another, and Hund was corrected to Haus; the duplicate stores once")
	assert.Equal(t, 1, signals.LookupCounts[domain.WordItem("de", "gebäude", "NOUN", "")])
	for _, absent := range []string{"hund", "dach", "baum", "geist"} {
		assert.NotContains(t, signals.LookupCounts, domain.WordItem("de", absent, "NOUN", ""), absent)
	}
	assert.Equal(t, domain.StudyPlacement{Tier: domain.StudyTierLookedUp, LookupCount: 3},
		domain.StudyPlacementOf(domain.WordItem("de", "haus", "NOUN", ""), signals))
}

// TestResolvedLookupCountsCountOccurrences holds tier 4's merge: two Lookups of
// one occurrence count once, while Lookups at two occurrences of the word count
// twice.
func TestResolvedLookupCountsCountOccurrences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-lookup-occurrences")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-lookup-occurrences-palma", "keyhash")
	require.NoError(t, err)
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Book", "occurrences", "studylookupoccurrences", "haus", "haus")
	first := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	recordLookups(t, ctx, store, owner.ID, device.ID, "studylookupoccurrences",
		domain.Lookup{Word: "Haus", LookedUpAt: first},
		domain.Lookup{Word: "Haus", LookedUpAt: first.Add(time.Minute)})

	lookupCount := func() int {
		signals, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		return signals.LookupCounts[domain.WordItem("de", "haus", "NOUN", "")]
	}

	resolveLookup(t, ctx, store, owner.ID, "studylookupoccurrences", "Haus", book)
	assert.Equal(t, 1, lookupCount(), "two Lookups of one occurrence count once")

	// Move the older Lookup to the Book's second Haus occurrence.
	second := book.tokens["haus"][1]
	_, err = store.Pool().Exec(ctx, `
UPDATE lookup_resolutions r
   SET span_start=$3, span_end=$4, token_ordinal=$5
  FROM lookups l
 WHERE l.id = r.lookup_id AND l.owner_id=$1 AND l.document_digest=$2
   AND l.looked_up_at = (SELECT min(looked_up_at) FROM lookups WHERE owner_id=$1 AND document_digest=$2)`,
		owner.ID, "studylookupoccurrences", second.start, second.end, second.ordinal)
	require.NoError(t, err)
	assert.Equal(t, 2, lookupCount(), "two occurrences count twice")
}
