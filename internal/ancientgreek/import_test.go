package ancientgreek

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/classical"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testDefinition is the synthetic fixture's reviewed Reading-unit definition.
// It mirrors the shipped Anabasis Book 1 key and citation range without
// compiling the retired production definition into the binary.
func testDefinition() domain.ReadingUnitDefinition {
	return domain.ReadingUnitDefinition{
		Key:                   "xenophon-anabasis-1",
		Language:              Language,
		WorkTitle:             "Anabasis",
		WorkAuthor:            "Xenophon",
		EditionLabel:          "Marchant 1904",
		CitationStart:         "1.1.1",
		CitationEnd:           "1.10.19",
		SourceFileName:        "tlg0032.tlg006.perseus-grc2_oga020_src.conllu",
		SourceFileSize:        7438037,
		SourceFileSHA256:      "c51bba2df6e80e2eb8dd2543d00cf6d6e6b8c65cc9ed03c7d27176fed063eb61",
		InterpretationVersion: "oga-agdt-upos/5",
	}
}

// fixtureDefinition pins the fixture file's exact size and digest.
func fixtureDefinition(t *testing.T) domain.ReadingUnitDefinition {
	t.Helper()
	data := readFixture(t)
	definition := testDefinition()
	definition.SourceFileSize = int64(len(data))
	sum := sha256.Sum256(data)
	definition.SourceFileSHA256 = hex.EncodeToString(sum[:])
	return definition
}

func readFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	return data
}

// definitionForBytes pins arbitrary bytes, so a malformed or hostile input still
// passes the pin check and fails later for the intended reason.
func definitionForBytes(data []byte) domain.ReadingUnitDefinition {
	definition := testDefinition()
	definition.SourceFileSize = int64(len(data))
	sum := sha256.Sum256(data)
	definition.SourceFileSHA256 = hex.EncodeToString(sum[:])
	return definition
}

// cutFixture parses data and cuts the definition's Reading unit, the live
// preparation path.
func cutFixture(data []byte, definition domain.ReadingUnitDefinition) (PreparedUnit, error) {
	work, err := ParseOgaSource(data)
	if err != nil {
		return PreparedUnit{}, err
	}
	return work.CutUnit(definition)
}

