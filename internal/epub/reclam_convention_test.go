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
		assert.Equal(t, MarkupConventionIdentity{Identity: "reclam", Version: 1}, extraction.MatchedConvention)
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

func TestExtractXHTMLV2FlushesAnUnmatchedStandaloneBlockEnd(t *testing.T) {
	document, err := extractXHTMLV2(xhtmlFile(t, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p class="x">Absatz</p><p>Zweiter</p></body></html>`), unmatchedBlockConvention{})
	require.NoError(t, err)
	assert.Equal(t, "Absatz\n\nZweiter", documentText(document.groups))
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
