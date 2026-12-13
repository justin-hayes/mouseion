package canonicalization

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

//go:embed french_spelling_variants.json
var frenchSpellingVariantsData []byte

// frenchSpellingVariantsArtifactVersion is the reviewed artifact schema the
// profile embeds. A file with any other version is a programming error.
const frenchSpellingVariantsArtifactVersion = "french-spelling-variants/1"

// frenchSpellingVariantsVersion is the French normalization version that
// introduced the spelling-variant table. An analysis stamped with an earlier
// version keeps the canonical lemma it actually recorded; only a new analysis
// applies the table (ADR 0186 §8, ADR 0187 §5).
const frenchSpellingVariantsVersion = 11

type frenchSpellingVariantsPolicy struct {
	Version      string            `json:"version"`
	Equivalences map[string]string `json:"equivalences"`
}

var frenchSpellingVariantsPolicyData = func() frenchSpellingVariantsPolicy {
	var policy frenchSpellingVariantsPolicy
	if err := json.Unmarshal(frenchSpellingVariantsData, &policy); err != nil {
		panic(fmt.Errorf("canonicalization: load French spelling-variant policy: %w", err))
	}
	if policy.Version != frenchSpellingVariantsArtifactVersion {
		panic(fmt.Errorf("canonicalization: French spelling-variant policy version %q is not %q",
			policy.Version, frenchSpellingVariantsArtifactVersion))
	}
	if len(policy.Equivalences) == 0 {
		panic("canonicalization: French spelling-variant policy has no equivalences")
	}
	return policy
}()

const (
	// FrenchProfileName and FrenchProfileVersion identify the normalization
	// profile registered for the fr language. FrenchProfileVersion equals the
	// producer's FRENCH_NORMALIZATION_VERSION, the version stamped on every
	// French analysis, so Lookup by a stamped version always resolves. Every
	// change that raises the producer's French version raises this constant to
	// match and keeps the previous version registered in the default registry
	// (frenchHistoricalVersions); TestFrenchProfileVersionMatchesProducer
	// fails otherwise. Each version applies only the closed tables it
	// introduced, so a historical analysis reproduces the canonical lemma it
	// recorded (ADR 0186 §8).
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
	// Study frequency table. Version 11 folds the reviewed 1990 rectified and
	// œ/oe spelling variants to the dictionary's main headword in the
	// canonical lemma only (*évènement* -> *événement*, *ognon* -> *oignon*,
	// *coeur* -> *cœur*, *nénuphar* -> *nénufar*), from the closed table in
	// french_spelling_variants.json (ADR 0187 §5).
	FrenchProfileName    = "french"
	FrenchProfileVersion = "11"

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
var frenchHistoricalVersions = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}

// FrenchProfile derives vocabulary identity keys for French. It applies NFC
// normalization and full Unicode case folding while keeping accents
// significant, so où and ou, and sûr and sur, stay distinct. In the canonical
// lemma only, U+2019 RIGHT SINGLE QUOTATION MARK folds to U+0027 APOSTROPHE,
// Unicode punctuation and symbol decoration is stripped from the lemma's edges,
// the same cleaning the producer applies, and the reviewed spelling-variant
// table folds a 1990 rectified or œ/oe spelling to the dictionary's main
// headword (*évènement* -> *événement*, *ognon* -> *oignon*). Raw lemmas and
// source text are never rewritten.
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
func (p FrenchProfile) Canonical(value string) string {
	// Clean the edges before and after normalizing, exactly as the producer
	// does: the analyzer may leave decoration separated by whitespace
	// (*« S. »*), and the second clean removes what the first exposed.
	value = cleanLemmaEdges(value)
	value = unicodeCasefold.String(norm.NFC.String(value))
	value = strings.Join(strings.Fields(value), " ")
	value = cleanLemmaEdges(value)
	value = strings.ReplaceAll(value, rightSingleQuotationMark, asciiApostrophe)
	if frenchVersionAtLeast(p.Version(), frenchSpellingVariantsVersion) {
		if main, ok := frenchSpellingVariantsPolicyData.Equivalences[value]; ok {
			return main
		}
	}
	return value
}

// frenchVersionAtLeast reports whether a numeric French profile version
// introduced a table. A version this package cannot parse is treated as the
// active rules, so only the registered historical versions change behaviour.
func frenchVersionAtLeast(version string, minimum int) bool {
	parsed, err := strconv.Atoi(version)
	if err != nil {
		return true
	}
	return parsed >= minimum
}
