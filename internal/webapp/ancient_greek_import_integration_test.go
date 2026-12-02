//go:build integration

package webapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAncientGreekImportPreparesBook is the acceptance seam for the second
// Ancient Greek slice: importing the pinned oga_src dialect makes Reading show
// the Book as prepared with a word count and coverage, with no NLP service and
// no EPUB analysis.
func TestAncientGreekImportPreparesBook(t *testing.T) {
	t.Parallel()
	ctx, store, pool, h := ancientGreekHarness(t)
	learner := createAccount(t, ctx, store, "greek-import-learner", "learner-password")
	registration, err := registerGreekDefinition(t, ctx, store, learner.ID, greekTestDefinition())
	require.NoError(t, err)
	require.NoError(t, store.SetBookDisposition(ctx, learner.ID, registration.BookID, domain.BookDispositionToRead))

	definition, sourcePath := fixtureImport(t)
	report, err := importGreekSource(ctx, greekImportRequest{
		OwnerID:    learner.ID,
		BookID:     registration.BookID,
		SourcePath: sourcePath,
		Definition: definition,
	}, analysis.NewGreekImportWriter(store))
	require.NoError(t, err)
	assert.Equal(t, 2, report.Sentences)
	assert.Equal(t, 10, report.Tokens)
	assert.Equal(t, 1, report.EllipsisTokensSkipped)
	assert.Equal(t, 2, report.ProperNamesDerived)
	assert.Equal(t, 2, report.NumberedLemmaTypes)
	assert.Equal(t, 1, report.BareLemmasWithNumberedSibling)
	assert.False(t, report.Reimported)

	// The imported tokens persisted with their headwords and discriminators.
	var tokens, analyses int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpus_tokens WHERE owner_id=$1 AND language='grc'`, learner.ID).Scan(&tokens))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1 AND syntax_state='native_agdt'`, learner.ID).Scan(&analyses))
	assert.Equal(t, 10, tokens)
	assert.Equal(t, 1, analyses)

	// The one ellipsis node is stored as an unprinted node that depends on the
	// first printed token of its sentence.
	var nodes int
	var nodeHead *int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*), max(head_token_ordinal) FROM corpus_unprinted_syntax_nodes WHERE owner_id=$1`, learner.ID).Scan(&nodes, &nodeHead))
	assert.Equal(t, 1, nodes)
	require.NotNil(t, nodeHead)
	assert.Equal(t, int64(0), *nodeHead)

	// Reading word count is the analysis's analyzable-token count.
	var analyzable int64
	require.NoError(t, pool.QueryRow(ctx, `SELECT c.analyzable_token_count FROM corpora c JOIN book_current_analyses p ON p.owner_id=c.owner_id AND p.analysis_run_id=c.analysis_run_id WHERE p.owner_id=$1 AND p.book_id=$2`, learner.ID, registration.BookID).Scan(&analyzable))
	assert.Equal(t, int64(5), analyzable)

	// The effective vocabulary keeps the homographs distinct, and no proper
	// name is offered as vocabulary.
	rows, err := pool.Query(ctx, `SELECT canonical_lemma, lexical_discriminator, upos FROM vocabulary_browse_counts WHERE owner_id=$1`, learner.ID)
	require.NoError(t, err)
	defer rows.Close()
	identities := map[string]string{}
	for rows.Next() {
		var lemma, discriminator, upos string
		require.NoError(t, rows.Scan(&lemma, &discriminator, &upos))
		identities[discriminator] = upos
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, "VERB", identities[""])
	assert.Equal(t, "VERB", identities["morpheus:1"])
	assert.Equal(t, "VERB", identities["morpheus:2"])
	assert.NotContains(t, identities, "PROPN")

	// Reading shows the Book as prepared with a coverage figure.
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	library := perform(t, h, "GET", "/reading", nil, cookies)
	require.Equal(t, http.StatusOK, library.Code, "library body=%s", library.Body.String())
	assert.NotContains(t, library.Body.String(), notPreparedYetNote)
	assert.Contains(t, library.Body.String(), "0.0% of running words Mature")

	// To Read changes the disposition and never submits EPUB analysis.
	detail, err := store.GetBookDetail(ctx, learner.ID, registration.BookID)
	require.NoError(t, err)
	moved := perform(t, h, "POST", "/library/books/"+registration.BookID+"/to-read", url.Values{
		"csrf_token":        {csrf},
		"expected_revision": {strconv.FormatInt(detail.DispositionRevision, 10)},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, moved.Code)
	after, err := store.GetBookDetail(ctx, learner.ID, registration.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.BookDispositionToRead, after.Disposition)
	var jobs int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_jobs WHERE owner_id=$1`, learner.ID).Scan(&jobs))
	assert.Zero(t, jobs, "To Read on a prepared imported Book submits no analysis job")

	// Re-import with the same pin and version changes nothing.
	again, err := importGreekSource(ctx, greekImportRequest{
		OwnerID:    learner.ID,
		BookID:     registration.BookID,
		SourcePath: sourcePath,
		Definition: definition,
	}, analysis.NewGreekImportWriter(store))
	require.NoError(t, err)
	assert.True(t, again.Reimported)
	var runs, corpora int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, learner.ID).Scan(&runs))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpora WHERE owner_id=$1`, learner.ID).Scan(&corpora))
	assert.Equal(t, 1, runs)
	assert.Equal(t, 1, corpora)

	// A new interpretation version gives a new run for the same pin.
	versioned := definition
	versioned.InterpretationVersion = "oga-agdt-upos/6"
	fresh, err := importGreekSource(ctx, greekImportRequest{
		OwnerID:    learner.ID,
		BookID:     registration.BookID,
		SourcePath: sourcePath,
		Definition: versioned,
	}, analysis.NewGreekImportWriter(store))
	require.NoError(t, err)
	assert.False(t, fresh.Reimported)
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, learner.ID).Scan(&runs))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM corpora WHERE owner_id=$1`, learner.ID).Scan(&corpora))
	assert.Equal(t, 2, runs)
	assert.Equal(t, 2, corpora)
	var current string
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, learner.ID, registration.BookID).Scan(&current))
	assert.Equal(t, fresh.RunID, current, "the newest run is the current analysis")
}

