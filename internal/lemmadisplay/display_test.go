package lemmadisplay

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestFormat(t *testing.T) {
	tests := []struct {
		name, language, lemma, want string
		upos                        domain.UPOS
	}{
		{name: "German noun", language: "de", lemma: "haus", upos: "NOUN", want: "Haus"},
		{name: "German noun locale", language: "de-DE", lemma: "überraschung", upos: "NOUN", want: "Überraschung"},
		{name: "German verb", language: "de", lemma: "gehen", upos: "VERB", want: "gehen"},
		{name: "German proper noun", language: "de", lemma: "goethe", upos: "PROPN", want: "goethe"},
		{name: "German adjective", language: "de", lemma: "schnell", upos: "ADJ", want: "schnell"},
		{name: "Greek final sigma", language: "grc", lemma: "πᾶσ", upos: "ADJ", want: "πᾶς"},
		{name: "Greek locale final sigma", language: "grc-GR", lemma: "λόγοσ", upos: "NOUN", want: "λόγος"},
		{name: "Greek medial sigma stays", language: "grc", lemma: "σοφόσ", upos: "ADJ", want: "σοφός"},
		{name: "Greek already final", language: "grc", lemma: "λόγος", upos: "NOUN", want: "λόγος"},
		{name: "Greek one-letter sigma", language: "grc", lemma: "σ", upos: "X", want: "ς"},
		{name: "Greek all caps keeps capital sigma", language: "grc", lemma: "ΔΑΣΚΑΛΟΣ", upos: "NOUN", want: "ΔΑΣΚΑΛΟΣ"},
		{name: "Modern Greek final sigma", language: "el", lemma: "δάσκαλοσ", upos: "NOUN", want: "δάσκαλος"},
		{name: "Modern Greek final sigma on an adverb", language: "el", lemma: "χθεσ", upos: "ADV", want: "χθες"},
		{name: "Modern Greek final sigma on an adjective", language: "el", lemma: "νέοσ", upos: "ADJ", want: "νέος"},
		{name: "Modern Greek final sigma on an interrogative", language: "el", lemma: "πώσ", upos: "ADV", want: "πώς"},
		{name: "Modern Greek locale final sigma", language: "el-GR", lemma: "δάσκαλοσ", upos: "NOUN", want: "δάσκαλος"},
		{name: "Modern Greek medial sigma stays", language: "el", lemma: "σπίτι", upos: "NOUN", want: "σπίτι"},
		{name: "Modern Greek medial sigma stays before a final one", language: "el", lemma: "πόσοσ", upos: "ADJ", want: "πόσος"},
		{name: "Modern Greek already final stays", language: "el", lemma: "δάσκαλος", upos: "NOUN", want: "δάσκαλος"},
		{name: "Modern Greek one-letter sigma", language: "el", lemma: "σ", upos: "X", want: "ς"},
		{name: "Modern Greek all caps keeps capital sigma", language: "el", lemma: "ΔΑΣΚΑΛΟΣ", upos: "NOUN", want: "ΔΑΣΚΑΛΟΣ"},
		{name: "Modern Greek final sigma before punctuation", language: "el", lemma: "λόγοσ,", upos: "NOUN", want: "λόγος,"},
		{name: "non-Greek keeps sigma", language: "en", lemma: "πᾶσ", upos: "ADJ", want: "πᾶσ"},
		{name: "non-German noun", language: "en", lemma: "house", upos: "NOUN", want: "house"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Format(tt.language, tt.lemma, tt.upos), "Format(%q, %q, %q)", tt.language, tt.lemma, tt.upos)
		})
	}
}
