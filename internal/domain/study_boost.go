package domain

import (
	"errors"
	"sort"
	"time"
)

// BoostSize is how many items a Boost lists at most (ADR 0141 §2, spec #2842).
const BoostSize = 50

// Why a Boost is refused. Each reason is shown to the learner, and a refusal
// records nothing.
var (
	// ErrBoostNotInReading refuses a Book that is not in Reading (My Books).
	ErrBoostNotInReading = errors.New("this Book is not in Reading")
	// ErrBoostNoLanguage refuses a Book with no Book language.
	ErrBoostNoLanguage = errors.New("this Book has no language yet")
	// ErrBoostNoAnalysis refuses a Book with no current completed analysis, or
	// whose word counts are not ready yet.
	ErrBoostNoAnalysis = errors.New("this Book has no completed analysis yet")
	// ErrBoostNothingLeft refuses a Book whose every word is already in study,
	// held, or on one of its other active Boosts.
	ErrBoostNothingLeft = errors.New("every word of this Book is already in study")
)

// BoostEnd is why a Boost ended (ADR 0141 §4).
type BoostEnd string

const (
	// BoostEndRemoved is a Boost the learner removed.
	BoostEndRemoved BoostEnd = "removed"
	// BoostEndBookRemoved is a Boost ended because its Book was removed from
	// Reading.
	BoostEndBookRemoved BoostEnd = "book_removed"
)

// Boost is a fixed, ranked list of Study items taken from one Book when the
// learner boosted it (ADR 0141 §4). The list never changes afterwards.
type Boost struct {
	ID, OwnerID, Language, BookID string
	CreatedAt                     time.Time
	// Items is the list, in rank order, at most BoostSize long.
	Items []StudyItem
}

// BoostProgress is an active Boost with how many of its items are in study.
type BoostProgress struct {
	ID, Language, BookID string
	// BookTitle is the Book's title. Only the language-wide list fills it.
	BookTitle string
	CreatedAt time.Time
	// InStudy is how many items have a Study progress row, withdrawn or not.
	InStudy int
	// Total is the number of items the Boost lists.
	Total int
}

// BoostCandidate is one of a Book's effective Study items with its occurrences
// in that Book: a word's count, or an Idiom's candidate count.
type BoostCandidate struct {
	StudyItem
	Occurrences int64
}

// SelectBoostItems takes the first BoostSize candidates that are available:
// ranked by occurrences in the Book, then by the stream's deterministic tie-break
// (kind, lemma, part of speech, discriminator). unavailable names the items in
// study, held by a report or already on the Book's other active Boosts. The
// input is not modified.
func SelectBoostItems(candidates []BoostCandidate, unavailable map[StudyItem]bool) []StudyItem {
	ranked := make([]BoostCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.Occurrences > 0 && !unavailable[candidate.StudyItem] {
			ranked = append(ranked, candidate)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Occurrences != ranked[j].Occurrences {
			return ranked[i].Occurrences > ranked[j].Occurrences
		}
		return studyKeyBefore(StudyCandidate{StudyItem: ranked[i].StudyItem}, StudyCandidate{StudyItem: ranked[j].StudyItem})
	})
	if len(ranked) > BoostSize {
		ranked = ranked[:BoostSize]
	}
	items := make([]StudyItem, len(ranked))
	for i, candidate := range ranked {
		items[i] = candidate.StudyItem
	}
	return items
}
