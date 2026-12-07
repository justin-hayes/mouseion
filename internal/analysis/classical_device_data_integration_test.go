//go:build integration

package analysis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// classicalDeviceFixture is a classical Book in Reading whose analysis has
// published and whose current Library file is the real generated one, with the
// unit range each text spine file holds. Another generated file was current in
// between, so its digest is superseded while staying in the current revision's
// set: only the current file's digest maps to its spine slices.
type classicalDeviceFixture struct {
	ctx              context.Context
	pool             *pgxpool.Pool
	store            *persistence.PostgresStore
	files            libraryfile.Dir
	seed             generationSeed
	device           string
	currentDigest    string
	supersededDigest string
	ranges           []domain.LibraryFileTextRange
}

// newClassicalDeviceFixture is the fixture over the default cut, whose split
// falls at a sentence boundary.
func newClassicalDeviceFixture(t *testing.T) *classicalDeviceFixture {
	t.Helper()
	return newClassicalDeviceFixtureFrom(t, generationBook1())
}

// newClassicalDeviceFixtureFrom is the fixture over one cut fixture.
func newClassicalDeviceFixtureFrom(t *testing.T, book generationBook) *classicalDeviceFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "classical device store", store.Close)
	seed := seedGenerationBookFrom(t, ctx, store, pool, book)
	publishSeed(t, ctx, store, seed)

	f := &classicalDeviceFixture{ctx: ctx, pool: pool, store: store, seed: seed, files: libraryfile.NewDir(t.TempDir())}
	worker := newClassicalGenerationWorker(store, generationConfig(), f.files)
	require.NoError(t, worker.Work(ctx, &river.Job[ClassicalGenerationArgs]{Args: ClassicalGenerationArgs{
		OwnerID: seed.ownerID, BookID: seed.bookID, RunID: seed.unit.UnitID,
	}}))
	var fileID, revision, sha, generator string
	var size int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT id::text, content_revision_id::text, sha256, size_bytes, generator_version, document_digest
		FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
		seed.ownerID, seed.bookID).Scan(&fileID, &revision, &sha, &size, &generator, &f.currentDigest))
	f.ranges = storedLibraryFileTextRanges(t, ctx, pool, fileID)
	require.NotEmpty(t, f.ranges, "the generated file records a range per text spine file")

	// Keep a replacement in the same content revision: a generated file without
	// ranges replaces the real one, and then the real one is stored again. The
	// replacement's digest stays in the revision's set (ADR 0163 decision 14) and
	// is the superseded file a Highlight can still come from.
	f.supersededDigest = strings.Repeat("1", 32)
	_, err = store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: seed.ownerID, BookID: seed.bookID, SHA256: strings.Repeat("2", 64),
		DocumentDigest: f.supersededDigest, Size: 1024, ContentRevisionID: revision,
		GeneratorVersion: "test/classical-device",
	})
	require.NoError(t, err)
	_, err = store.StoreGeneratedLibraryFile(ctx, domain.GeneratedLibraryFile{
		OwnerID: seed.ownerID, BookID: seed.bookID, SHA256: sha, DocumentDigest: f.currentDigest,
		Size: size, ContentRevisionID: revision, GeneratorVersion: generator, TextRanges: f.ranges,
	})
	require.NoError(t, err)

	device, err := store.CreateDevice(ctx, seed.ownerID, "Palma", "palma-classical", "hash")
	require.NoError(t, err)
	f.device = device.ID
	f.link(t, f.currentDigest)
	f.link(t, f.supersededDigest)
	return f
}

