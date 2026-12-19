package epub

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// groupSeparator joins source groups in the unit text. A block boundary, a
// blank line and <hr> all contribute the same separator.
const groupSeparator = "\n\n"

// relativeRoleSpan is one role span relative to the text of the group that
// records it. Extraction converts it into a unit-relative domain.UnitRoleSpan.
type relativeRoleSpan struct {
	role  domain.SourceStructureRole
	start int
	end   int
}

// v2Group is one source group: a block's exact text, its nested role spans and
// whether the group is a heading.
type v2Group struct {
	text    string
	spans   []relativeRoleSpan
	heading bool
}

// xhtmlV2Document is one extracted document under the v2 contract.
type xhtmlV2Document struct {
	groups              []v2Group
	title               string
	conventionAncillary bool
}

// conventionAncillaryScan applies a convention's Ancillary unit rule to one
// content document (ADR 0203 §2): the unit is ancillary when it has at least
// one paragraph with non-whitespace text, and every paragraph with
// non-whitespace text carries at least one class, all accepted by the
// convention's AncillaryClass.
type conventionAncillaryScan struct {
	open         []openConventionParagraph
	depth        int
	hasParagraph bool
	allAncillary bool
}

// openConventionParagraph is one open <p> observed for the Ancillary unit rule.
type openConventionParagraph struct {
	depth   int
	classes []string
	text    bool
}

// v2Block is one block context on the extractor's open-element stack. The root
// context has no tag and no role.
type v2Block struct {
	tag          string
	element      ConventionElement
	boundary     BlockBoundary
	heading      bool
	titleHeading bool
	role         domain.SourceStructureRole
	// start is the rune offset in the current group where the block began.
	start int
}

// openSpan is one open inline element relative to the current group. A
// non-role span carries an empty role so its end tag never closes an enclosing
// role span.
type openSpan struct {
	tag   string
	role  domain.SourceStructureRole
	style ConventionInlineStyle
	start int
}

// xhtmlV2Extractor applies one Markup convention to one XHTML document. Text,
// breaks and role offsets share one code-point basis.
type xhtmlV2Extractor struct {
	convention MarkupConvention
	blocks     []v2Block
	text       []rune
	styles     []ConventionInlineStyle
	spans      []relativeRoleSpan
	openSpans  []openSpan
	skip       int
	groups     []v2Group
	title      string
	// trace, when set, records where each source character lands in its group.
	// The position locator sets it; extraction leaves it nil.
	trace *textTrace
	// pending carries the block context of an open group-start block that has
	// ended while its group remains open for following line continuations.
	pending *v2Block
	// openPassage holds the line-continuation blocks whose resolution reported
	// a passage continuing into following lines of the same group.
	openPassage *openPassage
	// ancillary tracks the convention's Ancillary unit rule for this document.
	ancillary conventionAncillaryScan
}

// openPassage collects the blocks of a passage a convention reported as
// continuing across consecutive source lines of one line group.
type openPassage struct {
	blocks []pendingPassageBlock
}

// pendingPassageBlock is one line-continuation block held while a passage is
// open: its block context and its own resolution, used when the passage never
// closes before the group ends.
type pendingPassageBlock struct {
	block      v2Block
	resolution BlockResolution
}

func newXHTMLV2ExtractorWithConvention(convention MarkupConvention) *xhtmlV2Extractor {
	if convention == nil {
		convention = baseMarkupConvention{}
	}
	return &xhtmlV2Extractor{
		convention: convention,
		blocks:     []v2Block{{}},
		ancillary:  conventionAncillaryScan{allAncillary: true},
	}
}

// extractXHTMLV2 extracts one XHTML document under the v2 contract and the
// given Markup convention.
func extractXHTMLV2(f *zip.File, convention MarkupConvention) (document xhtmlV2Document, err error) {
	if f == nil {
		return xhtmlV2Document{}, errors.New("manifest resource is missing")
	}
	r, err := f.Open()
	if err != nil {
		return xhtmlV2Document{}, err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	data, err := io.ReadAll(r)
	if err != nil {
		return xhtmlV2Document{}, err
	}
	d := xml.NewDecoder(strings.NewReader(xhtmlEntityReplacer.Replace(string(data))))
	extractor := newXHTMLV2ExtractorWithConvention(convention)
	for {
		tok, tokenErr := d.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			return xhtmlV2Document{}, fmt.Errorf("malformed XHTML or unsupported encoding: %w", tokenErr)
		}
		extractor.visit(tok)
	}
	extractor.flush()
	return xhtmlV2Document{groups: extractor.groups, title: extractor.title, conventionAncillary: extractor.conventionAncillary()}, nil
}

