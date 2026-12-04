package fixtures

// Contract status: illustrative. Canned Study evidence for browser scenarios;
// not held to internal/storecontract parity (ADR 0088).

import (
	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureStudyEvidence is one learner's canned Study evidence in a language.
// The fixture store binds no analysed corpus, so a browser scenario seeds what
// its Read spans and Lookups stand for.
type fixtureStudyEvidence struct {
	owner, language string
	facts           domain.StudyEvidenceFacts
}

// SeedStudyEvidence records the language-wide evidence the fixture server shows
// on the Study evidence page, replacing any earlier seed for that learner and
// language.
func (s *Store) SeedStudyEvidence(owner, language string, facts domain.StudyEvidenceFacts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	seeded := fixtureStudyEvidence{owner: owner, language: language, facts: facts}
	for i := range s.studyEvidence {
		if s.studyEvidence[i].owner == owner && s.studyEvidence[i].language == language {
			s.studyEvidence[i] = seeded
			return
		}
	}
	s.studyEvidence = append(s.studyEvidence, seeded)
}

// StudyEvidence returns the learner's seeded evidence for the study language.
// A learner with none gets an empty reading, so the page shows its empty state.
func (s *Store) StudyEvidence(_ context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, seeded := range s.studyEvidence {
		if seeded.owner == owner && seeded.language == language {
			return seeded.facts, nil
		}
	}
	return domain.StudyEvidenceFacts{Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{}}, nil
}