func TestImportInterpretsFixture(t *testing.T) {
	unit, err := cutFixture(readFixture(t), fixtureDefinition(t))
	require.NoError(t, err)
	report := unit.Report

	assert.Equal(t, 2, report.Sentences)
	assert.Equal(t, 10, report.Tokens)
	assert.Equal(t, 1, report.EllipsisTokensSkipped)
	assert.Empty(t, report.Crossings)
	assert.Equal(t, 2, report.ProperNamesDerived)
	assert.Equal(t, 2, report.NumberedLemmaTypes)
	assert.Equal(t, 1, report.BareLemmasWithNumberedSibling)
	assert.Empty(t, report.UnmappedFeatureValues, "the perfect and the infinitive's Mood are mapped now")

	// The reconstruction drops the ellipsis token and the space before `·` and
	// `;`, and separates sentences with one newline.
	assert.Equal(t, "λέγει Κῦρος· καὶ λέγουσι;\nλέγει Κῦρος λέλυκε λύειν", unit.FullText)
	assert.Equal(t, SyntaxStateNativeAGDT, unit.SyntaxState)
	assert.Equal(t, NativeTagSchemeAGDT, unit.NativeTagScheme)
	assert.Equal(t, ImportAnalyzerName, unit.AnalyzerName)
	assert.Contains(t, unit.AnalyzerVersion, PosMappingVersion)
	assert.Contains(t, unit.ConfigIdentity, string(SyntaxStateNativeAGDT))
	assert.Equal(t, domain.ClassicalUnitID(testDefinition().Key), unit.UnitID)

	first := unit.Result.Sentences[0]
	require.Len(t, first.Tokens, 6)
	assert.Equal(t, "λέγω", first.Tokens[0].CanonicalLemma)
	assert.Equal(t, "morpheus:1", first.Tokens[0].LexicalDiscriminator)
	assert.Equal(t, "λέγω", first.Tokens[0].Headword)
	assert.Equal(t, "λέγει", first.Tokens[0].SearchKey)
	assert.Equal(t, "VERB", string(first.Tokens[0].UPOS))
	assert.Equal(t, "v3spia---", first.Tokens[0].NativeTag, "the source postag is the token's Native tag, verbatim")
	assert.Equal(t, "PROPN", string(first.Tokens[1].UPOS))
	assert.Equal(t, "n-s---mn-", first.Tokens[1].NativeTag)
	assert.Equal(t, "κῦροσ", first.Tokens[1].CanonicalLemma)
	assert.Equal(t, "κῦρος", first.Tokens[1].Headword)
	assert.Equal(t, "κῦροσ", first.Tokens[1].SearchKey, "the form search key lowercases and folds final sigma")
	assert.Equal(t, "PUNCT", string(first.Tokens[2].UPOS))
	assert.Equal(t, "CCONJ", string(first.Tokens[3].UPOS))
	assert.Equal(t, "morpheus:2", first.Tokens[4].LexicalDiscriminator)
	assert.Equal(t, "PUNCT", string(first.Tokens[5].UPOS))
	assert.Equal(t, "PRED", first.Tokens[0].Dependency)
	assert.Zero(t, first.Tokens[0].Head, "an AGDT root is its own head")
	assert.Equal(t, "SBJ", first.Tokens[1].Dependency)
	assert.Equal(t, uint32(0), first.Tokens[1].Head)

	second := unit.Result.Sentences[1]
	require.Len(t, second.Tokens, 4)
	assert.Equal(t, "λέγω", second.Tokens[0].CanonicalLemma)
	assert.Empty(t, second.Tokens[0].LexicalDiscriminator, "a bare sibling keeps no discriminator")
	assert.Equal(t, map[string]string{"Mood": "Ind", "VerbForm": "Fin", "Number": "Sing", "Person": "3", "Tense": "Pres", "Voice": "Act"}, second.Tokens[0].Morphology)
	assert.Equal(t, map[string]string{"Mood": "Ind", "VerbForm": "Fin", "Number": "Sing", "Person": "3", "Tense": "Past", "Aspect": "Perf", "Voice": "Act"}, second.Tokens[2].Morphology, "the perfect is Past with perfect aspect")
	assert.Equal(t, map[string]string{"Tense": "Pres", "VerbForm": "Inf", "Voice": "Act"}, second.Tokens[3].Morphology, "an infinitive carries VerbForm and no Mood")
}

func TestImportRefusesMalformedInput(t *testing.T) {
	cases := map[string]string{
		"short line":         "# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\n",
		"unknown comment":    "# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n# newdoc = x\n1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1\n",
		"missing citation":   "# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0\n",
		"short postag":       "# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tv\tv3spia--\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1\n",
		"line before header": "1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			data := []byte(content)
			_, err := cutFixture(data, definitionForBytes(data))
			assertImportCode(t, err, CodeMalformed)
		})
	}
}

func TestImportRefusesUnknownNativePOS(t *testing.T) {
	inRange := []byte("# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tz\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1\n")
	_, err := cutFixture(inRange, definitionForBytes(inRange))
	assertImportCode(t, err, CodeUnknownPOS)

	// An unknown native POS outside the imported citation range stops the
	// import too: the mapping never guesses, wherever the token sits.
	outOfRange := []byte("# source = Xenophon, Xen. Anab._2.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tz\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._2.1.1\n")
	_, err = cutFixture(outOfRange, definitionForBytes(outOfRange))
	assertImportCode(t, err, CodeUnknownPOS)
}

func TestImportAssignsACrossingSentenceToItsFirstTokensUnit(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.10.19",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.10.19",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._2.1.1",
		"",
	}, "\n"))
	unit, err := cutFixture(data, definitionForBytes(data))
	require.NoError(t, err)
	report := unit.Report
	assert.Equal(t, 1, report.Sentences)
	assert.Equal(t, 2, report.Tokens, "the whole crossing sentence belongs to the unit holding its first token")
	require.Len(t, report.Crossings, 1)
	assert.Equal(t, []string{"1.10.19", "2.1.1"}, report.Crossings[0].Citations)
	require.Len(t, unit.Result.Sentences, 1)
	assert.Equal(t, []string{"1.10.19", "2.1.1"}, unit.Result.Sentences[0].Citations)
}

