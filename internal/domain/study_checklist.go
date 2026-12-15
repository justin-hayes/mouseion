package domain

// StudyChecklistSources reports which sources the Checklist offers a language.
type StudyChecklistSources struct {
	ComingUp   bool
	MostCommon bool
}

// StudyChecklistOffered reports which Checklist sources a language offers
// (ADR 0191 §1-§2). Coming up follows Priming's rules: a language Study serves,
// on the modern-language provider route, that is Acquiring or Maintaining. Most
// common follows Screening's rules: a language Study serves that is Acquiring
// and has External frequency evidence. A language Study does not serve offers
// neither source.
func StudyChecklistOffered(status StudyStatus, studyAvailable, sourceEvidence, externalFrequencyEvidence bool) StudyChecklistSources {
	if !studyAvailable {
		return StudyChecklistSources{}
	}
	return StudyChecklistSources{
		ComingUp:   StudyPrimingOffered(status, sourceEvidence),
		MostCommon: status == StudyStatusAcquiring && externalFrequencyEvidence,
	}
}
