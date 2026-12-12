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

func TestNativeTagFillsXPOSAndNamesItsTagset(t *testing.T) {
	text := write(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud", NativeTagScheme: "stts"}, domain.AnalysisExportToken{NativeTag: "NN", Dependency: "root"})
	first := testutil.ParseCoNLLU(t, text).Sentences[0]
	t.Run("the header names the tagset", func(t *testing.T) {
		tagset, ok := first.Comment("tagset")
		require.True(t, ok, "the header names the tagset")
		require.Equal(t, "stts", tagset)
	})
	t.Run("the Native tag fills XPOS", func(t *testing.T) {
		require.Equal(t, "NN", first.Words()[0].XPOS)
	})
}

func TestNoNativeTagSchemeWritesUnderscoreXPOSAndNoTagset(t *testing.T) {
	text := write(t, domain.AnalysisExportHeader{Language: "fr", SyntaxState: "ud"}, domain.AnalysisExportToken{NativeTag: "NN", Dependency: "root"})
	first := testutil.ParseCoNLLU(t, text).Sentences[0]
	t.Run("a run with no scheme names no tagset", func(t *testing.T) {
		_, ok := first.Comment("tagset")
		require.False(t, ok, "a run with no scheme names no tagset")
	})
	t.Run("a run with no scheme writes _ for XPOS", func(t *testing.T) {
		require.Equal(t, "_", first.Words()[0].XPOS, "a run with no scheme writes _ for XPOS, never a bare tag")
	})
}

func TestSpaceFreeLeavesOutWhitespace(t *testing.T) {
	for name, test := range map[string]struct{ value, want string }{
		"a plain value":  {"NN", "NN"},
		"an empty value": {"", "_"},
		"a space":        {"N N", "_"},
		"a tab":          {"N\tN", "_"},
		"a newline":      {"N\nN", "_"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, spaceFree(test.value))
		})
	}
}

func TestMalformedSpaceFreeColumnsExportAsUnderscore(t *testing.T) {
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "grc", SyntaxState: "native_agdt", NativeTagScheme: "agdt"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "x",
		Tokens: []domain.AnalysisExportToken{{
			Surface: "x", RawLemma: "x", UPOS: "NO UN", NativeTag: "N N", Dependency: "root taken",
			Morphology: map[string]string{"Case": "Nom Acc", "Number": "Sing"},
		}},
		UnprintedNodes: []domain.AnalysisExportNode{{SourceID: "2", Dependency: "bad rel"}},
	})
	sentence := testutil.ParseCoNLLU(t, text).Sentences[0]
	word := sentence.Words()[0]
	t.Run("a malformed UPOS is left out", func(t *testing.T) {
		require.Equal(t, "_", string(word.UPOS))
	})
	t.Run("a malformed Native tag is left out", func(t *testing.T) {
		require.Equal(t, "_", word.XPOS)
	})
	t.Run("a malformed FEATS value is left out", func(t *testing.T) {
		require.Equal(t, "Case=_|Number=Sing", word.Feats)
	})
	t.Run("a malformed DEPREL is left out", func(t *testing.T) {
		require.Equal(t, "_", word.DepRel)
	})
	t.Run("a malformed word DEPS relation is left out", func(t *testing.T) {
		require.Equal(t, "0:_", word.Deps)
	})
	t.Run("a malformed empty-node DEPS relation is left out", func(t *testing.T) {
		require.Equal(t, "0:_", sentence.Lines[1].Deps)
	})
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

