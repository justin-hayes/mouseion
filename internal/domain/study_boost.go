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

// BoostProgress is an active Boost with how many of its items are done.
type BoostProgress struct {
	ID, Language, BookID string
	// BookTitle is the Book's title. Only the language-wide list fills it.
	BookTitle string
	CreatedAt time.Time
	// Done is how many items no longer count as remaining (BoostItemStatus.Done).
	Done int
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

// BoostItemStatus is one listed item with what decides whether it is done
// (ADR 0141 §5).
type BoostItemStatus struct {
	StudyItem
	// InStudy is true when the item has a Study progress row, withdrawn or
	// not, whatever route introduced it (Already known included).
	InStudy bool
	// Dropped is true when a confirmed correction or exclusion left the item
	// with no eligible occurrence in the Boost's Book.
	Dropped bool
	// Unpreparable is true while the item's current Study material is omitted,
	// so a reopened omission is remaining again.
	Unpreparable bool
	// Unoffered is true when the stream can no longer offer the item: an Idiom
	// while its language's Idiom switch is off. It is derived from the switch
	// when read, never stored, so turning the switch on makes the item
	// remaining again.
	Unoffered bool
	// Held is true when an open Wrong-word report holds the item. A held item
	// is not done, but the stream does not offer it.
	Held bool
	// Discarded is true while the learner has discarded the item (ADR 0146). A
	// discarded item is done; restoring it makes it remaining again in its
	// place.
	Discarded bool
}

// Done reports whether the item no longer counts as remaining.
func (s BoostItemStatus) Done() bool {
	return s.InStudy || s.Dropped || s.Unpreparable || s.Unoffered || s.Discarded
}

// BoostStatus is an active Boost with the status of every item, in rank order.
// Completion is derived from it, never stored.
type BoostStatus struct {
	ID, Language, BookID, BookTitle string
	CreatedAt                       time.Time
	Items                           []BoostItemStatus
}

// WithIdiomSwitch is the Boost with each Idiom the stream can no longer offer
// marked Unoffered: those of a language whose Idiom switch is off. A nil switch
// leaves every item as it is. The Boost is not modified.
func (b BoostStatus) WithIdiomSwitch(on func(language string) bool) BoostStatus {
	if on == nil || on(b.Language) {
		return b
	}
	items := make([]BoostItemStatus, len(b.Items))
	for i, item := range b.Items {
		item.Unoffered = item.IsIdiom()
		items[i] = item
	}
	b.Items = items
	return b
}

// WithIdiomSwitch applies BoostStatus.WithIdiomSwitch to each Boost.
func WithIdiomSwitch(boosts []BoostStatus, on func(language string) bool) []BoostStatus {
	if on == nil {
		return boosts
	}
	switched := make([]BoostStatus, len(boosts))
	for i, boost := range boosts {
		switched[i] = boost.WithIdiomSwitch(on)
	}
	return switched
}

// Progress is the Boost with how many of its items are done and how many it
// lists. The same item on two Boosts counts in both.
func (b BoostStatus) Progress() BoostProgress {
	progress := BoostProgress{ID: b.ID, Language: b.Language, BookID: b.BookID, BookTitle: b.BookTitle, CreatedAt: b.CreatedAt, Total: len(b.Items)}
	for _, item := range b.Items {
		if item.Done() {
			progress.Done++
		}
	}
	return progress
}

// Complete reports whether no item remains.
func (b BoostStatus) Complete() bool {
	for _, item := range b.Items {
		if !item.Done() {
			return false
		}
	}
	return true
}

// Remaining returns the items still to come, in rank order, leaving out those
// the stream cannot offer: an item in study, dropped, unpreparable or discarded is done,
// and one held by a report waits. A complete Boost has none.
func (b BoostStatus) Remaining() []StudyItem {
	var remaining []StudyItem
	for _, item := range b.Items {
		if !item.Done() && !item.Held {
			remaining = append(remaining, item.StudyItem)
		}
	}
	return remaining
}

// ActiveBoostProgress returns the progress of each Boost that is not complete,
// in the order given.
func ActiveBoostProgress(boosts []BoostStatus) []BoostProgress {
	var active []BoostProgress
	for _, boost := range boosts {
		if !boost.Complete() {
			active = append(active, boost.Progress())
		}
	}
	return active
}

// RemainingBoostItems returns each Boost's remaining items in the order given,
// leaving out a Boost with none, as the stream takes them.
func RemainingBoostItems(boosts []BoostStatus) [][]StudyItem {
	var remaining [][]StudyItem
	for _, boost := range boosts {
		if items := boost.Remaining(); len(items) > 0 {
			remaining = append(remaining, items)
		}
	}
	return remaining
}
