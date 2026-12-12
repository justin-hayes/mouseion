package ancientgreek

import (
	"fmt"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// olaToken is one synthetic OLA token: form, lemma, native POS, FEATS, head,
// relation and Citation.
type olaToken struct {
	form, lemma, pos, feats, relation, citation string
	head                                        int
}

// olaFixture renders a synthetic CoNLL-U and PAULA Citation layer for the
// sentences, numbering tokens t_1.. across the file as OLA does.
func olaFixture(sentences [][]olaToken) (conllu, paula []byte) {
	var c, p strings.Builder
	p.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>` + "\n" + `<!DOCTYPE paula SYSTEM "../../paula_dtd/paula_feat.dtd">` + "\n" +
		`<paula version="1.1"><header paula_id="synthetic"/><featList xmlns:xlink="http://www.w3.org/1999/xlink" type="cts" xml:base="x.tok01.xml">` + "\n")
	ref := 0
	for index, sentence := range sentences {
		fmt.Fprintf(&c, "# absolute_id = %d\n# clause_id = c_%d\n# file = synthetic.xml\n", index, index+1)
		for i, token := range sentence {
			ref++
			fmt.Fprintf(&c, "%d\t%s\t%s\t%s\t_\t%s\t%d\t%s\t_\tt_%d\n", i+1, token.form, token.lemma, token.pos, token.feats, token.head, token.relation, ref)
			fmt.Fprintf(&p, `<feat id="u_%d" xlink:href="#t_%d" value="%s"/>`+"\n", ref, ref, token.citation)
		}
		c.WriteString("\n")
	}
	p.WriteString("</featList></paula>\n")
	return []byte(c.String()), []byte(p.String())
}

func latinSentences() [][]olaToken {
	return [][]olaToken{
		{
			{"Gallia", "Gallia", "n", "Case=n|Gender=f|Number=s", "SBJ", "1.pr.1", 4},
			{"est", "sum", "v", "Mood=i|Number=s|Person=3|Tense=p|Voice=a", "PRED", "1.pr.1", 0},
			{"omnis", "omnis", "a", "Case=n|Gender=f|Number=s", "ATR", "1.pr.1", 1},
			{"diuisa", "diuido", "v", "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", "PNOM", "1.pr.1", 2},
			{".", ".", "u", "_", "AuxK", "1.pr.1", 2},
		},
		{
			{"Quarum", "qui", "p", "Case=g|Gender=f|Number=p", "ATR", "1.1a", 2},
			{"unam", "unus", "m", "Case=a|Gender=f|Number=s", "ATR_CO", "1.1a", 3},
			{"incolunt", "incolo1", "v", "Mood=i|Number=p|Person=3|Tense=p|Voice=a", "PRED", "1.1a", 0},
			{"Belgae", "Belgae", "n", "Case=n|Gender=m|Number=p", "SBJ", "1.1a", 3},
			{"ab", "ab", "r", "_", "AuxP", "1.1a", 3},
			{"hoste", "hostis", "n", "Case=b|Gender=m|Number=s|Degree=p", "ADV", "1.1a", 5},
			{",", ",", "u", "_", "AuxX", "1.2", 3},
			{"Aquitani", "Aquitani", "n", "Case=n|Gender=m|Number=p", "SBJ_CO", "1.2", 3},
			{"?", "?", "u", "_", "AuxK", "1.2", 3},
		},
	}
}

func latinDefinition(start string) domain.ReadingUnitDefinition {
	return domain.ReadingUnitDefinition{
		Key: "caes-gal", Language: classical.LanguageLatin, WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		EditionLabel: "Perseus", CitationStart: start, CitationEnd: "1.2",
		SourceFileName: "caes.conllu", SourceFileSize: 1, SourceFileSHA256: strings.Repeat("a", 64),
		InterpretationVersion: classical.InterpretationVersionOLA,
	}
}

func TestParseOlaSourceCutsALatinUnitWithNativeSyntax(t *testing.T) {
	conllu, paula := olaFixture(latinSentences())
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)

	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	assert.Equal(t, SyntaxStateNativeAGDT, unit.SyntaxState)
	assert.Equal(t, "la", unit.Result.Language)
	require.Len(t, unit.Result.Sentences, 2)
	first := unit.Result.Sentences[0]
	assert.Equal(t, "Gallia est omnis diuisa.", first.Text)
	assert.Equal(t, []string{"1.pr.1"}, first.Citations)
	assert.Equal(t, []string{"1.1a", "1.2"}, unit.Result.Sentences[1].Citations)
	assert.Equal(t, "Quarum unam incolunt Belgae ab hoste, Aquitani?", unit.Result.Sentences[1].Text)

	assert.Equal(t, NativeTagSchemeAGDT, unit.NativeTagScheme)

	gallia := first.Tokens[0]
	assert.Equal(t, "gallia", gallia.CanonicalLemma)
	assert.Equal(t, "PROPN", string(gallia.UPOS), "a capitalised noun lemma is a proper name")
	assert.Equal(t, "n-s---fn-", gallia.NativeTag, "the rebuilt AGDT postag is the Native tag")
	assert.NotEqual(t, "n", first.Tokens[0].NativeTag, "the source's native POS column is not what is stored")
	assert.NotEqual(t, "n--------", first.Tokens[0].NativeTag, "the Native tag carries the source's features")
	assert.Equal(t, "SBJ", gallia.Dependency)
	assert.Equal(t, uint32(3), gallia.Head)
	assert.Equal(t, map[string]string{"Case": "Nom", "Gender": "Fem", "Number": "Sing"}, gallia.Morphology)
	assert.Equal(t, "diuisa", first.Tokens[3].Surface)
	assert.Equal(t, "Part", first.Tokens[3].Morphology["VerbForm"])

	second := unit.Result.Sentences[1]
	assert.Equal(t, "ATR_CO", second.Tokens[1].Dependency, "relation suffixes are stored verbatim")
	assert.Equal(t, "incolo", second.Tokens[2].CanonicalLemma, "the artefact digit is stripped")
	assert.Empty(t, second.Tokens[2].LexicalDiscriminator)
	assert.Equal(t, "Abl", second.Tokens[5].Morphology["Case"])
	assert.Equal(t, "Pos", second.Tokens[5].Morphology["Degree"])
	assert.Empty(t, unit.Report.UnmappedFeatureValues)
	assert.Contains(t, unit.AnalyzerVersion, classical.InterpretationVersionOLA)
	assert.Equal(t, []string{"t_6", "t_7", "t_8", "t_9", "t_10", "t_11", "t_12", "t_13", "t_14"}, unit.Sources[1].TokenRefs)
}

func TestParseOlaSourceClosesUpBracketsAndCurlyQuotes(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{{
		{form: "(", lemma: "(", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
		{form: "[", lemma: "[", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
		{form: "]", lemma: "]", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: ")", lemma: ")", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "‘", lemma: "‘", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
		{form: "’", lemma: "’", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "“", lemma: "“", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
		{form: "”", lemma: "”", pos: "u", feats: "_", relation: "AuxG", citation: "1.pr.1"},
		{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
	}})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	require.Len(t, unit.Result.Sentences, 1)
	assert.Equal(t, "(Gallia [est]) ‘omnis’ “diuisa”.", unit.FullText)
	assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
		[]string{"(", "Gallia", "[", "est", "]", ")", "‘", "omnis", "’", "“", "diuisa", "”", "."},
		[]string{"(", "Gallia", "[", "sum", "]", ")", "‘", "omnis", "’", "“", "diuido", "”", "."})
}

// TestParseOlaSourceJoinsLatinEnclitics covers the reviewable enclitic lists:
// que, ue and ve join a preceding word but never punctuation; ne joins only
// after an and num; cum joins only after the five pronouns. Every case also
// holds token count, order, surfaces, lemmas and spans unchanged.
func TestParseOlaSourceJoinsLatinEnclitics(t *testing.T) {
	word := func(form, lemma, pos, relation string) olaToken {
		return olaToken{form: form, lemma: lemma, pos: pos, feats: "_", relation: relation, citation: "1.pr.1"}
	}
	tests := map[string]struct {
		tokens []olaToken
		want   string
	}{
		"que joins its host": {
			tokens: []olaToken{word("minime", "parvus", "d", "ADV"), word("que", "que", "c", "COORD"), word(".", ".", "u", "AuxK")},
			want:   "minimeque.",
		},
		"ue and ve join their hosts": {
			tokens: []olaToken{
				word("arma", "arma", "n", "SBJ"), word("ue", "ue", "c", "COORD"),
				word("et", "et", "c", "COORD"), word("terra", "terra", "n", "SBJ"), word("ve", "ve", "c", "COORD"),
				word(".", ".", "u", "AuxK"),
			},
			want: "armaue et terrave.",
		},
		"an enclitic after punctuation stays spaced": {
			tokens: []olaToken{
				word("minime", "parvus", "d", "ADV"), word(",", ",", "u", "AuxX"), word("que", "que", "c", "COORD"),
				word("arma", "arma", "n", "SBJ"), word(".", ".", "u", "AuxK"), word("ve", "ve", "c", "COORD"),
				word(".", ".", "u", "AuxK"),
			},
			want: "minime, que arma. ve.",
		},
		"ne joins after an and num": {
			tokens: []olaToken{
				word("an", "an", "c", "AuxC"), word("ne", "ne", "c", "AuxY"),
				word("num", "num", "c", "AuxC"), word("ne", "ne", "c", "AuxY"), word(".", ".", "u", "AuxK"),
			},
			want: "anne numne.",
		},
		"ne stays spaced elsewhere": {
			tokens: []olaToken{word("videtis", "video", "v", "PRED"), word("ne", "ne", "c", "AuxY"), word(".", ".", "u", "AuxK")},
			want:   "videtis ne.",
		},
		"cum joins the five pronouns": {
			tokens: []olaToken{
				word("me", "ego", "p", "OBJ"), word("cum", "cum", "r", "AuxP"),
				word("te", "tu", "p", "OBJ"), word("cum", "cum", "r", "AuxP"),
				word("se", "se", "p", "OBJ"), word("cum", "cum", "r", "AuxP"),
				word("nobis", "nos", "p", "OBJ"), word("cum", "cum", "r", "AuxP"),
				word("vobis", "vos", "p", "OBJ"), word("cum", "cum", "r", "AuxP"),
				word(".", ".", "u", "AuxK"),
			},
			want: "mecum tecum secum nobiscum vobiscum.",
		},
		"cum stays spaced after other words": {
			tokens: []olaToken{
				word("quo", "qui", "p", "ADV"), word("cum", "cum", "r", "AuxP"),
				word("quibus", "qui", "p", "ADV"), word("cum", "cum", "r", "AuxP"), word(".", ".", "u", "AuxK"),
			},
			want: "quo cum quibus cum.",
		},
		"the conjunction cum stays spaced": {
			tokens: []olaToken{
				word("se", "se", "p", "OBJ"), word("cum", "cum", "c", "AuxC"),
				word("nobis", "nos", "p", "OBJ"), word("cum", "cum", "c", "AuxP"),
				word(".", ".", "u", "AuxK"),
			},
			want: "se cum nobis cum.",
		},
		"matching is case-sensitive": {
			tokens: []olaToken{
				word("minime", "parvus", "d", "ADV"), word("Que", "que", "c", "COORD"),
				word("An", "an", "c", "AuxC"), word("ne", "ne", "c", "AuxY"),
				word("Num", "num", "c", "AuxC"), word("Ne", "ne", "c", "AuxY"), word(".", ".", "u", "AuxK"),
			},
			want: "minime Que An ne Num Ne.",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			conllu, paula := olaFixture([][]olaToken{tt.tokens})
			parsed, err := ParseOlaSource(conllu, paula)
			require.NoError(t, err)
			unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
			require.NoError(t, err)

			t.Run("the enclitic joins or stays spaced", func(t *testing.T) {
				require.Equal(t, tt.want, unit.FullText)
			})
			t.Run("the unit keeps its sentence and token count", func(t *testing.T) {
				require.Len(t, unit.Result.Sentences, 1)
				require.Equal(t, len(tt.tokens), unit.Report.Tokens)
			})
			t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
				surfaces := make([]string, 0, len(tt.tokens))
				lemmas := make([]string, 0, len(tt.tokens))
				for _, token := range tt.tokens {
					surfaces = append(surfaces, token.form)
					lemmas = append(lemmas, token.lemma)
				}
				assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences, surfaces, lemmas)
			})
		})
	}
}

func TestLatinEncliticDoesNotJoinAcrossASentenceBoundary(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{
		{
			{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
			{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
		},
		{
			{form: "que", lemma: "que", pos: "c", feats: "_", relation: "COORD", citation: "1.1a"},
			{form: "proximi", lemma: "propior", pos: "a", feats: "Case=n|Degree=s|Gender=m|Number=p", relation: "PNOM", citation: "1.1a"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.1a"},
		},
	})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	require.Len(t, unit.Result.Sentences, 2)
	assert.Equal(t, "Gallia est.\nque proximi.", unit.FullText, "a sentence-initial enclitic keeps its boundary space")
	assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
		[]string{"Gallia", "est", ".", "que", "proximi", "."},
		[]string{"Gallia", "sum", ".", "que", "propior", "."})
}

// olaQuote is one straight-quote punctuation token.
func olaQuote(form, citation string) olaToken {
	return olaToken{form: form, lemma: form, pos: "u", feats: "_", relation: "AuxG", citation: citation}
}

func TestParseOlaSourcePairsStraightQuotesWithinASentence(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{{
		olaQuote("'", "1.pr.1"),
		{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
		{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
		{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
		olaQuote("'", "1.pr.1"),
		olaQuote("\"", "1.pr.1"),
		{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
		olaQuote("\"", "1.pr.1"),
		{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
	}})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	t.Run("the paired quotes close up around the quotation", func(t *testing.T) {
		require.Equal(t, "'Gallia est omnis' \"diuisa\".", unit.FullText)
	})
	t.Run("the unit keeps its sentence and token count", func(t *testing.T) {
		require.Len(t, unit.Result.Sentences, 1)
		require.Equal(t, 9, unit.Report.Tokens)
	})
	t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
		assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
			[]string{"'", "Gallia", "est", "omnis", "'", "\"", "diuisa", "\"", "."},
			[]string{"'", "Gallia", "sum", "omnis", "'", "\"", "diuido", "\"", "."})
	})
}

func TestParseOlaSourcePairsAStraightQuotationAcrossSentences(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{
		{
			olaQuote("'", "1.pr.1"),
			{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
			{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
			{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
			{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
		},
		{
			{form: "Quarum", lemma: "qui", pos: "p", feats: "Case=g|Gender=f|Number=p", relation: "ATR", citation: "1.1a"},
			{form: "unam", lemma: "unus", pos: "m", feats: "Case=a|Gender=f|Number=s", relation: "ATR_CO", citation: "1.1a"},
			{form: "incolunt", lemma: "incolo", pos: "v", feats: "Mood=i|Number=p|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.1a"},
			{form: "Belgae", lemma: "Belgae", pos: "n", feats: "Case=n|Gender=m|Number=p", relation: "SBJ", citation: "1.1a"},
			{form: "ab", lemma: "ab", pos: "r", feats: "_", relation: "AuxP", citation: "1.1a"},
			{form: "hoste", lemma: "hostis", pos: "n", feats: "Case=b|Gender=m|Number=s|Degree=p", relation: "ADV", citation: "1.1a"},
			{form: ",", lemma: ",", pos: "u", feats: "_", relation: "AuxX", citation: "1.2"},
			{form: "Aquitani", lemma: "Aquitani", pos: "n", feats: "Case=n|Gender=m|Number=p", relation: "SBJ", citation: "1.2"},
			olaQuote("'", "1.2"),
			{form: "?", lemma: "?", pos: "u", feats: "_", relation: "AuxK", citation: "1.2"},
		},
	})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	t.Run("the quotation closes up across the sentence boundary", func(t *testing.T) {
		require.Equal(t, "'Gallia est omnis diuisa.\nQuarum unam incolunt Belgae ab hoste, Aquitani'?", unit.FullText)
	})
	t.Run("the unit keeps its sentences and tokens", func(t *testing.T) {
		require.Len(t, unit.Result.Sentences, 2)
		require.Equal(t, 16, unit.Report.Tokens)
	})
	t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
		assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
			[]string{"'", "Gallia", "est", "omnis", "diuisa", ".", "Quarum", "unam", "incolunt", "Belgae", "ab", "hoste", ",", "Aquitani", "'", "?"},
			[]string{"'", "Gallia", "sum", "omnis", "diuido", ".", "qui", "unus", "incolo", "Belgae", "ab", "hostis", ",", "Aquitani", "'", "?"})
	})
}

func TestParseOlaSourceLeavesAnUnpairedStraightQuoteSpaced(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{{
		olaQuote("'", "1.pr.1"),
		{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
		olaQuote("'", "1.pr.1"),
		{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
		olaQuote("'", "1.pr.1"),
		olaQuote("\"", "1.pr.1"),
		{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
		olaQuote("\"", "1.pr.1"),
		{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
	}})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	t.Run("an odd count keeps today's spacing for every apostrophe", func(t *testing.T) {
		require.Equal(t, `' Gallia ' est ' "omnis".`, unit.FullText)
	})
	t.Run("the unit keeps its sentence and token count", func(t *testing.T) {
		require.Len(t, unit.Result.Sentences, 1)
		require.Equal(t, 9, unit.Report.Tokens)
	})
	t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
		assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
			[]string{"'", "Gallia", "'", "est", "'", "\"", "omnis", "\"", "."},
			[]string{"'", "Gallia", "'", "sum", "'", "\"", "omnis", "\"", "."})
	})
}

