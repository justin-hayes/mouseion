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
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAncientGreekReadingKeepsDeviceStatePerLanguage pins that a Classical Book
// stays outside the projection's Started buckets: Read next, End and Finish still
// exist but never make it the Current reading, and Greek never shares state with
// a modern-language reading.
func TestAncientGreekReadingKeepsDeviceStatePerLanguage(t *testing.T) {
	t.Parallel()
	ctx, store, _, h := ancientGreekHarness(t)
	learner := createAccount(t, ctx, store, "greek-reading-learner", "learner-password")
	first, err := registerGreekDefinition(t, ctx, store, learner.ID, greekTestDefinition())
	require.NoError(t, err)
	secondDefinition := greekTestDefinition()
	secondDefinition.Key = "xenophon-anabasis-1-second"
	secondDefinition.SourceFileName = "second.conllu"
	second, err := registerGreekDefinition(t, ctx, store, learner.ID, secondDefinition)
	require.NoError(t, err)
	require.True(t, second.Created)
	require.NotEqual(t, first.BookID, second.BookID)

	importGreekFixtureWithDefinition(t, ctx, store, learner.ID, first.BookID, "oga-src-reading.conllu", greekTestDefinition())
	importGreekFixtureWithDefinition(t, ctx, store, learner.ID, second.BookID, "oga-src-reading-b.conllu", secondDefinition)
	require.NoError(t, store.SetBookDisposition(ctx, learner.ID, first.BookID, domain.BookDispositionToRead))
	require.NoError(t, store.SetBookDisposition(ctx, learner.ID, second.BookID, domain.BookDispositionToRead))
	require.NoError(t, store.SetActiveStudyLanguage(ctx, learner.ID, "grc"))

	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	form := url.Values{"csrf_token": {csrf}}
	started := perform(t, h, http.MethodPost, "/reading/books/"+first.BookID+"/start", form, cookies)
	require.Equal(t, http.StatusSeeOther, started.Code, "start body=%s", started.Body.String())
	firstDetail, err := store.GetBookDetail(ctx, learner.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, domain.MyBookBucketToRead, firstDetail.WorkflowBucket(), "a Classical Book has no Reading event")
	reading, err := store.GetCurrentReading(ctx, learner.ID, "grc")
	require.NoError(t, err)
	assert.Empty(t, reading.BookID, "Read next no longer moves the hero")

	modern, err := store.GetCurrentReading(ctx, learner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, modern.BookID)

	switched := perform(t, h, http.MethodPost, "/reading/books/"+second.BookID+"/switch", form, cookies)
	require.Equal(t, http.StatusSeeOther, switched.Code, "switch body=%s", switched.Body.String())
	ended := perform(t, h, http.MethodPost, "/reading/end", form, cookies)
	require.Equal(t, http.StatusSeeOther, ended.Code, "end body=%s", ended.Body.String())

	finished := perform(t, h, http.MethodPost, "/reading/books/"+first.BookID+"/start", form, cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code, "restart body=%s", finished.Body.String())
	finished = perform(t, h, http.MethodPost, "/reading/finish", form, cookies)
	require.Equal(t, http.StatusOK, finished.Code, "finish body=%s", finished.Body.String())
	detail, err := store.GetBookDetail(ctx, learner.ID, first.BookID)
	require.NoError(t, err)
	assert.Equal(t, 1, detail.CompletionCount)
	assert.Equal(t, domain.MyBookBucketRead, detail.WorkflowBucket(), "a completion is a Reading event")
	afterFinish, err := store.GetCurrentReading(ctx, learner.ID, "grc")
	require.NoError(t, err)
	assert.Empty(t, afterFinish.BookID)
}

// importGreekFixtureWithDefinition imports one synthetic oga_src fixture under
// the definition, pinned to the fixture's size and SHA-256.
func importGreekFixtureWithDefinition(t *testing.T, ctx context.Context, store *persistence.PostgresStore, ownerID, bookID, name string, definition domain.ReadingUnitDefinition) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", name)) //nolint:gosec // the fixture name is a test constant.
	require.NoError(t, err)
	definition.SourceFileSize = int64(len(data))
	sum := sha256.Sum256(data)
	definition.SourceFileSHA256 = hex.EncodeToString(sum[:])
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, data, 0o600)) //nolint:gosec // path is inside t.TempDir().
	_, err = importGreekSource(ctx, greekImportRequest{
		OwnerID: ownerID, BookID: bookID, SourcePath: path, Definition: definition,
	}, analysis.NewGreekImportWriter(store))
	require.NoError(t, err)
}
