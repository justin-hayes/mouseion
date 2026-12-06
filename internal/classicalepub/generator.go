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

// TextRange is the unit rune span one text spine file holds. SpineIndex is the
// file's zero-based position in the package spine: the title page and imprint
// come before the text files and the colophon after them.
type TextRange struct {
	SpineIndex  int
	StartOffset uint64
	EndOffset   uint64
}

// Generate renders the EPUB bytes for one cut and reports the range of the
// unit's text each text spine file holds.
func Generate(in Input) ([]byte, []TextRange, error) {
	if err := validate(in); err != nil {
		return nil, nil, err
	}
	spine, err := buildSpine(in)
	if err != nil {
		return nil, nil, err
	}
	ranges, err := spineTextRanges(spine, unitTextEnd(in.Unit))
	if err != nil {
		return nil, nil, err
	}
	data, err := render(in, spine)
	return data, ranges, err
}

// unitTextEnd is the unit's text end, the end offset of its last sentence.
func unitTextEnd(unit ancientgreek.PreparedUnit) uint64 {
	sentences := unit.Result.Sentences
	if len(sentences) == 0 {
		return 0
	}
	return sentences[len(sentences)-1].Location.EndOffset
}

// spineTextRanges maps the text spine files to the contiguous unit ranges they
// hold. The first file starts at the unit's start, each later file starts where
// its content starts, and the last ends at the unit's text end. The front and
// back matter have no range.
func spineTextRanges(spine []*spineDocument, unitEnd uint64) ([]TextRange, error) {
	ranges := make([]TextRange, len(spine))
	for index, document := range spine {
		start := document.startOffset
		if index == 0 {
			start = 0
		}
		end := unitEnd
		if index+1 < len(spine) {
			end = spine[index+1].startOffset
		}
		if start >= end {
			return nil, fmt.Errorf("classicalepub: spine file %d holds no text", index+1)
		}
		ranges[index] = TextRange{
			SpineIndex:  frontMatterSpineFiles + index,
			StartOffset: start,
			EndOffset:   end,
		}
	}
	return ranges, nil
}

// frontMatterSpineFiles is how many files precede the text files in the spine:
// the title page and the imprint.
const frontMatterSpineFiles = 2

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
	case len(in.Unit.SpeakerLabels) != 0 && len(in.Unit.SpeakerLabels) != len(in.Unit.Result.Sentences):
		return fmt.Errorf("classicalepub: the cut has %d sentences and %d speaker labels", len(in.Unit.Result.Sentences), len(in.Unit.SpeakerLabels))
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
