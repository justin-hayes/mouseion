package epub

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// PositionLocation is where a KOReader xpointer falls in the text a locator
// reads: a code-point offset into that text with the precision it was matched
// at (exact, unwrapped or element), or unit precision with no offset when
// nothing of the xpointer's path is in the document.
type PositionLocation struct {
	Offset    int
	Precision domain.PositionPrecision
}

var unitLocation = PositionLocation{Precision: domain.PositionPrecisionUnit}

// LocatePosition finds the character an xpointer points at in one unit of a
// content revision. It re-walks the unit's spine document under the extraction
// contract and the matched Markup convention the snapshot recorded, so the
// offset is in the very text the analysis read. The path and the text() index
// are matched in crengine's convention: an element step counts the same-named
// siblings, a text() step counts the element's text children, and a
// whitespace-only text node is not counted. unitText is the stored text of the
// unit; it guards against an extractor that has drifted from the one that wrote
// the snapshot.
//
// A path that does not match exactly falls back in steps: without the
// wrapper elements crengine adds (unwrapped), then to the start of the text of
// the deepest element of the path the document has (element). An element the
// path names that holds no text of its own resolves to where the next text in
// the unit begins, or to the end of the unit's text when none follows: a
// Calibre-converted chapter often ends in empty padding paragraphs, and a
// Device position on one is at the chapter's end, not nowhere in it. Anything
// else is unit precision with no error: a contract version it cannot reproduce,
// a recorded Markup convention this build does not know, a malformed xpointer,
// a path with no element below body in the document, a spine item with no
// unit, or a re-walk that does not reproduce unitText. An error is returned
// only when the revision cannot be read as an EPUB.
func LocatePosition(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string) (PositionLocation, error) {
	if contract != domain.ExtractedUnitsSchemaVersionV2 {
		return unitLocation, nil
	}
	convention, known := markupConventionForRecorded(matched)
	if !known {
		return unitLocation, nil
	}
	steps, ok := parseXPointer(spineIndex, xpointer)
	if !ok {
		return unitLocation, nil
	}
	document, err := readSpineDocument(data, spineIndex)
	if err != nil || document == nil {
		return unitLocation, err
	}
	walk, err := walkSpineDocument(document, convention)
	if err != nil {
		return unitLocation, err
	}
	if documentText(walk.groups) != unitText {
		return unitLocation, nil
	}
	return walk.locate(steps, len([]rune(unitText))), nil
}

// xpointerStep is one step of an xpointer path: an element with its 1-based
// index among same-named siblings, or the text() step with its index.
type xpointerStep struct {
	name  string // lower case; "text()" for the text step
	index int    // 0 when the step names no index
}

// xpointerPath is the steps below the DocFragment, with the character offset in
// the text node the last step names. offset is -1 for none.
type xpointerPath struct {
	steps  []xpointerStep
	offset int
}

