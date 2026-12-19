//go:build integration

package analysis

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type structureAdoptionHarness struct {
	store   *persistence.PostgresStore
	pool    *pgxpool.Pool
	service *Service
	owner   domain.User
}

func newStructureAdoptionHarness(t *testing.T, ctx context.Context, name string) structureAdoptionHarness {
	t.Helper()
	url, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "structure adoption store", store.Close)
	pool := store.Pool()
	owner, err := store.CreateUser(ctx, name)
	require.NoError(t, err)
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	require.NoError(t, err)
	return structureAdoptionHarness{store: store, pool: pool, service: NewService(pool, client).WithStore(store), owner: owner}
}

func (h structureAdoptionHarness) putV1BookSource(t *testing.T, ctx context.Context, identifier string, data, retained []byte) (domain.SourceMaterial, domain.Book) {
	t.Helper()
	extraction, err := epub.ExtractV1(data)
	require.NoError(t, err)
	book := extraction.Book
	material := domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: identifier, Title: book.Title,
		MediaType: epub.MediaType(), Content: retained, FullText: book.FullText,
	}
	if retained == nil {
		material.ContentHash = "legacy:" + identifier
	}
	source, err := h.store.PutSourceMaterialWithExtractedUnits(ctx, material, book.ExtractedUnits)
	require.NoError(t, err)
	bookID, err := h.store.ResolveOrCreateBookForAcquisition(ctx, h.owner.ID, identifier, "de", book.Title)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner.ID, bookID, source.ID))
	domainBook, err := h.store.GetBook(ctx, h.owner.ID, bookID)
	require.NoError(t, err)
	return source, domainBook
}

func (h structureAdoptionHarness) putV2OldSetBookSource(t *testing.T, ctx context.Context, identifier string, data []byte, conventionSet string) (domain.SourceMaterial, domain.Book) {
	t.Helper()
	extracted, err := epub.ExtractV1(data)
	require.NoError(t, err)
	book := extracted.Book
	units := book.ExtractedUnits
	units.SchemaVersion = domain.ExtractedUnitsSchemaVersionV2
	source, err := h.store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: identifier, Title: book.Title,
		MediaType: epub.MediaType(), Content: data, FullText: book.FullText,
	}, units, domain.SnapshotStructure{Recorded: true, ConventionSet: conventionSet})
	require.NoError(t, err)
	bookID, err := h.store.ResolveOrCreateBookForAcquisition(ctx, h.owner.ID, identifier, "de", book.Title)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner.ID, bookID, source.ID))
	domainBook, err := h.store.GetBook(ctx, h.owner.ID, bookID)
	require.NoError(t, err)
	return source, domainBook
}

// putV2OldReclamSource stores a v2 snapshot under an older convention set with
// an explicit matched convention and units without ConventionAncillary, as an
// extraction before the Reclam convention declared Ancillary text produced.
func (h structureAdoptionHarness) putV2OldReclamSource(t *testing.T, ctx context.Context, identifier string, data []byte, conventionSet string, matched domain.MatchedConvention) (domain.SourceMaterial, domain.Book) {
	t.Helper()
	extracted, err := epub.ExtractV2(data)
	require.NoError(t, err)
	units := extracted.Book.ExtractedUnits
	for index := range units.Units {
		units.Units[index].ConventionAncillary = false
	}
	structure := extracted.Structure
	structure.ConventionSet = conventionSet
	structure.MatchedConvention = matched
	source, err := h.store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: identifier, Title: extracted.Book.Title,
		MediaType: epub.MediaType(), Content: data, FullText: extracted.Book.FullText,
	}, units, structure)
	require.NoError(t, err)
	bookID, err := h.store.ResolveOrCreateBookForAcquisition(ctx, h.owner.ID, identifier, "de", extracted.Book.Title)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner.ID, bookID, source.ID))
	domainBook, err := h.store.GetBook(ctx, h.owner.ID, bookID)
	require.NoError(t, err)
	return source, domainBook
}

