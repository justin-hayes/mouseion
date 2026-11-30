package epub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const koreaderProbeFixture = "testfixtures/koreader-probe"

// The probe EPUB is sideloaded to a KOReader device to capture real xpointers
// (see testfixtures/koreader-probe.capture.md). Its extracted units and spine
// indices are pinned so a change to either fails here before the captures drift.
func TestKoreaderProbeExtractsUnitsAndSpineIndices(t *testing.T) {
	data := fixtureDirectory(t, koreaderProbeFixture)
	book, err := extractBook(data)
	require.NoError(t, err)
	assert.Equal(t, "Erlkönig-Probe", book.Title)
	assert.Equal(t, "urn:mouseion:koreader-probe", book.SourceIdentifier)

	titleText := "Erlkönig\n\nJohann Wolfgang von Goethe\n\n[P0] Prüfstück für die Positionen von KOReader."
	chapterOneText := strings.Join([]string{
		"Erster Teil",
		"[P1] Wer reitet so spät durch Nacht und Wind?\nEs ist der Vater mit seinem Kind;\nEr hat den Knaben wohl in dem Arm,\nEr faßt ihn sicher, er hält ihn warm.",
		"[P2] Mein Sohn, was birgst du so bang dein Gesicht?",
		"Siehst, Vater, du den Erlkönig nicht?",
		"Den Erlenkönig mit Kron’ und Schweif?",
		"[P3] Mein Sohn, es ist ein Nebelstreif.",
		"[P12] Danach spricht der Erlkönig.",
		"[P4] Du liebes Kind, komm, geh mit mir!",
		"Gar schöne Spiele spiel’ ich mit dir;\nManch’ bunte Blumen sind an dem Strand,\nMeine Mutter hat manch gülden Gewand.",
		"[P5] Mein Vater, mein Vater, und hörest du nicht,",
		"Was Erlenkönig mir leise verspricht?",
		"Sprecher",
		"Rede",
		"[P6] Vater",
		"Sei ruhig, bleibe ruhig, mein Kind;",
		"Wind",
		"In dürren Blättern säuselt der Wind.",
		"[P7] Meine Töchter sollen dich war\u00adten schön;\n& Meine Töchter führen den nächtlichen Reihn und wiegen und tanzen und singen dich ein.",
		"[P8] Mein Vater, mein Vater, und siehst du nicht dort Erlkönigs Töchter am düstern Ort? Mein Sohn, mein Sohn, ich seh’ es genau: Es scheinen die alten Weiden so grau.",
	}, "\n\n")
	chapterTwoText := strings.Join([]string{
		"Zweiter Teil",
		"[P10] Ich liebe dich, mich reizt deine schöne Gestalt;\nUnd bist du nicht willig, so brauch’ ich Gewalt.",
		"Mein Vater, mein Vater, jetzt faßt er mich an!\nErlkönig hat mir ein Leids getan!",
		"[P11] Dem Vater grauset’s; er reitet geschwind,\nEr hält in Armen das ächzende Kind,\nErreicht den Hof mit Mühe und Not;\nIn seinen Armen das Kind war tot.",
	}, "\n\n")

	unit := func(spine uint64, manifest, href, title, text string, start uint64, labels, landmarks []string) ExtractedUnit {
		return ExtractedUnit{ID: UnitID(spine, manifest), Order: 0, SpineIndex: spine, Title: title, TitleSource: UnitTitleHeading, Text: text, StartOffset: start, EndOffset: start + uint64(len([]rune(text))), PackagePath: "OPS/package.opf", ManifestID: manifest, SourceHref: "Text/" + href, ResolvedHref: "OPS/Text/" + href, MediaType: "application/xhtml+xml", Properties: []string{}, Linear: true, NavigationLabels: labels, LandmarkTypes: landmarks}
	}
	one := unit(0, "titel", "titel.xhtml", "Erlkönig", titleText, 0, []string{}, []string{})
	two := unit(1, "kapitel-eins", "kapitel-eins.xhtml", "Erster Teil", chapterOneText, one.EndOffset+2, []string{"Erster Teil", "Textbeginn"}, []string{"bodymatter"})
	two.Order = 1
	three := unit(3, "kapitel-zwei", "kapitel-zwei.xhtml", "Zweiter Teil", chapterTwoText, two.EndOffset+2, []string{"Zweiter Teil"}, []string{})
	three.Order = 2
	want := ExtractedUnits{SchemaVersion: ExtractedUnitsSchemaVersion, Units: []ExtractedUnit{one, two, three}}

	assert.Equal(t, want, book.ExtractedUnits, "spine index 2 (non-linear) emits no unit and leaves a gap; the navigation document is never a unit")
	assert.Equal(t, [][2]uint64{{0, 85}, {87, 1119}, {1121, 1474}}, [][2]uint64{{one.StartOffset, one.EndOffset}, {two.StartOffset, two.EndOffset}, {three.StartOffset, three.EndOffset}})
	assertCompatibilityProjection(t, book)

	for _, marker := range []string{"[P0]", "[P1]", "[P2]", "[P3]", "[P4]", "[P5]", "[P6]", "[P7]", "[P8]", "[P12]", "[P10]", "[P11]"} {
		assert.Equal(t, 1, strings.Count(book.FullText, marker), "marker %s must appear once in the analysed text", marker)
	}
	assert.NotContains(t, book.FullText, "[P9]", "the non-linear item is skipped, so its marker is not analysed text")

	v1, err := ExtractV1(data)
	require.NoError(t, err)
	assert.NotEqual(t, book.FullText, v1.Book.FullText, "<br/> line groups differ between v1 and v2")
}

func TestKoreaderProbeProvenance(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testfixtures", "koreader-probe.provenance.json"))
	require.NoError(t, err)
	var provenance struct {
		SourceSHA256  string `json:"source_sha256"`
		PackagePrefix string `json:"package_prefix"`
		Excerpts      []struct {
			Path string `json:"path"`
		} `json:"excerpts"`
	}
	require.NoError(t, json.Unmarshal(data, &provenance))
	assert.Equal(t, "b44701a397ec6de6297effe2d4edf4d92196609558cb2484b6e9fe1f38a36c71", provenance.SourceSHA256)
	assert.Equal(t, "OPS/", provenance.PackagePrefix)
	require.NotEmpty(t, provenance.Excerpts)

	root := filepath.Join("testfixtures", "koreader-probe")
	listed := make(map[string]bool, len(provenance.Excerpts))
	for _, excerpt := range provenance.Excerpts {
		listed[excerpt.Path] = true
		_, err := os.Stat(filepath.Join(root, filepath.FromSlash(excerpt.Path)))
		require.NoError(t, err, "listed excerpt is missing")
	}
	var unlisted, gutenberg []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path) //nolint:gosec // path walks the committed fixture tree
		if err != nil {
			return err
		}
		if strings.Contains(strings.ToLower(string(content)), "gutenberg") {
			gutenberg = append(gutenberg, path)
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if strings.HasSuffix(relative, "/titel.xhtml") || strings.HasPrefix(relative, "OPS/Text/") {
			if !listed[relative] {
				unlisted = append(unlisted, relative)
			}
		}
		return nil
	}))
	assert.Empty(t, gutenberg, "the fixture must not embed header, licence or reference text")
	assert.Empty(t, unlisted, "every text document must be bound to the provenance record")
}
