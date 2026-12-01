package epub

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContentDocumentsReadsTheSpineXHTML(t *testing.T) {
	documents, err := ContentDocuments(fixtureDirectory(t, "testfixtures/epub3-main-text"))
	require.NoError(t, err)
	require.Len(t, documents, 4)

	t.Run("the spine's content documents are returned", func(t *testing.T) {
		for _, name := range []string{
			"OPS/Text/front.xhtml",
			"OPS/Text/chapter-one.xhtml",
			"OPS/Text/chapter-two.xhtml",
			"OPS/Text/back/bibliography.xhtml",
		} {
			require.Contains(t, documents, name)
		}
	})

	t.Run("the document bytes are returned unchanged", func(t *testing.T) {
		chapter, err := os.ReadFile(filepath.Join("testfixtures", "epub3-main-text", "OPS", "Text", "chapter-one.xhtml"))
		require.NoError(t, err)
		require.Equal(t, chapter, documents["OPS/Text/chapter-one.xhtml"])
	})

	t.Run("the navigation document is not a content document", func(t *testing.T) {
		require.NotContains(t, documents, "OPS/Navigation/nav.xhtml")
	})
}

func TestContentDocumentsSkipsItemsExtractionDoesNotRead(t *testing.T) {
	data := epubFixture(t,
		validPackage(
			`<item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="appendix" href="appendix.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>`+
				`<item id="image" href="cover.jpg" media-type="image/jpeg"/>`,
			`<itemref idref="chapter"/>`+
				`<itemref idref="appendix" linear="no"/>`+
				`<itemref idref="nav"/>`+
				`<itemref idref="image"/>`,
		),
		fixtureFile{"OPS/chapter.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Text.</p></body></html>`},
		fixtureFile{"OPS/appendix.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Appendix.</p></body></html>`},
		fixtureFile{"OPS/nav.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><nav><ol><li>Text</li></ol></nav></body></html>`},
		fixtureFile{"OPS/cover.jpg", "cover"},
	)
	documents, err := ContentDocuments(data)
	require.NoError(t, err)

	t.Run("only the linear item extraction reads is a content document", func(t *testing.T) {
		require.Len(t, documents, 1)
		require.Contains(t, documents, "OPS/chapter.xhtml")
	})

	t.Run("non-linear, navigation and image items are skipped", func(t *testing.T) {
		require.NotContains(t, documents, "OPS/appendix.xhtml")
		require.NotContains(t, documents, "OPS/nav.xhtml")
		require.NotContains(t, documents, "OPS/cover.jpg")
	})
}

func TestContentDocumentsIncludesDocumentWithoutText(t *testing.T) {
	data := epubFixture(t,
		validPackage(
			`<item id="empty" href="empty.xhtml" media-type="application/xhtml+xml"/>`+
				`<item id="full" href="full.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="empty"/><itemref idref="full"/>`,
		),
		fixtureFile{"OPS/empty.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><script>var x = 1;</script></body></html>`},
		fixtureFile{"OPS/full.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Readable.</p></body></html>`},
	)
	documents, err := ContentDocuments(data)
	require.NoError(t, err)

	t.Run("a document extraction reads but drops still needs matching bytes", func(t *testing.T) {
		require.Contains(t, documents, "OPS/empty.xhtml")
	})
	t.Run("a document with readable text is included", func(t *testing.T) {
		require.Contains(t, documents, "OPS/full.xhtml")
	})
}

func TestContentDocumentsRejectsInvalidContainers(t *testing.T) {
	t.Run("a non-EPUB is rejected", func(t *testing.T) {
		_, err := ContentDocuments([]byte("not an EPUB"))
		require.ErrorIs(t, err, ErrInvalidEPUB)
	})

	validManifest := `<item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>`
	validSpine := `<itemref idref="chapter"/>`
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{"malformed package", epubFixture(t, "<package"), "read package document OPS/content.opf"},
		{
			name: "duplicate manifest ID",
			data: epubFixture(t, validPackage(
				`<item id="chapter" href="chapter.xhtml" media-type="application/xhtml+xml"/>`+
					`<item id="chapter" href="other.xhtml" media-type="application/xhtml+xml"/>`, validSpine)),
			want: "duplicate manifest item ID chapter",
		},
		{"spine item without idref", epubFixture(t, validPackage(validManifest, `<itemref/>`)), "spine item has no idref"},
		{
			name: "spine references missing manifest item",
			data: epubFixture(t, validPackage(validManifest, `<itemref idref="missing"/>`)),
			want: "spine references missing manifest item missing",
		},
		{
			name: "unsafe manifest href",
			data: epubFixture(t, validPackage(`<item id="chapter" href="/chapter.xhtml" media-type="application/xhtml+xml"/>`, validSpine)),
			want: "resolve manifest resource /chapter.xhtml",
		},
		{
			name: "missing spine document",
			data: epubFixture(t, validPackage(validManifest, validSpine)),
			want: "missing spine document OPS/chapter.xhtml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ContentDocuments(tt.data)
			require.ErrorIs(t, err, ErrInvalidEPUB)
			require.Contains(t, err.Error(), tt.want)
		})
	}
}