// putV2OldReclamMultiLineSource stores a v2 snapshot under an older convention
// set with the pre-v3 Reclam extraction of a Book whose stage direction spans
// paragraphs: all verse lines stay one group and the direction carries no role.
func (h structureAdoptionHarness) putV2OldReclamMultiLineSource(t *testing.T, ctx context.Context, identifier string, data []byte, conventionSet string, matched domain.MatchedConvention) (domain.SourceMaterial, domain.Book) {
	t.Helper()
	extracted, err := epub.ExtractV2(data)
	require.NoError(t, err)
	units := extracted.Book.ExtractedUnits
	var fullText strings.Builder
	offset := 0
	for index := range units.Units {
		unit := &units.Units[index]
		unit.Text = strings.ReplaceAll(unit.Text, "\n\n", "\n")
		unit.ConventionAncillary = false
		if index > 0 {
			fullText.WriteString("\n\n")
			offset += 2
		}
		unit.StartOffset = uint64(offset)
		offset += len([]rune(unit.Text))
		unit.EndOffset = uint64(offset)
		fullText.WriteString(unit.Text)
	}
	structure := extracted.Structure
	structure.ConventionSet = conventionSet
	structure.MatchedConvention = matched
	structure.RoleSpans = nil
	source, err := h.store.PutSourceMaterialWithExtractedSnapshot(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: identifier, Title: extracted.Book.Title,
		MediaType: epub.MediaType(), Content: data, FullText: fullText.String(),
	}, units, structure)
	require.NoError(t, err)
	bookID, err := h.store.ResolveOrCreateBookForAcquisition(ctx, h.owner.ID, identifier, "de", extracted.Book.Title)
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(ctx, h.owner.ID, bookID, source.ID))
	domainBook, err := h.store.GetBook(ctx, h.owner.ID, bookID)
	require.NoError(t, err)
	return source, domainBook
}

// reclamAncillaryStructureEPUB builds a hand-written multi-document
// Reclam-style EPUB whose title, contents and edition-note units declare
// Ancillary text around two play units, with one unit placed mid-spine.
func reclamAncillaryStructureEPUB(t *testing.T) []byte {
	t.Helper()
	const container = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`
	documents := []struct{ id, body string }{
		{"title", `<p class="b2_Autor">Johann Wolfgang von Goethe</p><p class="b2_Titel">Titel</p>`}, //nolint:misspell // Reclam stylesheet class name
		{"play1", `<p class="b1_poemt">Zeile eins der Rede</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Zeile zwei der Rede</p></div>`},
		{"contents", `<p class="b2_toc">Erster Teil</p><p class="b2_toc1">Vorspiel</p>`},
		{"play2", `<p class="b2_poemt">Zweite Szene</p><p class="b2_poem1">Zeile drei der Rede</p>`},
		{"note", `<p class="b1_noindent1">Hinweis zur Ausgabe.</p>`},
	}
	var manifest, spine strings.Builder
	files := []struct{ name, content string }{
		{"mimetype", epub.MediaType()},
		{"META-INF/container.xml", container},
	}
	for _, document := range documents {
		fmt.Fprintf(&manifest, `<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`, document.id, document.id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, document.id)
		files = append(files, struct{ name, content string }{
			"OPS/" + document.id + ".xhtml",
			`<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + document.id + `</title></head><body>` + document.body + `</body></html>`,
		})
	}
	files = append(files, struct{ name, content string }{
		"OPS/content.opf",
		`<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier>reclam-ancillary-fixture</dc:identifier><dc:title>Reclam ancillary fixture</dc:title></metadata><manifest>` + manifest.String() + `</manifest><spine>` + spine.String() + `</spine></package>`,
	})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range files {
		writer, err := zw.Create(file.name)
		require.NoError(t, err)
		_, err = writer.Write([]byte(file.content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func (h structureAdoptionHarness) check(t *testing.T, ctx context.Context, source domain.SourceMaterial) sourcecheck.CheckArgs {
	t.Helper()
	snapshot, err := h.store.GetCurrentExtractedSnapshot(ctx, h.owner.ID, source.ID)
	require.NoError(t, err)
	args := sourcecheck.CheckArgs{
		OwnerID: h.owner.ID, SourceMaterialID: source.ID,
		ContentRevisionID: source.ContentRevisionID, SnapshotID: snapshot.SnapshotID,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
	}
	require.NoError(t, (&sourcecheck.Worker{Store: h.store}).Work(ctx, &river.Job[sourcecheck.CheckArgs]{Args: args}))
	return args
}

func (h structureAdoptionHarness) candidate(t *testing.T, ctx context.Context, source domain.SourceMaterial) domain.SourceStructureUpdateCandidate {
	t.Helper()
	candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.NoError(t, err)
	candidate, ok := candidates[source.ID]
	require.True(t, ok, "the checked source has no structure update offer")
	return candidate
}

func structureSnapshotCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, sourceID string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM source_material_unit_snapshots WHERE owner_id=$1 AND source_material_id=$2`, owner, sourceID).Scan(&count))
	return count
}

func structureRunCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, sourceID string) int {
	t.Helper()
	var count int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM analysis_runs WHERE owner_id=$1 AND source_material_id=$2`, owner, sourceID).Scan(&count))
	return count
}

