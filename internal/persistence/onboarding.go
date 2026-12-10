package persistence

import (
	"context"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// OnboardingEreaderStepSkipped reports whether the learner has skipped the
// onboarding checklist's e-reader step.
func (s *PostgresStore) OnboardingEreaderStepSkipped(ctx context.Context, owner string) (bool, error) {
	skipped, err := s.queries().GetOnboardingEreaderStepSkipped(ctx, owner)
	if err != nil {
		return false, missing(err)
	}
	return skipped, nil
}

// SkipOnboardingEreaderStep records that the learner skipped the e-reader step.
// A skip is permanent: skipping again keeps the first time.
func (s *PostgresStore) SkipOnboardingEreaderStep(ctx context.Context, owner string, at time.Time) error {
	affected, err := s.queries().SkipOnboardingEreaderStep(ctx, sqlcgen.SkipOnboardingEreaderStepParams{
		ID: owner, EreaderStepSkippedAt: pgTimeArgPtr(&at),
	})
	if err == nil && affected == 0 {
		return ErrNotFound
	}
	return err
}
