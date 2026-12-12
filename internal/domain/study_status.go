package domain

// StudyStatus is what a study language is for the learner right now (ADR 0145):
// Acquiring takes New-word batches, Maintaining only reviews what is learned,
// and Paused is set aside. A language with no chosen status is Acquiring.
type StudyStatus string

const (
	StudyStatusAcquiring   StudyStatus = "acquiring"
	StudyStatusMaintaining StudyStatus = "maintaining"
	StudyStatusPaused      StudyStatus = "paused"
)

// StudyStatuses is every status in the order the overview offers them.
func StudyStatuses() []StudyStatus {
	return []StudyStatus{StudyStatusAcquiring, StudyStatusMaintaining, StudyStatusPaused}
}

// ParseStudyStatus reads a stored or submitted status; ok is false for any
// other value.
func ParseStudyStatus(value string) (status StudyStatus, ok bool) {
	for _, candidate := range StudyStatuses() {
		if string(candidate) == value {
			return candidate, true
		}
	}
	return StudyStatusAcquiring, false
}

// Label is the status as the learner reads it.
func (s StudyStatus) Label() string {
	switch s {
	case StudyStatusMaintaining:
		return "Maintaining"
	case StudyStatusPaused:
		return "Paused"
	case StudyStatusAcquiring:
	}
	return "Acquiring"
}

// StudyStatusOf is the language's status: its chosen one, or Acquiring when the
// learner has chosen none.
func StudyStatusOf(statuses map[string]StudyStatus, language string) StudyStatus {
	if status, ok := statuses[language]; ok {
		return status
	}
	return StudyStatusAcquiring
}
