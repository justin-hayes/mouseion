package epub

import (
	"fmt"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// extractReclamBody extracts one synthetic Reclam-shaped content document
// through the extraction seam with the Reclam convention injected as the only
// recognition candidate.
func extractReclamBody(t *testing.T, body string) Extraction {
	t.Helper()
	data := epubFixture(t,
		validPackage(
			`<item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="doc"/>`,
		),
		fixtureFile{"OPS/doc.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Ignored head title</title></head><body>` + body + `</body></html>`},
	)
	extraction, err := extractContractWithConventions(data, domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{reclamMarkupConvention{}})
	require.NoError(t, err)
	return extraction
}

func TestReclamConventionExtractsVerseLinesAndGroups(t *testing.T) {
	t.Run("a top-margin verse line starts one four-line group and drops the wrapped verse number", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Zeile eins der Rede</p>
			<p class="b1_poem1">Zeile zwei der Rede</p>
			<div>
				<p class="b1_poemrs"><span>35</span></p>
				<p class="b1_poem1n">Zeile drei der Rede</p>
			</div>
			<p class="b1_poem1">Zeile vier der Rede</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.NotContains(t, unit.Text, "35", "the printed verse number contributes no text")
		assert.NotContains(t, unit.Text, "Ignored head title")
		assert.Equal(t, "Zeile eins der Rede\nZeile zwei der Rede\nZeile drei der Rede\nZeile vier der Rede", unit.Text)
		assert.Len(t, strings.Split(unit.Text, "\n\n"), 1, "the four lines remain one line group")
	})

	t.Run("a song keeps six four-line groups started by top-margin classes", func(t *testing.T) {
		var body strings.Builder
		for stanza := 1; stanza <= 6; stanza++ {
			fmt.Fprintf(&body, `<p class="b1_poemx9t">Strophe %d Zeile eins</p>`, stanza)
			fmt.Fprintf(&body, `<p class="b1_poemx9">Strophe %d Zeile zwei</p>`, stanza)
			fmt.Fprintf(&body, `<div><p class="b1_poemrs"><span>%d</span></p><p class="b1_poemx9">Strophe %d Zeile drei</p></div>`, 100+stanza, stanza)
			fmt.Fprintf(&body, `<p class="b1_poemx9">Strophe %d Zeile vier</p>`, stanza)
		}
		extraction := extractReclamBody(t, body.String())
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		groups := strings.Split(unit.Text, "\n\n")
		require.Len(t, groups, 6, "each top-margin verse line starts a stanza group")
		for stanza, group := range groups {
			lines := strings.Split(group, "\n")
			require.Len(t, lines, 4, "stanza %d", stanza+1)
			assert.Equal(t, fmt.Sprintf("Strophe %d Zeile eins", stanza+1), lines[0])
			assert.Equal(t, fmt.Sprintf("Strophe %d Zeile vier", stanza+1), lines[3])
		}
		for _, number := range []string{"101", "102", "103", "104", "105", "106"} {
			assert.NotContains(t, unit.Text, number)
		}
	})

	t.Run("empty paragraphs and non-verse blocks start groups and prose and scripture stay separate", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem1">Vers eins</p>
			<p class="b1_poem"><span> </span></p>
			<p class="b1_poem1">Vers zwei</p>
			<div><p class="b1_poemrs"><span>7</span></p><p class="b1_poem1n">Vers drei</p></div>
			<p class="b1_noindenthanging">Prosa eins</p>
			<p class="b1_noindenthangingt">Prosa zwei</p>
			<p class="b2_poem1">Vers vier</p>
			<p class="b2_poemright">Schrift eins</p>
			<p class="b2_poemrightp">Schrift zwei</p>
			<p class="b2_poem1">Vers fuenf</p>
			<h2 class="b1_h2">Ueberschrift</h2>
			<p class="b1_Teil1">Teil eins</p>
			<p class="b1_poema">Strophenanfang</p>
			<p class="b1_poem">Folgevers</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		wantGroups := []string{
			"Vers eins",
			"Vers zwei\nVers drei",
			"Prosa eins",
			"Prosa zwei",
			"Vers vier",
			"Schrift eins",
			"Schrift zwei",
			"Vers fuenf",
			"Ueberschrift",
			"Teil eins",
			"Strophenanfang\nFolgevers",
		}
		assert.Equal(t, wantGroups, strings.Split(unit.Text, "\n\n"))
		wantHeadingOffset := uint64(len([]rune(strings.Join(wantGroups[:8], "\n\n") + "\n\n")))
		assert.Equal(t, wantHeadingOffset, findHeadingReset(t, extraction.Structure, unit, "Ueberschrift").Offset)
	})
}

