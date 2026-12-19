package epub

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func unitRoleSpans(structure domain.SnapshotStructure, unit ExtractedUnit) []domain.UnitRoleSpan {
	var spans []domain.UnitRoleSpan
	for _, span := range structure.RoleSpans {
		if span.UnitID == unit.ID {
			spans = append(spans, span)
		}
	}
	return spans
}

func TestReclamConventionDirections(t *testing.T) {
	t.Run("a mid-line direction is only the parenthesised passage", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Ein Vers. <em>(Ab.)</em></p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "Ein Vers. (Ab.)", unit.Text)
		span := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ab.)")
		assert.Equal(t, "(Ab.)", unitSpanText(unit, span))
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("italic emphasis without parentheses carries no role", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">im <em>Anfang</em> war das Wort</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "im Anfang war das Wort", unit.Text)
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
	})

	t.Run("a parenthesis not set in italics carries no role", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Ein <em>Wort</em> (kein Hinweis)</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "Ein Wort (kein Hinweis)", unit.Text)
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
	})

	t.Run("a direction in a block flushed by a blank line keeps its span", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem1"><em>(Ein Zeichen erscheint.)</em><br/><br/>Rest</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"(Ein Zeichen erscheint.)", "Rest"}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ein Zeichen erscheint.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
	})

	t.Run("a standalone direction is its own line group and one direction span", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1"><span><em>(Ein Zeichen erscheint.)</em></span></p>
			<p class="b1_poem1">Zweiter Vers</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erster Vers",
			"(Ein Zeichen erscheint.)",
			"Zweiter Vers",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ein Zeichen erscheint.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a standalone direction kept after a verse line with a direction keeps both span sets", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Erster Vers. <em>(Ab.)</em></p>
			<p class="b1_poem1"><em>(Er tritt ein.)</em></p>
			<p class="b1_poem1">Zweiter Vers</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erster Vers. (Ab.)",
			"(Er tritt ein.)",
			"Zweiter Vers",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ab.)")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Er tritt ein.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)
	})

	t.Run("a standalone direction opening a document is its own group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem1"><em>(Er tritt ein.)</em></p>
			<p class="b1_poem1">Erster Vers</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"(Er tritt ein.)",
			"Erster Vers",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Er tritt ein.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
	})

	t.Run("a group-start standalone direction ends its group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1">Zweiter Vers</p>
			<p class="b1_poemt"><em>(Er geht ab.)</em></p>
			<p class="b1_poem1">Dritter Vers</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erster Vers\nZweiter Vers",
			"(Er geht ab.)",
			"Dritter Vers",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Er geht ab.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
	})

	t.Run("a parenthesis opening outside italics with small-caps names is one direction and no speaker", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">(<small>HELENA</small> <em>und</em> <small>CHOR</small> <em>treten ein</em>).</p>
			<p class="b1_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "(HELENA und CHOR treten ein).", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(HELENA und CHOR treten ein)")
		spans := unitRoleSpans(extraction.Structure, unit)
		require.Len(t, spans, 1)
		assert.Equal(t, domain.SourceStructureRoleDirection, spans[0].Role)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a whole-part direction extracts as one group with one direction span", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_Teil1"><span><small>FAUST.</small> MEPHISTOPHELES.</span></p>
			<p class="b2_Teil2"><span>GRETCHEN am Spinnrade allein.</span></p>
			<p class="b2_poemrs">1</p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"FAUST. MEPHISTOPHELES.", "GRETCHEN am Spinnrade allein."}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "FAUST. MEPHISTOPHELES.")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "GRETCHEN am Spinnrade allein.")
		for _, span := range unitRoleSpans(extraction.Structure, unit) {
			assert.NotEqual(t, domain.SourceStructureRoleSpeaker, span.Role)
		}
	})
}