// libraryFileTextRanges reads a Library file's stored text ranges in spine
// order.
func storedLibraryFileTextRanges(t *testing.T, ctx context.Context, pool *pgxpool.Pool, libraryFileID string) []domain.LibraryFileTextRange {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT spine_index, start_offset, end_offset
		FROM library_file_text_ranges WHERE library_file_id = $1 ORDER BY spine_index`, libraryFileID)
	require.NoError(t, err)
	defer rows.Close()
	var ranges []domain.LibraryFileTextRange
	for rows.Next() {
		var textRange domain.LibraryFileTextRange
		require.NoError(t, rows.Scan(&textRange.SpineIndex, &textRange.StartOffset, &textRange.EndOffset))
		ranges = append(ranges, textRange)
	}
	require.NoError(t, rows.Err())
	return ranges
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

// textRange is the slice of the unit text the zero-based package spine index
// holds.
func (f *classicalDeviceFixture) textRange(t *testing.T, spineIndex int) domain.LibraryFileTextRange {
	t.Helper()
	for _, textRange := range f.ranges {
		if textRange.SpineIndex == spineIndex {
			return textRange
		}
	}
	t.Fatalf("spine index %d holds no unit text", spineIndex)
	return domain.LibraryFileTextRange{}
}

// spineOfOffset is the zero-based package spine index whose slice holds the unit
// rune offset.
func (f *classicalDeviceFixture) spineOfOffset(t *testing.T, offset int64) int {
	t.Helper()
	for _, textRange := range f.ranges {
		if offset >= textRange.StartOffset && offset < textRange.EndOffset {
			return textRange.SpineIndex
		}
	}
	t.Fatalf("unit offset %d is in no text spine file", offset)
	return 0
}

// uniqueSentence is a sentence of the published unit that occurs exactly once in
// its text, and its ordinal.
func (f *classicalDeviceFixture) uniqueSentence(t *testing.T) (string, int64) {
	t.Helper()
	for _, sentence := range f.seed.unit.Result.Sentences {
		if len([]rune(sentence.Text)) < 20 || strings.Count(f.seed.unit.FullText, sentence.Text) != 1 {
			continue
		}
		return sentence.Text, f.sentenceOrdinal(t, sentence.Text)
	}
	t.Fatal("the fixture's unit has no sentence that occurs exactly once")
	return "", 0
}

// repeatedWord is a word of the published unit that occurs more than once, so a
// whole-unit Highlight of it is ambiguous.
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

// repeatedWordIn is a word that occurs more than once inside the slice of the
// unit text the zero-based package spine index holds.
func (f *classicalDeviceFixture) repeatedWordIn(t *testing.T, spineIndex int) string {
	t.Helper()
	textRange := f.textRange(t, spineIndex)
	counts := map[string]int{}
	for _, sentence := range f.seed.unit.Result.Sentences {
		for _, token := range sentence.Tokens {
			start := int64(token.Location.StartOffset) //nolint:gosec // a fixture's rune offsets fit int64.
			if start >= textRange.StartOffset && start < textRange.EndOffset && letterWord(token.Surface) {
				counts[token.Surface]++
			}
		}
	}
	for word, count := range counts {
		if count > 1 {
			return word
		}
	}
	t.Fatalf("spine index %d repeats no word", spineIndex)
	return ""
}

// wordInBothSlices is a word that occurs exactly once in each text spine file's
// slice, so it is ambiguous across the whole Work and unambiguous in each file.
func (f *classicalDeviceFixture) wordInBothSlices(t *testing.T) string {
	t.Helper()
	require.Len(t, f.ranges, 2, "the fixture has two text spine files")
	words := map[string]bool{}
	for _, sentence := range f.seed.unit.Result.Sentences {
		for _, token := range sentence.Tokens {
			if letterWord(token.Surface) {
				words[token.Surface] = true
			}
		}
	}
	for word := range words {
		spans := f.wordSpans(t, word)
		if len(spans) != 2 {
			continue
		}
		first, second := f.spineOfOffset(t, spans[0][0]), f.spineOfOffset(t, spans[1][0])
		if first == f.ranges[0].SpineIndex && second == f.ranges[1].SpineIndex {
			return word
		}
	}
	t.Fatal("the fixture's unit has no word in both text spine files")
	return ""
}

// wordSpans lists the unit rune spans of every printed occurrence of a word.
func (f *classicalDeviceFixture) wordSpans(t *testing.T, word string) [][2]int64 {
	t.Helper()
	var spans [][2]int64
	for _, sentence := range f.seed.unit.Result.Sentences {
		for _, token := range sentence.Tokens {
			if token.Surface == word {
				spans = append(spans, [2]int64{
					int64(token.Location.StartOffset), //nolint:gosec // a fixture's rune offsets fit int64.
					int64(token.Location.EndOffset),   //nolint:gosec // a fixture's rune offsets fit int64.
				})
			}
		}
	}
	return spans
}

// letterWord reports whether a surface is a word of at least two letters, so a
// test never highlights punctuation.
func letterWord(surface string) bool {
	runes := []rune(surface)
	if len(runes) < 2 {
		return false
	}
	for _, r := range runes {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// splitSentence is the published sentence the two text spine files divide, with
// a word from each half.
type splitSentence struct {
	text                  string
	firstHalf, secondHalf string
}

// sentenceSplitAtTheBookBreak is the sentence a Constituent-book break splits
// mid-way, with a word from each half that occurs once in the unit.
func (f *classicalDeviceFixture) sentenceSplitAtTheBookBreak(t *testing.T) splitSentence {
	t.Helper()
	require.Len(t, f.ranges, 2, "the fixture has two text spine files")
	split := f.ranges[1].StartOffset
	for _, sentence := range f.seed.unit.Result.Sentences {
		start := int64(sentence.Location.StartOffset) //nolint:gosec // a fixture's rune offsets fit int64.
		end := int64(sentence.Location.EndOffset)     //nolint:gosec // a fixture's rune offsets fit int64.
		if start >= split || end <= split {
			continue
		}
		found := splitSentence{text: sentence.Text}
		for _, token := range sentence.Tokens {
			tokenStart := int64(token.Location.StartOffset) //nolint:gosec // a fixture's rune offsets fit int64.
			tokenEnd := int64(token.Location.EndOffset)     //nolint:gosec // a fixture's rune offsets fit int64.
			if !letterWord(token.Surface) || len(f.wordSpans(t, token.Surface)) != 1 {
				continue
			}
			if tokenEnd <= split && found.firstHalf == "" {
				found.firstHalf = token.Surface
			}
			if tokenStart >= split && found.secondHalf == "" {
				found.secondHalf = token.Surface
			}
		}
		if found.firstHalf != "" && found.secondHalf != "" {
			return found
		}
	}
	t.Fatal("the fixture's unit has no sentence split at its book break")
	return splitSentence{}
}

// sentenceOrdinal is the published sentence's ordinal in the fixture's unit.
func (f *classicalDeviceFixture) sentenceOrdinal(t *testing.T, text string) int64 {
	t.Helper()
	var ordinal int64
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT sentence_ordinal FROM corpus_sentences
		WHERE owner_id = $1 AND analysis_run_id = $2 AND sentence_text = $3`,
		f.seed.ownerID, f.runID(t), text).Scan(&ordinal))
	return ordinal
}