func TestReclamConventionLineContinuationInsideTransparentWrapper(t *testing.T) {
	t.Run("a speaker label starts a new group from inside a verse-number wrapper", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem1">Zeile eins der Rede</p>
			<div>
			  <p class="b1_poemrs"><span>35</span></p>
			  <p class="b1_poem1"><span><small>FAUST</small>. Zeile zwei der Rede</span></p>
			</div>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, "Zeile eins der Rede\n\nFAUST. Zeile zwei der Rede", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "FAUST.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a standalone direction starts its own group from inside a verse-number wrapper", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem1">Zeile eins der Rede</p>
			<div>
			  <p class="b1_poemrs"><span>35</span></p>
			  <p class="b1_poem1"><span><em>(Er geht ab.)</em></span></p>
			</div>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, "Zeile eins der Rede\n\n(Er geht ab.)", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Er geht ab.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})
}

func TestReclamConventionFingerprintAndFallback(t *testing.T) {
	const validBody = `<p class="b1_poemt">Zeile eins</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Zeile zwei</p></div>`

	t.Run("a matching Book reports the Reclam identity and version", func(t *testing.T) {
		extraction := extractReclamBody(t, validBody)
		assert.Equal(t, MarkupConventionIdentity{Identity: "reclam", Version: 2}, extraction.MatchedConvention)
	})

	t.Run("an unknown paragraph class makes the fingerprint partial and extracts under base", func(t *testing.T) {
		extraction := extractReclamBody(t, validBody+`<p class="unbekannt">Fremder Absatz</p>`)
		assert.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Contains(t, unit.Text, "35", "base does not drop the verse number")
		assert.Contains(t, unit.Text, "Fremder Absatz")
	})

	t.Run("a non-numeric apparatus paragraph makes the fingerprint partial and extracts under base", func(t *testing.T) {
		extraction := extractReclamBody(t, `<p class="b1_poemt">Zeile eins</p><div><p class="b1_poemrs"><span>12a3</span></p><p class="b1_poem1">Zeile zwei</p></div>`)
		assert.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Contains(t, unit.Text, "12a3")
	})

	t.Run("production extraction recognises the Reclam convention", func(t *testing.T) {
		data := epubFixture(t,
			validPackage(
				`<item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`,
				`<itemref idref="doc"/>`,
			),
			fixtureFile{"OPS/doc.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Ignored</title></head><body>` + validBody + `</body></html>`},
		)
		extraction, err := ExtractV2(data)
		require.NoError(t, err)
		assert.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, "Zeile eins\nZeile zwei", unit.Text, "the registered convention drops the printed verse number")
	})

	t.Run("fingerprint results distinguish match, partial match and no match", func(t *testing.T) {
		reclamDocument := func(body string) ConventionDocument {
			return ConventionDocument{
				Path:    "OPS/doc.xhtml",
				Content: []byte(`<html xmlns="http://www.w3.org/1999/xhtml"><body>` + body + `</body></html>`),
			}
		}
		cases := []struct {
			name      string
			documents []ConventionDocument
			want      FingerprintResult
		}{
			{
				name:      "complete Reclam markup matches",
				documents: []ConventionDocument{reclamDocument(validBody)},
				want:      FingerprintMatch,
			},
			{
				name:      "an unknown class is a partial match",
				documents: []ConventionDocument{reclamDocument(validBody + `<p class="unbekannt">Fremd</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "an unknown class beside a known paragraph class is a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt unbekannt">Zeile</p><p class="b1_poemrs">35</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "contradictory known paragraph classes are a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt b1_poemrs">Zeile</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "an apparatus number with a trailing letter matches",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile</p><p class="b1_poemrs">11831a</p>`)},
				want:      FingerprintMatch,
			},
			{
				name:      "another letter-suffixed apparatus number matches",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile</p><p class="b1_poemrst">11831i</p>`)},
				want:      FingerprintMatch,
			},
			{
				name:      "a non-numeric apparatus paragraph is a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile</p><p class="b1_poemrs">12a3</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "alphabetic apparatus text is a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile</p><p class="b1_poemrs">abc</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "an empty apparatus paragraph is a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile</p><p class="b1_poemrst"><span> </span></p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "a Book without any apparatus paragraph is a partial match",
				documents: []ConventionDocument{reclamDocument(`<p class="b1_poemt">Zeile eins</p><p class="b1_poem1">Zeile zwei</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "unknown class in any one document makes the whole Book a partial match",
				documents: []ConventionDocument{reclamDocument(validBody), reclamDocument(`<p class="unbekannt">Fremd</p>`)},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "plain prose markup is no match",
				documents: []ConventionDocument{reclamDocument(`<p>Ein ruhiger Prosasatz.</p>`)},
				want:      FingerprintNoMatch,
			},
			{
				name:      "markup without Reclam classes is no match",
				documents: []ConventionDocument{reclamDocument(`<p class="speaker">Valentin <span class="sd">faellt.</span></p>`)},
				want:      FingerprintNoMatch,
			},
			{
				name:      "malformed Reclam-shaped markup is a partial match",
				documents: []ConventionDocument{{Path: "OPS/doc.xhtml", Content: []byte(`<html><body><p class="b1_poemt">Zeile`)}},
				want:      FingerprintPartialMatch,
			},
			{
				name:      "malformed markup without Reclam classes is no match",
				documents: []ConventionDocument{{Path: "OPS/doc.xhtml", Content: []byte(`<html><body><p>Prosa`)}},
				want:      FingerprintNoMatch,
			},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				assert.Equal(t, tt.want, reclamMarkupConvention{}.Fingerprint(tt.documents))
			})
		}
	})
}