func TestImportKeepsASentenceCrossingAConstituentBookBoundaryInTheWholeWorkUnit(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.10.19",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.10.19",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._2.1.1",
		"",
	}, "\n"))
	definition := definitionForBytes(data)
	definition.CitationStart, definition.CitationEnd = "1.10.19", "2.1.1"
	unit, err := cutFixture(data, definition)
	require.NoError(t, err, "a whole-work unit spans every book, so a boundary sentence is not refused")
	report := unit.Report
	assert.Equal(t, 1, report.Sentences)
	assert.Equal(t, 2, report.Tokens)
	assert.Empty(t, report.Crossings, "the sentence crosses no Reading unit boundary")
	require.Len(t, unit.Result.Sentences, 1)
	assert.Equal(t, []string{"1.10.19", "2.1.1"}, unit.Result.Sentences[0].Citations)
}

func TestImportSkipsASentenceWhoseFirstTokenIsOutsideTheUnit(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._2.1.1",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._2.1.1",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._1.10.19",
		"",
	}, "\n"))
	unit, err := cutFixture(data, definitionForBytes(data))
	require.NoError(t, err)
	report := unit.Report
	assert.Zero(t, report.Sentences)
	assert.Zero(t, report.Tokens)
	assert.Empty(t, report.Crossings)
	assert.Empty(t, unit.Result.Sentences)
}

func TestImportComputesProperNamesOverTheWholeWork(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.1",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1",
		"2\tχώρα\tχώρα\tn\tn-s---fn-\tCase=n|Gender=f|Number=s\t1\tSBJ\t_\tt_2|t_1|ref=Xen. Anab._1.1.1",
		"",
		"# source = Xenophon, Xen. Anab._2.1.1",
		"# text = x",
		"# sent_id = 2",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_3|0|ref=Xen. Anab._2.1.1",
		"2\tΧώρα\tχώρα\tn\tn-s---fn-\tCase=n|Gender=f|Number=s\t1\tSBJ\t_\tt_4|t_3|ref=Xen. Anab._2.1.1",
		"",
		"# source = Xenophon, Xen. Anab._2.1.2",
		"# text = x",
		"# sent_id = 3",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_5|0|ref=Xen. Anab._2.1.2",
		"2\tΧώρα\tχώρα\tn\tn-s---fn-\tCase=n|Gender=f|Number=s\t1\tSBJ\t_\tt_6|t_5|ref=Xen. Anab._2.1.2",
		"",
		"# source = Xenophon, Xen. Anab._2.1.3",
		"# text = x",
		"# sent_id = 4",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_7|0|ref=Xen. Anab._2.1.3",
		"2\tΧώρα\tχώρα\tn\tn-s---fn-\tCase=n|Gender=f|Number=s\t1\tSBJ\t_\tt_8|t_7|ref=Xen. Anab._2.1.3",
		"",
	}, "\n"))
	unit, err := cutFixture(data, definitionForBytes(data))
	require.NoError(t, err)
	require.Len(t, unit.Result.Sentences, 1, "only the Book 1 sentence is imported")
	assert.Equal(t, "PROPN", string(unit.Result.Sentences[0].Tokens[1].UPOS), "the whole-work capitalization makes the in-range noun a proper name")
}

func TestImportAcceptsRepeatedIdenticalSourceHeaders(t *testing.T) {
	source := "# source = Xenophon, Xen. Anab._1.1.1"
	dataLine := "1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1"
	for name, lines := range map[string][]string{
		"before text":   {source, source, "# text = x", "# sent_id = 1", dataLine, ""},
		"after sent_id": {source, "# text = x", "# sent_id = 1", source, dataLine, ""},
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(strings.Join(lines, "\n"))
			unit, err := cutFixture(data, definitionForBytes(data))
			require.NoError(t, err)
			report := unit.Report
			assert.Equal(t, 1, report.Sentences)
			assert.Equal(t, 1, report.Tokens)
		})
	}
}

func TestImportRefusesARepeatedSourceHeaderThatDiffers(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.1",
		"# source = Xenophon, Xen. Anab._1.1.2",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1",
		"",
	}, "\n"))
	_, err := cutFixture(data, definitionForBytes(data))
	assertImportCode(t, err, CodeMalformed)
}

