package domain

import "time"

// Study known-mark actions (ADR 0206 §8, §11).
const (
	StudyKnownMarkActionMark   = "mark"
	StudyKnownMarkActionUnmark = "unmark"
)

// StudyKnownMarkBatch is one Mark or Unmark action: its fresh batch ID shared by
// every event, the study language, the action, how many words it applied to,
// the words' identities in event order, and when its events were recorded for
// the Undo window (ADR 0206 §8, §11).
type StudyKnownMarkBatch struct {
	ID, Language string
	Action       string
	Count        int
	Items        []StudyItem
	RecordedAt   time.Time
}

// StudyKnownMarkRecord is a card's Mark as known ready to store (ADR 0206 §10).
// ExpectedReps is the number of grades the learner saw recorded when the card
// was shown, and MaterialID the material it showed, so a mark of a card
// answered or replaced since is ErrStudyStale, as a report or discard of it is.
// When the card is the word's introduction, its never-graded progress is
// removed and MarkedAt is when its hold starts.
type StudyKnownMarkRecord struct {
	ProgressID   string
	MaterialID   string
	ExpectedReps int64
	MarkedAt     time.Time
}