func currentSnapshot(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, sourceID string) string {
	t.Helper()
	var snapshotID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT COALESCE(current_snapshot_id::text,'') FROM source_materials WHERE owner_id=$1 AND id=$2`, owner, sourceID).Scan(&snapshotID))
	return snapshotID
}

func TestSourceStructureUpdateCandidateFollowsCurrentCheckedEvidence(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-candidate")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, _ := h.putV1BookSource(t, ctx, "candidate-faust", data, data)

	candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, candidates, "a check is required before an offer exists")

	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	assert.Equal(t, source.ContentRevisionID, candidate.ContentRevisionID)
	assert.Equal(t, domain.ExtractedUnitsSchemaVersionV2, candidate.TargetContractVersion)
	assert.Equal(t, domain.StructureConventionSet, candidate.ConventionSet)
	assert.NotEmpty(t, candidate.ResultIdentity)
}

func TestSourceStructureUpdateAdoptionSwitchesSnapshotAndConvergesOnOneRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-adopt")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "adopt-faust", data, data)
	check := h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	assert.Equal(t, 1, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))

	result, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)
	require.NotEmpty(t, result.RunID)

	adopted := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
	require.NotEqual(t, check.SnapshotID, adopted)
	assert.Equal(t, 2, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID), "adoption creates one immutable v2 snapshot")
	snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, adopted)
	require.NoError(t, err)
	assert.Equal(t, domain.ExtractedUnitsSchemaVersionV2, snapshot.Units.SchemaVersion)
	assert.Equal(t, domain.StructureConventionSet, snapshot.Structure.ConventionSet)
	assert.Equal(t, domain.MatchedConvention{}, snapshot.Structure.MatchedConvention, "base extraction adopts an empty matched convention")
	assert.True(t, snapshot.Structure.Recorded)
	assert.Equal(t, source.ContentRevisionID, snapshot.ContentRevisionID, "adoption keeps the same content revision")

	assert.Equal(t, 1, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
	var runSnapshot, state string
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT snapshot_id::text,state FROM analysis_runs WHERE owner_id=$1 AND id=$2`, h.owner.ID, result.RunID).Scan(&runSnapshot, &state))
	assert.Equal(t, adopted, runSnapshot, "the queued run is bound to the adopted snapshot")
	assert.Equal(t, "queued", state)

	candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, candidates, "the old offer no longer names the current snapshot")

	again, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err, "a retry after the first commit converges on the same checked extraction")
	assert.Equal(t, result.RunID, again.RunID)
	assert.Equal(t, 2, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))
	assert.Equal(t, 1, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
}

