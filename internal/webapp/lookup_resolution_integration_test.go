//go:build integration

package webapp

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lookupResolutionText is the analysed Book's one unit. "Das Haus am See" is in
// it twice, "Berlin" is a proper noun, and umlauts precede the matches.
const lookupResolutionText = "Über die Brücke ging er nicht darauf ein. Das Haus am See ist alt. Berlin liegt weit entfernt. Das Haus am See gefällt mir."

// seedTextBook is an analysed Book whose one unit is text. Each word is a token
// (lemma its lower-case form, NOUN, or PROPN when proper names it), each
// full stop ends a sentence, and offsets are rune offsets into text, as the
// analyzer's are.
func seedTextBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, suffix, text string, proper ...string) (domain.Book, domain.SourceMaterial, string) {
	t.Helper()
	return seedTextBookIn(t, ctx, store, "de", owner, suffix, text, proper...)
}

// seedTextBookIn is seedTextBook for a Book in any language.
func seedTextBookIn(t *testing.T, ctx context.Context, store *persistence.PostgresStore, language, owner, suffix, text string, proper ...string) (domain.Book, domain.SourceMaterial, string) {
	t.Helper()
	book, source, corpus := seedAnalyzedBookIn(t, ctx, store, language, owner, suffix, "Buch "+suffix, nil)
	unitID := domain.EPUBUnitID(0, suffix)
	pool := store.Pool()
	var runID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner, book.ID).Scan(&runID))
	// The seeded unit holds placeholder text: replace it, as the immutable guard allows for a test.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `UPDATE source_material_units SET text=$3 WHERE owner_id=$1 AND source_material_id=$2`, owner, source.ID, text)
	require.NoError(t, err)
	_, err = tx.Exec(ctx, `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(ctx))

	type tokenRow struct {
		sentence, ordinal int
		surface, upos     string
		start, end        int
	}
	var tokens []tokenRow
	runes := []rune(text)
	sentence, ordinal, sentenceStart := 0, 0, 0
	for i := 0; i < len(runes); {
		for i < len(runes) && unicode.IsSpace(runes[i]) {
			i++
		}
		start := i
		for i < len(runes) && !unicode.IsSpace(runes[i]) {
			i++
		}
		if start == i {
			break
		}
		end := i
		for end > start && unicode.IsPunct(runes[end-1]) {
			end--
		}
		surface := string(runes[start:end])
		upos := "NOUN"
		if slices.Contains(proper, surface) {
			upos = "PROPN"
		}
		if ordinal == 0 {
			sentenceStart = start
		}
		tokens = append(tokens, tokenRow{sentence, ordinal, surface, upos, start, end})
		ordinal++
		if strings.HasSuffix(string(runes[start:i]), ".") {
			_, err := pool.Exec(ctx, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
				owner, runID, corpus.ID, unitID, sentence, string(runes[sentenceStart:i]), sentenceStart, i)
			require.NoError(t, err)
			sentence++
			ordinal = 0
		}
	}
	for _, token := range tokens {
		_, err := pool.Exec(ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset) VALUES($1,$11,$2,$3,$4,$5,$6,$7,$7,$8,'dep',0,'{}',$9,$10)`,
			owner, runID, corpus.ID, token.sentence, token.ordinal, token.surface, strings.ToLower(token.surface), token.upos, token.start, token.end, language)
		require.NoError(t, err)
	}
	return book, source, runID
}

type lookupJSON struct {
	Digest        string `json:"digest"`
	Word          string `json:"word"`
	Selection     string `json:"selection,omitempty"`
	ContextBefore string `json:"context_before,omitempty"`
	ContextAfter  string `json:"context_after,omitempty"`
	LookedUpAt    int64  `json:"looked_up_at"`
}

func lookupBatchJSON(t *testing.T, lookups ...lookupJSON) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"lookups": lookups})
	require.NoError(t, err)
	return string(raw)
}

// resolutionSetup is a Book analysed from lookupResolutionText, carrying the
// Lookups' digest, with Lookups sent through the plugin API before the link.
type resolutionSetup struct {
	*lookupsSetup
	book   domain.Book
	source domain.SourceMaterial
	runID  string
}

func newResolutionSetup(t *testing.T) *resolutionSetup {
	t.Helper()
	s := newLookupsSetup(t)
	book, source, runID := seedTextBook(t, t.Context(), s.store, s.alice.ID, "resolution", lookupResolutionText, "Berlin")
	return &resolutionSetup{lookupsSetup: s, book: book, source: source, runID: runID}
}

// link makes the Book carry the digest and pushes it, which links it.
func (s *resolutionSetup) link(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.source.ContentRevisionID, lookupsDigest, domain.DocumentDigestOriginCatalogFile))
	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.5, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))
}

func (s *resolutionSetup) detail(t *testing.T) string {
	t.Helper()
	response := getAs(t, s.h, bookDetailURL(s.book.ID), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func (s *resolutionSetup) resolve(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.ResolveBookLookups(t.Context(), s.alice.ID, s.book.ID))
}

// postAndResolve sends the Lookups as the plugin does, links the Book to them
// and resolves them.
func (s *resolutionSetup) postAndResolve(t *testing.T, lookups ...lookupJSON) {
	t.Helper()
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookups...))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
}

