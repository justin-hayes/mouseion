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

	t.Run("joined small-caps names with connector words and commas form one label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span>Erste Zeile</span></p>
			<p class="b1_poem"><span><small>HELENA</small> und <small>FAUST</small>. Gemeinsam weiter.</span></p>
			<p class="b1_poem"><span><small>HELENA, FAUST</small> und <small>CHOR</small>. Alle zusammen.</span></p>
			<p class="b1_poem"><span><small>ERSTE,</small> sonst <small>ZWEITE</small> genannt.</span></p>
			<p class="b1_poemrs"><span>7</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Erste Zeile",
			"HELENA und FAUST. Gemeinsam weiter.",
			"HELENA, FAUST und CHOR. Alle zusammen.",
			"ERSTE, sonst ZWEITE genannt.",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "HELENA und FAUST.")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "HELENA, FAUST und CHOR.")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "ERSTE, sonst ZWEITE genannt.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 3)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("joined names allow a trailing parenthesised direction", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>MEPHISTOPHELES</small> und <small>DIE DREIE</small> <em>(unten)</em>. Weiter im Text.</span></p>
			<p class="b1_poemrs"><span>8</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		speaker := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "MEPHISTOPHELES und DIE DREIE (unten).")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(unten)")
		assert.LessOrEqual(t, speaker.StartOffset, direction.StartOffset)
		assert.GreaterOrEqual(t, speaker.EndOffset, direction.EndOffset)
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("numbered chorus leaders include the numeral before the closing period", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span>Einleitung</span></p>
			<p class="b1_poem"><span><small>CHORETIDE</small> 1. Erster Ruf.</span></p>
			<p class="b1_poem"><span><small>CHORETIDE</small> 2. Zweiter Ruf.</span></p>
			<p class="b1_poemrs"><span>9</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"Einleitung",
			"CHORETIDE 1. Erster Ruf.",
			"CHORETIDE 2. Zweiter Ruf.",
		}, strings.Split(unit.Text, "\n\n"))
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "CHORETIDE 1.")
		findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "CHORETIDE 2.")
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a period inside the closing parenthesis ends the label at that parenthesis", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>PHORKYAS</small> <em>(zu mir.)</em></span></p>
			<p class="b1_poem1"><span>Folgender Vers.</span></p>
			<p class="b1_poemrs"><span>10</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Equal(t, []string{
			"PHORKYAS (zu mir.)\nFolgender Vers.",
		}, strings.Split(unit.Text, "\n\n"))
		speaker := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleSpeaker, "PHORKYAS (zu mir.)")
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(zu mir.)")
		assert.LessOrEqual(t, speaker.StartOffset, direction.StartOffset)
		assert.GreaterOrEqual(t, speaker.EndOffset, direction.EndOffset)
		require.Len(t, unitRoleSpans(extraction.Structure, unit), 2)
		start := runeOffset(t, unit.Text, "Folgender Vers.")
		end := start + uint64(len([]rune("Folgender Vers.")))
		assert.Equal(t, domain.SourceAttribution{Kind: domain.AttributionSpeaker, Speaker: "PHORKYAS"},
			extraction.Structure.AttributionAt(unit, start, end))
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("a small-caps opening without a closing period or ending in exclamation is not a label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>FAUST</small> Komm, schnell, die Nacht ist da.</span></p>
			<p class="b1_poem"><span><small>ALL-ALLE!</small> Auf, auf, ihr alle!</span></p>
			<p class="b1_poemrs"><span>11</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		assert.Empty(t, speakerRoleSpans(extraction.Structure, unit))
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

	t.Run("a non-italic parenthesised passage is not a nested direction or part of a label", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>DIREKTOR</small> (kein Hinweis). Ihr beiden.</span></p>
			<p class="b1_poem1"><span>Folgender Vers.</span></p>
			<p class="b1_poemrs"><span>12</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		require.Equal(t, "DIREKTOR (kein Hinweis). Ihr beiden.\nFolgender Vers.", unit.Text)
		assert.Empty(t, unitRoleSpans(extraction.Structure, unit))
		require.NoError(t, extraction.Structure.Validate(domain.ExtractedUnitsSchemaVersionV2, extraction.Book.ExtractedUnits.Units))
	})

	t.Run("an unclosed or non-closing parenthesised passage after the name is not a label, but a line-broken direction is", func(t *testing.T) {
		extraction := extractReclamBody(t, `
			<p class="b1_poem"><span><small>OFFEN</small> <em>(ohne Schluss</em> Weiter</span></p>
			<p class="b1_poem"><span><small>KUERZEL</small> (<em>Hinweis</em>) Weiter</span></p>
			<p class="b1_poem"><span><small>ZEILENBRUCH</small> <em>(erste<br/>zweite</em>). Weiter</span></p>
			<p class="b1_poem"><span>[</span></p>
			<p class="b1_poemrs"><span>6</span></p>`)
		require.Equal(t, reclamConventionIdentity, extraction.MatchedConvention)
		unit := unitByManifest(t, extraction.Book, "doc")
		speakers := speakerRoleSpans(extraction.Structure, unit)
		require.Len(t, speakers, 1)
		assert.Equal(t, "ZEILENBRUCH (erste\nzweite).", unitSpanText(unit, speakers[0]))
		direction := findSpan(t, extraction.Structure, unit, domain.SourceStructureRoleDirection, "(erste\nzweite)")
		assert.GreaterOrEqual(t, direction.StartOffset, speakers[0].StartOffset)
		assert.LessOrEqual(t, direction.EndOffset, speakers[0].EndOffset)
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
