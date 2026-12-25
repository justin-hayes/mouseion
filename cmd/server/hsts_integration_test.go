//go:build integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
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

// TestHSTSFollowsThePublicURLScheme drives the handler the server assembles
// and checks that every response carries HSTS exactly when MOUSEION_PUBLIC_URL
// is https, including protocol and error responses (ADR 0201 §5).
func TestHSTSFollowsThePublicURLScheme(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url, pool := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := migrateAndOpenStore(ctx, url, reqtiming.Off)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	// An insert-only client: the test does not exercise queued work.
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	cfg := serverConfig{
		sessionLifetime: auth.DefaultSessionLifetime,
	}
	libraryFiles := libraryfile.NewStore(objectstoretest.NewFake(time.Now))
	authService := auth.New(store, cfg.sessionLifetime, time.Now)
	deps := &serverDependencies{
		authService:             authService,
		authHandler:             webauth.New(authService, cfg.publicAddress, cfg.sessionLifetime),
		riverClient:             client,
		studyService:            study.NewService(store, client, time.Now),
		catchUpWorker:           &readingintent.CatchUpWorker{},
		generationCatchUpWorker: &readingintent.GenerationCatchUpWorker{},
	}
	webHandler, preparation, err := buildWebHandler(ctx, cfg, store, nil, false, deps)
	require.NoError(t, err)

	httpsAddress, err := webauth.ParsePublicAddress("https://mouseion.example.ts.net")
	require.NoError(t, err)
	httpAddress, err := webauth.ParsePublicAddress("http://mouseion.example.ts.net")
	require.NoError(t, err)

	ready := newReadiness(func(context.Context) error { return nil })
	ready.markReady()
	routes := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "health check", method: http.MethodGet, path: "/healthz", wantStatus: http.StatusOK},
		{name: "readiness check", method: http.MethodGet, path: "/readyz", wantStatus: http.StatusOK},
		{name: "web page", method: http.MethodGet, path: "/login", wantStatus: http.StatusOK},
		{name: "unknown web path", method: http.MethodGet, path: "/does-not-exist", wantStatus: http.StatusNotFound},
		{name: "static file", method: http.MethodGet, path: "/static/app.css", wantStatus: http.StatusOK},
		{name: "missing static file", method: http.MethodGet, path: "/static/missing", wantStatus: http.StatusNotFound},
		{name: "kosync unauthenticated", method: http.MethodGet, path: "/kosync/users/auth", wantStatus: http.StatusUnauthorized},
		{name: "unknown kosync path", method: http.MethodGet, path: "/kosync/nope", wantStatus: http.StatusNotFound},
		{name: "koreader unauthenticated", method: http.MethodGet, path: "/koreader/v1/plugin", wantStatus: http.StatusUnauthorized},
		{name: "unknown koreader path", method: http.MethodGet, path: "/koreader/v1/nope", wantStatus: http.StatusNotFound},
		{name: "calibre version unauthenticated", method: http.MethodGet, path: "/calibre/v1/version", wantStatus: http.StatusUnauthorized},
		{name: "calibre books unauthenticated", method: http.MethodPost, path: "/calibre/v1/books", wantStatus: http.StatusUnauthorized},
		{name: "reading feed unauthenticated", method: http.MethodGet, path: "/opds", wantStatus: http.StatusUnauthorized},
	}
	for _, mode := range []struct {
		name          string
		publicAddress webauth.PublicAddress
		wantHSTS      string
	}{
		{name: "https public URL sends HSTS", publicAddress: httpsAddress, wantHSTS: "max-age=31536000"},
		{name: "http public URL sends no HSTS", publicAddress: httpAddress},
		{name: "unset public URL sends no HSTS"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			modeCfg := cfg
			modeCfg.publicAddress = mode.publicAddress
			handler := newServerHandler(modeCfg, store, webHandler, preparation, deps.capabilities, libraryFiles, ready)
			for _, route := range routes {
				t.Run(route.name, func(t *testing.T) {
					recorder := httptest.NewRecorder()
					request := httptest.NewRequestWithContext(ctx, route.method, route.path, nil)
					handler.ServeHTTP(recorder, request)

					require.Equal(t, route.wantStatus, recorder.Code)
					got := recorder.Header().Values("Strict-Transport-Security")
					if mode.wantHSTS == "" {
						require.Empty(t, got)
						return
					}
					require.Equal(t, []string{mode.wantHSTS}, got)
				})
			}
		})
	}
}
