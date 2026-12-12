package domain

import "strings"

// UPOS is a Universal Dependencies part-of-speech tag (the UD v2 UPOS
// vocabulary). The zero value is the empty tag, which is meaningful: an Idiom
// has no part of speech, and an empty UPOS is a wildcard in a vocabulary
// identity. The 17 non-empty tags are the closed set ParseUPOS recognises.
type UPOS string

const (
	UPOSAdjective                UPOS = "ADJ"
	UPOSAdposition               UPOS = "ADP"
	UPOSAdverb                   UPOS = "ADV"
	UPOSAuxiliaryVerb            UPOS = "AUX"
	UPOSCoordinatingConjunction  UPOS = "CCONJ"
	UPOSDeterminer               UPOS = "DET"
	UPOSInterjection             UPOS = "INTJ"
	UPOSNoun                     UPOS = "NOUN"
	UPOSNumeral                  UPOS = "NUM"
	UPOSParticle                 UPOS = "PART"
	UPOSPronoun                  UPOS = "PRON"
	UPOSProperNoun               UPOS = "PROPN"
	UPOSPunctuation              UPOS = "PUNCT"
	UPOSSubordinatingConjunction UPOS = "SCONJ"
	UPOSSymbol                   UPOS = "SYM"
	UPOSVerb                     UPOS = "VERB"
	UPOSOther                    UPOS = "X"
)

// ParseUPOS reads an incoming part-of-speech tag (#3721). It trims and
// upper-cases the input, matching the comparison boundaries that already do so
// (OccurrenceEligible, IsAdmissibleLemma, the lexical filter), so "noun" and
// "  VERB  " resolve to their typed constants. The second result is true when
// the tag is one of the 17 constants or empty; it is false when the tag is
// out of that closed set, meaning the caller should report it once per run,
// naming the value and its own source (the parse function does not know where
// the tag came from). An out-of-set tag is kept exactly as received, casing and
// padding included and never rewritten (Stanza's SPACE and pooled idiom values
// such as NOUN+VERB pass through), so callers compare it exactly rather than
// assuming normalisation, and each switch takes its existing fall-through path.
func ParseUPOS(tag string) (UPOS, bool) {
	normalized := UPOS(strings.ToUpper(strings.TrimSpace(tag)))
	switch normalized {
	case UPOSAdjective, UPOSAdposition, UPOSAdverb, UPOSAuxiliaryVerb,
		UPOSCoordinatingConjunction, UPOSDeterminer, UPOSInterjection, UPOSNoun,
		UPOSNumeral, UPOSParticle, UPOSPronoun, UPOSProperNoun, UPOSPunctuation,
		UPOSSubordinatingConjunction, UPOSSymbol, UPOSVerb, UPOSOther:
		return normalized, true
	case "":
		return "", true
	}
	return UPOS(tag), false
}
