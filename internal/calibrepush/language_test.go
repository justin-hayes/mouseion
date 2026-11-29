package calibrepush

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLanguageForCodeMapsBibliographicAndTerminologyForms(t *testing.T) {
	for code, want := range map[string]string{
		"deu": "de", "ger": "de", "ita": "it", "ell": "el", "gre": "el", "eng": "en",
		"fra": "fr", "fre": "fr", "nld": "nl", "dut": "nl",
	} {
		got, ok := languageForCode(code)
		assert.True(t, ok, code)
		assert.Equal(t, want, got, code)
	}
}

func TestLanguageForCodeIgnoresCaseAndSurroundingSpace(t *testing.T) {
	got, ok := languageForCode(" DEU ")

	assert.True(t, ok)
	assert.Equal(t, "de", got)
}

func TestLanguageForCodeRejectsUnknownCodes(t *testing.T) {
	for _, code := range []string{"", "de", "zzz", "deutsch"} {
		_, ok := languageForCode(code)
		assert.False(t, ok, code)
	}
}
