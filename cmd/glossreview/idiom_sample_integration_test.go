//go:build integration

package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

// idiomSampleIndexSchema is the read-only schema of an index that carries the
// idiom lookup alongside the tables dictionary.OpenIndex loads.
const idiomSampleIndexSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL, forms_json TEXT NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);
INSERT INTO metadata VALUES ('provider_version', 'fixture-v1');
INSERT INTO metadata VALUES ('index_format', '5');
INSERT INTO idiom_entries VALUES ('it', 'in gamba', 'ADJ', '["in","gamba"]', '[{"Gloss":"capable, on the ball"}]', 'wiktionary', 'fixture-v1');
INSERT INTO idiom_words VALUES ('it', 'in', 'in gamba', 'ADJ', 'wiktionary');
INSERT INTO idiom_words VALUES ('it', 'gamba', 'in gamba', 'ADJ', 'wiktionary');
INSERT INTO idiom_entries VALUES ('it', 'di fronte', 'ADV', '["di","fronte"]', '[{"Gloss":"opposite"}]', 'wiktionary', 'fixture-v1');
INSERT INTO idiom_words VALUES ('it', 'di', 'di fronte', 'ADV', 'wiktionary');
INSERT INTO idiom_words VALUES ('it', 'fronte', 'di fronte', 'ADV', 'wiktionary');
INSERT INTO idiom_entries VALUES ('it', 'in giro', 'ADV', '["in","giro"]', '[{"Gloss":"around"}]', 'wiktionary', 'fixture-v1');
INSERT INTO idiom_words VALUES ('it', 'in', 'in giro', 'ADV', 'wiktionary');
INSERT INTO idiom_words VALUES ('it', 'giro', 'in giro', 'ADV', 'wiktionary')`

type idiomSampleFixture struct {
	ctx          context.Context
	pool         *pgxpool.Pool
	owner        string
	book         string
	index        *dictionary.Index
	indexVersion string
}

// newIdiomSampleFixture publishes one analyzed Italian Book whose sentences
// contain three dictionary Idioms, without building its candidate counts yet.
func newIdiomSampleFixture(t *testing.T) *idiomSampleFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "glossreview store", store.Close)
	t.Setenv("MOUSEION_DATABASE_URL", databaseURL)

	indexPath := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", indexPath)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, idiomSampleIndexSchema)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	t.Setenv("MOUSEION_DICTIONARY_INDEX", indexPath)
	index, err := dictionary.OpenIndex(ctx, indexPath)
	require.NoError(t, err)
	testutil.Cleanup(t, "dictionary index", index.Close)

	owner, err := store.CreateUser(ctx, "glossreview-idiom")
	require.NoError(t, err)
	book, err := store.CreateBook(ctx, domain.Book{
		OwnerID: owner.ID, Title: "Idiom sample", MetadataProvenance: domain.MetadataProvenanceCatalogueSync,
		LanguageState: domain.LanguageChosen, LanguageTag: "it",
	})
	require.NoError(t, err)
	text := "This is a sentence."
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: owner.ID, Language: "it", SourceIdentifier: "idiom-sample", Title: book.Title,
		MediaType: "application/epub+zip", Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, "idiom-sample"), Order: 0, SpineIndex: 0, ManifestID: "idiom-sample",
		Text: text, EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner.ID, book.ID, source.ID))
	require.NoError(t, store.PutArtifact(ctx, domain.NormalizedArtifact{
		ContentHash: source.ContentHash, Language: "it", SchemaVersion: "1",
		NormalizationProfile: "it", NormalizationVersion: "1", AnalyzerName: "test", AnalyzerVersion: "1",
	}, nil))
	var snapshotID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`, owner.ID, source.ID).Scan(&snapshotID))
	var runID string
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at) VALUES($1,$2,$3,$4,'test','1',$5,'completed',now()) RETURNING id::text`,
		owner.ID, source.ID, source.ContentRevisionID, snapshotID, source.ID).Scan(&runID))
	corpus, err := store.PutCorpus(ctx, owner.ID, source.ID, source.ContentHash)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE corpora SET analysis_run_id=$1,status='complete' WHERE owner_id=$2 AND id=$3`, runID, owner.ID, corpus.ID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpus.ID, owner.ID, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, owner.ID, book.ID, source.ID, runID)
	require.NoError(t, err)
	var unitID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT unit_id FROM source_material_units WHERE owner_id=$1 AND source_material_id=$2 LIMIT 1`, owner.ID, source.ID).Scan(&unitID))

	var ordinal, offset int64
	for _, headword := range []string{"in gamba", "di fronte", "in giro"} {
		ordinal, offset = testutil.SeedCorpusSentence(t, ctx, pool, owner.ID, corpus.ID, "it", runID, unitID, ordinal, offset, idiomSampleSentence(strings.Fields(headword)[1]))
	}
	digest, err := index.IdiomDigest(ctx)
	require.NoError(t, err)
	return &idiomSampleFixture{
		ctx: ctx, pool: pool, owner: owner.ID, book: book.ID,
		index: index, indexVersion: persistence.IdiomIndexVersion(index.Version(), digest),
	}
}

// idiomSampleSentence is the gate-passing Italian template with its determiner
// replaced by "in" (or "di") so the sentence contains the idiom's first word.
func idiomSampleSentence(target string) testutil.SeededSentence {
	sentence := testutil.GatePassingSentence("it", testutil.CorpusWord{Lemma: target, UPOS: "NOUN"})
	first := "in"
	if target == "fronte" {
		first = "di"
	}
	sentence.Tokens[2].Surface, sentence.Tokens[2].RawLemma, sentence.Tokens[2].CanonicalLemma = first, first, first
	sentence.Tokens[2].UPOS = "ADP"
	sentence.Text = "This is " + first + " " + target + " and that."
	offset := 0
	for i := range sentence.Tokens {
		start := offset
		offset += len([]rune(sentence.Tokens[i].Surface))
		sentence.Tokens[i].Location = analyzer.SourceLocation{StartOffset: uint64(start), EndOffset: uint64(offset)}
		offset++ // the space, or the final full stop after the last token
	}
	return sentence
}

func (f *idiomSampleFixture) buildCounts(t *testing.T) {
	t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "transaction", func() error { return txcleanup.Rollback(f.ctx, tx) })
	built, err := persistence.BuildIdiomCandidateCountsTx(f.ctx, tx, f.owner, f.book, f.index, f.indexVersion)
	require.NoError(t, err)
	require.True(t, built)
	require.NoError(t, tx.Commit(f.ctx))
}

// databaseDigest fingerprints every table a review must not change.
func (f *idiomSampleFixture) databaseDigest(t *testing.T) []string {
	t.Helper()
	queries := []string{
		`SELECT COALESCE(md5(string_agg(to_jsonb(q)::text, E'\n' ORDER BY to_jsonb(q)::text)), '') FROM (SELECT owner_id,book_id,language,analysis_run_id,corpus_id,headword,candidate_count FROM idiom_candidate_counts WHERE owner_id=$1) q`,
		`SELECT COALESCE(md5(string_agg(to_jsonb(q)::text, E'\n' ORDER BY to_jsonb(q)::text)), '') FROM (SELECT * FROM idiom_candidate_count_readiness WHERE owner_id=$1) q`,
		`SELECT COALESCE(md5(string_agg(to_jsonb(q)::text, E'\n' ORDER BY to_jsonb(q)::text)), '') FROM (SELECT * FROM study_material WHERE owner_id=$1) q`,
		`SELECT COALESCE(md5(string_agg(to_jsonb(q)::text, E'\n' ORDER BY to_jsonb(q)::text)), '') FROM (SELECT * FROM study_progress WHERE owner_id=$1) q`,
		`SELECT COALESCE(md5(string_agg(to_jsonb(q)::text, E'\n' ORDER BY to_jsonb(q)::text)), '') FROM (SELECT * FROM study_report WHERE owner_id=$1) q`,
	}
	digests := make([]string, 0, len(queries))
	for _, query := range queries {
		var digest string
		require.NoError(t, f.pool.QueryRow(f.ctx, query, f.owner).Scan(&digest))
		digests = append(digests, digest)
	}
	return digests
}

//nolint:paralleltest // it sets process-wide environment for the command's own sample opener.
func TestExecuteIdiomCommandSamplesAReadyBookAndWritesNothing(t *testing.T) {
	f := newIdiomSampleFixture(t)
	client := stubIdiomClient(t, func(payload idiomProviderRequestPayload) idiomStubAnswer {
		if payload.Headword == "di fronte" {
			return idiomStubAnswer{translation: "front", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "the words are literal"}
		}
		return idiomStubAnswer{translation: "capable", gloss: "capable"}
	})
	environment := reviewEnvironment{Client: client, ProviderClient: client, Provider: idiomTestProviderMetadata()}
	open := func() (reviewEnvironment, error) { return environment, nil } //nolint:unparam // the opener seam returns an error.

	path := filepath.Join(t.TempDir(), "idiom-review.md")
	parse := func() reviewCommandOptions {
		t.Helper()
		options, err := parseReviewCommand([]string{"-review", "idiom", "-book", f.book, "-language", "it", "-seed", "seed-1", "-date", "2026-12-05", "-out", path})
		require.NoError(t, err)
		return options
	}

	t.Run("refuses a Book whose counts are not ready", func(t *testing.T) {
		err := executeIdiomCommand(f.ctx, parse(), &strings.Builder{}, open, openIdiomSampleSource)
		require.ErrorContains(t, err, "Idiom candidate counts are not ready at the current idiom index version")
		require.NoFileExists(t, path)
	})

	f.buildCounts(t)
	before := f.databaseDigest(t)
	require.NoError(t, executeIdiomCommand(f.ctx, parse(), &strings.Builder{}, open, openIdiomSampleSource))
	after := f.databaseDigest(t)
	require.Equal(t, before, after, "the sample must write no Study or Idiom-count state")

	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)
	report := string(rendered)
	for name, fragment := range map[string]string{
		"header index":   "- Dictionary index version: `" + f.index.Version() + "`",
		"sample counts":  "- Sample: 30 confirmed idiom cards requested from Book `" + f.book + "` in `it` (seed `seed-1`); 3 Idiom candidates found, 3 sent, 2 confirmed",
		"shortfall":      "Only 2 idiom items were confirmed; the gate requires 30.",
		"confirmed":      "### Confirmed",
		"gloss":          "- Gloss: `capable`",
		"translation":    "- Translation: `capable`",
		"sentence":       "### Not confirmed",
		"literal":        "- Outcome: `literal_use`",
		"literal reason": "- Reason: `the words are literal`",
		"gate":           "- [ ] Gate evaluated and recorded: __________",
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, report, fragment)
		})
	}

	ordered := orderIdiomSample([]string{"in gamba", "di fronte", "in giro"}, f.book, "seed-1")
	confirmed := make([]string, 0, len(ordered))
	for _, headword := range ordered {
		if headword != "di fronte" {
			confirmed = append(confirmed, headword)
		}
	}
	for i, headword := range confirmed {
		require.Contains(t, report, fmt.Sprintf("#### %d. %s", i+1, codeSpan(headword)), "confirmed items follow the seeded order")
	}
	require.Contains(t, report, fmt.Sprintf("#### %d. %s", 1, codeSpan("di fronte")), "the unconfirmed item is listed")
}
