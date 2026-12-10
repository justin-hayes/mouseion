package analysis

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

func TestConversionInterpretationVersionUsesThePublishedRun(t *testing.T) {
	candidate := func(runID, analyzerVersion, readingUnitVersion string) classicalConversionCandidate {
		material := persistence.LegacyClassicalSourceMaterial{
			AnalysisRunID: runID, AnalyzerVersion: analyzerVersion, InterpretationVersion: readingUnitVersion,
		}
		return classicalConversionCandidate{LegacyClassicalSourceMaterial: material}
	}
	cases := []struct {
		name      string
		candidate classicalConversionCandidate
		want      string
	}{
		{
			name:      "a published run wins over the reconciled Reading unit",
			candidate: candidate("run", "oga-agdt-upos/4+oga-agdt-feats/1+ancient-greek/1", "oga-agdt-upos/5"),
			want:      "oga-agdt-upos/4",
		},
		{
			name:      "a source without a published run keeps the Reading unit version",
			candidate: candidate("", "", "oga-agdt-upos/5"),
			want:      "oga-agdt-upos/5",
		},
		{
			name:      "an absent recorded version falls back to the Reading unit version",
			candidate: candidate("run", "", "oga-agdt-upos/5"),
			want:      "oga-agdt-upos/5",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, conversionInterpretationVersion(tt.candidate))
		})
	}
}

func conversionEvidenceResult() analyzer.Result {
	return analyzer.Result{Sentences: []analyzer.Sentence{{
		Text:      "λέγει Κῦρος",
		Citations: []string{"1.1.1"},
		Tokens: []analyzer.Token{
			{Surface: "λέγει", RawLemma: "λέγω", CanonicalLemma: "λέγω", UPOS: "VERB", Headword: "λέγω", LexicalDiscriminator: "morpheus:1"},
			{Surface: "Κῦρος", RawLemma: "κῦρος", CanonicalLemma: "κῦροσ", UPOS: "PROPN", Headword: "κῦρος"},
		},
	}}}
}

func conversionEvidenceStored() ([]domain.ClassicalPublishedSentence, map[int64][]domain.ClassicalPublishedToken) {
	return []domain.ClassicalPublishedSentence{{Text: "λέγει Κῦρος", Citations: []string{"1.1.1"}}}, map[int64][]domain.ClassicalPublishedToken{
		0: {
			{Ordinal: 0, Surface: "λέγει", RawLemma: "λέγω", CanonicalLemma: "λέγω", UPOS: "VERB", Headword: "λέγω", LexicalDiscriminator: "morpheus:1"},
			{Ordinal: 1, Surface: "Κῦρος", RawLemma: "κῦρος", CanonicalLemma: "κῦροσ", UPOS: "PROPN", Headword: "κῦρος"},
		},
	}
}

func TestPublishedEvidenceMatchesEveryComparedFact(t *testing.T) {
	t.Run("matching evidence", func(t *testing.T) {
		result := conversionEvidenceResult()
		sentences, tokens := conversionEvidenceStored()
		require.True(t, publishedEvidenceMatches(result, sentences, tokens))
	})

	tests := []struct {
		name   string
		mutate func(*analyzer.Result, *[]domain.ClassicalPublishedSentence, map[int64][]domain.ClassicalPublishedToken)
	}{
		{"sentence text", func(_ *analyzer.Result, s *[]domain.ClassicalPublishedSentence, _ map[int64][]domain.ClassicalPublishedToken) {
			(*s)[0].Text = "other"
		}},
		{"citations", func(_ *analyzer.Result, s *[]domain.ClassicalPublishedSentence, _ map[int64][]domain.ClassicalPublishedToken) {
			(*s)[0].Citations = []string{"1.1.2"}
		}},
		{"sentence count", func(_ *analyzer.Result, s *[]domain.ClassicalPublishedSentence, _ map[int64][]domain.ClassicalPublishedToken) {
			*s = append(*s, domain.ClassicalPublishedSentence{})
		}},
		{"token count", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0] = tokens[0][:1]
		}},
		{"token ordinal", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][1].Ordinal = 3
		}},
		{"surface", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].Surface = "other"
		}},
		{"raw lemma", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].RawLemma = "other"
		}},
		{"canonical lemma", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].CanonicalLemma = "other"
		}},
		{"upos", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].UPOS = "NOUN"
		}},
		{"headword", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].Headword = "other"
		}},
		{"discriminator", func(_ *analyzer.Result, _ *[]domain.ClassicalPublishedSentence, tokens map[int64][]domain.ClassicalPublishedToken) {
			tokens[0][0].LexicalDiscriminator = "morpheus:2"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := conversionEvidenceResult()
			sentences, tokens := conversionEvidenceStored()
			tt.mutate(&result, &sentences, tokens)
			require.False(t, publishedEvidenceMatches(result, sentences, tokens))
		})
	}
}

