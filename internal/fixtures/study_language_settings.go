package fixtures

// Contract status: contractual. Study status reading and setting must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyLanguageStatuses is the Study status the learner chose for each study
// language; a language with none is absent and is Acquiring.
func (s *Store) StudyLanguageStatuses(_ context.Context, owner string) (map[string]domain.StudyStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.studyStatuses[owner]), nil
}

// SetStudyLanguageStatus records the language's Study status and applies the
// same A2 transition rule as SetStudyStatusAndReplan (ADR 0193 §6; the
// 2026-12-29 amendment A2).
func (s *Store) SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error {
	_, err := s.ChangeStudyStatus(ctx, owner, language, status, now)
	return err
}

// ChangeStudyStatus records the language's Study status and amends today's
// plan in one locked operation, matching PostgreSQL (ADR 0193 §3, §6, §9; the
// 2026-12-29 amendment A2). Only an existing plan that has held an entry is
// amended: a missing plan or a plan with no entries is left for the ordinary
// plan-making and first-fill rules. Setting is preserved, and it returns the
// previous status.
func (s *Store) ChangeStudyStatus(_ context.Context, owner, language string, status domain.StudyStatus, now time.Time) (domain.StudyStatus, error) {
	if _, ok := domain.ParseStudyStatus(string(status)); !ok {
		return "", fmt.Errorf("set Study status: unknown status %q", status)
	}
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := domain.StudyStatusOf(s.studyStatuses[owner], language)
	s.setStudyStatusLocked(owner, language, status)
	plan := s.findStudyDayPlanOfDayLocked(owner, language, studyDay)
	if plan == nil || len(plan.Items) == 0 || previous == status {
		return previous, nil
	}
	updated, err := domain.RecomputeStudyDayPlanForStatus(*plan, previous, status, now)
	if err != nil {
		return "", err
	}
	*plan = updated
	s.assignStudyDayPlanItemIDsLocked(plan)
	return previous, nil
}

// setStudyStatusLocked records the learner's chosen status for one language.
// The caller holds s.mu.
func (s *Store) setStudyStatusLocked(owner, language string, status domain.StudyStatus) {
	if s.studyStatuses == nil {
		s.studyStatuses = map[string]map[string]domain.StudyStatus{}
	}
	if s.studyStatuses[owner] == nil {
		s.studyStatuses[owner] = map[string]domain.StudyStatus{}
	}
	s.studyStatuses[owner][language] = status
}

// StudyLanguageLastStudied returns each study language's latest recognition or
// Production review time; a language with no review is absent (ADR 0195 §4).
func (s *Store) StudyLanguageLastStudied(_ context.Context, owner string) (map[string]time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	languages := map[string]string{}
	for _, progress := range s.studyProgress {
		if progress.OwnerID == owner {
			languages[progress.ID] = progress.Language
		}
	}
	last := map[string]time.Time{}
	noteLastStudiedFromRecognition(s.studyReviewLog, owner, languages, last)
	noteLastStudiedFromProduction(s.studyProduction, s.studyProductionLog, owner, languages, last)
	return last, nil
}

func noteLastStudied(last map[string]time.Time, language string, at time.Time) {
	if at.After(last[language]) {
		last[language] = at
	}
}

func noteLastStudiedFromRecognition(log []domain.StudyReviewLog, owner string, languages map[string]string, last map[string]time.Time) {
	for _, entry := range log {
		if entry.OwnerID != owner {
			continue
		}
		if language, ok := languages[entry.ProgressID]; ok {
			noteLastStudied(last, language, entry.ReviewedAt)
		}
	}
}

func noteLastStudiedFromProduction(production []domain.ProductionProgress, log []domain.StudyProductionReviewLog, owner string, languages map[string]string, last map[string]time.Time) {
	productionLanguages := map[string]string{}
	for _, item := range production {
		if item.OwnerID == owner {
			productionLanguages[item.ID] = languages[item.ProgressID]
		}
	}
	for _, entry := range log {
		if entry.OwnerID != owner {
			continue
		}
		if language := productionLanguages[entry.ProductionID]; language != "" {
			noteLastStudied(last, language, entry.ReviewedAt)
		}
	}
}

// StudyNewWordsPerDay returns the language's New words a day setting; a NULL
// setting and a language with no row both read as the default 10, while an
// explicit 0 is preserved (ADR 0193 §3, §9).
func (s *Store) StudyNewWordsPerDay(_ context.Context, owner, language string) (domain.StudyNewWordsPerDay, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if value, ok := s.studyNewWordsPerDay[owner][language]; ok {
		return value, nil
	}
	return domain.DefaultStudyNewWordsPerDay, nil
}

// SetStudyNewWordsPerDay records the language's New words a day setting and
// lowers today's plan on a strict decrease, discarding the previous value.
func (s *Store) SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	_, err := s.ChangeStudyNewWordsPerDay(ctx, owner, language, value, now)
	return err
}

// ChangeStudyNewWordsPerDay records the language's New words a day setting. A
// language with no setting row gets one with the Acquiring status; an existing
// row keeps its status. An existing plan for today is lowered in the same
// locked operation only when the new effective value is a strict decrease from
// the effective previous value (an absent row or NULL reads as 10): lowering
// removes unshown new-word entries from the end and re-spreads the rest, while
// raising or saving the same value changes nothing and restores no tombstone.
// It returns the effective previous value.
func (s *Store) ChangeStudyNewWordsPerDay(_ context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) (domain.StudyNewWordsPerDay, error) {
	if !value.Valid() {
		return 0, fmt.Errorf("set Study new words per day: invalid value %d", value)
	}
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, ok := s.studyNewWordsPerDay[owner][language]
	if !ok {
		previous = domain.DefaultStudyNewWordsPerDay
	}
	if s.studyNewWordsPerDay == nil {
		s.studyNewWordsPerDay = map[string]map[string]domain.StudyNewWordsPerDay{}
	}
	if s.studyNewWordsPerDay[owner] == nil {
		s.studyNewWordsPerDay[owner] = map[string]domain.StudyNewWordsPerDay{}
	}
	if s.studyStatuses[owner] == nil {
		// A row written here carries the Acquiring status, as the Postgres
		// upsert's insert branch does.
		if s.studyStatuses == nil {
			s.studyStatuses = map[string]map[string]domain.StudyStatus{}
		}
		s.studyStatuses[owner] = map[string]domain.StudyStatus{}
	}
	if _, exists := s.studyStatuses[owner][language]; !exists {
		s.studyStatuses[owner][language] = domain.StudyStatusAcquiring
	}
	s.studyNewWordsPerDay[owner][language] = value
	if value >= previous {
		return previous, nil
	}
	if err := s.recomputeStudyDayPlanForSettingLocked(owner, language, previous, value, now); err != nil {
		return 0, err
	}
	return previous, nil
}