var (
	elementStepPattern = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_:-]*)(?:\[(\d{1,9})\])?$`)
	textStepPattern    = regexp.MustCompile(`^text\(\)(?:\[(\d{1,9})\])?$`)
	offsetPattern      = regexp.MustCompile(`\.(\d{1,9})$`)
)

// parseXPointer reads the path below DocFragment[spineIndex+1]. It is false for
// anything that is not a well-formed path in that fragment.
func parseXPointer(spineIndex uint64, xpointer string) (xpointerPath, bool) {
	fragment, err := domain.ParseDocFragment(xpointer)
	if err != nil || fragment != spineIndex {
		return xpointerPath{}, false
	}
	_, rest, _ := strings.Cut(strings.TrimPrefix(xpointer, "/body/DocFragment["), "]")
	target := xpointerPath{offset: -1}
	if match := offsetPattern.FindStringSubmatchIndex(rest); match != nil {
		offset, convErr := strconv.Atoi(rest[match[2]:match[3]])
		if convErr != nil {
			return xpointerPath{}, false
		}
		target.offset, rest = offset, rest[:match[0]]
	}
	rest = strings.TrimPrefix(rest, "/")
	if rest == "" {
		return xpointerPath{}, false
	}
	for raw := range strings.SplitSeq(rest, "/") {
		step, ok := parseStep(raw)
		if !ok {
			return xpointerPath{}, false
		}
		target.steps = append(target.steps, step)
	}
	return target, true
}

func parseStep(raw string) (xpointerStep, bool) {
	if match := textStepPattern.FindStringSubmatch(raw); match != nil {
		return stepWithIndex("text()", match[1])
	}
	if match := elementStepPattern.FindStringSubmatch(raw); match != nil {
		return stepWithIndex(strings.ToLower(match[1]), match[2])
	}
	return xpointerStep{}, false
}

func stepWithIndex(name, index string) (xpointerStep, bool) {
	if index == "" {
		return xpointerStep{name: name}, true
	}
	n, err := strconv.Atoi(index)
	if err != nil || n < 1 {
		return xpointerStep{}, false
	}
	return xpointerStep{name: name, index: n}, true
}

// readSpineDocument is the XHTML of the spine item, or nil when the item has no
// unit: it is non-linear, navigation, not XHTML, or past the spine's end.
func readSpineDocument(data []byte, spineIndex uint64) ([]byte, error) {
	files, err := openEPUB(data)
	if err != nil {
		return nil, err
	}
	pkg, opfPath, err := readPackage(files)
	if err != nil {
		return nil, err
	}
	items, err := indexManifest(pkg.Manifest)
	if err != nil {
		return nil, err
	}
	if spineIndex >= uint64(len(pkg.Spine)) {
		return nil, nil
	}
	ref := pkg.Spine[spineIndex]
	item, ok := items[ref.IDRef]
	if !ok || strings.EqualFold(ref.Linear, "no") || item.MediaType != "application/xhtml+xml" || hasNavProperty(item.Properties) {
		return nil, nil
	}
	name, err := resolveResourcePath(path.Dir(opfPath), item.Href)
	if err != nil || files[name] == nil {
		return nil, nil //nolint:nilerr // an unresolvable href has no unit either
	}
	return readFile(files[name])
}

// domNode is one node of the spine document's tree: an element with children,
// or a text node with the token it came from.
type domNode struct {
	name     string // lower case; empty for a text node
	children []*domNode
	parent   *domNode
	token    int
	text     []rune // a text node's source characters
}

// spineWalk is the document's tree, with the unit text the extractor made of it
// and where each source character landed.
type spineWalk struct {
	root   *domNode
	groups []v2Group
	trace  *textTrace
}

// walkSpineDocument builds the tree of the document and runs the v2 extractor
// under the given Markup convention over the same tokens, tracing where every
// text character lands.
func walkSpineDocument(document []byte, convention MarkupConvention) (spineWalk, error) {
	decoder := xml.NewDecoder(strings.NewReader(xhtmlEntityReplacer.Replace(string(document))))
	extractor := newXHTMLV2ExtractorWithConvention(convention)
	extractor.trace = newTextTrace()
	root := &domNode{}
	stack := []*domNode{root}
	for token := 0; ; token++ {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return spineWalk{}, fmt.Errorf("malformed XHTML or unsupported encoding: %w", err)
		}
		extractor.trace.token = token
		switch value := tok.(type) {
		case xml.StartElement:
			node := &domNode{name: strings.ToLower(value.Name.Local), parent: stack[len(stack)-1]}
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, node)
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			node := &domNode{token: token, text: []rune(string(value)), parent: stack[len(stack)-1]}
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, node)
		}
		extractor.visit(tok)
	}
	extractor.flush()
	return spineWalk{root: root, groups: extractor.groups, trace: extractor.trace}, nil
}

// crengineWrappers are the elements crengine puts into its own tree around
// content, which the XHTML does not have.
var crengineWrappers = map[string]bool{"autoboxing": true, "floatbox": true, "inlinebox": true, "rubybox": true, "pseudoelem": true}

// locate places the path and offset in the unit text, by the first of these
// that matches: the exact path (exact); the path without crengine's wrapper
// elements (unwrapped); the deepest element of the path that the document has,
// at the start of its text (element). It is unit precision when none does.
// unitEnd is the unit text's length, where an element with no text and no text
// after it places.
func (w spineWalk) locate(target xpointerPath, unitEnd int) PositionLocation {
	return w.locateWith(target, w.locateSteps, func(steps []xpointerStep) PositionLocation {
		return w.locateElement(steps, unitEnd)
	})
}

// locateWith is locate over the two locators a caller brings: steps places a
// character step and its offset, and element places the start of an element's
// text. The classical locator supplies locators that read only the sentence
// groups of the spine document.
func (w spineWalk) locateWith(target xpointerPath, steps func([]xpointerStep, int) PositionLocation, element func([]xpointerStep) PositionLocation) PositionLocation {
	if len(target.steps) == 0 {
		return unitLocation
	}
	if location := steps(target.steps, target.offset); location.Precision == domain.PositionPrecisionExact {
		return location
	}
	unwrapped := make([]xpointerStep, 0, len(target.steps))
	for _, step := range target.steps {
		if !crengineWrappers[step.name] {
			unwrapped = append(unwrapped, step)
		}
	}
	if len(unwrapped) != len(target.steps) {
		if location := steps(unwrapped, target.offset); location.Precision == domain.PositionPrecisionExact {
			location.Precision = domain.PositionPrecisionUnwrapped
			return location
		}
	}
	return element(unwrapped)
}

// locateSteps is the character the steps and offset name, or unit precision.
func (w spineWalk) locateSteps(steps []xpointerStep, offset int) PositionLocation {
	mark, ok := w.characterMarkAt(steps, offset)
	if !ok {
		return unitLocation
	}
	unit, ok := w.trace.unitOffset(mark)
	if !ok {
		return unitLocation
	}
	return PositionLocation{Offset: unit, Precision: domain.PositionPrecisionExact}
}

// characterMarkAt is the trace mark the element steps and text step name at
// offset, or false when they name no character of the document.
func (w spineWalk) characterMarkAt(steps []xpointerStep, offset int) (textMark, bool) {
	if offset < 0 || len(steps) < 2 || steps[len(steps)-1].name != "text()" {
		return textMark{}, false // an element, or no character
	}
	chain := w.elementChain(steps[:len(steps)-1])
	if len(chain) != len(steps) { // the html node and one per step
		return textMark{}, false
	}
	text := textChild(chain[len(chain)-1], steps[len(steps)-1])
	if text == nil {
		return textMark{}, false
	}
	return w.characterMark(text, offset)
}

// elementChain is the html node and the nodes the leading element steps name,
// stopping at the first step the document does not have or at a text() step.
func (w spineWalk) elementChain(steps []xpointerStep) []*domNode {
	node := child(w.root, xpointerStep{name: "html", index: 1})
	if node == nil {
		return nil
	}
	chain := []*domNode{node}
	for _, step := range steps {
		if step.name == "text()" {
			break
		}
		if node = child(node, step); node == nil {
			break
		}
		chain = append(chain, node)
	}
	return chain
}

// locateElement is the start of the text of the deepest element of the path the
// document has. An element's text starts at the first character any text node
// below it emits, so a div whose first child is a paragraph starts where that
// paragraph does; an element with no text at all gives way to the text that
// follows it, or to the end of the unit when none follows. The html and body
// elements alone are no place: the start of the body is the chapter's first
// sentence, which the position is not known to be in.
func (w spineWalk) locateElement(steps []xpointerStep, unitEnd int) PositionLocation {
	chain := w.elementChain(steps)
	if len(chain) < 3 {
		return unitLocation
	}
	deepest := chain[len(chain)-1]
	if offset, ok := w.firstCharacter(deepest); ok {
		return PositionLocation{Offset: offset, Precision: domain.PositionPrecisionElement}
	}
	if !namesExistingElement(chain, steps) {
		// A path that does not end at an element the document has keeps the old
		// fallback: the nearest element of the path with text.
		for index := len(chain) - 1; index >= 2; index-- {
			if offset, ok := w.firstCharacter(chain[index]); ok {
				return PositionLocation{Offset: offset, Precision: domain.PositionPrecisionElement}
			}
		}
		return unitLocation
	}
	// The path names an element with no text: where the next text begins, or
	// the end of the unit when no text follows it.
	if offset, ok := w.firstCharacterAfter(deepest); ok {
		return PositionLocation{Offset: min(offset, unitEnd), Precision: domain.PositionPrecisionElement}
	}
	return PositionLocation{Offset: unitEnd, Precision: domain.PositionPrecisionElement}
}

// namesExistingElement reports whether the path ends at an element step and the
// document has every element the path names. A path whose last step is missing
// is not the element the xpointer names, so it keeps the old fallback.
func namesExistingElement(chain []*domNode, steps []xpointerStep) bool {
	return endsWithElementStep(steps) && len(chain) == len(steps)+1
}

// endsWithElementStep reports whether the path's last step names an element,
// rather than a text node.
func endsWithElementStep(steps []xpointerStep) bool {
	return len(steps) > 0 && steps[len(steps)-1].name != "text()"
}

// firstCharacter is where the first text node below node that the extractor
// kept puts its first character. Node itself may be the text node, as a
// sibling of an empty element puts its text.
func (w spineWalk) firstCharacter(node *domNode) (int, bool) {
	if node.name == "" {
		return w.firstTextNodeCharacter(node)
	}
	for _, kid := range node.children {
		if kid.name == "" {
			if offset, ok := w.firstTextNodeCharacter(kid); ok {
				return offset, true
			}
			continue
		}
		if offset, ok := w.firstCharacter(kid); ok {
			return offset, true
		}
	}
	return 0, false
}

// firstTextNodeCharacter is where a text node the extractor kept puts its first
// character, or false when the node is whitespace alone, including the
// non-breaking spaces the extractor trims, or was skipped.
func (w spineWalk) firstTextNodeCharacter(node *domNode) (int, bool) {
	if whitespaceOnly(node.text) || onlySpace(node.text) {
		return 0, false
	}
	if location := w.locateCharacter(node); location.Precision == domain.PositionPrecisionExact {
		return location.Offset, true
	}
	return 0, false
}

// firstCharacterAfter is where the first text after node in document order
// begins, or false when no text follows it in the unit. It walks node's
// following siblings at each level up, so an empty element that ends its parent
// gives way to the text after the parent.
func (w spineWalk) firstCharacterAfter(node *domNode) (int, bool) {
	for parent := node.parent; parent != nil; parent = parent.parent {
		index := indexOf(parent.children, node)
		if index < 0 {
			continue
		}
		for _, sibling := range parent.children[index+1:] {
			if offset, ok := w.firstCharacter(sibling); ok {
				return offset, true
			}
		}
		node = parent
	}
	return 0, false
}

// child is the element child the step names. An omitted index is only valid for
// a sole sibling of that name, as crengine writes it.
func child(parent *domNode, step xpointerStep) *domNode {
	var same []*domNode
	for _, node := range parent.children {
		if node.name == step.name {
			same = append(same, node)
		}
	}
	if step.index == 0 {
		if len(same) != 1 {
			return nil
		}
		return same[0]
	}
	if step.index > len(same) {
		return nil
	}
	return same[step.index-1]
}

// textChild is the text node a text() step names, counting only the element's
// text children that are not whitespace alone.
func textChild(parent *domNode, step xpointerStep) *domNode {
	var counted []*domNode
	for _, node := range parent.children {
		if node.name == "" && !whitespaceOnly(node.text) {
			counted = append(counted, node)
		}
	}
	if step.index == 0 {
		if len(counted) != 1 {
			return nil
		}
		return counted[0]
	}
	if step.index > len(counted) {
		return nil
	}
	return counted[step.index-1]
}

func whitespaceOnly(text []rune) bool {
	for _, r := range text {
		if !isCrengineSpace(r) {
			return false
		}
	}
	return true
}

// isCrengineSpace is the whitespace crengine collapses in a text node: not the
// no-break space, which it keeps as a character.
func isCrengineSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
}

// characterMark is the trace mark the character at offset of the text node
// lands at: one past the character it lands on, so an offset just past a
// character lands just past it. ok is false when the extractor skipped the node
// or the offset is past its collapsed text.
func (w spineWalk) characterMark(node *domNode, offset int) (textMark, bool) {
	marks := w.trace.marks[node.token]
	if len(marks) != len(node.text) {
		return textMark{}, false // text the extractor skipped, such as a script's
	}
	source := make([]int, 0, len(node.text)) // source index of each collapsed character
	for i, r := range node.text {
		if isCrengineSpace(r) && i > 0 && isCrengineSpace(node.text[i-1]) {
			continue
		}
		source = append(source, i)
	}
	if offset > len(source) {
		return textMark{}, false
	}
	var mark textMark
	var past int
	switch {
	case offset < len(source):
		mark = marks[source[offset]]
	default:
		// The end of the node: just after its last character.
		last := len(node.text) - 1
		mark = marks[last]
		if !isSourceSpace(node.text[last]) {
			past = 1
		}
	}
	mark.offset += past
	return mark, true
}

// locateCharacter places the first character of the text node in the unit text.
// crengine collapses a run of whitespace in a text node to one space, so an
// offset into the node is counted over the collapsed text and mapped back to
// the source.
func (w spineWalk) locateCharacter(node *domNode) PositionLocation {
	mark, ok := w.characterMark(node, 0)
	if !ok {
		return unitLocation
	}
	unit, ok := w.trace.unitOffset(mark)
	if !ok {
		return unitLocation
	}
	return PositionLocation{Offset: unit, Precision: domain.PositionPrecisionExact}
}

// PlacePosition is LocatePosition followed by the choice of the unit's sentence
// at the located offset. A position placed at unit precision, a unit with no sentences
// and a revision that cannot be read as an EPUB at all each keep unit precision,
// so one unreadable file never keeps its reports from anchoring to a chapter.
func PlacePosition(data []byte, spineIndex uint64, xpointer string, contract int, matched domain.MatchedConvention, unitText string, sentences []domain.SentenceSpan) (domain.PositionPlace, error) {
	unit := domain.PositionPlace{Precision: domain.PositionPrecisionUnit}
	location, err := LocatePosition(data, spineIndex, xpointer, contract, matched, unitText)
	if errors.Is(err, ErrInvalidEPUB) {
		return unit, nil
	}
	if err != nil || location.Precision == domain.PositionPrecisionUnit {
		return unit, err
	}
	sentence, found := domain.ChooseSentence(sentences, int64(location.Offset))
	if !found {
		return unit, nil
	}
	return domain.PositionPlace{Precision: location.Precision, Offset: int64(location.Offset), Ordinal: sentence.Ordinal}, nil
}
