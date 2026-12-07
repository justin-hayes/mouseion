//go:build integration

package analysis

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/classicalepub"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingfeed"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type generationSeed struct {
	ownerID, bookID string
	definition      domain.ReadingUnitDefinition
	data            []byte
	unit            ancientgreek.PreparedUnit
}

// generationConfig supplies the source layer the seed pins, so the generator
// can render its imprint credit.
func generationConfig() ClassicalPreparationConfig {
	return ClassicalPreparationConfig{Layers: classical.Layers{Layers: []classical.Layer{{
		Key: "oga-src-v0.2.0-text", Release: "v0.2.0", BaseURL: "https://example.test/data/",
		Record:       "10.5281/zenodo.15199546",
		LicenceClass: classical.LicenceClassSourceContent, Restriction: classical.RestrictionShareAlike,
		DeployerRegisterRow: "Fixture OGA text layer.",
		Credit: &classical.Credit{
			ReleaseName: "Opera Graeca Adnotata", Abbreviation: "OGA",
			RepositoryURL: "https://github.com/mgbilby/oga_src",
			Licence:       "CC BY-SA 4.0", LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
		},
	}}}}
}

// generationBook names the cut fixture and definition one generation seed
// registers. The fixture file is a test file under ancientgreek's testdata; the
// definition's source file name stays the pinned Perseus edition the generator
// names in the package.
type generationBook struct {
	cutFile          string
	key              string
	workTitle        string
	sourceFileName   string
	originalTitle    string
	constituentBooks int
}

// generationBook1 is the fixture the generation tests cut: two Constituent
// books of one Work, each starting at a sentence boundary.
func generationBook1() generationBook {
	return generationBook{
		cutFile: "oga-src-book1.conllu", key: "xen-anab-generation", workTitle: "Anabasis",
		sourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", originalTitle: "Ἀνάβασις",
		constituentBooks: 2,
	}
}

// seedGenerationBook registers a classical Book in Reading and stores the
// source the generation job cuts.
func seedGenerationBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, pool *pgxpool.Pool) generationSeed {
	t.Helper()
	return seedGenerationBookFrom(t, ctx, store, pool, generationBook1())
}

