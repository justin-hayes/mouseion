//go:build integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/cataloguesync"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type idleAnalyzer struct{}

func (idleAnalyzer) Analyze(context.Context, analyzer.AnalyzeRequest) (analyzer.Result, error) {
	return analyzer.Result{}, nil
}

type idleCapabilities struct{}

func (idleCapabilities) GetCapabilities(context.Context) (analyzer.Capabilities, error) {
	return analyzer.Capabilities{}, nil
}

// TestStartupWithExistingConnectionsRunsNoCatalogueSync starts the job client
// the way the server does while an OPDS connection still exists, and proves it
// starts and never inserts a sync or entry
// cover job for the connection (ADR 0147).
func TestStartupWithExistingConnectionsRunsNoCatalogueSync(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "catalogue-sync-stopped-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner, err := store.CreateUser(ctx, "sync-stopped-owner", false)
	require.NoError(t, err)
	connection, err := store.CreateOpdsConnection(ctx, owner.ID, domain.OpdsConnection{Name: "Existing catalog", URL: "https://catalog.example/opds"})
	require.NoError(t, err)

	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner.ID, Title: "Never pushed", Author: "Original author", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)

	workers := river.NewWorkers()
	registerEPUBAcquisitionWorker(workers, store, cataloguesync.StoreDependencies{Connections: store, Catalogue: store}, nil)
	client, err := analysis.NewClient(pool, idleAnalyzer{}, idleCapabilities{}, workers)
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	t.Cleanup(func() { require.NoError(t, client.Stop(context.Background())) })

	time.Sleep(time.Second)
	var jobs int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind IN ('catalogue_sync', 'catalog_entry_cover')`).Scan(&jobs))
	assert.Zero(t, jobs, "startup enqueued catalog sync work for connection %s", connection.ID)
	assertBookUnchangedAfterStartup(t, ctx, store, owner.ID, book.ID)
}

func assertBookUnchangedAfterStartup(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, bookID string) {
	t.Helper()
	got, err := store.GetBook(ctx, owner, bookID)
	require.NoError(t, err)
	assert.Equal(t, "Never pushed", got.Title)
	assert.Equal(t, "Original author", got.Author)
}
