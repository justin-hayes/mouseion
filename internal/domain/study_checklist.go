package domain

// StudyChecklistOffered reports whether a language offers the Checklist
// (ADR 0196 §5): its one source, Most common, follows Screening's rules: a
// language Study serves that is Acquiring and has External frequency evidence.
// A language Study does not serve, or one that is Maintaining or Paused, offers
// no source.
func StudyChecklistOffered(status StudyStatus, studyAvailable, externalFrequencyEvidence bool) bool {
	if !studyAvailable {
		return false
	}
	return status == StudyStatusAcquiring && externalFrequencyEvidence
}
