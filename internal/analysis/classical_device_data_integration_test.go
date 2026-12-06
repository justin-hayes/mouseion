//go:build integration

package analysis

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// classicalDeviceFixture is a classical Book in Reading whose analysis has
// published and whose generated Library file is current. Its first generated
// file was superseded by a second, so both digests are in the revision's set and
// only the second has a provenance row.
type classicalDeviceFixture struct {
	ctx              context.Context
	pool             *pgxpool.Pool
	store            *persistence.PostgresStore
	seed             generationSeed
	device           string
	currentDigest    string
	supersededDigest string
}

func newClassicalDeviceFixture(t *testing.T) *classicalDeviceFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "classical device store", store.Close)
	seed := seedGenerationBook(t, ctx, store, pool)
	publishSeed(t, ctx, store, seed)

	f := &classicalDeviceFixture{ctx: ctx, pool: pool, store: store, seed: seed}
	worker := newClassicalGenerationWorker(store, ClassicalPreparationConfig{}, libraryfile.NewDir(t.TempDir()))
	require.NoError(t, worker.Work(ctx, &river.Job[ClassicalGenerationArgs]{Args: ClassicalGenerationArgs{
		OwnerID: seed.ownerID, BookID: seed.bookID, RunID: seed.unit.UnitID,
	}}))
	var revision string
	require.NoError(t, pool.QueryRow(ctx, `SELECT content_revision_id::text, document_digest FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
		seed.ownerID, seed.bookID).Scan(&revision, &f.supersededDigest))

	// A newer generation replaces the current row; the first digest stays in the
	// revision's set and is the superseded file a Highlight can still come from.
	f.currentDigest = strings.Repeat("1", 32)
	_, err = store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: seed.ownerID, BookID: seed.bookID, SHA256: strings.Repeat("2", 64),
		DocumentDigest: f.currentDigest, Size: 1024, ContentRevisionID: revision,
		GeneratorVersion: "test/classical-device",
	})
	require.NoError(t, err)

	device, err := store.CreateDevice(ctx, seed.ownerID, "Palma", "palma-classical", "hash")
	require.NoError(t, err)
	f.device = device.ID
	f.link(t, f.currentDigest)
	f.link(t, f.supersededDigest)
	return f
}

// link links a digest to the fixture's Book, as registering the generated file
// on the Device does.
func (f *classicalDeviceFixture) link(t *testing.T, digest string) {
	t.Helper()
	_, err := f.pool.Exec(f.ctx, `INSERT INTO document_links(owner_id, document_digest, book_id, how)
		VALUES($1, $2, $3, 'automatic')
		ON CONFLICT (owner_id, document_digest) DO NOTHING`, f.seed.ownerID, digest, f.seed.bookID)
	require.NoError(t, err)
}

// addOlderRevisionDigest stores a digest in an older content revision of the
// fixture's source, as a generated file made before a source-pin change. The
// current analysis stays on the newer revision, so only the classical Book's
// source revisions identify the old digest as generated.
func (f *classicalDeviceFixture) addOlderRevisionDigest(t *testing.T) string {
	t.Helper()
	var olderRevision string
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO source_content_revisions(
			owner_id, source_material_id, digest_version, content_digest, content, full_text)
		SELECT owner_id, source_material_id, 0, 'legacy:older-revision', content, full_text
		  FROM source_content_revisions
		 WHERE owner_id = $1 AND revision_id = (
		       SELECT current_content_revision_id FROM source_materials
		        WHERE owner_id = $1 AND book_id = $2)
		RETURNING revision_id::text`, f.seed.ownerID, f.seed.bookID).Scan(&olderRevision))
	digest := strings.Repeat("3", 32)
	_, err := f.pool.Exec(f.ctx, `INSERT INTO source_content_revision_document_digests(owner_id, revision_id, document_digest, origin)
		VALUES($1, $2, $3, 'library_file')`, f.seed.ownerID, olderRevision, digest)
	require.NoError(t, err)
	f.link(t, digest)
	return digest
}

// uniqueSentence is a sentence of the published unit that occurs exactly once in
// its text, and its ordinal.
func (f *classicalDeviceFixture) uniqueSentence(t *testing.T) (string, int64) {
	t.Helper()
	for _, sentence := range f.seed.unit.Result.Sentences {
		if len([]rune(sentence.Text)) < 20 || strings.Count(f.seed.unit.FullText, sentence.Text) != 1 {
			continue
		}
		var ordinal int64
		require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT sentence_ordinal FROM corpus_sentences
			WHERE owner_id = $1 AND analysis_run_id = $2 AND sentence_text = $3`,
			f.seed.ownerID, f.runID(t), sentence.Text).Scan(&ordinal))
		return sentence.Text, ordinal
	}
	t.Fatal("the fixture's unit has no sentence that occurs exactly once")
	return "", 0
}

// repeatedWord is a word of the published unit that occurs more than once, so a
// Highlight of it is ambiguous.
func (f *classicalDeviceFixture) repeatedWord(t *testing.T) string {
	t.Helper()
	var word string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT surface FROM corpus_tokens
		WHERE owner_id = $1 AND analysis_run_id = $2 AND upos <> 'PUNCT'
		GROUP BY surface HAVING count(*) > 1 AND char_length(surface) >= 2
		ORDER BY count(*) DESC, surface LIMIT 1`, f.seed.ownerID, f.runID(t)).Scan(&word))
	require.Greater(t, strings.Count(f.seed.unit.FullText, word), 1)
	return word
}

