package idiom

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenSyntax is the analyzed syntax a matching-rule table sets on a test
// token.
type tokenSyntax struct {
	upos       string
	dependency string
	head       uint32
}

func testToken(ordinal int, surface, lemma string, syntax ...tokenSyntax) Token {
	token := Token{Ordinal: ordinal, Surface: surface, CanonicalLemma: lemma}
	if len(syntax) > 0 {
		token.UPOS = domain.UPOS(syntax[0].upos)
		token.Dependency = syntax[0].dependency
		token.Head = syntax[0].head
	}
	return token
}

func testEntry(headword string, words ...string) Entry {
	return Entry{
		Language: "it",
		Headword: headword,
		UPOS:     "ADJ",
		Words:    words,
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
}

type wantCandidate struct {
	headword string
	matched  []int
}

func TestMatchUnanchoredMatchesHeadwordsAndResolvesOverlaps(t *testing.T) {
	inGamba := testEntry("in gamba", "in", "gamba")
	ragazzoInGamba := testEntry("ragazzo in gamba", "ragazzo", "in", "gamba")
	gambaIn := testEntry("gamba in", "gamba", "in")
	ab := testEntry("a b", "a", "b")
	bc := testEntry("b c", "b", "c")

	tests := []struct {
		name    string
		tokens  []Token
		entries []Entry
		want    []wantCandidate
	}{
		{
			name:    "contiguous",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")},
			entries: []Entry{inGamba},
			want: []wantCandidate{
				{headword: "in gamba", matched: []int{0, 1}},
			},
		},
		{
			name: "gap within the bound",
			tokens: []Token{
				testToken(0, "in", "in"),
				testToken(1, "un", "un"),
				testToken(2, "ragazzo", "ragazzo"),
				testToken(3, "gamba", "gamba"),
			},
			entries: []Entry{inGamba},
			want: []wantCandidate{
				{headword: "in gamba", matched: []int{0, 3}},
			},
		},
		{
			name: "gap over the bound",
			tokens: []Token{
				testToken(0, "in", "in"),
				testToken(1, "un", "un"),
				testToken(2, "bel", "bel"),
				testToken(3, "ragazzo", "ragazzo"),
				testToken(4, "gamba", "gamba"),
			},
			entries: []Entry{inGamba},
			want:    nil,
		},
		{
			name:    "wrong order",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")},
			entries: []Entry{gambaIn},
			want:    nil,
		},
		{
			name: "lemma matches an inflected surface",
			tokens: []Token{
				testToken(0, "In", "in"),
				testToken(1, "gambe", "gamba"),
			},
			entries: []Entry{inGamba},
			want: []wantCandidate{
				{headword: "in gamba", matched: []int{0, 1}},
			},
		},
		{
			name: "case-folded surface matches",
			tokens: []Token{
				testToken(0, "IN", "in"),
				testToken(1, "GAMBA", "gamba"),
			},
			entries: []Entry{inGamba},
			want: []wantCandidate{
				{headword: "in gamba", matched: []int{0, 1}},
			},
		},
		{
			name: "decomposed surface matches its composed entry word",
			tokens: []Token{
				testToken(0, "perche\u0301", ""),
				testToken(1, "no", "no"),
			},
			entries: []Entry{testEntry("perché no", "perché", "no")},
			want: []wantCandidate{
				{headword: "perché no", matched: []int{0, 1}},
			},
		},
		{
			name: "overlap goes to the longest headword",
			tokens: []Token{
				testToken(0, "un", "un"),
				testToken(1, "ragazzo", "ragazzo"),
				testToken(2, "in", "in"),
				testToken(3, "gamba", "gamba"),
			},
			entries: []Entry{inGamba, ragazzoInGamba},
			want: []wantCandidate{
				{headword: "ragazzo in gamba", matched: []int{1, 2, 3}},
			},
		},
		{
			name: "overlap tie goes to the earliest position",
			tokens: []Token{
				testToken(0, "a", "a"),
				testToken(1, "b", "b"),
				testToken(2, "c", "c"),
			},
			entries: []Entry{bc, ab},
			want: []wantCandidate{
				{headword: "a b", matched: []int{0, 1}},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := MatchUnanchored(DefaultParameters(), test.tokens, test.entries)

			require.Len(t, got, len(test.want))
			for index, want := range test.want {
				assert.Equal(t, want.headword, got[index].Entry.Headword)
				assert.Equal(t, want.matched, got[index].MatchedTokenOrdinals)
			}
		})
	}
}

func TestMatchUnanchoredRecordsProvenanceForInGamba(t *testing.T) {
	tokens := []Token{
		testToken(0, "È", "è"),
		testToken(1, "un", "un"),
		testToken(2, "ragazzo", "ragazzo"),
		testToken(3, "in", "in"),
		testToken(4, "gamba", "gamba"),
	}

	got := MatchUnanchored(DefaultParameters(), tokens, []Entry{testEntry("in gamba", "in", "gamba")})

	require.Len(t, got, 1, "È un ragazzo in gamba. yields one candidate")
	assert.Equal(t, []int{3, 4}, got[0].MatchedTokenOrdinals)
	assert.Equal(t, MatcherVersion, got[0].Provenance.MatcherVersion)
	assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
	assert.Equal(t, "wiktionary", got[0].Provenance.Source)
	assert.Equal(t, "fixture-v1", got[0].Provenance.Version)
}

func TestMatchUnanchoredKeepsTheReviewedRulesForItalianAndGreek(t *testing.T) {
	tokens := []Token{
		testToken(0, "in", "in", tokenSyntax{upos: "ADP", dependency: "case", head: 1}),
		testToken(1, "gamba", "gamba", tokenSyntax{upos: "NOUN", dependency: "root", head: 1}),
	}
	entry := testEntry("in gamba", "in", "gamba")

	for _, language := range []string{"it", "el"} {
		t.Run(language, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage(language), tokens, []Entry{entry})

			require.Len(t, got, 1)
			assert.Equal(t, MatcherVersion, got[0].Provenance.MatcherVersion)
			assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
		})
	}
}

