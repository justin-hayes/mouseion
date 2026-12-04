//go:build integration

package persistence_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Document digests the Study planning scenarios push and look up.
const (
	planningDigest      = "11112222333344445555666677778888"
	planningOtherDigest = "88887777666655554444333322221111"
	planningUnlinked    = "99990000999900009999000099990000"
)

// studyPlanningFixture is a learner's Device and the Books the scenarios report
// on, with the jobs a Study planning enqueuer was given.
type studyPlanningFixture struct {
	h      *postgresHarness
	owner  string
	device string
	at     time.Time
	calls  []string
}

func newStudyPlanningFixture(t *testing.T) *studyPlanningFixture {
	t.Helper()
	h := newDirectPostgresHarness(t)
	return &studyPlanningFixture{
		h: h, owner: h.Seeds().Owner(), at: time.Now().UTC().Add(-time.Hour),
		device: h.SeedDevice(t, h.Seeds().Owner(), "Palma"),
	}
}

// capture sets a Study planning enqueuer that remembers each language it is
// given instead of queueing a job.
func (f *studyPlanningFixture) capture(t *testing.T) {
	t.Helper()
	f.h.store.SetStudyPlanningEnqueuer(func(_ context.Context, _ pgx.Tx, owner, language string) error {
		require.Equal(t, f.owner, owner, "planning is queued for the owner the report names")
		f.calls = append(f.calls, language)
		return nil
	})
}

// linkBook gives the learner an analyzed Book in language linked to digest.
func (f *studyPlanningFixture) linkBook(t *testing.T, language, digest string) {
	t.Helper()
	book := f.h.Seeds().SeedBook(t, f.owner, storecontract.BookSeed{Language: language})
	f.h.exec(t, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, f.owner, digest, book)
}

// seedBook is linkBook with the Book made Started.
func (f *studyPlanningFixture) seedBook(t *testing.T, language, digest string) {
	t.Helper()
	f.linkBook(t, language, digest)
	f.setStatus(t, digest, domain.BookStatusReading)
}

// setStatus records a live Book status report for the digest, linking it when
// the seed left it unlinked.
func (f *studyPlanningFixture) setStatus(t *testing.T, digest string, status domain.BookStatus) {
	t.Helper()
	receipt, err := f.h.store.RecordBookStatuses(f.h.ctx, f.owner, f.device, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: status, StatusDate: f.at.Format(time.DateOnly), ObservedAt: f.at,
		}},
	}, f.at)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
}

func (f *studyPlanningFixture) push(t *testing.T, digest, progress string, percentage float64) {
	t.Helper()
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{
		Document: digest, Progress: progress, Percentage: percentage, Device: "Palma", DeviceID: "palma-1",
	}, f.at))
}

// lookUp records one Lookup in digest and returns its receipt.
func (f *studyPlanningFixture) lookUp(t *testing.T, digest, word string) domain.LookupReceipt {
	t.Helper()
	receipt, err := f.h.store.RecordLookups(f.h.ctx, f.owner, f.device, domain.LookupBatch{
		Documents: []domain.PluginDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Lookups:   []domain.Lookup{{Digest: digest, Word: word, Selection: word, LookedUpAt: f.at}},
	}, f.at)
	require.NoError(t, err)
	return receipt
}

