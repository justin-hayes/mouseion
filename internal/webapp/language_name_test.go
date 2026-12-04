package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestEnglishLanguageNameNamesStudyLanguagesInEnglish(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{
		"de":  "German",
		"it":  "Italian",
		"fr":  "French",
		"el":  "Greek",
		"la":  "Latin",
		"grc": "Ancient Greek",
	} {
		assert.Equal(t, want, englishLanguageName(code), code)
	}
}

func TestEnglishLanguageNameFallsBackToTheCode(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"xx", "not-a-tag"} {
		assert.Equal(t, code, englishLanguageName(code), code)
	}
	assert.Empty(t, englishLanguageName(""))
}
