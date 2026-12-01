package conllu

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, header domain.AnalysisExportHeader, token domain.AnalysisExportToken) string {
	t.Helper()
	var out strings.Builder
	w := NewWriter(&out)
	require.NoError(t, w.Header(header))
	token.Surface = "x"
	require.NoError(t, w.Sentence(domain.AnalysisExportSentence{UnitID: "u", Text: "x", Tokens: []domain.AnalysisExportToken{token}}))
	require.NoError(t, w.Close())
	return out.String()
}

func TestLemmaIsThePrimaryAlternativeOfTheRawLemma(t *testing.T) {
	for name, test := range map[string]struct{ raw, lemma string }{
		"a single lemma":          {"leiten", "leiten"},
		"alternatives":            {"geleiten|leiten", "geleiten"},
		"an empty first":          {"|leiten", "leiten"},
		"nothing usable":          {"", "_"},
		"the lemma is not folded": {"Kapitel", "Kapitel"},
	} {
		t.Run(name, func(t *testing.T) {
			text := write(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportToken{RawLemma: test.raw, Dependency: "root"})
			var lemma string
			for line := range strings.SplitSeq(text, "\n") {
				if columns := strings.Split(line, "\t"); len(columns) == 10 {
					lemma = columns[2]
				}
			}
			require.Equal(t, test.lemma, lemma)
		})
	}
}

func TestLicenceNoticeFollowsTheImportedAnalysis(t *testing.T) {
	for name, test := range map[string]struct {
		language, analyzer string
		notice             bool
	}{
		"imported Greek":          {"grc", ancientgreek.ImportAnalyzerName, true},
		"imported Latin":          {"la", ancientgreek.ImportAnalyzerName, true},
		"Greek from the NLP":      {"grc", "stanza", false},
		"Latin from the NLP":      {"la", "stanza", false},
		"German is never noticed": {"de", "stanza", false},
		"imported German":         {"de", ancientgreek.ImportAnalyzerName, false},
		"an unnamed analyzer":     {"grc", "", false},
		"imported modern Greek":   {"el", ancientgreek.ImportAnalyzerName, false},
	} {
		t.Run(name, func(t *testing.T) {
			text := write(t, domain.AnalysisExportHeader{Language: test.language, AnalyzerName: test.analyzer, SyntaxState: "absent"}, domain.AnalysisExportToken{})
			require.Equal(t, test.notice, strings.Contains(text, "# notice = "))
		})
	}
}
