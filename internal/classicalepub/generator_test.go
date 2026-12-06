package classicalepub

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

var updateGolden = flag.Bool("update-classical-epub-golden", false, "rewrite testdata/golden.epub from the current generator")

// TestGeneratedEPUBReadsBackAsThePublishedSentences proves the tracer's body
// contract: the text, read in spine order, equals the cut's published sentences
// after NFC and whitespace collapsing, with one file per constituent book.
func TestGeneratedEPUBReadsBackAsThePublishedSentences(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	bytes := generate(t, input)

	container := readContainer(t, bytes)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])

	require.Len(t, packageDocument.Metadata.Titles, 1)
	assert.Equal(t, "Anabasis", packageDocument.Metadata.Titles[0])
	assert.Equal(t, []string{"Xenophon"}, packageDocument.Metadata.Creators)
	assert.Equal(t, []string{"grc"}, packageDocument.Metadata.Languages)
	require.Len(t, packageDocument.Metadata.Identifiers, 1)
	assert.Equal(t, "urn:mouseion:classical:xen-anab", packageDocument.Metadata.Identifiers[0].Value)
	assert.Equal(t, "pub-id", packageDocument.Metadata.Identifiers[0].ID)
	assert.Equal(t, "en", packageDocument.Language)
	assert.Empty(t, packageDocument.Metadata.Publishers)
	require.Len(t, packageDocument.Metadata.Rights, 1)
	assert.Equal(t, "This ebook is licensed under CC BY-SA 4.0 (https://creativecommons.org/licenses/by-sa/4.0/).", packageDocument.Metadata.Rights[0])
	// The two source URIs are the Perseus CTS edition and the release's DOI.
	assert.Equal(t, []string{
		"urn:cts:greekLit:tlg0032.tlg006.perseus-grc2",
		"https://doi.org/10.5281/zenodo.15199546",
	}, packageDocument.Metadata.Sources)
	assert.Empty(t, packageDocument.Spine.TOC, "no NCX")
	assert.False(t, hasNCX(packageDocument), "no NCX manifest item")
	modified := parseMeta(packageDocument, "dcterms:modified")
	require.NotNil(t, modified, "the generator version declares its modified date")
	assert.Equal(t, modifiedDate, *modified)

	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2, "one spine file per constituent book")
	for _, entry := range spine {
		assert.NotContains(t, string(container[entry]), "xml:lang", "body XHTML carries no language")
	}
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))
}

// TestGeneratedEPUBMimetypeCarriesNoExtraField proves the mimetype entry is a
// bare stored entry, as the OCF container requires; EPUBCheck rejects a ZIP
// extra field on it.
func TestGeneratedEPUBMimetypeCarriesNoExtraField(t *testing.T) {
	t.Parallel()
	data := generate(t, greekInput(t))
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	require.NotEmpty(t, reader.File)
	mimetype := reader.File[0]
	require.Equal(t, "mimetype", mimetype.Name)
	assert.Equal(t, zip.Store, mimetype.Method)
	assert.Empty(t, mimetype.Extra, "OCF forbids extra fields on mimetype")
}

// TestGeneratedEPUBBreaksASpineFileInsideAFusedSentence proves the book boundary
// is the first token of the next constituent book, even when the sentence still
// runs.
func TestGeneratedEPUBBreaksASpineFileInsideAFusedSentence(t *testing.T) {
	t.Parallel()
	input := fusedSentenceInput(t)
	bytes := generate(t, input)
	container := readContainer(t, bytes)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2)
	assert.Equal(t, "λέγει", strings.TrimSpace(bodyText(t, container[spine[0]])))
	assert.Equal(t, "λέγει", strings.TrimSpace(bodyText(t, container[spine[1]])))
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))
}

// TestGeneratedEPUBBreaksALatinBookBoundaryInsideASentence proves the Caesar
// IV→V shape: Latin tokens crossing a book boundary start the next spine file
// mid-sentence.
func TestGeneratedEPUBBreaksALatinBookBoundaryInsideASentence(t *testing.T) {
	t.Parallel()
	text := "Gallia est omnis diuisa."
	unit := ancientgreek.PreparedUnit{
		UnitKey: "caes-gal",
		Result: analyzer.Result{
			Language:  classical.LanguageLatin,
			Sentences: []analyzer.Sentence{manualSentence(text, []string{"Gallia", "est", "omnis", "diuisa", "."}, 0)},
		},
		TokenCitations: [][]string{{"4.1.1", "4.1.1", "5.1.1", "5.1.1", "5.1.1"}},
	}
	input := Input{
		Unit: unit, Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit: latinCredit(), ConstituentBooks: 2,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 2)
	assert.Equal(t, "Gallia est", strings.TrimSpace(bodyText(t, container[spine[0]])))
	assert.Equal(t, "omnis diuisa.", strings.TrimSpace(bodyText(t, container[spine[1]])))
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])+" "+bodyText(t, container[spine[1]])))
}

