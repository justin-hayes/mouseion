package domain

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

// ParseUPOS reads an incoming part-of-speech tag (#3721). It recognises the 17
// UD v2 spellings exactly and the empty tag; every other input — an unknown
// tag, a wrong-case spelling, or one carrying padding — comes back unchanged
// with false. The parse does not normalise: callers keep their existing
// comparison rules, so for example enrichment's contentPOS still trims and
// upper-cases before excluding SPACE. Switches go over the typed value, and
// when the second result is false the boundary logs the raw value and its own
// source once per run (the parse does not know where the tag came from).
// Out-of-set tags are never rewritten to X; Stanza's SPACE and pooled idiom
// values such as NOUN+VERB pass through unchanged, taking each switch's
// existing fall-through path.
func ParseUPOS(tag string) (UPOS, bool) {
	upos := UPOS(tag)
	switch upos {
	case UPOSAdjective, UPOSAdposition, UPOSAdverb, UPOSAuxiliaryVerb,
		UPOSCoordinatingConjunction, UPOSDeterminer, UPOSInterjection, UPOSNoun,
		UPOSNumeral, UPOSParticle, UPOSPronoun, UPOSProperNoun, UPOSPunctuation,
		UPOSSubordinatingConjunction, UPOSSymbol, UPOSVerb, UPOSOther:
		return upos, true
	case "":
		return "", true
	}
	return upos, false
}