// planJobs counts the live planning jobs queued for a language.
func (f *studyPlanningFixture) planJobs(t *testing.T, language string) int {
	t.Helper()
	var n int
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT count(*) FROM river_job
		WHERE kind = $1 AND state IN ('available','pending','scheduled','retryable','running')
		  AND args->>'language' = $2`, (study.PlanPreparationArgs{}).Kind(), language).Scan(&n))
	return n
}

func TestAPushThatMovesAStartedBooksPositionQueuesStudyPlanning(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)
	f.capture(t)
	f.seedBook(t, "de", planningDigest)

	f.push(t, planningDigest, "p1", 0.1)
	assert.Equal(t, []string{"de"}, f.calls, "a first position moves the Started Book")

	f.calls = nil
	f.push(t, planningDigest, "p1", 0.1)
	assert.Empty(t, f.calls, "a push at the stored position is not a move")

	f.push(t, planningDigest, "p2", 0.1)
	assert.Equal(t, []string{"de"}, f.calls, "a later position moves the Book again")
}

func TestAPushThatDoesNotStartTheBookQueuesNoPlanning(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status domain.BookStatus
	}{
		{name: "To Read"},
		{name: "On hold", status: domain.BookStatusAbandoned},
		{name: "Read", status: domain.BookStatusComplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newStudyPlanningFixture(t)
			f.capture(t)
			f.linkBook(t, "", planningDigest)
			if tc.status != "" {
				f.setStatus(t, planningDigest, tc.status)
			}

			f.push(t, planningDigest, "p1", 0.1)
			assert.Empty(t, f.calls, "a Book that is not Started queues no planning")
		})
	}
}

func TestLookupsForALinkedBookQueueStudyPlanning(t *testing.T) {
	t.Parallel()
	t.Run("a linked Book queues its language", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		f.capture(t)
		f.linkBook(t, "", planningDigest)

		receipt := f.lookUp(t, planningDigest, "haus")
		require.Equal(t, 1, receipt.Accepted)
		assert.Equal(t, []string{"de"}, f.calls)
	})
	t.Run("an unlinked digest queues nothing", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		f.capture(t)
		f.linkBook(t, "", planningDigest)

		receipt := f.lookUp(t, planningUnlinked, "haus")
		require.Equal(t, 1, receipt.Accepted)
		assert.Empty(t, f.calls)
	})
	t.Run("a Book that is not Started still queues its language", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		f.capture(t)
		f.linkBook(t, "", planningDigest)
		f.setStatus(t, planningDigest, domain.BookStatusAbandoned)

		receipt := f.lookUp(t, planningDigest, "haus")
		require.Equal(t, 1, receipt.Accepted)
		assert.Equal(t, []string{"de"}, f.calls, "Lookups need only a Book in a study language")
	})
	t.Run("a duplicate-only batch queues nothing", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		f.capture(t)
		f.linkBook(t, "", planningDigest)

		require.Equal(t, 1, f.lookUp(t, planningDigest, "haus").Accepted)
		require.Equal(t, []string{"de"}, f.calls)

		f.calls = nil
		receipt := f.lookUp(t, planningDigest, "haus")
		assert.Equal(t, 1, receipt.Duplicates)
		assert.Empty(t, f.calls, "a batch that stored nothing new adds no work")
	})
	t.Run("several Books queue each language once", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		f.capture(t)
		f.linkBook(t, "", planningDigest)
		f.linkBook(t, "it", planningOtherDigest)

		require.Equal(t, 1, f.lookUp(t, planningDigest, "haus").Accepted)
		require.Equal(t, 1, f.lookUp(t, planningOtherDigest, "casa").Accepted)
		assert.Equal(t, []string{"de", "it"}, f.calls)
	})
}

func TestABurstOfDeviceReportsQueuesOnePlanningJobPerLanguage(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)
	f.h.store.SetStudyPlanningEnqueuer(study.EnqueueCoalescedPlanningTx)
	f.seedBook(t, "de", planningDigest)

	f.push(t, planningDigest, "p1", 0.1)
	f.push(t, planningDigest, "p2", 0.2)
	require.Equal(t, 1, f.lookUp(t, planningDigest, "haus").Accepted)
	require.Equal(t, 1, f.lookUp(t, planningDigest, "buch").Accepted)
	assert.Equal(t, 1, f.planJobs(t, "de"), "a burst of reports waits on one plan")

	f.seedBook(t, "it", planningOtherDigest)
	f.push(t, planningOtherDigest, "p1", 0.3)
	assert.Equal(t, 1, f.planJobs(t, "de"))
	assert.Equal(t, 1, f.planJobs(t, "it"), "each language gets its own plan")
}
