//go:build integration

package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// corpusSelectorConcordanceStore fails or stales the Concordance lookup so the
// error and changed-evidence pages render over the real store.
type corpusSelectorConcordanceStore struct {
	allStoreCapabilities
	err   error
	stale bool
}

func (s corpusSelectorConcordanceStore) ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error) {
	if s.err != nil {
		return domain.ConcordanceResult{}, s.err
	}
	if s.stale {
		return domain.ConcordanceResult{Stale: true}, nil
	}
	return s.allStoreCapabilities.ListVocabularyConcordance(ctx, owner, language, lookup)
}

// TestCorpusPagesCarryTheirOwnLanguageSelector holds ADR 0213 §2 and spec
// #4456: Vocabulary, Concordance (including its error and changed-evidence
// states), Sentence study (including its unavailable state) and Discarded and
// Marked known show the selector once, inside main, beside the page title; the
// top bar omits it there and keeps it on the Study pages.
func TestCorpusPagesCarryTheirOwnLanguageSelector(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	alice := createAccount(t, ctx, store, "corpus-selector-alice", "alice-password")
	book, source, _ := seedMigrationAnalyzedBook(t, ctx, store, alice.ID, "corpus-selector", "Deutsch", []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "gehen", UPOS: "VERB", OccurrenceCount: 1}})
	const text = "Valentin fällt Faust tritt ein"
	snapshotID := switchPoetrySourceToV2(t, ctx, store, source, text, 14, 15)
	require.NotEmpty(t, snapshotID)
	seedLookupSentences(t, ctx, store, book, "de", [][]lookupToken{
		{{"Valentin", "Valentin", "PROPN"}, {"fällt", "fallen", "VERB"}},
		{{"Faust", "Faust", "PROPN"}, {"tritt", "treten", "VERB"}, {"ein", "ein", "ADV"}},
	})
	seedWebappToReadBook(t, ctx, store, alice.ID, "Un libro", "Autrice", "it")
	require.NoError(t, store.SetActiveStudyLanguage(ctx, alice.ID, "de"))

	authService := auth.New(store, time.Hour, time.Now)
	newHandler := func(deps StoreDependencies, configure ...func(*Services)) *Handler {
		services := Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour}
		for _, apply := range configure {
			apply(&services)
		}
		return New(services)
	}
	h := newHandler(storeDependencies(store))
	cookies, _ := loginCookies(t, h, "corpus-selector-alice", "alice-password")

	var runID, corpusID, unitID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, u.unit_id
