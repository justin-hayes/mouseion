package studyrules

import (
	"strings"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// DictionaryPin is the pinned revision of the dictionary the policy names, read
// from the loaded index, or empty when there is no dictionary or it does not say.
// A no-dictionary-entry omission is recorded against it, and Study preparation
// tries the word again when it changes.
func DictionaryPin(lexical enrichment.LexicalProvider, policy cardpolicy.Policy) string {
	switch policy.Entries {
	case cardpolicy.EntryLSJ:
		if pinned, ok := lexical.(interface{ AncientGreekLSJPin() string }); ok {
			return strings.TrimSpace(pinned.AncientGreekLSJPin())
		}
	case cardpolicy.EntryLewisShort:
		if pinned, ok := lexical.(interface{ LatinLSPin() string }); ok {
			return strings.TrimSpace(pinned.LatinLSPin())
		}
	case cardpolicy.EntryNone:
	}
	return ""
}