func TestSourceStructureUpdateAdoptionRecordsReclamConventionAndConverges(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-adopt-reclam")
	data := structureRoleOnlyEPUB(t, `<p class="b1_poemt">Zeile eins der Rede</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Zeile zwei der Rede</p></div>`)
	source, book := h.putV2OldSetBookSource(t, ctx, "adopt-reclam", data, "epub-structure/1")
	check := h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	require.Equal(t, domain.StructureConventionSet, candidate.ConventionSet)
	require.Equal(t, 1, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))

	result, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)
	require.NotEmpty(t, result.RunID)

	adopted := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
	require.NotEqual(t, check.SnapshotID, adopted)
	snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, adopted)
	require.NoError(t, err)
	assert.Equal(t, "epub-structure/4", snapshot.Structure.ConventionSet)
	assert.Equal(t, domain.MatchedConvention{Identity: "reclam", Version: 3}, snapshot.Structure.MatchedConvention)
	assert.Equal(t, "Zeile eins der Rede\nZeile zwei der Rede", snapshot.Units.ReconstructText())
	assert.Equal(t, 2, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))
	assert.Equal(t, 1, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))

	var runSnapshot, state string
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT snapshot_id::text,state FROM analysis_runs WHERE owner_id=$1 AND id=$2`, h.owner.ID, result.RunID).Scan(&runSnapshot, &state))
	assert.Equal(t, adopted, runSnapshot, "the queued run is bound to the adopted snapshot")
	assert.Equal(t, "queued", state)

	candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.NoError(t, err)
	assert.Empty(t, candidates, "the old offer no longer names the current snapshot")

	again, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err, "a retry converges on the same checked extraction")
	assert.Equal(t, result.RunID, again.RunID)
	assert.Equal(t, 2, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))
	assert.Equal(t, 1, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
}

func TestSourceStructureUpdateOffersReclamAncillaryAndKeepsNonReclamUnchanged(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	h := newStructureAdoptionHarness(t, ctx, "structure-reclam-ancillary")
	data := reclamAncillaryStructureEPUB(t)
	wantMarked := map[string]bool{
		"title": true, "play1": false, "contents": true, "play2": false, "note": true,
	}
	assertAdopted := func(t *testing.T, snapshot domain.ExtractedSnapshot) {
		t.Helper()
		assert.Equal(t, "epub-structure/4", snapshot.Structure.ConventionSet)
		assert.Equal(t, domain.MatchedConvention{Identity: "reclam", Version: 3}, snapshot.Structure.MatchedConvention)
		got := make(map[string]bool, len(snapshot.Units.Units))
		for _, unit := range snapshot.Units.Units {
			got[unit.ManifestID] = unit.ConventionAncillary
		}
		assert.Equal(t, wantMarked, got)
	}
	checkOutcome := func(t *testing.T, ctx context.Context, source domain.SourceMaterial) domain.SourceStructureOutcome {
		t.Helper()
		args := h.check(t, ctx, source)
		check, found, err := h.store.GetSourceStructureCheck(ctx, args.Key())
		require.NoError(t, err)
		require.True(t, found)
		return check.Outcome
	}

	t.Run("a base snapshot under the old set is offered and adopts marked ancillary units", func(t *testing.T) {
		source, book := h.putV2OldSetBookSource(t, ctx, "reclam-ancillary-base", data, "epub-structure/2")
		assert.Equal(t, domain.SourceStructureUpdateAvailable, checkOutcome(t, ctx, source))
		candidate := h.candidate(t, ctx, source)
		assert.Equal(t, domain.StructureConventionSet, candidate.ConventionSet)
		result, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.NoError(t, err)
		require.NotEmpty(t, result.RunID)
		adoptedID := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
		snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, adoptedID)
		require.NoError(t, err)
		assertAdopted(t, snapshot)
	})

	t.Run("a reclam/1 snapshot under the old set is offered and adopts marked ancillary units", func(t *testing.T) {
		source, book := h.putV2OldReclamSource(t, ctx, "reclam-ancillary-v1", data, "epub-structure/2", domain.MatchedConvention{Identity: "reclam", Version: 1})
		assert.Equal(t, domain.SourceStructureUpdateAvailable, checkOutcome(t, ctx, source))
		candidate := h.candidate(t, ctx, source)
		result, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.NoError(t, err)
		require.NotEmpty(t, result.RunID)
		adoptedID := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
		snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, adoptedID)
		require.NoError(t, err)
		assertAdopted(t, snapshot)
	})

	t.Run("a non-Reclam v2 snapshot is unchanged and offered nothing", func(t *testing.T) {
		prose := structureRoleOnlyEPUB(t, `<p>Ein ruhiger Prosasatz.</p>`)
		source, _ := h.putV2OldSetBookSource(t, ctx, "reclam-ancillary-prose", prose, "epub-structure/2")
		assert.Equal(t, domain.SourceStructureUnchanged, checkOutcome(t, ctx, source))
		candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
		require.NoError(t, err)
		assert.NotContains(t, candidates, source.ID)
	})
}

func TestSourceStructureUpdateOffersReclamMultiLineDirectionAndKeepsOthersUnchanged(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	h := newStructureAdoptionHarness(t, ctx, "structure-reclam-multiline")
	checkOutcome := func(t *testing.T, ctx context.Context, source domain.SourceMaterial) domain.SourceStructureOutcome {
		t.Helper()
		args := h.check(t, ctx, source)
		check, found, err := h.store.GetSourceStructureCheck(ctx, args.Key())
		require.NoError(t, err)
		require.True(t, found)
		return check.Outcome
	}
	reclamV2 := domain.MatchedConvention{Identity: "reclam", Version: 2}

	t.Run("a Reclam-shaped Book extracted at v2 with a multi-paragraph direction is offered an update", func(t *testing.T) {
		data := structureRoleOnlyEPUB(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1"><em>(Ein Zeichen</em></p>
			<p class="b1_poem1"><em>erscheint.)</em></p>
			<p class="b1_poem1">Zweiter Vers</p>
			<p class="b1_poemrs"><span>35</span></p>`)
		source, _ := h.putV2OldReclamMultiLineSource(t, ctx, "reclam-multiline-v2", data, "epub-structure/3", reclamV2)
		assert.Equal(t, domain.SourceStructureUpdateAvailable, checkOutcome(t, ctx, source))
		candidate := h.candidate(t, ctx, source)
		assert.Equal(t, domain.StructureConventionSet, candidate.ConventionSet)
	})

	t.Run("a base-convention Book extracted at v2 is unchanged", func(t *testing.T) {
		data := structureRoleOnlyEPUB(t, `<p>Ein ruhiger Prosasatz.</p>`)
		source, _ := h.putV2OldSetBookSource(t, ctx, "reclam-multiline-base", data, "epub-structure/3")
		assert.Equal(t, domain.SourceStructureUnchanged, checkOutcome(t, ctx, source))
	})

	t.Run("a Reclam-shaped Book without a multi-paragraph direction is unchanged", func(t *testing.T) {
		data := structureRoleOnlyEPUB(t, `<p class="b1_poemt">Zeile eins der Rede</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Zeile zwei der Rede</p></div>`)
		source, _ := h.putV2OldReclamSource(t, ctx, "reclam-multiline-single", data, "epub-structure/3", reclamV2)
		assert.Equal(t, domain.SourceStructureUnchanged, checkOutcome(t, ctx, source))
	})
}