func TestMultiwordTokenWritesARangeLineAboveItsWords(t *testing.T) {
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "zum Haus",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "zu", RawLemma: "zu", UPOS: "ADP", Dependency: "case", Head: 1, StartOffset: 0, EndOffset: 3},
			{Surface: "dem", RawLemma: "der", UPOS: "DET", Dependency: "det", Head: 1, StartOffset: 0, EndOffset: 3},
			{Surface: "Haus", RawLemma: "Haus", UPOS: "NOUN", Dependency: "root", Head: 2, StartOffset: 4, EndOffset: 8},
		},
		MultiwordTokens: []domain.AnalysisExportMultiwordToken{{FirstWord: 0, LastWord: 1, WrittenForm: "zum", StartOffset: 0, EndOffset: 3}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1-2", "1", "2", "3"}, (testutil.CoNLLUSentence{Lines: lines}).LineIDs())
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
		MultiwordTokens: []domain.AnalysisExportMultiwordToken{{FirstWord: 1, LastWord: 3, WrittenForm: "dirglielo", StartOffset: 7, EndOffset: 16}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	sentence := testutil.CoNLLUSentence{Lines: lines}
	require.Equal(t, []string{"1", "2-4", "2", "3", "4", "5"}, sentence.LineIDs())
	t.Run("the range line carries the spacing of the written token", func(t *testing.T) {
		require.Equal(t, "No", lines[1].Misc["SpaceAfter"])
	})
	t.Run("the covered words carry no SpaceAfter", func(t *testing.T) {
		var marked []string
		for _, word := range sentence.Words() {
			if _, ok := word.Misc["SpaceAfter"]; ok {
				marked = append(marked, word.ID)
			}
		}
		require.Empty(t, marked)
	})
}

func TestOneWordMultiwordTokenWritesItsWrittenFormInARangeLine(t *testing.T) {
	// The analyzer can expand a token to one word; the range line still carries
	// the written form, which is the only place it survives.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "zum.",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "dem", RawLemma: "der", UPOS: "DET", Dependency: "root", Head: 0, StartOffset: 0, EndOffset: 3},
		},
		MultiwordTokens: []domain.AnalysisExportMultiwordToken{{FirstWord: 0, LastWord: 0, WrittenForm: "zum", StartOffset: 0, EndOffset: 3}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	sentence := testutil.CoNLLUSentence{Lines: lines}
	require.Equal(t, []string{"1-1", "1"}, sentence.LineIDs())
	t.Run("the range line carries the written form", func(t *testing.T) {
		require.Equal(t, "zum", lines[0].Form)
	})
	t.Run("the word keeps its own form", func(t *testing.T) {
		require.Equal(t, "dem", lines[1].Form)
	})
	t.Run("the range line keeps the spacing", func(t *testing.T) {
		require.Equal(t, "No", lines[0].Misc["SpaceAfter"])
	})
}

func TestMultiwordTokenRangeLineFollowsTheEmptyNodeBeforeIt(t *testing.T) {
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
		MultiwordTokens: []domain.AnalysisExportMultiwordToken{{FirstWord: 1, LastWord: 2, WrittenForm: "zum", StartOffset: 3, EndOffset: 6}},
		UnprintedNodes:  []domain.AnalysisExportNode{{SourceID: "2", Dependency: "PRED", HeadToken: new(int64(0))}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	require.Equal(t, []string{"1", "1.1", "2-3", "2", "3", "4"}, (testutil.CoNLLUSentence{Lines: lines}).LineIDs())
}

func TestNamedEntitiesMarkTheWordsOfTheirSpanInMISC(t *testing.T) {
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "Er besucht Palazzo Madama heute.",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "Er", RawLemma: "er", UPOS: "PRON", Dependency: "nsubj", Head: 1, StartOffset: 0, EndOffset: 2},
			{Surface: "besucht", RawLemma: "besuchen", UPOS: "VERB", Dependency: "root", Head: 1, StartOffset: 3, EndOffset: 10},
			{Surface: "Palazzo", RawLemma: "Palazzo", UPOS: "PROPN", Dependency: "obj", Head: 1, StartOffset: 11, EndOffset: 18},
			{Surface: "Madama", RawLemma: "Madama", UPOS: "PROPN", Dependency: "flat", Head: 2, StartOffset: 19, EndOffset: 25},
			{Surface: "heute", RawLemma: "heute", UPOS: "ADV", Dependency: "advmod", Head: 1, StartOffset: 26, EndOffset: 31},
			{Surface: ".", RawLemma: ".", UPOS: "PUNCT", Dependency: "punct", Head: 1, StartOffset: 31, EndOffset: 32},
		},
		NamedEntities: []domain.AnalysisExportNamedEntity{{FirstWord: 2, LastWord: 3, Type: domain.AnalysisExportNamedEntityPlace}},
	})
	words := testutil.ParseCoNLLU(t, text).Sentences[0].Words()
	t.Run("the first word of the span is B-", func(t *testing.T) {
		require.Equal(t, "B-place", words[2].Misc["NE"])
	})
	t.Run("a following word of the span is I-", func(t *testing.T) {
		require.Equal(t, "I-place", words[3].Misc["NE"])
	})
	t.Run("words outside the span carry no NE", func(t *testing.T) {
		var marked []string
		for _, index := range []int{0, 1, 4, 5} {
			if ne, ok := words[index].Misc["NE"]; ok {
				marked = append(marked, words[index].ID+"="+ne)
			}
		}
		require.Empty(t, marked, "a word outside the span has no NE key")
	})
}

