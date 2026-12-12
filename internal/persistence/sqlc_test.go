package persistence

import (
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestLatestRunSignalFromViewMapsEveryLifecycleState pins the view state to
// the run signal it names. The failed view state stays the run's own failure
// whatever the accompanying status says: the evidence view reports "failed"
// only for a failed analysis run, whose status is always "analysis failed".
func TestLatestRunSignalFromViewMapsEveryLifecycleState(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		status string
		state  string
		want   domain.LatestRunSignal
	}{
		{name: "queued", state: "queued", want: domain.RunQueued},
		{name: "running", state: "running", want: domain.RunRunning},
		{name: "failed with analysis failed status", status: "analysis failed", state: "failed", want: domain.RunFailed},
		{name: "failed while analyzing", status: "analyzing", state: "failed", want: domain.RunFailed},
		{name: "cancelled", state: "cancelled", want: domain.RunCancelled},
		{name: "completed analyzed", status: "analyzed", state: "completed", want: domain.RunCompleted},
		{name: "completed not analyzed", status: "not analyzed", state: "completed", want: domain.RunPublicationFailed},
		{name: "completed awaiting publication", status: "analyzing", state: "completed", want: domain.RunPublicationPending},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := latestRunSignalFromView(tt.status, tt.state)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

// TestLatestRunSignalFromViewKeepsTheEmptySentinelAndRejectsUnknownState pins
// that the view's legitimate empty state maps to no run, while any other
// unparsable value is reported with its value instead of silently reading as
// no run (#3805).
func TestLatestRunSignalFromViewKeepsTheEmptySentinelAndRejectsUnknownState(t *testing.T) {
	t.Parallel()
	got, err := latestRunSignalFromView("", "")
	require.NoError(t, err)
	require.Equal(t, domain.RunNone, got)

	_, err = latestRunSignalFromView("", "paused")
	require.EqualError(t, err, `unknown job lifecycle state "paused"`)
}

// TestAnalysisSignalsFromViewRejectsUnknownRunState pins that an unknown view
// state fails the read rather than surfacing as a Book with no run.
func TestAnalysisSignalsFromViewRejectsUnknownRunState(t *testing.T) {
	t.Parallel()
	_, err := analysisSignalsFromView("", "", "", "", "", "paused", "", "")
	require.EqualError(t, err, `unknown job lifecycle state "paused"`)
}

// TestMyBookFromEvidenceRejectsUnknownCoverState covers the defensive parse the
// cover tables' check constraint should make unreachable.
func TestMyBookFromEvidenceRejectsUnknownCoverState(t *testing.T) {
	t.Parallel()
	_, err := myBookFromEvidence(sqlcgen.MyBooksEvidence{BookCoverState: "broken"}, "")
	require.EqualError(t, err, `unknown book cover state "broken"`)
}

// TestMyBookFromBrowseRowRejectsUnknownCoverState covers the browse row's
// propagation of the cover-state parse error.
func TestMyBookFromBrowseRowRejectsUnknownCoverState(t *testing.T) {
	t.Parallel()
	_, err := myBookFromBrowseRow(sqlcgen.BrowseMyBooksEvidenceRow{BookCoverState: "broken"})
	require.EqualError(t, err, `unknown book cover state "broken"`)
}
