package canonicalization

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

const (
	// FrenchProfileName and FrenchProfileVersion identify the normalization
	// profile registered for the fr language. FrenchProfileVersion equals the
	// producer's FRENCH_NORMALIZATION_VERSION, the version stamped on every
	// French analysis, so Lookup by a stamped version always resolves. Every
	// change that raises the producer's French version raises this constant to
	// match and keeps the previous version registered in the default registry
	// (frenchHistoricalVersions); TestFrenchProfileVersionMatchesProducer
	// fails otherwise. The canonical-lemma normalization is the same in every
	// version; the versions differ in the producer's analysis only.
	//
	// Version 1 stays registered for reproducible historical analysis. Version
	// 2 records the dialogue segmentation that keeps an en dash or horizontal
	// bar with the line it introduces. Version 3 keeps Multiword tokens in the
	// analysis (ADR 0150). Version 4 adds Named entities (ADR 0148). Version 5
	// retags a written ordinal (*XIXe*, *2e*, *IIIe*) NUM so it is never
	// vocabulary, while a spelled-out ordinal stays an adjective. Version 6
	// gives a known analyzer lemma error its reviewed canonical lemma from the
	// surface+UPOS+morphology exception table (*tue* -> *taire*, *crû* ->
	// *croître*, *faire semblant* -> NOUN *semblant*). Version 7 rejoins a
	// sentence the producer's tokenizer splits after a semicolon when the next
	// one starts lower-case in the same paragraph. Version 8 retags a negative
	// *plus* as PART. Version 9 rejoins a French compound the analyzer split at
	// a hyphen or apostrophe when the joined written form is a committed
	// dictionary headword (*rendez-vous*, *presqu'île*, *entr'ouvrit*), using
	// the dictionary's current headword as the canonical lemma. Version 10
	// splits a hyphenated imperative cluster the analyzer left whole into its
	// verb and clitic words (*Donne-le-moi*, *Attends-moi*, *Vas-y*,
	// *Prends-en*), guarded by the same dictionary headword and by the French
	// Study frequency table.
	FrenchProfileName    = "french"
	FrenchProfileVersion = "10"

	// frenchLanguage is the base language tag the profile serves and the
	// language the registry treats as a dedicated-profile language.
	frenchLanguage = "fr"

	// rightSingleQuotationMark is the typographic apostrophe French and Italian
	// text use for elision and inside forms such as aujourd'hui and po'.
	rightSingleQuotationMark = "\u2019"
	// asciiApostrophe is the canonical spelling the French and Italian profiles
	// fold the typographic apostrophe to, so the two spellings share one
	// identity.
	asciiApostrophe = "'"
)

// frenchHistoricalVersions are the earlier French profile versions that stay
// registered so an analysis stamped with one can still be reproduced. They are
// contiguous from version 1 to the active profile version.
var frenchHistoricalVersions = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}

// FrenchProfile derives vocabulary identity keys for French. It applies NFC
// normalization and full Unicode case folding while keeping accents
// significant, so où and ou, and sûr and sur, stay distinct. In the canonical
// lemma only, U+2019 RIGHT SINGLE QUOTATION MARK folds to U+0027 APOSTROPHE and
// Unicode punctuation and symbol decoration is stripped from the lemma's edges,
// the same cleaning the producer applies. Raw lemmas and source text are never
// rewritten.
type FrenchProfile struct{ version string }

func French() FrenchProfile        { return FrenchProfile{} }
func (FrenchProfile) Name() string { return FrenchProfileName }
func (p FrenchProfile) Version() string {
	if p.version == "" {
		return FrenchProfileVersion
	}
	return p.version
}
func (FrenchProfile) Language() string { return frenchLanguage }
func (FrenchProfile) Canonical(value string) string {
	// Clean the edges before and after normalizing, exactly as the producer
	// does: the analyzer may leave decoration separated by whitespace
	// (*« S. »*), and the second clean removes what the first exposed.
	value = cleanLemmaEdges(value)
	value = unicodeCasefold.String(norm.NFC.String(value))
	value = strings.Join(strings.Fields(value), " ")
	value = cleanLemmaEdges(value)
	return strings.ReplaceAll(value, rightSingleQuotationMark, asciiApostrophe)
}