FROM current_analysis_identity cai
JOIN source_material_units u ON u.owner_id=cai.owner_id AND u.source_material_id=cai.source_material_id AND u.snapshot_id=cai.snapshot_id
WHERE cai.book_id=$1`, book.ID).Scan(&runID, &corpusID, &unitID))
	sentenceURL := func(sentence, target int, surface string) string {
		return fmt.Sprintf("/de/corpus/concordance/sentence?book=%s&run=%s&corpus=%s&unit=%s&sentence=%d&target=%d&target_surface=%s",
			book.ID, runID, corpusID, unitID, sentence, target, url.QueryEscape(surface))
	}

	requireSelector := func(t *testing.T, body, where, kind string, inMain bool) {
		t.Helper()
		assert.Equal(t, 1, strings.Count(body, `id="active-study-language"`), "%s: one selector", where)
		assert.Equal(t, 1, strings.Count(body, `action="/study-language"`), "%s: one selector form", where)
		assert.Contains(t, body, `<input type="hidden" name="to" value="`+kind+`">`, where)
		assert.Contains(t, body, `<span class="site-header__language-label">Study language</span>`, where)
		assert.Contains(t, body, `<select id="active-study-language" name="lang" required onchange="this.form.submit()">`, where)
		assert.Contains(t, body, `<noscript><button class="btn btn-primary" type="submit">Switch language</button></noscript>`, where)
		assert.Contains(t, body, `<option value="de"`, where)
		assert.Contains(t, body, `<option value="it"`, where)
		assert.Contains(t, body, `Italian`, where)

		headerStart := strings.Index(body, `<header class="page-container site-header`)
		require.NotEqual(t, -1, headerStart, "%s: site header", where)
		headerEnd := headerStart + strings.Index(body[headerStart:], `</header>`)
		require.Greater(t, headerEnd, headerStart, "%s: site header end", where)
		mainStart := strings.Index(body, `<main id="main-content"`)
		require.NotEqual(t, -1, mainStart, "%s: main", where)
		mainEnd := mainStart + strings.Index(body[mainStart:], `</main>`)
		require.Greater(t, mainEnd, mainStart, "%s: main end", where)
		selector := strings.Index(body, `id="active-study-language"`)
		require.NotEqual(t, -1, selector, "%s: selector", where)
		inHeader := selector > headerStart && selector < headerEnd
		inMainBounds := selector > mainStart && selector < mainEnd
		if inMain {
			assert.True(t, inMainBounds, "%s: selector is inside main", where)
			assert.False(t, inHeader, "%s: selector is not inside the site header", where)
		} else {
			assert.True(t, inHeader, "%s: selector is in the site header", where)
			assert.False(t, inMainBounds, "%s: selector is not inside main", where)
		}
	}

	t.Run("Vocabulary carries the selector in its page header", func(t *testing.T) {
		response := getAs(t, h, "/de/corpus/vocabulary", cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		requireSelector(t, body, "Vocabulary", "vocabulary", true)
		title := strings.Index(body, `<h1>Corpus</h1>`)
		selector := strings.Index(body, `id="active-study-language"`)
		require.NotEqual(t, -1, title, "the page title is rendered")
		require.Greater(t, selector, title, "the selector shares the title row after the page title")
		require.Less(t, selector, strings.Index(body, `aria-label="Corpus views"`), "the selector precedes the view switch")
	})

	t.Run("Concordance carries the selector in its page header", func(t *testing.T) {
		response := getAs(t, h, "/de/corpus/concordance?term=Faust", cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		requireSelector(t, body, "Concordance", "concordance", true)
		assert.Less(t, strings.Index(body, `id="active-study-language"`), strings.Index(body, `aria-label="Corpus views"`), "the selector precedes the view switch")
	})

	t.Run("Concordance error state keeps the selector", func(t *testing.T) {
		failing := newHandler(storeDependencies(corpusSelectorConcordanceStore{allStoreCapabilities: store, err: errors.New("database unavailable")}))
		response := getAs(t, failing, "/de/corpus/concordance?term=Faust", cookies)
		require.Equal(t, http.StatusInternalServerError, response.Code)
		body := response.Body.String()
		require.Contains(t, body, "Concordance lookup was not applied")
		requireSelector(t, body, "Concordance error", "concordance", true)
	})

	t.Run("Concordance changed-evidence state keeps the selector", func(t *testing.T) {
		stale := newHandler(storeDependencies(corpusSelectorConcordanceStore{allStoreCapabilities: store, stale: true}))
		response := getAs(t, stale, "/de/corpus/concordance?term=Faust", cookies)
		require.Equal(t, http.StatusConflict, response.Code)
		body := response.Body.String()
		require.Contains(t, body, "Current evidence changed")
		requireSelector(t, body, "Concordance changed", "concordance", true)
	})

	t.Run("Sentence study carries the selector in its page header", func(t *testing.T) {
		response := getAs(t, h, sentenceURL(1, 0, "Faust"), cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		requireSelector(t, body, "Sentence study", "sentence-study", true)
		assert.Contains(t, body, `<header class="page-header">`)
		assert.Greater(t, strings.Index(body, `id="active-study-language"`), strings.Index(body, `<h1>Study this sentence</h1>`), "the selector follows the page title")
	})

	t.Run("Sentence study unavailable state keeps the selector", func(t *testing.T) {
		response := getAs(t, h, sentenceURL(0, 0, "Valentin"), cookies)
		require.Equal(t, http.StatusForbidden, response.Code)
		body := response.Body.String()
		require.Contains(t, body, "Not available as study context")
		requireSelector(t, body, "Sentence study unavailable", "sentence-study", true)
	})

	t.Run("Discarded and Marked known carries the selector in its page header", func(t *testing.T) {
		response := getAs(t, h, "/de/corpus/held", cookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		body := response.Body.String()
		requireSelector(t, body, "Discarded and Marked known", "corpus-held", true)
		assert.Contains(t, body, `<header class="page-header">`)
		assert.Greater(t, strings.Index(body, `id="active-study-language"`), strings.Index(body, `<h1>Discarded and Marked known</h1>`), "the selector follows the page title")
	})

	t.Run("Study pages keep the selector once in the top bar", func(t *testing.T) {
		t.Run("/de/study", func(t *testing.T) {
			unavailable := newHandler(storeDependencies(store), func(services *Services) {
				services.StudyAvailable = func(string) bool { return false }
			})
			response := getAs(t, unavailable, "/de/study", cookies)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			requireSelector(t, response.Body.String(), "/de/study", "study", false)
		})
		for path, kind := range map[string]string{
			"/de/study/evidence": "study-evidence",
			"/de/study/reports":  "study-reports",
		} {
			t.Run(path, func(t *testing.T) {
				response := getAs(t, h, path, cookies)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				requireSelector(t, response.Body.String(), path, kind, false)
			})
		}
	})
}
