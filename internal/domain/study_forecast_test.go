package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyForecastCountsReviewsDueOnTheNextStudyDayOrEarlier(t *testing.T) {
	now := berlin(11, 25, 21, 0)
	withdrawn := reviewWord("withdrawn", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 25, 8, 0))
	withdrawn.Withdrawn = true
	progress := []StudyProgress{
		reviewWord("tomorrow-early", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("tomorrow-evening", StudyStateReview, berlin(11, 26, 20, 0), berlin(11, 20, 8, 0)),
		reviewWord("tomorrow-last-minute", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("overdue", StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 8, 0)),
		reviewWord("repeating-tonight", StudyStateLearning, berlin(11, 25, 21, 10), berlin(11, 25, 21, 0)),
		reviewWord("day-after", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("untouched", StudyStateNew, berlin(11, 25, 20, 0), time.Time{}),
		withdrawn,
	}
	assert.Equal(t, 5, StudyForecast(progress, now))
}

func TestStudyForecastUsesTheSameDayBoundaryAsToday(t *testing.T) {
	// 03:00 on 26 November still belongs to the Study day that began on 25 November.
	now := berlin(11, 26, 3, 0)
	progress := []StudyProgress{
		reviewWord("a", StudyStateReview, berlin(11, 26, 4, 0), berlin(11, 20, 8, 0)),
		reviewWord("b", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 20, 8, 0)),
		reviewWord("c", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("d", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 20, 8, 0)),
	}
	assert.Equal(t, 3, StudyForecast(progress, now), "the next Study day began at 05:00 on 26 November and ends at 05:00 on 27 November")
}

func TestStudyForecastCountsAlreadyKnownFirstReviewAsAnOrdinaryReview(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	next := NextStudyDayStart(now)
	alreadyKnown := reviewWord("already-known", StudyStateReview, next, now)
	alreadyKnown.Memory.ScheduledDays = MatureDays

	assert.Equal(t, 1, StudyForecast([]StudyProgress{alreadyKnown}, now), "an Already-known answer's first review is an ordinary review in the forecast")
}

func TestStudyForecastOmitsARecognitionOnlyHeldWord(t *testing.T) {
	now := berlin(11, 25, 21, 0)
	marked := reviewWord("marked", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0))
	marked.Held = true
	marked.RecognitionOnlyHold = true

	assert.Equal(t, 0, StudyForecast([]StudyProgress{marked}, now), "a Marked known word gets no recognition reviews, so it is not forecast")
}

