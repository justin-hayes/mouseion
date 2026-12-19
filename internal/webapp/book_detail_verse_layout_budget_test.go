//go:build integration && budget

package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// verseLayoutScaleGroups is the line-group count of a large verse Book, such as
// both parts of Faust in one EPUB.
const verseLayoutScaleGroups = 20000

// verseLayoutScaleDeadline is how long Book detail may take on a base v2 Book
// with 20,000 line groups. The diagnostic reads every selected unit's text on
// every render. The fastest run measured 44.5 ms on a 16-core machine; the
// budget is about three times that, keeping headroom for a loaded CI machine.
const verseLayoutScaleDeadline = 150 * time.Millisecond

// seedVerseLayoutScaleBook gives the learner a German Book in Reading whose
// current snapshot is v2 under the base Markup convention and holds the line
// groups as selected Main text.
func (s *studyHarness) seedVerseLayoutScaleBook(groups int) domain.Book {
	s.t.Helper()
	lines := make([]string, groups)
	for i := range lines {
		lines[i] = "Verszeile im Gedicht"
	}
	text := strings.Join(lines, "\n\n")
	book, err := s.store.CreateBook(s.ctx, domain.Book{
		OwnerID: s.owner.ID, Title: "Verse Layout Scale", MetadataProvenance: domain.MetadataProvenanceAcquisition, LanguageTag: "de",
	})
	require.NoError(s.t, err)
	source, err := s.store.PutSourceMaterialWithExtractedSnapshot(s.ctx, domain.SourceMaterial{
		OwnerID: s.owner.ID, Language: "de", SourceIdentifier: "verse-layout-scale", Title: book.Title,
		MediaType: "application/epub+zip", Content: []byte(text), FullText: text,
	}, domain.ExtractedUnits{
		SchemaVersion: domain.ExtractedUnitsSchemaVersionV2,
		Units: []domain.ExtractedUnit{{
			ID: domain.EPUBUnitID(0, "verse-layout-scale"), Order: 0, SpineIndex: 0, ManifestID: "verse-layout-scale",
			Text: text, EndOffset: uint64(len([]rune(text))), MediaType: "application/xhtml+xml", Linear: true,
		}},
	}, domain.SnapshotStructure{
		Recorded: true, ConventionSet: domain.StructureConventionSet, MatchedConvention: domain.MatchedConvention{},
	})
	require.NoError(s.t, err)
	require.NoError(s.t, s.store.LinkSourceToBook(s.ctx, s.owner.ID, book.ID, source.ID))
	return book
}

// TestBookDetailStaysFastOnThe20kLineGroupBaseBook measures Book detail for a
// base v2 Book with 20,000 line groups, so the Unmatched verse layout
// diagnostic never makes the page slow.
//
//nolint:paralleltest // it holds page requests to wall-clock budgets, which concurrent tests would distort.
func TestBookDetailStaysFastOnThe20kLineGroupBaseBook(t *testing.T) {
	s := newStudyHarness(t)
	book := s.seedVerseLayoutScaleBook(verseLayoutScaleGroups)
	path := "/books/" + book.ID

	// A first request warms the connection pool and Postgres plans; the timed
	// requests are the page as a learner sees it repeatedly.
	require.Equal(t, http.StatusOK, getAs(t, s.h, path, s.cookies).Code)
	t.Logf("the base v2 Book holds %d line groups", verseLayoutScaleGroups)
	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	var page *httptest.ResponseRecorder
	runs := make([]time.Duration, repetitions)
	for i := range runs {
		started := time.Now()
		page = getAs(t, s.h, path, s.cookies)
		runs[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("the Book detail page with 20,000 line groups", i+1, repetitions, runs[i]))
	}
	fastest := testutil.FastestRun(runs)
	t.Log(testutil.BudgetVerdictLog("the Book detail page with 20,000 line groups", fastest, repetitions, verseLayoutScaleDeadline))
	t.Run("the Book detail page answers with the Unmatched verse layout notice", func(t *testing.T) {
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), `<div class="unmatched-verse-layout">`)
		require.Contains(t, page.Body.String(), `<summary>This Book may be verse or drama that Mouseion can&#39;t read as such.</summary>`)
	})
	t.Run("the Book detail page stays within the deadline", func(t *testing.T) {
		require.Less(t, fastest, verseLayoutScaleDeadline, "the Book detail page took %s", fastest)
	})
}