func (x *xhtmlV2Extractor) visit(tok xml.Token) {
	switch value := tok.(type) {
	case xml.StartElement:
		x.observeConventionStart(value)
		x.start(value)
	case xml.EndElement:
		name := strings.ToLower(value.Name.Local)
		x.observeConventionEnd(name)
		x.end(name)
	case xml.CharData:
		x.observeConventionText(value)
		if x.skip == 0 {
			x.appendText(string(value))
		}
	}
}

// observeConventionStart tracks an open element for the Ancillary unit rule.
// The rule observes every <p>, including paragraphs the convention skips as
// apparatus or that carry classes outside its block vocabulary.
func (x *xhtmlV2Extractor) observeConventionStart(element xml.StartElement) {
	x.ancillary.depth++
	if strings.ToLower(element.Name.Local) != "p" {
		return
	}
	x.ancillary.open = append(x.ancillary.open, openConventionParagraph{
		depth:   x.ancillary.depth,
		classes: classNames(element.Attr),
	})
}

// observeConventionEnd closes one open <p> and applies its contribution to the
// document's Ancillary unit rule.
func (x *xhtmlV2Extractor) observeConventionEnd(name string) {
	open := x.ancillary.open
	if name == "p" && len(open) > 0 && open[len(open)-1].depth == x.ancillary.depth {
		paragraph := open[len(open)-1]
		x.ancillary.open = open[:len(open)-1]
		x.finishConventionParagraph(paragraph)
	}
	x.ancillary.depth--
}

// observeConventionText records non-whitespace text in every open paragraph.
// Text in nested spans counts as its paragraph's text; text outside a <p>,
// such as a heading, does not count either way.
func (x *xhtmlV2Extractor) observeConventionText(data xml.CharData) {
	if len(x.ancillary.open) == 0 {
		return
	}
	hasText := false
	for _, r := range string(data) {
		if !unicode.IsSpace(r) {
			hasText = true
			break
		}
	}
	if !hasText {
		return
	}
	for index := range x.ancillary.open {
		x.ancillary.open[index].text = true
	}
}

// finishConventionParagraph folds one closed paragraph into the document's
// Ancillary rule state. A text paragraph needs a class and every one of its
// classes must be accepted; a paragraph without text does not count.
func (x *xhtmlV2Extractor) finishConventionParagraph(paragraph openConventionParagraph) {
	if !paragraph.text {
		return
	}
	x.ancillary.hasParagraph = true
	if len(paragraph.classes) == 0 {
		x.ancillary.allAncillary = false
		return
	}
	for _, class := range paragraph.classes {
		if !x.convention.AncillaryClass(class) {
			x.ancillary.allAncillary = false
			return
		}
	}
}

// conventionAncillary reports whether the document is an Ancillary unit under
// the matched producer convention. Base extraction never marks a unit.
func (x *xhtmlV2Extractor) conventionAncillary() bool {
	if x.convention.Identity() == (MarkupConventionIdentity{}) {
		return false
	}
	return x.ancillary.hasParagraph && x.ancillary.allAncillary
}

func (x *xhtmlV2Extractor) start(element xml.StartElement) {
	name := strings.ToLower(element.Name.Local)
	if x.skip > 0 {
		x.skip++
		return
	}
	described := ConventionElement{Tag: name, Classes: classNames(element.Attr)}
	if x.convention.Apparatus(described) {
		x.skip = 1
		return
	}
	switch name {
	case "br":
		x.lineBreak()
		return
	case "hr":
		x.flush()
		return
	}
	if decision, ok := x.convention.Block(described); ok {
		x.beginBlock(described, decision)
		return
	}
	role := x.convention.Inline(described)
	style := x.convention.InlineStyle(described)
	if role != "" || style != 0 || name == "span" {
		x.openSpans = append(x.openSpans, openSpan{tag: name, role: role, style: style, start: len(x.text)})
	}
}

func (x *xhtmlV2Extractor) end(name string) {
	if x.skip > 0 {
		x.skip--
		return
	}
	if name == "br" || name == "hr" {
		return
	}
	if x.hasOpenBlock(name) {
		x.endBlock(name)
		return
	}
	if _, ok := x.convention.Block(ConventionElement{Tag: name}); ok {
		x.endBlock(name)
		return
	}
	x.closeSpan(name)
}