// reclamAncillaryDocument is one readable spine document of a hand-written
// Reclam-style test Book.
type reclamAncillaryDocument struct {
	id   string
	body string
}

// reclamAncillaryDocuments is a short hand-written Reclam-style Book: its
// title, contents, copyright and edition-note units sit around and between
// play units.
func reclamAncillaryDocuments() []reclamAncillaryDocument {
	return []reclamAncillaryDocument{
		{"title", `<h1 class="b2_h3y">Faust</h1><p class="b2_Autor">Johann Wolfgang von Goethe</p><p class="b2_Titel">Faust</p><p class="b2_Untertitel">Eine Tragödie</p><p class="b2_Verlagszeile">Reclam</p>`}, //nolint:misspell // Reclam stylesheet class name
		{"play1", `<p class="b1_poemt">Zeile eins der Rede</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1"><span><small>FAUST</small>. Zeile zwei der Rede</span></p></div>`},
		{"contents", `<h2 class="b2_h3y">Inhalt</h2><p class="b2_toc">Erster Teil</p><p class="b2_toc1">Vorspiel</p><p class="b2_tocx">Nacht</p><p class="b2_tocxh">Szene</p>`},
		{"copyright", `<p class="copyright">Rechte beim Verlag.</p><p class="copyright1">Alle Rechte vorbehalten.</p>`},
		{"note1", `<p class="b1_noindent1">Hinweis zur Ausgabe.</p><p class="b1_noindent2">Hinweis zwei.</p>`},
		{"play2", `<p class="b2_poemt">Zweite Szene</p><p class="b2_poem1">Zeile drei der Rede</p>`},
		{"note2", `<p class="b2_noindent1">Hinweis drei.</p><p class="b2_noindent2">Hinweis vier.</p>`},
	}
}