func TestReclamConventionMultiLineDirections(t *testing.T) {
	t.Run("a label whose nested direction spans two verse paragraphs starts a group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt"><span>Vorige Rede</span></p>
			<p class="b1_poem"><span><small>DIE WACHE</small> <em>(welche lange</em></span></p>
			<p class="b1_poem1"><span><em>beraten hat)</em>.</span></p>
			<p class="b1_poem1"><span>Nun folgt der Auftrag.</span></p>
			<p class="b1_poemrs"><span>1</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Vorige Rede",
			"DIE WACHE (welche lange\nberaten hat).\nNun folgt der Auftrag.",
		}, strings.Split(unit.Text, "\n\n"))
		speaker := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "DIE WACHE (welche lange\nberaten hat).")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(welche lange\nberaten hat)")
		assert.LessOrEqual(t, speaker.StartOffset, direction.StartOffset)
		assert.GreaterOrEqual(t, speaker.EndOffset, direction.EndOffset)
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a standalone direction spanning two verse paragraphs is its own group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b2_poemt"><span>Erste Rede</span></p>
			<p class="b2_poem"><span>Erster Vers</span></p>
			<p class="b2_poem"><span><em>(Es donnert</em></span></p>
			<p class="b2_poem"><span><em>sehr laut.)</em></span></p>
			<p class="b2_poem"><span>Zweiter Vers</span></p>
			<p class="b2_poemrs"><span>2</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erste Rede\nErster Vers",
			"(Es donnert\nsehr laut.)",
			"Zweiter Vers",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Es donnert\nsehr laut.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a direction spanning three lines resolves across paragraph breaks and a br", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{
				name: "two paragraph boundaries",
				body: `
					<p class="b1_poemt">Rede davor</p>
					<p class="b1_poem1"><em>(Erste Zeile</em></p>
					<p class="b1_poem1"><em>zweite Zeile</em></p>
					<p class="b1_poem1"><em>dritte Zeile.)</em></p>
					<p class="b1_poem1">Rede danach</p>
					<p class="b1_poemrs">1</p>`,
			},
			{
				name: "a paragraph boundary and a br",
				body: `
					<p class="b1_poemt">Rede davor</p>
					<p class="b1_poem1"><em>(Erste Zeile</em><br/><em>zweite Zeile</em></p>
					<p class="b1_poem1"><em>dritte Zeile.)</em></p>
					<p class="b1_poem1">Rede danach</p>
					<p class="b1_poemrs">2</p>`,
			},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				extraction := extractReclamBody(t, tt.body)
				require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
				unit := unitByManifest(t, extraction.Book, "doc")
				assert.Equal(t, []string{
					"Rede davor",
					"(Erste Zeile\nzweite Zeile\ndritte Zeile.)",
					"Rede danach",
				}, strings.Split(unit.Text, "\n\n"))
				findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Erste Zeile\nzweite Zeile\ndritte Zeile.)")
				require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
				require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
			})
		}
	})

	t.Run("an unclosed parenthesis gives no role and later lines keep their roles and groups", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poemt">Zweiter Vers</p>
			<p class="b1_poem1"><em>(Kurz.)</em></p>
			<p class="b1_poem1"><span><small>NEUE</small>.</span></p>
			<p class="b1_poemrs"><span>3</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erster Vers\n(Offen",
			"Zweiter Vers",
			"(Kurz.)",
			"NEUE.",
		}, strings.Split(unit.Text, "\n\n"))
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Kurz.)")
		assert.Equal(t, runeOffset(t, unit.Text, "(Kurz.)"), direction.StartOffset)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "NEUE.")
		for _, span := range unitRoleSpans(extraction.Structure, unit) {
			assert.NotEqual(t, "(Offen", unitSpanText(unit, span))
		}
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed parenthesis at the end of the document keeps following line roles and groups", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemrs"><span>4</span></p>
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poem1"><em>(Kurz.)</em></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Anfang\n(Offen",
			"(Kurz.)",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Kurz.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed parenthesis before a standalone direction does not swallow it or its following line", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poem1"><em>(Kurz.)</em></p>
			<p class="b1_poem1"><em>Vers)</em></p>
			<p class="b1_poemrs"><span>7</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Anfang\n(Offen",
			"(Kurz.)",
			"Vers)",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Kurz.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed parenthesis before a label does not swallow the label or its following line", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poem1"><span><small>FIGUR</small>.</span></p>
			<p class="b1_poem1"><em>Weiter)</em></p>
			<p class="b1_poemrs"><span>8</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Anfang\n(Offen",
			"FIGUR.\nWeiter)",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "FIGUR.")
		for _, span := range unitRoleSpans(extraction.Structure, unit) {
			assert.NotEqual(t, domain.SourceStructureRoleDirection, span.Role)
		}
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a complete direction followed by an unclosed opening keeps its role", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Kurz.) (Offen</em></p>
			<p class="b1_poem1"><em>Weiter</em></p>
			<p class="b1_poemrs"><span>9</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, "Anfang\n(Kurz.) (Offen\nWeiter", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Kurz.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a mid-line direction spanning two lines stays in its verse group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Ein Vers <em>(beginnt</em></p>
			<p class="b1_poem1"><em>und endet.)</em> Weiter</p>
			<p class="b1_poemrs"><span>10</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "Ein Vers (beginnt\nund endet.) Weiter", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(beginnt\nund endet.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a standalone direction spanning two lines from a group-start verse is its own group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt"><em>(Es donnert</em></p>
			<p class="b1_poem1"><em>sehr laut.)</em></p>
			<p class="b1_poem1">Danach</p>
			<p class="b1_poemrs"><span>11</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"(Es donnert\nsehr laut.)", "Danach"}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Es donnert\nsehr laut.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a passage closed before a blank line inside a later block resolves at the group end", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Erster Vers</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_poem1"><em>Ende)</em><br/><br/>Rest</p>
			<p class="b1_poemrs"><span>12</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erster Vers",
			"(Offen\nEnde)",
			"Rest",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Offen\nEnde)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed direction after a leading standalone passage keeps both groups", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemrs"><span>13</span></p>
			<p class="b1_poem1"><em>(Ab.) (</em></p>
			<p class="b1_poem1"><em>Offen</em></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"(Ab.) (", "Offen"}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ab.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a trailing standalone direction with an unclosed opening resolves at the end", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemrs"><span>14</span></p>
			<p class="b1_poem1"><em>(Ab.) (</em></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "(Ab.) (", unit.Text)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ab.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a label with an unclosed opening after preceding verse starts a group at the end", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Vorige Rede</p>
			<p class="b1_poem1"><span><small>FIGUR</small>. Text <em>(offen</em></span></p>
			<p class="b1_poem1"><span>Ende</span></p>
			<p class="b1_poemrs"><span>15</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Vorige Rede",
			"FIGUR. Text (offen\nEnde",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "FIGUR.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed passage after preceding verse keeps a leading standalone direction", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Ab.) (</em></p>
			<p class="b1_poem1"><em>Offen</em></p>
			<p class="b1_poemrs"><span>16</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"Anfang", "(Ab.) (", "Offen"}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(Ab.)")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed parenthesis closed by a standalone block gives no role and the next group resolves", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt">Anfang</p>
			<p class="b1_poem1"><em>(Offen</em></p>
			<p class="b1_Teil1">Auftritt</p>
			<p class="b1_poemt"><span><small>FIGUR</small>.</span></p>
			<p class="b1_poemrs"><span>5</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Anfang\n(Offen",
			"Auftritt",
			"FIGUR.",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "FIGUR.")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "Auftritt")
		assert.Equal(t, runeOffset(t, unit.Text, "Auftritt"), direction.StartOffset)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a closing parenthesis in a later group never pairs with an earlier opening", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt"><em>(Erste</em></p>
			<p class="b1_poemt"><em>Zweite)</em></p>
			<p class="b1_poemrs"><span>6</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{"(Erste", "Zweite)"}, strings.Split(unit.Text, "\n\n"))
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})
}
