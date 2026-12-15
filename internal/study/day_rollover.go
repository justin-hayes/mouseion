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

// PlanDayRollover makes each served learner and language's daily plan, then
// queues one coalesced plan, Review contexts for the plan's active reviews and
// one coalesced check of the withdrawn words, in every Study status. The
// targets are the learner's Books union Study-progress languages (and pending
// Primer claims), deduplicated and filtered to the languages Study serves. The
// plan is committed before Review contexts are queued, so a queue failure makes
// the rollover retry even when the plan already exists. A job already waiting
// for a language absorbs the rollover, so a burst still queues one of each.
func (s *Service) PlanDayRollover(ctx context.Context) error {
	targets, err := s.targets.ListStudyPlanningTargets(ctx)
	if err != nil {
		return err
	}
	now := s.now()
	for _, target := range targets {
		if !Available(target.Language) {
			continue
		}
		plan, err := s.EnsureStudyDayPlan(ctx, target.Owner, target.Language, now)
		if err != nil {
			return err
		}
		progress, err := s.planning.ListStudyProgress(ctx, target.Owner, target.Language)
		if err != nil {
			return err
		}
		planned := plannedReviewProgress(plan, progress)
		if err := s.PlanReviewContexts(ctx, target.Owner, target.Language, planned, len(planned)); err != nil {
			return fmt.Errorf("plan study day rollover review contexts: %w", err)
		}
		if err := s.enqueueCoalescedPlan(ctx, target.Owner, target.Language); err != nil {
			return err
		}
		if err := s.EnqueueWithdrawnReview(ctx, target.Owner, target.Language); err != nil {
			return err
		}
	}
	return nil
}

// plannedReviewProgress returns the Study progress of the plan's active
// incomplete review entries, in plan position order, so the rollover queues
// their Review contexts in that order.
func plannedReviewProgress(plan domain.StudyDayPlan, progress []domain.StudyProgress) []domain.StudyProgress {
	byIdentity := make(map[domain.StudyItem]domain.StudyProgress, len(progress))
	for _, word := range progress {
		byIdentity[word.StudyItem] = word
	}
	planned := make([]domain.StudyProgress, 0, len(plan.Items))
	for _, entry := range plan.Items {
		if entry.Kind != domain.StudyDayPlanReview || !entry.CompletedAt.IsZero() || !entry.RemovedAt.IsZero() {
			continue
		}
		for identity, word := range byIdentity {
			if identity.ItemKind == entry.Item.ItemKind && identity.CanonicalLemma == entry.Item.CanonicalLemma &&
				identity.UPOS == entry.Item.UPOS && identity.LexicalDiscriminator == entry.Item.LexicalDiscriminator {
				planned = append(planned, word)
				break
			}
		}
	}
	return planned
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
