//go:build integration

package persistence_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Document digests the Study planning scenarios push and look up.
const (
	planningDigest   = "11112222333344445555666677778888"
	planningUnlinked = "99990000999900009999000099990000"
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
	h.store.SetPositionAnchorEnqueuer(analysis.EnqueuePositionAnchorsTx)
	return &studyPlanningFixture{
		h: h, owner: h.owner, at: time.Now().UTC().Add(-time.Hour),
		device: h.SeedDevice(t, h.owner, "Palma"),
	}
}

// enqueue records each language planning is queued for, and lets a test check
// what its transaction can see.
func (f *studyPlanningFixture) enqueue(check func(ctx context.Context, tx pgx.Tx) error) persistence.StudyPlanningEnqueuer {
	return func(ctx context.Context, tx pgx.Tx, _, language string) error {
		if check != nil {
			if err := check(ctx, tx); err != nil {
				return err
			}
		}
		f.calls = append(f.calls, language)
		return nil
	}
}

// linkBook gives the learner an analyzed Book in language linked to digest, and
// returns its ID.
func (f *studyPlanningFixture) linkBook(t *testing.T, language, digest string) string {
	t.Helper()
	book := f.h.Seeds().SeedBook(t, f.owner, storecontract.BookSeed{Language: language})
	f.h.exec(t, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, f.owner, digest, book)
	return book
}

// seedBook is linkBook with the Book made Started, and returns its ID.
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

func (f *studyPlanningFixture) push(t *testing.T, progress string) {
	t.Helper()
	require.NoError(t, f.h.store.RecordKosyncPush(f.h.ctx, f.owner, f.device, domain.KosyncPush{
		Document: planningDigest, Progress: progress, Percentage: 0.1, Device: "Palma", DeviceID: "palma-1",
	}, f.at))
}

// lookUp records one Lookup in digest and returns its receipt.
func (f *studyPlanningFixture) lookUp(t *testing.T, digest string) domain.LookupReceipt {
	t.Helper()
	receipt, err := f.h.store.RecordLookups(f.h.ctx, f.owner, f.device, domain.LookupBatch{
		Documents: []domain.PluginDocument{{Digest: digest, Title: "Fixture", Authors: "Fixture"}},
		Lookups:   []domain.Lookup{{Digest: digest, Word: "haus", Selection: "haus", LookedUpAt: f.at}},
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

// enqueuePlanning queues one coalesced plan for the language in its own
// transaction, as the analysis workers do.
func (f *studyPlanningFixture) enqueuePlanning(t *testing.T, language string) {
	t.Helper()
	tx, err := f.h.store.Pool().Begin(f.h.ctx)
	require.NoError(t, err)
	require.NoError(t, study.EnqueueCoalescedPlanningTx(f.h.ctx, f.h.store, tx, f.owner, language, time.Now))
	require.NoError(t, tx.Commit(f.h.ctx))
}

// TestADeviceReportQueuesNoPlanBeforeItsAnchorOrResolution checks the ordering
// rule: the push and the Lookup request queue their durable work and no plan,
// so no plan can run before the position or the resolution the plan must read.
func TestADeviceReportQueuesNoPlanBeforeItsAnchorOrResolution(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)
	f.seedBook(t, "de", planningDigest)
	require.Equal(t, 1, f.lookUp(t, planningDigest).Accepted)
	f.push(t, "p1")
	f.push(t, "p2")

	assert.Zero(t, f.planJobs(t, "de"), "neither the push nor the Lookup batch queues the plan itself")
}

// TestAPushThatMovesAStartedBooksPositionAsksTheAnchorToPlan checks that a moved
// position marks its anchoring job to queue planning once it has placed the
// anchor.
func TestAPushThatMovesAStartedBooksPositionAsksTheAnchorToPlan(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)
	f.seedBook(t, "de", planningDigest)
	var planStudy []bool
	f.h.store.SetPositionAnchorEnqueuer(func(_ context.Context, _ pgx.Tx, owner, _ string, plan bool) error {
		require.Equal(t, f.owner, owner)
		planStudy = append(planStudy, plan)
		return nil
	})

	f.push(t, "p1")

	require.Len(t, planStudy, 1)
	assert.True(t, planStudy[0], "a moved position plans Study after the anchor is placed")
}

// TestAPushAtTheStoredPositionAsksForNoPlan checks that a push that changes no
// position does not plan Study, as #3267 accepts.
func TestAPushAtTheStoredPositionAsksForNoPlan(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)
	f.seedBook(t, "de", planningDigest)
	f.push(t, "p1")
	var planStudy []bool
	f.h.store.SetPositionAnchorEnqueuer(func(_ context.Context, _ pgx.Tx, _, _ string, plan bool) error {
		planStudy = append(planStudy, plan)
		return nil
	})

	f.push(t, "p1")

	require.Len(t, planStudy, 1)
	assert.False(t, planStudy[0], "a push at the stored position plans nothing")
}

