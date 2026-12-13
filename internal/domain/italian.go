package domain

import "github.com/justin-hayes/mouseion/internal/canonicalization"

// italianFullLemmas is the closed list of Italian Full lemmas ADR 0186 defines:
// the procomplementari of §2 and the inherently pronominal -si headwords of §3.
// It mirrors the producer's ITALIAN_PROCOMPLEMENTARI and
// ITALIAN_PRONOMINAL_HEADWORDS, the only places a recovery rewrites a canonical
// lemma to one of these words. The list decides card presentation only (which
// clitics a card marks, ADR 0186 §7); the producer alone decides the identity.
// Adding or removing a headword needs the same reviewed change in both places.
// TestIsItalianFullLemma pins the list and the golden-corpus companion exercises
// every entry the corpus holds.
var italianFullLemmas = map[string]struct{}{
	"farcela": {}, "prendersela": {}, "cavarsela": {}, "avercela": {},
	"sentirsela": {}, "metterci": {}, "volerci": {}, "entrarci": {}, "starci": {},
	"pentirsi": {}, "accorgersi": {}, "vergognarsi": {}, "arrabbiarsi": {},
	"lamentarsi": {}, "fidarsi": {},
}

// IsItalianFullLemma reports whether the canonical lemma is one of the Italian
// Full lemmas (ADR 0186 §2, §3). Only an Italian identity can be one: the
// producer rewrites a canonical lemma this way only under the Italian analysis.
func IsItalianFullLemma(language, lemma string) bool {
	if canonicalization.NormalizeLanguage(language) != "it" {
		return false
	}
	_, ok := italianFullLemmas[lemma]
	return ok
}
