package epub

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"golang.org/x/text/unicode/norm"
)

// classicalTrace is one generated spine document read as the slice of its
// unit's text: the extractor groups that hold sentence text, and where each of
// their characters falls in the slice.
//
// A generated classical Library file spreads one Reading unit over many spine
// files and separates the slices with Book and Chapter headings. The headings
// are not unit text, so they are left out of the traced text; a position in
// them falls to the text that follows.
type classicalTrace struct {
	groups []classicalGroup
	slice  []int // the slice rune offset of each character of the traced text
	end    int   // the exclusive end of the slice, for a position just past its last character
}

// classicalGroup is one extractor group's place in a classicalTrace. A group
// that holds no sentence text, a heading or an empty one, has no start.
type classicalGroup struct {
	start   int
	leading int
	length  int
}

// textOffset is where the mark's character falls in the traced text, and false
// when the character is in a group the slice does not hold.
func (t classicalTrace) textOffset(mark textMark) (int, bool) {
	if mark.group < 0 || mark.group >= len(t.groups) {
		return 0, false
	}
	group := t.groups[mark.group]
	if group.start < 0 {
		return 0, false
	}
	offset := group.start + max(0, min(mark.offset-group.leading, group.length))
	if offset > len(t.slice) {
		return 0, false
	}
	return offset, true
}

// sliceOffset is where the character at a traced text offset falls in the
// slice. The offset one past the last character is the slice's exclusive end,
// which a Read span's end xpointer may name.
func (t classicalTrace) sliceOffset(offset int) (int, bool) {
	if offset == len(t.slice) {
		return t.end, true
	}
	if offset < 0 || offset > len(t.slice) {
		return 0, false
	}
	return t.slice[offset], true
}

// LocateClassicalPosition finds the character an xpointer points at in the
// slice of the unit text one generated classical Library file's spine document
// holds. The file spreads the Book's one Reading unit over many spine files, so
// the slice is that file's part of the unit's text, in the unit's rune offsets.
//
// It walks the spine document as LocatePosition does and shares its xpointer
// parsing and crengine wrapper fallbacks. The traced text is the document's
// sentence groups, which is checked against sliceText after NFC and whitespace
// collapsing: a file whose text does not reproduce its slice, or that the
// extractor cannot read, places nothing. The margin numbers are CSS attr()
// content and never enter the text.
func LocateClassicalPosition(data []byte, spineIndex uint64, xpointer, sliceText string) (PositionLocation, error) {
	steps, ok := parseXPointer(spineIndex, xpointer)
	if !ok {
		return unitLocation, nil
	}
	document, err := readSpineDocument(data, spineIndex)
	if err != nil || document == nil {
		return unitLocation, err
	}
	walk, err := walkSpineDocument(document, baseMarkupConvention{})
	if err != nil {
		return unitLocation, err
	}
	trace, ok := newClassicalTrace(walk, sliceText)
	if !ok {
		return unitLocation, nil
	}
	return walk.locateClassical(steps, trace), nil
}

// newClassicalTrace builds the trace of a spine document's sentence groups
// against the slice of the unit text the file holds. ok is false when the
// sentence text does not reproduce the slice after NFC and whitespace
// collapsing.
func newClassicalTrace(walk spineWalk, sliceText string) (classicalTrace, bool) {
	text, groups := sentenceTrace(walk)
	slice, ok := sliceOffsets(string(text), sliceText)
	if !ok {
		return classicalTrace{}, false
	}
	return classicalTrace{groups: groups, slice: slice, end: utf8.RuneCountInString(sliceText)}, true
}

// sentenceTrace is the text of a spine document's sentence groups, joined as
// the extractor joins a unit, and each extractor group's place in it. The trace
// records a group for every flush; the document keeps only the groups that hold
// text, so the two are walked together.
func sentenceTrace(walk spineWalk) ([]rune, []classicalGroup) {
	var text []rune
	groups := make([]classicalGroup, len(walk.trace.groups))
	kept := 0
	for index, span := range walk.trace.groups {
		groups[index] = classicalGroup{start: -1, leading: span.leading, length: span.length}
		if span.length == 0 {
			continue
		}
		group := walk.groups[kept]
		kept++
		if group.heading {
			continue
		}
		if len(text) > 0 {
			text = append(text, []rune(groupSeparator)...)
		}
		groups[index].start = len(text)
		text = append(text, []rune(group.text)...)
	}
	return text, groups
}

// sliceOffsets maps each character of the traced text to the rune offset in the
// slice it corresponds to, after NFC and whitespace collapsing. ok is false when
// the traced text does not reproduce the slice.
func sliceOffsets(traced, sliceText string) ([]int, bool) {
	if cleanSpace(norm.NFC.String(traced)) != cleanSpace(norm.NFC.String(sliceText)) {
		return nil, false
	}
	normalized, source := nfcRuneOffsets(sliceText)
	return mapSliceOffsets([]rune(traced), []rune(normalized), source)
}

