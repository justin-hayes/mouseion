package sourcecheck

import (
	"path/filepath"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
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
			pending: testutil.MutateEPUB(t, mainText, func(files map[string][]byte) {
				testutil.ReplaceOnce(t, files, "OPS/package.opf",
					"<dc:title>Main Text Fixture</dc:title>",
					"<dc:title>Main Text Fixture, revised</dc:title>")
			}),
			retained: mainText,
			want:     true,
		},
		{
			name: "cover image only",
			pending: testutil.MutateEPUB(t, illustrated, func(files map[string][]byte) {
				files["OPS/images/cover.jpg"] = []byte("a different cover")
			}),
			retained: illustrated,
			want:     true,
		},
		{
			name: "text change",
			pending: testutil.MutateEPUB(t, mainText, func(files map[string][]byte) {
				testutil.ReplaceOnce(t, files, "OPS/Text/chapter-two.xhtml", "Haupttext zwei", "Haupttext drei")
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "reformatted markup with identical text",
			pending: testutil.MutateEPUB(t, mainText, func(files map[string][]byte) {
				testutil.ReplaceOnce(t, files, "OPS/Text/chapter-one.xhtml",
					"<p>Dies ist Haupttext eins.</p>",
					`<p class="polished">Dies ist Haupttext eins.</p>`)
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "navigation label change",
			pending: testutil.MutateEPUB(t, mainText, func(files map[string][]byte) {
				testutil.ReplaceOnce(t, files, "OPS/Navigation/nav.xhtml", ">Kapitel eins</a>", ">Erstes Kapitel</a>")
			}),
			retained: mainText,
			want:     false,
		},
		{
			name: "spine order change",
			pending: testutil.MutateEPUB(t, mainText, func(files map[string][]byte) {
				testutil.ReplaceOnce(t, files, "OPS/package.opf",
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