// sentenceStart is the published sentence's first rune offset in the unit.
func (f *classicalDeviceFixture) sentenceStart(t *testing.T, text string) int64 {
	t.Helper()
	var start int64
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT start_offset FROM corpus_sentences
		WHERE owner_id = $1 AND analysis_run_id = $2 AND sentence_text = $3`,
		f.seed.ownerID, f.runID(t), text).Scan(&start))
	return start
}

// sentenceAtOffset is the ordinal of the published sentence a unit rune offset
// falls in.
func (f *classicalDeviceFixture) sentenceAtOffset(t *testing.T, offset int64) int64 {
	t.Helper()
	for _, sentence := range f.seed.unit.Result.Sentences {
		start := int64(sentence.Location.StartOffset) //nolint:gosec // a fixture's rune offsets fit int64.
		end := int64(sentence.Location.EndOffset)     //nolint:gosec // a fixture's rune offsets fit int64.
		if offset >= start && offset < end {
			return f.sentenceOrdinal(t, sentence.Text)
		}
	}
	t.Fatalf("unit offset %d is in no published sentence", offset)
	return 0
}

// runID is the fixture's current analysis run.
func (f *classicalDeviceFixture) runID(t *testing.T) string {
	t.Helper()
	var run string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT analysis_run_id::text FROM current_analysis_identity
		WHERE owner_id = $1 AND book_id = $2`, f.seed.ownerID, f.seed.bookID).Scan(&run))
	return run
}

