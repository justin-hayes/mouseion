//go:build integration

package webapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// concordanceEncounter is one seeded analysed Book the Concordance reads, with
// its current analysis and one linked digest that carries its Lookups and Read
// spans.
type concordanceEncounter struct {
	book                    domain.Book
	runID, corpusID, unitID string
	digest                  string
}

// seedConcordanceEncountersBook analyses a Book of one sentence per entry and
// links a digest to it, so Read spans and Lookups stored under that digest reach
// the Book.
func seedConcordanceEncountersBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, suffix, digest string, sentences [][]lookupToken) *concordanceEncounter {
	t.Helper()
	book, _, _ := seedMigrationAnalyzedBook(t, ctx, store, owner, suffix, "Buch "+suffix,
		[]domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}})
	seedLookupSentences(t, ctx, store, book, "de", sentences)
	corpusID, unitID := analysisUnit(t, store, owner, book.ID)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT analysis_run_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, owner, book.ID).Scan(&runID))
	_, err := store.Pool().Exec(ctx, `
INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner, digest, book.ID)
	require.NoError(t, err)
	return &concordanceEncounter{book: book, runID: runID, corpusID: corpusID, unitID: unitID, digest: digest}
}

// seedReadSpan stores a placed Read span of the Book's digest over the unit's
// half-open offsets, started at startedAt. It lasts long enough to count.
func seedReadSpan(t *testing.T, store *persistence.PostgresStore, owner, device string, encounter *concordanceEncounter, start, end int64, startedAt time.Time) {
	t.Helper()
	seedReadSpanFor(t, store, owner, device, encounter, start, end, 30, startedAt)
}

// seedReadSpanFor stores a placed Read span of the Book's digest over the unit's
// half-open offsets with the given duration in seconds.
func seedReadSpanFor(t *testing.T, store *persistence.PostgresStore, owner, device string, encounter *concordanceEncounter, start, end int64, duration int, startedAt time.Time) {
	t.Helper()
	var spanID string
	require.NoError(t, store.Pool().QueryRow(t.Context(), `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, $6)
RETURNING id::text`, owner, encounter.digest, device, fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", start+1), startedAt, duration).Scan(&spanID))
	_, err := store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, spanID, encounter.runID, encounter.corpusID, encounter.unitID, start, end)
	require.NoError(t, err)
}

// seedResolvedLookup records one of the learner's Lookups and its resolution to
// the unit occurrence at the given sentence, token and half-open offsets.
func seedResolvedLookup(t *testing.T, store *persistence.PostgresStore, owner, device string, encounter *concordanceEncounter, word string, at int64, sentence, token, start, end int64) {
	t.Helper()
	var lookupID string
	require.NoError(t, store.Pool().QueryRow(t.Context(), `
INSERT INTO lookups (owner_id, document_digest, device_id, word, looked_up_at)
VALUES ($1, $2, $3, $4, to_timestamp($5))
RETURNING id::text`, owner, encounter.digest, device, word, 1790000000+at).Scan(&lookupID))
	_, err := store.Pool().Exec(t.Context(), `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, lookupID, encounter.runID, encounter.unitID, start, end, sentence, token)
	require.NoError(t, err)
}

// unitEnd is one past the last stored sentence offset of the Book's unit.
func unitEnd(t *testing.T, store *persistence.PostgresStore, owner string, encounter *concordanceEncounter) int64 {
	t.Helper()
	var end int64
	require.NoError(t, store.Pool().QueryRow(t.Context(), `
SELECT COALESCE(max(end_offset)+1, 1) FROM corpus_sentences
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND unit_id=$4`,
		owner, encounter.runID, encounter.corpusID, encounter.unitID).Scan(&end))
	return end
}

var concordanceEncounterLinePattern = regexp.MustCompile(`(?s)<li class="concordance-encounter"[^>]*>(.*?)</li>`)

// encounterLines returns the rendered summary lines of a Concordance page.
func encounterLines(body string) []string {
	var lines []string
	for _, match := range concordanceEncounterLinePattern.FindAllStringSubmatch(lookupResults(body), -1) {
		lines = append(lines, match[1])
	}
	return lines
}

func lastMetMarks(body string) int {
	return strings.Count(lookupResults(body), `data-concordance-last-met`)
}