func TestImportKeepsXTokensAndMapsThemToX(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.1",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1",
		"2\t1\t1\tx\tx--------\t_\t1\tATR\t_\tt_2|t_1|ref=Xen. Anab._1.1.1",
		"",
	}, "\n"))
	unit, err := cutFixture(data, definitionForBytes(data))
	require.NoError(t, err)
	report := unit.Report
	assert.Equal(t, 1, report.Sentences)
	assert.Equal(t, 2, report.Tokens)
	assert.Zero(t, report.EllipsisTokensSkipped, "x is a real token, not an ellipsis")
	require.Len(t, unit.Result.Sentences, 1)
	tokens := unit.Result.Sentences[0].Tokens
	require.Len(t, tokens, 2)
	assert.Equal(t, "1", tokens[1].Surface)
	assert.Equal(t, "X", string(tokens[1].UPOS))
	assert.Equal(t, "λέγει 1", unit.Result.Sentences[0].Text)
}

func TestCheckUnitCoverageAssignsCrossingSentencesAndReportsThem(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.9",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.9",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._1.2.1",
		"",
		"# source = Xenophon, Xen. Anab._1.2.2",
		"# text = x",
		"# sent_id = 2",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_3|0|ref=Xen. Anab._1.2.2",
		"",
	}, "\n"))
	report, err := mustManifestSource(t, data).CheckUnitCoverage([]UnitRange{
		{Key: "one", Start: "1.1.1", End: "1.1.9"},
		{Key: "two", Start: "1.2.1", End: "1.2.9"},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, report.Sentences)
	require.Len(t, report.Crossings, 1)
	assert.Equal(t, "one", report.Crossings[0].UnitKey)
	assert.Equal(t, []string{"1.1.9", "1.2.1"}, report.Crossings[0].Citations)
}

func TestCheckUnitCoverageRefusesUnassignedAndAmbiguousSentences(t *testing.T) {
	data := func(citation string) []byte {
		return []byte(strings.Join([]string{
			"# source = Xenophon, Xen. Anab._" + citation,
			"# text = x",
			"# sent_id = 1",
			"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._" + citation,
			"",
		}, "\n"))
	}
	units := []UnitRange{{Key: "one", Start: "1.1.1", End: "1.1.9"}}
	overlapping := []UnitRange{
		{Key: "one", Start: "1.1.1", End: "1.1.9"},
		{Key: "two", Start: "1.1.5", End: "1.2.1"},
	}
	for name, test := range map[string]struct {
		citation string
		units    []UnitRange
		code     domain.BookPreparationCode
	}{
		"unassigned": {citation: "1.3.1", units: units, code: CodeSentenceUnassigned},
		"ambiguous":  {citation: "1.1.5", units: overlapping, code: CodeSentenceAmbiguous},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := mustManifestSource(t, data(test.citation)).CheckUnitCoverage(test.units)
			assertImportCode(t, err, test.code)
		})
	}
}

func TestImportRejectsUnrecoverableHeaders(t *testing.T) {
	cases := map[string]string{ //nolint:gosec // synthetic CoNLL-U lines are not credentials.
		"source without citation": "# source = Xenophon\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.1.1\n",
		"token without reference": "# source = Xenophon, Xen. Anab._1.1.1\n# text = x\n# sent_id = 1\n1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tref=Xen. Anab._1.1.1\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			data := []byte(content)
			_, err := cutFixture(data, definitionForBytes(data))
			assertImportCode(t, err, CodeMalformed)
		})
	}
}