func TestAnOverlappingNamedEntityIsLeftOutEntirely(t *testing.T) {
	// The schema allows a span to overlap one that starts before it; the
	// analysis never produces one. Writing both would leave an I- without its
	// B-, so the later span is dropped.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "Palazzo Madama heute",
		Tokens: []domain.AnalysisExportToken{
			{Surface: "Palazzo", RawLemma: "Palazzo", UPOS: "PROPN", Dependency: "root", StartOffset: 0, EndOffset: 7},
			{Surface: "Madama", RawLemma: "Madama", UPOS: "PROPN", Dependency: "flat", Head: 0, StartOffset: 8, EndOffset: 14},
			{Surface: "heute", RawLemma: "heute", UPOS: "ADV", Dependency: "advmod", Head: 0, StartOffset: 15, EndOffset: 20},
		},
		NamedEntities: []domain.AnalysisExportNamedEntity{
			{FirstWord: 0, LastWord: 1, Type: domain.AnalysisExportNamedEntityPlace},
			{FirstWord: 1, LastWord: 2, Type: domain.AnalysisExportNamedEntityPerson},
		},
	})
	words := testutil.ParseCoNLLU(t, text).Sentences[0].Words()
	require.Equal(t, "B-place", words[0].Misc["NE"])
	require.Equal(t, "I-place", words[1].Misc["NE"])
	_, marked := words[2].Misc["NE"]
	require.False(t, marked, "the overlapping span leaves no NE behind")
}

func TestNoNamedEntitiesWriteNoNE(t *testing.T) {
	text := write(t, domain.AnalysisExportHeader{Language: "el", SyntaxState: "ud"}, domain.AnalysisExportToken{UPOS: "NOUN", Dependency: "root"})
	var marked []string
	for _, word := range testutil.ParseCoNLLU(t, text).Sentences[0].Words() {
		if ne, ok := word.Misc["NE"]; ok {
			marked = append(marked, word.ID+"="+ne)
		}
	}
	require.Empty(t, marked, "a run without entities writes no NE")
}

func TestSpaceAfterIndexesFromTheSentenceTextStart(t *testing.T) {
	// The analyzer rejected the leading word "So", so the first emitted token
	// starts after the start of the text. The spacing after each exported line
	// must still be read from the text.
	text := writeSentence(t, domain.AnalysisExportHeader{Language: "de", SyntaxState: "ud"}, domain.AnalysisExportSentence{
		UnitID: "u", Text: "So geht zum Haus.", StartOffset: 3, EndOffset: 17,
		Tokens: []domain.AnalysisExportToken{
			{Surface: "geht", RawLemma: "gehen", UPOS: "VERB", Dependency: "root", Head: 0, StartOffset: 3, EndOffset: 7},
			{Surface: "zu", RawLemma: "zu", UPOS: "ADP", Dependency: "case", Head: 3, StartOffset: 8, EndOffset: 11},
			{Surface: "dem", RawLemma: "der", UPOS: "DET", Dependency: "det", Head: 3, StartOffset: 8, EndOffset: 11},
			{Surface: "Haus", RawLemma: "Haus", UPOS: "NOUN", Dependency: "obl", Head: 0, StartOffset: 12, EndOffset: 16},
			{Surface: ".", RawLemma: ".", UPOS: "PUNCT", Dependency: "punct", Head: 0, StartOffset: 16, EndOffset: 17},
		},
		MultiwordTokens: []domain.AnalysisExportMultiwordToken{{FirstWord: 1, LastWord: 2, WrittenForm: "zum", StartOffset: 8, EndOffset: 11}},
	})
	lines := testutil.ParseCoNLLU(t, text).Sentences[0].Lines
	sentence := testutil.CoNLLUSentence{Lines: lines}
	require.Equal(t, []string{"1", "2-3", "2", "3", "4", "5"}, sentence.LineIDs())
	t.Run("a word followed by a space carries no SpaceAfter", func(t *testing.T) {
		_, marked := lines[0].Misc["SpaceAfter"]
		require.False(t, marked)
	})
	t.Run("the range line follows the same text start", func(t *testing.T) {
		_, marked := lines[1].Misc["SpaceAfter"]
		require.False(t, marked)
	})
	t.Run("the word before the period carries SpaceAfter", func(t *testing.T) {
		require.Equal(t, "No", lines[4].Misc["SpaceAfter"])
	})
}
