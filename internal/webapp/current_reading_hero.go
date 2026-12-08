package webapp

import (
	"strings"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// currentReadingHeroStatus is the hero's status line: present only when the
// Current reading needs the learner's attention. A Book that is ready, updating
// or merely being prepared has no line.
type currentReadingHeroStatus struct {
	Label       string
	Description string
}

// currentReadingHeroStatusFor reports what the Current reading needs, the most
// basic first: a missing Book language, then a Book job that may be stuck at
// item.Now, then a failed preparation, then a failed or stale analysis. An
// Unavailable Book needs nothing from the learner, so it has no status line,
// agreeing with the one classifier every surface reads (ARCHITECTURE.md, Book
// states).
func currentReadingHeroStatusFor(item readingBookView) (currentReadingHeroStatus, bool) {
	if item.State.Group == domain.BookStateUnavailable {
		return currentReadingHeroStatus{}, false
	}
	if item.LanguageMissing {
		return currentReadingHeroStatus{Label: "Choose a Book language."}, true
	}
	classification := item.classification()
	if label, description, ok := bookJobMaybeStuckStatus(classification.Job, item.Now); ok {
		return currentReadingHeroStatus{Label: label + ".", Description: description}, true
	}
	if classification.Preparation.Applies() {
		view := classicalPreparationViewFor(classification)
		if !view.Actionable {
			return currentReadingHeroStatus{}, false
		}
		return currentReadingHeroStatus{Label: view.Label + ".", Description: view.Description}, true
	}
	attention, ok := analysisAttentionFor(classification)
	if !ok {
		return currentReadingHeroStatus{}, false
	}
	switch attention {
	case analysisAttentionFailed:
		return currentReadingHeroStatus{Label: "Analysis failed.", Description: "The last analysis failed."}, true
	case analysisAttentionPublicationFailed:
		return currentReadingHeroStatus{Label: analysisPublicationFailedLabel + ".", Description: analysisPublicationFailedReason}, true
	case analysisAttentionCancelled:
		return currentReadingHeroStatus{Label: analysisStoppedLabel + ".", Description: analysisStoppedReason}, true
	case analysisAttentionStale:
		return currentReadingHeroStatus{Label: "Analysis out of date.", Description: "The content no longer matches this analysis."}, true
	default: // analysisAttentionReAnalysisFailed, the last state analysisAttentionFor reports.
		return currentReadingHeroStatus{Label: "Re-analysis failed.", Description: "The current analysis stays in effect."}, true
	}
}

// currentReadingHeroTitle is the Work title for a classical Book, which stays
// right when the manifest is corrected after registration, else the Book title.
func currentReadingHeroTitle(item readingBookView) string {
	if item.ReadingUnit != nil && strings.TrimSpace(item.ReadingUnit.WorkTitle) != "" {
		return item.ReadingUnit.WorkTitle
	}
	return canonicalBookTitle(item.Book)
}

func currentReadingHeroTitleID() string { return "current-reading-title" }

// currentReadingSectionLabel names the section after the hero's heading, which
// names the Book; with no Current reading it keeps a plain label.
func currentReadingSectionLabel(currentReading *readingBookView) templ.Attributes {
	if currentReading == nil {
		return templ.Attributes{"aria-label": "Current reading"}
	}
	return templ.Attributes{"aria-labelledby": currentReadingHeroTitleID()}
}