// TestGeneratedEPUBPackagesACoverImageOutsideTheSpine proves the cover is one
// deterministic SVG in the manifest, marked as the cover image and never read in
// the spine.
func TestGeneratedEPUBPackagesACoverImageOutsideTheSpine(t *testing.T) {
	t.Parallel()
	container := readContainer(t, generate(t, greekInput(t)))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])

	covers := 0
	for _, item := range packageDocument.Manifest.Items {
		if item.Properties != "cover-image" {
			continue
		}
		covers++
		assert.Equal(t, "cover-image", item.ID)
		assert.Equal(t, "cover.svg", item.Href)
		assert.Equal(t, "image/svg+xml", item.MediaType)
	}
	require.Equal(t, 1, covers, "exactly one cover-image item")
	_, ok := container["OEBPS/cover.svg"]
	require.True(t, ok, "the manifest references a cover file in the container")

	for _, entry := range spineEntries(t, container, packageDocument) {
		assert.NotEqual(t, "OEBPS/cover.svg", entry, "the cover is not in the spine")
	}
}

// TestGeneratedEPUBCoverMirrorsTheGeneratedCover proves the SVG carries the
// same values and title sizing steps as the web GeneratedCover.
func TestGeneratedEPUBCoverMirrorsTheGeneratedCover(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, language, title, original, author string
		wantLabel, wantTitle, wantLang          string
		wantFontSize                            int
	}{
		{"Greek original title", "grc", "Anabasis", "Ἀνάβασις", "Xenophon", "Greek", "Ἀνάβασις", "grc", 42},
		{"Latin original title", "la", "On Old Age", "Cato Maior De Senectute", "Cicero", "Latin", "Cato Maior De Senectute", "la", 34},
		{"repeated original title shows the English title once", "la", "Germania", "germania", "Tacitus", "Latin", "Germania", "en", 42},
		{"no original title shows the English title", "la", "Aeneid", "", "Virgil", "Latin", "Aeneid", "en", 42},
		{"long Greek title is set smaller", "grc", "Apology", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "Plato", "Greek", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "grc", 28},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			input := latinInput(t)
			input.Language = tt.language
			input.WorkTitle = tt.title
			input.OriginalTitle = tt.original
			input.WorkAuthor = tt.author
			document := parseCover(t, readContainer(t, generate(t, input))["OEBPS/cover.svg"])

			var labels, titles, authors []string
			for _, text := range document.Texts {
				switch text.Class {
				case "cover__language":
					labels = append(labels, text.Value)
				case "cover__title":
					titles = append(titles, text.Value)
					assert.Equal(t, tt.wantFontSize, text.FontSize, "title sizing step")
					assert.Equal(t, tt.wantLang, text.Lang, "title language")
				case "cover__author":
					authors = append(authors, text.Value)
				}
			}
			assert.Equal(t, []string{tt.wantLabel}, labels)
			assert.Equal(t, tt.wantTitle, strings.Join(titles, " "))
			assert.Equal(t, []string{tt.author}, authors)
		})
	}
}

// TestGeneratedEPUBCoverEmbedsNoFont proves the cover uses generic font
// families and no font file or web font reference.
func TestGeneratedEPUBCoverEmbedsNoFont(t *testing.T) {
	t.Parallel()
	svg := string(readContainer(t, generate(t, greekInput(t)))["OEBPS/cover.svg"])
	assert.NotContains(t, svg, "@font-face")
	assert.NotContains(t, svg, "url(")
	document := parseCover(t, []byte(svg))
	require.NotEmpty(t, document.Texts)
	for _, text := range document.Texts {
		assert.Contains(t, []string{"serif", "sans-serif"}, text.FontFamily)
	}
}

// coverText is the parsed text element of the generated cover.
type coverText struct {
	Class      string `xml:"class,attr"`
	Lang       string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	FontFamily string `xml:"font-family,attr"`
	FontSize   int    `xml:"font-size,attr"`
	Value      string `xml:",chardata"`
}

