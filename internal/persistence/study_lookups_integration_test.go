//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/testutil"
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

// TestStudyConcordanceReadSkipsLookupCounts holds ADR 0194 §1 and §5: a Study
// concordance read skips the resolved-Lookup count query, while the Concordance
// display read keeps its reading-history Lookup count.
func TestStudyConcordanceReadSkipsLookupCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL := integrationDatabase(t, ctx)
	store, err := Open(ctx, databaseURL, WithRequestTiming(), WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "persistence store", store.Close)

	owner, err := store.CreateUser(ctx, "study-concordance-lookups")
	require.NoError(t, err)
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Lookup", "studylookupcounts", "studylookupcountsdigest", "haus")
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-concordance-lookups-device", "keyhash")
	require.NoError(t, err)
	recordLookups(t, ctx, store, owner.ID, device.ID, "studylookupcountsdigest", domain.Lookup{Word: "Haus", LookedUpAt: time.Now().UTC()})
	resolveLookup(t, ctx, store, owner.ID, "studylookupcountsdigest", "Haus", book)
	testutil.SeedBookReadSpan(t, ctx, store.Pool(), owner.ID, device.ID, book.bookID, book.runID, book.corpusID, book.unitID, 0, 4, time.Now().UTC().Add(-time.Hour))

	lookup := domain.ConcordanceLookup{
		Language: "de", Term: "haus", Match: domain.ConcordanceMatchLemma,
		Priority: domain.ConcordancePriorityNone, Page: 1,
	}
	read := func(t *testing.T, omit bool) (domain.ConcordanceResult, []reqtiming.Query) {
		t.Helper()
		lookup.OmitLookupCounts = omit
		timedCtx, recorder := reqtiming.NewContext(ctx)
		result, err := store.ListVocabularyConcordance(timedCtx, owner.ID, "de", lookup)
		require.NoError(t, err)
		return result, recorder.Queries()
	}

	studyResult, studyQueries := read(t, true)
	require.Len(t, studyResult.EncounterSummaries, 1)
	t.Run("a Study read runs no Lookup count query", func(t *testing.T) {
		for _, query := range studyQueries {
			assert.NotEqual(t, "ListResolvedLookupOccurrences", query.Name)
		}
	})
	t.Run("a Study read reports no Lookup count", func(t *testing.T) {
		assert.Zero(t, studyResult.EncounterSummaries[0].Lookups)
	})

	displayResult, displayQueries := read(t, false)
	require.Len(t, displayResult.EncounterSummaries, 1)
	t.Run("the Concordance display read runs the Lookup count query", func(t *testing.T) {
		names := make([]string, 0, len(displayQueries))
		for _, query := range displayQueries {
			names = append(names, query.Name)
		}
		assert.Contains(t, names, "ListResolvedLookupOccurrences")
	})
	t.Run("the Concordance display read keeps its Lookup count", func(t *testing.T) {
		assert.Equal(t, int64(1), displayResult.EncounterSummaries[0].Lookups)
	})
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