func TestStudyForecastFormsNeeded(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 21, 0)
	tomorrowStart := NextStudyDayStart(now)
	afterNextDay := NextStudyDayStart(tomorrowStart)
	mature := func(lemma string) StudyProgress {
		p := reviewWord(lemma, StudyStateReview, berlin(12, 25, 9, 0), berlin(11, 20, 9, 0))
		p.Language = "de"
		p.Memory.ScheduledDays = MatureDays
		return p
	}
	productionReview := func(word StudyProgress, due time.Time) ProductionProgress {
		return ProductionProgress{
			ID: "prod-" + word.ID, ProgressID: word.ID,
			Memory: StudyMemory{State: StudyStateReview, Due: due, LastReview: berlin(11, 20, 9, 0), Reps: 1},
		}
	}
	dueAt := tomorrowStart.Add(time.Hour)

	needed := mature("needed")
	neededProduction := productionReview(needed, dueAt)
	notDue := mature("not-due")
	noProduction := mature("no-production")
	include := mature("include")
	exclude := mature("exclude")
	notMature := reviewWord("not-mature", StudyStateReview, berlin(12, 25, 9, 0), berlin(11, 20, 9, 0))
	notMature.Language = "de"
	notMature.Memory.ScheduledDays = 1
	idiom := mature("idiom")
	idiom.ItemKind = StudyItemIdiom
	held := mature("held")
	held.Held = true
	marked := mature("marked")
	marked.Held = true
	marked.RecognitionOnlyHold = true
	reintroducing := mature("reintroducing")
	reintroducing.Reintroducing = true
	withdrawn := mature("withdrawn")
	withdrawn.Withdrawn = true

	first := mature("zebra")
	second := mature("apfel")
	third := mature("mond")

	cases := []struct {
		name       string
		progress   []StudyProgress
		production []ProductionProgress
		choices    map[StudyItem]StudyProductionChoice
		status     StudyStatus
		want       []StudyItem
	}{
		{
			name: "needed", progress: []StudyProgress{needed}, production: []ProductionProgress{neededProduction},
			status: StudyStatusAcquiring, want: []StudyItem{needed.StudyItem},
		},
		{
			name: "Paused", progress: []StudyProgress{needed}, production: []ProductionProgress{neededProduction},
			status: StudyStatusPaused, want: nil,
		},
		{
			name: "Maintaining", progress: []StudyProgress{needed}, production: []ProductionProgress{neededProduction},
			status: StudyStatusMaintaining, want: []StudyItem{needed.StudyItem},
		},
		{
			name: "not due by the next Study day", progress: []StudyProgress{notDue},
			production: []ProductionProgress{productionReview(notDue, afterNextDay)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "no Production progress", progress: []StudyProgress{noProduction},
			status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "include choice", progress: []StudyProgress{include},
			production: []ProductionProgress{productionReview(include, dueAt)},
			choices:    map[StudyItem]StudyProductionChoice{include.StudyItem: StudyProductionInclude},
			status:     StudyStatusAcquiring, want: nil,
		},
		{
			name: "exclude choice", progress: []StudyProgress{exclude},
			production: []ProductionProgress{productionReview(exclude, dueAt)},
			choices:    map[StudyItem]StudyProductionChoice{exclude.StudyItem: StudyProductionExclude},
			status:     StudyStatusAcquiring, want: nil,
		},
		{
			name: "not Mature", progress: []StudyProgress{notMature},
			production: []ProductionProgress{productionReview(notMature, dueAt)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "Idiom", progress: []StudyProgress{idiom},
			production: []ProductionProgress{productionReview(idiom, dueAt)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "held", progress: []StudyProgress{held},
			production: []ProductionProgress{productionReview(held, dueAt)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "held for recognition only", progress: []StudyProgress{marked},
			production: []ProductionProgress{productionReview(marked, dueAt)},
			status:     StudyStatusAcquiring, want: []StudyItem{marked.StudyItem},
		},
		{
			name: "re-introducing", progress: []StudyProgress{reintroducing},
			production: []ProductionProgress{productionReview(reintroducing, dueAt)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "withdrawn", progress: []StudyProgress{withdrawn},
			production: []ProductionProgress{productionReview(withdrawn, dueAt)}, status: StudyStatusAcquiring, want: nil,
		},
		{
			name: "identities come back in progress order", progress: []StudyProgress{first, second, third},
			production: []ProductionProgress{productionReview(third, dueAt), productionReview(first, dueAt), productionReview(second, dueAt)},
			status:     StudyStatusAcquiring, want: []StudyItem{first.StudyItem, second.StudyItem, third.StudyItem},
		},
		{
			name: "mixed eligibilities return only needed identities in progress order",
			progress: []StudyProgress{
				notDue, marked, noProduction, needed, include, exclude,
			},
			production: []ProductionProgress{
				productionReview(notDue, afterNextDay),
				productionReview(marked, dueAt),
				productionReview(needed, dueAt),
				productionReview(include, dueAt),
				productionReview(exclude, dueAt),
			},
			choices: map[StudyItem]StudyProductionChoice{
				include.StudyItem: StudyProductionInclude,
				exclude.StudyItem: StudyProductionExclude,
			},
			status: StudyStatusAcquiring, want: []StudyItem{marked.StudyItem, needed.StudyItem},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyForecastFormsNeeded(tc.progress, tc.production, tc.choices, tc.status, now))
		})
	}
}