type coverDocument struct {
	Texts []coverText `xml:"text"`
}

func parseCover(t *testing.T, data []byte) coverDocument {
	t.Helper()
	var document coverDocument
	require.NoError(t, xml.Unmarshal(data, &document))
	return document
}

// TestGeneratedEPUBReadsLatinMetadata proves the OPF carries the bare Latin tag
// and the Work's identifier without a revision.
func TestGeneratedEPUBReadsLatinMetadata(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	bytes := generate(t, input)
	container := readContainer(t, bytes)
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	assert.Equal(t, []string{"la"}, packageDocument.Metadata.Languages)
	assert.Equal(t, []string{"Caesar"}, packageDocument.Metadata.Creators)
	assert.Equal(t, "urn:mouseion:classical:caes-gal", packageDocument.Metadata.Identifiers[0].Value)
	spine := bodyEntries(t, container, packageDocument)
	require.Len(t, spine, 1, "a Work without constituent books is one file")
	assert.NotContains(t, string(container[spine[0]]), "xml:lang")
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])))
}

// TestGeneratedEPUBRunsTitlePageImprintAndColophon proves the spine visits the
// title page, the imprint, every constituent book and the colophon, and that
// each matter page carries exactly the values the edition declares.
func TestGeneratedEPUBRunsTitlePageImprintAndColophon(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	container := readContainer(t, generate(t, input))
	document := parsePackage(t, container["OEBPS/package.opf"])

	assert.Equal(t, []string{
		"OEBPS/text/titlepage.xhtml",
		"OEBPS/text/imprint.xhtml",
		"OEBPS/text/book-1.xhtml",
		"OEBPS/text/book-2.xhtml",
		"OEBPS/text/colophon.xhtml",
	}, spineEntries(t, container, document))

	titlePage := string(container["OEBPS/text/titlepage.xhtml"])
	for _, want := range []string{"Anabasis", "Xenophon", "Ἀνάβασις", `lang="grc"`, `xml:lang="grc"`} {
		assert.Contains(t, titlePage, want)
	}

	imprintFile := string(container["OEBPS/text/imprint.xhtml"])
	imprint := collapsed(bodyText(t, container["OEBPS/text/imprint.xhtml"]))
	for _, want := range []string{
		"Marchant 1904",
		"Perseus Digital Library",
		"Opera Graeca Adnotata (OGA) v0.2.0",
		"10.5281/zenodo.15199546",
		"https://github.com/mgbilby/oga_src",
		"lemmas and other annotations of the OGA release are not included",
		"normalised the text's Unicode and spacing",
		"ano teleia",
		"words and their order are unchanged",
	} {
		assert.Contains(t, imprint, want)
	}
	assert.NotContains(t, imprint, "question mark", "the Greek spacing rule joins no question mark")
	assert.Contains(t, imprintFile, `href="https://creativecommons.org/licenses/by-sa/4.0/"`, "the imprint links the licence deed")

	colophon := collapsed(bodyText(t, container["OEBPS/text/colophon.xhtml"]))
	assert.Equal(t, collapsed("Colophon",
		"Reading unit: xen-anab",
		"Source file: tlg0032.tlg006.perseus-grc2_oga020_src.conllu",
		"Source file SHA-256: "+input.SourceFileSHA256,
		"Interpretation version: oga/1",
		"Generator: classical-epub/1"), colophon)

	// Nothing learner-, Book-, revision- or deployment-specific may appear
	// anywhere in the file, including the OPF and the matter pages. The
	// package's dcterms:modified is the generator version's declared date, not
	// the clock, so it is the one permitted date; the colophon's exact
	// equality above already shows it carries none.
	uuid := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	for name, content := range container {
		text := string(content)
		for _, absent := range []string{"Revision", "revision", "owner", "Book id", "deployment"} {
			assert.NotContains(t, text, absent, name)
		}
		assert.NotRegexp(t, uuid, text, name)
	}
}