// deviceHighlight is one Highlight to record on the fixture's Device: a Document
// digest, the zero-based package spine index its xpointers name, and the text
// selected.
type deviceHighlight struct {
	Digest string
	Spine  int
	Text   string
}

// storeHighlights records one Highlight per key on the Device.
func (f *classicalDeviceFixture) storeHighlights(t *testing.T, highlights map[string]deviceHighlight) {
	t.Helper()
	now := time.Unix(1790000000, 0)
	batch := domain.HighlightBatch{}
	for key, highlight := range highlights {
		// DocFragment[N] is the Nth spine item, counted from 1.
		prefix := fmt.Sprintf("/body/DocFragment[%d]/body/p[1]/text().", highlight.Spine+1)
		batch.Upserts = append(batch.Upserts, domain.Highlight{
			Digest: highlight.Digest, Key: key, CreatedAt: now, UpdatedAt: now,
			Pos0: prefix + "0", Pos1: prefix + "5", Text: highlight.Text,
		})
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

// highlightResolutionJobs is how many live Highlight resolution jobs the Book
// has.
func (f *classicalDeviceFixture) highlightResolutionJobs(t *testing.T) int {
	t.Helper()
	var jobs int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job
		WHERE kind = $1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id' = $2`,
		(HighlightResolutionArgs{}).Kind(), f.seed.bookID).Scan(&jobs))
	return jobs
}

// assertResolvedInsideSpine asserts the Highlight resolved to the sentence and
// inside the spine file's slice.
func (f *classicalDeviceFixture) assertResolvedInsideSpine(t *testing.T, key string, spineIndex int, ordinal int64) {
	t.Helper()
	resolution := f.resolution(t, key)
	require.True(t, resolution.Resolved, "%s resolves", key)
	assert.Equal(t, f.seed.unit.UnitID, resolution.Unit)
	assert.Equal(t, []int64{ordinal}, resolution.Sentences, "%s covers the sentence", key)
	textRange := f.textRange(t, spineIndex)
	assert.GreaterOrEqual(t, int64(resolution.Span.Start), textRange.StartOffset, "%s starts inside its slice", key)
	assert.LessOrEqual(t, int64(resolution.Span.End), textRange.EndOffset, "%s ends inside its slice", key)
}

func TestAClassicalHighlightResolvesInsideItsSpineFileWhereTheWholeWorkIsAmbiguous(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixtureFrom(t, generationBook{
		cutFile: "classical-device-spine-break.conllu", key: "xen-anab-spine-break", workTitle: "Anabasis",
		sourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", originalTitle: "Ἀνάβασις",
		constituentBooks: 2,
	})
	word := f.wordInBothSlices(t)
	_, reason := domain.MatchHighlight(f.seed.unit.FullText, word)
	require.Equal(t, domain.HighlightAmbiguous, reason, "the word is ambiguous across the whole Work")
	spans := f.wordSpans(t, word)
	require.Len(t, spans, 2)
	firstOrdinal := f.sentenceAtOffset(t, spans[0][0])
	secondOrdinal := f.sentenceAtOffset(t, spans[1][0])

	f.storeHighlights(t, map[string]deviceHighlight{
		"first-file":  {Digest: f.currentDigest, Spine: f.ranges[0].SpineIndex, Text: word},
		"second-file": {Digest: f.currentDigest, Spine: f.ranges[1].SpineIndex, Text: word},
		"superseded":  {Digest: f.supersededDigest, Spine: f.ranges[0].SpineIndex, Text: word},
	})
	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	f.assertResolvedInsideSpine(t, "first-file", f.ranges[0].SpineIndex, firstOrdinal)
	f.assertResolvedInsideSpine(t, "second-file", f.ranges[1].SpineIndex, secondOrdinal)
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightAmbiguous}, f.resolution(t, "superseded"),
		"a superseded file keeps the whole-unit match")
}

