//go:build integration

package webapp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const entityText = "Rosa besucht den Palazzo Madama."

// newEntityVocabularySetup serves one owner with no analysed Books, so the word
// list waits only for the Book a test analyses.
func newEntityVocabularySetup(t *testing.T) *lookupsSetup {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "entity-vocabulary-secret-0123456789")
	ctx := t.Context()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	s := &lookupsSetup{store: store}
	s.alice = createAccount(t, ctx, store, "entity-vocabulary-alice", "entity-password")
	authService := auth.New(store, time.Hour)
	s.h = New(Services{
		Auth:            authService,
		WebAuth:         webauth.New(authService, false, time.Hour),
		Store:           storeDependencies(store),
		SessionLifetime: time.Hour,
	})
	s.aliceCookies, _ = loginCookies(t, s.h, "entity-vocabulary-alice", "entity-password")
	return s
}

// analyzeEntityBook runs a fake analyzer's "Rosa besucht den Palazzo Madama."
// through analysis persistence and returns the analysed Book. Rosa is tagged
// NOUN inside a person entity; Palazzo Madama is a place entity.
func analyzeEntityBook(t *testing.T, s *lookupsSetup, suffix string) zumBook {
	t.Helper()
	ctx := t.Context()
	unitID := domain.EPUBUnitID(0, suffix)
	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.alice.ID, Title: "Rosa " + suffix, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: s.alice.ID, Language: "de", SourceIdentifier: suffix, Title: "Rosa " + suffix,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + suffix, Content: []byte(entityText), FullText: entityText,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: suffix, SourceHref: suffix, ResolvedHref: suffix,
		Text: entityText, EndOffset: uint64(len([]rune(entityText))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, s.store.LinkSourceToBook(ctx, s.alice.ID, book.ID, source.ID))
	require.NoError(t, s.store.SetBookDisposition(ctx, s.alice.ID, book.ID, domain.BookDispositionToRead))

	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}
	word := func(surface, lemma, upos, dependency string, head uint32, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos, Dependency: dependency, Head: head, Location: at(start, end)}
	}
	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{{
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
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "10"}}, nil
	}}
	pool := s.store.Pool()
	client, err := analysis.NewClient(pool, fake, analyzertest.ReadyDepparseCapabilityProvider())
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	service := analysis.NewService(pool, client)
	handle, err := service.SubmitToReadBookAnalysis(ctx, s.alice.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, s.alice.ID, handle.ID)
	require.NoError(t, client.Stop(ctx))
	require.NoError(t, err)
	require.Equal(t, rivertype.JobStateCompleted, status.State, status.Error)

	fixture := zumBook{book: book, source: source, unitID: unitID}
	require.NoError(t, pool.QueryRow(ctx, `SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, book.ID).Scan(&fixture.runID, &fixture.corpusID))
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.alice.ID, "de"))
	return fixture
}

// TestPersonEntityWordsLeaveTheBooksVocabulary analyses a German Book whose
// person name Rosa is tagged NOUN and whose place name contains the common word
// Palazzo, then reads the Book's word list over HTTP: Rosa leaves the
// vocabulary and Palazzo stays (ADR 0148 decision 5).
func TestPersonEntityWordsLeaveTheBooksVocabulary(t *testing.T) {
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

	response := getAs(t, s.h, bookDetailURL(fixture.book.ID), s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	page := response.Body.String()
	assert.Empty(t, wordRow(page, "rosa"), "the person name is not a word of the Book")
	assert.NotEmpty(t, wordRow(page, "palazzo"), "the place name's word stays")
	assert.Contains(t, page, "term=besuchen", "the verb stays")
}