// hasOpenBlock reports whether an open block context has the element's tag.
func (x *xhtmlV2Extractor) hasOpenBlock(name string) bool {
	for index := len(x.blocks) - 1; index >= 1; index-- {
		if x.blocks[index].tag == name {
			return true
		}
	}
	return false
}

// beginBlock applies the convention's boundary before the block and pushes its
// block context. A group start flushes the previous group first so a nested
// block never shares text with its parent; a transparent wrapper creates no
// boundary.
func (x *xhtmlV2Extractor) beginBlock(element ConventionElement, decision BlockDecision) {
	switch decision.Boundary {
	case BoundaryTransparent:
	case BoundaryLineContinuation:
		x.closeOpenSpans()
		x.continueLine()
	case BoundaryGroupStart, BoundaryStandaloneGroup:
		x.flush()
	}
	x.blocks = append(x.blocks, v2Block{
		tag:          element.Tag,
		element:      element,
		boundary:     decision.Boundary,
		heading:      isHeadingElement(element.Tag),
		titleHeading: isHeading(element.Tag),
		role:         decision.Role,
		start:        len(x.text),
	})
}

// continueLine appends the single line separator a line-continuation block
// boundary contributes. A boundary after an existing line break is a blank line
// and ends the group, as a second adjacent <br/> does.
func (x *xhtmlV2Extractor) continueLine() {
	x.trimTrailingSpaces()
	if len(x.text) == 0 {
		return
	}
	if x.text[len(x.text)-1] == '\n' {
		x.flush()
		return
	}
	x.text = append(x.text, '\n')
	x.styles = append(x.styles, 0)
}

// endBlock returns to the enclosing block context. A standalone-group block
// flushes its group while it is still the current context; a group-start,
// line-continuation or transparent block records only its own role span (and
// closes its inline spans) and leaves the group open, with a group-start block
// remembered until its group is flushed.
func (x *xhtmlV2Extractor) endBlock(name string) {
	matched := x.matchBlock(name)
	if matched < 0 {
		decision, ok := x.convention.Block(ConventionElement{Tag: name})
		if ok && decision.Boundary == BoundaryStandaloneGroup {
			x.flush()
		}
		return
	}
	top := x.blocks[len(x.blocks)-1]
	switch top.boundary {
	case BoundaryStandaloneGroup:
		x.flush()
		x.blocks = x.blocks[:matched]
		return
	case BoundaryGroupStart:
		if x.endGroupStartBlock(top, matched) {
			return
		}
	case BoundaryLineContinuation:
		if x.endLineContinuationBlock(top, matched) {
			return
		}
	case BoundaryTransparent:
	}
	x.closeOpenBlocks(matched, true)
}

// endGroupStartBlock applies a group-start block's content resolution and
// reports whether it closed the block itself.
func (x *xhtmlV2Extractor) endGroupStartBlock(top v2Block, matched int) bool {
	resolution := x.resolveBlock(top)
	if resolution.Continues {
		x.beginOpenPassage(top, resolution, matched)
		return true
	}
	if resolution.Standalone {
		x.flush()
		x.blocks = x.blocks[:matched]
		return true
	}
	return false
}

// endLineContinuationBlock applies a line-continuation block's content
// resolution and reports whether it closed the block itself.
func (x *xhtmlV2Extractor) endLineContinuationBlock(top v2Block, matched int) bool {
	if x.openPassage != nil {
		x.resolveOpenPassageAtBlockEnd(matched)
		return true
	}
	resolution := x.resolveBlock(top)
	if resolution.Continues {
		x.beginOpenPassage(top, resolution, matched)
		return true
	}
	if resolution.Standalone {
		x.endStandaloneContinuation(matched)
		return true
	}
	if resolution.GroupStart {
		x.startContinuationGroup()
	}
	return false
}

// resolveBlock evaluates the convention's rules over the text from a block's
// start to the end of the current group and its inline styles, so a continuing
// passage sees the following source lines too.
func (x *xhtmlV2Extractor) resolveBlock(block v2Block) BlockResolution {
	return x.convention.ResolveBlock(ConventionBlock{
		Element: block.element,
		Text:    x.text[block.start:],
		Styles:  x.styles[block.start:],
	})
}