func TestAClassicalHighlightInASentenceSplitAtTheBookBreakResolvesToThatSentence(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixtureFrom(t, generationBook{
		cutFile: "classical-device-spine-break.conllu", key: "xen-anab-spine-break", workTitle: "Anabasis",
		sourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", originalTitle: "Ἀνάβασις",
		constituentBooks: 2,
	})
	split := f.sentenceSplitAtTheBookBreak(t)
	ordinal := f.sentenceOrdinal(t, split.text)

	f.storeHighlights(t, map[string]deviceHighlight{
		"first-half":  {Digest: f.currentDigest, Spine: f.ranges[0].SpineIndex, Text: split.firstHalf},
		"second-half": {Digest: f.currentDigest, Spine: f.ranges[1].SpineIndex, Text: split.secondHalf},
	})
	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	f.assertResolvedInsideSpine(t, "first-half", f.ranges[0].SpineIndex, ordinal)
	f.assertResolvedInsideSpine(t, "second-half", f.ranges[1].SpineIndex, ordinal)
}

func TestClassicalHighlightsOutsideTheTextSpineFilesStayUnresolved(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	unique, _ := f.uniqueSentence(t)
	// The generator's real imprint opens with this line; it is not the published
	// analysis text.
	imprint := "This ebook was produced by Mouseion."
	require.NotContains(t, f.seed.unit.FullText, imprint)

	f.storeHighlights(t, map[string]deviceHighlight{
		// The text of the covers is analysis text, but the spine file it names
		// holds no analysis text, so it is never guessed from the Work.
		"title-page": {Digest: f.currentDigest, Spine: 0, Text: unique},
		"imprint":    {Digest: f.currentDigest, Spine: 1, Text: imprint},
		"colophon":   {Digest: f.currentDigest, Spine: 4, Text: unique},
	})
	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	for _, key := range []string{"title-page", "imprint", "colophon"} {
		assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightNotFound}, f.resolution(t, key),
			"%s holds no unit text", key)
	}
}

func TestASupersededClassicalFileResolvesHighlightAcrossTheWholeUnit(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	unique, ordinal := f.uniqueSentence(t)
	repeated := f.repeatedWord(t)
	repeatedInSlice := f.repeatedWordIn(t, f.ranges[0].SpineIndex)
	spine := f.spineOfOffset(t, f.sentenceStart(t, unique))

	f.storeHighlights(t, map[string]deviceHighlight{
		"superseded":        {Digest: f.supersededDigest, Spine: f.ranges[0].SpineIndex, Text: unique},
		"superseded-repeat": {Digest: f.supersededDigest, Spine: f.ranges[0].SpineIndex, Text: repeated},
		"current":           {Digest: f.currentDigest, Spine: spine, Text: unique},
		"repeat-in-slice":   {Digest: f.currentDigest, Spine: f.ranges[0].SpineIndex, Text: repeatedInSlice},
	})
	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	resolution := f.resolution(t, "superseded")
	assert.True(t, resolution.Resolved, "a superseded file resolves across the whole unit")
	assert.Equal(t, f.seed.unit.UnitID, resolution.Unit)
	assert.Equal(t, []int64{ordinal}, resolution.Sentences)
	f.assertResolvedInsideSpine(t, "current", spine, ordinal)
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightAmbiguous}, f.resolution(t, "superseded-repeat"))
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightAmbiguous}, f.resolution(t, "repeat-in-slice"),
		"text repeated inside one slice is still ambiguous")
}

