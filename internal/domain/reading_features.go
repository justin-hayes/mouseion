package domain

import (
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// AlsoReadingLimit is the most Also reading cards Reading features below the
// hero (ADR 0155 §4).
const AlsoReadingLimit = 3

// ReadingFeatureSet is what Reading features for one learner at one instant:
// the hero, the Also reading cards, the Started Books left for the summary
// row, and whether Book language labels show.
type ReadingFeatureSet struct {
	// Hero is the Current reading when it is one of the Started Books, nil
	// otherwise.
	Hero *MyBook
	// AlsoReading are up to AlsoReadingLimit other Started Books whose Last
	// read lies within NotReadRecentlyWindow, most recently read first.
	AlsoReading []MyBook
	// Remaining are every other Started Book, most recently read first, for
	// the summary row.
	Remaining []MyBook
	// StartedLanguages is the number of study languages the Started Books span.
	StartedLanguages int
	// ShowLanguageLabels reports that the Started Books span two or more
	// languages.
	ShowLanguageLabels bool
}

// FeatureReading chooses what Reading features from the Started Books at now
// (ADR 0155 §4). currentBookID names the Current reading, which leads however
// long ago it was read; the tiers that chose it belong to ProjectReadingState,
// so they are not recomputed here. Also reading holds the next up to
// AlsoReadingLimit Started Books read within NotReadRecentlyWindow, and
// Remaining holds every other Started Book. Both are ordered by Last read, most
// recent first, and the caller's order resolves equal Last reads. Books must
// already be the Started Books; a Book without a chosen language does not count
// towards the language labels.
func FeatureReading(started []MyBook, currentBookID string, now time.Time) ReadingFeatureSet {
	ordered := slices.Clone(started)
	SortMyBooksLastReadFirst(ordered)

	feature := ReadingFeatureSet{}
	languages := make(map[string]struct{}, len(ordered))
	for i := range ordered {
		if language := myBookReadingLanguage(ordered[i]); language != "" {
			languages[language] = struct{}{}
		}
	}
	feature.StartedLanguages = len(languages)
	feature.ShowLanguageLabels = feature.StartedLanguages >= 2

	for i := range ordered {
		book := ordered[i]
		if book.Book.ID == currentBookID {
			feature.Hero = &book
			continue
		}
		if len(feature.AlsoReading) < AlsoReadingLimit && !IsNotReadRecently(book.LastRead, now) {
			feature.AlsoReading = append(feature.AlsoReading, book)
			continue
		}
		feature.Remaining = append(feature.Remaining, book)
	}
	return feature
}

// myBookReadingLanguage is the Book's chosen study language, empty when it has
// none.
func myBookReadingLanguage(book MyBook) string {
	if book.Book.LanguageState != LanguageChosen {
		return ""
	}
	return canonicalization.NormalizeLanguage(book.Book.LanguageTag)
}