// TestGeneratedEPUBReadsLatinMatter proves the Latin fixture sets the original
// title in Latin and credits the OLA release.
func TestGeneratedEPUBReadsLatinMatter(t *testing.T) {
	t.Parallel()
	input := latinInput(t)
	container := readContainer(t, generate(t, input))
	document := parsePackage(t, container["OEBPS/package.opf"])

	titlePage := string(container["OEBPS/text/titlepage.xhtml"])
	for _, want := range []string{"The Gallic War", "Caesar", "De Bello Gallico", `lang="la"`, `xml:lang="la"`} {
		assert.Contains(t, titlePage, want)
	}

	imprint := collapsed(bodyText(t, container["OEBPS/text/imprint.xhtml"]))
	for _, want := range []string{
		"Holmes 1914",
		"Opera Latina Adnotata (OLA) v0.2.0",
		"10.5281/zenodo.15183688",
		"https://github.com/OperaLatinaAdnotata/OLA",
		"question mark",
		"words and their order are unchanged",
	} {
		assert.Contains(t, imprint, want)
	}
	assert.NotContains(t, imprint, "ano teleia", "the Latin spacing rule is stated in its own terms")

	assert.Equal(t, []string{
		"urn:cts:latinLit:phi0448.phi001.perseus-lat2",
		"https://doi.org/10.5281/zenodo.15183688",
	}, document.Metadata.Sources)
	assert.Equal(t, []string{"la"}, document.Metadata.Languages)
}

// TestPerseusCTSURN proves the CTS URN is derived from the pinned file name's
// work and edition token, not from splitting on a separator.
func TestPerseusCTSURN(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, want string
	}{
		{"tlg0032.tlg006.perseus-grc2_oga020_src.conllu", "urn:cts:greekLit:tlg0032.tlg006.perseus-grc2"},
		{"tlg0059.tlg003.perseus-grc2_oga020_src.conllu", "urn:cts:greekLit:tlg0059.tlg003.perseus-grc2"},
		{"conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu", "urn:cts:latinLit:phi0448.phi001.perseus-lat2"},
		{"xen-anab.conllu", ""},
		{"tlg0032.tlg006.perseus-grc2x.conllu", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, ok := perseusCTSURN(test.name)
			assert.Equal(t, test.want != "", ok)
			assert.Equal(t, test.want, got)
		})
	}
}

// TestGeneratedEPUBRefusesAMissingCredit proves a source file name without a
// Perseus CTS edition and an incomplete credit are refused before any bytes are
// made.
func TestGeneratedEPUBRefusesAMissingCredit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*Input)
		want   string
	}{
		{"credit", func(in *Input) { in.Credit = classical.TextCredit{} }, "source layer credit is required"},
		{"edition", func(in *Input) { in.EditionLabel = "" }, "Edition label is required"},
		{"source file", func(in *Input) { in.SourceFileName = "" }, "source file name is required"},
		{"cts", func(in *Input) { in.SourceFileName = "xen-anab.conllu" }, "names no Perseus CTS edition"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			input := greekInput(t)
			test.mutate(&input)
			_, err := Generate(input)
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestGeneratedEPUBIsDeterministic proves two runs give identical bytes. The
// Definition revision and Book identity cannot change the bytes because Input
// carries neither: they are structural non-inputs, not test cases.
func TestGeneratedEPUBIsDeterministic(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	first := generate(t, input)
	second := generate(t, input)
	require.Equal(t, first, second, "two runs differ")
}

// TestGoldenFixture pins the fixture EPUB's bytes, SHA-256 and Document digest
// to the generator version. A byte change without updating the fixture and
// version fails. Run with -update-classical-epub-golden to rewrite the fixture.
func TestGoldenFixture(t *testing.T) {
	t.Parallel()
	input := greekInput(t)
	got := generate(t, input)
	fixturePath := filepath.Join("testdata", "golden.epub")
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(fixturePath), 0o750))
		require.NoError(t, os.WriteFile(fixturePath, got, 0o600))
	}
	want, err := os.ReadFile(fixturePath) //nolint:gosec // fixed testdata path
	require.NoError(t, err, "run the test with -update-classical-epub-golden to create the fixture")
	require.Equal(t, want, got, "the generated bytes changed; update the fixture and goldens, and bump the version off the shared branch")

	assert.Equal(t, "classical-epub/1", GeneratorVersion, "golden values belong to the generator version")
	assert.Equal(t, "sha256:bb81e9dfe66cc60d045d858b2d813d4330df59ede5a5fee5b07238ab67317969", domain.EPUBContentDigest(got))
	assert.Equal(t, "bbcc77b4da5df06dc286831acdde110f", download.PartialMD5Of(got))
}

// greekInput builds the golden cut from the Anabasis fixture, whose sentences
// span two constituent books.
func greekInput(t *testing.T) Input {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "ancientgreek", "testdata", "oga-src-book1.conllu"))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: "xen-anab", Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		OriginalTitle: "Ἀνάβασις", EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		OriginalTitle: definition.OriginalTitle, EditionLabel: definition.EditionLabel,
		SourceFileName:   definition.SourceFileName,
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		Credit: greekCredit(), ConstituentBooks: 2,
	}
}