// seedGenerationBookFrom registers a classical Book in Reading from the given
// cut fixture and stores the source the generation job cuts.
func seedGenerationBookFrom(t *testing.T, ctx context.Context, store *persistence.PostgresStore, pool *pgxpool.Pool, book generationBook) generationSeed {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", book.cutFile))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	seed := generationSeed{data: data, definition: domain.ReadingUnitDefinition{
		Key: book.key, Language: classical.Language, WorkTitle: book.workTitle, WorkAuthor: "Xenophon",
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: book.sourceFileName, SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}}
	owner, err := store.CreateUser(ctx, "generation-owner")
	require.NoError(t, err)
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, seed.definition)
	require.NoError(t, err)
	seed.ownerID, seed.bookID = owner.ID, registration.BookID
	// Startup reconciliation normally supplies these reviewed catalog facts.
	// The fixture spans two constituent books, so the generator must split it,
	// and the text layer supplies the imprint credit the generator renders.
	_, err = pool.Exec(ctx, `UPDATE reading_units SET constituent_books = $2, source_format = 'oga-conllu',
		source_layer = 'oga-src-v0.2.0-text'
		WHERE definition_key = $1`, seed.definition.Key, book.constituentBooks)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE works SET greek_title = $2 WHERE definition_key = $1`, seed.definition.Key, book.originalTitle)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: seed.definition.SourceFileSHA256, Layer: "oga", FileName: seed.definition.SourceFileName,
		Size: int64(len(data)), Content: data,
	}))
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	seed.unit, err = parsed.CutUnit(seed.definition)
	require.NoError(t, err)
	return seed
}

// publishSeed writes the analysis the generation job compares against.
func publishSeed(t *testing.T, ctx context.Context, store *persistence.PostgresStore, seed generationSeed) {
	t.Helper()
	written, err := NewGreekImportWriter(store).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID: seed.ownerID, BookID: seed.bookID, Definition: seed.definition,
		SourceBytes: seed.data, FullText: seed.unit.FullText, UnitID: seed.unit.UnitID, UnitTitle: seed.definition.WorkTitle,
		Result: seed.unit.Result, SyntaxState: seed.unit.SyntaxState, NativeTagScheme: seed.unit.NativeTagScheme,
		AnalyzerName: seed.unit.AnalyzerName, AnalyzerVersion: seed.unit.AnalyzerVersion, ConfigIdentity: seed.unit.ConfigIdentity,
	})
	require.NoError(t, err)
	// The production preparation worker records the prepared definition after
	// the import publishes; these fixtures write the import directly.
	target, err := store.LoadClassicalPreparationTarget(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalPreparedDefinition(ctx, domain.ClassicalPreparedDefinition{
		OwnerID: target.OwnerID, BookID: target.BookID, ReadingUnitKey: target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision, SourceFileSHA256: target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion, AnalysisRunID: written.RunID,
	}))
}

// TestClassicalGenerationStoresAServedDeviceFile is the tracer bullet end to
// end: publication queues generation on the serial classical queue, the job
// stores a current generated file, its digest joins the revision, and the feed
// and file route serve it without a cover.
func TestClassicalGenerationStoresAServedDeviceFile(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedGenerationBook(t, ctx, store, pool)

	files := libraryfile.NewDir(t.TempDir())
	workers := river.NewWorkers()
	config := generationConfig()
	preparation := AddClassicalPreparationWorker(workers, store, config)
	AddClassicalGenerationWorker(workers, store, config, files)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{ClassicalPreparationQueue: {MaxWorkers: 1}},
		Workers: workers,
	})
	require.NoError(t, err)
	preparation.Client = client
	require.NoError(t, client.Start(ctx))
	testutil.StopOnCleanup(t, "classical generation client", client.Stop)

	service := NewService(store.Pool(), client).WithClassicalPreparationStore(store)
	_, err = service.SubmitClassicalPreparation(ctx, seed.ownerID, seed.bookID)
	require.NoError(t, err)

	var sha, digest, generator, revision string
	testutil.Eventually(t, 30*time.Second, "a generated Library file", func() (bool, string) {
		err := pool.QueryRow(ctx, `SELECT sha256, document_digest, generator_version, content_revision_id::text
			FROM library_files WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated'`,
			seed.ownerID, seed.bookID).Scan(&sha, &digest, &generator, &revision)
		if err != nil {
			return false, err.Error()
		}
		return true, ""
	})
	assert.Equal(t, classicalepub.GeneratorVersion, generator)

	var hasCalibre bool
	require.NoError(t, pool.QueryRow(ctx, `SELECT calibre_library_id IS NOT NULL FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, seed.ownerID, seed.bookID).Scan(&hasCalibre))
	assert.False(t, hasCalibre, "a generated file has no Calibre library")

	var origin string
	require.NoError(t, pool.QueryRow(ctx, `SELECT origin FROM source_content_revision_document_digests
		WHERE owner_id = $1 AND revision_id = $2 AND document_digest = $3`, seed.ownerID, revision, digest).Scan(&origin))
	assert.Equal(t, string(domain.DocumentDigestOriginLibraryFile), origin)

	// The job stores the range of the unit each text spine file holds, keyed by
	// the file's actual package spine index: after the title page and imprint,
	// before the colophon.
	rangeRows, err := pool.Query(ctx, `SELECT spine_index, start_offset, end_offset
		FROM library_file_text_ranges
		WHERE library_file_id = (SELECT id FROM library_files
			WHERE owner_id = $1 AND book_id = $2 AND state = 'current' AND provenance = 'generated')
		ORDER BY spine_index`, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	var ranges []domain.LibraryFileTextRange
	for rangeRows.Next() {
		var textRange domain.LibraryFileTextRange
		require.NoError(t, rangeRows.Scan(&textRange.SpineIndex, &textRange.StartOffset, &textRange.EndOffset))
		ranges = append(ranges, textRange)
	}
	require.NoError(t, rangeRows.Err())
	rangeRows.Close()
	require.Len(t, ranges, 2, "one range per constituent book")
	assert.Equal(t, []int{2, 3}, []int{ranges[0].SpineIndex, ranges[1].SpineIndex})
	assert.Zero(t, ranges[0].StartOffset)
	assert.Equal(t, ranges[0].EndOffset, ranges[1].StartOffset, "the ranges are contiguous")
	assert.Equal(t, int64(len([]rune(seed.unit.FullText))), ranges[1].EndOffset)
	assert.Equal(t, ranges[0].EndOffset, int64(firstGenerationTokenOffset(t, seed.unit, "2")), //nolint:gosec // a fixture's rune offsets fit int64.
		"the split is the next book's first token")

	path, err := files.Path(sha)
	require.NoError(t, err)
	generated, err := os.ReadFile(path) //nolint:gosec // a test reads the file it just wrote
	require.NoError(t, err)
	sum := sha256.Sum256(generated)
	assert.Equal(t, sha, hex.EncodeToString(sum[:]))
	assert.Equal(t, digest, download.PartialMD5Of(generated))
	cover := string(readEPUBEntry(t, generated, "OEBPS/cover.svg"))
	assert.Contains(t, cover, "Greek", "the cover names the Definition language")
	assert.Contains(t, cover, "Ἀνάβασις", "the cover shows the original title")
	assert.Contains(t, cover, "Xenophon")
	titlePage := string(readEPUBEntry(t, generated, "OEBPS/text/titlepage.xhtml"))
	assert.Contains(t, titlePage, `lang="grc"`, "the title page sets the original title's language")
	assert.Contains(t, titlePage, "Ἀνάβασις", "the target's original title reaches the title page")
	imprint := string(readEPUBEntry(t, generated, "OEBPS/text/imprint.xhtml"))
	assert.Contains(t, imprint, "Marchant 1904")
	assert.Contains(t, imprint, "10.5281/zenodo.15199546", "the source layer's DOI reaches the imprint")

	devices := auth.NewDeviceService(store)
	device, err := devices.IssueDevice(ctx, seed.ownerID, "Palma")
	require.NoError(t, err)
	handler := webauth.RequireDeviceBasic(devices, readingfeed.New(store, files))
	get := func(path string) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		request.SetBasicAuth(device.Device.Username, device.Password)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	feed := feedFor(t, get("/opds"))
	require.Len(t, feed.Entries, 1)
	entry := feed.Entries[0]
	assert.Equal(t, "Anabasis", entry.Title)
	assert.Equal(t, "Xenophon", entry.Author)
	assert.Equal(t, "grc", entry.Language)
	for _, link := range entry.Links {
		assert.NotEqual(t, "http://opds-spec.org/image", link.Rel, "a generated classical Book has no cover link")
		assert.NotEqual(t, "http://opds-spec.org/image/thumbnail", link.Rel)
	}
	var coverState string
	require.NoError(t, pool.QueryRow(ctx, `SELECT state FROM book_cover_states WHERE owner_id = $1 AND book_id = $2`,
		seed.ownerID, seed.bookID).Scan(&coverState))
	assert.Equal(t, domain.BookCoverNone, coverState, "the generated cover is not stored as the Book's cover")

	file := get("/opds/books/" + seed.bookID + "/file")
	require.Equal(t, http.StatusOK, file.Code)
	assert.Equal(t, generated, file.Body.Bytes())
	assert.Equal(t, `attachment; filename="Xenophon - Anabasis.epub"`, file.Header().Get("Content-Disposition"))

	// Leaving Reading removes the Book and keeps the file; returning reuses it.
	_, err = pool.Exec(ctx, `UPDATE book_membership SET state = 'removed', removed_at = now(), activated_at = NULL
		WHERE owner_id = $1 AND book_id = $2`, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	assert.Empty(t, feedFor(t, get("/opds")).Entries)

	_, err = pool.Exec(ctx, `UPDATE book_membership SET state = 'active', removed_at = NULL, activated_at = now()
		WHERE owner_id = $1 AND book_id = $2`, seed.ownerID, seed.bookID)
	require.NoError(t, err)
	rejoined := feedFor(t, get("/opds"))
	require.Len(t, rejoined.Entries, 1)
	var joinedSHA string
	require.NoError(t, pool.QueryRow(ctx, `SELECT sha256 FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, seed.ownerID, seed.bookID).Scan(&joinedSHA))
	assert.Equal(t, sha, joinedSHA, "the same file rejoins without regeneration")
	var rows int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM library_files WHERE owner_id = $1 AND book_id = $2`,
		seed.ownerID, seed.bookID).Scan(&rows))
	assert.Equal(t, 1, rows, "no second generation happened")
}

// TestClassicalGenerationIsNotQueuedOutsideReading proves publication for a
// Book that is not in Reading queues no device-file work.
func TestClassicalGenerationIsNotQueuedOutsideReading(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedGenerationBook(t, ctx, store, pool)
	_, err = pool.Exec(ctx, `UPDATE book_membership SET state = 'removed', removed_at = now(), activated_at = NULL
		WHERE owner_id = $1 AND book_id = $2`, seed.ownerID, seed.bookID)
	require.NoError(t, err)

	publishSeed(t, ctx, store, seed)

	var jobs int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind = $1`, "generate_classical_library_file").Scan(&jobs))
	assert.Zero(t, jobs, "a Book outside Reading queues no generation")
}

