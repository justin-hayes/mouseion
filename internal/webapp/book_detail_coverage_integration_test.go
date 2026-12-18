//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Book detail page reads its coverage from the Browse count projection, as
// Reading does: an analysed Book with ready counts shows its Mature
// figure, and one without ready counts says coverage is updating.
func TestBookDetailShowsCoverageFromBrowseProjection(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store := openWebappIntegrationStore(t, ctx)
	owner := createAccount(t, ctx, store, "detail-coverage", "learner-password")
	// haus x3, baum x2, tisch x1: six analyzable tokens.
	book, source, corpus := seedMigrationAnalyzedBook(t, ctx, store, owner.ID, "detail-coverage", "Detail coverage", []domain.LemmaOccurrence{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 3},
		{Language: "de", CanonicalLemma: "baum", UPOS: "NOUN", OccurrenceCount: 2},
		{Language: "de", CanonicalLemma: "tisch", UPOS: "NOUN", OccurrenceCount: 1},
	})
	seedBrowseEvidenceTokens(t, ctx, store, source, corpus, []string{"haus", "haus", "haus", "baum", "baum", "tisch"})
	seedStudyWord(t, ctx, store, owner.ID, "haus", true)
	seedProjectionCurrent(t, ctx, store, owner.ID, book.ID)

	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{
		Clock: time.Now,
		Auth:  authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store),
		Analysis: analysis.NewService(store.Pool(), nil), AnalysisInsights: analysisinsights.NewService(store), SessionLifetime: time.Hour,
	})
	cookies, _ := loginCookies(t, h, owner.Username, "learner-password")

	notReady := perform(t, h, http.MethodGet, "/books/"+book.ID, nil, cookies)
	require.Equal(t, http.StatusOK, notReady.Code)
	assert.Contains(t, notReady.Body.String(), "Coverage updating.")
	assert.NotContains(t, notReady.Body.String(), "data-comprehension-mature")

	buildBrowseProjection(t, ctx, store, book.ID)

	ready := perform(t, h, http.MethodGet, "/books/"+book.ID, nil, cookies)
	require.Equal(t, http.StatusOK, ready.Code)
	assert.Contains(t, ready.Body.String(), `data-comprehension-mature>50.0%</dd>`)
	assert.NotContains(t, ready.Body.String(), "Coverage updating.")
}
