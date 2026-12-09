package webapp

import (
	"strings"

	"github.com/a-h/templ"
)

// readingBookLanguage is the language a Book's title, author and label carry:
// the Book language tag, empty when it has none.
func readingBookLanguage(item readingBookView) string {
	return strings.TrimSpace(item.Language)
}

// bookLanguageAttributes marks text in its own language. An empty tag adds no
// attribute rather than an empty one.
func bookLanguageAttributes(language string) templ.Attributes {
	if language == "" {
		return nil
	}
	return templ.Attributes{"lang": language}
}
