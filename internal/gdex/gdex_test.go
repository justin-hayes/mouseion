package gdex

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScoreSentenceQualityKnockout(t *testing.T) {
	tests := []struct {
		name   string
		change func([]analyzer.Token)
	}{
		{name: "root is not finite", change: func(tokens []analyzer.Token) {
			tokens[1].Morphology = map[string]string{"VerbForm": "Inf"}
		}},
		{name: "root is not a verb", change: func(tokens []analyzer.Token) {
			tokens[1].UPOS = "NOUN"
		}},
		{name: "subject is absent", change: func(tokens []analyzer.Token) {
			tokens[2].Dependency = "obj"
		}},
		{name: "subject relation is not nominal subject", change: func(tokens []analyzer.Token) {
			tokens[2].Dependency = "obl"
		}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sentence := fixtureSentence(12)
			test.change(sentence.Tokens)
			quality := ScoreSentenceQuality(sentence, []int{2})
			assert.False(t, quality.Accepted)
			assert.Zero(t, quality.Score)
			assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
		})
	}
}

func TestScoreSentenceQualityGradualCriteria(t *testing.T) {
	base := fixtureSentence(12)

	t.Run("main clause target beats subordinate target", func(t *testing.T) {
		sentence := fixtureSentence(12)
		sentence.Tokens[5] = analyzer.Token{Surface: "kommt", UPOS: "VERB", Dependency: "advcl", Head: 1, Morphology: map[string]string{"VerbForm": "Fin"}}
		sentence.Tokens[6] = analyzer.Token{Surface: "Haus", UPOS: "NOUN", Dependency: "obj", Head: 5}
		main := ScoreSentenceQuality(sentence, []int{2})
		subordinate := ScoreSentenceQuality(sentence, []int{6})
		assert.True(t, main.Accepted)
		assert.True(t, subordinate.Accepted)
		assert.Greater(t, main.Score, subordinate.Score)
		assert.Contains(t, subordinate.Reasons, reasonSubordinateTarget)
	})

	t.Run("deictic context scores below neutral context", func(t *testing.T) {
		deictic := fixtureSentence(12)
		deictic.Tokens[0] = analyzer.Token{Surface: "Heute", UPOS: "ADV", Dependency: "advmod", Head: 1}
		neutral := fixtureSentence(12)
		gotDeictic := ScoreSentenceQuality(deictic, []int{2})
		gotNeutral := ScoreSentenceQuality(neutral, []int{2})
		assert.Greater(t, gotNeutral.Score, gotDeictic.Score)
		assert.Contains(t, gotDeictic.Reasons, reasonDeicticContext)
	})

	t.Run("entity dense context scores below entity light context", func(t *testing.T) {
		entityDense := fixtureSentence(12)
		for _, index := range []int{0, 2, 3} {
			entityDense.Tokens[index].UPOS = "PROPN"
		}
		entityLight := fixtureSentence(12)
		gotDense := ScoreSentenceQuality(entityDense, []int{2})
		gotLight := ScoreSentenceQuality(entityLight, []int{2})
		assert.Greater(t, gotLight.Score, gotDense.Score)
		assert.Contains(t, gotDense.Reasons, reasonNamedEntityDensity)
	})

	t.Run("a multi-word entity counts once", func(t *testing.T) {
		span := fixtureSentence(12)
		span.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 1, Type: analyzer.NamedEntityPerson}}
		twoEntities := fixtureSentence(12)
		twoEntities.Entities = []analyzer.NamedEntity{
			{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson},
			{FirstWord: 1, LastWord: 1, Type: analyzer.NamedEntityOrganisation},
		}
		oneEntity := fixtureSentence(12)
		oneEntity.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson}}
		gotSpan := ScoreSentenceQuality(span, []int{2})
		gotOne := ScoreSentenceQuality(oneEntity, []int{2})
		gotTwo := ScoreSentenceQuality(twoEntities, []int{2})
		assert.InDelta(t, gotOne.Score, gotSpan.Score, 0.0001, "a two-word span counts once, like a one-word span")
		assert.Greater(t, gotSpan.Score, gotTwo.Score, "one span counts once while two spans count twice")
		assert.Contains(t, gotSpan.Reasons, reasonNamedEntityDensity)
	})

	t.Run("PROPN tokens outside entities still count beside the spans", func(t *testing.T) {
		withStrayProperNouns := fixtureSentence(12)
		withStrayProperNouns.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 1, Type: analyzer.NamedEntityPlace}}
		for _, index := range []int{3, 4, 5} {
			withStrayProperNouns.Tokens[index].UPOS = "PROPN"
		}
		entityOnly := fixtureSentence(12)
		entityOnly.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 1, Type: analyzer.NamedEntityPlace}}
		gotStray := ScoreSentenceQuality(withStrayProperNouns, []int{2})
		gotOnly := ScoreSentenceQuality(entityOnly, []int{2})
		assert.Less(t, gotStray.Score, gotOnly.Score, "each PROPN outside the span adds to the density beside the span")
	})

	t.Run("a PROPN inside an entity counts only as part of the span", func(t *testing.T) {
		inside := fixtureSentence(12)
		inside.Tokens[0].UPOS = "PROPN"
		inside.Entities = []analyzer.NamedEntity{{FirstWord: 0, LastWord: 0, Type: analyzer.NamedEntityPerson}}
		outside := fixtureSentence(12)
		outside.Tokens[0].UPOS = "PROPN"
		gotInside := ScoreSentenceQuality(inside, []int{2})
		gotOutside := ScoreSentenceQuality(outside, []int{2})
		assert.InDelta(t, gotOutside.Score, gotInside.Score, 0.0001, "the spanned PROPN is counted once either way")
	})

	t.Run("a run without entities keeps the PROPN count", func(t *testing.T) {
		properNoun := fixtureSentence(12)
		properNoun.Tokens[3].UPOS = "PROPN"
		noProperNoun := fixtureSentence(12)
		gotProperNoun := ScoreSentenceQuality(properNoun, []int{2})
		gotPlain := ScoreSentenceQuality(noProperNoun, []int{2})
		assert.Greater(t, gotPlain.Score, gotProperNoun.Score)
		assert.Contains(t, gotProperNoun.Reasons, reasonNamedEntityDensity)
	})

	t.Run("optimal length beats short and long contexts", func(t *testing.T) {
		optimal := ScoreSentenceQuality(base, []int{2})
		short := ScoreSentenceQuality(fixtureSentence(4), []int{2})
		long := ScoreSentenceQuality(fixtureSentence(41), []int{2})
		assert.Greater(t, optimal.Score, short.Score)
		assert.Greater(t, optimal.Score, long.Score)
		assert.Contains(t, optimal.Reasons, reasonOptimalLength)
		assert.Contains(t, short.Reasons, reasonOutsideOptimalLength)
	})
}

