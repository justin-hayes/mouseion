package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestVocabularyPartsOfSpeechIsTheFixedSortedSet(t *testing.T) {
	want := []string{"ADJ", "ADV", "NOUN", "VERB"}
	got := VocabularyPartsOfSpeech()
	assert.Equal(t, want, got)

	got[0] = "PROPN"
	assert.Equal(t, want, VocabularyPartsOfSpeech(), "the accessor returns a copy")
}

func TestOccurrenceEligibleAdmitsVocabularyPartsOfSpeech(t *testing.T) {
	for _, upos := range []string{"NOUN", "VERB", "ADJ", "ADV", " noun ", "verb"} {
		assert.True(t, OccurrenceEligible("de", "Haus", UPOS(upos), "root"), upos)
	}
	for _, upos := range []string{"", "DET", "PRON", "PROPN", "CCONJ", "ADP", "SCONJ", "PUNCT"} {
		assert.False(t, OccurrenceEligible("de", "Haus", UPOS(upos), "root"), upos)
	}
}

func TestOccurrenceEligibleRejectsSeparableParticlesButKeepsAdverbs(t *testing.T) {
	assert.False(t, OccurrenceEligible("de", "auf", "ADV", SeparablePrefixDependency), "a separable particle is not a word of its own")
	assert.True(t, OccurrenceEligible("de", "dort", "ADV", "advmod"), "a true adverb stays vocabulary")
}

func TestOccurrenceEligibleRequiresAnAdmissibleLemma(t *testing.T) {
	assert.False(t, OccurrenceEligible("de", "1234", "NOUN", "root"), "a lemma needs a letter")
	assert.False(t, OccurrenceEligible("la", "m.", "NOUN", "root"), "a Latin abbreviation is inadmissible")
	assert.False(t, OccurrenceEligible("la", "λόγος", "NOUN", "root"), "a Greek-script lemma is inadmissible in Latin")
	assert.True(t, OccurrenceEligible("la", "rex", "NOUN", "root"))
}

// TestOccurrenceEligibleRejectsLatinScriptLemmasInGreek covers the modern-Greek
// script rule (#3943): a Latin-script loanword stays in the text but never
// becomes vocabulary, while Greek lemmas with a diaeresis or final sigma do.
func TestOccurrenceEligibleRejectsLatinScriptLemmasInGreek(t *testing.T) {
	assert.False(t, OccurrenceEligible("el", "email", "NOUN", "obj"))
	assert.False(t, OccurrenceEligible("el-GR", "email", "NOUN", "obj"))
	assert.True(t, OccurrenceEligible("el", "προϊόν", "NOUN", "obj"), "a diaeresis is a combining mark, not a foreign letter")
	assert.True(t, OccurrenceEligible("el", "δάσκαλος", "NOUN", "root"), "a final sigma is a Greek letter")
	assert.True(t, OccurrenceEligible("el", "ίντερνετ", "NOUN", "nsubj"))
	assert.True(t, OccurrenceEligible("de", "email", "NOUN", "obj"), "other languages are unaffected")
	assert.True(t, OccurrenceEligible("it", "email", "NOUN", "obj"), "other languages are unaffected")
}

