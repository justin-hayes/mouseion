package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

// StartAsNewLearner leaves the fixture owner as a fresh install has them: no
// Book in Reading, no analysis or acquisition job, and no word in study.
// Browser acceptance (MOUSEION_FIXTURE_EMPTY_LEARNER) and tests use it to see
// the new-user checklist and the empty states.
func (s *Store) StartAsNewLearner() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.books = nil
	s.myBooks = nil
	s.jobs = nil
	s.preparationJobs = nil
	s.studyProgress = nil
}
