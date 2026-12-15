package domain

// StudyPrimerAnswer is the learner's answer to a Primer card: the two Study
// grades, or Already known, which a confirmed Coming-up Checklist page records
// and which pre-screens the word rather than grading it (ADR 0190 §5, §10;
// ADR 0191 §4, §6).
type StudyPrimerAnswer string

const (
	// StudyPrimerAnswerAgain keeps the card in its session and repeats it.
	StudyPrimerAnswerAgain StudyPrimerAnswer = "again"
	// StudyPrimerAnswerGotIt retires the word from priming.
	StudyPrimerAnswerGotIt StudyPrimerAnswer = "got-it"
	// StudyPrimerAnswerAlreadyKnown pre-screens the word: it claims nothing yet
	// and leaves Primer and Screening; a confirmed Coming-up Checklist page
	// records it (ADR 0190 §5; ADR 0191 §4, §6).
	StudyPrimerAnswerAlreadyKnown StudyPrimerAnswer = "already-known"
)

// ParseStudyPrimerAnswer reads a Primer card answer from its stored or submitted
// name.
func ParseStudyPrimerAnswer(name string) (StudyPrimerAnswer, bool) {
	switch answer := StudyPrimerAnswer(name); answer {
	case StudyPrimerAnswerAgain, StudyPrimerAnswerGotIt, StudyPrimerAnswerAlreadyKnown:
		return answer, true
	}
	return "", false
}

// Grade is the Study grade a card answer gives, and whether the answer gives
// one: Already known pre-screens the word instead of grading it.
func (a StudyPrimerAnswer) Grade() (StudyGrade, bool) {
	switch a {
	case StudyPrimerAnswerAgain:
		return StudyGradeAgain, true
	case StudyPrimerAnswerGotIt:
		return StudyGradeGotIt, true
	case StudyPrimerAnswerAlreadyKnown:
		return "", false
	}
	return "", false
}

// StudyPreScreenedFacts are the facts that decide whether a word is a
// Pre-screened word. Later tickets extend the inputs, never the rule.
type StudyPreScreenedFacts struct {
	// AlreadyKnownAnswer reports a Primer card first answer Already known.
	AlreadyKnownAnswer bool
	// InStudy reports Study progress for the word, withdrawn included.
	InStudy bool
	// HasResolvedLookup reports a Lookup that resolved to the word, which
	// cancels the pre-screen (ADR 0190 §5, §10).
	HasResolvedLookup bool
}

// StudyPreScreened reports whether a word is a Pre-screened word: a Primer card
// first answer Already known, no Study progress, and no resolved Lookup that
// cancels the pre-screen (ADR 0190 §5, §10). It is computed, never stored.
// Meeting the word in Read text is an entry condition, not part of being
// pre-screened, and Discard is an independent exclusion.
func StudyPreScreened(facts StudyPreScreenedFacts) bool {
	return facts.AlreadyKnownAnswer && !facts.InStudy && !facts.HasResolvedLookup
}
