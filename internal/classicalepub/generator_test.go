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
	assert.Empty(t, packageDocument.Spine.TOC, "no NCX")
	assert.False(t, hasNCX(packageDocument), "no NCX manifest item")
	modified := parseMeta(packageDocument, "dcterms:modified")
	require.NotNil(t, modified, "the generator version declares its modified date")
	assert.Equal(t, modifiedDate, *modified)

	spine := spineEntries(t, container, packageDocument)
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
	spine := spineEntries(t, container, packageDocument)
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
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		ConstituentBooks: 2,
	}
	container := readContainer(t, generate(t, input))
	packageDocument := parsePackage(t, container["OEBPS/package.opf"])
	spine := spineEntries(t, container, packageDocument)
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
	spine := spineEntries(t, container, packageDocument)
	require.Len(t, spine, 1, "a Work without constituent books is one file")
	assert.NotContains(t, string(container[spine[0]]), "xml:lang")
	assert.Equal(t, collapsed(sentenceTexts(input)...), collapsed(bodyText(t, container[spine[0]])))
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
	assert.Equal(t, "sha256:53ef5604a70cebda4087a3bf4760745760dfafda497b66e54015965250c8cdec", domain.EPUBContentDigest(got))
	assert.Equal(t, "7eedaca8daabbbb3f9613b7bddc4fd45", download.PartialMD5Of(got))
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
		EditionLabel: "Marchant 1904", CitationStart: "1.1.1", CitationEnd: "2.1.1",
		SourceFileName: "xen-anab.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		OriginalTitle:    "Ἀνάβασις",
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		ConstituentBooks: 2,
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
		EditionLabel: "Marchant 1904", CitationStart: "1.10.19", CitationEnd: "2.1.1",
		SourceFileName: "xen-fused.conllu", SourceFileSize: int64(len(data)),
		SourceFileSHA256: hex.EncodeToString(sum[:]), InterpretationVersion: "oga/1",
	}
	parsed, err := ancientgreek.ParseOgaSource(data)
	require.NoError(t, err)
	unit, err := parsed.CutUnit(definition)
	require.NoError(t, err)
	return Input{
		Unit: unit, Key: definition.Key, Language: definition.Language,
		WorkTitle: definition.WorkTitle, WorkAuthor: definition.WorkAuthor,
		SourceFileSHA256: definition.SourceFileSHA256, InterpretationVersion: definition.InterpretationVersion,
		ConstituentBooks: 2,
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
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "ola/1",
		ConstituentBooks: 1,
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
