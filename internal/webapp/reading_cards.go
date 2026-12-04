package webapp

import (
	"strings"

	"github.com/a-h/templ"
)

// readingBookLanguage is the language tag a card's title and author carry: the
// Book's study language, empty when it has none.
func readingBookLanguage(item readingBookView) string {
	return strings.TrimSpace(item.Book.Source.Language)
}

// readingCardLanguageAttributes marks text in its own language. An empty tag
// adds no attribute rather than an empty one.
func readingCardLanguageAttributes(language string) templ.Attributes {
	if language == "" {
		return nil
	}
	return templ.Attributes{"lang": language}
}
