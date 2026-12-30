package study

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeStudyPrepareAheadPlanner struct {
	called bool
	err    error
}

func (p *fakeStudyPrepareAheadPlanner) PlanStudyPrepareAhead(context.Context) error {
	p.called = true
	return p.err
}

func TestStudyPrepareAheadWorkerPlansEveryLearnerAndLanguage(t *testing.T) {
	planner := &fakeStudyPrepareAheadPlanner{}
	worker := &StudyPrepareAheadWorker{Planner: planner}

	require.NoError(t, worker.Work(context.Background(), &river.Job[StudyPrepareAheadArgs]{Args: StudyPrepareAheadArgs{}}))

	assert.True(t, planner.called, "the prepare-ahead job plans ahead for every learner and language")
}

func TestStudyPrepareAheadWorkerReturnsThePlannerErrorSoRiverRetries(t *testing.T) {
	failure := errors.New("database down")
	worker := &StudyPrepareAheadWorker{Planner: &fakeStudyPrepareAheadPlanner{err: failure}}

	err := worker.Work(context.Background(), &river.Job[StudyPrepareAheadArgs]{Args: StudyPrepareAheadArgs{}})

	assert.ErrorIs(t, err, failure)
}

func TestStudyPrepareAheadWorkerWithoutAPlannerOrJobIsNotConfigured(t *testing.T) {
	t.Run("no planner", func(t *testing.T) {
		err := (&StudyPrepareAheadWorker{}).Work(context.Background(), &river.Job[StudyPrepareAheadArgs]{})
		require.Error(t, err)
	})
	t.Run("no job", func(t *testing.T) {
		err := (&StudyPrepareAheadWorker{Planner: &fakeStudyPrepareAheadPlanner{}}).Work(context.Background(), nil)
		require.Error(t, err)
	})
}

func TestStudyPrepareAheadScheduleRunsTwoHoursBeforeTheStudyDay(t *testing.T) {
	schedule := studyPrepareAheadSchedule{}
	location := domain.StudyLocation()
	date := func(year int, month time.Month, day, hour, minute int) time.Time {
		return time.Date(year, month, day, hour, minute, 0, 0, location)
	}
	cases := []struct {
		name    string
		current time.Time
		want    time.Time
	}{
		{"ordinary day before the run", date(2026, time.November, 25, 2, 30), date(2026, time.November, 25, 3, 0)},
		{"ordinary day before the Study day", date(2026, time.November, 25, 2, 59), date(2026, time.November, 25, 3, 0)},
		{"ordinary day at the run time", date(2026, time.November, 25, 3, 0), date(2026, time.November, 26, 3, 0)},
		{"ordinary day in the 03:00-05:00 window", date(2026, time.November, 25, 4, 59), date(2026, time.November, 26, 3, 0)},
		{"ordinary day at the Study day start", date(2026, time.November, 25, 5, 0), date(2026, time.November, 26, 3, 0)},
		{"ordinary evening", date(2026, time.November, 25, 23, 0), date(2026, time.November, 26, 3, 0)},
		{"daylight saving starts", date(2027, time.March, 27, 5, 0), date(2027, time.March, 28, 3, 0)},
		{"daylight saving starts after the run", date(2027, time.March, 28, 4, 0), date(2027, time.March, 29, 3, 0)},
		{"daylight saving ends", date(2027, time.October, 30, 5, 0), date(2027, time.October, 31, 3, 0)},
		{"daylight saving ends after the run", date(2027, time.October, 31, 4, 0), date(2027, time.November, 1, 3, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := schedule.Next(tc.current)
			require.Equal(t, tc.want, got)
			require.True(t, got.After(tc.current), "the next run is strictly after the current time")
			require.Equal(t, 2*time.Hour, domain.NextStudyDayStart(got).Sub(got),
				"the run is two hours before the Study day starts")
		})
	}
	t.Run("follows daylight-saving changes", func(t *testing.T) {
		spring := date(2027, time.March, 27, 5, 0)
		fall := date(2027, time.October, 30, 5, 0)
		require.Equal(t, 21*time.Hour, schedule.Next(spring).Sub(spring))
		require.Equal(t, 23*time.Hour, schedule.Next(fall).Sub(fall))
	})
}

// periodicJobConfig is the configuration a River periodic job carries for the
// two options this package asserts.
type periodicJobConfig struct {
	id         string
	runOnStart bool
}

// periodicJobConfigOf reads a River periodic job's ID and RunOnStart. River
// keeps PeriodicJob's fields unexported and offers no accessor for them: its
// public PeriodicJobBundle only adds or removes whole jobs. This is the one
// narrow reflection check in the package, isolated here so it fails loudly if
// River's internal layout changes. The server registers the job returned by
// StudyPrepareAheadPeriodicJob unchanged (cmd/server/main.go adds it to
// PeriodicJobs()), so it inherits RunOnStart: false from the options checked
// here.
func periodicJobConfigOf(t *testing.T, job *river.PeriodicJob) periodicJobConfig {
	t.Helper()
	require.NotNil(t, job, "the periodic job is built")
	opts := reflect.ValueOf(job).Elem().FieldByName("opts")
	require.True(t, opts.IsValid() && opts.Kind() == reflect.Pointer && !opts.IsNil(), "River's PeriodicJob still stores its options")
	opts = opts.Elem()
	id := opts.FieldByName("ID")
	runOnStart := opts.FieldByName("RunOnStart")
	require.True(t, id.IsValid() && runOnStart.IsValid(), "River's PeriodicJobOpts still carry ID and RunOnStart")
	return periodicJobConfig{id: id.String(), runOnStart: runOnStart.Bool()}
}