// addResolutionSpans appends a block's resolved role spans relative to the
// current group.
func (x *xhtmlV2Extractor) addResolutionSpans(block v2Block, resolution BlockResolution) {
	x.addResolutionSpansAt(block.start, resolution.RoleSpans)
}

// addResolutionSpansAt appends role spans relative to an offset in the current
// group.
func (x *xhtmlV2Extractor) addResolutionSpansAt(offset int, spans []ConventionRoleSpan) {
	for _, span := range spans {
		x.spans = append(x.spans, relativeRoleSpan{
			role:  span.Role,
			start: offset + span.Start,
			end:   offset + span.End,
		})
	}
}

// beginOpenPassage holds a block whose resolution reports a continuing passage
// and closes the block context without applying its resolution yet.
func (x *xhtmlV2Extractor) beginOpenPassage(block v2Block, resolution BlockResolution, matched int) {
	x.openPassage = &openPassage{blocks: []pendingPassageBlock{{block: block, resolution: resolution}}}
	x.closeOpenBlocks(matched, false)
}

// resolveOpenPassageAtBlockEnd resolves an open passage over the combined range
// through the block that just ended, holding it while it still continues or
// applying the combined resolution once the passage closes. A block that is a
// group start or standalone group of its own ends the preceding line group, so
// the open passage stops before it and the block resolves on its own.
func (x *xhtmlV2Extractor) resolveOpenPassageAtBlockEnd(matched int) {
	top := x.blocks[len(x.blocks)-1]
	individual := x.resolveBlock(top)
	if individual.Standalone || individual.GroupStart {
		x.endPassageBeforeBlock(top, matched)
		return
	}
	first := x.openPassage.blocks[0].block
	combined := x.resolveBlock(first)
	if combined.Continues {
		x.closeOpenBlocks(matched, false)
		x.openPassage.blocks = append(x.openPassage.blocks, pendingPassageBlock{
			block: top, resolution: individual,
		})
		return
	}
	x.openPassage = nil
	x.completePassage(first, combined, matched)
}

// endPassageBeforeBlock ends a held passage before a block that starts or is a
// line group of its own, then lets that block resolve normally.
func (x *xhtmlV2Extractor) endPassageBeforeBlock(top v2Block, matched int) {
	x.blocks = x.blocks[:len(x.blocks)-1]
	split := x.splitTextAt(top.start)
	movedGroup := 0
	if x.trace != nil {
		movedGroup = len(x.trace.groups) + 1
	}
	split.block = top
	split.block.start = 0
	x.clampBlockStarts(len(split.previousText))
	x.text = split.previousText
	x.styles = split.previousStyles
	x.spans = split.previousSpans
	x.finishOpenPassageAtGroupEnd()
	if x.trace != nil && split.previousEnd > 0 {
		x.trace.moveGroup(movedGroup, len(x.trace.groups))
	}
	x.text = split.currentText
	x.styles = split.currentStyles
	x.spans = split.currentSpans
	x.blocks = append(x.blocks, split.block)
	if !x.endLineContinuationBlock(split.block, matched) {
		x.closeOpenBlocks(matched, true)
	}
}

// completePassage applies a closed multi-line passage from its first block.
func (x *xhtmlV2Extractor) completePassage(first v2Block, resolution BlockResolution, matched int) {
	if !x.passageNeedsSplit(first, resolution) {
		x.addResolutionSpansAt(first.start, resolution.RoleSpans)
		x.closeOpenBlocks(matched, false)
		if resolution.Standalone {
			x.flushCurrent(false)
		}
		return
	}
	top := x.blocks[len(x.blocks)-1]
	x.blocks = x.blocks[:len(x.blocks)-1]
	split := x.splitTextAt(first.start)
	split.block = top
	split.block.start = 0
	x.clampBlockStarts(len(split.previousText))
	x.applyContinuationSplit(split)
	x.addResolutionSpansAt(0, resolution.RoleSpans)
	if resolution.Standalone {
		x.blocks = append(x.blocks, split.block)
		x.flushCurrent(false)
		x.blocks = x.blocks[:matched]
	}
}

// applyContinuationSplit flushes the previous part of a split group when it has
// text and installs the current part.
func (x *xhtmlV2Extractor) applyContinuationSplit(split continuationSplit) {
	if split.previousEnd > 0 {
		x.text = split.previousText
		x.styles = split.previousStyles
		x.spans = split.previousSpans
		x.flushCurrent(true)
	}
	x.text = split.currentText
	x.styles = split.currentStyles
	x.spans = split.currentSpans
}

