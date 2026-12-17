package webapp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyFocused reports whether Today is the Study session: a card, the card
// just reported or a Production card, in the focus layout without the main
// navigation. Today with no card to answer keeps the ordinary page.
func studyFocused(view studyPageView) bool {
	return view.Available && (view.Reported != nil || view.Card != nil || view.Production != nil)
}

// capitalized is text with its first letter upper-cased: "Noun" from "noun".
func capitalized(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if first == utf8.RuneError {
		return text
	}
	return string(unicode.ToUpper(first)) + text[size:]
}

// studyForecastText words tomorrow's forecast line, with singular and plural
// handle naturally; zero is still a forecast line.
func studyForecastText(count int) string {
	if count == 1 {
		return "About 1 review tomorrow"
	}
	return fmt.Sprintf("About %d reviews tomorrow", count)
}

// studyDiscardParts are the headword and part of speech the Never study
// control names; both are empty where it is not offered.
func studyDiscardParts(language string, progress domain.StudyProgress) (headword, partOfSpeech string) {
	if studyDiscardLabel(language, progress) == "" {
		return "", ""
	}
	return studyDiscardName(language, progress.StudyItem)
}

// studyReportWordLabel is the Wrong-word choice's question, naming the word the
// card marks.
func studyReportWordLabel(headword string) string {
	if strings.TrimSpace(headword) == "" {
		return "The highlighted word is a different word here"
	}
	return "The highlighted word isn't " + headword
}
