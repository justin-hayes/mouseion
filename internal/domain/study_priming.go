package domain

// StudyPrimingOffered reports whether a language offers Priming: its card policy
// is the modern-language provider route, never source-evidence (so Latin and
// Ancient Greek stay out), and its Study status is Acquiring or Maintaining. A
// Maintaining language takes on no new vocabulary, but Priming is started by the
// learner and adds no reviews, so it stays offered there; a Paused language is
// out even if it was Maintaining before (ADR 0133, ADR 0190 §4).
func StudyPrimingOffered(status StudyStatus, sourceEvidence bool) bool {
	return (status == StudyStatusAcquiring || status == StudyStatusMaintaining) && !sourceEvidence
}
