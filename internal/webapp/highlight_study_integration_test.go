//go:build integration

package webapp

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var highlightStudyHref = regexp.MustCompile(`<a data-highlight-study href="([^"]+)"`)

// studyHref is the "Study this sentence" address of the Highlight showing the
// text on Book detail, or empty when it offers none.
func studyHref(detail, text string) string {
	match := highlightStudyHref.FindStringSubmatch(highlightItem(detail, text))
	if match == nil {
		return ""
	}
	return html.UnescapeString(match[1])
}

// resolvedHighlights sends the Highlights through the plugin API and waits for
// their resolution.
func (s *resolutionSetup) resolvedHighlights(t *testing.T, highlights ...string) {
	t.Helper()
	s.runHighlightResolutionJobs(t)
	s.link(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlights...))
	require.Equal(t, http.StatusOK, status, body)
	s.waitForHighlightResolutionJobs(t, 1)
}

func TestAResolvedHighlightOpensItsFirstSentenceInSentenceStudyAndReturnsToBookDetail(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.resolvedHighlights(t,
		highlightJSON("long", "Berlin liegt weit entfernt. Das Haus", "", 1), // sentences 2 and 3
		highlightJSON("unresolved", "Der Hund bellt", "", 1),
	)
	detail := s.detail(t)

	href := studyHref(detail, "Berlin liegt weit entfernt. Das Haus")
	require.NotEmpty(t, href)
	assert.Empty(t, studyHref(detail, "Der Hund bellt"), "an unresolved Highlight offers no study")
	link, err := url.Parse(href)
	require.NoError(t, err)
	assert.Equal(t, "/de/corpus/concordance/sentence", link.Path)
	query := link.Query()
	assert.Equal(t, s.book.ID, query.Get("book"))
	assert.Equal(t, "2", query.Get("sentence"), "the first covered sentence")
	assert.Equal(t, "0", query.Get("target"), "the span's first word in it")
	assert.Equal(t, "3", query.Get("through"), "the span's last word in that sentence")
	assert.Equal(t, "Berlin", query.Get("target_surface"))
	assert.Equal(t, bookHighlightsPageURL(s.book.ID, 1), query.Get("return"))

	page := getAs(t, s.h, href, s.aliceCookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, `href="`+bookHighlightsPageURL(s.book.ID, 1)+`">Return to Highlights</a>`)
	assert.Contains(t, body, "Berlin")

	// A forged return, another Book's detail page or an external address, falls
	// back to the Concordance landing.
	for _, forged := range []string{bookHighlightsPageURL(s.bobBook.ID, 1), "https://example.com/", "//example.com/books/" + s.book.ID} {
		query.Set("return", forged)
		link.RawQuery = query.Encode()
		response := getAs(t, s.h, link.String(), s.aliceCookies)
		require.Equal(t, http.StatusOK, response.Code, forged)
		assert.Contains(t, response.Body.String(), `href="/de/corpus/concordance">Return to Concordance results</a>`, forged)
	}
}

func TestSentenceStudyEmphasisFallsBackToTheTargetForAMalformedRange(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.resolvedHighlights(t, highlightJSON("k", "Berlin liegt weit", "", 1))
	href := studyHref(s.detail(t), "Berlin liegt weit")
	require.NotEmpty(t, href)
	emphasised := func(href string) int {
		body := getAs(t, s.h, href, s.aliceCookies).Body.String()
		return strings.Count(body, " — identified target</strong>") + strings.Count(body, " — highlighted</strong>")
	}
	assert.Equal(t, 3, emphasised(href))
	link, err := url.Parse(href)
	require.NoError(t, err)
	query := link.Query()
	query.Set("through", "x")
	link.RawQuery = query.Encode()
	assert.Equal(t, 1, emphasised(link.String()))
	query.Set("through", "999")
	link.RawQuery = query.Encode()
	assert.Equal(t, 1, emphasised(link.String()), "a range past the sentence's words")
}

func TestAHighlightOffersNoStudyForAnUnchosenLanguage(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.resolvedHighlights(t, highlightJSON("k", "Berlin liegt", "", 1))
	require.NotEmpty(t, studyHref(s.detail(t), "Berlin liegt"))

	_, err := s.store.Pool().Exec(t.Context(), `UPDATE books SET language_state='unknown', language_tag=NULL WHERE owner_id=$1 AND id=$2`, s.alice.ID, s.book.ID)
	require.NoError(t, err)

	detail := s.detail(t)
	require.NotEmpty(t, highlightItem(detail, "Berlin liegt"), "the Highlight is still listed")
	assert.Empty(t, studyHref(detail, "Berlin liegt"))
}

func TestAHighlightOffersNoStudyOnASpeakerLabelSentence(t *testing.T) {
	t.Parallel()
	s := newResolutionSetup(t)
	s.resolvedHighlights(t,
		highlightJSON("label", "Brücke ging", "", 1),  // sentence 0, a speaker label
		highlightJSON("plain", "Berlin liegt", "", 1)) // sentence 2
	s.addSpeakerLabel(t, 20)

	detail := s.detail(t)
	require.NotEmpty(t, highlightItem(detail, "Brücke ging"))
	assert.Empty(t, studyHref(detail, "Brücke ging"))
	assert.NotEmpty(t, studyHref(detail, "Berlin liegt"))
}

// addSpeakerLabel makes the Book's text a v2 snapshot, the one its analysis
// and source now name, with a speaker label over the first end runes.
func (s *resolutionSetup) addSpeakerLabel(t *testing.T, end int) {
	t.Helper()
	pool, ctx := s.store.Pool(), t.Context()
	var snapshot string
	require.NoError(t, pool.QueryRow(ctx, `
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set)
VALUES($1,$2,$3,$4,$5) RETURNING snapshot_id::text`,
		s.alice.ID, s.source.ID, s.source.ContentRevisionID, domain.ExtractedUnitsSchemaVersionV2, domain.StructureConventionSet).Scan(&snapshot))
	unit := domain.EPUBUnitID(0, "resolution")
	_, err := pool.Exec(ctx, `
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index, title, title_source, text,
                                  start_offset, end_offset, package_path, manifest_id, source_href, resolved_href, media_type,
                                  properties, linear, navigation_labels, landmark_types)
VALUES($1,$2,$3,$4,0,0,'','heading',$5,0,$6,'','resolution','','','application/xhtml+xml','[]'::jsonb,true,'[]'::jsonb,'[]'::jsonb)`,
		s.alice.ID, s.source.ID, snapshot, unit, lookupResolutionText, len([]rune(lookupResolutionText)))
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO source_material_unit_role_spans(owner_id, source_material_id, snapshot_id, unit_id, role, start_offset, end_offset)
VALUES($1,$2,$3,$4,'speaker',0,$5)`, s.alice.ID, s.source.ID, snapshot, unit, end)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE analysis_runs SET snapshot_id=$3 WHERE owner_id=$1 AND source_material_id=$2`, s.alice.ID, s.source.ID, snapshot)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE source_materials SET current_snapshot_id=$3 WHERE owner_id=$1 AND id=$2`, s.alice.ID, s.source.ID, snapshot)
	require.NoError(t, err)
}
