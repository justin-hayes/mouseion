package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUPOSValuesAreStable(t *testing.T) {
	t.Parallel()
	for upos, want := range map[UPOS]string{
		UPOSAdjective:                "ADJ",
		UPOSAdposition:               "ADP",
		UPOSAdverb:                   "ADV",
		UPOSAuxiliaryVerb:            "AUX",
		UPOSCoordinatingConjunction:  "CCONJ",
		UPOSDeterminer:               "DET",
		UPOSInterjection:             "INTJ",
		UPOSNoun:                     "NOUN",
		UPOSNumeral:                  "NUM",
		UPOSParticle:                 "PART",
		UPOSPronoun:                  "PRON",
		UPOSProperNoun:               "PROPN",
		UPOSPunctuation:              "PUNCT",
		UPOSSubordinatingConjunction: "SCONJ",
		UPOSSymbol:                   "SYM",
		UPOSVerb:                     "VERB",
		UPOSOther:                    "X",
	} {
		t.Run(string(upos), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, string(upos))
		})
	}
}

func TestParseUPOSAcceptsEveryTagAndKeepsOutOfSetTagsRaw(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		want  UPOS
		inSet bool
	}{
		"ADJ":   {UPOSAdjective, true},
		"ADP":   {UPOSAdposition, true},
		"ADV":   {UPOSAdverb, true},
		"AUX":   {UPOSAuxiliaryVerb, true},
		"CCONJ": {UPOSCoordinatingConjunction, true},
		"DET":   {UPOSDeterminer, true},
		"INTJ":  {UPOSInterjection, true},
		"NOUN":  {UPOSNoun, true},
		"NUM":   {UPOSNumeral, true},
		"PART":  {UPOSParticle, true},
		"PRON":  {UPOSPronoun, true},
		"PROPN": {UPOSProperNoun, true},
		"PUNCT": {UPOSPunctuation, true},
		"SCONJ": {UPOSSubordinatingConjunction, true},
		"SYM":   {UPOSSymbol, true},
		"VERB":  {UPOSVerb, true},
		"X":     {UPOSOther, true},
		// Wrong case is accepted because UPOS comparisons are trimmed and
		// upper-cased today.
		"noun":     {UPOSNoun, true},
		"  verb  ": {UPOSVerb, true},
		// An empty UPOS is meaningful: an Idiom has none, and it is a wildcard
		// in a vocabulary identity.
		"": {"", true},
		// Out-of-set tags are kept raw and reported, never rewritten to X.
		"SPACE":     {"SPACE", false},
		"NOUN+VERB": {"NOUN+VERB", false},
		"maybe":     {"maybe", false},
		// An out-of-set tag keeps its casing and padding, so callers compare
		// it exactly.
		" space ": {" space ", false},
	}

	for tag, tc := range tests {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			upos, inSet := ParseUPOS(tag)
			assert.Equal(t, tc.want, upos)
			assert.Equal(t, tc.inSet, inSet, tag)
		})
	}
}