func TestConvertLegacyClassicalBooksRequiresAStore(t *testing.T) {
	_, err := ConvertLegacyClassicalBooks(context.Background(), nil)
	require.ErrorContains(t, err, "store is required")
	_, err = ConvertLegacyClassicalBooks(context.Background(), (*persistence.PostgresStore)(nil))
	require.ErrorContains(t, err, "store is required")
}

func TestConvertLegacyClassicalCandidateRefusesUnusableSources(t *testing.T) {
	t.Run("not the whole work file", func(t *testing.T) {
		converted, outcome := convertLegacyClassicalCandidate(context.Background(), nil, classicalConversionCandidate{
			content: []byte("unit text"), SourceFileSize: 100,
		})
		require.False(t, converted)
		require.Equal(t, conversionSkipped, outcome)
	})

	t.Run("unknown source format", func(t *testing.T) {
		content := []byte("source")
		converted, outcome := convertLegacyClassicalCandidate(context.Background(), nil, classicalConversionCandidate{
			content: content, SourceFileSize: int64(len(content)), SourceFileSHA256: sha256Hex(content),
			SourceFormat: "other-format",
		})
		require.False(t, converted)
		require.Equal(t, conversionSkipped, outcome)
	})

	t.Run("malformed source", func(t *testing.T) {
		content := []byte("not a conllu document")
		converted, outcome := convertLegacyClassicalCandidate(context.Background(), nil, classicalConversionCandidate{
			content: content, SourceFileSize: int64(len(content)), SourceFileSHA256: sha256Hex(content),
			SourceFormat: "oga-conllu",
		})
		require.False(t, converted)
		require.Equal(t, conversionSkipped, outcome)
	})

	t.Run("refused interpretation", func(t *testing.T) {
		content, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
		require.NoError(t, err)
		converted, outcome := convertLegacyClassicalCandidate(context.Background(), nil, classicalConversionCandidate{
			content: content, SourceFileSize: int64(len(content)), SourceFileSHA256: sha256Hex(content),
			SourceFormat: "oga-conllu",
		})
		require.False(t, converted)
		require.Equal(t, conversionSkipped, outcome)
	})
}

// fakeConversionStore is an in-memory classicalConversionStore.
type fakeConversionStore struct {
	materials   []persistence.LegacyClassicalSourceMaterial
	source      []byte
	listErr     error
	sourceErr   error
	sentences   []domain.ClassicalPublishedSentence
	sentenceErr error
	tokens      []domain.ClassicalPublishedToken
	tokenErr    error
	convertOK   bool
	convertErr  error
	conversions []domain.ClassicalSourceConversion
}

func (f *fakeConversionStore) ListLegacyClassicalSourceMaterials(context.Context, string) ([]persistence.LegacyClassicalSourceMaterial, error) {
	return f.materials, f.listErr
}

func (f *fakeConversionStore) GetSourceMaterial(context.Context, string, string) (domain.SourceMaterial, error) {
	return domain.SourceMaterial{Content: f.source}, f.sourceErr
}

func (f *fakeConversionStore) ListPublishedClassicalSentences(context.Context, string, string, string) ([]domain.ClassicalPublishedSentence, error) {
	return f.sentences, f.sentenceErr
}

func (f *fakeConversionStore) ListPublishedClassicalTokens(context.Context, string, string, string) ([]domain.ClassicalPublishedToken, error) {
	return f.tokens, f.tokenErr
}