// TestSourceStructureUpdateAdoptionRecordsMatchedTestConvention proves the
// analysis adoption path writes the re-extraction's matched producer convention
// identity and version on the adopted snapshot. It stays sequential because it
// replaces the package's adoption extractor for its duration.
//
//nolint:paralleltest // replaces the package adoption extractor for the test
func TestSourceStructureUpdateAdoptionRecordsMatchedTestConvention(t *testing.T) {
	previous := extractV2ForStructureAdoption
	extractV2ForStructureAdoption = func(data []byte) (epub.Extraction, error) {
		extraction, err := epub.ExtractV2(data)
		if err != nil {
			return epub.Extraction{}, err
		}
		extraction.Structure.MatchedConvention = domain.MatchedConvention{Identity: "test-convention", Version: 3}
		return extraction, nil
	}
	t.Cleanup(func() { extractV2ForStructureAdoption = previous })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-adopt-matched")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "adopt-faust-matched", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	_, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)

	adopted := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
	snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, adopted)
	require.NoError(t, err)
	assert.Equal(t, domain.MatchedConvention{Identity: "test-convention", Version: 3}, snapshot.Structure.MatchedConvention)

	var storedIdentity string
	var storedVersion int
	require.NoError(t, h.pool.QueryRow(ctx, `
SELECT matched_convention_identity, matched_convention_version
FROM source_material_unit_snapshots
WHERE owner_id=$1 AND source_material_id=$2 AND snapshot_id=$3`,
		h.owner.ID, source.ID, adopted).Scan(&storedIdentity, &storedVersion))
	assert.Equal(t, "test-convention", storedIdentity)
	assert.Equal(t, 3, storedVersion)
}

func TestSourceStructureUpdateAdoptionRejectsConcurrentSourceChange(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-race")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "race-faust", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	replacement := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-reimport"))
	extraction, err := epub.ExtractV1(replacement)
	require.NoError(t, err)
	_, err = h.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: source.SourceIdentifier, Title: extraction.Book.Title,
		MediaType: epub.MediaType(), Content: replacement, FullText: extraction.Book.FullText,
	}, extraction.Book.ExtractedUnits)
	require.NoError(t, err)
	before := currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID)
	snapshots := structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID)

	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.ErrorIs(t, err, domain.ErrSourceStructureUpdateChanged)
	assert.Equal(t, before, currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID), "a changed source is never adopted")
	assert.Equal(t, snapshots, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID))
	assert.Zero(t, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
}

type failingStructureClient struct {
	riverClient
}

func (failingStructureClient) InsertTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	return nil, errors.New("simulated crash before commit")
}

func TestSourceStructureUpdateAdoptionRollsBackBeforeCommit(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-rollback")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "rollback-faust", data, data)
	check := h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	h.service = NewService(h.pool, failingStructureClient{riverClient: h.service.client}).WithStore(h.store)

	_, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.ErrorContains(t, err, "simulated crash")
	assert.Equal(t, check.SnapshotID, currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID), "a failed enqueue leaves the old snapshot current")
	assert.Equal(t, 1, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, source.ID), "a failed enqueue leaves no partial snapshot")
	assert.Zero(t, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
	h.candidate(t, ctx, source)
}

func TestSourceStructureUpdateAdoptionRoleOnlyChangeKeepsRevision(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-role-only")
	data := structureRoleOnlyEPUB(t, `<p><span class="speaker">Sprecher.</span> Es ist ein Text.</p>`)
	v1, err := epub.ExtractV1(data)
	require.NoError(t, err)
	v2, err := epub.ExtractV2(data)
	require.NoError(t, err)
	require.Equal(t, v1.Book.FullText, v2.Book.FullText)
	require.NotEmpty(t, v2.Structure.RoleSpans)
	source, book := h.putV1BookSource(t, ctx, "role-only", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	result, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)
	assert.Equal(t, 1, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
	snapshot, err := h.store.GetExtractedSnapshotByID(ctx, h.owner.ID, source.ID, currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID))
	require.NoError(t, err)
	assert.Equal(t, source.ContentRevisionID, snapshot.ContentRevisionID)
	assert.Equal(t, v2.Structure.RoleSpans, snapshot.Structure.RoleSpans)
	assert.Equal(t, v2.Structure.HeadingResets, snapshot.Structure.HeadingResets)
	assert.Equal(t, v2.Book.FullText, snapshot.Units.ReconstructText())
	_ = result
}

