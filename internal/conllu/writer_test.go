package conllu

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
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

func writeSentence(t *testing.T, header domain.AnalysisExportHeader, sentence domain.AnalysisExportSentence) string {
	t.Helper()
	var out strings.Builder
	w := NewWriter(&out)
	require.NoError(t, w.Header(header))
	require.NoError(t, w.Sentence(sentence))
	require.NoError(t, w.Close())
	return out.String()
}

func lineIDs(lines []testutil.CoNLLULine) []string {
	ids := make([]string, len(lines))
	for index, line := range lines {
		ids[index] = line.ID
	}
	return ids
}

func TestMultiwordTokenWritesARangeLineAboveItsWords(t *testing.T) {
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "zum Haus",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "zu", RawLemma: "zu", UPOS: "ADP", Dependency: "case", Head: 1, StartOffset: 0, EndOffset: 3},
			{Surface: "dem", RawLemma: "der", UPOS: "DET", Dependency: "det", Head: 1, StartOffset: 0, EndOffset: 3},
			{Surface: "Haus", RawLemma: "Haus", UPOS: "NOUN", Dependency: "root", Head: 2, StartOffset: 4, EndOffset: 8},
		},
		Multiwords: []domain.AnalysisExportMultiword{{FirstWord: 0, LastWord: 1, WrittenForm: "zum", StartOffset: 0, EndOffset: 3}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1-2", "1", "2", "3"}, lineIDs(lines))
	// Everything but the ID and the written form is empty; the range has no
	// lemma, part of speech or syntax of its own.
	require.Equal(t, testutil.CoNLLULine{
		Kind: testutil.CoNLLURange, ID: "1-2", Form: "zum", Lemma: "_", UPOS: "_", XPOS: "_",
		Feats: "_", Head: -1, DepRel: "_", Deps: "_", Misc: map[string]string{},
	}, lines[0])
}

func TestMultiwordTokenCarriesSpaceAfterAndItsWordsDoNot(t *testing.T) {
	// Every word of dirglielo keeps the token's span, so each would otherwise
	// carry the marker of the punctuation that follows.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "it", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "Voglio dirglielo.",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "Voglio", RawLemma: "volere", UPOS: "VERB", Dependency: "root", Head: 0, StartOffset: 0, EndOffset: 6},
			{Surface: "dir", RawLemma: "dire", UPOS: "VERB", Dependency: "ccomp", Head: 0, StartOffset: 7, EndOffset: 16},
			{Surface: "glie", RawLemma: "gli", UPOS: "PRON", Dependency: "iobj", Head: 0, StartOffset: 7, EndOffset: 16},
			{Surface: "lo", RawLemma: "lo", UPOS: "PRON", Dependency: "obj", Head: 0, StartOffset: 7, EndOffset: 16},
			{Surface: ".", RawLemma: ".", UPOS: "PUNCT", Dependency: "punct", Head: 0, StartOffset: 16, EndOffset: 17},
		},
		Multiwords: []domain.AnalysisExportMultiword{{FirstWord: 1, LastWord: 3, WrittenForm: "dirglielo", StartOffset: 7, EndOffset: 16}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1", "2-4", "2", "3", "4", "5"}, lineIDs(lines))
	require.Equal(t, "No", lines[1].Misc["SpaceAfter"], "the range line carries the spacing of the written token")
	sentence := testutil.CoNLLUSentence{Lines: lines}
	for _, word := range sentence.Words() {
		_, marked := word.Misc["SpaceAfter"]
		require.False(t, marked, "word %s is covered by the range line", word.ID)
	}
}

func TestAOneWordMultiwordTokenWritesNoRangeLine(t *testing.T) {
	// A range must span at least two words, so the store may hold the token but
	// the export has no line to group with it.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "zum.",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "zum", RawLemma: "zum", UPOS: "NOUN", Dependency: "root", Head: 0, StartOffset: 0, EndOffset: 3},
		},
		Multiwords: []domain.AnalysisExportMultiword{{FirstWord: 0, LastWord: 0, WrittenForm: "zum", StartOffset: 0, EndOffset: 3}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1"}, lineIDs(lines))
	require.Equal(t, "No", lines[0].Misc["SpaceAfter"], "the lone word keeps its own spacing")
}

func TestMultiwordRangeLineFollowsTheEmptyNodeBeforeIt(t *testing.T) {
	// Empty node 2 follows the first printed word, so it precedes a range line
	// that starts at the second.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "native_agdt"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "Er zum Haus",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "Er", RawLemma: "er", UPOS: "PRON", Dependency: "SBJ", Head: 0, StartOffset: 0, EndOffset: 2},
			{Surface: "zu", RawLemma: "zu", UPOS: "ADP", Dependency: "ATR", Head: 1, StartOffset: 3, EndOffset: 6},
			{Surface: "dem", RawLemma: "der", UPOS: "DET", Dependency: "ATR", Head: 2, StartOffset: 3, EndOffset: 6},
			{Surface: "Haus", RawLemma: "Haus", UPOS: "NOUN", Dependency: "PRED", Head: 3, StartOffset: 7, EndOffset: 11},
		},
		Multiwords:     []domain.AnalysisExportMultiword{{FirstWord: 1, LastWord: 2, WrittenForm: "zum", StartOffset: 3, EndOffset: 6}},
		UnprintedNodes: []domain.AnalysisExportNode{{SourceID: "2", Dependency: "PRED", HeadToken: new(int64(0))}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1", "1.1", "2-3", "2", "3", "4"}, lineIDs(lines))
}
