package domain

import "time"

// Study known-mark actions (ADR 0206 §8, §11).
const (
	StudyKnownMarkActionMark   = "mark"
	StudyKnownMarkActionUnmark = "unmark"
)

// StudyKnownMarkBatch is one Mark or Unmark action: its fresh batch ID shared by
// every event, the study language, the action, how many words it applied to,
// and when its events were recorded for the Undo window (ADR 0206 §8, §11).
type StudyKnownMarkBatch struct {
	ID, Language string
	Action       string
	Count        int
	RecordedAt   time.Time
}
