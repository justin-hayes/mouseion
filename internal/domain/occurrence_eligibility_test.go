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
		assert.True(t, OccurrenceEligible("de", "Haus", upos, "root"), upos)
	}
	for _, upos := range []string{"", "DET", "PRON", "PROPN", "CCONJ", "ADP", "SCONJ", "PUNCT"} {
		assert.False(t, OccurrenceEligible("de", "Haus", upos, "root"), upos)
	}
}

func TestOccurrenceEligibleRejectsSeparableParticlesButKeepsAdverbs(t *testing.T) {
	assert.False(t, OccurrenceEligible("de", "auf", "ADV", SeparablePrefixDependency), "a separable particle is not a word of its own")
	assert.True(t, OccurrenceEligible("de", "dort", "ADV", "advmod"), "a true adverb stays vocabulary")
}

func TestOccurrenceEligibleRejectsRecoveredAdvmodParticles(t *testing.T) {
	// The analyzer gives a separable particle recovered from an advmod dependent
	// the compound:prt relation before any consumer sees it (ADR 0113), so the
	// rule rejects it like any other particle. The same lemma as a true adverb
	// of the base verb stays eligible.
	assert.False(t, OccurrenceEligible("de", "fern", "ADV", SeparablePrefixDependency))
	assert.True(t, OccurrenceEligible("de", "fern", "ADV", "advmod"))
}

func TestOccurrenceEligibleRequiresAnAdmissibleLemma(t *testing.T) {
	assert.False(t, OccurrenceEligible("de", "1234", "NOUN", "root"), "a lemma needs a letter")
	assert.False(t, OccurrenceEligible("la", "m.", "NOUN", "root"), "a Latin abbreviation is inadmissible")
	assert.False(t, OccurrenceEligible("la", "λόγος", "NOUN", "root"), "a Greek-script lemma is inadmissible in Latin")
	assert.True(t, OccurrenceEligible("la", "rex", "NOUN", "root"))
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

func TestOccurrenceEligibleIgnoresAGDTRelationsForGreek(t *testing.T) {
	for _, relation := range agdtRelations {
		t.Run(relation, func(t *testing.T) {
			assert.True(t, OccurrenceEligible("grc", "λόγος", "NOUN", relation), "an AGDT label never makes a Greek noun ineligible")
			assert.True(t, OccurrenceEligible("grc", "λέγω", "VERB", relation))
			assert.False(t, OccurrenceEligible("grc", "καί", "CCONJ", relation), "the part of speech still decides")
		})
	}
}

func TestOccurrenceEligibleKeepsModernGreekFunctionWords(t *testing.T) {
	assert.True(t, OccurrenceEligible("el", "και", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("grc", "καί", "ADV", "advmod"))
	assert.False(t, OccurrenceEligible("la", "non", "ADV", "advmod"))
	assert.True(t, OccurrenceEligible("de", "non", "ADV", "advmod"))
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
