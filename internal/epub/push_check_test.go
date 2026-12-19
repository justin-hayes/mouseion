package epub

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckPushDecides(t *testing.T) {
	navLandmarks := func(entries ...string) string {
		return `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="landmarks">` +
			strings.Join(entries, "") + `</nav></body></html>`
	}
	chapter := func(text string) fixtureFile {
		return fixtureFile{"OPS/" + text + ".xhtml", fmt.Sprintf(`<html xmlns="http://www.w3.org/1999/xhtml"><body><p>%s.</p></body></html>`, text)}
	}
	epub2Guide := `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier>fixture</dc:identifier><dc:title>Fixture</dc:title></metadata><manifest><item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="doc"/></spine><guide><reference type="text" title="Start" href="doc.xhtml"/></guide></package>`

	tests := []struct {
		name string
		data []byte
		want PushCheck
	}{
		{
			name: "epub3 main-text landmarks",
			data: fixtureDirectory(t, "testfixtures/epub3-main-text"),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "declared", MainTextSource: "landmarks"},
		},
		{
			name: "epub3 Gutenberg packaging",
			data: fixtureDirectory(t, "testfixtures/epub3-gutenberg"),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "recognised", MainTextSource: "distributor"},
		},
		{
			name: "epub2 without a guide",
			data: fixtureDirectory(t, "testfixtures/faust-excerpt"),
			want: PushCheck{EPUBVersion: "2.0", MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "epub2"},
		},
		{
			name: "epub3 without bodymatter",
			data: epubFixture(t,
				validPackage(`<item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`, `<itemref idref="doc"/>`),
				chapter("doc"),
			),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "no_bodymatter"},
		},
		{
			name: "epub3 with two bodymatter landmarks",
			data: epubFixture(t,
				validPackage(
					`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="one" href="one.xhtml" media-type="application/xhtml+xml"/><item id="two" href="two.xhtml" media-type="application/xhtml+xml"/>`,
					`<itemref idref="one"/><itemref idref="two"/>`,
				),
				chapter("one"),
				chapter("two"),
				fixtureFile{"OPS/nav.xhtml", navLandmarks(
					`<a epub:type="bodymatter" href="one.xhtml">Start</a>`,
					`<a epub:type="bodymatter" href="two.xhtml">Again</a>`,
				)},
			),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "ambiguous_bodymatter"},
		},
		{
			name: "epub3 bodymatter whose selected run is empty",
			data: epubFixture(t,
				validPackage(
					`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`,
					`<itemref idref="doc"/>`,
				),
				chapter("doc"),
				fixtureFile{"OPS/nav.xhtml", navLandmarks(`<a epub:type="bodymatter bibliography" href="doc.xhtml">Body</a>`)},
			),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "main_text_empty"},
		},
		{
			name: "epub2 guide declares main text",
			data: epubFixture(t, epub2Guide, chapter("doc")),
			want: PushCheck{EPUBVersion: "2.0", MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "epub2_guide_declares"},
		},
		{
			name: "Reclam markup convention",
			data: reclamAncillaryEPUB(t, reclamAncillaryDocuments()),
			want: PushCheck{EPUBVersion: "3.0", MainTextDecision: "recognised", MainTextSource: "markup_convention"},
		},
		{
			name: "not a ZIP",
			data: []byte("plain text"),
			want: PushCheck{MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "not_extractable"},
		},
		{
			name: "malformed package",
			data: zipFixture(t,
				fixtureFile{"mimetype", mediaType},
				fixtureFile{"META-INF/container.xml", `<container/>`},
			),
			want: PushCheck{MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "not_extractable"},
		},
		{
			name: "unextractable EPUB",
			data: fixtureDirectory(t, "testfixtures/invalid-missing-spine-reference"),
			want: PushCheck{MainTextDecision: "none", MainTextSource: "whole_snapshot", UndeclaredReason: "not_extractable"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckPush(tt.data)
			got.Units = nil // asserted by TestCheckPushListsUnits.
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestCheckPushListsUnits(t *testing.T) {
	t.Run("EPUB 3 declared landmarks", func(t *testing.T) {
		data := fixtureDirectory(t, "testfixtures/epub3-main-text")

		check := CheckPush(data)

		assert.Equal(t, []PushCheckUnit{
			{Title: "Vorwort", Characters: 26, MainText: false},
			{Title: "Kapitel eins", Characters: 38, MainText: true},
			{Title: "Kapitel zwei", Characters: 38, MainText: true},
			{Title: "Bibliographie", Characters: 35, MainText: false},
		}, check.Units)
		extraction, err := ExtractV2(data)
		require.NoError(t, err)
		for i, unit := range extraction.Book.ExtractedUnits.Units {
			assert.Equal(t, unit.Title, check.Units[i].Title)
			assert.Equal(t, len([]rune(unit.Text)), check.Units[i].Characters)
		}
	})

	t.Run("EPUB 2 excerpt analyses the whole snapshot", func(t *testing.T) {
		data := fixtureDirectory(t, "testfixtures/faust-excerpt")

		check := CheckPush(data)

		require.Len(t, check.Units, 5)
		extraction, err := ExtractV2(data)
		require.NoError(t, err)
		for i, unit := range extraction.Book.ExtractedUnits.Units {
			assert.Equal(t, PushCheckUnit{
				Title:      unit.Title,
				Characters: len([]rune(unit.Text)),
				MainText:   true,
			}, check.Units[i])
		}
	})

	t.Run("extraction failure has an empty list", func(t *testing.T) {
		check := CheckPush([]byte("plain text"))

		assert.NotNil(t, check.Units)
		assert.Empty(t, check.Units)
		encoded, err := json.Marshal(check)
		require.NoError(t, err)
		assert.Contains(t, string(encoded), `"units":[]`)
	})
}