func TestGreekSpaceBetween(t *testing.T) {
	preceding := sourceToken{surface: "λέγει"}
	t.Run("no space before a closing mark or Greek punctuation", func(t *testing.T) {
		for _, surface := range []string{",", ".", ";", "\u00b7", "\u037e", "\u0387", ")", "]", "’", "”"} {
			require.False(t, greekDialect.spaceBetween(preceding, sourceToken{surface: surface}, unitSpacing{}), "no space before %q", surface)
		}
	})
	t.Run("space before a word or opening mark", func(t *testing.T) {
		for _, surface := range []string{"λέγει", "(", "[", "‘", "“"} {
			require.True(t, greekDialect.spaceBetween(preceding, sourceToken{surface: surface}, unitSpacing{}), "space before %q", surface)
		}
	})
	t.Run("no space after an opening mark", func(t *testing.T) {
		for _, opening := range []string{"(", "[", "‘", "“"} {
			require.False(t, greekDialect.spaceBetween(sourceToken{surface: opening}, sourceToken{surface: "λέγει"}, unitSpacing{}), "no space after %q", opening)
		}
	})
	t.Run("space after a closing mark", func(t *testing.T) {
		for _, closing := range []string{")", "]", "’", "”"} {
			require.True(t, greekDialect.spaceBetween(sourceToken{surface: closing}, sourceToken{surface: "λέγει"}, unitSpacing{}), "space after %q", closing)
		}
	})
	t.Run("no space after a crasis letter", func(t *testing.T) {
		for _, crasis := range []string{"τ", "κ"} {
			require.False(t, greekDialect.spaceBetween(sourceToken{surface: crasis}, sourceToken{surface: "ἆλλα"}, unitSpacing{}), "no space after crasis %q", crasis)
		}
	})
}

func TestImportJoinsGreekCrasisToTheFollowingWord(t *testing.T) {
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.1.1",
		"# text = x",
		"# sent_id = crasis-1",
		"1\tτ\tὁ\tl\tl-p---na-\t_\t0\tOBJ\t_\tt_1|0|ref=Xen. Anab._1.1.1",
		"2\tἆλλα\tἄλλος\ta\ta-p---na-\tCase=a|Degree=c|Gender=n|Number=p\t0\tOBJ\t_\tt_2|0|ref=Xen. Anab._1.1.1",
		"3\tκ\tκαί\td\td--------\t_\t0\tAuxY\t_\tt_3|0|ref=Xen. Anab._1.1.1",
		"4\tἂν\tἄν\tc\tc--------\t_\t0\tAuxC\t_\tt_4|0|ref=Xen. Anab._1.1.1",
		"",
		"# source = Xenophon, Xen. Anab._1.1.2",
		"# text = x",
		"# sent_id = crasis-2",
		"1\tλόγος\tλόγος\tn\tn-s---mn-\tCase=n|Gender=m|Number=s\t0\tPRED\t_\tt_5|0|ref=Xen. Anab._1.1.2",
		"2\tτ\tὁ\tl\tl-s---na-\t_\t0\tOBJ\t_\tt_6|0|ref=Xen. Anab._1.1.2",
		"",
		"# source = Xenophon, Xen. Anab._1.1.3",
		"# text = x",
		"# sent_id = crasis-3",
		"1\tλόγος\tλόγος\tn\tn-s---mn-\tCase=n|Gender=m|Number=s\t0\tPRED\t_\tt_7|0|ref=Xen. Anab._1.1.3",
		"2\tτ\tὁ\tl\tl-s---na-\t_\t0\tOBJ\t_\tt_8|0|ref=Xen. Anab._1.1.3",
		"3\t,\t,\tu\tu--------\t_\t0\tAuxG\t_\tt_9|0|ref=Xen. Anab._1.1.3",
		"",
	}, "\n"))
	unit, err := cutFixture(data, definitionForBytes(data))
	require.NoError(t, err)

	// The two crasis prefixes join their following word; a sentence-final τ has
	// nothing to join, so the newline stays a boundary, and the punctuation
	// keeps its ordinary spacing.
	t.Run("the crasis prefixes join the following word", func(t *testing.T) {
		require.Equal(t, "τἆλλα κἂν\nλόγος τ\nλόγος τ,", unit.FullText)
	})
	t.Run("the unit keeps its sentences and tokens", func(t *testing.T) {
		require.Equal(t, 3, unit.Report.Sentences)
		require.Equal(t, 9, unit.Report.Tokens)
	})
	t.Run("a crasis span ends where the following token begins", func(t *testing.T) {
		require.Len(t, unit.Result.Sentences, 3)
		first := unit.Result.Sentences[0]
		require.Len(t, first.Tokens, 4)
		require.Equal(t, first.Tokens[0].Location.EndOffset, first.Tokens[1].Location.StartOffset, "the τ span ends where the next token begins")
		require.Equal(t, first.Tokens[2].Location.EndOffset, first.Tokens[3].Location.StartOffset, "the κ span ends where the next token begins")
	})
	t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
		assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
			[]string{"τ", "ἆλλα", "κ", "ἂν", "λόγος", "τ", "λόγος", "τ", ","},
			[]string{"ὁ", "ἄλλος", "καί", "ἄν", "λόγος", "ὁ", "λόγος", "ὁ", ","})
	})
}

