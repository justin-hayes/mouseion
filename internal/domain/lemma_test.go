package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsLemma(t *testing.T) {
	for _, value := range []string{"Haus", "Straße", "l'acqua", "l’acqua", "città", "B2"} {
		assert.True(t, IsLemma(value), value)
	}
	for _, value := range []string{"", " ", "5", "123.4", "—", "'", "💡"} {
		assert.False(t, IsLemma(value), value)
	}
}

func TestIsVocabularyStopword(t *testing.T) {
	tests := []struct {
		name                  string
		language, lemma, upos string
		want                  bool
	}{
		{"French ADV ne", "fr", "ne", "ADV", true},
		{"French locale ADV ne", "fr-FR", "ne", "ADV", true},
		{"French ADV n' lemmatizes to ne", "fr", "ne", "adv", true},
		{"French ADV pas", "fr", "pas", "ADV", true},
		{"French ADV non", "fr", "non", "ADV", true},
		{"French ADV point", "fr", "point", "ADV", true},
		{"French ADV que", "fr", "que", "ADV", true},
		{"French ADV que lower-case upos", "fr-FR", "que", "adv", true},
		{"French NOUN pas stays eligible", "fr", "pas", "NOUN", false},
		{"French NOUN point stays eligible", "fr", "point", "NOUN", false},
		{"French ADV guère stays eligible", "fr", "guère", "ADV", false},
		{"French ADV jamais stays eligible", "fr", "jamais", "ADV", false},
		{"French ADV près stays eligible", "fr", "près", "ADV", false},
		{"French ADV là stays eligible", "fr", "là", "ADV", false},
		{"French ADV où stays eligible", "fr", "où", "ADV", false},
		{"German ADV pas is unaffected", "de", "pas", "ADV", false},
		{"Italian ADV non", "it", "non", "ADV", true},
		{"Italian ADV mica", "it", "mica", "ADV", true},
		{"Italian ADV eccetera", "it", "eccetera", "ADV", true},
		{"Italian ADV eccetera lower-case upos", "it-IT", "eccetera", "adv", true},
		{"Italian CCONJ né", "it", "né", "CCONJ", true},
		{"Italian ADV né, the pinned treebank's tag", "it", "né", "ADV", true},
		{"Italian NOUN non stays eligible", "it", "non", "NOUN", false},
		{"Italian content ADJ pure", "it", "pure", "ADJ", false},
		{"Italian content NOUN caffè", "it", "caffè", "NOUN", false},
		{"German ADV non is unaffected", "de", "non", "ADV", false},
		{"Italian ADV ne is not a French stopword", "it", "ne", "ADV", false},
		{"Greek ADV conjunction δέ", "grc", "δέ", "ADV", true},
		{"Greek ADV καί", "grc", "καί", "ADV", true},
		{"Greek ADV negation οὐ", "grc", "οὐ", "ADV", true},
		{"Greek ADV negation μή", "grc", "μή", "ADV", true},
		{"Greek ADV particle ἄν lower-case upos", "grc", "ἄν", "adv", true},
		{"Greek locale tag", "grc-GR", "γάρ", "ADV", true},
		{"Greek real adverb ὡς stays eligible", "grc", "ὡς", "ADV", false},
		{"Greek real adverb νῦν stays eligible", "grc", "νῦν", "ADV", false},
		{"Greek real adverb οὕτως stays eligible", "grc", "οὕτως", "ADV", false},
		{"Greek pronoun αὐτός stays eligible", "grc", "αὐτός", "PRON", false},
		{"Greek content homograph of a listed lemma stays eligible", "grc", "γε", "NOUN", false},
		{"Greek ADV ἤδη stays eligible", "grc", "ἤδη", "ADV", false},
		{"Modern Greek και is unaffected", "el", "και", "ADV", false},
		{"Modern Greek ADV δε", "el", "δε", "ADV", true},
		{"Modern Greek ADV μα", "el", "μα", "ADV", true},
		{"Modern Greek ADV καν", "el", "καν", "ADV", true},
		{"Modern Greek locale ADV καν lower-case upos", "el-GR", "καν", "adv", true},
		{"Modern Greek ADV δέ is unaffected", "el", "δέ", "ADV", false},
		{"Modern Greek NOUN δε stays eligible", "el", "δε", "NOUN", false},
		{"Modern Greek VERB μα stays eligible", "el", "μα", "VERB", false},
		{"Modern Greek ADJ καν stays eligible", "el", "καν", "ADJ", false},
		{"Modern Greek ADV πού stays eligible", "el", "πού", "ADV", false},
		{"Modern Greek ADV πώς stays eligible", "el", "πώς", "ADV", false},
		{"Modern Greek ADV πότε stays eligible", "el", "πότε", "ADV", false},
		{"Modern Greek ADV πριν stays eligible", "el", "πριν", "ADV", false},
		{"Modern Greek ADV ως stays eligible", "el", "ως", "ADV", false},
		{"German ADV δε is unaffected", "de", "δε", "ADV", false},
		{"Latin ADV non", "la", "non", "ADV", true},
		{"Latin ADV ne", "la", "ne", "ADV", true},
		{"Latin ADV et", "la", "et", "ADV", true},
		{"Latin ADV tamen", "la", "tamen", "ADV", true},
		{"Latin que is a CCONJ in the treebank and never listed as ADV", "la", "que", "ADV", false},
		{"Latin canonical uero (v folds to u)", "la", "uero", "ADV", true},
		{"Latin VERB homograph uero stays eligible", "la", "uero", "VERB", false},
		{"Latin NOUN homograph ne stays eligible", "la", "ne", "NOUN", false},
		{"Latin real adverb nunc stays eligible", "la", "nunc", "ADV", false},
		{"Latin real adverb ita stays eligible", "la", "ita", "ADV", false},
		{"Latin real adverb semper stays eligible", "la", "semper", "ADV", false},
		{"Latin lemma on a Greek-only entry", "la", "δέ", "ADV", false},
		{"Greek lemma on a Latin-only entry", "grc", "non", "ADV", false},
		{"German non is unaffected", "de", "non", "ADV", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsVocabularyStopword(tc.language, tc.lemma, UPOS(tc.upos)))
		})
	}
}