// TestClassicalGenerationRefusesACutThatDiffersFromThePublishedAnalysis proves a
// mismatched cut writes nothing and reports its stable code.
func TestClassicalGenerationRefusesACutThatDiffersFromThePublishedAnalysis(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	seed := seedGenerationBook(t, ctx, store, pool)
	publishSeed(t, ctx, store, seed)

	// Point the Reading unit at a different pinned file, so the generation cut
	// no longer reproduces the published sentences.
	other, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-sentences.conllu"))
	require.NoError(t, err)
	otherSum := sha256.Sum256(other)
	require.NoError(t, store.PutClassicalSource(ctx, domain.ClassicalSource{
		SHA256: hex.EncodeToString(otherSum[:]), Layer: "oga", FileName: "other.conllu",
		Size: int64(len(other)), Content: other,
	}))
	_, err = pool.Exec(ctx, `UPDATE reading_units SET source_file_name = 'other.conllu', source_file_size = $2, source_file_sha256 = $3
		WHERE definition_key = $1`, seed.definition.Key, len(other), hex.EncodeToString(otherSum[:]))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE classical_prepared_definitions SET source_file_sha256 = $3
		WHERE owner_id = $1 AND book_id = $2`, seed.ownerID, seed.bookID, hex.EncodeToString(otherSum[:]))
	require.NoError(t, err)

	worker := newClassicalGenerationWorker(store, ClassicalPreparationConfig{}, libraryfile.NewDir(t.TempDir()))
	err = worker.Work(ctx, &river.Job[ClassicalGenerationArgs]{Args: ClassicalGenerationArgs{
		OwnerID: seed.ownerID, BookID: seed.bookID, RunID: seed.unit.UnitID,
	}})
	require.ErrorIs(t, err, ErrClassicalGenerationTextMismatch)
	assert.Equal(t, domain.BookPreparationCodeClassicalGenerationMismatch, ClassicalGenerationFailureCode(err))

	var rows int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM library_files WHERE owner_id = $1 AND book_id = $2`,
		seed.ownerID, seed.bookID).Scan(&rows))
	assert.Zero(t, rows, "a mismatched cut writes no file")
}