func TestScoreSentenceQualityAcceptsAllSubjectRelations(t *testing.T) {
	for _, relation := range []string{"nsubj", "nsubj:pass", "csubj"} {
		t.Run(relation, func(t *testing.T) {
			sentence := fixtureSentence(12)
			sentence.Tokens[2].Dependency = relation
			quality := ScoreSentenceQuality(sentence, []int{2})
			assert.True(t, quality.Accepted)
		})
	}
}

func TestScoreSentenceQualityGermanDeixis(t *testing.T) {
	sentence := fixtureSentence(12)
	sentence.Tokens[0] = analyzer.Token{Surface: "ich", UPOS: "PRON", Dependency: "nsubj", Head: 1, Morphology: map[string]string{"PronType": "Prs"}}
	sentence.Tokens[3] = analyzer.Token{Surface: "dort", UPOS: "ADV", Dependency: "advmod", Head: 1}
	pronoun := ScoreSentenceQuality(sentence, []int{2})
	assert.Contains(t, pronoun.Reasons, reasonDeicticContext)

	sentence.Tokens[3].UPOS = "SCONJ"
	conjunction := ScoreSentenceQuality(sentence, []int{2})
	assert.Greater(t, conjunction.Score, pronoun.Score)
}

func TestScoreSentenceQualityIsDeterministic(t *testing.T) {
	sentence := fixtureSentence(12)
	want := ScoreSentenceQuality(sentence, []int{2})
	for range 10 {
		assert.Equal(t, want, ScoreSentenceQuality(sentence, []int{2}))
	}
}