func TestConcordanceShowsTheLearnersEncountersAndLookups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newLookupsSetup(t)

	// Book A: Haus once, gehen VERB once, Gehen NOUN once, and Brücke once.
	// Book B: Haus once more, so the Haus summary crosses Books.
	first := time.Now().UTC().Add(-50 * time.Hour).Truncate(time.Second)
	last := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	a := seedConcordanceEncountersBook(t, ctx, s.store, s.alice.ID, "encounter-concordance-a", "concordanceencountera", [][]lookupToken{
		{{"Das", "das", "DET"}, {"Haus", "haus", "NOUN"}, {"ist", "sein", "AUX"}, {"alt", "alt", "ADJ"}},
		{{"Wir", "wir", "PRON"}, {"gehen", "gehen", "VERB"}, {"heim", "heim", "ADV"}},
		{{"Das", "das", "DET"}, {"Gehen", "gehen", "NOUN"}, {"gefällt", "gefallen", "VERB"}, {"mir", "ich", "PRON"}},
		{{"Die", "der", "DET"}, {"Brücke", "brücke", "NOUN"}, {"ist", "sein", "AUX"}, {"alt", "alt", "ADJ"}},
	})
	b := seedConcordanceEncountersBook(t, ctx, s.store, s.alice.ID, "encounter-concordance-b", "concordanceencounterb", [][]lookupToken{
		{{"Das", "das", "DET"}, {"Haus", "haus", "NOUN"}, {"am", "an", "ADP"}, {"See", "see", "NOUN"}},
	})
	// Book A's first three sentences are read first; Brücke lies after them and
	// is never met.
	seedReadSpan(t, s.store, s.alice.ID, s.aliceDevice, a, 0, 44, first)
	seedReadSpan(t, s.store, s.alice.ID, s.aliceDevice, b, 0, 16, last)
	seedResolvedLookup(t, s.store, s.alice.ID, s.aliceDevice, a, "Haus", 1, 0, 1, 4, 8)
	seedResolvedLookup(t, s.store, s.alice.ID, s.aliceDevice, b, "Haus", 2, 0, 1, 4, 8)
	seedResolvedLookup(t, s.store, s.alice.ID, s.aliceDevice, a, "gehen", 3, 1, 1, 22, 27)

	get := func(values url.Values) string {
		require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))
		path := "/de/corpus/concordance?" + values.Encode()
		response := perform(t, s.h, http.MethodGet, path, nil, s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}

	t.Run("one identity shows its count, Books, first and last meeting and Lookup total", func(t *testing.T) {
		body := get(url.Values{"term": {"Haus"}})
		lines := encounterLines(body)
		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], "Haus · noun")
		assert.Contains(t, lines[0], "Met 2× in 2 Books")
		// The page shows the Europe/Berlin date; a UTC date differs from it in
		// the hour or two before UTC midnight (#3435).
		assert.Contains(t, lines[0], "first "+first.In(domain.StudyLocation()).Format("January 2, 2006"))
		assert.Contains(t, lines[0], "last 2 hours ago")
		assert.Contains(t, lines[0], "looked up 2×")
		assert.Positive(t, lastMetMarks(body), "every met occurrence shows when it was last met")
	})

	t.Run("a lemma with several parts of speech gives a separate line for each", func(t *testing.T) {
		body := get(url.Values{"term": {"gehen"}})
		lines := encounterLines(body)
		require.Len(t, lines, 2)
		verbs, nouns := lineWith(lines, "verb"), lineWith(lines, "noun")
		assert.Contains(t, verbs, "Met 1× in 1 Book", "the one VERB occurrence")
		assert.Contains(t, verbs, "looked up 1×")
		assert.Contains(t, nouns, "Met 1× in 1 Book", "the one NOUN occurrence")
		assert.Contains(t, nouns, "looked up 0×")

		exact := get(url.Values{"term": {"gehen"}, "as": {"lemma"}, "upos": {"NOUN"}})
		require.Len(t, encounterLines(exact), 1)
		assert.Contains(t, encounterLines(exact)[0], "Gehen · noun")
	})

	t.Run("a word never met shows no summary and no marker", func(t *testing.T) {
		body := get(url.Values{"term": {"Brücke"}})
		assert.Empty(t, encounterLines(body))
		assert.Zero(t, lastMetMarks(body))
	})

	t.Run("a lemma lookup given its Encounters marks the same occurrences met and shows no summary", func(t *testing.T) {
		// Study's sentence search reads the history once and pages with it
		// (#3441); the page must mark exactly what it marks when it reads the
		// history itself.
		lookup := domain.ConcordanceLookup{Language: "de", Term: "gehen", Match: domain.ConcordanceMatchLemma, Priority: domain.ConcordancePriorityNone, Page: 1}
		read, err := s.store.ListVocabularyConcordance(ctx, s.alice.ID, "de", lookup)
		require.NoError(t, err)
		lookup.Encounters, err = s.store.LemmaEncounters(ctx, s.alice.ID, "de", "gehen", "")
		require.NoError(t, err)
		given, err := s.store.ListVocabularyConcordance(ctx, s.alice.ID, "de", lookup)
		require.NoError(t, err)

		lastMet := func(result domain.ConcordanceResult) []time.Time {
			times := make([]time.Time, 0, len(result.Occurrences))
			for _, occurrence := range result.Occurrences {
				times = append(times, occurrence.LastMet.UTC())
			}
			return times
		}
		t.Run("both gehen occurrences are marked met, as when the page reads the history", func(t *testing.T) {
			require.Len(t, read.Occurrences, 2)
			require.NotContains(t, lastMet(read), time.Time{})
			require.Equal(t, lastMet(read), lastMet(given))
		})
		t.Run("only the page that read the history summarizes it", func(t *testing.T) {
			require.Len(t, read.EncounterSummaries, 2)
			require.Empty(t, given.EncounterSummaries)
		})
	})

	t.Run("form lookups show no summary but still mark the occurrences met", func(t *testing.T) {
		body := get(url.Values{"term": {"Haus"}, "as": {"form"}})
		assert.Empty(t, encounterLines(body))
		assert.Positive(t, lastMetMarks(body), "every occurrence with Encounters shows when it was last met")
	})

	t.Run("a Lemma correction moves an Encounter and an exclusion removes one", func(t *testing.T) {
		_, err := s.store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, canonical_lemma, normalization_profile, normalization_version, excluded)
VALUES ($1, $2, $3, $4, $5, 4, 8, 'see', 'german', '1', false)`,
			s.alice.ID, a.book.ID, a.corpusID, a.runID, a.unitID)
		require.NoError(t, err)
		_, err = s.store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections(owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, excluded)
VALUES ($1, $2, $3, $4, $5, 4, 8, true)`,
			s.alice.ID, b.book.ID, b.corpusID, b.runID, b.unitID)
		require.NoError(t, err)

		haus := get(url.Values{"term": {"Haus"}})
		assert.Empty(t, encounterLines(haus), "no Haus identity has a summary any more")
		// The corrected occurrence is still written "Haus", so without lemma
		// evidence the term is a form lookup; every met occurrence still shows
		// its last meeting (its identity is See now).
		assert.Equal(t, 1, lastMetMarks(haus))

		see := get(url.Values{"term": {"See"}})
		lines := encounterLines(see)
		require.Len(t, lines, 1)
		assert.Contains(t, lines[0], "See · noun · Met 2× in 2 Books")
		assert.Positive(t, lastMetMarks(see), "the corrected occurrence keeps its last meeting")
	})

	t.Run("markers follow the occurrence across pages", func(t *testing.T) {
		var base [][]lookupToken
		for range 26 {
			base = append(base, []lookupToken{{"Wir", "wir", "PRON"}, {"gehen", "gehen", "VERB"}})
		}
		// The appended sentences start after Book A's seeded four, so the
		// never-met Brücke stays outside both Read spans.
		start := unitEnd(t, s.store, s.alice.ID, a)
		appendLookupSentences(t, ctx, s.store, a.book, "de", 4, int(start), base)
		seedReadSpan(t, s.store, s.alice.ID, s.aliceDevice, a, start, unitEnd(t, s.store, s.alice.ID, a), last)

		pageOne := get(url.Values{"term": {"gehen"}})
		require.Equal(t, 25, lookupRowCount(pageOne))
		assert.Equal(t, 25, lastMetMarks(pageOne))
		assert.Contains(t, pageOne, "Results 1–25 on page 1")

		pageTwo := get(url.Values{"term": {"gehen"}, "as": {"lemma"}, "page": {"2"}, "priority": {domain.ConcordancePriorityNone}})
		require.Positive(t, lookupRowCount(pageTwo))
		assert.Equal(t, lookupRowCount(pageTwo), lastMetMarks(pageTwo))
		assert.Contains(t, lineWith(encounterLines(pageTwo), "verb"), "Met 27× in 1 Book", "each identity's summary is read across all Books, whichever page it appears on")
	})

	t.Run("an identity first matched on a later page still has its summary on page 1", func(t *testing.T) {
		var nouns [][]lookupToken
		for range 26 {
			nouns = append(nouns, []lookupToken{{"Das", "das", "DET"}, {"Haus", "haus", "NOUN"}})
		}
		// The last match is the only VERB identity, and it lands on page 2.
		nouns = append(nouns, []lookupToken{{"Wir", "wir", "PRON"}, {"Haus", "haus", "VERB"}})
		c := seedConcordanceEncountersBook(t, ctx, s.store, s.alice.ID, "encounter-concordance-c", "concordanceencounterc", nouns)
		seedReadSpan(t, s.store, s.alice.ID, s.aliceDevice, c, 0, unitEnd(t, s.store, s.alice.ID, c), last)

		pageOne := get(url.Values{"term": {"Haus"}, "as": {"lemma"}, "read": {"you"}})
		lines := encounterLines(pageOne)
		require.Len(t, lines, 2, "both identities have a summary on the first page")
		assert.Contains(t, lineWith(lines, "noun"), "Met 26× in 1 Book")
		assert.Contains(t, lineWith(lines, "verb"), "Met 1× in 1 Book", "the identity first matched on page 2 is still summarized")

		pageTwo := get(url.Values{"term": {"Haus"}, "as": {"lemma"}, "read": {"you"}, "page": {"2"}, "priority": {domain.ConcordancePriorityNone}})
		require.Positive(t, lookupRowCount(pageTwo))
		assert.Contains(t, lineWith(encounterLines(pageTwo), "verb"), "Met 1× in 1 Book")
	})
}

// lineWith returns the one summary line that names the part of speech.
func lineWith(lines []string, part string) string {
	for _, line := range lines {
		if strings.Contains(line, "· "+part) {
			return line
		}
	}
	return ""
}
