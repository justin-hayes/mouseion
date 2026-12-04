package webapp

import (
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// englishLanguageName is a language's learner-visible name in English
// ("German", "Ancient Greek"). A code the standard language library cannot name
// is shown as the code itself, with no appended form.
func englishLanguageName(code string) string {
	tag, err := language.Parse(code)
	if err != nil {
		return code
	}
	if name := display.English.Tags().Name(tag); name != "" {
		return name
	}
	return code
}
