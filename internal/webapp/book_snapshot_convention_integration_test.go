//go:build integration

package webapp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newSnapshotConventionHarness opens a migrated store and serves the web
// application for one learner.
func newSnapshotConventionHarness(t *testing.T, ctx context.Context, username string) (*persistence.PostgresStore, domain.User, http.Handler, []*http.Cookie) {
	t.Helper()
	store := openWebappIntegrationStore(t, ctx)
	owner := createAccount(t, ctx, store, username, "learner-password")
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
		Analysis: &recordingAnalysis{}, Capabilities: readyGerman(), SessionLifetime: time.Hour,
	})
	cookies, _ := loginCookies(t, h, owner.Username, "learner-password")
	return store, owner, h, cookies
}

// bookDetailTechnicalDetailsHTML returns Book detail's Technical details body.
func bookDetailTechnicalDetailsHTML(t *testing.T, body string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, "<summary>Technical details</summary>")
	require.True(t, ok, "Technical details disclosure is present")
	details, _, ok := strings.Cut(after, "</details>")
	require.True(t, ok, "Technical details disclosure closes")
	return details
}

// importedBookID resolves the Book the real EPUB import linked for a source.
func importedBookID(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, sourceID string) string {
	t.Helper()
	bookID, found, err := store.ResolveBookID(ctx, owner, sourceID)
	require.NoError(t, err)
	require.True(t, found, "the imported source links a Book")
	return bookID
}

// sourceCurrentSnapshotID is the exact snapshot ID a source currently points at.
func sourceCurrentSnapshotID(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, sourceID string) string {
	t.Helper()
	var snapshotID string
	require.NoError(t, store.Pool().QueryRow(ctx,
		`SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`, owner, sourceID).Scan(&snapshotID))
	return snapshotID
}

func TestBookDetailNamesTheBaseMarkupConventionOfAnImportedEPUB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "convention-base")
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", testutil.ZipDirectory(t, "../epub/testfixtures/epub3-main-text"))
	require.NoError(t, err)
	convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, imported.Source.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.SnapshotConvention{
		SnapshotID:    sourceCurrentSnapshotID(t, ctx, store, owner.ID, imported.Source.ID),
		SchemaVersion: domain.ExtractedUnitsSchemaVersionV2,
	}, convention)

	page := perform(t, h, http.MethodGet, bookDetailURL(importedBookID(t, ctx, store, owner.ID, imported.Source.ID)), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	details := bookDetailTechnicalDetailsHTML(t, page.Body.String())
	assert.Contains(t, details, "<dt>Markup convention</dt>")
	assert.Contains(t, details, "<dd><code>Base</code></dd>")
}

func TestBookDetailNamesTheMatchedReclamMarkupConvention(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "convention-reclam")
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", testutil.ZipDirectory(t, "testdata/reclam-fingerprint"))
	require.NoError(t, err)
	convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, imported.Source.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.SnapshotConvention{
		SnapshotID:        sourceCurrentSnapshotID(t, ctx, store, owner.ID, imported.Source.ID),
		SchemaVersion:     domain.ExtractedUnitsSchemaVersionV2,
		MatchedConvention: domain.MatchedConvention{Identity: "reclam", Version: 3},
	}, convention)

	page := perform(t, h, http.MethodGet, bookDetailURL(importedBookID(t, ctx, store, owner.ID, imported.Source.ID)), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	details := bookDetailTechnicalDetailsHTML(t, page.Body.String())
	assert.Contains(t, details, "<dt>Markup convention</dt>")
	assert.Contains(t, details, "<dd><code>Reclam, version 3</code></dd>")
}

func TestBookDetailOmitsMarkupConventionForAV1Book(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "convention-v1")
	book, source, _ := seedAnalyzedBookIn(t, ctx, store, "de", owner.ID, "convention-v1", "V1 Convention", []domain.LemmaOccurrence{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1},
	})
	convention, err := store.CurrentSnapshotConvention(ctx, owner.ID, source.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.SnapshotConvention{
		SnapshotID:    sourceCurrentSnapshotID(t, ctx, store, owner.ID, source.ID),
		SchemaVersion: domain.ExtractedUnitsSchemaVersionV1,
	}, convention)

	page := perform(t, h, http.MethodGet, bookDetailURL(book.ID), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	details := bookDetailTechnicalDetailsHTML(t, page.Body.String())
	assert.NotContains(t, details, "Markup convention")
}
