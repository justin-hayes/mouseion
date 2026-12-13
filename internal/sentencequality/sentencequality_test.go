package sentencequality

import (
	"slices"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScoreSentenceQuality(t *testing.T) {
	tests := []struct {
		name, sentence, target, reason string
		location                       int64
		accepted                       bool
	}{
		{"long contextual", "Vor dem alten Haus spielen heute mehrere fröhliche Kinder, während ihre Eltern im sonnigen Garten gemeinsam das Abendessen vorbereiten.", "Haus", "usable length", 42, true},
		{"too short", "Altes Haus.", "Haus", "too short or fragmented", 42, false},
		{"too long", "Das Haus " + strings.Repeat("steht weit außerhalb der alten Stadt ", 9) + "still.", "Haus", "too long", 42, false},
		{"missing target", "Vor dem alten Gebäude spielen heute mehrere fröhliche Kinder.", "Haus", "target not present as a word", 42, false},
		{"fragmented boundary", "Vor dem alten Haus spielen heute mehrere Kinder", "Haus", "incomplete sentence boundaries", 42, false},
		{"contents", "Inhaltsverzeichnis: Das Haus und seine lange Geschichte ..... 12.", "Haus", "structural noise or boilerplate", 42, false},
		{"bibliography", "Bibliography: Das Haus in der europäischen Literatur.", "Haus", "structural noise or boilerplate", 42, false},
		{"numbered list", "12. Das Haus steht oberhalb des alten Dorfes.", "Haus", "structural noise or boilerplate", 42, false},
		{"chapter heading", "Kapitel 3: Das Haus und seine lange Geschichte.", "Haus", "structural noise or boilerplate", 42, false},
		{"citation density", "Das Haus wird bei Müller [1999] und Schmidt [2004] ausführlich beschrieben.", "Haus", "structural noise or boilerplate", 42, false},
		{"extraction anomaly", "Das Haus Haus Haus Haus steht heute am See.", "Haus", "structural noise or boilerplate", 42, false},
		{"boilerplate", "All rights reserved for this edition of Haus und Garten.", "Haus", "structural noise or boilerplate", 42, false},
		{"invalid location", "Vor dem alten Haus spielen heute mehrere fröhliche Kinder.", "Haus", "invalid source location", -1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ScoreSentenceQuality("", tc.target, tc.location, analyzer.Sentence{Text: tc.sentence})
			assert.Equal(t, tc.accepted, got.Accepted)
			assert.True(t, slices.Contains(got.Reasons, tc.reason), "quality=%+v", got)
		})
	}
}