// reclamAncillaryEPUB packages the hand-written Reclam-style documents as an
// EPUB with one readable spine document per unit.
func reclamAncillaryEPUB(t *testing.T, documents []reclamAncillaryDocument) []byte {
	t.Helper()
	var manifest, spine strings.Builder
	files := make([]fixtureFile, 0, len(documents))
	for _, document := range documents {
		fmt.Fprintf(&manifest, `<item id="%s" href="%s.xhtml" media-type="application/xhtml+xml"/>`, document.id, document.id)
		fmt.Fprintf(&spine, `<itemref idref="%s"/>`, document.id)
		files = append(files, fixtureFile{
			"OPS/" + document.id + ".xhtml",
			`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>` + document.id + `</title></head><body>` + document.body + `</body></html>`,
		})
	}
	return epubFixture(t, validPackage(manifest.String(), spine.String()), files...)
}

// reclamAncillaryTestConvention matches every Book while keeping the Reclam
// convention's block, inline and ancillary rules. Unit-rule tests use it for
// markup the Reclam fingerprint itself rejects, such as an unclassed paragraph.
type reclamAncillaryTestConvention struct{ reclamMarkupConvention }

func (reclamAncillaryTestConvention) Fingerprint([]ConventionDocument) FingerprintResult {
	return FingerprintMatch
}

func TestReclamConventionMarksAncillaryUnits(t *testing.T) {
	extraction, err := ExtractV2(reclamAncillaryEPUB(t, reclamAncillaryDocuments()))
	require.NoError(t, err)
	require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)

	wantMarked := map[string]bool{
		"title": true, "play1": false, "contents": true, "copyright": true,
		"note1": true, "play2": false, "note2": true,
	}
	units := extraction.Book.ExtractedUnits.Units
	require.Len(t, units, len(wantMarked))
	for _, unit := range units {
		assert.Equal(t, wantMarked[unit.ManifestID], unit.ConventionAncillary, unit.ManifestID)
	}
}

func TestReclamConventionAncillaryKeepsV1TextRolesAndHeadingResets(t *testing.T) {
	extraction, err := ExtractV2(reclamAncillaryEPUB(t, reclamAncillaryDocuments()))
	require.NoError(t, err)
	units := extraction.Book.ExtractedUnits.Units
	require.Len(t, units, 7)

	titles := []string{"title", "play1", "contents", "copyright", "note1", "play2", "note2"}
	wantText := []string{
		"Faust\n\nJohann Wolfgang von Goethe\n\nFaust\n\nEine Tragödie\n\nReclam",
		"Zeile eins der Rede\n\nFAUST. Zeile zwei der Rede",
		"Inhalt\n\nErster Teil\n\nVorspiel\n\nNacht\n\nSzene",
		"Rechte beim Verlag.\n\nAlle Rechte vorbehalten.",
		"Hinweis zur Ausgabe.\n\nHinweis zwei.",
		"Zweite Szene\nZeile drei der Rede",
		"Hinweis drei.\n\nHinweis vier.",
	}
	for index, unit := range units {
		assert.Equal(t, titles[index], unit.ManifestID)
		assert.Equal(t, wantText[index], unit.Text, unit.ManifestID)
	}
	assert.Equal(t, []domain.UnitHeadingReset{
		{UnitID: units[0].ID, Offset: 0},
		{UnitID: units[2].ID, Offset: 0},
	}, extraction.Structure.HeadingResets)
	assert.Equal(t, []domain.UnitRoleSpan{
		{UnitID: units[1].ID, Role: domain.SourceStructureRoleSpeaker, StartOffset: 21, EndOffset: 27},
	}, extraction.Structure.RoleSpans)
	require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, units))
}