// assertTokenSurfacesLemmasAndSpans checks the printed tokens kept their
// ordinals, surfaces and source lemmas, and that each stored span covers
// exactly its surface in the rebuilt full text. wantSurfaces and wantLemmas are
// in token-ordinal order across the sentences.
func assertTokenSurfacesLemmasAndSpans(t *testing.T, fullText string, sentences []analyzer.Sentence, wantSurfaces, wantLemmas []string) {
	t.Helper()
	text := []rune(fullText)
	ordinal := 0
	for sentenceIndex, sentence := range sentences {
		for tokenIndex, token := range sentence.Tokens {
			require.Less(t, ordinal, len(wantSurfaces), "sentence %d has more tokens than expected", sentenceIndex)
			require.Equal(t, wantSurfaces[ordinal], token.Surface, "sentence %d, token ordinal %d", sentenceIndex, tokenIndex)
			require.Equal(t, wantLemmas[ordinal], token.RawLemma, "sentence %d, token ordinal %d", sentenceIndex, tokenIndex)
			start, end := token.Location.StartOffset, token.Location.EndOffset
			require.LessOrEqual(t, end, uint64(len(text)), "token span leaves the text")
			require.Equal(t, token.Surface, string(text[start:end]), "the span covers exactly the token surface")
			ordinal++
		}
	}
	require.Len(t, wantSurfaces, ordinal, "every printed token kept its ordinal")
}

func TestImportClosesUpBracketsAndCurlyQuotes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "oga-src-spacing.conllu"))
	require.NoError(t, err)
	definition := definitionForBytes(data)
	definition.CitationStart, definition.CitationEnd = "1.1.1", "2.1.1"
	unit, err := cutFixture(data, definition)
	require.NoError(t, err)

	t.Run("the unit keeps its sentences and tokens", func(t *testing.T) {
		require.Equal(t, 2, unit.Report.Sentences)
		require.Equal(t, 14, unit.Report.Tokens)
	})
	t.Run("brackets and curly quotes close up against their neighbours", func(t *testing.T) {
		require.Equal(t, "(ἀλλ’ ἔφη) ‘λόγος’\n[λόγος] “λόγος”", unit.FullText)
	})
	t.Run("each sentence keeps its own text", func(t *testing.T) {
		require.Len(t, unit.Result.Sentences, 2)
		require.Equal(t, "(ἀλλ’ ἔφη) ‘λόγος’", unit.Result.Sentences[0].Text)
		require.Equal(t, "[λόγος] “λόγος”", unit.Result.Sentences[1].Text)
	})
	t.Run("every token keeps its surface, lemma and span", func(t *testing.T) {
		assertTokenSurfacesLemmasAndSpans(t, unit.FullText, unit.Result.Sentences,
			[]string{"(", "ἀλλ", "’", "ἔφη", ")", "‘", "λόγος", "’", "[", "λόγος", "]", "“", "λόγος", "”"},
			[]string{"(", "ἀλλά", "’", "φημί", ")", "‘", "λόγος", "’", "[", "λόγος", "]", "“", "λόγος", "”"})
	})
}

