// Package classicalepub renders a classical Reading unit as a deterministic
// EPUB 3 Library file. It is pure: its bytes depend only on the values in
// Input, never on the Book, the learner, the deployment or the clock.
//
// A later generator change must bump GeneratorVersion and update the golden
// fixture; the job records the version that made each file.
package classicalepub

import (
	"errors"
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"golang.org/x/text/unicode/norm"
)

// GeneratorVersion names the generator code that made a file's bytes. Bump it
// by hand whenever the output changes. On the shared #3392 integration branch
// it stays at its first value; every ticket that changes bytes updates the
// golden fixture instead.
const GeneratorVersion = "classical-epub/1"

// modifiedDate is the dcterms:modified value the generator version declares.
// It belongs to the version, never to the clock.
const modifiedDate = "2026-12-06T00:00:00Z"

// Input is everything the generator may read. Curatorial fields come from the
// Definition; Unit is the cut that published the analysis, with each token's
// own citation.
type Input struct {
	// Unit is the cut with its published sentences and per-token citations.
	Unit ancientgreek.PreparedUnit
	// Key is the Reading unit key, the EPUB's stable identifier.
	Key string
	// Language is the classical language tag, grc or la.
	Language string
	// WorkTitle is the Work's English title.
	WorkTitle string
	// WorkAuthor is the Work's Latinised author.
	WorkAuthor string
	// OriginalTitle is the Work's title in its own language, empty when the
	// Work has none. The title page sets it in its own language and the cover
	// shows it only when it differs from WorkTitle.
	OriginalTitle string
	// EditionLabel names the edition the text comes from, such as
	// "Marchant 1904".
	EditionLabel string
	// SourceFileName pins the file the cut came from. It also names the
	// Perseus CTS edition the package's dc:source entry points at.
	SourceFileName string
	// SourceFileSHA256 pins the source file the cut came from.
	SourceFileSHA256 string
	// InterpretationVersion is the cut's interpretation recipe.
	InterpretationVersion string
	// Credit is the structured imprint credit of the layer that supplied the
	// text.
	Credit classical.TextCredit
	// ConstituentBooks is how many books the Work's citation scheme names; one
	// or zero makes a single spine file.
	ConstituentBooks int
}

// Generate renders the EPUB bytes for one cut.
func Generate(in Input) ([]byte, error) {
	if err := validate(in); err != nil {
		return nil, err
	}
	spine, err := buildSpine(in)
	if err != nil {
		return nil, err
	}
	return render(in, spine)
}

// validate refuses an input that cannot make the edition the contract names.
func validate(in Input) error {
	switch {
	case strings.TrimSpace(in.Key) == "":
		return errors.New("classicalepub: Reading unit key is required")
	case !classical.IsLanguage(in.Language):
		return fmt.Errorf("classicalepub: language %q is not a classical language", in.Language)
	case strings.TrimSpace(in.WorkTitle) == "":
		return errors.New("classicalepub: Work title is required")
	case strings.TrimSpace(in.WorkAuthor) == "":
		return errors.New("classicalepub: Work author is required")
	case strings.TrimSpace(in.EditionLabel) == "":
		return errors.New("classicalepub: Edition label is required")
	case strings.TrimSpace(in.SourceFileName) == "":
		return errors.New("classicalepub: source file name is required")
	case !in.Credit.Complete():
		return errors.New("classicalepub: the source layer credit is required")
	case strings.TrimSpace(in.SourceFileSHA256) == "":
		return errors.New("classicalepub: source SHA-256 is required")
	case strings.TrimSpace(in.InterpretationVersion) == "":
		return errors.New("classicalepub: interpretation version is required")
	case len(in.Unit.Result.Sentences) == 0:
		return errors.New("classicalepub: the cut has no sentences")
	case len(in.Unit.TokenCitations) != len(in.Unit.Result.Sentences):
		return fmt.Errorf("classicalepub: the cut has %d sentences and %d citation lists", len(in.Unit.Result.Sentences), len(in.Unit.TokenCitations))
	}
	if _, ok := perseusCTSURN(in.SourceFileName); !ok {
		return fmt.Errorf("classicalepub: source file %q names no Perseus CTS edition", in.SourceFileName)
	}
	for index, sentence := range in.Unit.Result.Sentences {
		if len(sentence.Tokens) == 0 {
			return fmt.Errorf("classicalepub: sentence %d has no tokens", index)
		}
		if len(in.Unit.TokenCitations[index]) != len(sentence.Tokens) {
			return fmt.Errorf("classicalepub: sentence %d has %d tokens and %d citations", index, len(sentence.Tokens), len(in.Unit.TokenCitations[index]))
		}
	}
	return nil
}