func extractReclamUnitBody(t *testing.T, body string) ExtractedUnit {
	t.Helper()
	data := epubFixture(t,
		validPackage(
			`<item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`,
			`<itemref idref="doc"/>`,
		),
		fixtureFile{"OPS/doc.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body>` + body + `</body></html>`},
	)
	extraction, err := extractContractWithConventions(data, domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{reclamAncillaryTestConvention{}})
	require.NoError(t, err)
	require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
	return unitByManifest(t, extraction.Book, "doc")
}

func TestConventionAncillaryUnitRule(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"only ancillary-class paragraphs", `<p class="b2_Titel">Titel</p><p class="copyright">Recht</p>`, true},
		{"ancillary paragraph with multiple ancillary classes", `<p class="b2_Titel copyright">Titel</p>`, true},
		{"mixed ancillary and unclassed paragraph", `<p class="b2_Titel">Titel</p><p>Unklassiert</p>`, false},
		{"mixed ancillary and play-class paragraph", `<p class="b2_Titel">Titel</p><p class="b1_poem1">Vers</p>`, false},
		{"ancillary paragraph with a non-ancillary second class", `<p class="b2_Titel b1_poem1">Titel</p>`, false},
		{"heading only", `<h2 class="b2_Titel">Nur Ueberschrift</h2>`, false},
		{"heading text beside an ancillary paragraph", `<h2>Ueberschrift</h2><p class="b2_Titel">Titel</p>`, true},
		{"span inside an ancillary paragraph is paragraph text", `<p class="b2_Titel"><span>Titel</span></p>`, true},
		{"bare span outside a paragraph does not count", `<span>Nur Spanne</span>`, false},
		{"whitespace-only ancillary paragraph beside a text paragraph", `<p class="b2_Titel"> </p><p class="copyright">Recht</p>`, true},
		{"only a whitespace-only ancillary paragraph beside a heading", `<h2>Ueberschrift</h2><p class="b2_Titel"> </p>`, false},
		{"empty ancillary paragraph beside a text paragraph", `<p class="b2_Titel"></p><p class="copyright">Recht</p>`, true},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			unit := extractReclamUnitBody(t, tt.body)
			assert.Equal(t, tt.want, unit.ConventionAncillary)
		})
	}
}