// passageNeedsSplit reports whether a completed passage starts its own group
// inside an existing line-continuation group.
func (x *xhtmlV2Extractor) passageNeedsSplit(first v2Block, resolution BlockResolution) bool {
	return first.boundary == BoundaryLineContinuation &&
		(resolution.Standalone || resolution.GroupStart) && first.start > 0
}

// continuationSplit is the state of a line-continuation block split from the
// text before it: the block, the preceding line group's text, styles and spans,
// and the block's own group-relative text, styles and spans.
type continuationSplit struct {
	block          v2Block
	previousEnd    int
	previousText   []rune
	previousStyles []ConventionInlineStyle
	previousSpans  []relativeRoleSpan
	currentText    []rune
	currentStyles  []ConventionInlineStyle
	currentSpans   []relativeRoleSpan
}

// splitContinuationBlock removes the top line-continuation block from the block
// stack and splits the current text, styles and spans at the block boundary.
// Remaining open blocks keep starts valid for the truncated previous group.
func (x *xhtmlV2Extractor) splitContinuationBlock() continuationSplit {
	block := x.blocks[len(x.blocks)-1]
	split := x.splitTextAt(block.start)
	split.block = block
	split.block.start = 0
	x.blocks = x.blocks[:len(x.blocks)-1]
	x.clampBlockStarts(len(split.previousText))
	return split
}

// splitTextAt splits the current group's text, styles and spans at an offset,
// excluding the separator rune that precedes the offset. It does not change
// the block stack.
func (x *xhtmlV2Extractor) splitTextAt(splitOffset int) continuationSplit {
	x.trimTrailingSpaces()
	x.closeOpenSpans()
	if splitOffset > len(x.text) {
		splitOffset = len(x.text)
	}
	previousEnd := splitOffset
	if splitOffset > 0 {
		previousEnd = splitOffset - 1
	}
	if previousEnd > len(x.text) {
		previousEnd = len(x.text)
	}
	split := continuationSplit{
		previousEnd:    previousEnd,
		previousText:   x.text[:previousEnd],
		previousStyles: x.styles[:previousEnd],
		currentText:    x.text[splitOffset:],
		currentStyles:  x.styles[splitOffset:],
	}
	for _, span := range x.spans {
		switch {
		case span.end <= previousEnd:
			split.previousSpans = append(split.previousSpans, span)
		case span.start >= splitOffset:
			split.currentSpans = append(split.currentSpans, relativeRoleSpan{
				role:  span.role,
				start: span.start - splitOffset,
				end:   span.end - splitOffset,
			})
		}
	}
	x.trace.splitGroup(splitOffset, split.previousEnd > 0)
	return split
}

// clampBlockStarts keeps every open block's start within text of length
// textLength. A split truncates the text a block's start was recorded against;
// a block that opened at or after the split boundary begins with no text in the
// previous group and belongs to the next group at offset zero.
func (x *xhtmlV2Extractor) clampBlockStarts(textLength int) {
	for index := range x.blocks {
		if x.blocks[index].start > textLength {
			x.blocks[index].start = textLength
		}
	}
}

// endStandaloneContinuation turns a line-continuation block that is a line
// group of its own into its own group, splitting any preceding line group at
// the block and ending the group after it.
func (x *xhtmlV2Extractor) endStandaloneContinuation(matched int) {
	split := x.splitContinuationBlock()
	if split.previousEnd > 0 {
		x.text = split.previousText
		x.styles = split.previousStyles
		x.spans = split.previousSpans
		x.flush()
	}
	x.blocks = append(x.blocks, split.block)
	x.text = split.currentText
	x.styles = split.currentStyles
	x.spans = split.currentSpans
	x.flush()
	x.blocks = x.blocks[:matched]
}

// startContinuationGroup turns a line-continuation block that opens a line
// group into the first line of a new group, flushing any preceding line group
// up to the block boundary and leaving the new group open for following lines.
func (x *xhtmlV2Extractor) startContinuationGroup() {
	split := x.splitContinuationBlock()
	if split.previousEnd > 0 {
		x.text = split.previousText
		x.styles = split.previousStyles
		x.spans = split.previousSpans
		x.flush()
	}
	x.blocks = append(x.blocks, split.block)
	x.text = split.currentText
	x.styles = split.currentStyles
	x.spans = split.currentSpans
}