func TestAClassicalHighlightFromAnOlderRevisionResolvesAcrossTheWholeUnit(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	unique, ordinal := f.uniqueSentence(t)
	older := f.addOlderRevisionDigest(t)
	f.storeHighlights(t, map[string]deviceHighlight{"older": {Digest: older, Spine: f.ranges[0].SpineIndex, Text: unique}})

	require.NoError(t, f.store.ResolveBookHighlights(f.ctx, f.seed.ownerID, f.seed.bookID))

	resolution := f.resolution(t, "older")
	assert.True(t, resolution.Resolved, "a file from an older revision resolves across the whole unit")
	assert.Equal(t, f.seed.unit.UnitID, resolution.Unit)
	assert.Equal(t, []int64{ordinal}, resolution.Sentences)
}

func TestTheStartupCatchUpReResolvesAWholeUnitClassicalHighlight(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixtureFrom(t, generationBook{
		cutFile: "classical-device-spine-break.conllu", key: "xen-anab-spine-break", workTitle: "Anabasis",
		sourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", originalTitle: "Ἀνάβασις",
		constituentBooks: 2,
	})
	word := f.wordInBothSlices(t)
	spans := f.wordSpans(t, word)
	ordinal := f.sentenceAtOffset(t, spans[0][0])
	_, repeatedReason := domain.MatchHighlight(f.seed.unit.FullText, word)
	require.Equal(t, domain.HighlightAmbiguous, repeatedReason, "the whole-unit rule found the word twice")
	split := f.sentenceSplitAtTheBookBreak(t)
	guessedSpan := f.wordSpans(t, split.firstHalf)[0]

	f.storeHighlights(t, map[string]deviceHighlight{
		// The current file's first text spine file holds the word once, but the
		// whole-unit rule found it twice.
		"whole-unit": {Digest: f.currentDigest, Spine: f.ranges[0].SpineIndex, Text: word},
		// The old rule guessed the imprint's text from elsewhere in the Work.
		"guessed": {Digest: f.currentDigest, Spine: 1, Text: split.firstHalf},
	})

	// Record what the whole-unit rule stored: ambiguous for the repeated word,
	// and a resolved span for the imprint's text.
	_, err := f.pool.Exec(f.ctx, `INSERT INTO highlight_resolutions(highlight_id, analysis_run_id, reason)
		SELECT h.id, $3, $4 FROM highlights h
		 WHERE h.owner_id = $1 AND h.document_digest = $2 AND h.key = 'whole-unit'`,
		f.seed.ownerID, f.currentDigest, f.runID(t), string(repeatedReason))
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO highlight_resolutions(highlight_id, analysis_run_id, corpus_id, unit_id, span_start, span_end)
		SELECT h.id, cai.analysis_run_id, cai.corpus_id, $4, $5, $6
		  FROM highlights h
		  JOIN current_analysis_identity cai ON cai.owner_id = h.owner_id AND cai.book_id = $3
		 WHERE h.owner_id = $1 AND h.document_digest = $2 AND h.key = 'guessed'`,
		f.seed.ownerID, f.currentDigest, f.seed.bookID, f.seed.unit.UnitID, guessedSpan[0], guessedSpan[1])
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `DELETE FROM river_job WHERE kind = $1`, (HighlightResolutionArgs{}).Kind())
	require.NoError(t, err)

	client, err := river.NewClient(riverpgxv5.New(f.pool), &river.Config{})
	require.NoError(t, err)
	service := NewService(f.pool, client)
	require.NoError(t, service.EnqueueMissingHighlightResolutions(f.ctx))
	require.NoError(t, service.EnqueueMissingHighlightResolutions(f.ctx))
	require.Equal(t, 1, f.highlightResolutionJobs(t), "the startup catch-up queues the Book once")

	require.NoError(t, (&HighlightResolutionWorker{Pool: f.pool}).Work(f.ctx, &river.Job[HighlightResolutionArgs]{
		Args: HighlightResolutionArgs{OwnerID: f.seed.ownerID, BookID: f.seed.bookID},
	}))

	f.assertResolvedInsideSpine(t, "whole-unit", f.ranges[0].SpineIndex, ordinal)
	assert.Equal(t, domain.HighlightResolution{Tried: true, Reason: domain.HighlightNotFound}, f.resolution(t, "guessed"),
		"the imprint's text is no longer guessed from the Work")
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

// classicalPositionAnchor is a stored anchor of a report, with coalesced nulls
// for a unit-precision one.
type classicalPositionAnchor struct {
	unit      string
	precision string
	offset    int64
	ordinal   int64
}

// positionReport records a progress_sync Position report and returns its ID.
func (f *classicalDeviceFixture) positionReport(t *testing.T, digest, progress string, fraction float64) int64 {
	t.Helper()
	var id int64
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO reading_position_reports(owner_id, book_id, source, fraction, recorded_at, device_id, document_digest, progress)
		VALUES($1, $2, 'progress_sync', $3, now(), $4, $5, $6) RETURNING id`,
		f.seed.ownerID, f.seed.bookID, fraction, f.device, digest, progress).Scan(&id))
	return id
}

