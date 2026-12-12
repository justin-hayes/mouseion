package study

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/riverqueue/river"
)

// DayRolloverArgs asks for the Study-day rollover's planning. It carries no
// learner or language: the rollover plans every learner and language with
// Study progress.
type DayRolloverArgs struct{}

// Kind names the job for River.
func (DayRolloverArgs) Kind() string { return "study_day_rollover" }

// DayRolloverPlanner plans every learner's and language's Review contexts at
// the Study day rollover.
type DayRolloverPlanner interface {
	PlanDayRollover(ctx context.Context) error
}

// DayRolloverWorker queues a coalesced plan for every learner and Study
// language with progress, so Review contexts are prepared ahead without Today
// being opened.
type DayRolloverWorker struct {
	river.WorkerDefaults[DayRolloverArgs]
	Planner DayRolloverPlanner
}

// AddDayRolloverWorker registers the rollover worker and returns it so the
// planner can be attached once the River client exists.
func AddDayRolloverWorker(workers *river.Workers) *DayRolloverWorker {
	worker := &DayRolloverWorker{}
	river.AddWorker(workers, worker)
	return worker
}

// Work plans every learner's and language's Review contexts.
func (w *DayRolloverWorker) Work(ctx context.Context, job *river.Job[DayRolloverArgs]) error {
	if job == nil || w.Planner == nil {
		return errors.New("study: day rollover worker is not configured")
	}
	return w.Planner.PlanDayRollover(ctx)
}

// StudyDayRolloverPeriodicJob is the River periodic job that runs one rollover
// at each Study day start (05:00 Europe/Berlin). RunOnStart runs one when a
// server becomes leader too, so a restart after the rollover still prepares the
// day's contexts.
func StudyDayRolloverPeriodicJob() *river.PeriodicJob {
	return river.NewPeriodicJob(studyDayRolloverSchedule{}, func() (river.JobArgs, *river.InsertOpts) {
		return DayRolloverArgs{}, &river.InsertOpts{
			Queue: Queue, MaxAttempts: maxPreparationAttempts,
			UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: liveUniqueStates},
		}
	}, &river.PeriodicJobOpts{ID: "study_day_rollover", RunOnStart: true})
}

// studyDayRolloverSchedule returns the start of the Study day after the given
// time, so the rollover follows the Study day across daylight-saving changes.
type studyDayRolloverSchedule struct{}

func (studyDayRolloverSchedule) Next(current time.Time) time.Time {
	return domain.NextStudyDayStart(current)
}

// plannerTargetStore lists the learners and languages with Study progress that
// the day rollover plans.
type plannerTargetStore interface {
	ListStudyPlanningTargets(ctx context.Context) ([]persistence.StudyPlanningTarget, error)
}

// PlanDayRollover queues one coalesced plan and one coalesced check of the
// withdrawn words for every learner and Study language with progress, in every
// Study status. A job already waiting for a language absorbs the rollover, so a
// burst still queues one of each.
func (s *Service) PlanDayRollover(ctx context.Context) error {
	targets, err := s.targets.ListStudyPlanningTargets(ctx)
	if err != nil {
		return err
	}
	for _, target := range targets {
		if err := s.enqueueCoalescedPlan(ctx, target.Owner, target.Language); err != nil {
			return err
		}
		if err := s.EnqueueWithdrawnReview(ctx, target.Owner, target.Language); err != nil {
			return err
		}
	}
	return nil
}

// enqueueCoalescedPlan queues one plan for the learner and language in its own
// transaction, so the advisory lock releases with the insert.
func (s *Service) enqueueCoalescedPlan(ctx context.Context, owner, language string) (err error) {
	tx, err := s.material.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err := insertCoalescedPlan(ctx, s.material, tx, owner, language, s.now); err != nil {
		return fmt.Errorf("enqueue study day rollover planning: %w", err)
	}
	return tx.Commit(ctx)
}
