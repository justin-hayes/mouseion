package ancientgreek

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ogaFixture(t *testing.T) ([]byte, domain.ReadingUnitDefinition) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return data, domain.ReadingUnitDefinition{
		Key: "test-work-1", Language: Language, WorkTitle: "Test Work",
		WorkAuthor: "Author", EditionLabel: "Edition",
		CitationStart: "1.1.1", CitationEnd: "1.1.2",
		SourceFileName: "work.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256:      hex.EncodeToString(sum[:]),
		InterpretationVersion: "oga-agdt-upos/5",
	}
}

// TestParsedWorkCutUnitReturnsOnlyTheUnitText proves preparation stores the
// Reading unit's text, not the whole work file, and keeps the unit key as the
// Book's source identifier.
func TestParsedWorkCutUnitReturnsOnlyTheUnitText(t *testing.T) {
	t.Parallel()
	data, definition := ogaFixture(t)
	parsed, err := ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)

	assert.Equal(t, "test-work-1", unit.UnitKey)
	assert.Equal(t, domain.ClassicalUnitID("test-work-1"), unit.UnitID)
	assert.Contains(t, unit.FullText, "λέγει")
	assert.NotContains(t, unit.FullText, "Ἀρταξέρξης", "Book 2's sentence is outside this Reading unit")
	assert.Equal(t, []byte(unit.FullText), unit.SourceBytes)
	assert.Less(t, len(unit.SourceBytes), len(data), "only the unit text is stored, not the whole work file")
	assert.Equal(t, 2, unit.Report.Sentences)
	assert.NotEmpty(t, unit.Result.Sentences)
}

// TestParsedWorkCutUnitReusesTheSameParse proves one parsed work can produce
// two Book units, which is how the serial worker parses a moved work once.
func TestParsedWorkCutUnitReusesTheSameParse(t *testing.T) {
	t.Parallel()
	data, first := ogaFixture(t)
	parsed, err := ParseOgaSource(data)
	require.NoError(t, err)
	second := first
	second.Key = "test-work-2"
	second.CitationStart, second.CitationEnd = "2.1.1", "2.1.1"

	unitOne, err := parsed.CutUnit(first)
	require.NoError(t, err)
	unitTwo, err := parsed.CutUnit(second)
	require.NoError(t, err)
	assert.Contains(t, unitOne.FullText, "λέγει")
	assert.NotContains(t, unitOne.FullText, "Ἀρταξέρξης")
	assert.Contains(t, unitTwo.FullText, "Ἀρταξέρξης")
	assert.NotContains(t, unitTwo.FullText, "λέγει")
}

func TestParseOgaSourceRefusesMalformedBytes(t *testing.T) {
	t.Parallel()
	_, err := ParseOgaSource([]byte("not a conllu file"))
	var importErr *ImportError
	require.ErrorAs(t, err, &importErr)
	assert.Equal(t, CodeMalformed, importErr.Code)
}

func TestParsedWorkCutUnitRefusesInvalidInput(t *testing.T) {
	t.Parallel()
	data, valid := ogaFixture(t)
	parsed, err := ParseOgaSource(data)
	require.NoError(t, err)

	_, err = (*ParsedWork)(nil).CutUnit(valid)
	require.Error(t, err)

	invalid := valid
	invalid.Key = ""
	_, err = parsed.CutUnit(invalid)
	require.Error(t, err)

	badCitation := valid
	badCitation.CitationStart = "not-a-citation"
	_, err = parsed.CutUnit(badCitation)
	var importErr *ImportError
	require.ErrorAs(t, err, &importErr)
	assert.Equal(t, CodeUnknownInterpret, importErr.Code)
}

// TestCutUnitExposesEachPrintedTokensCitation proves the read-only accessor the
// classical EPUB generator lays its spine and divisions out from: every printed
// token, in order, carries its own full citation, and the unprinted ellipsis
// token carries no position.
func TestCutUnitExposesEachPrintedTokensCitation(t *testing.T) {
	t.Parallel()
	data, definition := ogaFixture(t)
	parsed, err := ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)

	require.Len(t, unit.TokenCitations, len(unit.Result.Sentences))
	for index, citations := range unit.TokenCitations {
		require.Len(t, citations, len(unit.Result.Sentences[index].Tokens), "sentence %d", index)
	}
	assert.Equal(t, []string{"1.1.1", "1.1.1", "1.1.1", "1.1.1", "1.1.1", "1.1.1"}, unit.TokenCitations[0])
	assert.Equal(t, []string{"1.1.2", "1.1.2", "1.1.2", "1.1.2"}, unit.TokenCitations[1],
		"the ellipsis token is not printed, so it has no ordinal")
}

// TestCutUnitExposesSpeakerLabels proves the generator can style dialogue
// speaker labels without duplicating the rule: the cut marks exactly the
// sentences the existing detection recognises, in order.
func TestCutUnitExposesSpeakerLabels(t *testing.T) {
	t.Parallel()
	data, definition := ogaFixture(t)
	labeled := append(sourceSentenceBytes("ΣΩ", "σω", false), data...)
	parsed, err := ParseOgaSource(labeled)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)

	require.Len(t, unit.SpeakerLabels, len(unit.Result.Sentences))
	require.NotEmpty(t, unit.SpeakerLabels)
	assert.True(t, unit.SpeakerLabels[0], "the uppercase abbreviation is a speaker label")
	for index, label := range unit.SpeakerLabels[1:] {
		assert.False(t, label, "sentence %d is running text", index+1)
	}
}

