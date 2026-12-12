package analyzer_test

import (
	bytesbuffer "bytes"
	"log"
	"strings"
	"testing"
	"time"

	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestProtoRoundTrip(t *testing.T) {
	want := analyzer.Result{
		SchemaVersion: "1.1.0",
		Language:      "de",
		Sentences: []analyzer.Sentence{{
			Text: "Er grüßte.",
			Tokens: []analyzer.Token{
				{
					Surface:        "Er",
					RawLemma:       "er",
					CanonicalLemma: "er",
					UPOS:           "PRON",
					Dependency:     "nsubj",
					Head:           1,
					Morphology:     map[string]string{"Case": "Nom"},
					Location:       analyzer.SourceLocation{SourceDocumentID: "doc-1", Chapter: "1", Section: "opening", StartOffset: 0, EndOffset: 2},
					NativeTag:      "PIS",
				},
				{
					Surface:        "grüßte",
					RawLemma:       "grüßen",
					CanonicalLemma: "grüßen",
					UPOS:           "VERB",
					Dependency:     "root",
					Head:           1,
					Morphology:     map[string]string{"Tense": "Past"},
					Location:       analyzer.SourceLocation{SourceDocumentID: "doc-1", Chapter: "1", Section: "opening", StartOffset: 3, EndOffset: 9},
				},
			},
			Location: analyzer.SourceLocation{SourceDocumentID: "doc-1", Chapter: "1", Section: "opening", StartOffset: 0, EndOffset: 10},
			Entities: []analyzer.NamedEntity{
				{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson},
			},
		}},
		SourceDocuments: []analyzer.SourceDocumentMetadata{{ID: "doc-1", SourceIdentifier: "opds:book", Title: "Book"}},
		Analysis: analyzer.AnalysisProvenance{
			RunID:             "run-1",
			AnalyzedAt:        time.Date(2026, 8, 21, 12, 34, 56, 123, time.UTC),
			AnalyzerName:      "fake",
			AnalyzerVersion:   "1.2.3",
			NamedEntityLabels: []string{"LOC", "PER"},
		},
		NormalizationProfile: analyzer.NormalizationProfile{Name: "german-standard", Version: "1"},
		NativeTagScheme:      "stts",
	}

	message := analyzer.ToProto(want)
	require.Len(t, message.GetSentences(), 1)
	assert.Equal(t, "stts", message.GetNativeTagScheme())
	wireTokens := message.GetSentences()[0].GetTokens()
	require.Len(t, wireTokens, 2)
	assert.Equal(t, "nsubj", wireTokens[0].GetDependency())
	assert.Equal(t, uint32(1), wireTokens[0].GetHead())
	assert.Equal(t, "PIS", wireTokens[0].GetNativeTag())
	assert.Empty(t, wireTokens[1].GetNativeTag())
	assert.Equal(t, "root", wireTokens[1].GetDependency())
	assert.Equal(t, uint32(1), wireTokens[1].GetHead())
	wireEntities := message.GetSentences()[0].GetNamedEntities()
	require.Len(t, wireEntities, 1)
	assert.Equal(t, uint32(0), wireEntities[0].GetFirstWordOrdinal())
	assert.Equal(t, uint32(0), wireEntities[0].GetLastWordOrdinal())
	assert.Equal(t, "person", wireEntities[0].GetType())
	assert.Equal(t, []string{"LOC", "PER"}, message.GetAnalysis().GetNamedEntityLabels())

	bytes, err := proto.Marshal(message)
	require.NoError(t, err)
	assert.NotEmpty(t, bytes, "Marshal() returned empty transport payload")

	got, err := analyzer.FromProto(message)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	require.Len(t, got.Sentences[0].Tokens, 2)
	assert.Equal(t, "nsubj", got.Sentences[0].Tokens[0].Dependency)
	assert.Equal(t, uint32(1), got.Sentences[0].Tokens[0].Head)
}

func TestFromProtoTreatsRecoveredAdvmodParticleAsCompound(t *testing.T) {
	corpus, err := analyzer.FromProto(&mouseionv1.NormalizedCorpus{
		SchemaVersion: "1.1.0",
		Language:      "de",
		Sentences: []*mouseionv1.Sentence{{
			Text: "Großmutter sieht fern.",
			Tokens: []*mouseionv1.Token{
				{Surface: "Großmutter", CanonicalLemma: "großmutter", Pos: "NOUN", Dependency: "nsubj", Head: 1},
				{Surface: "sieht", CanonicalLemma: "fernsehen", Pos: "VERB", Dependency: "root", Head: 1},
				{Surface: "fern", CanonicalLemma: "fern", Pos: "ADV", Dependency: "advmod", Head: 1},
			},
		}},
	})
	require.NoError(t, err)

	tokens := corpus.Sentences[0].Tokens
	assert.Equal(t, "compound:prt", tokens[2].Dependency, "a recovered particle is a verb component for every consumer")
}

func TestFromProtoLeavesTrueAdverbDependencyAlone(t *testing.T) {
	corpus, err := analyzer.FromProto(&mouseionv1.NormalizedCorpus{
		SchemaVersion: "1.1.0",
		Language:      "de",
		Sentences: []*mouseionv1.Sentence{{
			Text: "Das Dorf liegt fern der Stadt.",
			Tokens: []*mouseionv1.Token{
				{Surface: "Das", CanonicalLemma: "der", Pos: "DET", Dependency: "det", Head: 1},
				{Surface: "Dorf", CanonicalLemma: "dorf", Pos: "NOUN", Dependency: "nsubj", Head: 2},
				{Surface: "liegt", CanonicalLemma: "liegen", Pos: "VERB", Dependency: "root", Head: 2},
				{Surface: "fern", CanonicalLemma: "fern", Pos: "ADV", Dependency: "advmod", Head: 2},
				{Surface: "der", CanonicalLemma: "der", Pos: "DET", Dependency: "det", Head: 5},
				{Surface: "Stadt", CanonicalLemma: "stadt", Pos: "NOUN", Dependency: "nmod", Head: 3},
			},
		}},
	})
	require.NoError(t, err)

	tokens := corpus.Sentences[0].Tokens
	assert.Equal(t, "advmod", tokens[3].Dependency, "a true adverb keeps its analyzer relation")
}

func TestFromProtoDoesNotNormalizeAdvmodOutsideGerman(t *testing.T) {
	corpus, err := analyzer.FromProto(&mouseionv1.NormalizedCorpus{
		SchemaVersion: "1.1.0",
		Language:      "fr",
		Sentences: []*mouseionv1.Sentence{{
			Text: "Elle voit fern.",
			Tokens: []*mouseionv1.Token{
				{Surface: "Elle", CanonicalLemma: "elle", Pos: "PRON", Dependency: "nsubj", Head: 1},
				{Surface: "voit", CanonicalLemma: "fernsehen", Pos: "VERB", Dependency: "root", Head: 1},
				{Surface: "fern", CanonicalLemma: "fern", Pos: "ADV", Dependency: "advmod", Head: 1},
			},
		}},
	})
	require.NoError(t, err)

	tokens := corpus.Sentences[0].Tokens
	assert.Equal(t, "advmod", tokens[2].Dependency, "only German recovery is normalized")
}

func TestFromProtoKeepsOutOfSetUPOSTagsRawAndReportsThemOnce(t *testing.T) {
	var logged bytesbuffer.Buffer
	previous := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(previous) })

	corpus := analyzer.ToProto(analyzer.Result{
		Sentences: []analyzer.Sentence{{
			Tokens: []analyzer.Token{
				{Surface: "a", UPOS: "SPACE"},
				{Surface: "b", UPOS: "SPACE"},
				{Surface: "c", UPOS: "noun"},
				{Surface: "d", UPOS: ""},
			},
		}},
	})

	got, err := analyzer.FromProto(corpus)
	require.NoError(t, err)
	require.Len(t, got.Sentences, 1)
	require.Len(t, got.Sentences[0].Tokens, 4)

	assert.Equal(t, "SPACE", string(got.Sentences[0].Tokens[0].UPOS))
	assert.Equal(t, "SPACE", string(got.Sentences[0].Tokens[1].UPOS))
	assert.Equal(t, "noun", string(got.Sentences[0].Tokens[2].UPOS), "a wrong-case tag is kept raw, not normalised")
	assert.Empty(t, got.Sentences[0].Tokens[3].UPOS)

	reported := logged.String()
	assert.Equal(t, 1, strings.Count(reported, `tag="SPACE"`), "an out-of-set tag is reported once per run")
	assert.Equal(t, 1, strings.Count(reported, `tag="noun"`))
	assert.Contains(t, reported, "source=normalized-corpus")
	assert.NotContains(t, reported, `tag=""`, "the empty tag is part of the vocabulary")
}

