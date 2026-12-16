package domain

// StudyPrimerAnswer is a historical Primer card answer. Only Already known's
// value remains, for the retired fixture snapshot kept until #4150 drops the
// Primer tables.
type StudyPrimerAnswer string

const (
	// StudyPrimerAnswerAlreadyKnown is the historical answer a confirmed
	// Coming-up Checklist page recorded for a word the learner knew.
	StudyPrimerAnswerAlreadyKnown StudyPrimerAnswer = "already-known"
)
