package study

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/studyrules"
	"github.com/riverqueue/river"
)

// StudyPrepareAheadArgs asks for the Study prepare-ahead job's planning. It
// carries no learner or language: the job prepares every learner and language
// the day rollover plans.
type StudyPrepareAheadArgs struct{}

// Kind names the job for River.
func (StudyPrepareAheadArgs) Kind() string { return "study_prepare_ahead" }

// StudyPrepareAheadPlanner plans every learner's and language's preparation
// ahead of the Study day start.
type StudyPrepareAheadPlanner interface {
	PlanStudyPrepareAhead(ctx context.Context) error
}

// StudyPrepareAheadWorker queues one coalesced plan and the Review contexts
// still needed for every learner and Study language the rollover plans, two
// hours before the Study day starts, so yesterday's reading is ready for the
// new day's plan without Study being opened.
type StudyPrepareAheadWorker struct {
	river.WorkerDefaults[StudyPrepareAheadArgs]
	Planner StudyPrepareAheadPlanner
}

// AddStudyPrepareAheadWorker registers the prepare-ahead worker and returns it
// so the planner can be attached once the River client exists.
func AddStudyPrepareAheadWorker(workers *river.Workers) *StudyPrepareAheadWorker {
	worker := &StudyPrepareAheadWorker{}
	river.AddWorker(workers, worker)
	return worker
}

// Work plans every learner's and language's preparation ahead.
func (w *StudyPrepareAheadWorker) Work(ctx context.Context, job *river.Job[StudyPrepareAheadArgs]) error {
	if job == nil || w.Planner == nil {
		return errors.New("study: prepare ahead worker is not configured")
	}
	return w.Planner.PlanStudyPrepareAhead(ctx)
}

// StudyPrepareAheadPeriodicJob is the River periodic job that runs two hours
// before each Study day starts (03:00 Europe/Berlin). It does not run when a
// server becomes leader, and the plan never waits for it.
func StudyPrepareAheadPeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(studyPrepareAheadSchedule{}, func() (river.JobArgs, *river.InsertOpts) {
		return StudyPrepareAheadArgs{}, &river.InsertOpts{
			Queue: Queue, MaxAttempts: maxPreparationAttempts,
			UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
		}
	}, &river.PeriodicJobOpts{ID: "study_prepare_ahead", RunOnStart: false})
}

// studyPrepareAheadSchedule returns the next instant two hours before a Study
// day starts, strictly after the given time, so the job runs at 03:00
// Europe/Berlin across daylight-saving changes without special-casing them.
type studyPrepareAheadSchedule struct{}

func (studyPrepareAheadSchedule) Next(current time.Time) time.Time {
	nextStart := domain.NextStudyDayStart(current)
	candidate := nextStart.Add(-2 * time.Hour)
	for !candidate.After(current) {
		nextStart = domain.NextStudyDayStart(nextStart)
		candidate = nextStart.Add(-2 * time.Hour)
	}
	return candidate
}

// PlanStudyPrepareAhead queues one coalesced Study preparation plan and the
// Review contexts still needed for every served learner and language the Study
// day rollover plans. It makes no daily plan, and the plan never waits for it.
// A language's failure does not stop the others; the combined error is returned
// so River retries.
func (s *Service) PlanStudyPrepareAhead(ctx context.Context) error {
	targets, err := s.targets.ListStudyPlanningTargets(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, target := range targets {
		if target.Language == "" || !studyrules.Available(target.Language) {
			continue
		}
		if err := s.prepareAheadTarget(ctx, target.Owner, target.Language); err != nil {
			errs = append(errs, fmt.Errorf("prepare study ahead for %s/%s: %w", target.Owner, target.Language, err))
		}
	}
	return errors.Join(errs...)
}

// prepareAheadTarget queues one coalesced plan and the Review contexts still
// needed for one learner and language.
func (s *Service) prepareAheadTarget(ctx context.Context, owner, language string) error {
	if err := s.enqueueCoalescedPlan(ctx, owner, language); err != nil {
		return fmt.Errorf("enqueue study prepare ahead planning: %w", err)
	}
	if err := s.EnqueueReviewContextPreparation(ctx, owner, language); err != nil {
		return fmt.Errorf("prepare ahead review contexts: %w", err)
	}
	return nil
}
