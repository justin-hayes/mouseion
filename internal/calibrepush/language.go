package calibrepush

import "strings"

// iso6392 maps Calibre's ISO 639-2 language codes, both the bibliographic and
// the terminology form where they differ, to the canonical Book language base
// form. A code missing from the table is language_unknown.
var iso6392 = map[string]string{
	"deu": "de", "ger": "de",
	"ita": "it",
	"ell": "el", "gre": "el",
	"eng": "en",
	"fra": "fr", "fre": "fr",
	"spa": "es",
	"por": "pt",
	"nld": "nl", "dut": "nl",
	"lat": "la",
	"rus": "ru",
}

// languageForCode returns the Book language base form for a Calibre language
// code.
func languageForCode(code string) (string, bool) {
	language, ok := iso6392[strings.ToLower(strings.TrimSpace(code))]
	return language, ok
}