func lookupItem(detail, word string) string {
	for _, item := range strings.Split(detail, "<li data-lookup>")[1:] {
		item, _, _ = strings.Cut(item, "</li>")
		if strings.Contains(item, "<mark>"+word) {
			return item
		}
	}
	return ""
}

func TestPluginLookupsResolveToTheirOccurrencesAfterTheJob(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		// Resolves: the first "Das Haus", told apart by its context.
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001},
		// Ambiguous: the same phrase twice.
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Das", ContextAfter: "am See", LookedUpAt: 1790000002},
		// Not found.
		lookupJSON{Digest: lookupsDigest, Word: "Hund", Selection: "Hund", ContextBefore: "Der", ContextAfter: "bellt", LookedUpAt: 1790000003},
		// A proper noun resolves to an occurrence with no word.
		lookupJSON{Digest: lookupsDigest, Word: "Berlin", Selection: "Berlin", ContextBefore: "Das Haus am See ist alt.", ContextAfter: "liegt weit entfernt.", LookedUpAt: 1790000004},
		// A selection that differs from the word, after umlauts, at the unit's start cut by the plugin's context.
		lookupJSON{Digest: lookupsDigest, Word: "Brucke", Selection: "Brücke", ContextBefore: "Über die", ContextAfter: "ging er nicht", LookedUpAt: 1790000005},
	))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	assert.NotContains(t, s.detail(t), "data-lookup-unresolved", "nothing is tried until the job runs")

	s.resolve(t)

	detail := s.detail(t)
	haus := lookupItem(detail, "Haus")
	assert.NotEmpty(t, haus)
	assert.Contains(t, detail, `Das <mark>Haus</mark> am See ist alt.`, "the sentence, with the surface emphasised")
	assert.Contains(t, detail, `data-lookup-resolved-word`)
	assert.Contains(t, detail, `term=haus&amp;upos=NOUN`, "the word links like the word list")
	assert.Contains(t, detail, `data-lookup-unresolved="ambiguous"`)
	assert.Contains(t, detail, `data-lookup-unresolved="not_found"`)
	assert.Empty(t, lookupItem(detail, "Berlin"), "a proper noun is a resolved occurrence with no word, so it is not listed")
	brücke := lookupItem(detail, "Brücke")
	assert.Contains(t, brücke, "Über die <mark>Brücke</mark>", "umlauts do not shift the span")
	assert.Contains(t, brücke, `data-lookup-resolved-word`)
}

func TestLookupResolutionIsIdempotent(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Berlin", ContextBefore: "alt.", ContextAfter: "liegt weit", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
	var first time.Time
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT resolved_at FROM lookup_resolutions`).Scan(&first))

	s.resolve(t)

	var count int
	var second time.Time
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*), max(resolved_at) FROM lookup_resolutions`).Scan(&count, &second))
	assert.Equal(t, 1, count)
	assert.True(t, first.Equal(second), "a resolved Lookup is not resolved again")
}

func TestAConfirmedCorrectionChangesTheWordALookupShows(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt.", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
	assert.Contains(t, s.detail(t), `term=haus&amp;upos=NOUN`)

	var corpusID, unit string
	var start, end int64
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT cai.corpus_id::text, s.unit_id, t.start_offset, t.end_offset
		FROM current_analysis_identity cai
		JOIN lookup_resolutions r ON r.analysis_run_id = cai.analysis_run_id
		JOIN corpus_tokens t ON t.analysis_run_id = r.analysis_run_id AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
		JOIN corpus_sentences s ON s.analysis_run_id = r.analysis_run_id AND s.sentence_ordinal = r.sentence_ordinal
		WHERE cai.book_id = $1`, s.book.ID).Scan(&corpusID, &unit, &start, &end))
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version) VALUES($1,$2,$3,$4,$5,$6,$7,'heim','test','1')`,
		s.alice.ID, s.book.ID, corpusID, s.runID, unit, start, end)
	require.NoError(t, err)

	detail := s.detail(t)

	assert.Contains(t, detail, `term=heim&amp;upos=NOUN`, "the correction applies when the list is shown, with no new resolution")
	assert.NotContains(t, detail, `term=haus&amp;upos=NOUN`)
}