func TestFromProtoDoesNotTreatOutOfSetUPOSTagsAsConstants(t *testing.T) {
	corpus, err := analyzer.FromProto(&mouseionv1.NormalizedCorpus{
		Language: "de",
		Sentences: []*mouseionv1.Sentence{{
			Text: "Er sieht fern.",
			Tokens: []*mouseionv1.Token{
				{Surface: "sieht", CanonicalLemma: "fernsehen", Pos: "VERB", Dependency: "root", Head: 0},
				// Wrong case is not normalised, so the particle rule keeps its
				// old comparison and leaves the relation alone.
				{Surface: "fern", CanonicalLemma: "fern", Pos: "adv", Dependency: "advmod", Head: 0},
			},
		}},
	})
	require.NoError(t, err)

	tokens := corpus.Sentences[0].Tokens
	assert.Equal(t, "adv", string(tokens[1].UPOS))
	assert.Equal(t, "advmod", tokens[1].Dependency)
}

func TestFromProtoRejectsInvalidAnalysisTime(t *testing.T) {
	message := analyzer.ToProto(analyzer.Result{})
	message.Analysis.AnalyzedAt = "not-a-time"

	_, err := analyzer.FromProto(message)
	assert.Error(t, err, "FromProto() error = nil, want invalid analysis time error")
}