func fixtureSentence(length int) analyzer.Sentence {
	tokens := make([]analyzer.Token, length)
	for index := range tokens {
		tokens[index] = analyzer.Token{Surface: "Wort", UPOS: "NOUN", Dependency: "obl", Head: 1}
	}
	tokens[0] = analyzer.Token{Surface: "Die", UPOS: "DET", Dependency: "det", Head: 2}
	tokens[1] = analyzer.Token{Surface: "steht", UPOS: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{"VerbForm": "Fin"}}
	tokens[2] = analyzer.Token{Surface: "Sache", UPOS: "NOUN", Dependency: "nsubj", Head: 1}
	return analyzer.Sentence{Text: "Eine beispielhafte Satzstruktur.", Tokens: tokens}
}

// italianFixture is a subjectless Italian clause, the shape the pro-drop rule
// exists for: the finite root verb agrees in Person but no subject is written.
func italianFixture() analyzer.Sentence {
	tokens := make([]analyzer.Token, 10)
	for index := range tokens {
		tokens[index] = analyzer.Token{Surface: "parola", UPOS: "NOUN", Dependency: "obl", Head: 2}
	}
	tokens[0] = analyzer.Token{Surface: "Il", UPOS: "DET", Dependency: "det", Head: 3}
	tokens[1] = analyzer.Token{Surface: "pane", UPOS: "NOUN", Dependency: "obj", Head: 3}
	tokens[2] = analyzer.Token{Surface: "mangiava", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3", "Number": "Sing"}}
	tokens[3] = analyzer.Token{Surface: "sempre", UPOS: "ADV", Dependency: "advmod", Head: 2}
	return analyzer.Sentence{Text: "Mangiava sempre il pane con gli amici.", Tokens: tokens}
}

// frenchFixture is an ordinary French clause with a written subject, the shape
// the German knock-out already accepts. The subject relation is what the tests
// vary.
func frenchFixture() analyzer.Sentence {
	tokens := make([]analyzer.Token, 10)
	for index := range tokens {
		tokens[index] = analyzer.Token{Surface: "mot", UPOS: "NOUN", Dependency: "obl", Head: 1}
	}
	tokens[0] = analyzer.Token{Surface: "Le", UPOS: "DET", Dependency: "det", Head: 2}
	tokens[1] = analyzer.Token{Surface: "dort", UPOS: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{"VerbForm": "Fin"}}
	tokens[2] = analyzer.Token{Surface: "chat", UPOS: "NOUN", Dependency: "nsubj", Head: 1}
	tokens[3] = analyzer.Token{Surface: "tranquillement", UPOS: "ADV", Dependency: "advmod", Head: 1}
	return analyzer.Sentence{Text: "Le chat dort tranquillement près du feu.", Tokens: tokens}
}

func TestScoreItalianSentenceQualityProDrop(t *testing.T) {
	t.Run("finite verb with Person counts as having a subject", func(t *testing.T) {
		quality := ScoreItalianSentenceQuality(italianFixture(), []int{2})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("finite verb without Person and no subject is rejected", func(t *testing.T) {
		sentence := italianFixture()
		sentence.Tokens[2].Morphology = map[string]string{"VerbForm": "Fin"}
		quality := ScoreItalianSentenceQuality(sentence, []int{1})
		assert.False(t, quality.Accepted)
		assert.Zero(t, quality.Score)
		assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("finite dependent carrying Person counts as having a subject", func(t *testing.T) {
		// Era bella. The root is the predicate; the copula agrees with the
		// dropped subject.
		sentence := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "Era", UPOS: "AUX", Dependency: "cop", Head: 1, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
			{Surface: "bella", UPOS: "ADJ", Dependency: "root", Head: 1},
		}}
		quality := ScoreItalianSentenceQuality(sentence, []int{1})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("verbless fragment is rejected", func(t *testing.T) {
		sentence := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "Una", UPOS: "DET", Dependency: "det", Head: 2},
			{Surface: "bella", UPOS: "ADJ", Dependency: "amod", Head: 2},
			{Surface: "giornata", UPOS: "NOUN", Dependency: "root", Head: 3},
		}}
		quality := ScoreItalianSentenceQuality(sentence, []int{2})
		assert.False(t, quality.Accepted)
		assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})
}

func TestScoreItalianSentenceQualityDeixis(t *testing.T) {
	for _, opener := range []string{"Questo", "Quello", "Lì", "Allora"} {
		t.Run(opener, func(t *testing.T) {
			deictic := italianFixture()
			deictic.Tokens[0] = analyzer.Token{Surface: opener, UPOS: "ADV", Dependency: "advmod", Head: 2}
			neutral := italianFixture()
			gotDeictic := ScoreItalianSentenceQuality(deictic, []int{2})
			gotNeutral := ScoreItalianSentenceQuality(neutral, []int{2})
			assert.Greater(t, gotNeutral.Score, gotDeictic.Score)
			assert.Contains(t, gotDeictic.Reasons, reasonDeicticContext)
			assert.NotContains(t, gotNeutral.Reasons, reasonDeicticContext)
		})
	}

	t.Run("a non-initial occurrence is not a deictic opener", func(t *testing.T) {
		sentence := italianFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "allora", UPOS: "ADV", Dependency: "advmod", Head: 2}
		quality := ScoreItalianSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("a dialogue dash does not hide the opener", func(t *testing.T) {
		dashed := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "—", UPOS: "PUNCT", Dependency: "punct", Head: 2},
			{Surface: "Allora", UPOS: "ADV", Dependency: "advmod", Head: 2},
			{Surface: "mangiava", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
		}}
		quality := ScoreItalianSentenceQuality(dashed, []int{2})
		assert.Contains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("German deixis does not apply to Italian", func(t *testing.T) {
		sentence := italianFixture()
		sentence.Tokens[0] = analyzer.Token{Surface: "heute", UPOS: "ADV", Dependency: "advmod", Head: 2}
		quality := ScoreItalianSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})
}

// greekFixture is a subjectless Modern Greek clause, the shape the shared
// pro-drop rule exists for: the finite root agrees in Person but no subject is
// written.
func greekFixture() analyzer.Sentence {
	tokens := make([]analyzer.Token, 12)
	for index := range tokens {
		tokens[index] = analyzer.Token{Surface: "λέξη", UPOS: "NOUN", Dependency: "obl", Head: 2}
	}
	tokens[0] = analyzer.Token{Surface: "Συχνά", UPOS: "ADV", Dependency: "advmod", Head: 2}
	tokens[1] = analyzer.Token{Surface: "αγόρασα", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin", "Person": "1", "Number": "Sing", "Voice": "Act"}}
	tokens[2] = analyzer.Token{Surface: "βιβλίο", UPOS: "NOUN", Dependency: "obj", Head: 2}
	return analyzer.Sentence{Text: "Συχνά αγόρασα ένα βιβλίο από το βιβλιοπωλείο.", Tokens: tokens}
}

func TestScoreGreekSentenceQualityProDrop(t *testing.T) {
	t.Run("finite verb with Person counts as having a subject", func(t *testing.T) {
		quality := ScoreGreekSentenceQuality(greekFixture(), []int{2})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("finite verb without Person and no subject is rejected", func(t *testing.T) {
		sentence := greekFixture()
		sentence.Tokens[1].Morphology = map[string]string{"VerbForm": "Fin"}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.False(t, quality.Accepted)
		assert.Zero(t, quality.Score)
		assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("voice is not read", func(t *testing.T) {
		// A second-person singular mediopassive is tagged active. Even a
		// passive tag must not remove the Person evidence.
		sentence := greekFixture()
		sentence.Tokens[1].Morphology["Voice"] = "Pass"
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("finite dependent carrying Person counts as having a subject", func(t *testing.T) {
		// Ήταν ωραία. The root is the predicate; the copula agrees with the
		// dropped subject.
		sentence := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "Ήταν", UPOS: "AUX", Dependency: "cop", Head: 1, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
			{Surface: "ωραία", UPOS: "ADJ", Dependency: "root", Head: 1},
		}}
		quality := ScoreGreekSentenceQuality(sentence, []int{1})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("verbless fragment is rejected", func(t *testing.T) {
		sentence := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "Μια", UPOS: "DET", Dependency: "det", Head: 2},
			{Surface: "όμορφη", UPOS: "ADJ", Dependency: "amod", Head: 2},
			{Surface: "μέρα", UPOS: "NOUN", Dependency: "root", Head: 2},
		}}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.False(t, quality.Accepted)
		assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})
}

func TestScoreGreekSentenceQualityDeixis(t *testing.T) {
	t.Run("space and time adverbs count wherever they appear", func(t *testing.T) {
		for _, adverb := range []string{"εδώ", "εκεί", "τότε", "σήμερα", "χθες", "αύριο"} {
			t.Run(adverb, func(t *testing.T) {
				sentence := greekFixture()
				sentence.Tokens[3] = analyzer.Token{Surface: adverb, UPOS: "ADV", Dependency: "advmod", Head: 2}
				quality := ScoreGreekSentenceQuality(sentence, []int{2})
				assert.Contains(t, quality.Reasons, reasonDeicticContext)
			})
		}
	})

	t.Run("the demonstratives count as sentence openers", func(t *testing.T) {
		for _, opener := range []string{"Αυτός", "Αυτή", "Αυτό"} {
			t.Run(opener, func(t *testing.T) {
				sentence := greekFixture()
				sentence.Tokens[0] = analyzer.Token{Surface: opener, UPOS: "DET", Dependency: "det", Head: 2}
				quality := ScoreGreekSentenceQuality(sentence, []int{2})
				assert.Contains(t, quality.Reasons, reasonDeicticContext)
			})
		}
	})

	t.Run("a non-initial demonstrative is not an opener", func(t *testing.T) {
		sentence := greekFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "αυτό", UPOS: "DET", Dependency: "det", Head: 4}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("a dialogue dash does not hide the opener", func(t *testing.T) {
		dashed := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "—", UPOS: "PUNCT", Dependency: "punct", Head: 2},
			{Surface: "Αυτός", UPOS: "DET", Dependency: "det", Head: 3},
			{Surface: "αγόρασε", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Fin", "Person": "3"}},
		}}
		quality := ScoreGreekSentenceQuality(dashed, []int{2})
		assert.Contains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("weak clitics never count", func(t *testing.T) {
		for _, clitic := range []string{"μου", "μού", "σου", "του", "της", "μας", "σας", "τους", "με", "σε", "τον", "την", "το", "τα", "τις"} {
			t.Run(clitic, func(t *testing.T) {
				sentence := greekFixture()
				sentence.Tokens[3] = analyzer.Token{Surface: clitic, UPOS: "PRON", Dependency: "obj", Head: 2, Morphology: map[string]string{"PronType": "Prs", "Person": "3", "Case": "Acc"}}
				quality := ScoreGreekSentenceQuality(sentence, []int{2})
				assert.NotContains(t, quality.Reasons, reasonDeicticContext)
			})
		}
	})

	t.Run("an apostrophe clitic never counts", func(t *testing.T) {
		sentence := greekFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "Μ'", UPOS: "PRON", Dependency: "obj", Head: 2, Morphology: map[string]string{"PronType": "Prs", "Person": "1", "Case": "Acc"}}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("a strong personal pronoun counts", func(t *testing.T) {
		sentence := greekFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "εγώ", UPOS: "PRON", Dependency: "nsubj", Head: 2, Morphology: map[string]string{"PronType": "Prs", "Person": "1", "Case": "Nom"}}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.Contains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("a non-initial strong pronoun still counts", func(t *testing.T) {
		sentence := greekFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "αυτόν", UPOS: "PRON", Dependency: "obj", Head: 2, Morphology: map[string]string{"PronType": "Prs", "Person": "3", "Case": "Acc"}}
		quality := ScoreGreekSentenceQuality(sentence, []int{2})
		assert.Contains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("German and Italian deixis do not apply to Greek", func(t *testing.T) {
		for _, surface := range []string{"heute", "questo"} {
			sentence := greekFixture()
			sentence.Tokens[0] = analyzer.Token{Surface: surface, UPOS: "ADV", Dependency: "advmod", Head: 2}
			quality := ScoreGreekSentenceQuality(sentence, []int{2})
			assert.NotContains(t, quality.Reasons, reasonDeicticContext, surface)
		}
	})
}

// TestScoreFrenchSentenceQualityAcceptsAllSubjectRelations pins the French
// knock-out's wider subject evidence: the analyzer marks impersonal subjects
// expl:subj (*il y a*, *il faut*) and causative subjects nsubj:caus (*il a fait
// réparer*) with subtypes the German test does not count.
func TestScoreFrenchSentenceQualityAcceptsAllSubjectRelations(t *testing.T) {
	for _, relation := range []string{"nsubj", "nsubj:pass", "nsubj:caus", "csubj", "csubj:pass", "expl:subj"} {
		t.Run(relation, func(t *testing.T) {
			sentence := frenchFixture()
			sentence.Tokens[2].Dependency = relation
			quality := ScoreFrenchSentenceQuality(sentence, []int{2})
			assert.True(t, quality.Accepted)
			assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
		})
	}

	t.Run("a non-subject expletive is not subject evidence", func(t *testing.T) {
		sentence := frenchFixture()
		sentence.Tokens[2].Dependency = "expl:comp"
		quality := ScoreFrenchSentenceQuality(sentence, []int{2})
		assert.False(t, quality.Accepted)
		assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})

	t.Run("a causative finite auxiliary under the root counts", func(t *testing.T) {
		// Il a fait réparer sa voiture. The root is the infinitive; the
		// finite auxiliary carrying the causative subject is its dependent.
		sentence := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "Il", UPOS: "PRON", Dependency: "nsubj:caus", Head: 3},
			{Surface: "a", UPOS: "AUX", Dependency: "aux:tense", Head: 3, Morphology: map[string]string{"VerbForm": "Fin"}},
			{Surface: "fait", UPOS: "AUX", Dependency: "aux:caus", Head: 3, Morphology: map[string]string{"VerbForm": "Part"}},
			{Surface: "réparer", UPOS: "VERB", Dependency: "root", Head: 3, Morphology: map[string]string{"VerbForm": "Inf"}},
			{Surface: "sa", UPOS: "DET", Dependency: "det", Head: 5},
			{Surface: "voiture", UPOS: "NOUN", Dependency: "obj", Head: 3},
		}}
		quality := ScoreFrenchSentenceQuality(sentence, []int{5})
		assert.True(t, quality.Accepted)
		assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
	})
}

// TestScoreFrenchSentenceQualityDeixis pins the French deictic openers and the
// limits the German and Italian lists share: only a sentence-initial opener
// counts, a dialogue dash does not hide it, and the German list does not apply.
func TestScoreFrenchSentenceQualityDeixis(t *testing.T) {
	for _, opener := range []string{"Ceci", "Cela", "Ça", "Ici", "Là", "Alors"} {
		t.Run(opener, func(t *testing.T) {
			deictic := frenchFixture()
			deictic.Tokens[0] = analyzer.Token{Surface: opener, UPOS: "ADV", Dependency: "advmod", Head: 2}
			neutral := frenchFixture()
			gotDeictic := ScoreFrenchSentenceQuality(deictic, []int{2})
			gotNeutral := ScoreFrenchSentenceQuality(neutral, []int{2})
			assert.Greater(t, gotNeutral.Score, gotDeictic.Score)
			assert.Contains(t, gotDeictic.Reasons, reasonDeicticContext)
			assert.NotContains(t, gotNeutral.Reasons, reasonDeicticContext)
		})
	}

	t.Run("a non-initial occurrence is not a deictic opener", func(t *testing.T) {
		sentence := frenchFixture()
		sentence.Tokens[3] = analyzer.Token{Surface: "alors", UPOS: "ADV", Dependency: "advmod", Head: 2}
		quality := ScoreFrenchSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("a dialogue dash does not hide the opener", func(t *testing.T) {
		dashed := analyzer.Sentence{Tokens: []analyzer.Token{
			{Surface: "—", UPOS: "PUNCT", Dependency: "punct", Head: 3},
			{Surface: "Alors", UPOS: "ADV", Dependency: "advmod", Head: 3},
			{Surface: "il", UPOS: "PRON", Dependency: "nsubj", Head: 3},
			{Surface: "mangeait", UPOS: "VERB", Dependency: "root", Head: 3, Morphology: map[string]string{"VerbForm": "Fin"}},
		}}
		quality := ScoreFrenchSentenceQuality(dashed, []int{3})
		assert.Contains(t, quality.Reasons, reasonDeicticContext)
	})

	t.Run("German deixis does not apply to French", func(t *testing.T) {
		sentence := frenchFixture()
		sentence.Tokens[0] = analyzer.Token{Surface: "heute", UPOS: "ADV", Dependency: "advmod", Head: 2}
		quality := ScoreFrenchSentenceQuality(sentence, []int{2})
		assert.NotContains(t, quality.Reasons, reasonDeicticContext)
	})
}

// TestScoreSentenceQualityAcceptsFiniteVerbBelowTheRoot pins #2219: UD German
// roots a compound tense at its participle or infinitive and a copula sentence
// at its predicate, so the finite verb is a direct dependent of the root.
func TestScoreSentenceQualityAcceptsFiniteVerbBelowTheRoot(t *testing.T) {
	finite := map[string]string{"VerbForm": "Fin"}
	tests := []struct {
		name   string
		tokens []analyzer.Token
	}{
		{name: "perfect with auxiliary", tokens: []analyzer.Token{ // Du bist gestolpert.
			{Surface: "Du", UPOS: "PRON", Dependency: "nsubj", Head: 2},
			{Surface: "bist", UPOS: "AUX", Dependency: "aux", Head: 2, Morphology: finite},
			{Surface: "gestolpert", UPOS: "VERB", Dependency: "root", Head: 2, Morphology: map[string]string{"VerbForm": "Part"}},
		}},
		{name: "passive auxiliary", tokens: []analyzer.Token{ // Das Haus wurde gebaut.
			{Surface: "Das", UPOS: "DET", Dependency: "det", Head: 1},
			{Surface: "Haus", UPOS: "NOUN", Dependency: "nsubj:pass", Head: 3},
			{Surface: "wurde", UPOS: "AUX", Dependency: "aux:pass", Head: 3, Morphology: finite},
			{Surface: "gebaut", UPOS: "VERB", Dependency: "root", Head: 3, Morphology: map[string]string{"VerbForm": "Part"}},
		}},
		{name: "copula", tokens: []analyzer.Token{ // Er ist müde.
			{Surface: "Er", UPOS: "PRON", Dependency: "nsubj", Head: 2},
			{Surface: "ist", UPOS: "AUX", Dependency: "cop", Head: 2, Morphology: finite},
			{Surface: "müde", UPOS: "ADJ", Dependency: "root", Head: 2},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			quality := ScoreSentenceQuality(analyzer.Sentence{Tokens: test.tokens}, []int{len(test.tokens) - 1})
			assert.True(t, quality.Accepted)
			assert.NotContains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
		})
	}
}

func TestScoreSentenceQualityRejectsVerblessFragment(t *testing.T) {
	// Offenbar eine Falle.
	tokens := []analyzer.Token{
		{Surface: "Offenbar", UPOS: "ADV", Dependency: "advmod", Head: 2},
		{Surface: "eine", UPOS: "DET", Dependency: "det", Head: 2},
		{Surface: "Falle", UPOS: "NOUN", Dependency: "root", Head: 2},
	}
	quality := ScoreSentenceQuality(analyzer.Sentence{Tokens: tokens}, []int{2})
	assert.False(t, quality.Accepted)
	assert.Contains(t, quality.Reasons, reasonNoFiniteVerbAndSubject)
}

func TestScoreSentenceQualityRejectsFiniteVerbOutsideTheRootClause(t *testing.T) {
	// A finite verb and subject inside a dependent clause of a verbless root.
	tokens := []analyzer.Token{
		{Surface: "Wasser", UPOS: "NOUN", Dependency: "root", Head: 0},
		{Surface: "die", UPOS: "PRON", Dependency: "nsubj", Head: 3},
		{Surface: "trinken", UPOS: "VERB", Dependency: "xcomp", Head: 3},
		{Surface: "wollen", UPOS: "VERB", Dependency: "acl", Head: 4, Morphology: map[string]string{"VerbForm": "Fin"}},
		{Surface: "Wesen", UPOS: "NOUN", Dependency: "conj", Head: 0},
	}
	quality := ScoreSentenceQuality(analyzer.Sentence{Tokens: tokens}, []int{0})
	assert.False(t, quality.Accepted)
}

func TestFiniteRootRequiresDirectSubject(t *testing.T) {
	sentence := fixtureSentence(12)
	sentence.Tokens[2].Head = 5
	quality := ScoreSentenceQuality(sentence, []int{2})
	require.False(t, quality.Accepted)
}