// runID is the fixture's current analysis run.
func (f *classicalDeviceFixture) runID(t *testing.T) string {
	t.Helper()
	var run string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM current_analysis_identity
		WHERE owner_id = $1 AND book_id = $2`, f.seed.ownerID, f.seed.bookID).Scan(&run))
	return run
}

// storeHighlights records one Highlight per key on a Device, all naming spine 2
// of the generated file. The imported unit is spine 0, so the spine path finds
// no unit for them and only the whole-unit match can resolve them.
func (f *classicalDeviceFixture) storeHighlights(t *testing.T, highlights map[string]domain.Highlight) {
	t.Helper()
	now := time.Unix(1790000000, 0)
	batch := domain.HighlightBatch{}
	for key, highlight := range highlights {
		highlight.Key = key
		highlight.CreatedAt = now
		highlight.UpdatedAt = now
		highlight.Pos0 = "/body/DocFragment[2]/body/p[1]/text().0"
		highlight.Pos1 = "/body/DocFragment[2]/body/p[1]/text().5"
		batch.Upserts = append(batch.Upserts, highlight)
	}
	_, err := f.store.RecordHighlights(f.ctx, f.seed.ownerID, f.device, batch, now)
	require.NoError(t, err)
}

// resolution is the stored resolution of the Highlight with the key.
func (f *classicalDeviceFixture) resolution(t *testing.T, key string) domain.HighlightResolution {
	t.Helper()
	page, err := f.store.BookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID, 0, 100)
	require.NoError(t, err)
	for _, highlight := range page.Highlights {
		if highlight.Key == key {
			return highlight.Resolution
		}
	}
	t.Fatalf("Highlight %q is not listed", key)
	return domain.HighlightResolution{}
}

func TestClassicalHighlightsResolveAcrossTheWholeUnit(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	unique, ordinal := f.uniqueSentence(t)
	repeated := f.repeatedWord(t)
	// The generator writes "Chapter 1" as a real heading between sentences; it is
	// not the published analysis text.
	heading := "Chapter 1"
	require.NotContains(t, f.seed.unit.FullText, heading)

	f.storeHighlights(t, map[string]domain.Highlight{
		"current":    {Digest: f.currentDigest, Text: unique},
		"superseded": {Digest: f.supersededDigest, Text: unique},
		"repeated":   {Digest: f.currentDigest, Text: repeated},
		"heading":    {Digest: f.currentDigest, Text: heading},
	})

	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	for _, key := range []string{"current", "superseded"} {
		resolution := f.resolution(t, key)
		assert.True(t, resolution.Resolved, "%s resolves across the whole unit", key)
		assert.Equal(t, f.seed.unit.UnitID, resolution.Unit)
		assert.Equal(t, []int64{ordinal}, resolution.Sentences)
	}
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightAmbiguous}, f.resolution(t, "repeated"))
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightNotFound}, f.resolution(t, "heading"))
}

func TestAClassicalHighlightFromAnOlderRevisionResolvesAcrossTheWholeUnit(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	unique, ordinal := f.uniqueSentence(t)
	older := f.addOlderRevisionDigest(t)
	f.storeHighlights(t, map[string]domain.Highlight{"older": {Digest: older, Text: unique}})

	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	resolution := f.resolution(t, "older")
	assert.True(t, resolution.Resolved, "a file from an older revision resolves across the whole unit")
	assert.Equal(t, f.seed.unit.UnitID, resolution.Unit)
	assert.Equal(t, []int64{ordinal}, resolution.Sentences)
}

func TestAClassicalLookupResolvesToItsOccurrence(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	var word, before, after string
	var ordinal, tokenOrdinal int64
	require.NoError(t, f.pool.QueryRow(f.ctx, `
		SELECT before.surface, word.surface, after.surface, word.sentence_ordinal, word.token_ordinal
		  FROM corpus_tokens word
		  JOIN corpus_tokens before ON before.owner_id = word.owner_id AND before.analysis_run_id = word.analysis_run_id
		                           AND before.sentence_ordinal = word.sentence_ordinal AND before.token_ordinal = word.token_ordinal - 1
		  JOIN corpus_tokens after ON after.owner_id = word.owner_id AND after.analysis_run_id = word.analysis_run_id
		                          AND after.sentence_ordinal = word.sentence_ordinal AND after.token_ordinal = word.token_ordinal + 1
		 WHERE word.owner_id = $1 AND word.analysis_run_id = $2
		 ORDER BY word.sentence_ordinal, word.token_ordinal LIMIT 1`,
		f.seed.ownerID, f.runID(t)).Scan(&before, &word, &after, &ordinal, &tokenOrdinal))

	lookup := domain.Lookup{
		Digest: f.currentDigest, Word: word, Selection: word,
		ContextBefore: before, ContextAfter: after, LookedUpAt: time.Unix(1790000000, 0),
	}
	_, err := f.store.RecordLookups(f.ctx, f.seed.ownerID, f.device, domain.LookupBatch{
		Lookups: []domain.Lookup{lookup},
	}, time.Unix(1790000100, 0))
	require.NoError(t, err)
	require.NoError(t, f.store.ResolveBookLookups(f.ctx, f.seed.ownerID, f.seed.bookID))

	page, err := f.store.BookLookups(f.ctx, f.seed.ownerID, f.seed.bookID, 0, 10)
	require.NoError(t, err)
	require.Len(t, page.Lookups, 1)
	assert.True(t, page.Lookups[0].Resolution.Resolved)
	assert.Equal(t, word, page.Lookups[0].Resolution.Sentence.Surface)

	var gotUnit string
	var gotOrdinal, gotToken int64
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT r.unit_id, r.sentence_ordinal, r.token_ordinal
		FROM lookup_resolutions r JOIN lookups l ON l.id = r.lookup_id
		WHERE l.owner_id = $1 AND l.document_digest = $2`,
		f.seed.ownerID, f.currentDigest).Scan(&gotUnit, &gotOrdinal, &gotToken))
	assert.Equal(t, f.seed.unit.UnitID, gotUnit)
	assert.Equal(t, ordinal, gotOrdinal)
	assert.Equal(t, tokenOrdinal, gotToken)
}

