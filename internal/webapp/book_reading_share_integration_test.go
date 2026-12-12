//go:build integration

package webapp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// addReadingShareUnit adds a unit whose title came from a heading to the
// Book's current snapshot. The Book's existing unit stays; a test that wants
// only its own units deselects it.
func addReadingShareUnit(t *testing.T, s *readSpansSetup, unitID, title, text string, selected bool) {
	t.Helper()
	addReadingShareUnitWithSource(t, s, unitID, title, domain.UnitTitleHeading, unitID, text, selected)
}

// addReadingShareUnitWithSource adds a unit with the given title source and
// manifest id to the Book's current snapshot.
func addReadingShareUnitWithSource(t *testing.T, s *readSpansSetup, unitID, title, titleSource, manifestID, text string, selected bool) {
	t.Helper()
	pool := s.store.Pool()
	var snapshotID string
	require.NoError(t, pool.QueryRow(t.Context(), `
SELECT snapshot_id::text FROM analysis_runs WHERE owner_id = $1 AND id = $2`, s.alice.ID, s.runID).Scan(&snapshotID))
	var order int64
	require.NoError(t, pool.QueryRow(t.Context(), `
SELECT COALESCE(max(unit_order), -1) + 1 FROM source_material_units
 WHERE owner_id = $1 AND source_material_id = $2 AND snapshot_id = $3`, s.alice.ID, s.source.ID, snapshotID).Scan(&order))
	_, err := pool.Exec(t.Context(), `
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index, title, title_source, text,
                                  start_offset, end_offset, package_path, manifest_id, source_href, resolved_href, media_type,
                                  properties, linear, navigation_labels, landmark_types)
VALUES($1,$2,$3,$4,$5,$5,$6,$9,$7,0,$8,'',$10,'','','application/xhtml+xml','[]'::jsonb,true,'[]'::jsonb,'[]'::jsonb)`,
		s.alice.ID, s.source.ID, snapshotID, unitID, order, title, text, int64(len([]rune(text))), titleSource, manifestID)
	require.NoError(t, err)
	if !selected {
		tx, err := pool.Begin(t.Context())
		require.NoError(t, err)
		_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
		require.NoError(t, err)
		_, err = tx.Exec(t.Context(), `UPDATE source_material_units SET selected = false WHERE owner_id = $1 AND source_material_id = $2 AND unit_id = $3`, s.alice.ID, s.source.ID, unitID)
		require.NoError(t, err)
		_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
		require.NoError(t, err)
		require.NoError(t, tx.Commit(t.Context()))
	}
}

// deselectReadingShareUnit leaves the Book's existing unit out of its text, so a
// test measures only the units it seeded itself.
func deselectReadingShareUnit(t *testing.T, s *readSpansSetup) {
	t.Helper()
	pool := s.store.Pool()
	tx, err := pool.Begin(t.Context())
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `UPDATE source_material_units SET selected = false WHERE owner_id = $1 AND source_material_id = $2`, s.alice.ID, s.source.ID)
	require.NoError(t, err)
	_, err = tx.Exec(t.Context(), `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(t.Context()))
}

// readingShareSpan stores one Read span of the Book's linked digest with the
// given start and duration and returns its ID.
func readingShareSpan(t *testing.T, s *readSpansSetup, start time.Time, duration int) string {
	t.Helper()
	var id string
	xpointer := fmt.Sprintf("/body/DocFragment[2]/body/p[%d]/text().0", start.UnixNano())
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, $6)
RETURNING id::text`, s.alice.ID, lookupsDigest, s.aliceDevice, xpointer, start, duration).Scan(&id))
	return id
}

// placeReadingSharePiece places one piece of a span in the Book's current run.
func placeReadingSharePiece(t *testing.T, s *readSpansSetup, spanID, unitID string, start, end int64) {
	t.Helper()
	_, err := s.store.Pool().Exec(t.Context(), `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, $5, $6, 'exact', 'exact')`, spanID, s.runID, s.corpusID, unitID, start, end)
	require.NoError(t, err)
}

// readingShareSection is the "What you've read" section of the Book page, or ""
// when it is absent.
func readingShareSection(t *testing.T, detail string) string {
	t.Helper()
	_, after, ok := strings.Cut(detail, `id="book-detail-reading-share"`)
	if !ok {
		return ""
	}
	section, _, ok := strings.Cut(after, "</section>")
	require.True(t, ok)
	return section
}

