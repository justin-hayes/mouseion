package domain

import "time"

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