// mapSliceOffsets maps each rune of traced to the rune of slice it corresponds
// to, collapsing whitespace runs on both sides into one place.
func mapSliceOffsets(traced, slice []rune, source []int) ([]int, bool) {
	offsets := make([]int, len(traced))
	next := 0
	for index := 0; index < len(traced); {
		if isSourceSpace(traced[index]) {
			if next >= len(slice) || !isSourceSpace(slice[next]) {
				return nil, false
			}
			offset := source[next]
			next = spaceRunEnd(slice, next)
			for ; index < len(traced) && isSourceSpace(traced[index]); index++ {
				offsets[index] = offset
			}
			continue
		}
		if next >= len(slice) || slice[next] != traced[index] {
			return nil, false
		}
		offsets[index] = source[next]
		index++
		next++
	}
	if !onlySpace(slice[next:]) {
		return nil, false
	}
	return offsets, true
}

// spaceRunEnd is the index just past the run of whitespace that starts at
// index.
func spaceRunEnd(runes []rune, index int) int {
	for index < len(runes) && isSourceSpace(runes[index]) {
		index++
	}
	return index
}

// onlySpace reports whether the runes are whitespace alone.
func onlySpace(runes []rune) bool {
	for _, r := range runes {
		if !isSourceSpace(r) {
			return false
		}
	}
	return true
}

// nfcRuneOffsets normalizes text to NFC and reports, for each rune of the
// normalized text, the rune offset in text it starts at.
func nfcRuneOffsets(text string) (string, []int) {
	var normalized strings.Builder
	offsets := make([]int, 0, len([]rune(text)))
	var iter norm.Iter
	iter.InitString(norm.NFC, text)
	sourceRune := 0
	for !iter.Done() {
		start := iter.Pos()
		segment := iter.Next()
		if len(segment) == 0 {
			break
		}
		normalized.Write(segment)
		offsets = append(offsets, segmentSourceOffsets(text[start:iter.Pos()], sourceRune)...)
		sourceRune += utf8.RuneCountInString(text[start:iter.Pos()])
	}
	return normalized.String(), offsets
}

// segmentSourceOffsets reports, for each rune of a segment's NFC form, the rune
// offset in the segment it starts at. A segment may keep several runes, such as
// a Greek vowel with an accent that has no precomposed form; each then maps to
// its own source rune rather than all to the segment's first.
func segmentSourceOffsets(segment string, base int) []int {
	runes := []rune(segment)
	offsets := make([]int, 0, len(runes))
	produced := 0
	for index := range runes {
		count := utf8.RuneCountInString(norm.NFC.String(string(runes[:index+1])))
		for produced < count {
			offsets = append(offsets, base+index)
			produced++
		}
	}
	return offsets
}

// locateClassical places the path in the traced sentence text, by the same
// fallbacks as locate: the exact path, the path without crengine's wrappers,
// then the deepest element of the path the document has. Each is mapped to the
// slice through the trace.
func (w spineWalk) locateClassical(target xpointerPath, trace classicalTrace) PositionLocation {
	steps := func(steps []xpointerStep, offset int) PositionLocation {
		return w.locateClassicalSteps(steps, offset, trace)
	}
	element := func(steps []xpointerStep) PositionLocation {
		return w.locateClassicalElement(steps, trace)
	}
	return w.locateWith(target, steps, element)
}

// locateClassicalSteps is the slice offset of the character the steps and
// offset name, or unit precision. A character in a heading is not slice text,
// so it is no match.
func (w spineWalk) locateClassicalSteps(steps []xpointerStep, offset int, trace classicalTrace) PositionLocation {
	mark, ok := w.characterMarkAt(steps, offset)
	if !ok {
		return unitLocation
	}
	traced, ok := trace.textOffset(mark)
	if !ok {
		return unitLocation
	}
	slice, ok := trace.sliceOffset(traced)
	if !ok {
		return unitLocation
	}
	return PositionLocation{Offset: slice, Precision: domain.PositionPrecisionExact}
}

// locateClassicalElement is the start of the sentence text of the deepest
// element of the path the document has, or of the text after a heading: a
// heading holds no slice text, so a position in it is placed at the text that
// follows. An element the path names that holds no text resolves like
// locateElement: to where the next slice text begins, or to the end of the
// slice when none follows. The html and body elements alone are no place, as in
// locateElement.
func (w spineWalk) locateClassicalElement(steps []xpointerStep, trace classicalTrace) PositionLocation {
	chain := w.elementChain(steps)
	if len(chain) < 3 {
		return unitLocation
	}
	deepest := chain[len(chain)-1]
	if location, ok := w.classicalElementText(deepest, trace); ok {
		return location
	}
	// Only an element with no text at all takes the empty-element rule: a
	// heading's text is no slice text, but it is still text, so a position in a
	// nonempty trailing heading keeps the old fallback.
	if _, hasText := w.firstCharacter(deepest); !hasText && namesExistingElement(chain, steps) {
		if traced, ok := w.firstClassicalCharacterAfter(deepest, trace); ok {
			if location, ok := classicalElementLocation(trace, traced); ok {
				return location
			}
		}
		return PositionLocation{Offset: trace.end, Precision: domain.PositionPrecisionElement}
	}
	for index := len(chain) - 1; index >= 2; index-- {
		if location, ok := w.classicalElementText(chain[index], trace); ok {
			return location
		}
	}
	return unitLocation
}

