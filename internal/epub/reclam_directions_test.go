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