// firstGenerationTokenOffset returns the absolute unit rune offset of the first
// printed token whose outermost citation component is book.
func firstGenerationTokenOffset(t *testing.T, unit ancientgreek.PreparedUnit, book string) uint64 {
	t.Helper()
	for sentenceIndex, sentence := range unit.Result.Sentences {
		for tokenIndex, token := range sentence.Tokens {
			citation, ok := classical.ParseCitation(unit.TokenCitations[sentenceIndex][tokenIndex])
			require.True(t, ok, "fixture citation %q is not a citation", unit.TokenCitations[sentenceIndex][tokenIndex])
			if citation[0].String() == book {
				return token.Location.StartOffset
			}
		}
	}
	t.Fatalf("the cut has no token in book %s", book)
	return 0
}

type generationFeed struct {
	Entries []struct {
		Title    string `xml:"title"`
		Author   string `xml:"author>name"`
		Language string `xml:"http://purl.org/dc/terms/ language"`
		Links    []struct {
			Rel  string `xml:"rel,attr"`
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

func readEPUBEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	for _, entry := range reader.File {
		if entry.Name != name {
			continue
		}
		content, err := entry.Open()
		require.NoError(t, err)
		body, err := io.ReadAll(content)
		require.NoError(t, err)
		require.NoError(t, content.Close())
		return body
	}
	t.Fatalf("EPUB has no %s entry", name)
	return nil
}

func feedFor(t *testing.T, response *httptest.ResponseRecorder) generationFeed {
	t.Helper()
	require.Equal(t, http.StatusOK, response.Code)
	var feed generationFeed
	require.NoError(t, xml.Unmarshal(response.Body.Bytes(), &feed))
	return feed
}
