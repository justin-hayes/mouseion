package webapp

import (
	"fmt"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// boostWaitingText says a Boost waits because its language is not Acquiring,
// for example "Waiting: German is Maintaining".
func boostWaitingText(language string, status domain.StudyStatus) string {
	return fmt.Sprintf("Waiting: %s is %s", englishLanguageName(language), status.Label())
}

// boostProgressText is a Boost's progress: how many of its items are done (in
// study, dropped or unpreparable), as "14 of 50".
func boostProgressText(boost domain.BoostProgress) string {
	return fmt.Sprintf("%d of %d", boost.Done, boost.Total)
}

// boostRemoveLabel names a Boost's Remove control for assistive technology. A
// Book with one Boost is named by its title; one with several adds the Boost's
// place among them, the oldest first, so no two controls share a name.
func boostRemoveLabel(boosts []domain.BoostProgress, index int) string {
	boost := boosts[index]
	total, place := 0, 0
	for i, other := range boosts {
		if other.BookID != boost.BookID {
			continue
		}
		total++
		if i > index { // the list is newest first, so later entries are older
			place++
		}
	}
	label := "the Boost of " + boost.BookTitle
	if total > 1 {
		label += fmt.Sprintf(" (Boost %d of %d for this Book)", place+1, total)
	}
	return label
}

// idiomsActive reports whether the language's Idiom switch is on. A Boost's
// Idioms count as done while it is off, as the stream cannot offer them.
func (h *Handler) idiomsActive(language string) bool {
	return h.services.Study != nil && h.services.Study.IdiomsActive(language)
}