// matchBlock finds the innermost open block context with the element's tag.
func (x *xhtmlV2Extractor) matchBlock(name string) int {
	for index := len(x.blocks) - 1; index >= 1; index-- {
		if x.blocks[index].tag == name {
			return index
		}
	}
	return -1
}

// closeOpenBlocks ends blocks down to the matched context without flushing
// their open group: line-continuation and group-start blocks close their role
// spans, and a group-start block is remembered until the group is flushed.
// resolve is false when the caller has already applied the block's resolution
// or holds it for a continuing passage.
func (x *xhtmlV2Extractor) closeOpenBlocks(matched int, resolve bool) {
	for index := len(x.blocks) - 1; index >= matched; index-- {
		block := x.blocks[index]
		if block.boundary == BoundaryLineContinuation || block.boundary == BoundaryGroupStart {
			x.trimTrailingSpaces()
			x.closeOpenSpans()
		}
		if block.role != "" {
			x.spans = append(x.spans, relativeRoleSpan{role: block.role, start: block.start, end: len(x.text)})
		}
		if resolve {
			x.addResolutionSpans(block, x.resolveBlock(block))
		}
		if block.boundary == BoundaryGroupStart && x.pending == nil {
			remembered := block
			remembered.role = ""
			x.pending = &remembered
		}
	}
	x.blocks = x.blocks[:matched]
}

// closeSpan closes the innermost open inline element when it matches the end
// tag. Only a role-bearing span records a role span.
func (x *xhtmlV2Extractor) closeSpan(tag string) {
	if len(x.openSpans) == 0 {
		return
	}
	open := x.openSpans[len(x.openSpans)-1]
	if open.tag != tag {
		return
	}
	x.openSpans = x.openSpans[:len(x.openSpans)-1]
	x.recordSpan(open)
}

// closeOpenSpans records and closes every open inline element at a boundary.
func (x *xhtmlV2Extractor) closeOpenSpans() {
	if len(x.openSpans) == 0 {
		return
	}
	for _, open := range x.openSpans {
		x.recordSpan(open)
	}
	x.openSpans = nil
}

// recordSpan records one open span that ends at the current text length.
func (x *xhtmlV2Extractor) recordSpan(open openSpan) {
	if open.role != "" {
		x.spans = append(x.spans, relativeRoleSpan{role: open.role, start: open.start, end: len(x.text)})
	}
}

// lineBreak turns one authorial <br/> into a single line break. A second
// adjacent break is a blank line, which ends the group: groups are exactly the
// text between the \n\n separators. Incidental whitespace before a break is not
// part of the line.
func (x *xhtmlV2Extractor) lineBreak() {
	x.trimTrailingSpaces()
	if len(x.text) > 0 && x.text[len(x.text)-1] == '\n' {
		x.flush()
		return
	}
	x.text = append(x.text, '\n')
	x.styles = append(x.styles, 0)
}

// appendText collapses incidental whitespace to one space, except for the line
// breaks that <br/> already recorded.
func (x *xhtmlV2Extractor) appendText(data string) {
	style := x.activeInlineStyle()
	index := -1
	for _, r := range data {
		index++
		x.trace.mark(index, len(x.text))
		if !isSourceSpace(r) {
			x.text = append(x.text, r)
			x.styles = append(x.styles, style)
			continue
		}
		if len(x.text) == 0 || x.text[len(x.text)-1] == '\n' || x.text[len(x.text)-1] == ' ' {
			continue
		}
		x.text = append(x.text, ' ')
		x.styles = append(x.styles, style)
	}
}

// activeInlineStyle is the union of the styles of every open inline element.
func (x *xhtmlV2Extractor) activeInlineStyle() ConventionInlineStyle {
	var style ConventionInlineStyle
	for _, open := range x.openSpans {
		style |= open.style
	}
	return style
}

func (x *xhtmlV2Extractor) trimTrailingSpaces() {
	for len(x.text) > 0 && x.text[len(x.text)-1] == ' ' {
		x.text = x.text[:len(x.text)-1]
		x.styles = x.styles[:len(x.styles)-1]
	}
}

// flush finalizes the current group. A continuing passage that never closed
// before the group ends is resolved on its own blocks, or applied from its first
// block when the combined range resolved it.
func (x *xhtmlV2Extractor) flush() {
	if x.openPassage != nil {
		x.finishOpenPassageAtGroupEnd()
		return
	}
	x.flushCurrent(true)
}