func TestMeasureSpacingNumbersStraightQuotesAcrossTheUnit(t *testing.T) {
	included := []includedSentence{
		{sentence: sourceSentence{tokens: []sourceToken{
			{surface: "minime", pos: "d", ref: "t_1"},
			{surface: "'", pos: "u", ref: "t_2"},
			{surface: "-", pos: "-", ref: "t_3"}, // an ellipsis token is not printed
			{surface: "‘", pos: "u", ref: "t_4"}, // a curly quote is not a straight one
		}}},
		{sentence: sourceSentence{tokens: []sourceToken{
			{surface: "'", pos: "u", ref: "t_5"},
			{surface: "\"", pos: "u", ref: "t_6"},
		}}},
	}
	spacing := measureSpacing(included)
	t.Run("only the straight quote characters are counted", func(t *testing.T) {
		require.Len(t, spacing.quoteTotals, 2)
		require.Equal(t, 2, spacing.quoteTotals['\''])
		require.Equal(t, 1, spacing.quoteTotals['"'])
	})
	t.Run("ordinals index the sentence's tokens, skipping ellipses and curly quotes", func(t *testing.T) {
		require.Len(t, spacing.quoteOrdinals, 2)
		require.Equal(t, []int{0, 1, 0, 0}, spacing.quoteOrdinals[0])
	})
	t.Run("the ordinal counts across the whole unit and each character is numbered separately", func(t *testing.T) {
		require.Len(t, spacing.quoteOrdinals, 2)
		require.Equal(t, []int{2, 1}, spacing.quoteOrdinals[1])
	})
}

func TestMeasureSpacingNumbersQuotesIndependentlyOfTokenReferences(t *testing.T) {
	// The same reference twice must not collide: numbering is positional, so a
	// source whose references repeat still pairs each quote by its place in the
	// unit, not by its reference.
	included := []includedSentence{
		{sentence: sourceSentence{sentID: "a", tokens: []sourceToken{
			{surface: "'", pos: "u", ref: "t_1"},
		}}},
		{sentence: sourceSentence{sentID: "b", tokens: []sourceToken{
			{surface: "'", pos: "u", ref: "t_1"},
		}}},
	}
	spacing := measureSpacing(included)
	assert.Equal(t, []int{1}, spacing.quoteOrdinals[0])
	assert.Equal(t, []int{2}, spacing.quoteOrdinals[1])
}

func TestDecodeLemma(t *testing.T) {
	cases := map[string][2]string{
		"δέω2": {"δέω", "morpheus:2"},
		"λέγω": {"λέγω", ""},
		"ἦ1":   {"ἦ", "morpheus:1"},
		"εἰμί": {"εἰμί", ""},
	}
	for lemma, want := range cases {
		headword, discriminator := decodeLemma(lemma)
		assert.Equal(t, want[0], headword, lemma)
		assert.Equal(t, want[1], discriminator, lemma)
	}
}

func TestMapFeatures(t *testing.T) {
	morphology, unmapped := mapFeatures("v3ppie---")
	assert.Equal(t, map[string]string{"Mood": "Ind", "VerbForm": "Fin", "Number": "Plur", "Person": "3", "Tense": "Pres", "Voice": "Mid"}, morphology)
	assert.Empty(t, unmapped)

	morphology, unmapped = mapFeatures("n-s---fn-")
	assert.Equal(t, map[string]string{"Case": "Nom", "Gender": "Fem", "Number": "Sing"}, morphology)
	assert.Empty(t, unmapped)

	_, unmapped = mapFeatures("v3sxia---")
	assert.Equal(t, []FeatureValueCount{{Feature: "Tense", Value: "x"}}, unmapped, "an unknown Tense is reported once, not again as Aspect")
}

func TestCountPrintedWordsExcludesOnlyPunctuation(t *testing.T) {
	result := analyzer.Result{Sentences: []analyzer.Sentence{{Tokens: []analyzer.Token{
		{UPOS: "PUNCT"},
		{UPOS: "SYM"},
		{UPOS: "SPACE"},
		{UPOS: ""},
		{UPOS: "VERB"},
	}}}}
	assert.Equal(t, 4, countPrintedWords(result), "an out-of-set tag is not punctuation and stays a word")
}

