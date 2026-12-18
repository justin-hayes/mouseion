package epub

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runeOffset(t *testing.T, text, substring string) uint64 {
	t.Helper()
	index := strings.Index(text, substring)
	require.NotEqual(t, -1, index, "substring %q not in %q", substring, text)
	offset, err := checked.Uint64FromInt(len([]rune(text[:index])))
	require.NoError(t, err)
	return offset
}

func TestReclamConventionSpeakerLabels(t *testing.T) {
	t.Run("a plain label opens a line group and leaves the verse on the same line", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt"><span>Vorige Rede</span></p>
			<p class="b1_poem"><span><small>DIREKTOR</small>. Ihr beiden, die ihr mir so oft,</span></p>
			<p class="b1_poem1"><span>In Not und Trübsal beigestanden,</span></p>
			<p class="b1_poemrs"><span>35</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Vorige Rede",
			"DIREKTOR. Ihr beiden, die ihr mir so oft,\nIn Not und Trübsal beigestanden,",
		}, strings.Split(unit.Text, "\n\n"))
		assert.NotContains(t, unit.Text, "35")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "DIREKTOR.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a label with a parenthesised italic direction records the nested direction and attributes the following line", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poemt"><span>Vorige Rede</span></p>
			<p class="b1_poem"><span><small>VALENTIN</small> <em>(tritt vor)</em>. Wen lockst du hier?</span></p>
			<p class="b1_poem1"><span>Zum Teufel erst das Instrument!</span></p>
			<p class="b1_poemrs"><span>1</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Vorige Rede",
			"VALENTIN (tritt vor). Wen lockst du hier?\nZum Teufel erst das Instrument!",
		}, strings.Split(unit.Text, "\n\n"))
		speaker := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "VALENTIN (tritt vor).")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(tritt vor)")
		assert.LessOrEqual(t, speaker.StartOffset, direction.StartOffset)
		assert.GreaterOrEqual(t, speaker.EndOffset, direction.EndOffset)
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)

		start := runeOffset(t, unit.Text, "Zum Teufel erst das Instrument!")
		end := start + uint64(len([]rune("Zum Teufel erst das Instrument!")))
		assert.Equal(t, domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: "VALENTIN"},
			extraction.Structure.AttributionAt(unit, start, end))
		assert.Equal(t, domain.SourceAttribution{Kind: domain.AttributionStageDirection},
			extraction.Structure.AttributionAt(unit, direction.StartOffset, direction.EndOffset))
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a bracketed label and a label with column spacing are recognised", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span>Erste Zeile</span></p>
			<p class="b1_poem"><span>[<small>ENGEL</small> <em>(indessen entschwebend)</em>.</span></p>
			<p class="b1_poem1"><span>Fortan</span></p>
			<p class="b1_poem"><span><small>ARIEL</small>.       Horchet!</span></p>
			<p class="b1_poemrs"><span>2</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erste Zeile",
			"[ENGEL (indessen entschwebend).\nFortan",
			"ARIEL. Horchet!",
		}, strings.Split(unit.Text, "\n\n"))
		bracketLabel := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "[ENGEL (indessen entschwebend).")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(indessen entschwebend)")
		assert.LessOrEqual(t, bracketLabel.StartOffset, direction.StartOffset)
		assert.GreaterOrEqual(t, bracketLabel.EndOffset, direction.EndOffset)
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "ARIEL.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 3)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a label alone on its line keeps the following verse line in the same group", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>MARGARETE</small>.</span></p>
			<p class="b1_poem1"><span>Nun sag, wie hast du’s mit der Religion?</span></p>
			<p class="b1_poemrs"><span>3</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"MARGARETE.\nNun sag, wie hast du’s mit der Religion?",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "MARGARETE.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 1)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("small caps anywhere other than a paragraph opening are never a label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span>Ein Satz mit <small>Namen</small>. Weiter.</span></p>
			<p class="b1_poemrs"><span>4</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "Ein Satz mit Namen. Weiter.", unit.Text)
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
	})

	t.Run("a small-caps opening without a closing period is not a label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>OFFEN</small> Weiter</span></p>
			<p class="b1_poemrs"><span>5</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "OFFEN Weiter", unit.Text)
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
	})

	t.Run("an unclosed, non-closing or broken parenthesised passage after the name is not a label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>OFFEN</small> <em>(ohne Schluss</em> Weiter</span></p>
			<p class="b1_poem"><span><small>KUERZEL</small> (<em>Hinweis</em>) Weiter</span></p>
			<p class="b1_poem"><span><small>ZEILENBRUCH</small> <em>(erste<br/>zweite</em>). Weiter</span></p>
			<p class="b1_poem"><span>[</span></p>
			<p class="b1_poemrs"><span>6</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Empty(t, speakerRoleSpans(extraction.Structure, unit))
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})
}

func speakerRoleSpans(structure domain.SnapshotStructure, unit ExtractedUnit) []domain.UnitRoleSpan {
	var spans []domain.UnitRoleSpan
	for _, span := range unitRoleSpans(structure, unit) {
		if span.Role == domain.SourceStructureRoleSpeaker {
			spans = append(spans, span)
		}
	}
	return spans
}
