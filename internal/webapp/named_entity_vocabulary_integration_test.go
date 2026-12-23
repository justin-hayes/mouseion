//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const entityText = "Rosa besucht den Palazzo Madama."

// newEntityVocabularySetup serves one owner with no analysed Books, so
// Vocabulary waits only for the Book a test analyses.
func newEntityVocabularySetup(t *testing.T) *lookupsSetup {
	t.Helper()
	ctx := t.Context()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	s := &lookupsSetup{store: store}
	s.alice = createAccount(t, ctx, store, "entity-vocabulary-alice", "entity-password")
	authService := auth.New(store, time.Hour, time.Now)
	s.h = New(Services{
		Clock:           time.Now,
		Auth:            authService,
		WebAuth:         webauth.New(authService, webauth.PublicAddress{}, time.Hour),
		Store:           storeDependencies(store),
		SessionLifetime: time.Hour,
	})
	s.aliceCookies, _ = loginCookies(t, s.h, "entity-vocabulary-alice", "entity-password")
	return s
}

// analyzeEntityBook runs a fake analyzer's "Rosa besucht den Palazzo Madama."
// through analysis persistence and returns the analysed Book. Rosa is tagged
// NOUN inside a person entity; Palazzo Madama is a place entity.
func analyzeEntityBook(t *testing.T, s *lookupsSetup, suffix string) analyzedBook {
	t.Helper()
	fixture := analyzeBook(t, s, suffix, "de", "Rosa "+suffix, entityText, func(unitID string, req analyzer.AnalyzeRequest) analyzer.Result {
		at := func(start, end uint64) analyzer.SourceLocation {
			return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
		}
		word := func(surface, lemma string, upos domain.UPOS, dependency string, head uint32, start, end uint64) analyzer.Token {
			return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
		}
		return analyzer.Result{
			SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{{
				Text: entityText, Location: at(0, uint64(len([]rune(entityText)))),
				Tokens: []analyzer.Token{
					word("Rosa", "rosa", "NOUN", "root", 0, 0, 4),
					word("besucht", "besuchen", "VERB", "dep", 1, 5, 12),
					word("den", "der", "DET", "dep", 2, 13, 16),
					word("Palazzo", "palazzo", "NOUN", "dep", 2, 17, 24),
					word("Madama", "madama", "NOUN", "dep", 4, 25, 31),
				},
				Entities: []analyzer.NamedEntity{
					{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson},
					{FirstWord: 3, LastWord: 4, Type: analyzer.NamedEntityPlace},
				},
			}},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1", NamedEntityLabels: []string{"LOC", "PER"}},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "10"},
		}
	})
	require.NoError(t, s.store.SetActiveStudyLanguage(t.Context(), s.alice.ID, "de"))
	return fixture
}

// TestPersonEntityWordsLeaveTheBooksVocabulary analyses a German Book whose
// person name Rosa is tagged NOUN and whose place name contains the common word
// Palazzo, then reads Vocabulary with the Book selected over HTTP: Rosa leaves
// the vocabulary and Palazzo stays (ADR 0148 decision 5).
func TestPersonEntityWordsLeaveTheBooksVocabulary(t *testing.T) {
	t.Parallel()
	s := newEntityVocabularySetup(t)
	ctx := t.Context()
	fixture := analyzeEntityBook(t, s, "entity-source")

	rows, err := s.store.Pool().Query(ctx, `SELECT canonical_lemma FROM vocabulary_browse_counts
		WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3 ORDER BY canonical_lemma`, s.alice.ID, fixture.book.ID, fixture.runID)
	require.NoError(t, err)
	defer rows.Close()
	var lemmas []string
	for rows.Next() {
		var lemma string
		require.NoError(t, rows.Scan(&lemma))
		lemmas = append(lemmas, lemma)
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, []string{"besuchen", "madama", "palazzo"}, lemmas, "the person name leaves the Book's vocabulary; the place name stays")

	list := vocabularyURL("de", vocabularyAddress{Books: []string{fixture.book.ID}})
	t.Run("Vocabulary leaves the person name out", func(t *testing.T) {
		response := getAs(t, s.h, list, s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		page := response.Body.String()
		assert.Empty(t, wordRow(page, "rosa"), "the person name is not a word of the Book")
		assert.NotEmpty(t, wordRow(page, "palazzo"), "the place name's word stays")
		assert.Contains(t, page, "term=besuchen", "the verb stays")
	})

	t.Run("a Lemma correction restores the word", func(t *testing.T) {
		occurrences, listErr := s.store.ListLemmaReviewOccurrences(ctx, s.alice.ID, fixture.book.ID, "Rosa")
		require.NoError(t, listErr)
		require.Len(t, occurrences, 1, "the person-entity word remains correctable")

		require.NoError(t, s.store.PutLemmaDecisions(ctx, []domain.LemmaReviewDecision{{
			Occurrence:           occurrences[0],
			CanonicalLemma:       "rose",
			NormalizationProfile: "german-standard-post-1996",
			NormalizationVersion: "10",
		}}))

		response := getAs(t, s.h, list, s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		page := response.Body.String()
		assert.NotEmpty(t, wordRow(page, "rose"), "the correction makes the word vocabulary evidence")
		assert.Empty(t, wordRow(page, "rosa"), "the analyzer's person-name identity is gone")
	})
}
