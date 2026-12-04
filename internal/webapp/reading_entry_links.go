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

// readingBookURLForBook links to a Book's row on the one Reading page.
func readingBookURLForBook(detail domain.MyBook) string {
	return readingBookURL(detail.Book.ID)
}