func TestMapUPOSMapsEveryNativeValue(t *testing.T) {
	cases := []struct {
		pos      string
		relation string
		want     domain.UPOS
	}{
		{"n", "", "NOUN"},
		{"v", "", "VERB"},
		{"a", "", "ADJ"},
		{"d", "", "ADV"},
		{"l", "", "DET"},
		{"g", "", "PART"},
		{"c", "AuxC", "SCONJ"},
		{"c", "COORD", "CCONJ"},
		{"r", "", "ADP"},
		{"p", "", "PRON"},
		{"m", "", "NUM"},
		{"i", "", "INTJ"},
		{"e", "", "INTJ"},
		{"u", "", "PUNCT"},
		{"x", "", "X"},
	}
	for _, tc := range cases {
		upos, err := mapUPOS(tc.pos, tc.relation, false)
		require.NoError(t, err)
		assert.Equal(t, tc.want, upos)
	}
	upos, err := mapUPOS("n", "SBJ", true)
	require.NoError(t, err)
	assert.Equal(t, domain.UPOSProperNoun, upos)
	_, err = mapUPOS("z", "", false)
	assertImportCode(t, err, CodeUnknownPOS)
}

func TestAsciiValue(t *testing.T) {
	assert.Equal(t, "empty", asciiValue(""))
	assert.Equal(t, "n", asciiValue("n"))
	assert.Equal(t, "non-ascii", asciiValue("λ"))
	assert.Equal(t, "non-ascii", asciiValue("\n"))
}

func TestParseCitationRejectsNonNumbers(t *testing.T) {
	_, ok := parseCitation("1.x")
	assert.False(t, ok)
	_, ok = parseCitation("1.-2")
	assert.False(t, ok)
	citation, ok := parseCitation("1.10.19")
	require.True(t, ok)
	assert.Equal(t, "1.10.19", citation.String())
	cite := func(value string) classical.Citation {
		parsed, ok := parseCitation(value)
		require.True(t, ok)
		return parsed
	}
	assert.Negative(t, compareCitation(cite("1.1.1"), cite("1.2")))
	assert.Positive(t, compareCitation(cite("1.2"), cite("1.1.9")))
	assert.Zero(t, compareCitation(cite("1.1"), cite("1.1.0")))
}

func TestValidateRejectsBrokenSpans(t *testing.T) {
	sentence := func(text string, start, end uint64, tokens ...analyzer.Token) analyzer.Sentence {
		return analyzer.Sentence{Text: text, Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end}, Tokens: tokens}
	}
	token := func(surface string, start, end uint64) analyzer.Token {
		return analyzer.Token{Surface: surface, Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end}}
	}
	valid := interpretation{FullText: "ab cd", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("ab cd", 0, 5, token("ab", 0, 2), token("cd", 3, 5))}}}
	require.NoError(t, valid.validate())

	cases := map[string]interpretation{
		"span beyond text":      {FullText: "ab", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("ab", 0, 3)}}},
		"sentence mismatch":     {FullText: "ab", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("xy", 0, 2)}}},
		"token leaves sentence": {FullText: "ab", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("ab", 0, 2, token("ab", 0, 3))}}},
		"surface mismatch":      {FullText: "ab", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("ab", 0, 2, token("xy", 0, 2))}}},
		"shared span":           {FullText: "ab", Result: analyzer.Result{Sentences: []analyzer.Sentence{sentence("ab", 0, 2, token("a", 0, 1), token("b", 0, 1))}}},
	}
	for name, broken := range cases {
		t.Run(name, func(t *testing.T) {
			require.Error(t, broken.validate())
		})
	}
}

func assertImportCode(t *testing.T, err error, code domain.BookPreparationCode) {
	t.Helper()
	require.Error(t, err)
	var importErr *ImportError
	require.ErrorAs(t, err, &importErr)
	assert.Equal(t, code, importErr.Code)
	assert.NotContains(t, err.Error(), "λέγ", "a refusal never carries source text")
}

// Named and suffixed bounds are Latin Citations the reader now accepts (ADR
// 0132); a range that does not align in depth or is not a Citation is refused.
func TestReferenceTranslationRefusesMisalignedBounds(t *testing.T) {
	for _, bounds := range [][2]string{{"1.1.1", "1.ep"}, {"1.1", "1.1.2"}, {"x", "1.1"}, {"1.1", "1.x"}} {
		_, err := ParseReferenceTranslation(nil, bounds[0], bounds[1])
		assertImportCode(t, err, CodeUnknownInterpret)
	}
	for _, bounds := range [][2]string{{"1.pr.1", "1.1.2"}, {"331a", "331b"}} {
		_, err := ParseReferenceTranslation(nil, bounds[0], bounds[1])
		assertImportCode(t, err, CodeMalformed)
	}
}
