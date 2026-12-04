package webapp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEnglishLanguageNameNamesStudyLanguagesInEnglish(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		code string
		want string
	}{
		{"de", "German"},
		{"it", "Italian"},
		{"fr", "French"},
		{"el", "Greek"},
		{"la", "Latin"},
		{"grc", "Ancient Greek"},
	} {
		t.Run(test.code, func(t *testing.T) {
			require.Equal(t, test.want, englishLanguageName(test.code))
		})
	}
}

func TestEnglishLanguageNameFallsBackToTheCode(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		code string
		want string
	}{
		{"an unknown code", "xx", "xx"},
		{"an unparseable tag", "not-a-tag", "not-a-tag"},
		{"an empty code", "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, englishLanguageName(test.code))
		})
	}
}
