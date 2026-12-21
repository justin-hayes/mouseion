package fixtures

// Contract status: illustrative. Canned Study evidence for browser scenarios;
// not held to internal/storecontract parity (ADR 0088).

import (
	"context"
	"maps"
	"slices"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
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

// StudyEvidence returns the learner's seeded evidence for the study language,
// with the mark and unmark events the store wrote in it added to each word's
// history, oldest first, as the PostgreSQL store reads them (ADR 0206 §11). A
// learner with none gets an empty reading, so the page shows its empty state.
func (s *Store) StudyEvidence(_ context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	facts := s.seededStudyEvidenceLocked(owner, language)
	s.addStudyEvidenceKnownMarksLocked(&facts, owner, canonicalization.NormalizeLanguage(language))
	return facts, nil
}

// seededStudyEvidenceLocked is the learner's seeded evidence for the language,
// with its own histories map so a read never writes into the seed, or an empty
// reading without a seed. The caller holds s.mu.
func (s *Store) seededStudyEvidenceLocked(owner, language string) domain.StudyEvidenceFacts {
	histories := map[domain.StudyItem]domain.StudyEvidenceHistory{}
	for _, seeded := range s.studyEvidence {
		if seeded.owner != owner || seeded.language != language {
			continue
		}
		facts := seeded.facts
		maps.Copy(histories, seeded.facts.Histories)
		facts.Histories = histories
		return facts
	}
	return domain.StudyEvidenceFacts{Histories: histories}
}

// addStudyEvidenceKnownMarksLocked adds the learner's mark and unmark events
// in the language, oldest first. Undo deleted its batch's events, so an undone
// action adds none. The caller holds s.mu.
func (s *Store) addStudyEvidenceKnownMarksLocked(facts *domain.StudyEvidenceFacts, owner, language string) {
	events := make([]fixtureStudyKnownMarkEvent, 0, len(s.studyKnownMarkEvents))
	for _, event := range s.studyKnownMarkEvents {
		if event.OwnerID == owner && event.Language == language {
			events = append(events, event)
		}
	}
	slices.SortStableFunc(events, func(a, b fixtureStudyKnownMarkEvent) int { return a.OccurredAt.Compare(b.OccurredAt) })
	for _, event := range events {
		history := facts.Histories[event.StudyItem]
		// Copy before appending so a read never writes into a seeded slice.
		history.KnownMarks = append(slices.Clip(history.KnownMarks), domain.StudyEvidenceKnownMark{
			At: event.OccurredAt, Action: event.Action, ReplacedDiscard: event.ReplacedDiscard,
		})
		facts.Histories[event.StudyItem] = history
	}
}

// StudyEvidenceForms is the forms Study has shown the learner in a language,
// built from the same sources as the PostgreSQL store (ADR 0088): a graded
// review's material target and every used Review context's form. Seeded
// evidence is included, so a browser scenario can state the forms its
// Review-context ranking sees.
func (s *Store) StudyEvidenceForms(_ context.Context, owner, language string) (domain.StudyEvidenceForms, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	forms := domain.StudyEvidenceForms{}
	s.addSeededStudyEvidenceForms(forms, owner, language)
	materials := s.studyMaterialsByIDLocked()
	s.addReviewedStudyEvidenceForms(forms, materials, owner, language)
	return forms, nil
}

// addSeededStudyEvidenceForms adds the canned forms a browser scenario seeded.
// The caller holds s.mu.
func (s *Store) addSeededStudyEvidenceForms(forms domain.StudyEvidenceForms, owner, language string) {
	for _, seeded := range s.studyEvidence {
		if seeded.owner != owner || seeded.language != language {
			continue
		}
		for item, surfaces := range seeded.facts.Forms {
			for surface, at := range surfaces {
				forms.Add(item, surface, at)
			}
		}
	}
}

// addReviewedStudyEvidenceForms adds the material target and the used Review
// context form of every graded review. The caller holds s.mu.
func (s *Store) addReviewedStudyEvidenceForms(forms domain.StudyEvidenceForms, materials map[string]domain.StudyMaterial, owner, language string) {
	for _, entry := range s.studyReviewLog {
		progress := s.progressByIDLocked(owner, entry.ProgressID)
		if progress == nil || progress.Language != language {
			continue
		}
		if material, ok := materials[entry.MaterialID]; ok {
			forms.Add(progress.StudyItem, material.TargetWord, entry.ReviewedAt)
		}
		if entry.ReviewContextID == "" {
			continue
		}
		if reviewContext, ok := s.reviewContextLocked(owner, progress.ID, entry.ReviewContextID); ok {
			forms.Add(progress.StudyItem, reviewContext.Form.Surface, entry.ReviewedAt)
		}
	}
}

// studyMaterialsByIDLocked indexes every material record, current and
// superseded. The caller holds s.mu.
func (s *Store) studyMaterialsByIDLocked() map[string]domain.StudyMaterial {
	materials := make(map[string]domain.StudyMaterial, len(s.studyMaterial))
	for _, material := range s.studyMaterial {
		materials[material.ID] = material
	}
	return materials
}