func TestSourceStructureUpdateMissingBytesAndImportedSourcesOfferNothing(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-unavailable")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))

	missing, missingBook := h.putV1BookSource(t, ctx, "missing-bytes", data, nil)
	h.check(t, ctx, missing)
	candidates, err := h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{missing.ID})
	require.NoError(t, err)
	assert.Empty(t, candidates, "missing retained bytes offer no adoption")
	snapshot := currentSnapshot(t, ctx, h.pool, h.owner.ID, missing.ID)
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, missingBook.ID, missing.ID, domain.SourceStructureUpdateExpectation{
		ContentRevisionID: missing.ContentRevisionID, SnapshotID: snapshot,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
		ResultIdentity: sourcecheck.UnavailableIdentity(domain.SourceStructureCheckKey{
			OwnerID: h.owner.ID, SourceMaterialID: missing.ID, ContentRevisionID: missing.ContentRevisionID,
			SnapshotID: snapshot, TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2,
			ConventionSet: domain.StructureConventionSet,
		}, missing.ContentDigest),
	})
	require.ErrorIs(t, err, domain.ErrSourceStructureUpdateChanged)
	assert.Equal(t, 1, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, missing.ID))
	assert.Zero(t, structureRunCount(t, ctx, h.pool, h.owner.ID, missing.ID))

	imported, err := h.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: "imported-structure", Title: "Imported",
		MediaType: domain.ImportedSourceMediaType, Content: data, FullText: "text",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.ClassicalUnitID("imported-unit"), ManifestID: "imported-unit", Text: "text", EndOffset: 4,
	}}})
	require.NoError(t, err)
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, "", imported.ID, domain.SourceStructureUpdateExpectation{
		ContentRevisionID: imported.ContentRevisionID, SnapshotID: "00000000-0000-0000-0000-000000000000",
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
	})
	require.ErrorIs(t, err, domain.ErrEPUBRequired)
}

func TestSourceStructureUpdateAdoptionPreservesPublishedAnalysisAndDecisions(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-frozen-reading")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "frozen-faust", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	var runID, corpusID string
	artifact := "artifact-frozen-" + source.ID
	_, err := h.pool.Exec(ctx, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version)
VALUES($1,'de','1','identity','1','fixture','1')`, artifact)
	require.NoError(t, err)
	require.NoError(t, h.pool.QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
VALUES($1,$2,$3,$4,'fixture','1','selection-default-v1','completed',now()) RETURNING id::text`, h.owner.ID, source.ID, source.ContentRevisionID, candidate.SnapshotID).Scan(&runID))
	require.NoError(t, h.pool.QueryRow(ctx, `INSERT INTO corpora(owner_id,source_material_id,artifact_hash,status,analysis_run_id)
VALUES($1,$2,$3,'complete',$4) RETURNING id::text`, h.owner.ID, source.ID, artifact, runID).Scan(&corpusID))
	_, err = h.pool.Exec(ctx, `UPDATE analysis_runs SET corpus_id=$3 WHERE owner_id=$1 AND id=$2`, h.owner.ID, runID, corpusID)
	require.NoError(t, err)
	_, err = h.pool.Exec(ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, h.owner.ID, book.ID, source.ID, runID)
	require.NoError(t, err)
	_, err = h.pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
VALUES($1,$2,$3,$4,'unit',0,4,'wort','identity','1')`, h.owner.ID, book.ID, corpusID, runID)
	require.NoError(t, err)

	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)

	var currentAnalysis string
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, h.owner.ID, book.ID).Scan(&currentAnalysis))
	assert.Equal(t, runID, currentAnalysis, "adoption does not rewrite the published analysis before reanalysis")
	var correction string
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT canonical_lemma FROM occurrence_lemma_corrections WHERE owner_id=$1 AND book_id=$2 AND analysis_run_id=$3`, h.owner.ID, book.ID, runID).Scan(&correction))
	assert.Equal(t, "wort", correction, "confirmed corrections stay with the frozen analysis")
	assert.Equal(t, 2, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID), "adoption queues a new snapshot-bound run")
	assert.NotEqual(t, candidate.SnapshotID, currentSnapshot(t, ctx, h.pool, h.owner.ID, source.ID))
}

