//go:build integration

package webapp

import (
	"net/http"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runLookupResolutionJobs makes the store queue a Book's resolution in the
// transaction of the write that needs it, and starts a River client that runs
// the queued jobs as the server does.
func (s *resolutionSetup) runLookupResolutionJobs(t *testing.T) {
	t.Helper()
	s.store.SetLookupResolutionEnqueuer(analysis.EnqueueLookupResolutionTx)
	workers := river.NewWorkers()
	river.AddWorker(workers, &analysis.LookupResolutionWorker{Pool: s.store.Pool()})
	client, err := river.NewClient(riverpgxv5.New(s.store.Pool()), &river.Config{
		Queues:  map[string]river.QueueConfig{analysis.LookupResolutionQueue: {MaxWorkers: 2}},
		Workers: workers,
	})
	require.NoError(t, err)
	require.NoError(t, client.Start(t.Context()))
	testutil.StopOnCleanup(t, "Lookup resolution client", client.Stop)
}

// waitForLookupResolutionJobs waits until the queued resolution jobs have run.
func (s *resolutionSetup) waitForLookupResolutionJobs(t *testing.T, completed int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var done, live int
		require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE state='completed'), count(*) FILTER (WHERE state<>'completed') FROM river_job WHERE kind=$1`, (analysis.LookupResolutionArgs{}).Kind()).Scan(&done, &live))
		return done >= completed && live == 0
	}, 20*time.Second, 50*time.Millisecond, "the resolution job runs")
}

func TestLookupsSentThroughThePluginAreResolvedByTheQueuedJobAndMarkTheWordList(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runLookupResolutionJobs(t)
	s.link(t)
	s.buildWordList(t)

	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Berlin liegt weit entfernt. Das", ContextAfter: "am See gefällt mir.", LookedUpAt: 1790000002},
	))
	require.Equal(t, http.StatusOK, status, body)
	s.waitForLookupResolutionJobs(t, 1)

	detail := s.detail(t)
	assert.Contains(t, detail, `Das <strong>Haus</strong> am See ist alt.`, "the resolved sentence, with the surface emphasised")
	assert.Contains(t, detail, `Das <strong>Haus</strong> am See gefällt mir.`)
	assert.Contains(t, wordRow(s.words(t, ""), "haus"), "looked up 2×")
}

func TestUnlinkingADocumentClearsTheLookedUpMarks(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.runLookupResolutionJobs(t)
	s.buildWordList(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.book.ID, domain.BookDispositionToRead))
	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.5, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))
	status, body := s.postAsAlice(t, lookupBatchJSON(t, lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001}))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.book.ID))
	s.waitForLookupResolutionJobs(t, 1)
	require.Contains(t, wordRow(s.words(t, ""), "haus"), "looked up 1×")

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.book.ID, lookupsDigest))

	assert.NotContains(t, s.words(t, ""), "looked up", "the unlinked document's Lookups no longer mark the Book's words")
	var reason string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT reason FROM lookup_resolutions`).Scan(&reason))
	assert.Equal(t, "no_link", reason, "the resolution went back to unresolved for want of a link")
}
