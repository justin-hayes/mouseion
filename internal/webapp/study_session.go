package webapp

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyProgressView is where the card shown stands in a Primer session: one
// segment per card, the answered ones first. Current is true when the card is
// not yet answered, so its segment is the one in progress; a repeat of an
// answered card has none. It is shared by the Primer session and its progress
// bar.
type studyProgressView struct {
	Total, Answered int
	Current         bool
}

// studyProgressSegment is one card's segment of the session progress.
type studyProgressSegment struct {
	Answered, Current bool
}

// Segments are the session's segments in order: the answered cards, then the
// card in progress, then the rest.
func (p studyProgressView) Segments() []studyProgressSegment {
	segments := make([]studyProgressSegment, p.Total)
	for i := range segments {
		segments[i] = studyProgressSegment{Answered: i < p.Answered, Current: p.Current && i == p.Answered}
	}
	return segments
}

// Label is the progress in words, "Word 4 of 10" on a new card and "3 of 10
// answered" on a repeat; Short is its compact form, "4 / 10" or "3 / 10".
func (p studyProgressView) Label() string {
	if p.Current {
		return fmt.Sprintf("Word %d of %d", p.Answered+1, p.Total)
	}
	return fmt.Sprintf("%d of %d answered", p.Answered, p.Total)
}

func (p studyProgressView) Short() string {
	if p.Current {
		return fmt.Sprintf("%d / %d", p.Answered+1, p.Total)
	}
	return fmt.Sprintf("%d / %d", p.Answered, p.Total)
}

// studyFocused reports whether Today is the Study session: a card, the card
// just reported, or a Primer card, in the focus layout without the main
// navigation. Today with no card to answer keeps the ordinary page.
func studyFocused(view studyPageView) bool {
	return view.Available && (view.Reported != nil || view.Card != nil || view.PrimerCard != nil || view.Production != nil)
}

// studySessionLabel is the label of the header's segmented progress: the
// Primer progress on its card.
func studySessionLabel(view studyPageView) string {
	if view.PrimerBatch != nil {
		return view.PrimerBatch.Label()
	}
	return ""
}

// studyKeepGoingLink reports whether Today's finished view offers Keep going:
// the day's plan is finished and the language is not Paused (ADR 0164 decision
// 1 and decision 7).
func studyKeepGoingLink(view studyPageView) bool {
	if !view.Available || !view.Finished {
		return false
	}
	return view.Status == domain.StudyStatusAcquiring || view.Status == domain.StudyStatusMaintaining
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