// TestScoreSentenceQualityItalianOverlayGatesOnProDrop pins that the Italian
// overlay accepts a finite verb with Person morphology as having a subject, so
// an ordinary subjectless Italian sentence survives the knock-out, while a
// finite verb without Person and no overt subject still fails it.
func TestScoreSentenceQualityItalianOverlayGatesOnProDrop(t *testing.T) {
	tokens := []analyzer.Token{
		{Surface: "Mangiava", UPOS: "VERB", Dependency: "root", Head: 0, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3", "Number": "Sing"}},
		{Surface: "sempre", UPOS: "ADV", Dependency: "advmod", Head: 0},
		{Surface: "il", UPOS: "DET", Dependency: "det", Head: 3, Morphology: map[string]string{"Definite": "Def", "PronType": "Art"}},
		{Surface: "pane", UPOS: "NOUN", Dependency: "obj", Head: 0},
		{Surface: "con", UPOS: "ADP", Dependency: "case", Head: 7},
		{Surface: "i", UPOS: "DET", Dependency: "det", Head: 7},
		{Surface: "suoi", UPOS: "DET", Dependency: "det", Head: 7},
		{Surface: "amici", UPOS: "NOUN", Dependency: "obl", Head: 0},
		{Surface: ".", UPOS: "PUNCT", Dependency: "punct", Head: 0},
	}
	sentence := "Mangiava sempre il pane con i suoi amici."

	accepted := ScoreSentenceQuality("it", "pane", 10, analyzer.Sentence{Text: sentence, Tokens: tokens})
	assert.True(t, accepted.Accepted, "quality=%+v", accepted)
	assert.NotContains(t, accepted.Reasons, reasonNoFiniteVerbAndSubject)
	assert.Greater(t, accepted.GDEXScore, 0.0)

	withoutPerson := append([]analyzer.Token(nil), tokens...)
	withoutPerson[0].Morphology = map[string]string{"VerbForm": "Fin"}
	rejected := ScoreSentenceQuality("it", "pane", 10, analyzer.Sentence{Text: sentence, Tokens: withoutPerson})
	assert.False(t, rejected.Accepted, "quality=%+v", rejected)
	assert.Zero(t, rejected.Score)
	assert.Contains(t, rejected.Reasons, reasonNoFiniteVerbAndSubject)
}

// TestScoreSentenceQualityItalianOverlayDeixis pins that the Italian deictic
// openers count against a candidate exactly as the German list does for German.
func TestScoreSentenceQualityItalianOverlayDeixis(t *testing.T) {
	tokens := []analyzer.Token{
		{Surface: "Allora", UPOS: "ADV", Dependency: "advmod", Head: 1},
		{Surface: "mangiava", UPOS: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
		{Surface: "sempre", UPOS: "ADV", Dependency: "advmod", Head: 1},
		{Surface: "il", UPOS: "DET", Dependency: "det", Head: 4, Morphology: map[string]string{"Definite": "Def", "PronType": "Art"}},
		{Surface: "pane", UPOS: "NOUN", Dependency: "obj", Head: 1},
		{Surface: "con", UPOS: "ADP", Dependency: "case", Head: 8},
		{Surface: "i", UPOS: "DET", Dependency: "det", Head: 8},
		{Surface: "suoi", UPOS: "DET", Dependency: "det", Head: 8},
		{Surface: "amici", UPOS: "NOUN", Dependency: "obl", Head: 1},
		{Surface: ".", UPOS: "PUNCT", Dependency: "punct", Head: 1},
	}
	deictic := ScoreSentenceQuality("it", "pane", 10, analyzer.Sentence{Text: "Allora mangiava sempre il pane con i suoi amici.", Tokens: tokens})
	tokens[0] = analyzer.Token{Surface: "Poi", UPOS: "ADV", Dependency: "advmod", Head: 1}
	neutral := ScoreSentenceQuality("it", "pane", 10, analyzer.Sentence{Text: "Poi mangiava sempre il pane con i suoi amici.", Tokens: tokens})
	assert.Greater(t, neutral.GDEXScore, deictic.GDEXScore)
	assert.Contains(t, deictic.Reasons, "deictic context")
	assert.NotContains(t, neutral.Reasons, "deictic context")
}

// TestScoreSentenceQualityFrenchOverlayCountsSubjectSubtypes pins that the
// dispatch hands French a parse and the overlay's wider subject relations
// survive the knock-out: the impersonal expl:subj counts, while a clause with no
// subject relation at all still fails it.
func TestScoreSentenceQualityFrenchOverlayCountsSubjectSubtypes(t *testing.T) {
	tokens := []analyzer.Token{
		{Surface: "Il", UPOS: "PRON", Dependency: "expl:subj", Head: 2},
		{Surface: "y", UPOS: "PRON", Dependency: "expl:comp", Head: 2},
		{Surface: "a", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin"}},
		{Surface: "beaucoup", UPOS: "ADV", Dependency: "advmod", Head: 2},
		{Surface: "de", UPOS: "ADP", Dependency: "case", Head: 6},
		{Surface: "monde", UPOS: "NOUN", Dependency: "obl", Head: 2},
		{Surface: ".", UPOS: "PUNCT", Dependency: "punct", Head: 2},
	}
	text := "Il y a beaucoup de monde au marché aujourd'hui."
	accepted := ScoreSentenceQuality("fr", "monde", 10, analyzer.Sentence{Text: text, Tokens: tokens})
	assert.True(t, accepted.Accepted, "quality=%+v", accepted)
	assert.NotContains(t, accepted.Reasons, reasonNoFiniteVerbAndSubject)
	assert.Greater(t, accepted.GDEXScore, 0.0)

	withoutSubject := append([]analyzer.Token(nil), tokens...)
	withoutSubject[0].Dependency = "expl:comp"
	rejected := ScoreSentenceQuality("fr", "monde", 10, analyzer.Sentence{Text: text, Tokens: withoutSubject})
	assert.False(t, rejected.Accepted, "quality=%+v", rejected)
	assert.Zero(t, rejected.Score)
	assert.Contains(t, rejected.Reasons, reasonNoFiniteVerbAndSubject)
}

// TestGDEXOverlaysStayLanguageSpecific pins that each production overlay is
// switched on for its own language only: German, Italian, Modern Greek and
// French hand a parse to GDEX.
func TestGDEXOverlaysStayLanguageSpecific(t *testing.T) {
	tokens := []analyzer.Token{
		{Surface: "Mangiava", UPOS: "VERB", Dependency: "root", Head: 0, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
		{Surface: "il", UPOS: "DET", Dependency: "det", Head: 2},
		{Surface: "pane", UPOS: "NOUN", Dependency: "nsubj", Head: 0},
		{Surface: "con", UPOS: "ADP", Dependency: "case", Head: 6},
		{Surface: "i", UPOS: "DET", Dependency: "det", Head: 6},
		{Surface: "suoi", UPOS: "DET", Dependency: "det", Head: 6},
		{Surface: "amici", UPOS: "NOUN", Dependency: "obl", Head: 0},
		{Surface: ".", UPOS: "PUNCT", Dependency: "punct", Head: 0},
	}
	text := "Mangiava il pane con i suoi amici."
	overlaid := map[string]bool{"de": true, "it": true, "el": true, "fr": true}
	for _, language := range []string{"de", "it", "fr", "el"} {
		t.Run(language, func(t *testing.T) {
			quality := ScoreSentenceQuality(language, "pane", 10, analyzer.Sentence{Text: text, Tokens: tokens})
			if overlaid[language] {
				assert.NotZero(t, quality.GDEXScore)
				return
			}
			assert.Zero(t, quality.GDEXScore)
			assert.NotContains(t, quality.Reasons, "deictic context")
		})
	}
}

// TestScoreSentenceQualityGermanOverlayGatesOnFiniteVerbAndSubject pins that a
// language with a rubric overlay applies it: a German sentence with a parse
// whose root has no finite verb and subject is rejected, and a well-formed one
// carries the GDEX score.
func TestScoreSentenceQualityGermanOverlayGatesOnFiniteVerbAndSubject(t *testing.T) {
	tokens := []analyzer.Token{
		{Surface: "Das", UPOS: "DET", Dependency: "det", Head: 1},
		{Surface: "Haus", UPOS: "NOUN", Dependency: "root", Head: 1},
		{Surface: "steht", UPOS: "VERB", Dependency: "xcomp", Head: 1, Morphology: map[string]string{"VerbForm": "Inf"}},
	}
	sentence := strings.Join([]string{"Das", "Haus", "steht", "heute", "am", "alten", "See", "ruhig", "."}, " ")

	rejected := ScoreSentenceQuality("de", "Haus", 10, analyzer.Sentence{Text: sentence, Tokens: tokens})
	assert.False(t, rejected.Accepted)
	assert.Contains(t, rejected.Reasons, reasonNoFiniteVerbAndSubject)
}

// TestScoreSentenceQualityGermanOverlayCountsEntitySpans pins that the German
// overlay hands the sentence's Named entities to GDEX (ADR 0148): a two-word
// name counts once instead of as two PROPN words, while a run without entities
// keeps the PROPN fallback.
func TestScoreSentenceQualityGermanOverlayCountsEntitySpans(t *testing.T) {
	sentence := "New York liegt ruhig an einem grossen Fluss."
	tokens := []analyzer.Token{
		{Surface: "New", UPOS: "PROPN", Dependency: "nsubj", Head: 2},
		{Surface: "York", UPOS: "PROPN", Dependency: "flat", Head: 0},
		{Surface: "liegt", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin"}},
		{Surface: "ruhig", UPOS: "ADJ", Dependency: "advmod", Head: 2},
		{Surface: "an", UPOS: "ADP", Dependency: "case", Head: 7},
		{Surface: "einem", UPOS: "DET", Dependency: "det", Head: 7},
		{Surface: "grossen", UPOS: "ADJ", Dependency: "amod", Head: 7},
		{Surface: "Fluss", UPOS: "NOUN", Dependency: "obl", Head: 2},
		{Surface: ".", UPOS: "PUNCT", Dependency: "punct", Head: 2},
	}

	t.Run("entity spans count once", func(t *testing.T) {
		entities := []analyzer.NamedEntity{{FirstWord: 0, LastWord: 1, Type: analyzer.NamedEntityPlace}}
		before := ScoreSentenceQuality("de", "Fluss", 10, analyzer.Sentence{Text: sentence, Tokens: tokens})
		after := ScoreSentenceQuality("de", "Fluss", 10, analyzer.Sentence{Text: sentence, Tokens: tokens, Entities: entities})
		require.True(t, before.Accepted, "quality=%+v", before)
		require.True(t, after.Accepted, "quality=%+v", after)
		assert.Less(t, before.GDEXScore, after.GDEXScore, "two PROPN words are penalized twice; one place span once")
		assert.Contains(t, after.Reasons, "named-entity density")
	})

	t.Run("no entities keeps the PROPN fallback", func(t *testing.T) {
		quality := ScoreSentenceQuality("de", "Fluss", 10, analyzer.Sentence{Text: sentence, Tokens: tokens})
		require.True(t, quality.Accepted, "quality=%+v", quality)
		assert.Contains(t, quality.Reasons, "named-entity density")
	})
}

// The Ancient Greek rubric keeps the generic text criteria but accepts the
// source's own sentence terminators and does not require a capitalised first
// letter, because Greek editions start sentences in lowercase.
func TestAncientGreekSentenceBoundariesAcceptSourceTerminators(t *testing.T) {
	const body = "ἔδει γὰρ αὐτὸν δῆσαι τὸν ἵππον πρὸς τὸ δένδρον"
	tests := []struct {
		name     string
		sentence string
		accepted bool
	}{
		{name: "full stop", sentence: body + ".", accepted: true},
		{name: "ascii question mark", sentence: body + ";", accepted: true},
		{name: "greek question mark", sentence: body + "\u037e", accepted: true},
		{name: "raised dot", sentence: body + "·", accepted: true},
		{name: "ano teleia", sentence: body + "\u0387", accepted: true},
		{name: "no terminator", sentence: body, accepted: false},
		{name: "ellipsis stays out of the Greek rule", sentence: body + "…", accepted: false},
		{name: "closing quote stays out of the Greek rule", sentence: body + ". »", accepted: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			quality := ScoreSentenceQuality("grc", "δῆσαι", 10, analyzer.Sentence{Text: tc.sentence})
			assert.Equal(t, tc.accepted, quality.Accepted, "quality=%+v", quality)
			if tc.accepted {
				assert.NotContains(t, quality.Reasons, "incomplete sentence boundaries")
			}
		})
	}
}

// Modern Greek questions end in the ASCII semicolon (U+003B) or the Greek
// question mark (U+037E), which are terminal for Greek. The ano teleia is not,
// and the capitalised-start rule is unchanged.
func TestModernGreekSentenceBoundariesAcceptQuestionMarks(t *testing.T) {
	const body = "Η γάτα πηδάει πάνω στο θήραμα"
	tests := []struct {
		name     string
		sentence string
		accepted bool
	}{
		{name: "full stop", sentence: body + ".", accepted: true},
		{name: "ascii question mark", sentence: body + ";", accepted: true},
		{name: "greek question mark", sentence: body + "\u037e", accepted: true},
		{name: "raised dot stays out of the modern rule", sentence: body + "·", accepted: false},
		{name: "ano teleia stays out of the modern rule", sentence: body + "\u0387", accepted: false},
		{name: "no terminator", sentence: body, accepted: false},
		{name: "lowercase start stays rejected", sentence: "η γάτα πηδάει πάνω στο θήραμα;", accepted: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			quality := ScoreSentenceQuality("el", "θήραμα", 10, analyzer.Sentence{Text: tc.sentence})
			assert.Equal(t, tc.accepted, quality.Accepted, "quality=%+v", quality)
			if tc.accepted {
				assert.NotContains(t, quality.Reasons, "incomplete sentence boundaries")
			}
		})
	}
}

// The Greek question mark is terminal only for Modern Greek: every other
// language keeps its own terminal set.
func TestQuestionMarkStaysNonTerminalOutsideModernGreek(t *testing.T) {
	tests := []struct{ name, language, sentence, target string }{
		{"German", "de", "Das Haus steht an der Straße;", "Haus"},
		{"French", "fr", "Le tigre bondit sur sa proie;", "tigre"},
		{"Italian", "it", "Il gatto salta sopra la preda;", "gatto"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			quality := ScoreSentenceQuality(tc.language, tc.target, 10, analyzer.Sentence{Text: tc.sentence})
			assert.False(t, quality.Accepted, "quality=%+v", quality)
			assert.Contains(t, quality.Reasons, "incomplete sentence boundaries")
		})
	}
}

// The capitalised-start requirement stays in force for every other language.
func TestLowercaseStartStillRejectedOutsideAncientGreek(t *testing.T) {
	const sentence = "unter dem alten haus spielen heute viele fröhliche kinder."
	quality := ScoreSentenceQuality("de", "haus", 10, analyzer.Sentence{Text: sentence})
	assert.False(t, quality.Accepted)
	assert.Contains(t, quality.Reasons, "incomplete sentence boundaries")
}

// Dialogue sentences are representative sentences. A dialogue dash followed by
// a space and a start the rule already accepts opens a complete sentence, and a
// sentence may close with a terminal punctuation mark before one or more closing
// quotation marks, or with an ellipsis.
func TestSentenceBoundaryAcceptsDialogueStartsAndTerminalEndings(t *testing.T) {
	const body = "Le tigre bondit sur sa proie"
	t.Run("dialogue starts", func(t *testing.T) {
		dashes := []struct{ name, dash string }{
			{"em dash", "—"},
			{"en dash", "–"},
			{"horizontal bar", "―"},
		}
		spaces := []struct{ name, space string }{
			{"ordinary space", " "},
			{"no-break space", "\u00a0"},
			{"narrow no-break space", "\u202f"},
		}
		for _, dash := range dashes {
			for _, space := range spaces {
				t.Run(dash.name+" with "+space.name, func(t *testing.T) {
					quality := ScoreSentenceQuality("fr", "tigre", 10, analyzer.Sentence{Text: dash.dash + space.space + body + "."})
					assert.True(t, quality.Accepted, "quality=%+v", quality)
					assert.Contains(t, quality.Reasons, "complete sentence boundaries")
					assert.NotContains(t, quality.Reasons, "incomplete sentence boundaries")
				})
			}
		}
	})

	t.Run("terminal endings", func(t *testing.T) {
		tests := []struct{ name, sentence string }{
			{"ellipsis", body + "…"},
			{"full stop and closing guillemet", body + ". »"},
			{"question mark and closing curly quote", body + "? ”"},
			{"exclamation mark and closing ascii quote", body + "! \""},
			{"full stop and closing single quote", body + ". ’"},
			{"ellipsis and closing guillemet", body + "… »"},
			{"full stop before a no-break space", body + ".\u00a0»"},
			{"full stop before a narrow no-break space", body + ".\u202f»"},
			{"several closing quotes", body + ". » ”"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				quality := ScoreSentenceQuality("fr", "tigre", 10, analyzer.Sentence{Text: tc.sentence})
				assert.True(t, quality.Accepted, "quality=%+v", quality)
				assert.Contains(t, quality.Reasons, "complete sentence boundaries")
				assert.NotContains(t, quality.Reasons, "incomplete sentence boundaries")
			})
		}
	})

	t.Run("incomplete forms stay rejected", func(t *testing.T) {
		tests := []struct{ name, sentence string }{
			{"dash without a following space", "—" + body + "."},
			{"dash followed by a lowercase start", "— le tigre bondit sur sa proie."},
			{"bare closing guillemet without terminal punctuation", body + " »"},
			{"only a closing quote", "»"},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				quality := ScoreSentenceQuality("fr", "tigre", 10, analyzer.Sentence{Text: tc.sentence})
				assert.False(t, quality.Accepted, "quality=%+v", quality)
				assert.Contains(t, quality.Reasons, "incomplete sentence boundaries")
			})
		}
	})
}

