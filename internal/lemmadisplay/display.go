// Package lemmadisplay formats canonical lemmas for user-facing presentation.
package lemmadisplay

import (
	"strings"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// Format formats a canonical lemma for presentation without changing the
// stored vocabulary identity. German common nouns begin with a capital letter,
// and an Ancient Greek folded key gets its word-final sigma back
// (ς, never σ); every other language and part of speech is returned unchanged.
func Format(language, lemma string, upos domain.UPOS) string {
	if canonicalization.IsAncientGreek(language) {
		return canonicalization.AncientGreekDisplayForm(lemma)
	}
	if canonicalization.NormalizeLanguage(language) != "de" || !strings.EqualFold(strings.TrimSpace(string(upos)), "NOUN") || lemma == "" {
		return lemma
	}

	first, size := utf8.DecodeRuneInString(lemma)
	return strings.ToUpper(string(first)) + lemma[size:]
}
