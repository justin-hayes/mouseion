package analyzer_test

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/stretchr/testify/require"
)

func TestFakeSatisfiesAnalyzerContract(t *testing.T) {
	analyzertest.RunContract(t, func(
		tb testing.TB,
		wantRequest analyzer.AnalyzeRequest,
		wantResult analyzer.Result,
	) analyzer.Analyzer {
		tb.Helper()
		fake := &analyzertest.Fake{
			AnalyzeFunc: func(_ context.Context, request analyzer.AnalyzeRequest) (analyzer.Result, error) {
				require.Equal(tb, wantRequest, request)
				return wantResult, nil
			},
		}
		tb.Cleanup(func() {
			require.Len(tb, fake.Requests(), 1, "Analyze() call count = %d, want 1", len(fake.Requests()))
		})
		return fake
	})
}

func TestSentenceTokenDependencyChecksTheOrdinalBounds(t *testing.T) {
	t.Parallel()
	sentence := analyzer.Sentence{Tokens: []analyzer.Token{{Dependency: "root"}}}
	for _, test := range []struct {
		name    string
		ordinal int64
		want    string
	}{
		{"the first token", 0, "root"},
		{"a negative ordinal", -1, ""},
		{"an ordinal past the last token", 1, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, sentence.TokenDependency(test.ordinal))
		})
	}
}
