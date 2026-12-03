package webapp

import (
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func bookStudyLanguage(detail domain.MyBook) string {
	language := strings.TrimSpace(detail.Book.LanguageTag)
	if language == "" && detail.Acquired != nil {
		language = strings.TrimSpace(detail.Acquired.Source.Language)
	}
	return language
}

// readingBookURLForBook links to a Book's Reading entry in the Book's
// own study language (ADR 0131): a Book-addressed link returns to its Book's
// language, never the Last study language.
func readingBookURLForBook(detail domain.MyBook) string {
	return readingBookURL(bookStudyLanguage(detail), detail.Book.ID)
}