func TestMatchUnanchoredFoldsAGreekTypographicApostrophe(t *testing.T) {
	tokens := []Token{
		testToken(0, "σχωρέσ\u2019", "σχωρέσ\u2019", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		testToken(1, "την", "την", tokenSyntax{upos: "PRON", dependency: "obj", head: 0}),
	}
	entry := Entry{
		Language: "el",
		Headword: "σχωρέσ' την",
		Words:    []string{"σχωρέσ'", "την"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}

	got := MatchUnanchored(ParametersForLanguage("el"), tokens, []Entry{entry})

	require.Len(t, got, 1, "the ASCII elision in the derived headword matches the source's U+2019")
	assert.Equal(t, []int{0, 1}, got[0].MatchedTokenOrdinals)

	// The Greek fold is scoped: an Italian entry cannot match through it.
	italian := Entry{
		Language: "it",
		Headword: "σχωρέσ' την",
		Words:    []string{"σχωρέσ'", "την"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	assert.Empty(t, MatchUnanchored(ParametersForLanguage("it"), tokens, []Entry{italian}))
}

func TestMatchUnanchoredRecordsTheFrenchMatcherVersion(t *testing.T) {
	tokens := []Token{
		testToken(0, "d'", "d'", tokenSyntax{upos: "ADP", dependency: "case", head: 1}),
		testToken(1, "accord", "accord", tokenSyntax{upos: "NOUN", dependency: "root", head: 1}),
	}
	entry := Entry{
		Language: "fr",
		Headword: "d'accord",
		UPOS:     "ADV",
		Words:    []string{"d'", "accord"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}

	got := MatchUnanchored(ParametersForLanguage("fr"), tokens, []Entry{entry})

	require.Len(t, got, 1)
	assert.Equal(t, FrenchMatcherVersion, got[0].Provenance.MatcherVersion)
	assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
}

func TestMatchUnanchoredCountsAFrenchHeadwordByItsAnalyzedWords(t *testing.T) {
	// The derivation normalises a French headword to the analysis's words, so
	// the bound counts those: *d'accord* is two analyzed words, and *au fur et
	// à mesure* is five written words but six analyzed ones because *au*
	// expands to *à* *le*.
	daccordTokens := []Token{
		testToken(0, "d'", "d'", tokenSyntax{upos: "ADP", dependency: "case", head: 1}),
		testToken(1, "accord", "accord", tokenSyntax{upos: "NOUN", dependency: "root", head: 1}),
	}
	daccord := Entry{
		Language: "fr",
		Headword: "d'accord",
		UPOS:     "ADV",
		Words:    []string{"d'", "accord"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	got := MatchUnanchored(DefaultParameters(), daccordTokens, []Entry{daccord})
	require.Len(t, got, 1, "a one-written-word French headword with two analyzed words matches")

	furTokens := []Token{
		testToken(0, "à", "à", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(1, "le", "le", tokenSyntax{upos: "DET", dependency: "det", head: 2}),
		testToken(2, "fur", "fur", tokenSyntax{upos: "ADJ", dependency: "amod", head: 4}),
		testToken(3, "et", "et", tokenSyntax{upos: "CCONJ", dependency: "cc", head: 4}),
		testToken(4, "à", "à", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(5, "mesure", "mesure", tokenSyntax{upos: "NOUN", dependency: "obl", head: 5}),
	}
	fur := Entry{
		Language: "fr",
		Headword: "au fur et à mesure",
		UPOS:     "ADV",
		Words:    []string{"à", "le", "fur", "et", "à", "mesure"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	got = MatchUnanchored(DefaultParameters(), furTokens, []Entry{fur})
	require.Len(t, got, 1, "a five-written-word French headword with six analyzed words matches")

	// The maximum counts written words, so a heavily elided four-word headword
	// keeps matching even though it expands to seven analyzed ones.
	lArgent := Entry{
		Language: "fr",
		Headword: "l'argent n'a pas d'odeur",
		UPOS:     "ADV",
		Words:    []string{"l'", "argent", "n'", "a", "pas", "d'", "odeur"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	lArgentTokens := []Token{
		testToken(0, "l'", "l'", tokenSyntax{upos: "DET", dependency: "det", head: 1}),
		testToken(1, "argent", "argent", tokenSyntax{upos: "NOUN", dependency: "root", head: 1}),
		testToken(2, "n'", "n'", tokenSyntax{upos: "ADV", dependency: "advmod", head: 3}),
		testToken(3, "a", "avoir", tokenSyntax{upos: "VERB", dependency: "dep", head: 1}),
		testToken(4, "pas", "pas", tokenSyntax{upos: "ADV", dependency: "advmod", head: 3}),
		testToken(5, "d'", "d'", tokenSyntax{upos: "ADP", dependency: "case", head: 6}),
		testToken(6, "odeur", "odeur", tokenSyntax{upos: "NOUN", dependency: "dep", head: 1}),
	}
	got = MatchUnanchored(DefaultParameters(), lArgentTokens, []Entry{lArgent})
	require.Len(t, got, 1, "a four-written-word French headword keeps matching")

	// A six-written-word French headword stays out: the maximum is five.
	sixWritten := Entry{
		Language: "fr",
		Headword: "a b c d e f",
		UPOS:     "ADV",
		Words:    []string{"a", "b", "c", "d", "e", "f"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	assert.Empty(t, MatchUnanchored(DefaultParameters(), letterTokens(6), []Entry{sixWritten}))

	// The German bound is unchanged: five written headword words stay out.
	german := Entry{
		Language: "de",
		Headword: "a b c d e",
		UPOS:     "ADV",
		Words:    []string{"a", "b", "c", "d", "e"},
		Source:   "wiktionary",
		Version:  "fixture-v1",
	}
	assert.Empty(t, MatchUnanchored(DefaultParameters(), letterTokens(5), []Entry{german}))
}

func letterTokens(count int) []Token {
	tokens := make([]Token, count)
	for index := range tokens {
		surface := string(rune('a' + index))
		tokens[index] = testToken(index, surface, surface, tokenSyntax{upos: "X", dependency: "dep", head: 0})
	}
	return tokens
}

func TestMatchUnanchoredUsesTheGermanRulesForGerman(t *testing.T) {
	tokens := []Token{
		testToken(0, "vor", "vor", tokenSyntax{upos: "ADP", dependency: "case", head: 1}),
		testToken(1, "allem", "allem", tokenSyntax{upos: "PRON", dependency: "root", head: 1}),
	}
	entry := testEntry("vor allem", "vor", "allem")
	entry.Language = "de"
	entry.UPOS = "ADV"

	got := MatchUnanchored(ParametersForLanguage("de"), tokens, []Entry{entry})

	require.Len(t, got, 1, "a German non-verb headword keeps ordered matching")
	assert.Equal(t, []int{0, 1}, got[0].MatchedTokenOrdinals)
	assert.Equal(t, GermanMatcherVersion, got[0].Provenance.MatcherVersion)
	assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
}

// germanVerbEntry is a German verb headword whose last word is its verb.
func germanVerbEntry(headword string, words ...string) Entry {
	return Entry{Language: "de", Headword: headword, UPOS: "VERB", Words: words, Source: "wiktionary", Version: "fixture-v1"}
}

// withPlaceholders marks positions in a headword as Idiom placeholders, as the
// derivation records them.
func withPlaceholders(entry Entry, positions ...int) Entry {
	entry.Placeholders = positions
	return entry
}

func TestMatchUnanchoredMatchesGermanVerbIdiomsThroughTheVerbsDependents(t *testing.T) {
	// Er gab den Löffel ab. The analyzer gives the finite separable verb its
	// whole lemma; the particle is a component of it, not a headword word.
	verbSecond := []Token{
		testToken(0, "Er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "gab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 3}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
		testToken(4, "ab", "ab", tokenSyntax{upos: "ADV", dependency: "compound:prt", head: 1}),
	}
	verbFinal := []Token{
		testToken(0, "weil", "weil", tokenSyntax{upos: "SCONJ", dependency: "mark", head: 4}),
		testToken(1, "er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 4}),
		testToken(2, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 3}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 4}),
		testToken(4, "abgab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 4}),
	}
	perfect := []Token{
		testToken(0, "Er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "hat", "haben", tokenSyntax{upos: "AUX", dependency: "aux", head: 4}),
		testToken(2, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 3}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 4}),
		testToken(4, "abgegeben", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 4}),
	}
	modal := []Token{
		testToken(0, "Er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "wollte", "wollen", tokenSyntax{upos: "AUX", dependency: "root", head: 1}),
		testToken(2, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 3}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 5}),
		testToken(4, "nicht", "nicht", tokenSyntax{upos: "PART", dependency: "advmod", head: 5}),
		testToken(5, "abgeben", "abgeben", tokenSyntax{upos: "VERB", dependency: "xcomp", head: 1}),
	}
	// Er stattete ihr einen Besuch ab: the particle is split from abstatten,
	// and einen is a placeholder the sentence fills.
	separable := []Token{
		testToken(0, "Er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "stattete", "abstatten", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "ihr", "ihr", tokenSyntax{upos: "PRON", dependency: "iobj", head: 1}),
		testToken(3, "einen", "ein", tokenSyntax{upos: "DET", dependency: "det", head: 4}),
		testToken(4, "Besuch", "besuch", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
		testToken(5, "ab", "ab", tokenSyntax{upos: "ADV", dependency: "compound:prt", head: 1}),
	}
	// Sie fiel ihm in den Rücken: ihm fills jemandem, so the placeholder is
	// not one of the matched words.
	filledPlaceholder := []Token{
		testToken(0, "Sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "fiel", "fallen", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "ihm", "ihm", tokenSyntax{upos: "PRON", dependency: "iobj", head: 1}),
		testToken(3, "in", "in", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(4, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 5}),
		testToken(5, "Rücken", "rücken", tokenSyntax{upos: "NOUN", dependency: "obl", head: 1}),
	}
	// The sentence leaves the placeholder out entirely.
	omittedPlaceholder := []Token{
		testToken(0, "Sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "fiel", "fallen", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "in", "in", tokenSyntax{upos: "ADP", dependency: "case", head: 4}),
		testToken(3, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 4}),
		testToken(4, "Rücken", "rücken", tokenSyntax{upos: "NOUN", dependency: "obl", head: 1}),
	}
	// The sentence uses the placeholder word itself, which must not be the
	// token that makes the headword match.
	literalPlaceholder := []Token{
		testToken(0, "Sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "fiel", "fallen", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "jemandem", "jemandem", tokenSyntax{upos: "PRON", dependency: "iobj", head: 1}),
		testToken(3, "in", "in", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(4, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 5}),
		testToken(5, "Rücken", "rücken", tokenSyntax{upos: "NOUN", dependency: "obl", head: 1}),
	}
	// Sie nimmt ihn auf den Arm: ihn fills jemanden in a five-word headword.
	armPlaceholder := []Token{
		testToken(0, "Sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "nimmt", "nehmen", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "ihn", "ihn", tokenSyntax{upos: "PRON", dependency: "obj", head: 1}),
		testToken(3, "auf", "auf", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(4, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 5}),
		testToken(5, "Arm", "arm", tokenSyntax{upos: "NOUN", dependency: "obl", head: 1}),
	}
	// The second clause's verb is a dependent of the first. Its object must not
	// combine with the first clause's abgeben.
	crossClause := []Token{
		testToken(0, "Er", "er", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "gab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 3}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
		testToken(4, "ab", "ab", tokenSyntax{upos: "ADV", dependency: "compound:prt", head: 1}),
		testToken(5, "weil", "weil", tokenSyntax{upos: "SCONJ", dependency: "mark", head: 6}),
		testToken(6, "sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 7}),
		testToken(7, "abstattete", "abstatten", tokenSyntax{upos: "VERB", dependency: "advcl:weil", head: 1}),
		testToken(8, "den", "der", tokenSyntax{upos: "DET", dependency: "det", head: 9}),
		testToken(9, "Besuch", "besuch", tokenSyntax{upos: "NOUN", dependency: "obj", head: 7}),
	}
	// The second clause's auxiliary heads its own clause; a word depending on
	// it must not reach the first clause's verb through it.
	auxClauseHead := []Token{
		testToken(0, "gibt", "geben", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		testToken(1, "das", "der", tokenSyntax{upos: "DET", dependency: "det", head: 2}),
		testToken(2, "Buch", "buch", tokenSyntax{upos: "NOUN", dependency: "obj", head: 0}),
		testToken(3, "weil", "weil", tokenSyntax{upos: "SCONJ", dependency: "mark", head: 6}),
		testToken(4, "sie", "sie", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 6}),
		testToken(5, "es", "es", tokenSyntax{upos: "PRON", dependency: "obj", head: 6}),
		testToken(6, "kann", "können", tokenSyntax{upos: "AUX", dependency: "advcl:weil", head: 0}),
	}
	// An open clausal complement heads its own clause; its object must not
	// reach the main clause's verb through the xcomp verb.
	xcompClause := []Token{
		testToken(0, "gibt", "geben", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		testToken(1, "zu", "zu", tokenSyntax{upos: "PART", dependency: "mark", head: 2}),
		testToken(2, "verstehen", "verstehen", tokenSyntax{upos: "VERB", dependency: "xcomp", head: 0}),
		testToken(3, "das", "der", tokenSyntax{upos: "DET", dependency: "det", head: 4}),
		testToken(4, "Buch", "buch", tokenSyntax{upos: "NOUN", dependency: "obj", head: 2}),
	}
	// An excluded occurrence carries no surface form or head of its own; a
	// word whose head is the excluded token must not fall through to ordinal 0
	// (the verb) as a false edge.
	excludedHead := []Token{
		testToken(0, "gab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		{Ordinal: 1},
		testToken(2, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
	}
	// A word three head hops from the verb matches; a fourth does not.
	threeSteps := []Token{
		testToken(0, "gab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		testToken(1, "a", "a", tokenSyntax{upos: "NOUN", dependency: "dep", head: 0}),
		testToken(2, "b", "b", tokenSyntax{upos: "NOUN", dependency: "dep", head: 1}),
		testToken(3, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "dep", head: 2}),
	}
	fourSteps := []Token{
		testToken(0, "gab", "abgeben", tokenSyntax{upos: "VERB", dependency: "root", head: 0}),
		testToken(1, "a", "a", tokenSyntax{upos: "NOUN", dependency: "dep", head: 0}),
		testToken(2, "b", "b", tokenSyntax{upos: "NOUN", dependency: "dep", head: 1}),
		testToken(3, "c", "c", tokenSyntax{upos: "NOUN", dependency: "dep", head: 2}),
		testToken(4, "Löffel", "löffel", tokenSyntax{upos: "NOUN", dependency: "dep", head: 3}),
	}
	// A pooled headword keeps the rule: poolEntries joins its parts of speech.
	pooledVerb := germanVerbEntry("den Löffel abgeben", "den", "löffel", "abgeben")
	pooledVerb.UPOS = "NOUN+VERB"

	tests := []struct {
		name    string
		tokens  []Token
		entries []Entry
		want    []wantCandidate
	}{
		{
			name:    "verb-second",
			tokens:  verbSecond,
			entries: []Entry{germanVerbEntry("den Löffel abgeben", "den", "löffel", "abgeben")},
			want:    []wantCandidate{{headword: "den Löffel abgeben", matched: []int{1, 2, 3}}},
		},
		{
			name:    "verb-final",
			tokens:  verbFinal,
			entries: []Entry{germanVerbEntry("den Löffel abgeben", "den", "löffel", "abgeben")},
			want:    []wantCandidate{{headword: "den Löffel abgeben", matched: []int{2, 3, 4}}},
		},
		{
			name:    "perfect",
			tokens:  perfect,
			entries: []Entry{germanVerbEntry("den Löffel abgeben", "den", "löffel", "abgeben")},
			want:    []wantCandidate{{headword: "den Löffel abgeben", matched: []int{2, 3, 4}}},
		},
		{
			name:    "modal",
			tokens:  modal,
			entries: []Entry{germanVerbEntry("den Löffel abgeben", "den", "löffel", "abgeben")},
			want:    []wantCandidate{{headword: "den Löffel abgeben", matched: []int{2, 3, 5}}},
		},
		{
			name:    "separable verb with a reordered object",
			tokens:  separable,
			entries: []Entry{withPlaceholders(germanVerbEntry("einen Besuch abstatten", "einen", "besuch", "abstatten"), 0)},
			want:    []wantCandidate{{headword: "einen Besuch abstatten", matched: []int{1, 4}}},
		},
		{
			name:    "a filled placeholder is not a matched word",
			tokens:  filledPlaceholder,
			entries: []Entry{withPlaceholders(germanVerbEntry("jemandem in den Rücken fallen", "jemandem", "in", "den", "rücken", "fallen"), 0)},
			want:    []wantCandidate{{headword: "jemandem in den Rücken fallen", matched: []int{1, 3, 4, 5}}},
		},
		{
			name:    "an omitted placeholder does not block a match",
			tokens:  omittedPlaceholder,
			entries: []Entry{withPlaceholders(germanVerbEntry("jemandem in den Rücken fallen", "jemandem", "in", "den", "rücken", "fallen"), 0)},
			want:    []wantCandidate{{headword: "jemandem in den Rücken fallen", matched: []int{1, 2, 3, 4}}},
		},
		{
			name:    "the placeholder word itself never matches",
			tokens:  literalPlaceholder,
			entries: []Entry{withPlaceholders(germanVerbEntry("jemandem in den Rücken fallen", "jemandem", "in", "den", "rücken", "fallen"), 0)},
			want:    []wantCandidate{{headword: "jemandem in den Rücken fallen", matched: []int{1, 3, 4, 5}}},
		},
		{
			name:    "a five-word headword with a placeholder is inside the bound",
			tokens:  armPlaceholder,
			entries: []Entry{withPlaceholders(germanVerbEntry("jemanden auf den Arm nehmen", "jemanden", "auf", "den", "arm", "nehmen"), 0)},
			want:    []wantCandidate{{headword: "jemanden auf den Arm nehmen", matched: []int{1, 3, 4, 5}}},
		},
		{
			name:    "cross-clause words never form a candidate",
			tokens:  crossClause,
			entries: []Entry{germanVerbEntry("den Besuch abgeben", "den", "besuch", "abgeben")},
		},
		{
			name:    "a clause-heading auxiliary stops the head walk",
			tokens:  auxClauseHead,
			entries: []Entry{germanVerbEntry("es geben", "es", "geben")},
		},
		{
			name:    "an xcomp verb stops the head walk",
			tokens:  xcompClause,
			entries: []Entry{germanVerbEntry("Buch geben", "buch", "geben")},
		},
		{
			name:    "an excluded token breaks the head chain",
			tokens:  excludedHead,
			entries: []Entry{germanVerbEntry("Löffel abgeben", "löffel", "abgeben")},
		},
		{
			name:    "a word three head steps from the verb matches",
			tokens:  threeSteps,
			entries: []Entry{germanVerbEntry("löffel abgeben", "löffel", "abgeben")},
			want:    []wantCandidate{{headword: "löffel abgeben", matched: []int{0, 3}}},
		},
		{
			name:    "a word four head steps from the verb does not",
			tokens:  fourSteps,
			entries: []Entry{germanVerbEntry("löffel abgeben", "löffel", "abgeben")},
		},
		{
			name:    "a pooled headword that includes VERB keeps the verb rule",
			tokens:  verbSecond,
			entries: []Entry{pooledVerb},
			want:    []wantCandidate{{headword: "den Löffel abgeben", matched: []int{1, 2, 3}}},
		},
		{
			name:    "matched ordinals are in sentence order, not headword order",
			tokens:  verbSecond,
			entries: []Entry{germanVerbEntry("Löffel den abgeben", "löffel", "den", "abgeben")},
			want:    []wantCandidate{{headword: "Löffel den abgeben", matched: []int{1, 2, 3}}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage("de"), test.tokens, test.entries)

			require.Len(t, got, len(test.want))
			for index, want := range test.want {
				assert.Equal(t, want.headword, got[index].Entry.Headword)
				assert.Equal(t, want.matched, got[index].MatchedTokenOrdinals)
				assert.Equal(t, GermanMatcherVersion, got[index].Provenance.MatcherVersion)
				assert.Equal(t, DefaultGapBound, got[index].Provenance.GapBound)
			}
		})
	}
}

func TestMatchUnanchoredIgnoresEntriesOutsideTheTwoToFourWordBound(t *testing.T) {
	tokens := []Token{testToken(0, "a", "a"), testToken(1, "b", "b")}

	t.Run("too few words", func(t *testing.T) {
		assert.Empty(t, MatchUnanchored(DefaultParameters(), tokens, []Entry{testEntry("a", "a")}))
	})

	t.Run("too many words", func(t *testing.T) {
		assert.Empty(t, MatchUnanchored(DefaultParameters(), tokens, []Entry{testEntry("a b c d e", "a", "b", "c", "d", "e")}))
	})

	t.Run("a German placeholder does not count", func(t *testing.T) {
		entry := withPlaceholders(Entry{Language: "de", Headword: "a b jemanden", UPOS: "ADV", Words: []string{"a", "b", "jemanden"}, Source: "test", Version: "1"}, 2)
		assert.NotEmpty(t, MatchUnanchored(DefaultParameters(), tokens, []Entry{entry}))
	})

	t.Run("five German matching words are too many", func(t *testing.T) {
		entry := Entry{Language: "de", Headword: "a b c d e", UPOS: "ADV", Words: []string{"a", "b", "c", "d", "e"}, Source: "test", Version: "1"}
		assert.Empty(t, MatchUnanchored(DefaultParameters(), tokens, []Entry{entry}))
	})
}

func TestMatchUnanchoredCountsHeadwordWordsNotAnalyzedTokens(t *testing.T) {
	// An Italian contraction is one headword word but two analyzed tokens, so
	// a four-word headword may carry a five-word token list (spec #3872).
	t.Run("an expanded contraction stays inside the bound", func(t *testing.T) {
		cases := []struct {
			name     string
			headword string
			words    []string
			tokens   []Token
			matched  []int
		}{
			{
				name:     "in bocca al lupo",
				headword: "in bocca al lupo",
				words:    []string{"in", "bocca", "a", "il", "lupo"},
				tokens: []Token{
					testToken(0, "In", "in"),
					testToken(1, "bocca", "bocca"),
					testToken(2, "a", "a"),
					testToken(3, "il", "il"),
					testToken(4, "lupo", "lupo"),
				},
				matched: []int{0, 1, 2, 3, 4},
			},
			{
				name:     "per amor del cielo",
				headword: "per amor del cielo",
				words:    []string{"per", "amore", "di", "il", "cielo"},
				tokens: []Token{
					testToken(0, "Per", "per"),
					testToken(1, "amor", "amore"),
					testToken(2, "di", "di"),
					testToken(3, "il", "il"),
					testToken(4, "cielo", "cielo"),
				},
				matched: []int{0, 1, 2, 3, 4},
			},
			{
				name:     "voler dire",
				headword: "voler dire",
				words:    []string{"volere", "dire"},
				tokens: []Token{
					testToken(0, "Cosa", "cosa"),
					testToken(1, "vuol", "volere"),
					testToken(2, "dire", "dire"),
				},
				matched: []int{1, 2},
			},
			{
				name:     "essere d'accordo",
				headword: "essere d'accordo",
				words:    []string{"essere", "d'", "accordo"},
				tokens: []Token{
					testToken(0, "Siamo", "essere"),
					testToken(1, "d'", "di"),
					testToken(2, "accordo", "accordo"),
				},
				matched: []int{0, 1, 2},
			},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				entry := Entry{
					Language: "it",
					Headword: testCase.headword,
					UPOS:     "INTJ",
					Words:    testCase.words,
					Source:   "wiktionary",
					Version:  "fixture-v1",
				}

				got := MatchUnanchored(ParametersForLanguage("it"), testCase.tokens, []Entry{entry})

				require.Len(t, got, 1)
				assert.Equal(t, testCase.matched, got[0].MatchedTokenOrdinals)
			})
		}
	})

	t.Run("a headword longer than four words is still too many", func(t *testing.T) {
		tokens := []Token{
			testToken(0, "a", "a"),
			testToken(1, "b", "b"),
		}
		entry := Entry{
			Language: "it",
			Headword: "a b c d e",
			UPOS:     "ADV",
			Words:    []string{"a", "b", "c", "d", "e"},
			Source:   "test",
			Version:  "1",
		}

		assert.Empty(t, MatchUnanchored(ParametersForLanguage("it"), tokens, []Entry{entry}))
	})
}

func TestMatchUnanchoredZeroParametersUseTheReviewedDefaults(t *testing.T) {
	tokens := []Token{
		testToken(0, "in", "in"),
		testToken(1, "un", "un"),
		testToken(2, "ragazzo", "ragazzo"),
		testToken(3, "gamba", "gamba"),
	}

	got := MatchUnanchored(Parameters{}, tokens, []Entry{testEntry("in gamba", "in", "gamba")})

	require.Len(t, got, 1)
	assert.Equal(t, MatcherVersion, got[0].Provenance.MatcherVersion)
	assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
	assert.Equal(t, []int{0, 3}, got[0].MatchedTokenOrdinals)
}

func TestMatchUnanchoredNegativeGapBoundClampsToContiguous(t *testing.T) {
	parameters := Parameters{Version: "test", GapBound: -1}
	entry := testEntry("in gamba", "in", "gamba")

	t.Run("a separated pair is outside the clamped bound", func(t *testing.T) {
		tokens := []Token{
			testToken(0, "in", "in"),
			testToken(1, "un", "un"),
			testToken(2, "gamba", "gamba"),
		}

		got := MatchUnanchored(parameters, tokens, []Entry{entry})

		assert.Empty(t, got)
		assert.Equal(t, -1, parameters.GapBound, "the caller's parameters are not mutated")
	})

	t.Run("a contiguous pair still matches", func(t *testing.T) {
		tokens := []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")}

		got := MatchUnanchored(parameters, tokens, []Entry{entry})

		require.Len(t, got, 1)
	})
}

func TestMatchUnanchoredDeduplicatesEntries(t *testing.T) {
	tokens := []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")}
	entry := testEntry("in gamba", "in", "gamba")

	got := MatchUnanchored(DefaultParameters(), tokens, []Entry{entry, entry})

	require.Len(t, got, 1)
}

func TestMatchUnanchoredPoolsTheSensesOfEveryPartOfSpeechForOneHeadword(t *testing.T) {
	// Wiktionary lists di fronte as an adjective ("front, fore") and an adverb
	// ("opposite", "in front of"). Card 4 of the 2026-11-08 Italian review was
	// offered only the adjective's senses and glossed "front".
	tokens := []Token{
		testToken(0, "trovate", "trovare"), testToken(1, "di", "di"), testToken(2, "fronte", "fronte"),
	}
	adjective := testEntry("di fronte", "di", "fronte")
	adjective.Senses = []enrichment.LexicalSense{{Gloss: "front, fore"}}
	adverb := testEntry("di fronte", "di", "fronte")
	adverb.UPOS = "ADV"
	adverb.Senses = []enrichment.LexicalSense{{Gloss: "opposite (directly across)"}, {Gloss: "in front of"}}
	wantGlosses := []string{"front, fore", "opposite (directly across)", "in front of"}

	for name, entries := range map[string][]Entry{
		"adjective first": {adjective, adverb},
		"adverb first":    {adverb, adjective},
	} {
		t.Run(name, func(t *testing.T) {
			got := MatchUnanchored(DefaultParameters(), tokens, entries)

			require.Len(t, got, 1, "one headword in one sentence is one candidate")
			glosses := make([]string, 0, len(got[0].Entry.Senses))
			for _, sense := range got[0].Entry.Senses {
				glosses = append(glosses, sense.Gloss)
			}
			assert.Equal(t, wantGlosses, glosses, "senses are pooled in part-of-speech order")
			assert.Equal(t, []int{1, 2}, got[0].MatchedTokenOrdinals)
		})
	}
}

func TestMatchUnanchoredKeepsEntriesFromDifferentSourcesApart(t *testing.T) {
	tokens := []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")}
	wiktionary := testEntry("in gamba", "in", "gamba")
	wiktionary.Senses = []enrichment.LexicalSense{{Gloss: "capable"}}
	reviewed := testEntry("in gamba", "in", "gamba")
	reviewed.Source = "reviewed"
	reviewed.Senses = []enrichment.LexicalSense{{Gloss: "on the ball"}}

	got := MatchUnanchored(DefaultParameters(), tokens, []Entry{reviewed, wiktionary})

	require.Len(t, got, 1, "overlap resolution still keeps one candidate")
	assert.Equal(t, "reviewed", got[0].Entry.Source)
	require.Len(t, got[0].Entry.Senses, 1, "senses are not pooled across sources")
	assert.Equal(t, "on the ball", got[0].Entry.Senses[0].Gloss)
}

func TestMatchUnanchoredFindsEveryNonOverlappingCandidate(t *testing.T) {
	inGamba := testEntry("in gamba", "in", "gamba")
	ragazzoInGamba := testEntry("ragazzo in gamba", "ragazzo", "in", "gamba")
	gambaIn := testEntry("gamba in", "gamba", "in")
	ab := testEntry("a b", "a", "b")
	bc := testEntry("b c", "b", "c")
	cd := testEntry("c d", "c", "d")

	tests := []struct {
		name    string
		tokens  []Token
		entries []Entry
		want    []wantCandidate
	}{
		{
			name:    "contiguous",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "gamba", "gamba")},
			entries: []Entry{inGamba},
			want:    []wantCandidate{{headword: "in gamba", matched: []int{0, 1}}},
		},
		{
			name:    "longest headword wins an overlap",
			tokens:  []Token{testToken(0, "ragazzo", "ragazzo"), testToken(1, "in", "in"), testToken(2, "gamba", "gamba")},
			entries: []Entry{inGamba, ragazzoInGamba},
			want:    []wantCandidate{{headword: "ragazzo in gamba", matched: []int{0, 1, 2}}},
		},
		{
			name:    "equal length overlap goes to the earlier position",
			tokens:  []Token{testToken(0, "a", "a"), testToken(1, "b", "b"), testToken(2, "c", "c")},
			entries: []Entry{bc, ab},
			want:    []wantCandidate{{headword: "a b", matched: []int{0, 1}}},
		},
		{
			name:    "disjoint candidates are both returned in sentence order",
			tokens:  []Token{testToken(0, "a", "a"), testToken(1, "b", "b"), testToken(2, "c", "c"), testToken(3, "d", "d")},
			entries: []Entry{cd, ab},
			want: []wantCandidate{
				{headword: "a b", matched: []int{0, 1}},
				{headword: "c d", matched: []int{2, 3}},
			},
		},
		{
			name:    "gap bound and word order apply",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "x", "x"), testToken(2, "y", "y"), testToken(3, "gamba", "gamba")},
			entries: []Entry{inGamba, gambaIn},
			want:    []wantCandidate{{headword: "in gamba", matched: []int{0, 3}}},
		},
		{
			name:    "too many gap tokens",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "x", "x"), testToken(2, "y", "y"), testToken(3, "z", "z"), testToken(4, "gamba", "gamba")},
			entries: []Entry{inGamba},
		},
		{
			name:    "an effective lemma matches the headword",
			tokens:  []Token{testToken(0, "in", "in"), testToken(1, "gambe", "gamba")},
			entries: []Entry{inGamba},
			want:    []wantCandidate{{headword: "in gamba", matched: []int{0, 1}}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := MatchUnanchored(DefaultParameters(), test.tokens, test.entries)
			require.Len(t, got, len(test.want))
			for index, want := range test.want {
				assert.Equal(t, want.headword, got[index].Entry.Headword)
				assert.Equal(t, want.matched, got[index].MatchedTokenOrdinals)
				assert.Equal(t, MatcherVersion, got[index].Provenance.MatcherVersion)
			}
		})
	}
}

func TestMatchUnanchoredEdgeCases(t *testing.T) {
	entry := testEntry("in gamba", "in", "gamba")
	assert.Nil(t, MatchUnanchored(DefaultParameters(), nil, []Entry{entry}))
	assert.Nil(t, MatchUnanchored(DefaultParameters(), []Token{testToken(0, "in", "in")}, nil))
	tokens := []Token{testToken(0, "in", "in"), testToken(1, "x", "x"), testToken(2, "gamba", "gamba")}
	zero := MatchUnanchored(Parameters{}, tokens, []Entry{entry})
	require.Len(t, zero, 1)
	assert.Equal(t, DefaultGapBound, zero[0].Provenance.GapBound)
	assert.Empty(t, MatchUnanchored(Parameters{Version: "v", GapBound: -1}, tokens, []Entry{entry}))
}