// anchorPositions anchors the Book's reports over the fixture's Library file
// volume.
func (f *classicalDeviceFixture) anchorPositions(t *testing.T) {
	t.Helper()
	locators := persistence.PositionAnchoringLocators{
		Place: epub.PlacePosition, PlaceClassical: epub.PlaceClassicalPosition, ReadLibraryFile: f.files.Read,
	}
	require.NoError(t, persistence.ResolveBookPositionAnchorsWithPlanning(
		f.ctx, f.pool, f.seed.ownerID, f.seed.bookID, time.Now(), locators, nil))
}

// anchor is the stored anchor of a report, and whether it has one.
func (f *classicalDeviceFixture) anchor(t *testing.T, reportID int64) (classicalPositionAnchor, bool) {
	t.Helper()
	var anchor classicalPositionAnchor
	err := f.pool.QueryRow(f.ctx, `SELECT unit_id, precision, coalesce(unit_offset, -1), coalesce(sentence_ordinal, -1)
		FROM reading_position_anchors WHERE report_id = $1`, reportID).
		Scan(&anchor.unit, &anchor.precision, &anchor.offset, &anchor.ordinal)
	if errors.Is(err, pgx.ErrNoRows) {
		return classicalPositionAnchor{}, false
	}
	require.NoError(t, err)
	return anchor, true
}

// readingSentence is the sentence Book detail quotes for the Book's position.
func (f *classicalDeviceFixture) readingSentence(t *testing.T) *domain.PositionSentence {
	t.Helper()
	detail, err := f.store.GetBookDetailWithChapter(f.ctx, f.seed.ownerID, f.seed.bookID)
	require.NoError(t, err)
	if detail.ReadingPosition == nil {
		return nil
	}
	return detail.ReadingPosition.Sentence
}

// positionAnchorJobs is how many live Position anchoring jobs the Book has.
func (f *classicalDeviceFixture) positionAnchorJobs(t *testing.T) int {
	t.Helper()
	var jobs int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job
		WHERE kind = $1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id' = $2`,
		(PositionAnchorArgs{}).Kind(), f.seed.bookID).Scan(&jobs))
	return jobs
}

