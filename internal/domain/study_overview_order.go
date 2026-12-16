package domain

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// StudyOverviewLanguage is one listed study language as the Study overview's
// automatic order sees it (ADR 0194 §4).
type StudyOverviewLanguage struct {
	Language string
	// Name is what ties and unserved languages are ordered by.
	Name string
	// Served is whether Study serves the language.
	Served bool
	Status StudyStatus
	// CardsLeft is the incomplete entries of today's daily plan; zero means
	// Done (ADR 0193 §5).
	CardsLeft int
	// LastStudied is the latest recognition or Production review in the
	// language; the zero time means never studied.
	LastStudied time.Time
}

// StudyOverviewGroup is the part of the order a language belongs to.
type StudyOverviewGroup int

const (
	// StudyOverviewActive is served languages that are not Paused.
	StudyOverviewActive StudyOverviewGroup = iota
	StudyOverviewPaused
	// StudyOverviewUnserved is languages Study does not serve.
	StudyOverviewUnserved
)

// Group is the group the language belongs to.
func (l StudyOverviewLanguage) Group() StudyOverviewGroup {
	switch {
	case !l.Served:
		return StudyOverviewUnserved
	case l.Status == StudyStatusPaused:
		return StudyOverviewPaused
	default:
		return StudyOverviewActive
	}
}

// OrderStudyOverview is the order the Study overview lists languages in
// (ADR 0194 §4): served languages that are not Paused with cards left today
// first, then the rest of those languages without; within each, the most
// recently studied first, then by name; then the Paused group, ordered the same
// way (cards left, then recent, then name); then languages Study does not
// serve, by name. Ties break by case-folded name, then language code. The input
// is left alone.
func OrderStudyOverview(languages []StudyOverviewLanguage) []StudyOverviewLanguage {
	ordered := slices.Clone(languages)
	slices.SortFunc(ordered, func(a, b StudyOverviewLanguage) int {
		if c := cmp.Compare(a.Group(), b.Group()); c != 0 {
			return c
		}
		if a.Group() == StudyOverviewUnserved {
			return compareStudyOverviewNames(a, b)
		}
		if (a.CardsLeft > 0) != (b.CardsLeft > 0) {
			if a.CardsLeft > 0 {
				return -1
			}
			return 1
		}
		if a.LastStudied.After(b.LastStudied) {
			return -1
		}
		if b.LastStudied.After(a.LastStudied) {
			return 1
		}
		return compareStudyOverviewNames(a, b)
	})
	return ordered
}

func compareStudyOverviewNames(a, b StudyOverviewLanguage) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Language, b.Language))
}