func TestSourceStructureUpdateCarriesNoDecisionsOntoThePublishedRun(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	update := newAnalysisUpdateHarness(t, ctx, "structure-no-carry")
	h := structureAdoptionHarness{store: update.store, pool: update.store.Pool(), service: update.service, owner: domain.User{ID: update.owner}}
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "no-carry-faust", data, data)
	first, err := h.service.SubmitReadingBookAnalysis(ctx, h.owner.ID, book.ID, source.ID)
	require.NoError(t, err)
	status, err := h.service.Wait(ctx, h.owner.ID, first.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State)
	require.Equal(t, first.RunID, update.publishedRun(t, ctx, book.ID))

	// The decision sits on a token the next run will hold again, identical in
	// span, surface and source lemma. Only the structure update stops it.
	var corpusID, documentID string
	var start, end int
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT r.corpus_id::text, s.unit_id, t.start_offset, t.end_offset FROM analysis_runs r
		JOIN corpus_sentences s ON s.owner_id=r.owner_id AND s.analysis_run_id=r.id
		JOIN corpus_tokens t ON t.owner_id=s.owner_id AND t.analysis_run_id=s.analysis_run_id AND t.sentence_ordinal=s.sentence_ordinal
		WHERE r.owner_id=$1 AND r.id=$2 ORDER BY s.sentence_ordinal, t.token_ordinal LIMIT 1`, h.owner.ID, first.RunID).Scan(&corpusID, &documentID, &start, &end))
	_, err = h.pool.Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version)
		VALUES($1,$2,$3,$4,$5,$6,$7,'andere','casefold','1')`, h.owner.ID, book.ID, corpusID, first.RunID, documentID, start, end)
	require.NoError(t, err)

	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)
	adopted, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.NoError(t, err)
	require.NotEqual(t, first.RunID, adopted.RunID)
	status, err = h.service.Wait(ctx, h.owner.ID, adopted.ID)
	require.NoError(t, err)
	require.Equal(t, domain.AnalysisJobStateCompleted, status.State)
	require.Eventually(t, func() bool { return update.publishedRun(t, ctx, book.ID) == adopted.RunID }, 10*time.Second, 25*time.Millisecond)

	var onNewRun, carryOvers int
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT count(*) FROM occurrence_lemma_corrections WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner.ID, adopted.RunID).Scan(&onNewRun))
	require.NoError(t, h.pool.QueryRow(ctx, `SELECT count(*) FROM analysis_decision_carry_overs WHERE owner_id=$1`, h.owner.ID).Scan(&carryOvers))
	assert.Zero(t, onNewRun, "a Source structure update copies no decision")
	assert.Zero(t, carryOvers, "and records no carry-over")
}

func TestSourceStructureUpdateRejectsUncheckedOrMismatchedOffers(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-guards")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "guard-faust", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	_, err := (*Service)(nil).SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.ErrorContains(t, err, "owner and source are required")
	_, err = h.service.SubmitSourceStructureUpdate(ctx, "", book.ID, source.ID, candidate.Expectation())
	require.ErrorContains(t, err, "owner and source are required")

	staleTarget := candidate.Expectation()
	staleTarget.TargetContractVersion = domain.ExtractedUnitsSchemaVersionV1
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, staleTarget)
	require.ErrorIs(t, err, domain.ErrSourceStructureUpdateChanged)

	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, "00000000-0000-0000-0000-000000000000", candidate.Expectation())
	require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)

	otherBook := candidate.Expectation()
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, "00000000-0000-0000-0000-000000000000", source.ID, otherBook)
	require.ErrorIs(t, err, domain.ErrAnalysisJobNotFound)

	staleSnapshot := candidate.Expectation()
	staleSnapshot.SnapshotID = "00000000-0000-0000-0000-000000000000"
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, staleSnapshot)
	require.ErrorIs(t, err, domain.ErrSourceStructureUpdateChanged)

	wrongIdentity := candidate.Expectation()
	wrongIdentity.ResultIdentity = "sha256:unchecked"
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, wrongIdentity)
	require.ErrorIs(t, err, domain.ErrSourceStructureUpdateChanged)
	assert.Zero(t, structureRunCount(t, ctx, h.pool, h.owner.ID, source.ID))
}

func TestSourceStructureUpdateCandidatesGuardsAndFailures(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-candidate-guards")

	candidates, err := (*Service)(nil).SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{"00000000-0000-0000-0000-000000000000"})
	require.NoError(t, err)
	assert.Empty(t, candidates)
	candidates, err = h.service.SourceStructureUpdateCandidates(ctx, "", []string{"00000000-0000-0000-0000-000000000000"})
	require.NoError(t, err)
	assert.Empty(t, candidates)
	candidates, err = h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{"not-a-uuid", "00000000-0000-0000-0000-000000000000", "00000000-0000-0000-0000-000000000000"})
	require.NoError(t, err)
	assert.Empty(t, candidates)

	ids := validSourceIDs([]string{" not-a-uuid ", "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000001"})
	assert.Equal(t, []string{"00000000-0000-0000-0000-000000000001"}, ids)

	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, _ := h.putV1BookSource(t, ctx, "candidate-failure", data, data)
	h.check(t, ctx, source)
	h.pool.Close()
	_, err = h.service.SourceStructureUpdateCandidates(ctx, h.owner.ID, []string{source.ID})
	require.ErrorContains(t, err, "load source structure update offers")
}

