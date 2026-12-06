package classicalepub

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/justin-hayes/mouseion/internal/classical"
)

// bodyDocument renders one spine file. The body carries only the published
// sentences; it sets no language, because an embedded grc would override a
// Device's hyphenation alias.
func bodyDocument(document spineDocument) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	body.WriteString(`<!DOCTYPE html>` + "\n")
	body.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml">` + "\n")
	body.WriteString("<head><title>")
	body.WriteString(xmlText(document.Label))
	body.WriteString("</title></head>\n<body>\n")
	for _, paragraph := range document.Paragraphs {
		body.WriteString("<p>")
		body.WriteString(xmlText(paragraph))
		body.WriteString("</p>\n")
	}
	body.WriteString("</body>\n</html>\n")
	return []byte(body.String())
}

// navigationDocument lists the constituent books. The navigation is the only
// reader-facing structure in the tracer; later tickets nest chapters under it.
func navigationDocument(spine []spineDocument) []byte {
	var nav strings.Builder
	nav.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	nav.WriteString(`<!DOCTYPE html>` + "\n")
	nav.WriteString(`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops">` + "\n")
	nav.WriteString("<head><title>Contents</title></head>\n<body>\n")
	nav.WriteString(`<nav epub:type="toc" id="toc">` + "\n<h1>Contents</h1>\n<ol>\n")
	for index, document := range spine {
		fmt.Fprintf(&nav, `<li><a href="%s">%s</a></li>`+"\n", xmlText(strings.TrimPrefix(spinePath(index), "OEBPS/")), xmlText(document.Label))
	}
	nav.WriteString("</ol>\n</nav>\n")
	nav.WriteString(`<nav epub:type="landmarks" id="landmarks" hidden="hidden">` + "\n<ol>\n")
	fmt.Fprintf(&nav, `<li><a epub:type="bodymatter" href="%s">%s</a></li>`+"\n", xmlText(strings.TrimPrefix(spinePath(0), "OEBPS/")), xmlText(spine[0].Label))
	nav.WriteString("</ol>\n</nav>\n</body>\n</html>\n")
	return []byte(nav.String())
}

// packageDocument renders the OPF with exactly one title, the creator, the
// bare language, the CC BY-SA 4.0 rights statement, the Perseus and release
// source URIs, the revision-free urn identifier and the generator version's
// modified date. There is no publisher.
func packageDocument(in Input, spine []spineDocument) []byte {
	var opf strings.Builder
	opf.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	opf.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="pub-id" xml:lang="en">` + "\n")
	opf.WriteString(`<metadata xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/">` + "\n")
	fmt.Fprintf(&opf, `<dc:identifier id="pub-id">%s</dc:identifier>`+"\n", xmlText("urn:mouseion:classical:"+in.Key))
	fmt.Fprintf(&opf, "<dc:title>%s</dc:title>\n", xmlText(in.WorkTitle))
	fmt.Fprintf(&opf, "<dc:creator>%s</dc:creator>\n", xmlText(in.WorkAuthor))
	fmt.Fprintf(&opf, "<dc:language>%s</dc:language>\n", xmlText(in.Language))
	if cts, ok := perseusCTSURN(in.SourceFileName); ok {
		fmt.Fprintf(&opf, "<dc:source>%s</dc:source>\n", xmlText(cts))
	}
	fmt.Fprintf(&opf, "<dc:source>%s</dc:source>\n", xmlText(in.Credit.DOILink()))
	fmt.Fprintf(&opf, "<dc:rights>%s</dc:rights>\n", xmlText(rightsStatement(in.Credit)))
	fmt.Fprintf(&opf, `<meta property="dcterms:modified">%s</meta>`+"\n", modifiedDate)
	opf.WriteString("</metadata>\n<manifest>\n")
	opf.WriteString(`<item id="cover-image" href="cover.svg" media-type="image/svg+xml" properties="cover-image"/>` + "\n")
	opf.WriteString(`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + "\n")
	opf.WriteString(`<item id="titlepage" href="text/titlepage.xhtml" media-type="application/xhtml+xml"/>` + "\n")
	opf.WriteString(`<item id="imprint" href="text/imprint.xhtml" media-type="application/xhtml+xml"/>` + "\n")
	for index := range spine {
		fmt.Fprintf(&opf, `<item id="book-%d" href="%s" media-type="application/xhtml+xml"/>`+"\n",
			index+1, xmlText(strings.TrimPrefix(spinePath(index), "OEBPS/")))
	}
	opf.WriteString(`<item id="colophon" href="text/colophon.xhtml" media-type="application/xhtml+xml"/>` + "\n")
	opf.WriteString("</manifest>\n<spine>\n")
	opf.WriteString(`<itemref idref="titlepage"/>` + "\n")
	opf.WriteString(`<itemref idref="imprint"/>` + "\n")
	for index := range spine {
		fmt.Fprintf(&opf, `<itemref idref="book-%d"/>`+"\n", index+1)
	}
	opf.WriteString(`<itemref idref="colophon"/>` + "\n")
	opf.WriteString("</spine>\n</package>\n")
	return []byte(opf.String())
}

// rightsStatement is the package's dc:rights sentence: the licence's name and
// the URL of its deed.
func rightsStatement(credit classical.TextCredit) string {
	return "This ebook is licensed under " + credit.Licence + " (" + credit.LicenceURL + ")."
}

// xmlText escapes text for XHTML and OPF content.
func xmlText(value string) string {
	var escaped strings.Builder
	if err := xml.EscapeText(&escaped, []byte(value)); err != nil {
		return ""
	}
	return escaped.String()
}
