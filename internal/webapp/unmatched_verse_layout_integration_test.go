//go:build integration

package webapp

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// handWrittenEPUB packages one content document with short public-domain text
// as a minimal EPUB 3 archive (ADR 0200 §7).
func handWrittenEPUB(t *testing.T, identifier, title, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	write := func(name, content string, store bool) {
		header := &zip.FileHeader{Name: name}
		if store {
			header.Method = zip.Store
		}
		w, err := zw.CreateHeader(header)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	write("mimetype", "application/epub+zip", true)
	write("META-INF/container.xml", `<?xml version="1.0" encoding="UTF-8"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
  <rootfiles>
    <rootfile full-path="OPS/package.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`, false)
	write("OPS/package.opf", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book-id">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="book-id">%s</dc:identifier>
    <dc:title>%s</dc:title>
  </metadata>
  <manifest>
    <item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="doc"/>
  </spine>
</package>`, identifier, title), false)
	write("OPS/doc.xhtml", fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" lang="de" xml:lang="de">
  <head><title>%s</title></head>
  <body>%s</body>
</html>`, title, body), false)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// versePerBlockBody is one short verse line per paragraph with no sentence
// ending punctuation, so no paragraph starts with a bare number.
func versePerBlockBody(count int) string {
	var body strings.Builder
	for i := 1; i <= count; i++ {
		fmt.Fprintf(&body, "<p>Verszeile %03d im Gedicht</p>", i)
	}
	return body.String()
}

// proseBody is long sentence-ended prose paragraphs, well over the median
// length limit.
func proseBody(count int) string {
	var body strings.Builder
	for i := 1; i <= count; i++ {
		body.WriteString("<p>Dies ist ein langer Prosaabsatz mit deutlich mehr als fuenfundvierzig Zeichen und einem Satzende.</p>")
	}
	return body.String()
}

const unmatchedVerseLayoutNoticeText = "This Book may be verse or drama that Mouseion can&#39;t read as such."

func TestBookDetailShowsUnmatchedVerseLayoutNoticeForVersePerBlockBaseEPUB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "verse-layout-verse")
	content := handWrittenEPUB(t, "urn:mouseion:verse-per-block-fixture", "Verse Per Block Fixture", versePerBlockBody(210))
	// The real import records a v2 base snapshot without running an analysis,
	// so the notice is shown before analysis finishes (spec #4245 user story 15).
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", content)
	require.NoError(t, err)
	bookID := importedBookID(t, ctx, store, owner.ID, imported.Source.ID)

	page := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	require.Contains(t, body, `<div class="unmatched-verse-layout">`)
	require.Contains(t, body, `<summary>`+unmatchedVerseLayoutNoticeText+`</summary>`)
	require.Contains(t, body, `Its lines look like one verse line per paragraph, or contain printed line numbers, and no Markup convention covers how this edition marks them.`)
	require.Contains(t, body, `Sentences, Concordance and Study material may treat line numbers and speaker names as text and split verse at every line.`)
	assert.NotContains(t, body, "A source structure update is available.")

	details := bookDetailTechnicalDetailsHTML(t, body)
	assert.Contains(t, details, "<dt>Markup convention</dt>")
	assert.Contains(t, details, "<dd><code>Base</code></dd>")
	assert.Contains(t, details, "<dt>Unmatched verse layout</dt>")
	assert.Contains(t, details, "<dd><code>bare line numbers 0%, median group 24 characters, open endings 100%</code></dd>")
}

func TestBookDetailShowsNoUnmatchedVerseLayoutNoticeForBaseProseEPUB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "verse-layout-prose")
	content := handWrittenEPUB(t, "urn:mouseion:prose-fixture", "Prose Fixture", proseBody(210))
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", content)
	require.NoError(t, err)
	bookID := importedBookID(t, ctx, store, owner.ID, imported.Source.ID)

	page := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.NotContains(t, body, `class="unmatched-verse-layout"`)
	assert.NotContains(t, body, unmatchedVerseLayoutNoticeText)

	details := bookDetailTechnicalDetailsHTML(t, body)
	assert.Contains(t, details, "<dt>Markup convention</dt>")
	assert.Contains(t, details, "<dd><code>Base</code></dd>")
}

func TestBookDetailShowsNoUnmatchedVerseLayoutNoticeForReclamFingerprintEPUB(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "verse-layout-reclam")
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", testutil.ZipDirectory(t, "testdata/reclam-fingerprint"))
	require.NoError(t, err)
	bookID := importedBookID(t, ctx, store, owner.ID, imported.Source.ID)

	page := perform(t, h, http.MethodGet, bookDetailURL(bookID), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.NotContains(t, body, `class="unmatched-verse-layout"`)
	assert.NotContains(t, body, unmatchedVerseLayoutNoticeText)

	details := bookDetailTechnicalDetailsHTML(t, body)
	assert.Contains(t, details, "<dt>Markup convention</dt>")
	assert.Contains(t, details, "<dd><code>Reclam, version 1</code></dd>")
}

func TestBookDetailShowsNoUnmatchedVerseLayoutNoticeForAV1Book(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "verse-layout-v1")
	book, _, _ := seedAnalyzedBookIn(t, ctx, store, "de", owner.ID, "verse-layout-v1", "V1 Verse Layout", []domain.LemmaOccurrence{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1},
	})

	page := perform(t, h, http.MethodGet, bookDetailURL(book.ID), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.NotContains(t, body, `class="unmatched-verse-layout"`)
	assert.NotContains(t, body, unmatchedVerseLayoutNoticeText)

	details := bookDetailTechnicalDetailsHTML(t, body)
	assert.NotContains(t, details, "Markup convention")
}

func TestBookDetailHidesUnmatchedVerseLayoutWhileASourceStructureUpdateIsOffered(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, owner, h, cookies := newSnapshotConventionHarness(t, ctx, "verse-layout-offer")
	content := handWrittenEPUB(t, "urn:mouseion:verse-per-block-offer-fixture", "Verse Per Block Offer Fixture", versePerBlockBody(210))
	imported, err := epub.NewService(store, time.Now).Import(ctx, owner.ID, "de", content)
	require.NoError(t, err)
	handler := requireHandler(t, h)
	handler.services.SourceStructures = &fakeSourceStructures{offers: map[string]domain.SourceStructureUpdateCandidate{
		imported.Source.ID: structureUpdateCandidate(),
	}}

	page := perform(t, h, http.MethodGet, bookDetailURL(importedBookID(t, ctx, store, owner.ID, imported.Source.ID)), nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "A source structure update is available.")
	assert.Contains(t, body, "Confirm source structure update")
	assert.NotContains(t, body, `class="unmatched-verse-layout"`)
	assert.NotContains(t, body, unmatchedVerseLayoutNoticeText)
}