func TestProtoRoundTripCarriesNativeSyntax(t *testing.T) {
	printedHead := uint32(0)
	want := analyzer.Result{
		SchemaVersion: "1",
		Language:      "grc",
		Sentences: []analyzer.Sentence{{
			Text: "a b",
			Tokens: []analyzer.Token{
				{Surface: "a", UPOS: "NOUN", Dependency: "SBJ", Head: 0, HeadUnprintedNode: "2"},
				{Surface: "b", UPOS: "NOUN", Dependency: "ATR", Head: 0},
			},
			UnprintedNodes: []analyzer.UnprintedSyntaxNode{
				{SourceID: "2", Dependency: "PRED"},
				{SourceID: "3", Dependency: "OBJ", HeadUnprintedNode: "2"},
				{SourceID: "4", Dependency: "ATR", HeadTokenOrdinal: &printedHead},
			},
		}},
	}

	got, err := analyzer.FromProto(analyzer.ToProto(want))
	require.NoError(t, err)

	t.Run("tokens keep their unprinted head", func(t *testing.T) {
		assert.Equal(t, "2", got.Sentences[0].Tokens[0].HeadUnprintedNode)
		assert.Empty(t, got.Sentences[0].Tokens[1].HeadUnprintedNode)
	})
	t.Run("nodes keep relation and head kind", func(t *testing.T) {
		assert.Equal(t, want.Sentences[0].UnprintedNodes, got.Sentences[0].UnprintedNodes)
		assert.Nil(t, got.Sentences[0].UnprintedNodes[0].HeadTokenOrdinal, "a root node has no head")
		require.NotNil(t, got.Sentences[0].UnprintedNodes[2].HeadTokenOrdinal)
		assert.Equal(t, uint32(0), *got.Sentences[0].UnprintedNodes[2].HeadTokenOrdinal)
	})
}

func TestProtoRoundTripCarriesMultiwordTokens(t *testing.T) {
	want := analyzer.Result{
		SchemaVersion: "1.2.0",
		Language:      "de",
		Sentences: []analyzer.Sentence{{
			Text: "zum",
			Tokens: []analyzer.Token{
				{Surface: "zu", UPOS: "ADP", Dependency: "root"},
				{Surface: "dem", UPOS: "DET", Dependency: "det", Head: 0},
			},
			MultiwordTokens: []analyzer.MultiwordToken{{
				FirstWord: 0, LastWord: 1, WrittenForm: "zum",
				Location: analyzer.SourceLocation{SourceDocumentID: "d", StartOffset: 0, EndOffset: 3},
			}},
		}},
	}

	got, err := analyzer.FromProto(analyzer.ToProto(want))
	require.NoError(t, err)

	assert.Equal(t, want.Sentences[0].MultiwordTokens, got.Sentences[0].MultiwordTokens)
}
