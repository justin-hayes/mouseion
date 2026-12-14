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

	for language, wantVersion := range map[string]string{"it": MatcherVersion, "el": GreekMatcherVersion} {
		t.Run(language, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage(language), tokens, []Entry{entry})

			require.Len(t, got, 1)
			assert.Equal(t, wantVersion, got[0].Provenance.MatcherVersion)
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

// frenchReflexiveEntry is a French headword carrying the reflexive word-class
// positions the derivation records.
func frenchReflexiveEntry(headword string, reflexives []int, words ...string) Entry {
	return Entry{
		Language:   "fr",
		Headword:   headword,
		UPOS:       "VERB",
		Words:      words,
		Reflexives: reflexives,
		Source:     "wiktionary",
		Version:    "fixture-v1",
	}
}

func frenchClitic(ordinal int, surface string, head uint32, dependency string) Token {
	return testToken(ordinal, surface, "soi", tokenSyntax{upos: "PRON", dependency: dependency, head: head})
}

// greekWeakPronounEntry is a Greek headword carrying the weak-pronoun word-class
// positions the derivation records.
func greekWeakPronounEntry(headword string, reflexives []int, words ...string) Entry {
	return Entry{
		Language:   "el",
		Headword:   headword,
		UPOS:       "VERB",
		Words:      words,
		Reflexives: reflexives,
		Source:     "wiktionary",
		Version:    "fixture-v1",
	}
}

func greekClitic(ordinal int, surface string, head uint32, dependency string) Token {
	return testToken(ordinal, surface, "εγώ", tokenSyntax{upos: "PRON", dependency: dependency, head: head})
}

func TestMatchUnanchoredMatchesTheGreekWeakPronounWordClass(t *testing.T) {
	// *μου τη δίνει*: a person-fixed indirect-object clitic fills the headword's
	// μου word class, so every other person's clitic matches. The object clitic
	// *τη* stays literal (ADR 0188 §5).
	entry := greekWeakPronounEntry("μου τη δίνει", []int{0}, "μου", "τη", "δίνει")
	build := func(clitic string) []Token {
		return []Token{
			testToken(0, "αυτός", "αυτός", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
			greekClitic(1, clitic, 3, "iobj"),
			testToken(2, "τη", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
			testToken(3, "δίνει", "δίνω", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
		}
	}

	for _, clitic := range []string{"μου", "σου", "του", "της", "μας", "σας", "τους"} {
		t.Run(clitic, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage("el"), build(clitic), []Entry{entry})

			require.Len(t, got, 1)
			assert.Equal(t, []int{1, 2, 3}, got[0].MatchedTokenOrdinals)
			assert.Equal(t, GreekMatcherVersion, got[0].Provenance.MatcherVersion)
			assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
		})
	}
}

func TestMatchUnanchoredRequiresTheGreekWeakPronounWordClass(t *testing.T) {
	entry := greekWeakPronounEntry("μου τη δίνει", []int{0}, "μου", "τη", "δίνει")

	// No indirect-object clitic at all: *η σιωπή τη δίνει* must not match.
	withoutClitic := []Token{
		testToken(0, "η", "ο", tokenSyntax{upos: "DET", dependency: "det", head: 1}),
		testToken(1, "σιωπή", "σιωπή", tokenSyntax{upos: "NOUN", dependency: "nsubj", head: 3}),
		testToken(2, "τη", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
		testToken(3, "δίνει", "δίνω", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}
	// A subject *τους* is not a clitic: the surface alone does not fill the
	// class (ADR 0187 §2's subject guard carries over).
	subject := []Token{
		greekClitic(0, "τους", 2, "nsubj"),
		testToken(1, "τη", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 2}),
		testToken(2, "δίνει", "δίνω", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
	}
	// An article *τους* hangs off a noun, not the matched verb, so it cannot
	// satisfy the required class.
	article := []Token{
		testToken(0, "τους", "ο", tokenSyntax{upos: "DET", dependency: "det", head: 1}),
		testToken(1, "φίλους", "φίλος", tokenSyntax{upos: "NOUN", dependency: "obj", head: 3}),
		testToken(2, "τη", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
		testToken(3, "δίνει", "δίνω", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}

	for name, tokens := range map[string][]Token{
		"a sentence without the clitic":     withoutClitic,
		"a subject pronoun is not a clitic": subject,
		"an article is not a clitic":        article,
	} {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, MatchUnanchored(ParametersForLanguage("el"), tokens, []Entry{entry}))
		})
	}
}

func TestMatchUnanchoredKeepsGreekObjectCliticsLiteral(t *testing.T) {
	// *τα φτιάχνω* and *την πατάω* carry no weak-pronoun class at all, so the
	// object clitic matches its own surface only (ADR 0188 §5).
	ftiachno := Entry{
		Language: "el", Headword: "τα φτιάχνω", UPOS: "VERB",
		Words: []string{"τα", "φτιάχνω"}, Source: "wiktionary", Version: "fixture-v1",
	}
	patatao := Entry{
		Language: "el", Headword: "την πατάω", UPOS: "VERB",
		Words: []string{"την", "πατάω"}, Source: "wiktionary", Version: "fixture-v1",
	}

	match := func(tokens []Token) []Candidate {
		return MatchUnanchored(ParametersForLanguage("el"), tokens, []Entry{ftiachno, patatao})
	}
	literal := []Token{
		testToken(0, "τα", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 1}),
		testToken(1, "φτιάχνω", "φτιάχνω", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
	}
	otherObject := []Token{
		testToken(0, "τη", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 1}),
		testToken(1, "φτιάχνω", "φτιάχνω", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
	}
	literalPatatao := []Token{
		testToken(0, "την", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 1}),
		testToken(1, "πατάω", "πατάω", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
	}
	otherPatatao := []Token{
		testToken(0, "τον", "ο", tokenSyntax{upos: "PRON", dependency: "obj", head: 1}),
		testToken(1, "πατάω", "πατάω", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
	}

	got := match(literal)
	require.Len(t, got, 1)
	assert.Equal(t, "τα φτιάχνω", got[0].Entry.Headword)
	assert.Empty(t, match(otherObject))

	got = match(literalPatatao)
	require.Len(t, got, 1)
	assert.Equal(t, "την πατάω", got[0].Entry.Headword)
	assert.Empty(t, match(otherPatatao))
}

func TestMatchUnanchoredKeepsADictionaryGreekArticleLiteral(t *testing.T) {
	// ADR 0188 §5: clitic idioms come from the reviewed-idioms source. A
	// dictionary headword's του may be an article, so the derivation records no
	// class position and the word matches its own surface.
	entry := Entry{
		Language: "el", Headword: "του χρόνου", UPOS: "ADV",
		Words: []string{"του", "χρόνου"}, Source: "wiktionary", Version: "fixture-v1",
	}
	tokens := []Token{
		testToken(0, "του", "ο", tokenSyntax{upos: "DET", dependency: "det", head: 1}),
		testToken(1, "χρόνου", "χρόνος", tokenSyntax{upos: "NOUN", dependency: "root", head: 1}),
	}

	got := MatchUnanchored(ParametersForLanguage("el"), tokens, []Entry{entry})

	require.Len(t, got, 1)
	assert.Equal(t, []int{0, 1}, got[0].MatchedTokenOrdinals)
}

func TestGreekMatcherVersionNamesTheWeakPronounRule(t *testing.T) {
	parameters := ParametersForLanguage("el")

	assert.Equal(t, "idiom-matcher/6", GreekMatcherVersion)
	assert.Equal(t, GreekMatcherVersion, parameters.Version)
	assert.Equal(t, DefaultGapBound, parameters.GapBound)
	// The other languages keep their reviewed rules.
	assert.Equal(t, FrenchMatcherVersion, ParametersForLanguage("fr").Version)
	assert.Equal(t, GermanMatcherVersion, ParametersForLanguage("de").Version)
	assert.Equal(t, MatcherVersion, ParametersForLanguage("it").Version)
}

func TestMatchingWordsLeavesOutGreekWeakPronounsForTheSentenceLookup(t *testing.T) {
	entry := greekWeakPronounEntry("μου τη δίνει", []int{0}, "μου", "τη", "δίνει")

	assert.Equal(t, []string{"μου", "τη", "δίνει"}, entry.matchingWords())
	assert.Equal(t, []string{"τη", "δίνει"}, entry.MatchingWords())
}

func TestMatchUnanchoredMatchesTheFrenchReflexiveWordClass(t *testing.T) {
	// *je m'en prends à lui*: a first-person clitic fills the headword's s'
	// word class and stays attached to the verb *prends*.
	firstPerson := []Token{
		testToken(0, "je", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		frenchClitic(1, "m'", 3, "expl:pv"),
		testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
		testToken(3, "prends", "prendre", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
		testToken(4, "à", "à", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(5, "lui", "lui", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
	}
	// The analysis keeps the source's typographic apostrophe.
	curlyApostrophe := []Token{
		testToken(0, "je", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		frenchClitic(1, "m\u2019", 3, "expl:pv"),
		testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
		testToken(3, "prends", "prendre", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
		testToken(4, "à", "à", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
		testToken(5, "moi-même", "moi-même", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
	}
	secondPerson := []Token{
		testToken(0, "tu", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		frenchClitic(1, "t'", 3, "expl:pv"),
		testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
		testToken(3, "sors", "sortir", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}
	// *nous nous en sortirons*: the subject and the clitic are the same
	// surface, so the plural cases pin the class on the clitic alone.
	firstPersonPlural := []Token{
		frenchClitic(0, "nous", 2, "obj"),
		testToken(1, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 2}),
		testToken(2, "sortirons", "sortir", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
	}
	secondPersonPlural := []Token{
		frenchClitic(0, "vous", 2, "iobj"),
		testToken(1, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 2}),
		testToken(2, "sortirez", "sortir", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
	}
	// *il se rend compte*: the non-elided se is the same word class.
	nonElided := []Token{
		testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 2}),
		frenchClitic(1, "se", 2, "expl:pv"),
		testToken(2, "rend", "rendre", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
		testToken(3, "compte", "compte", tokenSyntax{upos: "NOUN", dependency: "obj", head: 2}),
	}
	// *s'il te plaît*: the elided s' is surface s' but lemma si. A lemma- or
	// relation-based rule would break this match.
	please := []Token{
		testToken(0, "s'", "si", tokenSyntax{upos: "SCONJ", dependency: "expl:pv", head: 3}),
		testToken(1, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		testToken(2, "te", "lui", tokenSyntax{upos: "PRON", dependency: "iobj", head: 3}),
		testToken(3, "plaît", "plaire", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}
	// *il s'y connaît*: the elided clitic is attached to *connaît*.
	thirdPersonConnaitre := []Token{
		testToken(0, "Mon", "son", tokenSyntax{upos: "DET", dependency: "det", head: 1}),
		testToken(1, "oncle", "oncle", tokenSyntax{upos: "NOUN", dependency: "nsubj", head: 4}),
		frenchClitic(2, "s'", 4, "expl:pv"),
		testToken(3, "y", "y", tokenSyntax{upos: "PRON", dependency: "iobj", head: 4}),
		testToken(4, "connaît", "connaître", tokenSyntax{upos: "VERB", dependency: "root", head: 4}),
	}
	firstPersonConnaitre := []Token{
		testToken(0, "je", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		frenchClitic(1, "m'", 3, "expl:pv"),
		testToken(2, "y", "y", tokenSyntax{upos: "PRON", dependency: "iobj", head: 3}),
		testToken(3, "connais", "connaître", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}
	// The verb but no reflexive clitic: *il rend compte* must not match *se
	// rendre compte*.
	withoutReflexive := []Token{
		testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "rend", "rendre", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "compte", "compte", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
	}
	// A subject pronoun with the same surface is not a clitic: *nous en
	// sortirons* has no reflexive and must not match *s'en sortir*.
	subjectOnly := []Token{
		testToken(0, "nous", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 2}),
		testToken(1, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 2}),
		testToken(2, "sortirons", "sortir", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
	}
	// A non-reflexive pronoun in the same position does not satisfy it.
	otherPronoun := []Token{
		testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		testToken(1, "l'", "le", tokenSyntax{upos: "PRON", dependency: "obj", head: 3}),
		testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
		testToken(3, "va", "aller", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
	}
	// The clitic has the right surface but hangs off another token.
	unattached := []Token{
		testToken(0, "je", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
		frenchClitic(1, "m'", 0, "expl:pv"),
		testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
		testToken(3, "prends", "prendre", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
		testToken(4, "à", "à", tokenSyntax{upos: "ADP", dependency: "case", head: 5}),
	}

	prendre := frenchReflexiveEntry("s'en prendre à", []int{0}, "s'", "en", "prendre", "à")
	sortir := frenchReflexiveEntry("s'en sortir", []int{0}, "s'", "en", "sortir")
	rendreCompte := frenchReflexiveEntry("se rendre compte", []int{0}, "se", "rendre", "compte")
	silTePlait := frenchReflexiveEntry("s'il te plaît", []int{0}, "s'", "il", "te", "plaît")
	enAller := frenchReflexiveEntry("s'en aller", []int{0}, "s'", "en", "aller")
	connaitre := frenchReflexiveEntry("s'y connaître", []int{0}, "s'", "y", "connaître")

	tests := []struct {
		name    string
		tokens  []Token
		entries []Entry
		want    []int
	}{
		{name: "first person elided clitic", tokens: firstPerson, entries: []Entry{prendre}, want: []int{1, 2, 3, 4}},
		{name: "first person typographic apostrophe", tokens: curlyApostrophe, entries: []Entry{prendre}, want: []int{1, 2, 3, 4}},
		{name: "second person elided clitic", tokens: secondPerson, entries: []Entry{sortir}, want: []int{1, 2, 3}},
		{name: "first person plural", tokens: firstPersonPlural, entries: []Entry{sortir}, want: []int{0, 1, 2}},
		{name: "second person plural", tokens: secondPersonPlural, entries: []Entry{sortir}, want: []int{0, 1, 2}},
		{name: "third person non-elided se", tokens: nonElided, entries: []Entry{rendreCompte}, want: []int{1, 2, 3}},
		{name: "s'il te plaît keeps matching", tokens: please, entries: []Entry{silTePlait}, want: []int{0, 1, 2, 3}},
		{name: "il s'y connaît", tokens: thirdPersonConnaitre, entries: []Entry{connaitre}, want: []int{2, 3, 4}},
		{name: "je m'y connais", tokens: firstPersonConnaitre, entries: []Entry{connaitre}, want: []int{1, 2, 3}},
		{name: "the verb without the reflexive does not match", tokens: withoutReflexive, entries: []Entry{rendreCompte}},
		{name: "a subject pronoun does not fill the class", tokens: subjectOnly, entries: []Entry{sortir}},
		{name: "a non-reflexive pronoun does not fill the class", tokens: otherPronoun, entries: []Entry{enAller}},
		{name: "an unattached clitic does not match", tokens: unattached, entries: []Entry{prendre}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage("fr"), test.tokens, test.entries)

			if test.want == nil {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Equal(t, test.want, got[0].MatchedTokenOrdinals)
			assert.Equal(t, FrenchMatcherVersion, got[0].Provenance.MatcherVersion)
			assert.Equal(t, DefaultGapBound, got[0].Provenance.GapBound)
		})
	}

	t.Run("nous nous en sortirons", func(t *testing.T) {
		tokens := []Token{
			testToken(0, "nous", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
			frenchClitic(1, "nous", 3, "obj"),
			testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
			testToken(3, "sortirons", "sortir", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
		}

		got := MatchUnanchored(ParametersForLanguage("fr"), tokens, []Entry{sortir})

		require.Len(t, got, 1)
		assert.Equal(t, "s'en sortir", got[0].Entry.Headword)
		// The subject is not a clitic, so the second nous fills the class.
		assert.Equal(t, []int{1, 2, 3}, got[0].MatchedTokenOrdinals)
	})
}

// MatchingWords is Study's candidate-sentence lookup: it leaves out the French
// reflexive word class so a first-person clitic can reach the sentence, while
// matchingWords keeps it for the matcher, which requires and checks it
// (ADR 0187 §2).
func TestMatchingWordsLeavesOutFrenchReflexivesForTheSentenceLookup(t *testing.T) {
	entry := frenchReflexiveEntry("se rendre compte", []int{0}, "se", "rendre", "compte")

	assert.Equal(t, []string{"se", "rendre", "compte"}, entry.matchingWords())
	assert.Equal(t, []string{"rendre", "compte"}, entry.MatchingWords())
}

func TestMatchUnanchoredMatchesFrenchReflexiveUnderEveryProbedDependency(t *testing.T) {
	// The probe found the reflexive as expl:pv, expl:pass, obj and iobj, so the
	// rule reads the clitic's surface and its head, never its relation.
	for _, dependency := range []string{"expl:pv", "expl:pass", "obj", "iobj"} {
		t.Run(dependency, func(t *testing.T) {
			tokens := []Token{
				testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 3}),
				frenchClitic(1, "s'", 3, dependency),
				testToken(2, "en", "en", tokenSyntax{upos: "PRON", dependency: "expl:comp", head: 3}),
				testToken(3, "va", "aller", tokenSyntax{upos: "VERB", dependency: "root", head: 3}),
			}
			entry := frenchReflexiveEntry("s'en aller", []int{0}, "s'", "en", "aller")

			got := MatchUnanchored(ParametersForLanguage("fr"), tokens, []Entry{entry})

			require.Len(t, got, 1)
			assert.Equal(t, []int{1, 2, 3}, got[0].MatchedTokenOrdinals)
		})
	}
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

func TestMatchUnanchoredPrefersTheLongerFrenchReflexiveIdiom(t *testing.T) {
	// ADR 0187 §3: *se rendre compte* ("to realise") is a reviewed Idiom while
	// *rendre compte* ("to report") stays a plain dictionary Idiom. The
	// reflexive sentence matches both spans, so the longer one must win.
	reflexive := []Token{
		testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 2}),
		frenchClitic(1, "se", 2, "expl:pv"),
		testToken(2, "rend", "rendre", tokenSyntax{upos: "VERB", dependency: "root", head: 2}),
		testToken(3, "compte", "compte", tokenSyntax{upos: "NOUN", dependency: "obj", head: 2}),
	}
	nonReflexive := []Token{
		testToken(0, "il", "lui", tokenSyntax{upos: "PRON", dependency: "nsubj", head: 1}),
		testToken(1, "rend", "rendre", tokenSyntax{upos: "VERB", dependency: "root", head: 1}),
		testToken(2, "compte", "compte", tokenSyntax{upos: "NOUN", dependency: "obj", head: 1}),
	}
	reviewed := frenchReflexiveEntry("se rendre compte", []int{0}, "se", "rendre", "compte")
	reviewed.Source = "reviewed-idioms"
	reviewed.Version = "reviewed-idioms/3"
	reviewed.Senses = []enrichment.LexicalSense{{
		Gloss:      "to realise; to become aware",
		EvidenceID: "reviewed-idioms/3:se rendre compte:1",
	}}
	dictionary := frenchReflexiveEntry("rendre compte", nil, "rendre", "compte")

	for name, entries := range map[string][]Entry{
		"dictionary entry first": {dictionary, reviewed},
		"reviewed entry first":   {reviewed, dictionary},
	} {
		t.Run(name, func(t *testing.T) {
			got := MatchUnanchored(ParametersForLanguage("fr"), reflexive, entries)

			require.Len(t, got, 1, "the reflexive sentence yields only one candidate")
			assert.Equal(t, "se rendre compte", got[0].Entry.Headword)
			assert.Equal(t, []int{1, 2, 3}, got[0].MatchedTokenOrdinals)
			assert.Equal(t, "reviewed-idioms", got[0].Entry.Source)
			require.Len(t, got[0].Entry.Senses, 1)
			assert.Equal(t, "reviewed-idioms/3:se rendre compte:1", got[0].Entry.Senses[0].EvidenceID)
		})
	}

	t.Run("the non-reflexive sentence yields only rendre compte", func(t *testing.T) {
		got := MatchUnanchored(ParametersForLanguage("fr"), nonReflexive, []Entry{reviewed, dictionary})

		require.Len(t, got, 1)
		assert.Equal(t, "rendre compte", got[0].Entry.Headword)
		assert.Equal(t, []int{1, 2}, got[0].MatchedTokenOrdinals)
		assert.Equal(t, "wiktionary", got[0].Entry.Source)
	})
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