// TestCutUnitExposesEachLatinTokensCitation proves the OLA dialect fills the
// same per-token accessor, including a sentence whose tokens cite two sections.
func TestCutUnitExposesEachLatinTokensCitation(t *testing.T) {
	t.Parallel()
	conllu, paula := olaFixture(latinSentences())
	parsed, err := ParseOlaSource(conllu, paula)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
	require.NoError(t, err)

	require.Len(t, unit.TokenCitations, len(unit.Result.Sentences))
	assert.Equal(t, []string{"1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1"}, unit.TokenCitations[0])
	assert.Equal(t, []string{"1.1a", "1.1a", "1.1a", "1.1a", "1.1a", "1.1a", "1.2", "1.2", "1.2"}, unit.TokenCitations[1])
}

// TestTokenCitationsAgreeWithEachSentencesCitationList proves the per-token
// accessor and the published sentence list describe the same citations over
// every cut fixture.
func TestTokenCitationsAgreeWithEachSentencesCitationList(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("testdata", "oga-src-*.conllu"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Parallel()
			data, err := os.ReadFile(filepath.Clean(path))
			require.NoError(t, err)
			definition := definitionForBytes(data)
			definition.CitationStart, definition.CitationEnd = "0.0.0", "999.999.999"
			unit, err := cutFixture(data, definition)
			require.NoError(t, err)

			require.Len(t, unit.TokenCitations, len(unit.Result.Sentences))
			for index, sentence := range unit.Result.Sentences {
				require.Len(t, unit.TokenCitations[index], len(sentence.Tokens), "sentence %d", index)
				assert.Equal(t, sentence.Citations, distinctCitations(unit.TokenCitations[index]), "sentence %d", index)
			}
		})
	}
	// The OLA dialect's fixture is synthetic, so it is not in the glob: check
	// it too, including the sentence whose tokens cite two sections.
	t.Run("ola", func(t *testing.T) {
		t.Parallel()
		conllu, paula := olaFixture(latinSentences())
		parsed, err := ParseOlaSource(conllu, paula)
		require.NoError(t, err)
		unit, err := parsed.CutUnit(latinDefinition("1.pr.1"))
		require.NoError(t, err)

		require.Len(t, unit.TokenCitations, len(unit.Result.Sentences))
		for index, sentence := range unit.Result.Sentences {
			require.Len(t, unit.TokenCitations[index], len(sentence.Tokens), "sentence %d", index)
			assert.Equal(t, sentence.Citations, distinctCitations(unit.TokenCitations[index]), "sentence %d", index)
		}
	})
}

// distinctCitations is the test's independent reduction of one sentence's
// token citations to its combined list: distinct values in citation order.
func distinctCitations(citations []string) []string {
	seen := make(map[string]struct{}, len(citations))
	combined := make([]string, 0, len(citations))
	for _, citation := range citations {
		if _, duplicate := seen[citation]; duplicate {
			continue
		}
		seen[citation] = struct{}{}
		combined = append(combined, citation)
	}
	sort.SliceStable(combined, func(i, j int) bool {
		left, leftOK := parseCitation(combined[i])
		right, rightOK := parseCitation(combined[j])
		if !leftOK || !rightOK {
			return combined[i] < combined[j]
		}
		return compareCitation(left, right) < 0
	})
	return combined
}

// TestCutUnitShowsTheTokenWhereTheConstituentBookCitationChanges proves the
// generator's spine break: one sentence crossing a book boundary keeps every
// token, and the token ordinal where the outermost citation component changes
// is visible from the per-token accessor.
func TestCutUnitShowsTheTokenWhereTheConstituentBookCitationChanges(t *testing.T) {
	t.Parallel()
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
	require.NoError(t, err)

	require.Len(t, unit.Result.Sentences, 1, "the book boundary does not split the sentence")
	require.Len(t, unit.TokenCitations, 1)
	require.Equal(t, []string{"1.10.19", "2.1.1"}, unit.TokenCitations[0])
	first, ok := parseCitation(unit.TokenCitations[0][0])
	require.True(t, ok)
	change := -1
	for index, citation := range unit.TokenCitations[0] {
		parsed, ok := parseCitation(citation)
		require.True(t, ok)
		if parsed[0].Number != first[0].Number {
			change = index
			break
		}
	}
	assert.Equal(t, 1, change, "the outermost citation component changes at token ordinal 1")
}

// TestCutUnitExposesEachSentenceSourceIdentity proves the read-only accessor
// the construction release check joins judgments on: every imported sentence
// names its sent_id, and every printed token its own MISC reference.
func TestCutUnitExposesEachSentenceSourceIdentity(t *testing.T) {
	t.Parallel()
	data, definition := ogaFixture(t)
	parsed, err := ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)

	require.Len(t, unit.Sources, len(unit.Result.Sentences))
	for index, source := range unit.Sources {
		assert.NotEmpty(t, source.SentID, "sentence %d", index)
		require.Len(t, source.TokenRefs, len(unit.Result.Sentences[index].Tokens), "sentence %d", index)
		for _, ref := range source.TokenRefs {
			assert.Regexp(t, `^t_`, ref)
		}
	}
}