func TestSourceStructureUpdateCheckLookupAndExtractionFailures(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h := newStructureAdoptionHarness(t, ctx, "structure-check-failures")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "check-failure-faust", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	// A source whose retained bytes are not an EPUB still fails extraction
	// before any snapshot or analysis write.
	broken, err := h.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{
		OwnerID: h.owner.ID, Language: "de", SourceIdentifier: "broken-epub", Title: "Broken",
		MediaType: epub.MediaType(), Content: []byte("not an epub"), FullText: "text",
	}, domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: []domain.ExtractedUnit{{
		ID: domain.EPUBUnitID(0, "broken"), ManifestID: "broken", Text: "text", EndOffset: 4,
	}}})
	require.NoError(t, err)
	snapshotID := currentSnapshot(t, ctx, h.pool, h.owner.ID, broken.ID)
	_, err = h.pool.Exec(ctx, `INSERT INTO source_structure_checks(owner_id,source_material_id,content_revision_id,snapshot_id,target_contract_version,structure_convention_set,outcome,result_identity)
VALUES($1,$2,$3,$4,$5,$6,'update_available','sha256:unchecked')`, h.owner.ID, broken.ID, broken.ContentRevisionID, snapshotID, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet)
	require.NoError(t, err)
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, "", broken.ID, domain.SourceStructureUpdateExpectation{
		ContentRevisionID: broken.ContentRevisionID, SnapshotID: snapshotID,
		TargetContractVersion: domain.ExtractedUnitsSchemaVersionV2, ConventionSet: domain.StructureConventionSet,
		ResultIdentity: "sha256:unchecked",
	})
	require.ErrorContains(t, err, "re-extract retained source")
	assert.Equal(t, 1, structureSnapshotCount(t, ctx, h.pool, h.owner.ID, broken.ID))
	assert.Zero(t, structureRunCount(t, ctx, h.pool, h.owner.ID, broken.ID))

	_, err = h.pool.Exec(ctx, `DROP TABLE source_structure_checks CASCADE`)
	require.NoError(t, err)
	_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
	require.ErrorContains(t, err, "load source structure check")
}

func structureRoleOnlyEPUB(t *testing.T, body string) []byte {
	t.Helper()
	const container = `<?xml version="1.0"?><container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`
	const opf = `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier>fixture</dc:identifier><dc:title>Fixture</dc:title></metadata><manifest><item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="chapter"/></spine></package>`
	files := []struct{ name, content string }{
		{"mimetype", epub.MediaType()},
		{"META-INF/container.xml", container},
		{"OPS/content.opf", opf},
		{"OPS/chapter.xhtml", `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter</title></head><body>` + body + `</body></html>`},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range files {
		writer, err := zw.Create(file.name)
		require.NoError(t, err)
		_, err = writer.Write([]byte(file.content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// TestSourceStructureUpdateSurfacesOperationalFailures pins the adoption
// transaction's failure branches through the public seam: the advisory lock,
// the snapshot adoption itself, and the commit.
func TestSourceStructureUpdateSurfacesOperationalFailures(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	h := newStructureAdoptionHarness(t, ctx, "structure-adoption-failures")
	data := testutil.ZipDirectory(t, filepath.Join("..", "epub", "testfixtures", "faust-excerpt"))
	source, book := h.putV1BookSource(t, ctx, "adoption-failures", data, data)
	h.check(t, ctx, source)
	candidate := h.candidate(t, ctx, source)

	t.Run("advisory lock failure", func(t *testing.T) {
		holdAdvisoryLock(t, ctx, h.pool, h.owner.ID)
		callCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		_, err := h.service.SubmitSourceStructureUpdate(callCtx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.ErrorContains(t, err, "lock source structure adoption")
	})

	t.Run("adoption failure", func(t *testing.T) {
		renameTable(t, ctx, h.pool, "source_material_unit_snapshots")
		_, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.ErrorContains(t, err, "source_material_unit_snapshots")
	})

	t.Run("commit failure", func(t *testing.T) {
		rejectAtCommit(t, ctx, h.pool, "reject_structure_commit", "INSERT", "analysis_runs", "simulated structure commit failure")
		_, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.ErrorContains(t, err, "simulated structure commit failure")
	})

	t.Run("existing handle failure", func(t *testing.T) {
		first, err := h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.NoError(t, err)
		_, err = h.pool.Exec(ctx, `DELETE FROM analysis_jobs WHERE owner_id=$1 AND analysis_run_id=$2`, h.owner.ID, first.RunID)
		require.NoError(t, err)
		_, err = h.service.SubmitSourceStructureUpdate(ctx, h.owner.ID, book.ID, source.ID, candidate.Expectation())
		require.ErrorContains(t, err, "load existing analysis handle")
	})
}
