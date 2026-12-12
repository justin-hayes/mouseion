//go:build integration

package analysis

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// acceptedAnchorDigest is the digest the revision's set accepts. The column
// holds another, so only the set lets a report for it anchor (ADR 0149).
const (
	acceptedAnchorDigest   = "abc123abc123abc123abc123abc123ab"
	columnAnchorDigest     = "dddddddddddddddddddddddddddddddd"
	unacceptedAnchorDigest = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
)

// newPositionAnchorFixture is an analysed Book with one Device Position report
// for a digest in its content revision's set, and no anchor.
func newPositionAnchorFixture(t *testing.T) *idiomCountFixture {
	t.Helper()
	return newPositionAnchorFixtureFor(t, acceptedAnchorDigest)
}

// newPositionAnchorFixtureFor is the same with the report naming reportDigest.
func newPositionAnchorFixtureFor(t *testing.T, reportDigest string) *idiomCountFixture {
	t.Helper()
	f := newIdiomCountFixture(t)
	device, err := f.store.CreateDevice(f.ctx, f.owner, "Palma", "palma-anchors", "hash")
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `UPDATE source_content_revisions SET document_digest=$2 WHERE owner_id=$1`, f.owner, columnAnchorDigest)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO source_content_revision_document_digests(owner_id,revision_id,document_digest,origin)
		SELECT owner_id,revision_id,$2,'library_file' FROM source_content_revisions WHERE owner_id=$1`, f.owner, acceptedAnchorDigest)
	require.NoError(t, err)
	_, err = f.pool.Exec(f.ctx, `INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
		VALUES($1,$2,'progress_sync',0.2,now(),$3,$4,'/body/DocFragment[1]/body/p[1]/text().0')`, f.owner, f.book, device.ID, reportDigest)
	require.NoError(t, err)
	return f
}

func (f *idiomCountFixture) anchorJobs(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT count(*) FROM river_job WHERE kind=$1 AND state IN ('available','pending','scheduled','retryable') AND args->>'book_id'=$2`, (PositionAnchorArgs{}).Kind(), f.book).Scan(&n))
	return n
}

func (f *idiomCountFixture) anchorReport(t *testing.T, run string) {
	t.Helper()
	_, err := f.pool.Exec(f.ctx, `INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,precision,resolved_at)
		SELECT id,owner_id,$3,$4,$5,'unit',now() FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book, run, f.corpus, f.unit)
	require.NoError(t, err)
}

func TestTheFirstAnalysisOfABookQueuesTheAnchoringOfReportsThatArrivedBeforeIt(t *testing.T) {
	t.Parallel()
	f := newPositionAnchorFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)
	require.Zero(t, f.anchorJobs(t))

	f.publish(t)

	require.Equal(t, 1, f.anchorJobs(t))
	var queue string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT queue FROM river_job WHERE kind=$1`, (PositionAnchorArgs{}).Kind()).Scan(&queue))
	require.Equal(t, PositionAnchorQueue, queue)
}

func TestPublishingAReanalysisQueuesTheAnchoringOfStaleAnchors(t *testing.T) {
	t.Parallel()
	f := newPositionAnchorFixture(t)
	f.anchorReport(t, f.run)
	f.publish(t)
	require.Zero(t, f.anchorJobs(t), "an anchor of the current analysis needs nothing")

	var newRun string
	require.NoError(t, f.pool.QueryRow(f.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
		SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,'2','second','completed',now() FROM analysis_runs WHERE owner_id=$1 AND id=$2 RETURNING id::text`, f.owner, f.run).Scan(&newRun))
	_, err := f.pool.Exec(f.ctx, `WITH c AS (INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
		SELECT owner_id,source_material_id,artifact_hash,'complete',$2::uuid FROM corpora WHERE owner_id=$1 AND id=$3 RETURNING id)
		UPDATE analysis_runs SET corpus_id=(SELECT id FROM c) WHERE owner_id=$1 AND id=$2`, f.owner, newRun, f.corpus)
	require.NoError(t, err)
	var source string
	require.NoError(t, f.pool.QueryRow(f.ctx, `SELECT source_material_id::text FROM analysis_runs WHERE id=$1`, newRun).Scan(&source))

	require.NoError(t, (&Worker{Clock: fixedTriggerClock, store: f.store}).publishCompletedRun(f.ctx, JobArgs{OwnerID: f.owner, SourceMaterialID: source, RunID: newRun, Language: "de"}, 0))

	require.Equal(t, 1, f.anchorJobs(t), "the anchor of the earlier analysis is queued to be resolved again")
}

func TestPublishingAnAnalysisQueuesNoAnchoringForABookWithoutReports(t *testing.T) {
	t.Parallel()
	f := newIdiomCountFixture(t)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	f.publish(t)

	require.Zero(t, f.anchorJobs(t))
}

func TestPublishingAnAnalysisQueuesNoAnchoringForAReportOfAnUnacceptedDigest(t *testing.T) {
	t.Parallel()
	f := newPositionAnchorFixtureFor(t, unacceptedAnchorDigest)
	_, err := f.pool.Exec(f.ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, f.owner, f.book)
	require.NoError(t, err)

	f.publish(t)

	require.Zero(t, f.anchorJobs(t), "no digest of the revision's set names that file")
}
