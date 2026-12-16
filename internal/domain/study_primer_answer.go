package domain

// StudyPrimerAnswer is a historical Primer card answer. Only Already known's
// value remains, for the pre-screen fixture state kept until #4147 retires the
// Pre-screened entrance.
type StudyPrimerAnswer string

const (
	// StudyPrimerAnswerAlreadyKnown pre-screens the word: it claims nothing yet
	// and leaves Priming; a confirmed Coming-up Checklist page recorded it
	// (ADR 0190 §5; ADR 0191 §4, §6).
	StudyPrimerAnswerAlreadyKnown StudyPrimerAnswer = "already-known"
)

// StudyPreScreenedFacts are the facts that decide whether a word is a
// Pre-screened word.
type StudyPreScreenedFacts struct {
	// AlreadyKnownAnswer reports a Primer card first answer Already known.
	AlreadyKnownAnswer bool
	// InStudy reports Study progress for the word, withdrawn included.
	InStudy bool
}

// StudyPreScreened reports whether a word is a Pre-screened word: a Primer card
// first answer Already known and no Study progress (ADR 0190 §5, §10; ADR 0194
// §4). A Lookup does not cancel it. It is computed, never stored. Meeting the
// word in Read text is an entry condition, not part of being pre-screened, and
// Discard is an independent exclusion.
func StudyPreScreened(facts StudyPreScreenedFacts) bool {
	return facts.AlreadyKnownAnswer && !facts.InStudy
}