// spineDocument is one XHTML file of the body. Book is empty for a Work
// without constituent books.
type spineDocument struct {
	Book       string
	Label      string
	Paragraphs []string
}

// buildSpine groups the published sentences into spine files. A Work without
// constituent books is one file; a multi-book Work breaks at the first token
// whose outermost citation component names a new book, even inside a sentence.
func buildSpine(in Input) ([]spineDocument, error) {
	if in.ConstituentBooks <= 1 {
		document := spineDocument{Label: in.WorkTitle}
		for _, sentence := range in.Unit.Result.Sentences {
			document.Paragraphs = append(document.Paragraphs, norm.NFC.String(sentence.Text))
		}
		return []spineDocument{document}, nil
	}
	return buildBookSpine(in)
}

// buildBookSpine walks every printed token in order and starts a new file at
// each new outermost citation component. Sentences are never otherwise merged
// or split.
func buildBookSpine(in Input) ([]spineDocument, error) {
	var documents []spineDocument
	for sentenceIndex, sentence := range in.Unit.Result.Sentences {
		if err := appendSentence(&documents, sentenceIndex, sentence, in.Unit.TokenCitations[sentenceIndex]); err != nil {
			return nil, err
		}
	}
	if len(documents) == 0 {
		return nil, errors.New("classicalepub: the cut has no body")
	}
	return documents, nil
}

// appendSentence adds one sentence's token runs to the open and following
// files, starting a new file at each new outermost citation component.
func appendSentence(documents *[]spineDocument, sentenceIndex int, sentence analyzer.Sentence, citations []string) error {
	if len(citations) != len(sentence.Tokens) {
		return fmt.Errorf("classicalepub: sentence %d has %d tokens and %d citations", sentenceIndex, len(sentence.Tokens), len(citations))
	}
	if len(sentence.Tokens) == 0 {
		return fmt.Errorf("classicalepub: sentence %d has no tokens", sentenceIndex)
	}
	runes := []rune(sentence.Text)
	paragraphStart := 0
	previousBook := ""
	for tokenIndex := range sentence.Tokens {
		book, ok := outermostComponent(citations[tokenIndex])
		if !ok {
			return fmt.Errorf("classicalepub: sentence %d token %d citation %q is not a citation", sentenceIndex, tokenIndex, citations[tokenIndex])
		}
		start, err := tokenStart(sentence, tokenIndex, len(runes))
		if err != nil {
			return err
		}
		if tokenIndex == 0 {
			startBook(documents, book)
			previousBook = book
			continue
		}
		if book == previousBook {
			continue
		}
		appendParagraph(documents, string(runes[paragraphStart:start]))
		startBook(documents, book)
		paragraphStart = start
		previousBook = book
	}
	appendParagraph(documents, string(runes[paragraphStart:]))
	return nil
}

// startBook adds the first spine file for a book, or keeps the open one when it
// is already that book.
func startBook(documents *[]spineDocument, book string) {
	if len(*documents) == 0 {
		*documents = append(*documents, spineDocument{Book: book, Label: bookLabel(book)})
		return
	}
	last := &(*documents)[len(*documents)-1]
	if last.Book == book {
		return
	}
	*documents = append(*documents, spineDocument{Book: book, Label: bookLabel(book)})
}

// appendParagraph adds a non-empty segment to the open file.
func appendParagraph(documents *[]spineDocument, text string) {
	if text == "" {
		return
	}
	last := &(*documents)[len(*documents)-1]
	last.Paragraphs = append(last.Paragraphs, norm.NFC.String(text))
}

// tokenStart is a token's start offset relative to its sentence, in runes.
func tokenStart(sentence analyzer.Sentence, tokenIndex, sentenceLength int) (int, error) {
	tokenOffset, sentenceOffset := sentence.Tokens[tokenIndex].Location.StartOffset, sentence.Location.StartOffset
	if tokenOffset < sentenceOffset {
		return 0, fmt.Errorf("classicalepub: token %d starts before its sentence", tokenIndex)
	}
	start := tokenOffset - sentenceOffset
	//nolint:gosec // sentenceLength is a non-negative rune count.
	if start > uint64(sentenceLength) {
		return 0, fmt.Errorf("classicalepub: token %d offset %d is outside its sentence", tokenIndex, start)
	}
	//nolint:gosec // start is bounded by sentenceLength, a non-negative int.
	return int(start), nil
}

// outermostComponent returns the citation's first component as written.
func outermostComponent(value string) (string, bool) {
	parsed, ok := classical.ParseCitation(value)
	if !ok || len(parsed) == 0 {
		return "", false
	}
	return parsed[0].String(), true
}

// bookLabel names a constituent book in the navigation.
func bookLabel(book string) string {
	return "Book " + book
}
