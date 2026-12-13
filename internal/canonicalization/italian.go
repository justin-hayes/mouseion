package canonicalization

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	// ItalianProfileName and ItalianProfileVersion identify the normalization
	// profile registered for the it language. ItalianProfileVersion equals the
	// producer's ITALIAN_NORMALIZATION_VERSION, the version stamped on every
	// Italian analysis, so Lookup by a stamped version always resolves. Every
	// change that raises the producer's Italian version raises this constant
	// to match and keeps the previous version registered in the default
	// registry (italianHistoricalVersions); TestItalianProfileVersionMatchesProducer
	// fails otherwise. Each registered version applies only the closed tables
	// its version introduced (the accent-misspelling table from version 11 and
	// the apostrophe-apocope table from version 13), so a historical analysis
	// reproduces the canonical lemma it recorded before an Analysis update
	// (ADR 0186 §8).
	ItalianProfileName    = "italian"
	ItalianProfileVersion = "14"

	// italianAccentCorrectionsVersion and italianApostropheApocopesVersion are
	// the Italian normalization versions that introduced each closed table.
	// An analysis stamped with an earlier version keeps the canonical lemma it
	// actually recorded; only a new analysis applies the table.
	italianAccentCorrectionsVersion  = 11
	italianApostropheApocopesVersion = 13

	// italianLegacyVersion is the version the shared unicode-casefold producer
	// stamped on Italian analyses before the dedicated profile existed. It stays
	// addressable for the it language so a Lookup by the stamped version
	// resolves, as story 35 requires.
	italianLegacyVersion = "1.5.0"

	// italianLanguage is the base language tag the profile serves.
	italianLanguage = "it"
)

// italianHistoricalVersions are the earlier Italian profile versions that stay
// registered so an analysis stamped with one can still be reproduced.
var italianHistoricalVersions = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13"}

// italianApostropheApocopes is the closed identity table of ADR 0186 §5: the
// analyzer returns the full word for consonant apocopes (bel -> bello), but
// these apostrophised forms keep a truncated lemma. The producer reads the same
// table from nlp/src/mouseion_nlp/italian_tables.py and the shared parity
// fixture pins the two implementations together. New entries need reviewed
// evidence and a new Italian normalization version.
var italianApostropheApocopes = map[string]string{
	"be'":   "beh",
	"mo'":   "modo",
	"po'":   "poco",
	"sant'": "santo",
	"senz":  "senza",
	"senz'": "senza",
}

// italianLegacyProfile resolves the pre-profile analyses: they were normalized
// with the language-neutral unicode-casefold rules under the producer's 1.5.0
// stamp. Lookup is keyed by language and version, so the legacy identity has to
// be registered for it as its own profile rather than reached through the
// language-neutral fallback.
type italianLegacyProfile struct{}

func (italianLegacyProfile) Name() string     { return UnicodeCasefoldProfile }
func (italianLegacyProfile) Version() string  { return italianLegacyVersion }
func (italianLegacyProfile) Language() string { return italianLanguage }
func (italianLegacyProfile) Canonical(value string) string {
	return LanguageNeutralProfile{}.Canonical(value)
}

// italianAccentCorrections is the closed table of grave-for-acute accent
// misspellings ADR 0186 §4 defines. It applies to the canonical lemma only, so
// a book that prints *perchè* and one that prints *perché* study one word while
// the card keeps the printed spelling. It never folds one real word onto
// another: the accent-distinct pairs (là/la, tè/te) stay distinct. The table is
// mirrored in the producer and pinned by the shared parity fixture.
var italianAccentCorrections = map[string]string{
	"perchè":   "perché",
	"poichè":   "poiché",
	"finchè":   "finché",
	"affinchè": "affinché",
	"benchè":   "benché",
	"giacchè":  "giacché",
	"dacchè":   "dacché",
	"nonchè":   "nonché",
	"allorchè": "allorché",
	"sicchè":   "sicché",
	"caffé":    "caffè",
	"e'":       "è",
}

// ItalianProfile derives vocabulary identity keys for Italian. It applies NFC
// normalization and full Unicode case folding while keeping accents
// significant, so là and la, and è and e, stay distinct. In the canonical lemma
// only, U+2019 RIGHT SINGLE QUOTATION MARK folds to U+0027 APOSTROPHE, Unicode
// punctuation and symbol decoration is stripped from the lemma's edges, the same
// cleaning the producer applies, a closed table corrects the grave-for-acute
// accent misspellings (*perchè* -> *perché*), and a closed apostrophe-apocope
// table returns the full form (*po'* -> *poco*, *Sant'* -> *santo*). Raw lemmas
// and source text are never rewritten.
type ItalianProfile struct{ version string }

func Italian() ItalianProfile       { return ItalianProfile{} }
func (ItalianProfile) Name() string { return ItalianProfileName }
func (p ItalianProfile) Version() string {
	if p.version == "" {
		return ItalianProfileVersion
	}
	return p.version
}
func (ItalianProfile) Language() string { return italianLanguage }
func (p ItalianProfile) Canonical(value string) string {
	// Clean the edges before and after normalizing, exactly as the producer
	// does: the analyzer may leave decoration separated by whitespace
	// (*« S. »*), and the second clean removes what the first exposed.
	value = cleanItalianLemmaEdges(value)
	value = unicodeCasefold.String(norm.NFC.String(value))
	value = strings.Join(strings.Fields(value), " ")
	value = cleanItalianLemmaEdges(value)
	value = strings.ReplaceAll(value, rightSingleQuotationMark, asciiApostrophe)
	if italianVersionAtLeast(p.Version(), italianAccentCorrectionsVersion) {
		if corrected, ok := italianAccentCorrections[value]; ok {
			value = corrected
		}
	}
	if italianVersionAtLeast(p.Version(), italianApostropheApocopesVersion) {
		if full, ok := italianApostropheApocopes[value]; ok {
			return full
		}
	}
	return value
}

// italianVersionAtLeast reports whether a numeric Italian profile version
// introduced a table. A version this package cannot parse is treated as the
// active rules, so only the registered historical versions change behaviour.
func italianVersionAtLeast(version string, minimum int) bool {
	parsed, err := strconv.Atoi(version)
	if err != nil {
		return true
	}
	return parsed >= minimum
}

// cleanItalianLemmaEdges removes Unicode punctuation and symbol decoration
// from both edges of a lemma while preserving apostrophes, which are lexical in
// elided forms such as l' and dell'. A lemma that is entirely decoration is
// returned unchanged, so a standalone punctuation token keeps its identity.
func cleanItalianLemmaEdges(value string) string {
	runes := []rune(value)
	start, end := 0, len(runes)
	for start < end && isItalianEdgeDecoration(runes[start]) {
		start++
	}
	for end > start && isItalianEdgeDecoration(runes[end-1]) {
		end--
	}
	if start == end {
		return value
	}
	return string(runes[start:end])
}

func isItalianEdgeDecoration(r rune) bool {
	return r != '\'' && r != '\u2019' && (unicode.IsPunct(r) || unicode.IsSymbol(r))
}