func TestAnExcludedOccurrenceIsNotListedUntilACorrection(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt.", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		SELECT $1,$2,cai.corpus_id,cai.analysis_run_id,s.unit_id,t.start_offset,t.end_offset,NULL,NULL,NULL,true
		FROM current_analysis_identity cai
		JOIN lookup_resolutions r ON r.analysis_run_id = cai.analysis_run_id
		JOIN corpus_tokens t ON t.analysis_run_id = r.analysis_run_id AND t.sentence_ordinal = r.sentence_ordinal AND t.token_ordinal = r.token_ordinal
		JOIN corpus_sentences s ON s.analysis_run_id = r.analysis_run_id AND s.sentence_ordinal = r.sentence_ordinal
		WHERE cai.book_id = $2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)

	assert.Empty(t, lookupItem(s.detail(t), "Haus"), "an excluded occurrence is not listed")

	// A Lemma correction gives the occurrence a word, so it is listed again.
	_, err = s.store.Pool().Exec(t.Context(), `UPDATE occurrence_lemma_corrections SET excluded = false, canonical_lemma = 'heim', normalization_profile = 'test', normalization_version = '1'
		WHERE owner_id = $1 AND book_id = $2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)

	assert.Contains(t, lookupItem(s.detail(t), "Haus"), `term=heim&amp;upos=NOUN`, "the correction brings it back")
}

func TestALookupOfABookWithNoTextOrAnalysisSaysWhy(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	ctx := t.Context()
	// A Previously read Book that was never acquired has no text.
	noText, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.alice.ID, Title: "Gelesen", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: "de"})
	require.NoError(t, err)
	s.pushUnlinked(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Haus", ContextBefore: "das", ContextAfter: "am See", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(ctx, s.alice.ID, lookupsDigest, noText.ID))

	require.NoError(t, s.store.ResolveBookLookups(ctx, s.alice.ID, noText.ID))

	detail := getAs(t, s.h, bookDetailURL(noText.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, `data-lookup-unresolved="no_text"`)
	assert.Contains(t, detail, "Needs the Book&#39;s text: add it to To Read")
}

func TestOnlyTheOwnersLookupsAreResolved(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Berlin", ContextBefore: "alt.", ContextAfter: "liegt weit", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	status, body = s.post(t, s.bobUser, auth.DeviceKey(lookupsPassword), lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Berlin", ContextBefore: "alt.", ContextAfter: "liegt weit", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)

	s.resolve(t)

	var alice, bob int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM lookup_resolutions r JOIN lookups l ON l.id = r.lookup_id WHERE l.owner_id = $1`, s.alice.ID).Scan(&alice))
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM lookup_resolutions r JOIN lookups l ON l.id = r.lookup_id WHERE l.owner_id = $1`, s.bob.ID).Scan(&bob))
	assert.Equal(t, 1, alice)
	assert.Zero(t, bob, "another learner's Lookup of the same digest is not resolved against this Book")
}

func TestAResolutionAgainstAnotherAnalysisIsStale(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Berlin", ContextBefore: "alt.", ContextAfter: "liegt weit", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	s.link(t)
	s.resolve(t)
	require.Empty(t, lookupItem(s.detail(t), "Berlin"), "a proper noun names no word, so its resolved Lookup is not listed")

	// A second completed analysis becomes the Book's current one.
	var other string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,corpus_id,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity||'-2','completed',corpus_id,now() FROM analysis_runs WHERE id=$1 RETURNING id::text`, s.runID).Scan(&other))
	_, err := s.store.Pool().Exec(t.Context(), `UPDATE book_current_analyses SET analysis_run_id=$2 WHERE book_id=$1`, s.book.ID, other)
	require.NoError(t, err)

	assert.NotEmpty(t, lookupItem(s.detail(t), "Berlin"), "a resolution made against the earlier analysis is not shown, so the Lookup is listed with its raw strings")
	assert.NotContains(t, s.detail(t), "data-lookup-resolved-word")
}

// TestADictionaryRetryOfOneOccurrenceShowsOneCardAndCountsOnce holds the merge
// at the page: the plugin sends the inflected form and then the lemma, with the
// same selection and context; both resolve to one occurrence, so Book detail
// shows one card and the word list counts one Lookup.
func TestADictionaryRetryOfOneOccurrenceShowsOneCardAndCountsOnce(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	book, source, runID := seedTextBook(t, t.Context(), s.store, s.alice.ID, "retry", "Das entbehrungsreiche Leben war hart.")
	setup := &resolutionSetup{lookupsSetup: s, book: book, source: source, runID: runID}
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		lookupJSON{Digest: lookupsDigest, Word: "entbehrungsreiche", Selection: "entbehrungsreiche", ContextBefore: "Das ", ContextAfter: " Leben war hart.", LookedUpAt: 1790000001},
		// The dictionary retry: the lemma, with the same text still selected.
		lookupJSON{Digest: lookupsDigest, Word: "entbehrungsreich", Selection: "entbehrungsreiche", ContextBefore: "Das ", ContextAfter: " Leben war hart.", LookedUpAt: 1790000006},
	))
	require.Equal(t, http.StatusOK, status, body)
	setup.link(t)
	setup.buildWordList(t)

	setup.resolve(t)

	detail := setup.detail(t)
	require.Equal(t, 1, strings.Count(detail, "<li data-lookup>"), "the retry is the same occurrence, so one card")
	item := lookupItem(detail, "entbehrungsreiche")
	require.NotEmpty(t, item)
	t.Run("the card shows the word it resolved to", func(t *testing.T) {
		require.Contains(t, item, `term=entbehrungsreiche&amp;upos=NOUN`)
	})
	t.Run("the word list counts the occurrence once", func(t *testing.T) {
		require.Contains(t, setup.words(t, ""), "looked up 1×")
	})
}