func TestAClassicalPositionReportKeepsItsFractionAndIsNotAnchored(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	// Spine 1 is the imported unit, so the old spine path would anchor this
	// report wrongly instead of leaving it unplaced.
	_, err := f.pool.Exec(f.ctx, `INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
		VALUES($1, $2, 'progress_sync', 0.42, now(), $3, $4, '/body/DocFragment[1]/body/p[1]/text().0')`,
		f.seed.ownerID, f.seed.bookID, f.device, f.currentDigest)
	require.NoError(t, err)

	require.NoError(t, persistence.ResolveBookPositionAnchorsWithPlanning(
		f.ctx, f.pool, f.seed.ownerID, f.seed.bookID, time.Now(), epub.PlacePosition, nil))

	var anchors int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM reading_position_anchors a
		JOIN reading_position_reports r ON r.id = a.report_id
		WHERE r.owner_id = $1 AND r.book_id = $2`, f.seed.ownerID, f.seed.bookID).Scan(&anchors))
	assert.Zero(t, anchors, "a generated classical file is never anchored through the spine path")

	var fraction float64
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT fraction::float8 FROM reading_position_reports
		WHERE owner_id = $1 AND book_id = $2`, f.seed.ownerID, f.seed.bookID).Scan(&fraction))
	assert.InDelta(t, 0.42, fraction, 1e-9, "the report keeps its stored fraction")
}

func TestAClassicalReadSpanIsKeptAndNotPlaced(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	start := time.Unix(1790000000, 0)
	_, err := f.store.RecordReadSpans(f.ctx, f.seed.ownerID, f.device, domain.ReadSpanBatch{
		Documents: []domain.ReadSpanDocument{{Digest: f.currentDigest, Title: "Anabasis", Authors: "Xenophon"}},
		// Spine 1 is the imported unit, so the old spine path would place this
		// span instead of leaving it unplaced.
		Spans: []domain.ReadSpan{{
			Digest: f.currentDigest, StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
			EndXPointer: "/body/DocFragment[1]/body/p[1]/text().5", Start: start, Duration: 30,
		}},
	}, start.Add(time.Minute))
	require.NoError(t, err)

	require.NoError(t, persistence.ResolveBookReadSpansWithPlanning(
		f.ctx, f.pool, f.seed.ownerID, f.seed.bookID, locateReadSpanEnd, nil))

	var reason string
	var unit *string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT coalesce(p.reason, ''), p.unit_id FROM read_span_placements p
		JOIN read_spans s ON s.id = p.read_span_id
		WHERE s.owner_id = $1 AND s.document_digest = $2`, f.seed.ownerID, f.currentDigest).Scan(&reason, &unit))
	assert.Equal(t, string(domain.ReadSpanClassicalFile), reason)
	assert.Nil(t, unit, "a classical file's span is not placed in a unit")
}