// TestAncientGreekImportRefusesAnUnregisteredBook proves an import into a Book
// that is not the definition's Reading unit writes no analysis.
func TestAncientGreekImportRefusesAnUnregisteredBook(t *testing.T) {
	t.Parallel()
	ctx, store, pool, _ := ancientGreekHarness(t)
	learner := createAccount(t, ctx, store, "greek-import-unregistered", "learner-password")
	definition, sourcePath := fixtureImport(t)

	_, err := importGreekSource(ctx, greekImportRequest{
		OwnerID:    learner.ID,
		BookID:     uuid.NewString(),
		SourcePath: sourcePath,
		Definition: definition,
	}, analysis.NewGreekImportWriter(store))
	require.Error(t, err)
	var runs int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1`, learner.ID).Scan(&runs))
	assert.Zero(t, runs)
}

// greekImportRequest names the learner's Book, the reviewed definition to
// import and the local path of the source file.
type greekImportRequest struct {
	OwnerID    string
	BookID     string
	SourcePath string
	Definition domain.ReadingUnitDefinition
}

// importGreekSource prepares the request's Reading unit the way the live
// classical preparation does: parse the source, cut the unit and hand the
// candidate to the writer.
func importGreekSource(ctx context.Context, req greekImportRequest, writer ancientgreek.ImportWriter) (ancientgreek.ImportReport, error) {
	data, err := os.ReadFile(req.SourcePath)
	if err != nil {
		return ancientgreek.ImportReport{}, err
	}
	work, err := ancientgreek.ParseOgaSource(data)
	if err != nil {
		return ancientgreek.ImportReport{}, err
	}
	unit, err := work.CutUnit(req.Definition)
	if err != nil {
		return ancientgreek.ImportReport{}, err
	}
	written, err := writer.WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID:         req.OwnerID,
		BookID:          req.BookID,
		Definition:      req.Definition,
		SourceBytes:     unit.SourceBytes,
		FullText:        unit.FullText,
		UnitID:          unit.UnitID,
		UnitTitle:       req.Definition.WorkTitle,
		Result:          unit.Result,
		SyntaxState:     unit.SyntaxState,
		NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName:    unit.AnalyzerName,
		AnalyzerVersion: unit.AnalyzerVersion,
		ConfigIdentity:  unit.ConfigIdentity,
	})
	if err != nil {
		return ancientgreek.ImportReport{}, err
	}
	report := unit.Report
	report.BookID = req.BookID
	report.RunID = written.RunID
	report.Reimported = written.Reimported
	return report, nil
}

// fixtureImport pins the synthetic oga_src fixture as the import definition and
// writes it to a temporary path.
func fixtureImport(t *testing.T) (domain.ReadingUnitDefinition, string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	definition := greekTestDefinition()
	definition.SourceFileSize = int64(len(data))
	sum := sha256.Sum256(data)
	definition.SourceFileSHA256 = hex.EncodeToString(sum[:])
	path := filepath.Join(t.TempDir(), "source.conllu")
	require.NoError(t, os.WriteFile(path, data, 0o600)) //nolint:gosec // path is inside t.TempDir().
	return definition, path
}