// finishOpenPassageAtGroupEnd finalizes a held passage when its group ends.
func (x *xhtmlV2Extractor) finishOpenPassageAtGroupEnd() {
	entries := x.openPassage.blocks
	x.openPassage = nil
	first := entries[0].block
	resolution := x.resolveBlock(first)
	if resolution.Continues {
		x.replayPassageEntries(entries)
		return
	}
	if !x.passageNeedsSplit(first, resolution) {
		x.addResolutionSpansAt(first.start, resolution.RoleSpans)
		x.flushCurrent(false)
		return
	}
	var detached *v2Block
	if len(x.blocks) > 1 {
		top := x.blocks[len(x.blocks)-1]
		if top.boundary == BoundaryLineContinuation && top.start >= first.start {
			copied := top
			detached = &copied
			x.blocks = x.blocks[:len(x.blocks)-1]
		}
	}
	split := x.splitTextAt(first.start)
	x.clampBlockStarts(len(split.previousText))
	x.applyContinuationSplit(split)
	x.addResolutionSpansAt(0, resolution.RoleSpans)
	if detached != nil {
		copied := *detached
		copied.start = 0
		x.blocks = append(x.blocks, copied)
	}
	x.flushCurrent(false)
}

// replayPassageEntries resolves the held blocks of an unclosed passage as if
// each had been resolved on its own, so text after an unclosed parenthesis
// keeps the roles and groups it had before passages could span lines.
func (x *xhtmlV2Extractor) replayPassageEntries(entries []pendingPassageBlock) {
	base := 0
	emitted := false
	for index, entry := range entries {
		relative := entry.block.start - base
		resolution := entry.resolution
		if (resolution.Standalone || resolution.GroupStart) && relative > 0 {
			split := x.splitTextAt(relative)
			x.clampBlockStarts(len(split.previousText))
			x.applyContinuationSplit(split)
			base = entry.block.start
			relative = 0
		}
		if resolution.Standalone {
			if index+1 < len(entries) {
				nextStart := entries[index+1].block.start - base
				split := x.splitTextAt(nextStart)
				tailText, tailStyles, tailSpans := split.currentText, split.currentStyles, split.currentSpans
				nextBase := entries[index+1].block.start
				x.text = split.previousText
				x.styles = split.previousStyles
				x.spans = split.previousSpans
				x.addResolutionSpansAt(0, resolution.RoleSpans)
				x.flushCurrent(false)
				x.text = tailText
				x.styles = tailStyles
				x.spans = tailSpans
				base = nextBase
				emitted = true
				continue
			}
			x.addResolutionSpansAt(0, resolution.RoleSpans)
			x.flushCurrent(false)
			emitted = true
			continue
		}
		x.addResolutionSpansAt(relative, resolution.RoleSpans)
		emitted = false
	}
	if len(x.text) > 0 || !emitted {
		x.flushCurrent(false)
	}
}

// flushCurrent finalizes the current group. Empty groups are dropped: a block
// boundary and a blank line both contribute the same group break, and <hr> adds
// no text. An inline role span that crosses a group boundary is truncated
// there, because valid phrasing markup cannot cross a block. resolve is false
// when the caller already applied the group's resolution.
func (x *xhtmlV2Extractor) flushCurrent(resolve bool) {
	x.closeOpenSpans()
	block := x.groupBlock()
	trimmed, leading := trimGroupText(x.text)
	x.trace.endGroup(leading, len(trimmed))
	if len(trimmed) == 0 {
		x.text = nil
		x.styles = nil
		x.spans = nil
		x.pending = nil
		x.resetBlockStarts()
		return
	}
	if block.role != "" {
		x.spans = append(x.spans, relativeRoleSpan{role: block.role, start: block.start, end: len(x.text)})
	}
	if resolve && x.pending == nil {
		x.addResolutionSpans(block, x.resolveBlock(block))
	}
	spans := trimSpanOffsets(x.spans, leading, len(trimmed))
	x.groups = append(x.groups, v2Group{text: string(trimmed), spans: normalizeSpans(spans), heading: block.heading})
	if x.title == "" && block.titleHeading {
		x.title = cleanSpace(string(trimmed))
	}
	x.text = nil
	x.styles = nil
	x.spans = nil
	x.pending = nil
	x.resetBlockStarts()
}