func TestOlaStraightQuotePairingIsPerReadingUnit(t *testing.T) {
	conllu, paula := olaFixture([][]olaToken{
		{
			olaQuote("'", "1.pr.1"),
			{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
			{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
			{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
			{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
		},
		{
			olaQuote("'", "1.1a"),
			{form: "Quarum", lemma: "qui", pos: "p", feats: "Case=g|Gender=f|Number=p", relation: "ATR", citation: "1.1a"},
			{form: "unam", lemma: "unus", pos: "m", feats: "Case=a|Gender=f|Number=s", relation: "ATR_CO", citation: "1.1a"},
			{form: "incolunt", lemma: "incolo", pos: "v", feats: "Mood=i|Number=p|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.1a"},
			{form: "Belgae", lemma: "Belgae", pos: "n", feats: "Case=n|Gender=m|Number=p", relation: "SBJ", citation: "1.1a"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.1a"},
		},
		{
			{form: "Aquitani", lemma: "Aquitani", pos: "n", feats: "Case=n|Gender=m|Number=p", relation: "SBJ", citation: "1.2"},
			olaQuote("'", "1.2"),
			olaQuote("\"", "1.2"),
			{form: "hoste", lemma: "hostis", pos: "n", feats: "Case=b|Gender=m|Number=s|Degree=p", relation: "ADV", citation: "1.2"},
			olaQuote("\"", "1.2"),
			{form: "?", lemma: "?", pos: "u", feats: "_", relation: "AuxK", citation: "1.2"},
		},
	})
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)

	first := latinDefinition("1.pr.1")
	first.CitationEnd = "1.pr.1"
	firstUnit, err := parsed.CutUnit(first)
	require.NoError(t, err)
	assert.Equal(t, "' Gallia est omnis diuisa.", firstUnit.FullText, "one apostrophe is unpaired in this unit")
	assert.Equal(t, 6, firstUnit.Report.Tokens)
	assertTokenSurfacesLemmasAndSpans(t, firstUnit.FullText, firstUnit.Result.Sentences,
		[]string{"'", "Gallia", "est", "omnis", "diuisa", "."},
		[]string{"'", "Gallia", "sum", "omnis", "diuido", "."})

	secondUnit, err := parsed.CutUnit(latinDefinition("1.1a"))
	require.NoError(t, err)
	assert.Equal(t, "'Quarum unam incolunt Belgae.\nAquitani' \"hoste\"?", secondUnit.FullText, "the same Work's later apostrophes pair within their own unit")
	assertTokenSurfacesLemmasAndSpans(t, secondUnit.FullText, secondUnit.Result.Sentences,
		[]string{"'", "Quarum", "unam", "incolunt", "Belgae", ".", "Aquitani", "'", "\"", "hoste", "\"", "?"},
		[]string{"'", "qui", "unus", "incolo", "Belgae", ".", "Aquitani", "'", "\"", "hostis", "\"", "?"})
}

func TestLatinUnitOpeningUsesTheUnitsStraightQuoteParity(t *testing.T) {
	paired, pairedPaula := olaFixture([][]olaToken{
		{
			olaQuote("'", "1.pr.1"),
			{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
			{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
			{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
			{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
		},
		{
			{form: "Aquitani", lemma: "Aquitani", pos: "n", feats: "Case=n|Gender=m|Number=p", relation: "SBJ", citation: "1.1a"},
			olaQuote("'", "1.1a"),
			{form: "sunt", lemma: "sum", pos: "v", feats: "Mood=i|Number=p|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.1a"},
			{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.1a"},
		},
	})
	pairedWork, err := ParseOlaSource(paired, pairedPaula)
	require.NoError(t, err)
	summary, err := summarizeDocumentUnit(pairedWork.doc, "1.pr.1", "1.1a")
	require.NoError(t, err)
	t.Run("the Opening pairs with the later sentence's quote", func(t *testing.T) {
		require.Equal(t, "'Gallia est omnis diuisa.", summary.Opening)
	})
	t.Run("the word count covers the whole unit", func(t *testing.T) {
		require.Equal(t, 6, summary.WordCount)
	})

	odd, oddPaula := olaFixture([][]olaToken{{
		olaQuote("'", "1.pr.1"),
		{form: "Gallia", lemma: "Gallia", pos: "n", feats: "Case=n|Gender=f|Number=s", relation: "SBJ", citation: "1.pr.1"},
		{form: "est", lemma: "sum", pos: "v", feats: "Mood=i|Number=s|Person=3|Tense=p|Voice=a", relation: "PRED", citation: "1.pr.1"},
		{form: "omnis", lemma: "omnis", pos: "a", feats: "Case=n|Gender=f|Number=s", relation: "ATR", citation: "1.pr.1"},
		{form: "diuisa", lemma: "diuido", pos: "v", feats: "Case=n|Gender=f|Mood=p|Number=s|Tense=r|Voice=p", relation: "PNOM", citation: "1.pr.1"},
		{form: ".", lemma: ".", pos: "u", feats: "_", relation: "AuxK", citation: "1.pr.1"},
	}})
	oddWork, err := ParseOlaSource(odd, oddPaula)
	require.NoError(t, err)
	oddSummary, err := summarizeDocumentUnit(oddWork.doc, "1.pr.1", "1.pr.1")
	require.NoError(t, err)
	assert.Equal(t, "' Gallia est omnis diuisa.", oddSummary.Opening, "an odd count keeps today's spacing in the Opening")
}

func TestOlaCitationRangeSelectsSentencesByCitationOrder(t *testing.T) {
	conllu, paula := olaFixture(latinSentences())
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)

	unit, err := parsed.CutUnit(latinDefinition("1.1a"))
	require.NoError(t, err)
	require.Len(t, unit.Result.Sentences, 1, "the preface precedes chapter 1, so it is outside 1.1a-1.2")
}

func TestOlaSourceRefusesBadInput(t *testing.T) {
	conllu, paula := olaFixture(latinSentences())
	tests := map[string]struct{ conllu, paula []byte }{
		"token without a Citation": {conllu, []byte(strings.Replace(string(paula), `#t_3"`, `#t_999"`, 1))},
		"leading-zero Citation":    {conllu, []byte(strings.Replace(string(paula), `value="1.pr.1"`, `value="01.pr.1"`, 1))},
		"unknown named section":    {conllu, []byte(strings.Replace(string(paula), `value="1.pr.1"`, `value="1.zz.1"`, 1))},
		"empty Citation layer":     {conllu, []byte(`<paula><featList></featList></paula>`)},
		"broken XML":               {conllu, []byte(`<paula><featList>`)},
		"short token line":         {[]byte("# absolute_id = 0\n1\tx\n"), paula},
		"unknown feature":          {[]byte(strings.Replace(string(conllu), "Case=n|Gender=f|Number=s", "Case=n|Zodiac=f", 1)), paula},
		"no sentences":             {[]byte("# only a comment\n"), paula},
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseOlaSource(input.conllu, input.paula)
			var refusal *classical.PreparationError
			require.ErrorAs(t, err, &refusal)
			assert.Equal(t, domain.BookPreparationCodeSourceMalformed, refusal.Code)
		})
	}
}

func TestOlaSourceRefusesUnknownPartOfSpeech(t *testing.T) {
	sentences := latinSentences()
	sentences[0][0].pos = "q"
	conllu, paula := olaFixture(sentences)
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	_, err = parsed.CutUnit(latinDefinition("1.pr.1"))
	var refusal *classical.PreparationError
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, domain.BookPreparationCodeSourceUnknownPOS, refusal.Code)
}

func TestOlaDocumentRefusesAGreekDefinition(t *testing.T) {
	conllu, paula := olaFixture(latinSentences())
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	definition := latinDefinition("1.pr.1")
	definition.Language = classical.Language
	_, err = parsed.CutUnit(definition)
	require.Error(t, err)
}

func TestLatinHelpersLeaveGreekRulesAlone(t *testing.T) {
	headword, discriminator := latinDialect.decodeLemma("et1")
	assert.Equal(t, "et", headword)
	assert.Empty(t, discriminator)
	headword, _ = latinDialect.decodeLemma("rex1")
	assert.Equal(t, "rex", headword)
	headword, _ = latinDialect.decodeLemma("rex12")
	assert.Equal(t, "rex1", headword, "only one trailing digit is stripped")
	headword, discriminator = greekDialect.decodeLemma("λόγος2")
	assert.Equal(t, "λόγος", headword)
	assert.Equal(t, "morpheus:2", discriminator)
	assert.False(t, latinDialect.spaceBetween(sourceToken{}, sourceToken{surface: "?"}, unitSpacing{}))
	assert.True(t, greekDialect.spaceBetween(sourceToken{}, sourceToken{surface: "?"}, unitSpacing{}), "a Latin question mark is not Greek punctuation")
	assert.False(t, greekDialect.spaceBetween(sourceToken{}, sourceToken{surface: ";"}, unitSpacing{}))
}

// underscoredSentences is latinSentences with OLA's PAULA spelling of a
// multi-level Citation: components joined by underscores (1_1_1).
func underscoredSentences() [][]olaToken {
	sentences := latinSentences()
	for _, sentence := range sentences {
		for index := range sentence {
			sentence[index].citation = strings.ReplaceAll(sentence[index].citation, ".", "_")
		}
	}
	return sentences
}

func TestOlaSourceReadsUnderscoredCitationsAsDotted(t *testing.T) {
	conllu, paula := olaFixture(underscoredSentences())
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.1a"))
	require.NoError(t, err)
	require.Len(t, unit.Result.Sentences, 1, "underscored Citations order and cut as their dotted form")

	source, err := ParseLatinManifestSource(conllu, paula)
	require.NoError(t, err)
	evidence, err := source.LatinEvidence()
	require.NoError(t, err)
	assert.Equal(t, [][]string{{"1.pr.1"}, {"1.1a", "1.2"}}, evidence.SentenceCitations)

	scan, err := ScanLatinWork(conllu, paula)
	require.NoError(t, err)
	assert.Zero(t, scan.Uncited)
	assert.Zero(t, scan.Backwards)
}

func TestOlaSourceRefusesMalformedUnderscoredCitations(t *testing.T) {
	conllu, paula := olaFixture(underscoredSentences())
	for name, value := range map[string]string{
		"mixed separators": "1_pr.1",
		"empty component":  "1__1",
		"trailing":         "1_pr_",
		"leading zero":     "01_pr_1",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseOlaSource(conllu, []byte(strings.Replace(string(paula), `value="1_pr_1"`, `value="`+value+`"`, 1)))
			var refusal *classical.PreparationError
			require.ErrorAs(t, err, &refusal)
			assert.Equal(t, domain.BookPreparationCodeSourceMalformed, refusal.Code)
		})
	}
}
