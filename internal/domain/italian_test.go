package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestIsItalianFullLemma pins the closed list of Italian Full lemmas (ADR 0186
// §2 and §3): every headword a producer recovery can make a vocabulary
// identity, and no base form or other language's lemma.
func TestIsItalianFullLemma(t *testing.T) {
	t.Parallel()
	fullLemmas := []string{
		// The procomplementari (§2).
		"farcela", "prendersela", "cavarsela", "avercela", "sentirsela",
		"metterci", "volerci", "entrarci", "starci",
		// The inherently pronominal -si headwords (§3).
		"pentirsi", "accorgersi", "vergognarsi", "arrabbiarsi", "lamentarsi", "fidarsi",
	}
	for _, lemma := range fullLemmas {
		assert.True(t, IsItalianFullLemma("it", lemma), lemma)
		assert.True(t, IsItalianFullLemma("it-IT", lemma), "a regional tag is still Italian")
		assert.False(t, IsItalianFullLemma("de", lemma), "the list is Italian only")
	}
	for _, lemma := range []string{"fare", "pentire", "avere", "", "far"} {
		assert.False(t, IsItalianFullLemma("it", lemma), lemma)
	}
}
