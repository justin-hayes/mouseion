//go:build integration

package webapp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// analyzedEntityTargetBook analyses a Book whose two sentences carry the same
// target word. In the first, the target is inside a place entity; in the second
// it is not. The entity is persisted through the analysis pipeline, so its
// conversion, storage and read back are all exercised.
func analyzedEntityTargetBook(t *testing.T, s *studyHarness, suffix string) domain.Book {
	t.Helper()
	ctx := t.Context()
	word := testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	inside := testutil.GatePassingSentence("de", word)
	outside := testutil.GatePassingSentence("de", word)
	outside.Text = strings.Replace(outside.Text, "mit", "auf", 1)
	outside.Tokens[3].Surface, outside.Tokens[3].RawLemma, outside.Tokens[3].CanonicalLemma = "auf", "auf", "auf"

	// The second sentence starts after the first and its space.
	offset := uint64(len([]rune(inside.Text)) + 1)
	for index := range outside.Tokens {
		outside.Tokens[index].Location.StartOffset += offset
		outside.Tokens[index].Location.EndOffset += offset
	}
	text := inside.Text + " " + outside.Text
	unitID := domain.EPUBUnitID(0, suffix)
	at := func(start, end uint64) analyzer.SourceLocation {
		return analyzer.SourceLocation{SourceDocumentID: unitID, StartOffset: start, EndOffset: end}
	}

	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: s.owner.ID, Title: "Entity targets " + suffix, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	source, err := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: s.owner.ID, Language: "de", SourceIdentifier: suffix, Title: "Entity targets " + suffix,
		MediaType: "application/epub+zip", ContentHash: "sha256:" + suffix, Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: suffix, SourceHref: suffix, ResolvedHref: suffix,
		Text: text, EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
	}}})
	require.NoError(t, err)
	require.NoError(t, s.store.LinkSourceToBook(ctx, s.owner.ID, book.ID, source.ID))

	fake := &analyzertest.Fake{AnalyzeFunc: func(_ context.Context, req analyzer.AnalyzeRequest) (analyzer.Result, error) {
		return analyzer.Result{SchemaVersion: "1.2.0", Language: req.Language, Sentences: []analyzer.Sentence{
			{
				Text: inside.Text, Location: at(0, uint64(len([]rune(inside.Text)))),
				Tokens:   inside.Tokens,
				Entities: []analyzer.NamedEntity{{FirstWord: 4, LastWord: 5, Type: analyzer.NamedEntityPlace}},
			},
			{
				Text: outside.Text, Location: at(offset, offset+uint64(len([]rune(outside.Text)))),
				Tokens: outside.Tokens,
			},
		},
			Analysis:             analyzer.AnalysisProvenance{AnalyzerName: "fixture", AnalyzerVersion: "1", NamedEntityLabels: []string{"LOC"}},
			NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard-post-1996", Version: "10"}}, nil
	}}
	pool := s.store.Pool()
	client, err := analysis.NewClient(pool, fake, analyzertest.ReadyDepparseCapabilityProvider())
	require.NoError(t, err)
	require.NoError(t, client.Start(ctx))
	service := analysis.NewService(pool, client)
	handle, err := service.SubmitReadingBookAnalysis(ctx, s.owner.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := service.Wait(ctx, s.owner.ID, handle.ID)
	require.NoError(t, err)
	require.NoError(t, client.Stop(ctx))
	require.Equal(t, rivertype.JobStateCompleted, status.State, status.Error)
	require.NoError(t, s.store.SetActiveStudyLanguage(ctx, s.owner.ID, "de"))
	var runID, corpusID string
	require.NoError(t, s.store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text, corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID, &corpusID))
	s.seedWholeBookReadText(t, book.ID, runID, corpusID, unitID)
	return book
}

// TestStudyCardNeverBoldsATargetInsideANamedEntity analyses a Book with two
// sentences for "haus", the first inside a place entity and the second outside,
// then prepares Study material and reads the card over HTTP. The second
// sentence is chosen, so the card bolds a word that is not part of a name (ADR
// 0148 decision 5).
func TestStudyCardNeverBoldsATargetInsideANamedEntity(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	analyzedEntityTargetBook(t, s, "entity-target")
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "material to settle", s.settled)

	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, material, 1, "haus is the Book's only vocabulary word")
	require.Equal(t, domain.StudyMaterialReady, material[0].State)
	assert.Equal(t, "haus", material[0].CanonicalLemma)
	assert.Equal(t, "Anna ist nicht auf dem haus.", material[0].Sentence, "the sentence outside the entity is chosen")

	s.take()
	body := s.answerPage()
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	assert.Contains(t, body, "Anna ist nicht auf dem ")
	assert.Contains(t, body, `<mark class="study-card__target">haus</mark>`)
	assert.NotContains(t, body, "Anna ist nicht mit dem ", "the card never bolds part of the name")
}
