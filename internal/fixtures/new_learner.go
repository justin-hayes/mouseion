package fixtures

import "github.com/justin-hayes/mouseion/internal/domain"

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

// StartAsLearnerWithAToReadBook is StartAsNewLearner plus one To Read Book that
// has not been read or prepared, as a learner who has just added their first
// Book has it. Browser acceptance (MOUSEION_FIXTURE_EMPTY_LEARNER=to-read) and
// tests use it to see the new-user checklist beside a Book.
func (s *Store) StartAsLearnerWithAToReadBook() {
	s.StartAsNewLearner()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.myBooks = append(s.myBooks, domain.MyBook{Book: domain.Book{
		ID:            "fixture-first-book",
		OwnerID:       OwnerID,
		Title:         "Der erste Band",
		Author:        "Erika Beispiel",
		LanguageState: domain.LanguageChosen,
		LanguageTag:   "de",
	}})
}
