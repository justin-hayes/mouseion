//go:build integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/readingintent"
	"github.com/justin-hayes/mouseion/internal/reqtiming"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/require"
)

// TestBuildWebHandlerAssemblesTheWebApplication builds the web application the
// way a start does, with no dictionary index, and checks it serves and that
// the startup catch-ups are queued and wired.
func TestBuildWebHandlerAssemblesTheWebApplication(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := migrateAndOpenStore(ctx, url, reqtiming.Off)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	// An insert-only client: the test checks what startup queues, not its work.
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	cfg := serverConfig{sessionLifetime: auth.DefaultSessionLifetime}
	authService := auth.New(store, cfg.sessionLifetime, time.Now)
	deps := &serverDependencies{
		authService:             authService,
		authHandler:             webauth.New(authService, cfg.secureCookies, cfg.sessionLifetime),
		riverClient:             client,
		studyService:            study.NewService(store, client, time.Now),
		catchUpWorker:           &readingintent.CatchUpWorker{},
		generationCatchUpWorker: &readingintent.GenerationCatchUpWorker{},
	}

	handler, preparation, err := buildWebHandler(ctx, cfg, store, nil, false, deps)

	require.NoError(t, err)
	require.NotNil(t, preparation)
	require.NotNil(t, deps.catchUpWorker.CatchUp, "the catch-up worker gets its preparation")
	require.NotNil(t, deps.generationCatchUpWorker.CatchUp, "the generation catch-up worker gets its catch-up")
	var catchUps int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind=$1`, readingintent.CatchUpArgs{}.Kind()).Scan(&catchUps))
	require.Equal(t, 1, catchUps)
	var generationCatchUps int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind=$1`, readingintent.GenerationCatchUpArgs{}.Kind()).Scan(&generationCatchUps))
	require.Equal(t, 1, generationCatchUps)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
	require.NotEqual(t, http.StatusInternalServerError, recorder.Code)
}