// revisionAccepts reports whether the Book's current content revision accepts
// the Document digest, as a superseded generated file's digest stays in it.
func (f *classicalDeviceFixture) revisionAccepts(t *testing.T, digest string) bool {
	t.Helper()
	var accepted bool
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT EXISTS (
		SELECT 1 FROM current_analysis_identity ca
		  JOIN source_content_revision_document_digests d
		    ON d.owner_id = ca.owner_id AND d.revision_id = ca.content_revision_id
		 WHERE ca.owner_id = $1 AND ca.book_id = $2 AND d.document_digest = $3)`,
		f.seed.ownerID, f.seed.bookID, digest).Scan(&accepted))
	return accepted
}

func TestAClassicalPositionReportAnchorsToTheSentenceItsXPointerNames(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	// Book 1's second text spine paragraph holds the unit's second sentence.
	secondSentence := f.seed.unit.Result.Sentences[1].Text
	report := f.positionReport(t, f.currentDigest, "/body/DocFragment[3]/body/section[1]/p[2]/text().0", 0.42)

	f.anchorPositions(t)

	anchor, ok := f.anchor(t, report)
	require.True(t, ok, "the current generated file's report is anchored")
	assert.Equal(t, f.seed.unit.UnitID, anchor.unit)
	assert.Equal(t, string(domain.PositionPrecisionExact), anchor.precision)
	assert.Equal(t, f.sentenceStart(t, secondSentence), anchor.offset)
	assert.Equal(t, f.sentenceOrdinal(t, secondSentence), anchor.ordinal)

	sentence := f.readingSentence(t)
	require.NotNil(t, sentence, "Book detail quotes the sentence the position is in")
	assert.Equal(t, secondSentence, sentence.Text)
	assert.Equal(t, domain.PositionPrecisionExact, sentence.Precision)
}

func TestASupersededClassicalFileKeepsItsPositionReportUnanchored(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	require.True(t, f.revisionAccepts(t, f.supersededDigest),
		"the superseded digest stays in the current revision's set")
	report := f.positionReport(t, f.supersededDigest, "/body/DocFragment[3]/body/section[1]/p[2]/text().0", 0.42)

	f.anchorPositions(t)

	_, ok := f.anchor(t, report)
	assert.False(t, ok, "a superseded generated file is never re-anchored")
	assert.Nil(t, f.readingSentence(t))

	var fraction float64
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT fraction::float8 FROM reading_position_reports WHERE id = $1`, report).Scan(&fraction))
	assert.InDelta(t, 0.42, fraction, 1e-9, "the report keeps its stored fraction")
}

func TestTheStartupCatchUpAnchorsAClassicalPositionReport(t *testing.T) {
	t.Parallel()
	f := newClassicalDeviceFixture(t)
	secondSentence := f.seed.unit.Result.Sentences[1].Text
	report := f.positionReport(t, f.currentDigest, "/body/DocFragment[3]/body/section[1]/p[2]/text().0", 0.42)
	require.Zero(t, f.positionAnchorJobs(t))

	client, err := river.NewClient(riverpgxv5.New(f.pool), &river.Config{})
	require.NoError(t, err)
	service := NewService(f.pool, client)
	require.NoError(t, service.EnqueueMissingPositionAnchors(f.ctx))
	require.NoError(t, service.EnqueueMissingPositionAnchors(f.ctx))
	require.Equal(t, 1, f.positionAnchorJobs(t), "the startup catch-up queues the Book once")

	worker := &PositionAnchorWorker{Pool: f.pool, Files: f.files}
	require.NoError(t, worker.Work(f.ctx, &river.Job[PositionAnchorArgs]{
		Args: PositionAnchorArgs{OwnerID: f.seed.ownerID, BookID: f.seed.bookID},
	}))

	anchor, ok := f.anchor(t, report)
	require.True(t, ok, "the catch-up's job anchors the report recorded before it")
	assert.Equal(t, f.sentenceOrdinal(t, secondSentence), anchor.ordinal)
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
