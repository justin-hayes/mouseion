//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// planFormFields adds the active daily-plan entry's markers for a card, so a
// shared-route answer or action binds to its plan entry.
func (s *studyHarness) planFormFields(card domain.StudyProgress) url.Values {
	s.t.Helper()
	fields := url.Values{}
	plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	if err != nil {
		return fields
	}
	for _, item := range plan.Items {
		if !item.Active() {
			continue
		}
		if item.Item.ItemKind == card.ItemKind && item.Item.CanonicalLemma == card.CanonicalLemma &&
			item.Item.UPOS == card.UPOS && item.Item.LexicalDiscriminator == card.LexicalDiscriminator {
			fields.Set("plan_item", item.ID)
			fields.Set("plan_kind", string(item.Kind))
			return fields
		}
	}
	return fields
}

// withPlanFields adds the card's active plan markers to a form.
func (s *studyHarness) withPlanFields(form url.Values, card domain.StudyProgress) url.Values {
	s.t.Helper()
	for key, values := range s.planFormFields(card) {
		if form.Get(key) == "" {
			form.Set(key, values[0])
		}
	}
	return form
}

func (s *studyHarness) grade(card domain.StudyProgress, grade string) {
	s.t.Helper()
	form := url.Values{"language": {"de"}, "progress": {card.ID}, "reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "grade": {grade}}
	response := s.post("/study/grades", s.withPlanFields(form, card))
	require.Equal(s.t, http.StatusSeeOther, response.Code)
}

func (s *studyHarness) page() string {
	s.t.Helper()
	return getAs(s.t, s.h, "/de/study", s.cookies).Body.String()
}

func (s *studyHarness) today() domain.StudyToday {
	return domain.StudyFinishLine(s.progress(), s.clock.Now())
}

// berlinTime is a wall-clock time, on the hour, in the Study day's zone.
func berlinTime(t *testing.T, day, hour int) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	return time.Date(2026, time.November, day, hour, 0, 0, 0, zone)
}

// introduceAllGotIt presents today's planned new words and answers every card
// Got it.
func (s *studyHarness) introduceAllGotIt() {
	s.t.Helper()
	s.take()
	s.gradeAll()
}
