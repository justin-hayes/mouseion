package epub

import (
	"archive/zip"
	"errors"
	"slices"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// MarkupConventionIdentity names a producer's Markup convention and its
// version. The zero value is the base convention (ADR 0200 §4, §6).
type MarkupConventionIdentity struct {
	Identity string
	Version  int
}

// ConventionDocument is one readable spine content document of a Book, passed
// to a convention's whole-Book fingerprint.
type ConventionDocument struct {
	Path    string
	Content []byte
}

// FingerprintResult is the outcome of matching a convention's fingerprint
// against the whole Book's content documents (ADR 0200 §3).
type FingerprintResult int

const (
	// FingerprintNoMatch means the Book does not carry the convention's markup.
	FingerprintNoMatch FingerprintResult = iota
	// FingerprintPartialMatch means the Book carries only part of the
	// convention's markup or does not satisfy its whole-Book conditions.
	FingerprintPartialMatch
	// FingerprintMatch means the convention matches the whole Book.
	FingerprintMatch
)

// ConventionElement is one XHTML element as a convention sees it: its
// lower-case tag name and its whitespace-separated class names.
type ConventionElement struct {
	Tag     string
	Classes []string
}

// BlockBoundary is how a block element's start relates to the text before it
// (ADR 0200 §2).
type BlockBoundary int

const (
	// BoundaryTransparent marks a wrapper that is not a block boundary.
	BoundaryTransparent BlockBoundary = iota
	// BoundaryLineContinuation makes the boundary before the block a source
	// line break (\n).
	BoundaryLineContinuation
	// BoundaryGroupStart makes the boundary before the block a group start
	// (\n\n) and leaves the group open for following line-continuation blocks.
	BoundaryGroupStart
	// BoundaryStandaloneGroup makes the block a line group of its own: a group
	// boundary before and after the block.
	BoundaryStandaloneGroup
)

// BlockDecision is a convention's per-block decision for one element: the
// boundary before the block and its structural role. Heading elements are not a
// convention decision; the extractor always derives heading resets from them.
type BlockDecision struct {
	Boundary BlockBoundary
	Role     domain.SourceStructureRole
}

// ConventionInlineStyle is a typographic style an inline element declares for a
// convention's content rules. Extraction never turns a style into a role by
// itself (ADR 0200 §1).
type ConventionInlineStyle uint8

const (
	// ConventionStyleItalic marks italic inline text.
	ConventionStyleItalic ConventionInlineStyle = 1 << iota
	// ConventionStyleSmallCaps marks small-caps inline text.
	ConventionStyleSmallCaps
)

// ConventionBlock is one completed block's content as a convention sees it,
// relative to the block's own text. Styles is parallel to Text and reports the
// inline style of each rune.
type ConventionBlock struct {
	Element ConventionElement
	Text    []rune
	Styles  []ConventionInlineStyle
}

// ConventionRoleSpan is one structural role span relative to a convention
// block's text.
type ConventionRoleSpan struct {
	Role  domain.SourceStructureRole
	Start int
	End   int
}

// BlockResolution is a convention's content-dependent result for one completed
// block: inline role spans, whether the block starts a line group even when its
// element boundary continues the previous line, whether the block is a line
// group of its own, and whether an open passage continues into following
// line-continuation blocks of the same group. While Continues is true the
// extractor holds the resolution and re-resolves over the combined range once a
// later block closes the passage or the group ends.
type BlockResolution struct {
	RoleSpans  []ConventionRoleSpan
	GroupStart bool
	Standalone bool
	Continues  bool
}

// MarkupConvention is one producer's habits for marking source structure
// inside its EPUB markup, expressed as Go code behind one interface (ADR 0200
// §6). The base convention applies to every Book; a producer convention applies
// only when its fingerprint matches the whole Book (ADR 0200 §3).
type MarkupConvention interface {
	// Identity returns the convention's stable identity and version.
	Identity() MarkupConventionIdentity
	// Fingerprint reports whether this convention matches the whole Book's
	// readable spine content documents.
	Fingerprint(documents []ConventionDocument) FingerprintResult
	// Apparatus reports whether an element and its content contribute no text.
	Apparatus(element ConventionElement) bool
	// Block reports whether an element is a block and how its start is treated.
	Block(element ConventionElement) (decision BlockDecision, ok bool)
	// Inline returns the structural role of an inline element, or empty when
	// the element carries no role.
	Inline(element ConventionElement) domain.SourceStructureRole
	// InlineStyle returns the typographic style an inline element declares for
	// the convention's content rules, or zero when it declares none.
	InlineStyle(element ConventionElement) ConventionInlineStyle
	// ResolveBlock resolves content-dependent roles and group treatment for one
	// completed block, or for a passage beginning in that block and continuing
	// into following line-continuation blocks of the same group. It returns the
	// zero resolution when the convention has no content-dependent rules for the
	// block.
	ResolveBlock(block ConventionBlock) BlockResolution
	// AncillaryClass reports whether a paragraph class is one the convention
	// marks Ancillary text (ADR 0203 §2).
	AncillaryClass(class string) bool
}

// registeredMarkupConventions returns the producer conventions recognition
// considers. The Reclam convention is the registered producer convention;
// recognition tests can inject test-only conventions through
// extractContractWithConventions or this seam.
var registeredMarkupConventions = func() []MarkupConvention {
	return []MarkupConvention{reclamMarkupConvention{}}
}

// markupConventionForRecorded resolves the Markup convention a snapshot
// recorded from the conventions this build knows, without re-running
// recognition (ADR 0200 §5). The zero value is the base convention. A recorded
// identity or version this build does not know is unknown, so a re-walking
// consumer falls back to unit precision instead of assuming base.
func markupConventionForRecorded(recorded domain.MatchedConvention) (MarkupConvention, bool) {
	if recorded == (domain.MatchedConvention{}) {
		return baseMarkupConvention{}, true
	}
	for _, convention := range registeredMarkupConventions() {
		if convention == nil {
			continue
		}
		identity := convention.Identity()
		if identity.Identity == recorded.Identity && identity.Version == recorded.Version {
			return convention, true
		}
	}
	return nil, false
}

// baseMarkupConvention is the convention that applies to every Book: the
// historical v2 allow-list and block rules (ADR 0103, ADR 0200).
type baseMarkupConvention struct{}

func (baseMarkupConvention) Identity() MarkupConventionIdentity {
	return MarkupConventionIdentity{}
}

func (baseMarkupConvention) Fingerprint([]ConventionDocument) FingerprintResult {
	return FingerprintNoMatch
}

func (baseMarkupConvention) Apparatus(element ConventionElement) bool {
	return isSkippedElement(element.Tag)
}

func (baseMarkupConvention) Block(element ConventionElement) (BlockDecision, bool) {
	if !isBlock(element.Tag) {
		return BlockDecision{}, false
	}
	return BlockDecision{
		Boundary: BoundaryStandaloneGroup,
		Role:     blockRoleFor(element.Tag, element.Classes),
	}, true
}

func (baseMarkupConvention) Inline(element ConventionElement) domain.SourceStructureRole {
	if element.Tag != "span" {
		return ""
	}
	return inlineRoleFor(element.Classes)
}

func (baseMarkupConvention) InlineStyle(ConventionElement) ConventionInlineStyle {
	return 0
}

func (baseMarkupConvention) ResolveBlock(ConventionBlock) BlockResolution {
	return BlockResolution{}
}

func (baseMarkupConvention) AncillaryClass(string) bool {
	return false
}

// blockRoleFor resolves the base block role from the accepted allow-list.
func blockRoleFor(tag string, classes []string) domain.SourceStructureRole {
	if tag != "p" {
		return ""
	}
	return exclusiveRole(hasClass(classes, "speaker"), hasDirectionClass(classes))
}

// inlineRoleFor resolves the base inline role from the accepted allow-list.
func inlineRoleFor(classes []string) domain.SourceStructureRole {
	return exclusiveRole(hasClass(classes, "speaker"), hasClass(classes, "sd"))
}

// exclusiveRole resolves exactly one of two contradictory role signals. Both or
// neither establish no role.
func exclusiveRole(speaker, direction bool) domain.SourceStructureRole {
	if speaker == direction {
		return ""
	}
	if speaker {
		return domain.SourceStructureRoleSpeaker
	}
	return domain.SourceStructureRoleDirection
}

func hasDirectionClass(classes []string) bool {
	for _, class := range classes {
		switch class {
		case "entrance", "sdcenter", "sdsetting", "dirlong", "dirlongind":
			return true
		}
	}
	return false
}

func hasClass(classes []string, want string) bool {
	return slices.Contains(classes, want)
}

// selectMarkupConvention recognises the producer convention that applies to a
// Book. Exactly one matching convention applies only when none matches partly;
// no match, a partial match or more than one match select the base convention
// (ADR 0200 §3).
func selectMarkupConvention(documents []ConventionDocument, conventions []MarkupConvention) MarkupConvention {
	var matched MarkupConvention
	matches := 0
	for _, convention := range conventions {
		if convention == nil {
			continue
		}
		switch convention.Fingerprint(documents) {
		case FingerprintMatch:
			matched = convention
			matches++
		case FingerprintPartialMatch:
			return baseMarkupConvention{}
		case FingerprintNoMatch:
		}
	}
	if matches == 1 {
		return matched
	}
	return baseMarkupConvention{}
}

// conventionDocuments reads the readable spine content documents recognition
// fingerprints, in spine order. It selects the same documents extraction reads,
// including a document that yields no text.
func conventionDocuments(files map[string]*zip.File, base string, items map[string]manifestItem, spine []spineItem) ([]ConventionDocument, error) {
	documents := make([]ConventionDocument, 0, len(spine))
	for _, ref := range spine {
		_, name, include, err := contentDocument(items, base, ref)
		if err != nil {
			return nil, err
		}
		if !include {
			continue
		}
		file := files[name]
		if file == nil {
			return nil, invalid("extract spine document "+name, errors.New("manifest resource is missing"))
		}
		content, err := readFile(file)
		if err != nil {
			return nil, invalid("extract spine document "+name, err)
		}
		documents = append(documents, ConventionDocument{Path: name, Content: content})
	}
	return documents, nil
}
