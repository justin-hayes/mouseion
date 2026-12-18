//go:build integration

package webapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBookDetailShowsTheDeviceFileReplacementNotice proves Book detail says the
// Device will offer to replace a classical Book's file after a superseding
// write, and says nothing before one.
func TestBookDetailShowsTheDeviceFileReplacementNotice(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	owner := createAccount(t, ctx, store, "device-file-notice-owner", "owner-password")
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: "xen-anab-notice", Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: "xen-anab.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	registration, err := store.RegisterReadingUnitBook(ctx, owner.ID, definition)
	require.NoError(t, err)
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	imported, err := analysis.NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(ctx, ancientgreek.ImportWriteRequest{
		OwnerID: owner.ID, BookID: registration.BookID, Definition: definition,
		SourceBytes: data, FullText: unit.FullText, UnitID: unit.UnitID, UnitTitle: definition.WorkTitle,
		Result: unit.Result, SyntaxState: unit.SyntaxState, NativeTagScheme: unit.NativeTagScheme,
		AnalyzerName: unit.AnalyzerName, AnalyzerVersion: unit.AnalyzerVersion, ConfigIdentity: unit.ConfigIdentity,
	})
	require.NoError(t, err)
	target, err := store.LoadClassicalPreparationTarget(ctx, owner.ID, registration.BookID)
	require.NoError(t, err)
	require.NoError(t, store.PutClassicalPreparedDefinition(ctx, domain.ClassicalPreparedDefinition{
		OwnerID: target.OwnerID, BookID: target.BookID, ReadingUnitKey: target.ReadingUnitKey,
		DefinitionRevision: target.DefinitionRevision, SourceFileSHA256: target.SourceFileSHA256,
		InterpretationVersion: target.InterpretationVersion, AnalysisRunID: imported.RunID,
	}))
	current, err := store.LoadClassicalGenerationTarget(ctx, owner.ID, registration.BookID)
	require.NoError(t, err)

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour),
		Store: storeDependencies(store), Analysis: &recordingAnalysis{},
		Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, _ := loginCookies(t, h, owner.Username, "owner-password")
	detail := func() string {
		response := perform(t, h, http.MethodGet, bookDetailURL(registration.BookID), nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}

	assert.NotContains(t, detail(), "Your Device will offer to replace this Book's file",
		"a Book without a generated file says nothing")

	first := domain.GeneratedLibraryFile{
		OwnerID: owner.ID, BookID: registration.BookID,
		SHA256: strings.Repeat("a", 64), DocumentDigest: strings.Repeat("b", 32), Size: 10,
		ContentRevisionID: current.ContentRevisionID, GeneratorVersion: "classical-epub/1",
	}
	written, err := store.StoreGeneratedLibraryFile(ctx, first)
	require.NoError(t, err)
	assert.False(t, written.Unchanged)
	assert.Empty(t, written.SupersededSHA, "the first file replaces nothing")
	assert.NotContains(t, detail(), "Your Device will offer to replace this Book's file",
		"a first generated file says nothing")

	second := first
	second.SHA256 = strings.Repeat("c", 64)
	second.DocumentDigest = strings.Repeat("d", 32)
	written, err = store.StoreGeneratedLibraryFile(ctx, second)
	require.NoError(t, err)
	assert.Equal(t, first.SHA256, written.SupersededSHA)
	assert.Contains(t, detail(), "Your Device will offer to replace this Book's file",
		"a superseding file tells the learner the Device offers the replacement")

	// Both writes land in the same content revision, and the replaced file's
	// digest stays in the revision's insert-only set.
	var revision string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT content_revision_id::text FROM library_files
		WHERE owner_id = $1 AND book_id = $2 AND state = 'current'`, owner.ID, registration.BookID).Scan(&revision))
	assert.Equal(t, current.ContentRevisionID, revision)
	var digests int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM source_content_revision_document_digests
		WHERE owner_id = $1 AND revision_id = $2 AND origin = 'library_file'`, owner.ID, revision).Scan(&digests))
	assert.Equal(t, 2, digests, "the same revision keeps both files' digests")

	// The identical bytes already current change nothing and keep the notice.
	written, err = store.StoreGeneratedLibraryFile(ctx, second)
	require.NoError(t, err)
	assert.True(t, written.Unchanged)
	assert.Contains(t, detail(), "Your Device will offer to replace this Book's file")
}