// groupBlock returns the block context that owns the open group: the
// remembered group-start block when it has already ended, otherwise the
// current block context.
func (x *xhtmlV2Extractor) groupBlock() v2Block {
	if x.pending != nil {
		return *x.pending
	}
	return x.block()
}

// resetBlockStarts rebases open block contexts after a group is flushed, since
// block start offsets are relative to the current group.
func (x *xhtmlV2Extractor) resetBlockStarts() {
	for index := range x.blocks {
		x.blocks[index].start = 0
	}
}

func (x *xhtmlV2Extractor) block() v2Block {
	return x.blocks[len(x.blocks)-1]
}

// trimGroupText trims incidental whitespace at both group edges and reports how
// many leading runes were removed so span offsets can be rebased.
func trimGroupText(text []rune) ([]rune, int) {
	start, end := 0, len(text)
	for start < end && isSourceSpace(text[start]) {
		start++
	}
	for end > start && isSourceSpace(text[end-1]) {
		end--
	}
	return text[start:end], start
}

// trimSpanOffsets rebases spans into a trimmed group and drops spans that become
// empty. Spans partly outside the group are clamped.
func trimSpanOffsets(spans []relativeRoleSpan, leading, length int) []relativeRoleSpan {
	trimmed := make([]relativeRoleSpan, 0, len(spans))
	for _, span := range spans {
		start := clampInt(span.start-leading, 0, length)
		end := clampInt(span.end-leading, 0, length)
		if end > start {
			trimmed = append(trimmed, relativeRoleSpan{role: span.role, start: start, end: end})
		}
	}
	return trimmed
}

// normalizeSpans resolves contradictory markup and returns a stable outer-first
// order. A direction that contains or crosses a speaker label is contradictory,
// so the inline speaker label survives and the enclosing direction does not.
// A direction nested inside a speaker label remains valid.
func normalizeSpans(spans []relativeRoleSpan) []relativeRoleSpan {
	speakers := speakerSpans(spans)
	out := make([]relativeRoleSpan, 0, len(spans))
	seen := make(map[relativeRoleSpan]struct{}, len(spans))
	for _, span := range spans {
		if !keepSpan(span, speakers, seen) {
			continue
		}
		seen[span] = struct{}{}
		out = append(out, span)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].start != out[j].start {
			return out[i].start < out[j].start
		}
		if out[i].end != out[j].end {
			return out[i].end > out[j].end
		}
		return out[i].role < out[j].role
	})
	return out
}

// speakerSpans returns the non-empty speaker spans used to resolve
// contradictory direction markup.
func speakerSpans(spans []relativeRoleSpan) []relativeRoleSpan {
	var speakers []relativeRoleSpan
	for _, span := range spans {
		if span.role == domain.SourceStructureRoleSpeaker && span.end > span.start {
			speakers = append(speakers, span)
		}
	}
	return speakers
}

// keepSpan drops empty spans, duplicate spans and directions that contradict a
// speaker label.
func keepSpan(span relativeRoleSpan, speakers []relativeRoleSpan, seen map[relativeRoleSpan]struct{}) bool {
	if span.end <= span.start {
		return false
	}
	if span.role == domain.SourceStructureRoleDirection && contradictsSpeaker(span, speakers) {
		return false
	}
	_, exists := seen[span]
	return !exists
}

// contradictsSpeaker reports whether a direction conflicts with a speaker label.
// A direction is valid only when every overlapping speaker label strictly
// contains it.
func contradictsSpeaker(direction relativeRoleSpan, speakers []relativeRoleSpan) bool {
	for _, speaker := range speakers {
		if speaker.start >= direction.end || direction.start >= speaker.end {
			continue
		}
		contains := speaker.start <= direction.start && speaker.end >= direction.end && (speaker.start < direction.start || speaker.end > direction.end)
		if !contains {
			return true
		}
	}
	return false
}

func classNames(attrs []xml.Attr) []string {
	for _, attr := range attrs {
		if attr.Name.Local == "class" {
			return strings.Fields(attr.Value)
		}
	}
	return nil
}

// isHeadingElement reports whether the block is any heading element. Every
// heading group records a heading-reset offset.
func isHeadingElement(name string) bool {
	switch name {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	}
	return false
}

func isSourceSpace(r rune) bool {
	return unicode.IsSpace(r)
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