func (f *fakeConversionStore) ConvertLegacyClassicalSource(_ context.Context, conversion domain.ClassicalSourceConversion) (bool, error) {
	f.conversions = append(f.conversions, conversion)
	return f.convertOK, f.convertErr
}

// anabasisFakeStore returns a fake holding one legacy Book over the OGA
// fixture. The published evidence is the current interpretation's own result,
// so it matches until a test alters it.
func anabasisFakeStore(t *testing.T) *fakeConversionStore {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	material := persistence.LegacyClassicalSourceMaterial{
		OwnerID: "owner", BookID: "book", SourceMaterialID: "source", AnalysisRunID: "run", CorpusID: "corpus",
		ReadingUnitKey: "xenophon-anabasis-1", WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "1.10.19",
		SourceFileName: "anabasis.conllu", SourceFileSize: int64(len(content)), SourceFileSHA256: sha256Hex(content),
		SourceFormat: "oga-conllu", InterpretationVersion: "oga-agdt-upos/5", DefinitionRevision: 1,
	}
	fake := &fakeConversionStore{materials: []persistence.LegacyClassicalSourceMaterial{material}, source: content, convertOK: true}
	candidate := classicalConversionCandidate{LegacyClassicalSourceMaterial: material, content: content}
	parsed, err := ancientgreek.ParseOgaSource(content)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(conversionDefinition(candidate))
	require.NoError(t, err)
	for si, sentence := range unit.Result.Sentences {
		fake.sentences = append(fake.sentences, domain.ClassicalPublishedSentence{Text: sentence.Text, Citations: sentence.Citations})
		for ti, token := range sentence.Tokens {
			fake.tokens = append(fake.tokens, domain.ClassicalPublishedToken{
				SentenceOrdinal: int64(si), Ordinal: int64(ti), Surface: token.Surface, RawLemma: token.RawLemma,
				CanonicalLemma: token.CanonicalLemma, UPOS: token.UPOS, Headword: token.Headword,
				LexicalDiscriminator: token.LexicalDiscriminator,
			})
		}
	}
	return fake
}

func TestConvertLegacyClassicalBooksReportsOutcomes(t *testing.T) {
	ctx := context.Background()

	t.Run("matching evidence converts", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Converted: 1}, report)
		require.Len(t, fake.conversions, 1)
		require.False(t, fake.conversions[0].EvidenceDiffers)
	})

	t.Run("differing evidence still rewrites the source", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.sentences[0].Text = "other"
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{EvidenceDiffers: 1}, report)
		require.True(t, fake.conversions[0].EvidenceDiffers)
	})

	t.Run("no published run counts as unpublished", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.materials[0].AnalysisRunID = ""
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Converted: 1, Unpublished: 1}, report)
	})

	t.Run("withdrawn unit counts as withdrawn", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.materials[0].Withdrawn = true
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Converted: 1, Withdrawn: 1}, report)
	})

	t.Run("a changed write is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.convertErr = persistence.ErrClassicalConversionChanged
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
	})

	t.Run("a failed write is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.convertErr = errors.New("write failed")
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
	})

	t.Run("a write that converted nothing is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.convertOK = false
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
	})

	t.Run("a sentence read error is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.sentenceErr = errors.New("read failed")
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
		require.Empty(t, fake.conversions)
	})

	t.Run("a token read error is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.tokenErr = errors.New("read failed")
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
		require.Empty(t, fake.conversions)
	})

	t.Run("a listing error fails the run", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.listErr = errors.New("list failed")
		_, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.ErrorContains(t, err, "list failed")
	})

	t.Run("a source lookup error fails the run", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.sourceErr = errors.New("lookup failed")
		_, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.ErrorContains(t, err, "lookup failed")
	})

	t.Run("an unusable source is skipped", func(t *testing.T) {
		fake := anabasisFakeStore(t)
		fake.materials[0].SourceFileSHA256 = "other"
		report, err := ConvertLegacyClassicalBooks(ctx, fake)
		require.NoError(t, err)
		require.Equal(t, ClassicalConversionReport{Skipped: 1}, report)
	})
}