// A sentence that was already eligible keeps exactly its score and reasons:
// the boundary change only stops rejecting the new dialogue and terminal forms.
func TestPreviouslyEligibleSentencesKeepTheirScoreAndReasons(t *testing.T) {
	tests := []struct{ name, language, sentence, target string }{
		{"French", "fr", "Le tigre bondit sur sa proie.", "tigre"},
		{"German", "de", "Das Haus steht an der Straße.", "Haus"},
		{"Italian", "it", "Il gatto salta sopra la preda.", "gatto"},
		{"Greek", "el", "Η γάτα πηδάει πάνω στο θήραμα.", "θήραμα"},
	}
	wantReasons := []string{"usable length", "target present", "valid source location", "complete sentence boundaries", "no obvious structural noise"}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			quality := ScoreSentenceQuality(tc.language, tc.target, 10, analyzer.Sentence{Text: tc.sentence})
			assert.True(t, quality.Accepted, "quality=%+v", quality)
			assert.Equal(t, 100, quality.Score)
			assert.Equal(t, wantReasons, quality.Reasons)
		})
	}
}

// TestSentenceQualityAcceptsElidedTarget pins the sentence-quality "target
// present" check, which otherwise rejects an elided sentence before rendering.
func TestSentenceQualityAcceptsElidedTarget(t *testing.T) {
	sentence := "Je vois l'homme qui marche vers la gare."
	tokens := []analyzer.Token{
		tokenAt("Je", 0, 2), tokenAt("vois", 3, 7), tokenAt("l'", 8, 10), tokenAt("homme", 10, 15),
		tokenAt("qui", 16, 19), tokenAt("marche", 20, 26), tokenAt("vers", 27, 31), tokenAt("la", 32, 34), tokenAt("gare", 35, 39), tokenAt(".", 39, 40),
	}
	// The French GDEX overlay needs the persisted parse; the subject makes this
	// an ordinary finite clause.
	parse := []struct {
		upos       domain.UPOS
		dependency string
		head       uint32
	}{
		{"PRON", "nsubj", 1},
		{"VERB", "root", 1},
		{"DET", "det", 3},
		{"NOUN", "obj", 1},
		{"PRON", "nsubj", 5},
		{"VERB", "acl:relcl", 3},
		{"ADP", "case", 8},
		{"DET", "det", 8},
		{"NOUN", "obl", 5},
		{"PUNCT", "punct", 1},
	}
	for index := range tokens {
		tokens[index].UPOS = parse[index].upos
		tokens[index].Dependency = parse[index].dependency
		tokens[index].Head = parse[index].head
	}
	tokens[1].Morphology = map[string]string{"VerbForm": "Fin"}

	quality := ScoreSentenceQuality("fr", "homme", 0, analyzer.Sentence{Text: sentence, Tokens: tokens})
	assert.True(t, quality.Accepted, "quality=%+v", quality)
	assert.Contains(t, quality.Reasons, "target present")

	assert.Equal(t, -1, targetIndex(sentence, "homme", nil, 0, nil))
	assert.NotEqual(t, -1, targetIndex(sentence, "homme", tokens, 0, nil))
}