// TestLookupsForALinkedBookPlanAfterTheirResolution checks that the resolution
// sees the stored Lookups when it queues the plan, and that an unlinked digest
// plans nothing.
func TestLookupsForALinkedBookPlanAfterTheirResolution(t *testing.T) {
	t.Parallel()
	t.Run("a linked Book plans its language after the resolutions", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		book := f.linkBook(t, "de", planningDigest)
		require.Equal(t, 1, f.lookUp(t, planningDigest).Accepted)

		capture := f.enqueue(func(ctx context.Context, tx pgx.Tx) error {
			var resolved int
			require.NoError(t, tx.QueryRow(ctx, `SELECT count(*) FROM lookup_resolutions`).Scan(&resolved))
			require.Equal(t, 1, resolved, "the plan is queued after the resolutions are stored")
			return nil
		})
		require.NoError(t, persistence.ResolveBookLookupsWithPlanning(f.h.ctx, f.h.store.Pool(), f.owner, book, capture))
		assert.Equal(t, []string{"de"}, f.calls)
	})
	t.Run("an unlinked digest plans nothing", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		require.Equal(t, 1, f.lookUp(t, planningUnlinked).Accepted)

		assert.Empty(t, f.calls)
	})
	t.Run("a Book that is not Started still plans its language", func(t *testing.T) {
		t.Parallel()
		f := newStudyPlanningFixture(t)
		book := f.linkBook(t, "", planningDigest)
		f.setStatus(t, planningDigest, domain.BookStatusAbandoned)
		require.Equal(t, 1, f.lookUp(t, planningDigest).Accepted)

		capture := f.enqueue(nil)
		require.NoError(t, persistence.ResolveBookLookupsWithPlanning(f.h.ctx, f.h.store.Pool(), f.owner, book, capture))
		assert.Equal(t, []string{"de"}, f.calls, "Lookups need only a Book in a study language")
	})
}

// TestABurstOfCoalescedTriggersWaitsOnOnePlanThatHasNotStarted checks that a
// coalesced trigger merges only into a plan that has not started: a running plan
// may already have read the signals.
func TestABurstOfCoalescedTriggersWaitsOnOnePlanThatHasNotStarted(t *testing.T) {
	t.Parallel()
	f := newStudyPlanningFixture(t)

	f.enqueuePlanning(t, "de")
	f.enqueuePlanning(t, "de")
	require.Equal(t, 1, f.planJobs(t, "de"), "a burst waits on one plan")

	var id int64
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `UPDATE river_job SET state='running'
		WHERE kind=$1 AND args->>'language'='de' RETURNING id`, (study.PlanPreparationArgs{}).Kind()).Scan(&id))
	f.enqueuePlanning(t, "de")
	assert.Equal(t, 2, f.planJobs(t, "de"), "a running plan never absorbs a later trigger")
}

// TestAnAnchorJobPlansStudyOnlyWhenItMoved checks that the anchor job queues the
// plan after it places the anchor, and only for a position that moved.
func TestAnAnchorJobPlansStudyOnlyWhenItMoved(t *testing.T) {
	t.Parallel()
	f := newAnchorFixture(t)
	// The anchor fixture's Book is in Reading; mark it Started so its unread
	// part concerns Study.
	receipt, err := f.h.store.RecordBookStatuses(f.h.ctx, f.owner, f.device, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: anchorDigest, Title: "Fixture", Authors: "Fixture"}},
		Statuses: []domain.BookStatusReport{{
			Digest: anchorDigest, Status: domain.BookStatusReading,
			StatusDate: f.at.Format(time.DateOnly), ObservedAt: f.at,
		}},
	}, f.at)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)

	f.push(t, anchorStop, f.at)
	require.NoError(t, analysis.NewPositionAnchorWorker(f.h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), f.clock.Func()).Work(f.h.ctx, &river.Job[analysis.PositionAnchorArgs]{
		Args: analysis.PositionAnchorArgs{OwnerID: f.owner, BookID: f.book, PlanStudy: true},
	}))
	assert.Equal(t, 1, f.anchors(t, f.owner, f.book))
	assert.Equal(t, 1, planJobsFor(t, f.h, "de"), "the plan follows the anchor it must read")
	var resolvedAt time.Time
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT resolved_at FROM reading_position_anchors`).Scan(&resolvedAt))
	assert.Equal(t, anchorNow, resolvedAt.UTC(), "the planning job runs at the worker's fixed clock")

	var trigger string
	require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `SELECT args->>'trigger' FROM river_job
		WHERE kind=$1 AND args->>'language'='de' AND args->>'owner_id'=$2`,
		(study.PlanPreparationArgs{}).Kind(), f.owner).Scan(&trigger))
	stamp := strconv.FormatInt(anchorNow.UnixNano(), 10) + "-"
	assert.True(t, strings.HasPrefix(trigger, stamp), "the queued plan's trigger is stamped with the worker's fixed clock")

	// A push at the stored position asks the anchoring for no plan, and its job
	// leaves the plan count alone.
	f.push(t, anchorStop, f.at.Add(time.Minute))
	require.NoError(t, analysis.NewPositionAnchorWorker(f.h.store, libraryfile.NewStore(objectstoretest.NewFake(time.Now)), f.clock.Func()).Work(f.h.ctx, &river.Job[analysis.PositionAnchorArgs]{
		Args: analysis.PositionAnchorArgs{OwnerID: f.owner, BookID: f.book},
	}))
	assert.Equal(t, 1, planJobsFor(t, f.h, "de"), "an unmoved position plans nothing more")
}

// planJobsFor counts the live planning jobs of the harness's owner for a
// language.
func planJobsFor(t *testing.T, h *postgresHarness, language string) int {
	t.Helper()
	var n int
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM river_job
		WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable','running')
		  AND args->>'language'=$2 AND args->>'owner_id'=$3`,
		(study.PlanPreparationArgs{}).Kind(), language, h.owner).Scan(&n))
	return n
}