func TestBookReadingShareShowsPerUnitSharesAndTheBookTotal(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	deselectReadingShareUnit(t, s)
	addReadingShareUnit(t, s, "share-one", "Kapitel Eins", strings.Repeat("a", 40), true)
	addReadingShareUnit(t, s, "share-two", "Kapitel Zwei", strings.Repeat("b", 20), true)
	addReadingShareUnit(t, s, "share-three", "Kapitel Drei", strings.Repeat("c", 20), true)

	first := readingShareSpan(t, s, time.Now().Add(-2*time.Hour), 30)
	placeReadingSharePiece(t, s, first, "share-one", 0, 20)
	placeReadingSharePiece(t, s, first, "share-two", 0, 10)
	second := readingShareSpan(t, s, time.Now().Add(-time.Hour), 30)
	placeReadingSharePiece(t, s, second, "share-one", 10, 30)

	section := readingShareSection(t, s.detail(t))
	require.NotEmpty(t, section)
	require.Contains(t, section, "data-reading-share-total>50%</strong>")
	require.Contains(t, section, "data-reading-share-unit-title>Kapitel Eins</span>")
	require.Contains(t, section, "data-reading-share-unit-share>75%</span>")
	require.Contains(t, section, "data-reading-share-unit-title>Kapitel Zwei</span>")
	require.Contains(t, section, "data-reading-share-unit-share>50%</span>")
	require.Contains(t, section, "1 hour ago", "the latest span read Kapitel Eins")
	require.Contains(t, section, "2 hours ago", "the earlier span read Kapitel Zwei")

	t.Run("a skipped unit shows 0% and no last read", func(t *testing.T) {
		require.Contains(t, section, "data-reading-share-unit-title>Kapitel Drei</span>")
		require.Contains(t, section, "data-reading-share-unit-share>0%</span>")
		require.Contains(t, section, "· not read")
	})
}

func TestBookReadingShareNamesAUnitWithNoHeadingByItsPlace(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	deselectReadingShareUnit(t, s)
	addReadingShareUnit(t, s, "share-one", "Kapitel Eins", strings.Repeat("a", 20), true)
	// The fallback title is the manifest id itself, as an EPUB with no heading stores it.
	addReadingShareUnitWithSource(t, s, "share-two", "id17", domain.UnitTitleManifestID, "id17", strings.Repeat("b", 20), true)
	addReadingShareUnit(t, s, "share-three", "Kapitel Drei", strings.Repeat("c", 20), true)

	span := readingShareSpan(t, s, time.Now(), 30)
	placeReadingSharePiece(t, s, span, "share-two", 0, 10)

	section := readingShareSection(t, s.detail(t))
	require.NotEmpty(t, section)
	t.Run("the manifest id is never shown", func(t *testing.T) {
		require.NotContains(t, section, "id17")
	})
	t.Run("the fallback unit is named by its place", func(t *testing.T) {
		// The Book's own first unit is still first in reading order, so the
		// fallback unit is the third section.
		require.Contains(t, section, "data-reading-share-unit-title>Section 3</span>")
	})
	for _, title := range []string{"Kapitel Eins", "Kapitel Drei"} {
		t.Run(title+" keeps its heading", func(t *testing.T) {
			require.Contains(t, section, "data-reading-share-unit-title>"+title+"</span>")
		})
	}
}

func TestBookReadingShareCountsOverlappingAndRereadSpansOnce(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	deselectReadingShareUnit(t, s)
	addReadingShareUnit(t, s, "share-one", "Kapitel Eins", strings.Repeat("a", 50), true)

	first := readingShareSpan(t, s, time.Now().Add(-30*time.Minute), 30)
	placeReadingSharePiece(t, s, first, "share-one", 0, 40)
	second := readingShareSpan(t, s, time.Now().Add(-20*time.Minute), 30)
	placeReadingSharePiece(t, s, second, "share-one", 10, 50)
	// Rereading the whole unit a third time changes nothing.
	third := readingShareSpan(t, s, time.Now().Add(-10*time.Minute), 30)
	placeReadingSharePiece(t, s, third, "share-one", 0, 50)

	section := readingShareSection(t, s.detail(t))
	require.NotEmpty(t, section)
	require.Contains(t, section, "data-reading-share-unit-share>100%</span>")
	require.Contains(t, section, "data-reading-share-total>100%</strong>")
}