func TestFunctionWordLemmas(t *testing.T) {
	// The accessor spans every part of speech a language lists, so context
	// stopwords see the conjunction né the eligibility list carries too.
	assert.ElementsMatch(t, []string{"non", "mica", "eccetera", "né"}, FunctionWordLemmas("it"))
	assert.ElementsMatch(t, []string{"non", "mica", "eccetera", "né"}, FunctionWordLemmas("it-IT"))
	assert.ElementsMatch(t, []string{"ne", "pas", "non", "point", "que"}, FunctionWordLemmas("fr"))
	assert.ElementsMatch(t, []string{"δε", "μα", "καν"}, FunctionWordLemmas("el"))
	assert.ElementsMatch(t, []string{"δε", "μα", "καν"}, FunctionWordLemmas("el-GR"))
	assert.Nil(t, FunctionWordLemmas("de"), "a language without a list has none")

	got := FunctionWordLemmas("fr")
	got[0] = "casa"
	assert.ElementsMatch(t, []string{"ne", "pas", "non", "point", "que"}, FunctionWordLemmas("fr"), "the accessor returns a copy")

	gotGreek := FunctionWordLemmas("el")
	gotGreek[0] = "casa"
	assert.ElementsMatch(t, []string{"δε", "μα", "καν"}, FunctionWordLemmas("el"), "the Greek accessor returns a copy")
}

func TestIsAdmissibleLemma(t *testing.T) {
	for _, tc := range []struct {
		name, language, lemma string
		want                  bool
	}{
		{"latin word", "la", "video", true},
		{"latin with hyphen", "la", "ne-que", true},
		{"praenomen abbreviation", "la", "m.", false},
		{"digit lemma", "la", "et1", false},
		{"greek script lemma", "la", "λόγος", false},
		{"mixed script lemma", "la", "aλ", false},
		{"punctuation only", "la", "-", false},
		{"latin-script lemma in greek", "el", "email", false},
		{"greek lemma with diaeresis", "el", "προϊόν", true},
		{"greek lemma with final sigma", "el", "δάσκαλος", true},
		{"mixed script lemma in greek", "el", "eλ", false},
		{"greek keeps its rule", "grc", "λόγος", true},
		{"dot is fine outside latin", "de", "z.b.", true},
		{"digit is fine outside latin", "de", "3d", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsAdmissibleLemma(tc.language, tc.lemma))
		})
	}
}
