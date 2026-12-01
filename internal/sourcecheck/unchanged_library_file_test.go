package sourcecheck

import (
	"archive/zip"
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsUnchangedLibraryFile(t *testing.T) {
	mainText := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
	illustrated := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "illustrated"))

	tests := []struct {
		name     string
		pending  []byte
		retained []byte
		want     bool
	}{
		{
			name:     "identical bytes",
			pending:  mainText,
			retained: mainText,
			want:     true,
		},
		{
			name: "package document only",
			pending: mutateEPUB(t, mainText, func(files map[string][]byte) {
				replaceOnce(t, files, "OPS/package.opf",
					"<dc:title>Main Text Fixture</dc:title>",
					"<dc:title>Main Text Fixture, revised</dc:title>")
			}),
			retained: mainText,
			want:     true,
		},
		{
			name: "cover image only",
			pending: mutateEPUB(t, illustrated, func(files map[string][]byte) {
				files["OPS/images/cover.jpg"] = []byte("a different cover")
			}),
			retained: illustrated,
			want:     true,
		},
		{
			name: "text change",
			pending: mutateEPUB(t, mainText, func(files map[string][]byte) {
				replaceOnce(t, files, "OPS/Text/chapter-two.xhtml", "Haupttext zwei", "Haupttext drei")
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "reformatted markup with identical text",
			pending: mutateEPUB(t, mainText, func(files map[string][]byte) {
				replaceOnce(t, files, "OPS/Text/chapter-one.xhtml",
					"<p>Dies ist Haupttext eins.</p>",
					`<p class="polished">Dies ist Haupttext eins.</p>`)
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "navigation label change",
			pending: mutateEPUB(t, mainText, func(files map[string][]byte) {
				replaceOnce(t, files, "OPS/Navigation/nav.xhtml", ">Kapitel eins</a>", ">Erstes Kapitel</a>")
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "spine order change",
			pending: mutateEPUB(t, mainText, func(files map[string][]byte) {
				replaceOnce(t, files, "OPS/package.opf",
					"<itemref idref=\"chapter-one\"/>\n    <itemref idref=\"chapter-two\"/>",
					"<itemref idref=\"chapter-two\"/>\n    <itemref idref=\"chapter-one\"/>")
			}),
			retained: mainText,
			want:     false,
		},
		{
			name:     "pending extraction error",
			pending:  []byte("not an EPUB"),
			retained: mainText,
			want:     false,
		},
		{
			name:     "retained extraction error",
			pending:  mainText,
			retained: []byte("not an EPUB"),
			want:     false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsUnchangedLibraryFile(tt.pending, tt.retained))
		})
	}
}

// mutateEPUB rewrites the entries of an EPUB container, keeping the mimetype
// entry first and stored as the specification requires.
func mutateEPUB(t *testing.T, data []byte, mutate func(files map[string][]byte)) []byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := make(map[string][]byte, len(reader.File))
	for _, entry := range reader.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		files[entry.Name] = content
	}
	mutate(files)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writer, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store})
	require.NoError(t, err)
	_, err = writer.Write(files["mimetype"])
	require.NoError(t, err)
	for name, content := range files {
		if name == "mimetype" {
			continue
		}
		writer, err := zw.Create(name)
		require.NoError(t, err)
		_, err = writer.Write(content)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

// replaceOnce replaces one occurrence of old in the named entry, failing when
// the fixture no longer contains it so a test cannot mutate nothing.
func replaceOnce(t *testing.T, files map[string][]byte, name, old, replacement string) {
	t.Helper()
	require.Contains(t, string(files[name]), old)
	files[name] = bytes.Replace(files[name], []byte(old), []byte(replacement), 1)
}