// classicalElementText is the start of a node's own sentence text, or the text
// after a heading, mapped to the slice.
func (w spineWalk) classicalElementText(node *domNode, trace classicalTrace) (PositionLocation, bool) {
	traced, ok := w.firstClassicalCharacter(node, trace)
	if !ok && isHeadingElement(node.name) {
		traced, ok = w.firstClassicalCharacterAfter(node, trace)
	}
	if !ok {
		return unitLocation, false
	}
	return classicalElementLocation(trace, traced)
}

// classicalElementLocation is where a traced character falls in the slice, at
// element precision.
func classicalElementLocation(trace classicalTrace, traced int) (PositionLocation, bool) {
	slice, ok := trace.sliceOffset(traced)
	if !ok {
		return unitLocation, false
	}
	return PositionLocation{Offset: slice, Precision: domain.PositionPrecisionElement}, true
}

// firstClassicalCharacter is where the first sentence character below node
// falls in the traced text. Heading text is not sentence text, so a heading's
// own group is passed over. Node itself may be the text node, as a sibling of
// an empty element puts its text.
func (w spineWalk) firstClassicalCharacter(node *domNode, trace classicalTrace) (int, bool) {
	if node.name == "" {
		return w.firstClassicalTextNode(node, trace)
	}
	for _, kid := range node.children {
		if kid.name == "" {
			if traced, ok := w.firstClassicalTextNode(kid, trace); ok {
				return traced, true
			}
			continue
		}
		if traced, ok := w.firstClassicalCharacter(kid, trace); ok {
			return traced, true
		}
	}
	return 0, false
}

// firstClassicalTextNode is where a text node's first sentence character falls
// in the traced text, or false when the node holds none. A text node that is
// space alone, including the non-breaking spaces the extractor trims, holds no
// character of the slice.
func (w spineWalk) firstClassicalTextNode(node *domNode, trace classicalTrace) (int, bool) {
	if whitespaceOnly(node.text) || onlySpace(node.text) {
		return 0, false
	}
	mark, ok := w.characterMark(node, 0)
	if !ok {
		return 0, false
	}
	return trace.textOffset(mark)
}

// firstClassicalCharacterAfter is where the first sentence character after node
// in document order falls in the traced text. A heading holds none, so its
// position falls to the text that follows it.
func (w spineWalk) firstClassicalCharacterAfter(node *domNode, trace classicalTrace) (int, bool) {
	for parent := node.parent; parent != nil; parent = parent.parent {
		index := indexOf(parent.children, node)
		if index < 0 {
			continue
		}
		for _, sibling := range parent.children[index+1:] {
			if traced, ok := w.firstClassicalCharacter(sibling, trace); ok {
				return traced, true
			}
		}
		node = parent
	}
	return 0, false
}

// indexOf is the position of node among its parent's children.
func indexOf(nodes []*domNode, node *domNode) int {
	for index, candidate := range nodes {
		if candidate == node {
			return index
		}
	}
	return -1
}

// PlaceClassicalPosition is LocateClassicalPosition followed by the choice of
// the unit's sentence at the located offset. The located offset is in the
// slice, so sliceStart shifts it into the unit. A position placed at unit
// precision, a unit with no sentences and a file that cannot be read as an EPUB
// each keep unit precision, so one unreadable file never keeps its reports from
// anchoring to a chapter.
func PlaceClassicalPosition(data []byte, spineIndex uint64, xpointer, sliceText string, sliceStart int64, sentences []domain.SentenceSpan) (domain.PositionPlace, error) {
	unit := domain.PositionPlace{Precision: domain.PositionPrecisionUnit}
	location, err := LocateClassicalPosition(data, spineIndex, xpointer, sliceText)
	if errors.Is(err, ErrInvalidEPUB) {
		return unit, nil
	}
	if err != nil || location.Precision == domain.PositionPrecisionUnit {
		return unit, err
	}
	point := sliceStart + int64(location.Offset)
	sentence, found := domain.ChooseSentence(sentences, point)
	if !found {
		return unit, nil
	}
	return domain.PositionPlace{Precision: location.Precision, Offset: point, Ordinal: sentence.Ordinal}, nil
}
