package webapp

import (
	"bytes"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// renderStudyOverviewWithPriority renders the overview with the move notice and
// the Paused group's open state the query supplies.
func renderStudyOverviewWithPriority(t *testing.T, rows []studyOverviewRow, notice string, pausedOpen bool) string {
	t.Helper()
	var page bytes.Buffer
	require.NoError(t, StudyOverviewPage(domain.User{ID: "owner", Username: "learner"}, "csrf", nil, rows, "", notice, pausedOpen).Render(t.Context(), &page))
	return page.String()
}

// A Move control is offered only where a move applies: the first row cannot
// move up, the last cannot move down, and a language Study does not serve has
// no move at all.
func TestStudyOverviewShowsMoveControlsWhereAMoveApplies(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Place: 1, GroupSize: 3, CanMoveDown: true},
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Place: 2, GroupSize: 3, CanMoveUp: true, CanMoveDown: true},
		{Language: "it", Label: "Italian", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Place: 3, GroupSize: 3, CanMoveUp: true},
		{Language: "xx", Label: "Klingon", Available: false, Group: domain.StudyPriorityUnserved},
	}
	page := renderStudyOverviewWithPriority(t, rows, "", false)

	t.Run("the first row cannot move up", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `aria-label="Move French up"`)
		require.Contains(t, page, `aria-label="Move French down"`)
	})
	t.Run("a middle row moves either way", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `aria-label="Move German up"`)
		require.Contains(t, page, `aria-label="Move German down"`)
	})
	t.Run("the last row cannot move down", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `aria-label="Move Italian up"`)
		require.NotContains(t, page, `aria-label="Move Italian down"`)
	})
	t.Run("the buttons read Move up and Move down", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, ">Move up</button>")
		require.Contains(t, page, ">Move down</button>")
	})
	t.Run("a language Study does not serve has no move", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Move Klingon")
	})
}

// The overview renders the move notice in its status line, and opens the Paused
// group only when the moved language is in it.
func TestStudyOverviewShowsThePriorityNoticeAndOpensThePausedGroup(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Place: 1, GroupSize: 2},
		{Language: "el", Label: "Greek", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyPriorityPaused, Place: 1, GroupSize: 2},
		{Language: "ru", Label: "Russian", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyPriorityPaused, Place: 2, GroupSize: 2},
	}
	notice := "Greek is now number 1 of 2 of your paused languages."

	t.Run("the notice is shown and the Paused group is open", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithPriority(t, rows, notice, true)
		require.Contains(t, page, `id="study-priority-notice"`)
		require.Contains(t, page, notice)
		require.Contains(t, page, "<details open>")
	})
	t.Run("without the query the notice is left off and the group is closed", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithPriority(t, rows, "", false)
		require.NotContains(t, page, `id="study-priority-notice"`)
		require.NotContains(t, page, "<details open>")
	})
}
