package classicalepub

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/justin-hayes/mouseion/internal/classical"
)

// matterDocument renders one front- or back-matter page. Matter is English
// prose, with the original title set in its own language, so the document
// declares English as its language; the body files declare none, because an
// embedded grc would override a Device's hyphenation alias.
func matterDocument(title, body string) []byte {
	var document strings.Builder
	document.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	document.WriteString(`<!DOCTYPE html>` + "\n")
	document.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="en" lang="en">` + "\n")
	document.WriteString("<head><title>")
	document.WriteString(xmlText(title))
	document.WriteString(`</title><link href="../css/core.css" rel="stylesheet" type="text/css"/></head>` + "\n")
	document.WriteString("<body>\n")
	document.WriteString(body)
	document.WriteString("</body>\n</html>\n")
	return []byte(document.String())
}

// titlePageDocument renders the Book's opening page: the English title and
// author, and the original title in an element that sets its language.
func titlePageDocument(in Input) []byte {
	var page strings.Builder
	page.WriteString(`<section class="titlepage" epub:type="titlepage">` + "\n")
	fmt.Fprintf(&page, "<h1>%s</h1>\n", xmlText(in.WorkTitle))
	if original := strings.TrimSpace(in.OriginalTitle); original != "" {
		fmt.Fprintf(&page, `<p class="titlepage__original" lang="%s" xml:lang="%s">%s</p>`+"\n",
			xmlText(in.Language), xmlText(in.Language), xmlText(original))
	}
	fmt.Fprintf(&page, `<p class="titlepage__author">%s</p>`+"\n", xmlText(in.WorkAuthor))
	page.WriteString("</section>\n")
	return matterDocument("Title Page", page.String())
}

// The EPUB is released under CC BY-SA 4.0 as a whole, Mouseion's own pages
// included. That is the generator's own licence, not a source layer's, so a
// differently licensed text can never make the file claim the wrong terms.
const (
	editionLicenceName = "CC BY-SA 4.0"
	editionLicenceURL  = "https://creativecommons.org/licenses/by-sa/4.0/"
)

// imprintDocument renders the generator's credit template, filled from the
// definition and the source layer's structured credit: the edition, the Perseus
// transcription, the release with its DOI, the upstream repository and licence,
// what the release carries beyond the text, what Mouseion changed, and the
// licence the file is released under.
func imprintDocument(in Input) []byte {
	credit := in.Credit
	var page strings.Builder
	page.WriteString(`<section class="imprint" epub:type="imprint">` + "\n")
	page.WriteString("<h2>Imprint</h2>\n")
	page.WriteString("<p>This ebook was produced by Mouseion.</p>\n")
	fmt.Fprintf(&page, "<p>The text is the %s edition of <i>%s</i> by %s, as transcribed by the Perseus Digital Library and supplied as part of the %s (%s) %s release (DOI %s) from its upstream repository <a href=\"%s\">%s</a> under the %s licence.</p>\n",
		xmlText(in.EditionLabel), xmlText(in.WorkTitle), xmlText(in.WorkAuthor),
		xmlText(credit.ReleaseName), xmlText(credit.Abbreviation), xmlText(credit.Release),
		xmlText(credit.DOI), xmlText(credit.RepositoryURL), xmlText(credit.RepositoryURL), xmlText(credit.Licence))
	fmt.Fprintf(&page, "<p>The lemmas and other annotations of the %s release are not included; this ebook carries the text alone.</p>\n", xmlText(credit.Abbreviation))
	fmt.Fprintf(&page, "<p>%s</p>\n", xmlText(modificationsStatement(in.Language)))
	fmt.Fprintf(&page, "<p>This ebook is released under the <a href=\"%s\">%s</a> licence.</p>\n", editionLicenceURL, editionLicenceName)
	page.WriteString("</section>\n")
	return matterDocument("Imprint", page.String())
}

// modificationsStatement is the share-alike modification notice. Its wording
// differs by language only where the spacing rule does: the Greek rule joins
// the comma, the full stop, the semicolon and the ano teleia to the word before
// them, while the Latin rule also joins the colon, the question mark, the
// exclamation mark and closing brackets.
func modificationsStatement(language string) string {
	punctuation := "the comma, the full stop, the semicolon and the ano teleia"
	if language == classical.LanguageLatin {
		punctuation = "the comma, the full stop, the semicolon, the colon, the question mark, the exclamation mark and closing brackets"
	}
	return "Mouseion normalised the text's Unicode and spacing, joining " + punctuation +
		" to the word before them, and added citation numbers and headings; the words and their order are unchanged."
}

// colophonDocument renders the provenance colophon. It names only what produced
// the text: the Reading unit key, the pinned source file and its SHA-256, the
// interpretation version and the generator version. Nothing learner-, Book-,
// deployment- or revision-specific appears, and no wall-clock time.
func colophonDocument(in Input) []byte {
	var page strings.Builder
	page.WriteString(`<section class="colophon" epub:type="colophon">` + "\n")
	page.WriteString("<h2>Colophon</h2>\n")
	fmt.Fprintf(&page, "<p>Reading unit: %s</p>\n", xmlText(in.Key))
	fmt.Fprintf(&page, "<p>Source file: %s</p>\n", xmlText(in.SourceFileName))
	fmt.Fprintf(&page, "<p>Source file SHA-256: %s</p>\n", xmlText(in.SourceFileSHA256))
	fmt.Fprintf(&page, "<p>Interpretation version: %s</p>\n", xmlText(in.InterpretationVersion))
	fmt.Fprintf(&page, "<p>Generator: %s</p>\n", xmlText(GeneratorVersion))
	page.WriteString("</section>\n")
	return matterDocument("Colophon", page.String())
}

// ctsEditionPattern matches a Perseus CTS work and edition token, such as
// tlg0059.tlg003.perseus-grc2 or phi0448.phi001.perseus-lat2, wherever a pinned
// file name embeds it.
var ctsEditionPattern = regexp.MustCompile(`(?:^|[^a-z0-9])((?:tlg|phi)[0-9]{4}\.(?:tlg|phi)[0-9]{3}\.perseus-[a-z]+[0-9]+)(?:$|[^a-z0-9])`)

// perseusCTSURN derives the Perseus CTS URN of the edition a pinned source file
// name embeds. The namespace follows the work's first CTS component: tlg is
// greekLit and phi is latinLit.
func perseusCTSURN(fileName string) (string, bool) {
	match := ctsEditionPattern.FindStringSubmatch(fileName)
	if match == nil {
		return "", false
	}
	edition := match[1]
	switch {
	case strings.HasPrefix(edition, "tlg"):
		return "urn:cts:greekLit:" + edition, true
	case strings.HasPrefix(edition, "phi"):
		return "urn:cts:latinLit:" + edition, true
	default:
		return "", false
	}
}
