package domain

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// StudyKnownMarkWords are the words a Mark as known or Unmark applies to, in
// the stable order both stores lock and record them (ADR 0206 §2, §8): each
// posted word in the language once, by canonical lemma, part of speech and
// lexical discriminator. An Idiom or a word with an empty lemma or part of
// speech cannot be marked and is dropped.
func StudyKnownMarkWords(language string, words []StudyItem) []StudyItem {
	items := make([]StudyItem, 0, len(words))
	for _, word := range words {
		if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
			continue
		}
		item := WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
		if !slices.Contains(items, item) {
			items = append(items, item)
		}
	}
	slices.SortFunc(items, func(a, b StudyItem) int {
		return cmp.Or(
			cmp.Compare(a.CanonicalLemma, b.CanonicalLemma),
			cmp.Compare(a.UPOS, b.UPOS),
			cmp.Compare(a.LexicalDiscriminator, b.LexicalDiscriminator),
		)
	})
	return items
}

// Study known-mark actions (ADR 0206 §8, §11).
const (
	StudyKnownMarkActionMark   = "mark"
	StudyKnownMarkActionUnmark = "unmark"
)

// StudyKnownMarkBatch is one Mark or Unmark action: its fresh batch ID shared by
// every event, the study language, the action, how many words it applied to,
// the words it applied to in recorded order, how many Discarded words a Mark
// skipped, and when its events were recorded for the Undo window (ADR 0206 §8,
// §11).
type StudyKnownMarkBatch struct {
	ID, Language string
	Action       string
	Count        int
	// Items are the word identities the action applied to, in the order they
	// were recorded. A Mark of a Discarded word replaces its Discard and is
	// included; words the action skipped are not.
	Items []StudyItem
	// SkippedDiscarded is how many posted Discarded words a Mark skipped
	// (ADR 0206 §6, §8). An Unmark leaves it zero.
	SkippedDiscarded int
	RecordedAt       time.Time
}

// StudyKnownMarkScope is what a Mark as known form applied to (ADR 0206 §6,
// §8): one row's own control, or the checked rows of one page. Only a row's
// own Mark as known replaces a Discard; a page's bulk Mark skips Discarded
// words even when one row is checked.
type StudyKnownMarkScope string

const (
	// StudyKnownMarkRow is a single row's own Mark as known.
	StudyKnownMarkRow StudyKnownMarkScope = "row"
	// StudyKnownMarkPage is the bulk Mark as known of a page's checked rows.
	StudyKnownMarkPage StudyKnownMarkScope = "page"
)

// ReplacesDiscard reports whether a Mark of words in this scope replaces a
// Discarded word's Discard: only a single row's own Mark does (ADR 0206 §6).
func (s StudyKnownMarkScope) ReplacesDiscard(words int) bool {
	return s == StudyKnownMarkRow && words == 1
}

// StudyKnownMarkRecord is a card's Mark as known ready to store (ADR 0206 §10).
// Language is the study language the card was shown in, so progress of
// another language is not found. ExpectedReps is the number of grades the
// learner saw recorded when the card was shown, and MaterialID the material it
// showed, so a mark of a card answered or replaced since is ErrStudyStale, as
// a report or discard of it is. When the card is the word's introduction, its
// never-graded progress is removed and MarkedAt is when its hold starts.
type StudyKnownMarkRecord struct {
	ProgressID   string
	Language     string
	MaterialID   string
	ExpectedReps int64
	MarkedAt     time.Time
}