func TestOccurrenceEligibleExcludesFrenchNegationAdverbs(t *testing.T) {
	assert.False(t, OccurrenceEligible("fr", "ne", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("fr-FR", "pas", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("fr", "pas", "NOUN", "obj"), "NOUN pas stays eligible")
	assert.True(t, OccurrenceEligible("fr", "près", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("fr", "où", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("de", "pas", "ADV", "advmod"), "other languages are unaffected")
}

// agdtRelations is the AGDT relation inventory a native Greek run stores in
// Dependency. None of them is compound:prt, so none excludes an occurrence.
var agdtRelations = []string{"ATR", "ADV", "OBJ", "AuxY", "SBJ", "PRED", "AuxK", "AuxX", "AuxP", "COORD", "AuxC", "AuxZ", "PNOM", "ExD", "OCOMP", "ATV", "AtvV", "AuxG", "APOS"}

// TestOccurrenceEligibleExcludesItalianFunctionWords covers the closed-list
// words that would otherwise pass the part-of-speech filter: non, mica and
// eccetera as ADV, and né as CCONJ (#3876). Content words and the homograph
// pure stay eligible.
func TestOccurrenceEligibleExcludesItalianFunctionWords(t *testing.T) {
	for _, word := range []string{"non", "mica", "eccetera", "né"} {
		assert.False(t, OccurrenceEligible("it", word, "ADV", "advmod"), word)
	}
	assert.False(t, OccurrenceEligible("it-IT", "né", "CCONJ", "cc"), "the reviewed corpus reads né as a conjunction")
	assert.False(t, OccurrenceEligible("it", "né", "ADV", "advmod"), "the pinned treebank tags né a negation adverb")
	assert.False(t, OccurrenceEligible("it", "non", "ADV", "neg"), "negation is a function word too")

	assert.True(t, OccurrenceEligible("it", "casa", "NOUN", "obj"), "a content noun stays eligible")
	assert.True(t, OccurrenceEligible("it", "caffè", "NOUN", "obj"))
	assert.True(t, OccurrenceEligible("it", "puro", "ADJ", "amod"), "the content adjective stays eligible")
	assert.True(t, OccurrenceEligible("it", "pure", "ADV", "advmod"), "the adverbial particle is not a listed word")
	assert.True(t, OccurrenceEligible("de", "non", "ADV", "advmod"), "other languages are unaffected")
	assert.True(t, OccurrenceEligible("it", "ne", "ADV", "advmod"), "French ne is scoped to French")
}

func TestOccurrenceEligibleIgnoresAGDTRelationsForGreek(t *testing.T) {
	for _, relation := range agdtRelations {
		t.Run(relation, func(t *testing.T) {
			assert.True(t, OccurrenceEligible("grc", "λόγος", "NOUN", relation), "an AGDT label never makes a Greek noun ineligible")
			assert.True(t, OccurrenceEligible("grc", "λέγω", "VERB", relation))
			assert.False(t, OccurrenceEligible("grc", "καί", "CCONJ", relation), "the part of speech still decides")
		})
	}
}

// TestOccurrenceEligibleExcludesModernGreekFunctionWords covers the closed-list
// particles δε, μα and καν (#3936). The interrogative adverbs stay eligible,
// a content-word homograph keeps its other part of speech, and other languages
// are unchanged.
func TestOccurrenceEligibleExcludesModernGreekFunctionWords(t *testing.T) {
	for _, word := range []string{"δε", "μα", "καν"} {
		assert.False(t, OccurrenceEligible("el", word, "ADV", "advmod"), word)
	}
	assert.False(t, OccurrenceEligible("el-GR", "καν", "adv", "advmod"), "the locale tag normalizes to el")

	for _, word := range []string{"πού", "πώς", "πότε", "πριν", "ως"} {
		assert.True(t, OccurrenceEligible("el", word, "ADV", "advmod"), word)
	}
	assert.True(t, OccurrenceEligible("el", "και", "ADV", "advmod"), "και is not on the ADV list")

	assert.True(t, OccurrenceEligible("el", "δε", "NOUN", "obj"), "a content-word homograph stays eligible")
	assert.True(t, OccurrenceEligible("el", "μα", "VERB", "root"))
	assert.True(t, OccurrenceEligible("el", "καν", "ADJ", "amod"))

	assert.False(t, OccurrenceEligible("grc", "καί", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("la", "non", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("de", "non", "ADV", "advmod"), "other languages are unaffected")
	assert.True(t, OccurrenceEligible("de", "δε", "ADV", "advmod"), "the Greek words are scoped to Greek")
}

func TestOccurrenceEligibleExcludesGreekAndLatinFunctionWords(t *testing.T) {
	assert.False(t, OccurrenceEligible("grc", "δέ", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("grc", "καί", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("grc", "οὐ", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("grc", "ὡς", "ADV", "advmod"), "a real adverb stays eligible")
	assert.True(t, OccurrenceEligible("grc", "λόγος", "NOUN", "obj"))

	assert.False(t, OccurrenceEligible("la", "non", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("la", "et", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("la", "uero", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("la", "uero", "VERB", "root"), "a content-word homograph stays eligible")
	assert.True(t, OccurrenceEligible("la", "nunc", "ADV", "advmod"), "a real adverb stays eligible")
	assert.True(t, OccurrenceEligible("la", "rex", "NOUN", "nsubj"))
}
