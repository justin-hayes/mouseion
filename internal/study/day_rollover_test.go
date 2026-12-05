package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeDayRolloverPlanner struct {
	called bool
	err    error
}

func (p *fakeDayRolloverPlanner) PlanDayRollover(context.Context) error {
	p.called = true
	return p.err
}

func TestDayRolloverWorkerPlansEveryLearnerAndLanguage(t *testing.T) {
	planner := &fakeDayRolloverPlanner{}
	worker := &DayRolloverWorker{Planner: planner}

	require.NoError(t, worker.Work(context.Background(), &river.Job[DayRolloverArgs]{Args: DayRolloverArgs{}}))

	assert.True(t, planner.called, "the rollover plans every learner and language")
}

func TestDayRolloverWorkerReturnsThePlannerErrorSoRiverRetries(t *testing.T) {
	failure := errors.New("database down")
	worker := &DayRolloverWorker{Planner: &fakeDayRolloverPlanner{err: failure}}

	err := worker.Work(context.Background(), &river.Job[DayRolloverArgs]{Args: DayRolloverArgs{}})

	assert.ErrorIs(t, err, failure)
}

func TestDayRolloverWorkerWithoutAPlannerIsNotConfigured(t *testing.T) {
	err := (&DayRolloverWorker{}).Work(context.Background(), &river.Job[DayRolloverArgs]{})

	assert.Error(t, err)
}

func TestStudyDayRolloverScheduleRunsAtTheStudyDayStart(t *testing.T) {
	schedule := studyDayRolloverSchedule{}
	location := domain.StudyLocation()

	assert.Equal(t,
		time.Date(2026, 11, 25, 5, 0, 0, 0, location),
		schedule.Next(time.Date(2026, 11, 25, 4, 59, 0, 0, location)),
		"a time before the Study day start runs at that day's start")
	assert.Equal(t,
		time.Date(2026, 11, 26, 5, 0, 0, 0, location),
		schedule.Next(time.Date(2026, 11, 25, 5, 0, 0, 0, location)),
		"the rollover itself runs the next day's start")
	assert.Equal(t,
		time.Date(2026, 11, 26, 5, 0, 0, 0, location),
		schedule.Next(time.Date(2026, 11, 25, 23, 0, 0, 0, location)),
		"an evening time runs the next day's start")
	// The clocks go back on 2026-10-25, so this Study day is 25 hours long.
	assert.Equal(t,
		25*time.Hour,
		schedule.Next(time.Date(2026, 10, 24, 5, 0, 0, 0, location)).Sub(time.Date(2026, 10, 24, 5, 0, 0, 0, location)),
		"the schedule follows the Study day across daylight-saving changes")
}

func TestStudyDayRolloverPeriodicJobIsConfigured(t *testing.T) {
	assert.NotNil(t, StudyDayRolloverPeriodicJob())
}