func TestConventionAncillaryRequiresAMatchedProducerConvention(t *testing.T) {
	const body = `<p class="b2_Titel">Titel</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Vers</p></div>`
	singleDocument := func(t *testing.T) []byte {
		t.Helper()
		return epubFixture(t,
			validPackage(
				`<item id="doc" href="doc.xhtml" media-type="application/xhtml+xml"/>`,
				`<itemref idref="doc"/>`,
			),
			fixtureFile{"OPS/doc.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body>` + body + `</body></html>`},
		)
	}

	t.Run("a partial Reclam fingerprint extracts under base and marks nothing", func(t *testing.T) {
		extraction := extractReclamBody(t, `<p class="b2_Titel">Titel</p><p class="unbekannt">Fremd</p><div><p class="b1_poemrs"><span>35</span></p><p class="b1_poem1">Vers</p></div>`)
		assert.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.False(t, unit.ConventionAncillary)
	})

	t.Run("a base Book using Reclam class names marks nothing", func(t *testing.T) {
		extraction, err := extractContractWithConventions(singleDocument(t), domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{baseMarkupConvention{}})
		require.NoError(t, err)
		assert.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.False(t, unit.ConventionAncillary)
		assert.Contains(t, unit.Text, "35", "base extraction applies")
	})

	t.Run("multiple matching conventions select base and mark nothing", func(t *testing.T) {
		extraction, err := extractContractWithConventions(singleDocument(t), domain.ExtractedUnitsSchemaVersionV2, []MarkupConvention{reclamAncillaryTestConvention{}, reclamAncillaryTestConvention{}})
		require.NoError(t, err)
		assert.Equal(t, MarkupConventionIdentity{}, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.False(t, unit.ConventionAncillary)
	})

	t.Run("a v1 snapshot marks nothing", func(t *testing.T) {
		extraction, err := ExtractV1(reclamAncillaryEPUB(t, reclamAncillaryDocuments()))
		require.NoError(t, err)
		assert.Equal(t, domain.ExtractedUnitsSchemaVersionV1, extraction.Book.ExtractedUnits.SchemaVersion)
		for _, unit := range extraction.Book.ExtractedUnits.Units {
			assert.False(t, unit.ConventionAncillary, unit.ManifestID)
		}
	})
}

// unmatchedBlockConvention treats an unclassed paragraph as a block and a
// classed paragraph as no block, so its closing tag exercises the extractor's
// unmatched block-end fallback.
type unmatchedBlockConvention struct{}

func (unmatchedBlockConvention) Identity() MarkupConventionIdentity {
	return MarkupConventionIdentity{Identity: "test-unmatched", Version: 1}
}

func (unmatchedBlockConvention) Fingerprint([]ConventionDocument) FingerprintResult {
	return FingerprintMatch
}

func (unmatchedBlockConvention) Apparatus(element ConventionElement) bool {
	return baseMarkupConvention{}.Apparatus(element)
}

func (unmatchedBlockConvention) Block(element ConventionElement) (BlockDecision, bool) {
	if element.Tag == "p" {
		if len(element.Classes) == 0 {
			return BlockDecision{Boundary: BoundaryStandaloneGroup}, true
		}
		return BlockDecision{}, false
	}
	return baseMarkupConvention{}.Block(element)
}

func (unmatchedBlockConvention) Inline(ConventionElement) domain.SourceStructureRole {
	return ""
}

func (unmatchedBlockConvention) InlineStyle(ConventionElement) ConventionInlineStyle {
	return 0
}

func (unmatchedBlockConvention) ResolveBlock(ConventionBlock) BlockResolution {
	return BlockResolution{}
}

func (unmatchedBlockConvention) AncillaryClass(class string) bool {
	return baseMarkupConvention{}.AncillaryClass(class)
}

func TestExtractXHTMLV2FlushesAnUnmatchedStandaloneBlockEnd(t *testing.T) {
	document, err := extractXHTMLV2(xhtmlFile(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p class="x">Absatz</p><p>Zweiter</p></body></html>`), unmatchedBlockConvention{})
	require.NoError(t, err)
	assert.Equal(t, "Absatz\n\nZweiter", documentText(document.groups))
}

func TestMarkupConventionAncillaryClasses(t *testing.T) {
	ancillary := []string{
		"b2_Autor", "b2_Titel", "b2_Untertitel", "b2_Verlagszeile", //nolint:misspell // Reclam stylesheet class names
		"copyright", "copyright1",
		"b2_toc", "b2_toc1", "b2_tocx", "b2_tocxh",
		"b1_noindent1", "b1_noindent2", "b2_noindent1", "b2_noindent2",
	}
	want := make(map[string]bool, len(ancillary))
	for _, class := range ancillary {
		want[class] = true
	}

	t.Run("the Reclam convention marks exactly the fourteen ancillary classes", func(t *testing.T) {
		convention := reclamMarkupConvention{}
		for class := range reclamParagraphClasses {
			assert.Equal(t, want[class], convention.AncillaryClass(class), class)
		}
		for _, class := range ancillary {
			assert.True(t, convention.AncillaryClass(class), class)
		}
		for _, class := range []string{"", "unbekannt", "b1_noindenthanging", "b1_noindenthangingt", "b2_h3y", "b2_poemright", "b2_poemrightp", "b1_poem", "b1_poemrs", "b1_Teil1"} {
			assert.False(t, convention.AncillaryClass(class), class)
		}
	})

	t.Run("the base convention marks no class ancillary", func(t *testing.T) {
		convention := baseMarkupConvention{}
		for class := range reclamParagraphClasses {
			assert.False(t, convention.AncillaryClass(class), class)
		}
		for _, class := range append(append([]string{}, ancillary...), "", "unbekannt") {
			assert.False(t, convention.AncillaryClass(class), class)
		}
	})
}

func TestReclamConventionClassDecisions(t *testing.T) {
	for class, kind := range reclamParagraphClasses {
		t.Run(class, func(t *testing.T) {
			convention := reclamMarkupConvention{}
			element := ConventionElement{Tag: "p", Classes: []string{class}}
			switch kind {
			case reclamApparatusClass:
				require.True(t, convention.Apparatus(element))
				decision, ok := convention.Block(element)
				require.True(t, ok)
				assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
			case reclamVerseLineClass:
				require.False(t, convention.Apparatus(element))
				decision, ok := convention.Block(element)
				require.True(t, ok)
				assert.Equal(t, BoundaryLineContinuation, decision.Boundary)
			case reclamGroupStartVerseClass:
				require.False(t, convention.Apparatus(element))
				decision, ok := convention.Block(element)
				require.True(t, ok)
				assert.Equal(t, BoundaryGroupStart, decision.Boundary)
			case reclamSeparateGroupClass:
				require.False(t, convention.Apparatus(element))
				decision, ok := convention.Block(element)
				require.True(t, ok)
				assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
				assert.Empty(t, decision.Role)
			case reclamDirectionParagraphClass:
				require.False(t, convention.Apparatus(element))
				decision, ok := convention.Block(element)
				require.True(t, ok)
				assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
				assert.Equal(t, domain.SourceStructureRoleDirection, decision.Role)
			default:
				t.Fatalf("class %q has no declared decision", class)
			}
			assert.Empty(t, convention.Inline(ConventionElement{Tag: "span"}))
		})
	}

	t.Run("unclassed wrapper is transparent", func(t *testing.T) {
		decision, ok := reclamMarkupConvention{}.Block(ConventionElement{Tag: "div"})
		require.True(t, ok)
		assert.Equal(t, BoundaryTransparent, decision.Boundary)
	})

	t.Run("classed div is a separate group boundary", func(t *testing.T) {
		decision, ok := reclamMarkupConvention{}.Block(ConventionElement{Tag: "div", Classes: []string{"b1_poemt"}})
		require.True(t, ok)
		assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
	})

	t.Run("an apparatus class on a non-paragraph element is not dropped", func(t *testing.T) {
		convention := reclamMarkupConvention{}
		element := ConventionElement{Tag: "div", Classes: []string{"b1_poemrs"}}
		require.False(t, convention.Apparatus(element))
		decision, ok := convention.Block(element)
		require.True(t, ok)
		assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
	})

	t.Run("other block elements and headings are separate groups", func(t *testing.T) {
		for _, tag := range []string{"h1", "h2", "h3", "blockquote", "li"} {
			decision, ok := reclamMarkupConvention{}.Block(ConventionElement{Tag: tag})
			require.True(t, ok, tag)
			assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary, tag)
		}
	})

	t.Run("base skipped elements and non-block inline elements", func(t *testing.T) {
		convention := reclamMarkupConvention{}
		for _, tag := range []string{"script", "style", "nav", "head"} {
			assert.True(t, convention.Apparatus(ConventionElement{Tag: tag}), tag)
		}
		for _, tag := range []string{"span", "em", "small", "body"} {
			assert.False(t, convention.Apparatus(ConventionElement{Tag: tag}), tag)
			_, ok := convention.Block(ConventionElement{Tag: tag})
			assert.False(t, ok, tag)
			assert.Empty(t, convention.Inline(ConventionElement{Tag: tag}), tag)
		}
		assert.Equal(t, ConventionStyleItalic, convention.InlineStyle(ConventionElement{Tag: "em"}))
		assert.Equal(t, ConventionStyleSmallCaps, convention.InlineStyle(ConventionElement{Tag: "small"}))
		assert.Equal(t, ConventionInlineStyle(0), convention.InlineStyle(ConventionElement{Tag: "span"}))
	})

	t.Run("an unclassed or unknown paragraph is not in the vocabulary", func(t *testing.T) {
		convention := reclamMarkupConvention{}
		for _, classes := range [][]string{nil, {"unbekannt"}, {"b1_poem", "b1_poemrs"}} {
			element := ConventionElement{Tag: "p", Classes: classes}
			kind, known := reclamParagraphKind(classes)
			assert.False(t, known, classes)
			assert.Equal(t, reclamClassKind(0), kind, classes)
			assert.False(t, convention.Apparatus(element), classes)
			decision, ok := convention.Block(element)
			require.True(t, ok)
			assert.Equal(t, BoundaryStandaloneGroup, decision.Boundary)
		}
	})
}