// fusedSentenceInput builds a cut whose single sentence has tokens in two books.
func fusedSentenceInput(t *testing.T) Input {
	t.Helper()
	data := []byte(strings.Join([]string{
		"# source = Xenophon, Xen. Anab._1.10.19",
		"# text = x",
		"# sent_id = 1",
		"1\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_1|0|ref=Xen. Anab._1.10.19",
		"2\tλέγει\tλέγω\tv\tv3spia---\t_\t0\tPRED\t_\tt_2|0|ref=Xen. Anab._2.1.1",
		"",
	}, "\n"))
	sum := sha256.Sum256(data)
	definition := domain.ReadingUnitDefinition{
		Key: "xen-fused", Language: classical.Language, WorkTitle: "Anabasis", WorkAuthor: "Xenophon",
		OriginalTitle: "Ἀνάβασις", EditionLabel: "Marchant 1904", CitationStart: "1.10.19", CitationEnd: "2.1.1",
		SourceFileName: "tlg0032.tlg006.perseus-grc2_oga020_src.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		OriginalTitle: definition.OriginalTitle, EditionLabel: definition.EditionLabel,
		SourceFileName:   definition.SourceFileName,
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		Credit: greekCredit(), ConstituentBooks: 2,
	}
}

// latinInput builds a one-book Latin cut without a constituent book boundary.
func latinInput(t *testing.T) Input {
	t.Helper()
	first := "Gallia est omnis diuisa."
	second := "Quarum unam incolunt Belgae, Aquitani?"
	unit := ancientgreek.PreparedUnit{
		UnitKey: "caes-gal",
		Result: analyzer.Result{
			Language: classical.LanguageLatin,
			Sentences: []analyzer.Sentence{
				manualSentence(first, []string{"Gallia", "est", "omnis", "diuisa", "."}, 0),
				manualSentence(second, []string{"Quarum", "unam", "incolunt", "Belgae", ",", "Aquitani", "?"}, len([]rune(first))+1),
			},
		},
		TokenCitations: [][]string{
			{"1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1", "1.pr.1"},
			{"1.1a", "1.1a", "1.1a", "1.1a", "1.2", "1.2", "1.2"},
		},
	}
	return Input{
		Unit: unit, Key: "caes-gal", Language: classical.LanguageLatin,
		WorkTitle: "The Gallic War", WorkAuthor: "Caesar",
		OriginalTitle: "De Bello Gallico", EditionLabel: "Holmes 1914",
		SourceFileName:   "conllu/sentence-seg.ola.phi0448.phi001.perseus-lat2.tok01_sentence-seg01.predicted.conllu",
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		Credit: latinCredit(), ConstituentBooks: 1,
	}
}

// greekCredit is the OGA text layer's imprint credit.
func greekCredit() classical.TextCredit {
	return classical.TextCredit{
		ReleaseName: "Opera Graeca Adnotata", Abbreviation: "OGA", Release: "v0.2.0",
		DOI: "10.5281/zenodo.15199546", RepositoryURL: "https://github.com/mgbilby/oga_src",
		Licence:    "CC BY-SA 4.0",
		LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
	}
}

// latinCredit is the OLA text layer's imprint credit.
func latinCredit() classical.TextCredit {
	return classical.TextCredit{
		ReleaseName: "Opera Latina Adnotata", Abbreviation: "OLA", Release: "v0.2.0",
		DOI: "10.5281/zenodo.15183688", RepositoryURL: "https://github.com/OperaLatinaAdnotata/OLA",
		Licence:    "CC BY-SA 4.0",
		LicenceURL: "https://creativecommons.org/licenses/by-sa/4.0/",
	}
}

// manualSentence locates each word's absolute rune offsets in text.
func manualSentence(text string, words []string, base int) analyzer.Sentence {
	baseOffset := uint64(base) //nolint:gosec // fixture offsets are small non-negative values
	sentence := analyzer.Sentence{Text: text, Location: analyzer.SourceLocation{StartOffset: baseOffset, EndOffset: baseOffset + uint64(len([]rune(text)))}}
	cursor := 0
	for _, word := range words {
		offset := strings.Index(text[cursor:], word)
		start := cursor + offset
		cursor = start + len(word)
		sentence.Tokens = append(sentence.Tokens, analyzer.Token{
			Surface:  word,
			Location: analyzer.SourceLocation{StartOffset: baseOffset + uint64(start), EndOffset: baseOffset + uint64(cursor)}, //nolint:gosec // fixture offsets are small non-negative values
		})
	}
	return sentence
}