func TestStudyPrepareAheadPeriodicJobIsConfigured(t *testing.T) {
	t.Parallel()
	job := StudyPrepareAheadPeriodicJob()
	require.NotNil(t, job)

	t.Run("named for the prepare-ahead job", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, (StudyPrepareAheadArgs{}).Kind(), periodicJobConfigOf(t, job).id)
	})
	t.Run("does not run when the server starts", func(t *testing.T) {
		t.Parallel()
		require.False(t, periodicJobConfigOf(t, job).runOnStart, "prepare ahead does not run when the server starts")
	})
}

func TestStudyPrepareAheadArgsKind(t *testing.T) {
	assert.Equal(t, "study_prepare_ahead", (StudyPrepareAheadArgs{}).Kind())
}

// prepareAheadWord is a Mature, non-held word with no ready Review context, due
// at the given time.
func prepareAheadWord(id, language string, due time.Time) domain.StudyProgress {
	return domain.StudyProgress{
		ID: id, StudyItem: domain.WordItem(language, "lemma-"+id, "NOUN", ""),
		Memory: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays, Due: due},
	}
}

// planningJobLanguages lists the languages of the planning jobs the Service
// inserted, in insertion order.
func planningJobLanguages(client *recordingRiver) []string {
	languages := make([]string, 0)
	for _, args := range client.jobs {
		if plan, ok := args.(PlanPreparationArgs); ok {
			languages = append(languages, plan.Language)
		}
	}
	return languages
}

// reviewContextProgressIDs counts the Review-context jobs inserted per progress
// word.
func reviewContextProgressIDs(client *recordingRiver) map[string]int {
	counts := make(map[string]int)
	for _, batch := range client.insertMany {
		for _, param := range batch {
			args, ok := param.Args.(PrepareReviewContextArgs)
			if ok {
				counts[args.ProgressID]++
			}
		}
	}
	return counts
}

func TestStudyPrepareAheadQueuesEachServedTargetOnce(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	store := &planStore{
		targets: []persistence.StudyPlanningTarget{
			{Owner: "owner", Language: "de"},
			{Owner: "owner", Language: "it"},
			{Owner: "owner", Language: ""},
		},
		progressByLanguage: map[string][]domain.StudyProgress{
			"de": {prepareAheadWord("p-de", "de", now.Add(time.Hour))},
			"it": {prepareAheadWord("p-it", "it", now.Add(time.Hour))},
		},
	}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)

	require.NoError(t, service.PlanStudyPrepareAhead(t.Context()))

	t.Run("each served language is queued once", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"de", "it"}, planningJobLanguages(client))
	})
	t.Run("each served language queues its Review contexts still needed", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, map[string]int{"p-de": 1, "p-it": 1}, reviewContextProgressIDs(client))
	})
}

func TestStudyPrepareAheadCoalescesAPlanForABurst(t *testing.T) {
	t.Parallel()
	store := &planStore{
		targets: []persistence.StudyPlanningTarget{{Owner: "owner", Language: "de"}},
	}
	service, client := newPlanner(t, store)

	require.NoError(t, service.PlanStudyPrepareAhead(t.Context()))
	require.NoError(t, service.PlanStudyPrepareAhead(t.Context()))

	assert.Equal(t, []string{"de"}, planningJobLanguages(client), "a waiting plan absorbs a second prepare-ahead job")
}

func TestStudyPrepareAheadContinuesPastAFailingLanguage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	failure := errors.New("insert failed")
	store := &planStore{
		targets: []persistence.StudyPlanningTarget{
			{Owner: "owner", Language: "de"},
			{Owner: "owner", Language: "it"},
			{Owner: "owner", Language: "fr"},
		},
		progressByLanguage: map[string][]domain.StudyProgress{
			"de": {prepareAheadWord("p-de", "de", now.Add(time.Hour))},
			"it": {prepareAheadWord("p-it", "it", now.Add(time.Hour))},
			"fr": {prepareAheadWord("p-fr", "fr", now.Add(time.Hour))},
		},
	}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)
	client.insertTxErrs = map[string]error{"it": failure}

	err := service.PlanStudyPrepareAhead(t.Context())

	require.ErrorIs(t, err, failure)
	t.Run("the next language is still queued", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"de", "fr"}, planningJobLanguages(client))
	})
	t.Run("the next language's Review contexts are still queued", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, map[string]int{"p-de": 1, "p-fr": 1}, reviewContextProgressIDs(client))
	})
}

func TestStudyPrepareAheadReturnsTargetListErrors(t *testing.T) {
	t.Parallel()
	failure := errors.New("database down")
	store := &planStore{targetsErr: failure}
	service, client := newPlanner(t, store)

	err := service.PlanStudyPrepareAhead(t.Context())

	require.ErrorIs(t, err, failure)
	t.Run("no planning job is inserted", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, client.jobs)
	})
	t.Run("no batch job is inserted", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, client.insertMany)
	})
}

func TestStudyPrepareAheadReturnsReviewContextErrorsAfterQueueingPlans(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	failure := errors.New("insert failed")
	store := &planStore{
		targets: []persistence.StudyPlanningTarget{{Owner: "owner", Language: "de"}},
		progressByLanguage: map[string][]domain.StudyProgress{
			"de": {prepareAheadWord("p-de", "de", now.Add(time.Hour))},
		},
	}
	service, client := newPlanner(t, store)
	service.WithReviewContexts(true)
	client.insertManyErr = failure

	err := service.PlanStudyPrepareAhead(t.Context())

	require.ErrorIs(t, err, failure)
	assert.Equal(t, []string{"de"}, planningJobLanguages(client), "the plan is queued before its Review contexts")
}