func TestBookReadingShareCountsWhitespaceBetweenPagesAsRead(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	deselectReadingShareUnit(t, s)
	// Two pages break at a paragraph and at a sentence; neither separator is
	// inside a piece. The second unit's middle page was skipped.
	addReadingShareUnit(t, s, "share-one", "Kapitel Eins", strings.Repeat("a", 30)+"\n\n"+strings.Repeat("ä", 30)+" "+strings.Repeat("a", 37), true)
	addReadingShareUnit(t, s, "share-two", "Kapitel Zwei", strings.Repeat("b", 48)+" b "+strings.Repeat("b", 49), true)

	// Each page is its own span.
	pages := []struct {
		unitID     string
		start, end int64
	}{
		{"share-one", 0, 30},
		{"share-one", 32, 62},
		{"share-one", 63, 100},
		{"share-two", 0, 48},
		{"share-two", 51, 100},
	}
	for i, page := range pages {
		span := readingShareSpan(t, s, time.Now().Add(time.Duration(i-len(pages))*time.Minute), 30)
		placeReadingSharePiece(t, s, span, page.unitID, page.start, page.end)
	}

	section := readingShareSection(t, s.detail(t))
	require.NotEmpty(t, section)
	require.Contains(t, section, "data-reading-share-unit-share>100%</span>", "the separators between read pages count as read")
	require.Contains(t, section, "data-reading-share-unit-share>97%</span>", "a gap with a word in it is still unread")
	require.Contains(t, section, "data-reading-share-total>98%</strong>")
}

func TestBookReadingShareLeavesOutUnselectedUnits(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	deselectReadingShareUnit(t, s)
	addReadingShareUnit(t, s, "share-one", "Kapitel Eins", strings.Repeat("a", 40), true)
	addReadingShareUnit(t, s, "share-two", "Kapitel Zwei", strings.Repeat("b", 40), false)

	span := readingShareSpan(t, s, time.Now(), 30)
	placeReadingSharePiece(t, s, span, "share-one", 0, 40)
	placeReadingSharePiece(t, s, span, "share-two", 0, 40)

	section := readingShareSection(t, s.detail(t))
	require.NotEmpty(t, section)
	require.Contains(t, section, "data-reading-share-unit-title>Kapitel Eins</span>")
	require.Contains(t, section, "data-reading-share-unit-share>100%</span>")
	require.Contains(t, section, "data-reading-share-total>100%</strong>", "the unselected unit is not part of the total")
	require.NotContains(t, section, "Kapitel Zwei", "the unselected unit is not listed")
}

func TestBookReadingShareIsAbsentWithoutACountingPlacedSpan(t *testing.T) {
	t.Parallel()
	t.Run("no Read span", func(t *testing.T) {
		t.Parallel()
		s := newReadSpansSetup(t)
		require.Empty(t, readingShareSection(t, s.detail(t)))
	})
	t.Run("a span shorter than five seconds", func(t *testing.T) {
		t.Parallel()
		s := newReadSpansSetup(t)
		span := readingShareSpan(t, s, time.Now(), 4)
		placeReadingSharePiece(t, s, span, s.unitID, 0, 10)
		require.Empty(t, readingShareSection(t, s.detail(t)))
	})
	t.Run("a span with no placed piece", func(t *testing.T) {
		t.Parallel()
		s := newReadSpansSetup(t)
		readingShareSpan(t, s, time.Now(), 30)
		require.Empty(t, readingShareSection(t, s.detail(t)))
	})
}

func TestBookReadingShareFollowsTheCurrentRunAfterAReanalysis(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	span := readingShareSpan(t, s, time.Now(), 30)
	placeReadingSharePiece(t, s, span, s.unitID, 0, 10)
	require.NotEmpty(t, readingShareSection(t, s.detail(t)))

	newRun := s.reanalyse(t)
	var newCorpus string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `
SELECT corpus_id::text FROM analysis_runs WHERE owner_id = $1 AND id = $2`, s.alice.ID, newRun).Scan(&newCorpus))

	require.Empty(t, readingShareSection(t, s.detail(t)), "the earlier run's placement counts for nothing")

	// The placement job clears a span's rows before storing them again; a test
	// moves the one piece to the new run instead.
	_, err := s.store.Pool().Exec(t.Context(), `
UPDATE read_span_placements SET analysis_run_id = $2, corpus_id = $3 WHERE read_span_id = $1`, span, newRun, newCorpus)
	require.NoError(t, err)
	require.NotEmpty(t, readingShareSection(t, s.detail(t)), "a placement in the current run counts")
}
