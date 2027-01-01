package webapp

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	studyDayFormPattern   = regexp.MustCompile(`(?s)<form\b[^>]*>.*?</form>`)
	studyDayActionPattern = regexp.MustCompile(`<form\b[^>]*\baction="([^"]*)"`)
	studyDayValuePattern  = regexp.MustCompile(`<input\b[^>]*\bname="study_day"[^>]*\bvalue="([^"]*)"`)
)

// studyDayFormsByAction returns each form in page grouped by its action.
func studyDayFormsByAction(t *testing.T, page string) map[string][]string {
	t.Helper()
	forms := map[string][]string{}
	for _, form := range studyDayFormPattern.FindAllString(page, -1) {
		match := studyDayActionPattern.FindStringSubmatch(form)
		if len(match) == 2 {
			forms[match[1]] = append(forms[match[1]], form)
		}
	}
	return forms
}

// assertFormsCarryStudyDay checks every form for each expected action carries
// name="study_day" with the rendered day. Grade forms share an action and are
// rendered twice per card, so the check runs over every matching form.
func assertFormsCarryStudyDay(t *testing.T, page, day string, actions ...string) {
	t.Helper()
	forms := studyDayFormsByAction(t, page)
	for _, action := range actions {
		require.NotEmpty(t, forms[action], "the card renders a form for %s", action)
		for _, form := range forms[action] {
			match := studyDayValuePattern.FindStringSubmatch(form)
			require.Len(t, match, 2, "the %s form carries study_day", action)
			assert.Equal(t, day, match[1], "the %s form carries the rendered Study day", action)
		}
	}
}

// TestStudyCardFormsCarryTheStudyDay covers all seven card form builders: the
// recognition card's grade, Discard, report and Mark as known forms and the
// Production card's grade, Discard and report forms carry the rendered Study
// day.
func TestStudyCardFormsCarryTheStudyDay(t *testing.T) {
	t.Parallel()
	const day = "2026-11-26"

	t.Run("recognition card forms", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.StudyDay = day
		page := renderStudyPage(t, view)
		assertFormsCarryStudyDay(t, page, day,
			"/study/grades",
			"/study/discards",
			"/study/reports",
			"/study/known-marks/card",
		)
	})

	t.Run("Production card forms", func(t *testing.T) {
		t.Parallel()
		view := productionCardView(productionCardWord(), productionMaterialSentence(), true)
		view.StudyDay = day
		page := renderProductionView(t, view)
		assertFormsCarryStudyDay(t, page, day,
			"/study/production/grades",
			"/study/discards",
			"/study/reports",
		)
	})
}