func generate(t *testing.T, input Input) []byte {
	t.Helper()
	bytes, err := Generate(input)
	require.NoError(t, err)
	return bytes
}

func readContainer(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := make(map[string][]byte, len(reader.File))
	for _, entry := range reader.File {
		r, err := entry.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		files[entry.Name] = content
	}
	require.Equal(t, "application/epub+zip", string(files["mimetype"]))
	return files
}

type packageOPF struct {
	Language string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Metadata struct {
		Identifiers []struct {
			ID    string `xml:"id,attr"`
			Value string `xml:",chardata"`
		} `xml:"http://purl.org/dc/elements/1.1/ identifier"`
		Titles     []string `xml:"http://purl.org/dc/elements/1.1/ title"`
		Creators   []string `xml:"http://purl.org/dc/elements/1.1/ creator"`
		Languages  []string `xml:"http://purl.org/dc/elements/1.1/ language"`
		Publishers []string `xml:"http://purl.org/dc/elements/1.1/ publisher"`
		Rights     []string `xml:"http://purl.org/dc/elements/1.1/ rights"`
		Sources    []string `xml:"http://purl.org/dc/elements/1.1/ source"`
		Metas      []struct {
			Property string `xml:"property,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest struct {
		Items []struct {
			ID         string `xml:"id,attr"`
			Href       string `xml:"href,attr"`
			MediaType  string `xml:"media-type,attr"`
			Properties string `xml:"properties,attr"`
		} `xml:"item"`
	} `xml:"manifest"`
	Spine struct {
		TOC      string `xml:"toc,attr"`
		ItemRefs []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func parsePackage(t *testing.T, data []byte) packageOPF {
	t.Helper()
	var document packageOPF
	require.NoError(t, xml.Unmarshal(data, &document))
	return document
}

func parseMeta(document packageOPF, property string) *string {
	for _, meta := range document.Metadata.Metas {
		if meta.Property == property {
			return &meta.Value
		}
	}
	return nil
}

func hasNCX(document packageOPF) bool {
	for _, item := range document.Manifest.Items {
		if item.MediaType == "application/x-dtbncx+xml" {
			return true
		}
	}
	return false
}

// bodyEntries resolves the spine's itemrefs to the body files, in spine order.
func bodyEntries(t *testing.T, container map[string][]byte, document packageOPF) []string {
	t.Helper()
	var entries []string
	for _, entry := range spineEntries(t, container, document) {
		if strings.HasPrefix(entry, "OEBPS/text/book-") {
			entries = append(entries, entry)
		}
	}
	return entries
}

// spineEntries resolves the spine's itemrefs to container entries.
func spineEntries(t *testing.T, container map[string][]byte, document packageOPF) []string {
	t.Helper()
	hrefs := make(map[string]string, len(document.Manifest.Items))
	for _, item := range document.Manifest.Items {
		hrefs[item.ID] = "OEBPS/" + item.Href
	}
	entries := make([]string, 0, len(document.Spine.ItemRefs))
	for _, itemRef := range document.Spine.ItemRefs {
		entry, ok := hrefs[itemRef.IDRef]
		require.True(t, ok, "spine names an unknown manifest item %s", itemRef.IDRef)
		require.Contains(t, container, entry)
		entries = append(entries, entry)
	}
	return entries
}

// bodyText returns the character data inside <body>, excluding head content.
func bodyText(t *testing.T, data []byte) string {
	t.Helper()
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var text strings.Builder
	inBody := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		switch element := token.(type) {
		case xml.StartElement:
			if element.Name.Local == "body" {
				inBody = true
			}
		case xml.EndElement:
			if element.Name.Local == "body" {
				inBody = false
			}
		case xml.CharData:
			if inBody {
				text.Write(element)
			}
		}
	}
	return text.String()
}

// sentenceTexts returns the cut's published sentences after NFC.
func sentenceTexts(input Input) []string {
	texts := make([]string, len(input.Unit.Result.Sentences))
	for i, sentence := range input.Unit.Result.Sentences {
		texts[i] = norm.NFC.String(sentence.Text)
	}
	return texts
}

func collapsed(parts ...string) string {
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}
