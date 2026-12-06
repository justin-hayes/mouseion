// PROTOTYPE, throwaway: wayfinder ticket "Prototype three classical EPUBs and
// read them on KOReader". Not the generator. Never merge.
//
// Usage: go run ./cmd/classicalepub-prototype -out DIR [-cache DIR] key...
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/olaarchive"
)

const generatorVersion = "prototype-1"

func main() {
	out := flag.String("out", ".", "output directory")
	cache := flag.String("cache", "", "source cache directory")
	numbers := flag.Bool("numbers", true, "visible citation numbers")
	suffix := flag.String("suffix", "", "file name suffix")
	extra := flag.String("def", "", "scratch Definition JSON (one object) added to the manifest")
	flag.Parse()
	defs, err := classical.ParseDefinitions(classical.ManifestJSONL)
	check(err)
	if *extra != "" {
		raw, err := os.ReadFile(*extra)
		check(err)
		var d classical.Definition
		check(json.Unmarshal(raw, &d))
		defs = append(defs, d)
	}
	layers, err := classical.ParseLayers(classical.LayersJSON)
	check(err)
	for _, key := range flag.Args() {
		var def classical.Definition
		for _, d := range defs {
			if d.Key == key && !d.Withdrawn {
				def = d
			}
		}
		if def.Key == "" {
			log.Fatalf("no current definition %s", key)
		}
		layer, ok := layers.Layer(def.Source.Layer)
		if !ok {
			log.Fatalf("no layer %s", def.Source.Layer)
		}
		parsed := parse(def, layer, *cache)
		rud := domain.ReadingUnitDefinition{
			Key: def.Key, Language: def.Language, WorkTitle: def.WorkTitle, WorkAuthor: def.WorkAuthor,
			EditionLabel: def.EditionLabel, CitationStart: def.CitationStart, CitationEnd: def.CitationEnd,
			SourceFileName: def.Source.FileName, SourceFileSize: def.Source.Size, SourceFileSHA256: def.Source.SHA256,
			InterpretationVersion: def.InterpretationVersion,
		}
		sentences, err := parsed.PrototypeCut(rud)
		check(err)
		if os.Getenv("CROSS") != "" {
			for si, s := range sentences {
				first := strings.Split(s.Tokens[0].Citation, ".")[0]
				for ti, t := range s.Tokens {
					if b := strings.Split(t.Citation, ".")[0]; b != first {
						log.Printf("cross: sentence %d of %d, %s -> %s at token %d of %d", si, len(sentences), s.Tokens[0].Citation, t.Citation, ti, len(s.Tokens))
						break
					}
				}
			}
		}
		data := build(def, layer, sentences, *numbers)
		name := filepath.Join(*out, def.Key+*suffix+".epub")
		check(os.WriteFile(name, data, 0o644))
		sum := sha256.Sum256(data)
		log.Printf("%s: %d sentences, %d bytes, sha256 %s", name, len(sentences), len(data), hex.EncodeToString(sum[:]))
	}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// ---------- sources ----------

func parse(def classical.Definition, layer classical.Layer, cache string) *ancientgreek.ParsedWork {
	if def.Source.Format == classical.SourceFormatOLACoNLLU {
		var members [][]byte
		for _, m := range def.Source.Members {
			members = append(members, cached(cache, m.SHA256, func() []byte {
				start, end, err := olaarchive.Window(m, layer.ArchiveSize)
				check(err)
				req, _ := http.NewRequest(http.MethodGet, layer.ArchiveURL, nil)
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
				window := fetch(req)
				data, err := olaarchive.Extract(window, m)
				check(err)
				return data
			}))
		}
		p, err := ancientgreek.ParseOlaSource(members[0], members[1])
		check(err)
		return p
	}
	data := cached(cache, def.Source.SHA256, func() []byte {
		req, _ := http.NewRequest(http.MethodGet, strings.TrimSuffix(layer.BaseURL, "/")+"/"+def.Source.FileName, nil)
		return fetch(req)
	})
	p, err := ancientgreek.ParseOgaSource(data)
	check(err)
	return p
}

func cached(dir, sha string, get func() []byte) []byte {
	path := filepath.Join(dir, sha)
	if dir != "" {
		if data, err := os.ReadFile(path); err == nil {
			return data
		}
	}
	data := get()
	if dir != "" {
		check(os.MkdirAll(dir, 0o755))
		check(os.WriteFile(path, data, 0o644))
	}
	return data
}

func fetch(req *http.Request) []byte {
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Do(req)
	check(err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		log.Fatalf("%s: %s", req.URL, resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	check(err)
	return data
}

// ---------- layout ----------

// file is one spine XHTML file: a Constituent book, or the whole Work.
type file struct {
	id, title string
	book      string // first citation component, "" for a single file
	body      strings.Builder
	nav       []navItem
	open      bool // a paragraph is open
}

type navItem struct {
	label, href string
	children    []navItem
}

func roman(n string) string {
	i, err := strconv.Atoi(n)
	if err != nil || i <= 0 || i >= 4000 {
		return n
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for k, v := range vals {
		for i >= v {
			b.WriteString(syms[k])
			i -= v
		}
	}
	return b.String()
}

type layout struct {
	def      classical.Definition
	numbers  bool
	levels   int
	dialogue bool
	files    []*file
	cur      *file
	prev     []string // citation components of the previous token
}

func build(def classical.Definition, layer classical.Layer, sentences []ancientgreek.ProtoSentence, numbers bool) []byte {
	l := &layout{def: def, numbers: numbers, levels: len(strings.Split(def.CitationStart, "."))}
	for _, s := range sentences {
		if s.SpeakerLabel {
			l.dialogue = true
		}
	}
	multiBook := def.ConstituentBooks > 1 && l.levels > 1
	if !multiBook {
		l.cur = &file{id: "text", title: def.WorkTitle}
		l.files = append(l.files, l.cur)
	}
	for _, s := range sentences {
		l.sentence(s, multiBook)
	}
	for _, f := range l.files {
		f.closePara()
	}
	return pack(def, layer, l.files, numbers)
}

// sentence lays out one sentence: headings and paragraph breaks only between
// sentences, anchors with margin numbers mid-sentence.
func (l *layout) sentence(s ancientgreek.ProtoSentence, multiBook bool) {
	text := []rune(norm.NFC.String(s.Text))
	if len(text) != len([]rune(s.Text)) {
		// NFC changed the length: offsets no longer line up. Fall back to the
		// raw spans on the original text, NFC per chunk below.
		text = []rune(s.Text)
	}
	pos := 0
	for i, tok := range s.Tokens {
		comps := strings.Split(tok.Citation, ".")
		changed := l.changedLevel(comps)
		if changed >= 0 {
			if i == 0 {
				l.boundary(comps, changed, multiBook, s.SpeakerLabel)
			} else if multiBook && changed == 0 {
				// A Constituent book starts mid-sentence (OLA segmentation
				// ran across it): split the file inside the sentence.
				l.cur.write(esc(string(text[pos:tok.Start])))
				pos = tok.Start
				l.cur.closePara()
				l.boundary(comps, changed, multiBook, false)
			} else {
				l.cur.write(esc(string(text[pos:tok.Start])))
				pos = tok.Start
				l.cur.write(l.anchor(comps, true))
			}
		} else if i == 0 {
			l.betweenSentences(s.SpeakerLabel)
		}
		l.prev = comps
	}
	rest := esc(string(text[pos:]))
	if s.SpeakerLabel {
		rest = `<b class="speaker">` + rest + `</b>`
	}
	l.cur.write(rest)
}

// changedLevel is the coarsest citation level that changed, or -1.
func (l *layout) changedLevel(comps []string) int {
	if l.prev == nil {
		return 0
	}
	for i := range comps {
		if i >= len(l.prev) || comps[i] != l.prev[i] {
			return i
		}
	}
	return -1
}

func (l *layout) betweenSentences(speaker bool) {
	if l.dialogue && speaker {
		l.cur.closePara()
	}
	if !l.cur.open {
		l.cur.openPara("")
		return
	}
	l.cur.write(" ")
}

// boundary handles a citation change at a sentence start.
func (l *layout) boundary(comps []string, changed int, multiBook, speaker bool) {
	if multiBook && changed == 0 {
		f := &file{id: "book-" + comps[0], book: comps[0], title: "Book " + roman(comps[0])}
		l.files = append(l.files, f)
		l.cur = f
		f.write(fmt.Sprintf("<section id=\"%s\" class=\"book\">\n<h2>%s</h2>\n", f.id, f.title))
		f.nav = nil
	}
	last := len(comps) - 1
	// Headings for levels above the finest one (chapters), except the book
	// level, which the file heading covers.
	for lvl := changed; lvl < last; lvl++ {
		if multiBook && lvl == 0 {
			continue
		}
		l.cur.closePara()
		id := "c-" + strings.Join(comps[:lvl+1], "-")
		label := "Chapter " + comps[lvl]
		if !multiBook && lvl == 0 {
			label = "Book " + roman(comps[0])
		}
		l.cur.write(fmt.Sprintf("<h3 id=\"%s\">%s</h3>\n", id, label))
		l.addNav(lvl, multiBook, navItem{label: label, href: l.cur.id + ".xhtml#" + id})
	}
	// The finest level: a new paragraph, unless this is a dialogue, where
	// paragraphs are speaker turns and the finest level is only a number.
	if !l.dialogue {
		l.cur.closePara()
	} else if speaker {
		l.cur.closePara()
	}
	if !l.cur.open {
		l.cur.openPara("")
	} else {
		l.cur.write(" ")
	}
	l.cur.write(l.anchor(comps, false))
	if last == 0 || (multiBook && last == 1) {
		// A one-level Work (Stephanus pages, sections): the finest level is
		// the ToC entry.
		l.addNav(last, multiBook, navItem{label: l.finestLabel(comps), href: l.cur.id + ".xhtml#" + anchorID(comps)})
	}
}

func (l *layout) finestLabel(comps []string) string {
	if l.def.WorkAuthor == "Plato" {
		return "Page " + strings.Join(comps, ".")
	}
	return "Section " + strings.Join(comps, ".")
}

func (l *layout) addNav(lvl int, multiBook bool, item navItem) {
	f := l.cur
	depth := lvl
	if multiBook {
		depth--
	}
	list := &f.nav
	for d := 0; d < depth && len(*list) > 0; d++ {
		list = &(*list)[len(*list)-1].children
	}
	*list = append(*list, item)
}

func anchorID(comps []string) string { return "s-" + strings.Join(comps, "-") }

// anchor is the empty citation anchor; its number, when shown, is generated
// content (CSS attr()), so it never enters the text.
func (l *layout) anchor(comps []string, mid bool) string {
	class := "cite"
	if mid {
		class += " mid"
	}
	n := comps[len(comps)-1]
	if !l.numbers {
		return fmt.Sprintf(`<span id="%s" class="%s"></span>`, anchorID(comps), class)
	}
	return fmt.Sprintf(`<span id="%s" class="%s" data-n="%s"></span>`, anchorID(comps), class, n)
}

func (f *file) write(s string) { f.body.WriteString(s) }

func (f *file) openPara(class string) {
	if class != "" {
		f.write(`<p class="` + class + `">`)
	} else {
		f.write("<p>")
	}
	f.open = true
}

func (f *file) closePara() {
	if f.open {
		f.write("</p>\n")
		f.open = false
	}
}

func esc(s string) string { return html.EscapeString(norm.NFC.String(s)) }

// ---------- packaging ----------

const css = `@namespace epub "http://www.idpf.org/2007/ops";
body { font-family: serif; text-align: justify; hyphens: auto; -epub-hyphens: auto; }
h2 { text-align: center; font-variant: small-caps; margin: 3em 0 1.5em; page-break-before: always; }
h3 { text-align: center; font-size: 1em; font-weight: normal; font-variant: small-caps; margin: 2em 0 1em; page-break-after: avoid; }
p { margin: 0; text-indent: 1em; }
h2 + p, h3 + p { text-indent: 0; }
b.speaker { font-weight: normal; font-variant: small-caps; letter-spacing: 0.05em; }
span.cite[data-n]::before { content: attr(data-n); font-size: 0.6em; vertical-align: super; color: #777; margin-right: 0.15em; font-family: sans-serif; }
span.cite.mid[data-n]::before { color: #999; }
.titlepage, .imprint, .colophon { text-align: center; text-indent: 0; }
.titlepage h1 { margin-top: 30%; font-size: 1.6em; font-weight: normal; }
.titlepage p, .imprint p, .colophon p { text-indent: 0; margin: 0.8em 0; }
.colophon p { font-size: 0.85em; }
`

func xhtml(lang, title, bodyType, body string) string {
	cssHref := "../css/core.css"
	if bodyType == "frontmatter" {
		cssHref = "css/core.css"
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="` + lang + `" lang="` + lang + `">
<head><title>` + html.EscapeString(title) + `</title><link href="` + cssHref + `" rel="stylesheet" type="text/css"/></head>
<body epub:type="` + bodyType + `">
` + body + `</body>
</html>
`
}

func pack(def classical.Definition, layer classical.Layer, files []*file, numbers bool) []byte {
	lang := def.Language
	ident := fmt.Sprintf("urn:mouseion:classical:%s:r%d", def.Key, def.Revision)
	title := def.WorkTitle
	original := norm.NFC.String(def.OriginalTitle)
	modified := "2026-01-01T00:00:00Z"
	source := "Opera Graeca Adnotata (oga_src " + layer.Release + ")"
	if def.Source.Format == classical.SourceFormatOLACoNLLU {
		source = "Opera Latina Adnotata (" + layer.Release + ")"
	}

	type entry struct{ name, data string }
	var entries []entry
	add := func(name, data string) { entries = append(entries, entry{name, data}) }

	add("META-INF/container.xml", `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="epub/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>
`)
	add("epub/css/core.css", css)
	add("epub/text/titlepage.xhtml", xhtml("en", title, "frontmatter titlepage", fmt.Sprintf(
		`<section class="titlepage" epub:type="titlepage"><h1 epub:type="title"><span xml:lang="%s" lang="%s">%s</span></h1><p>%s</p><p>%s</p></section>
`, lang, lang, html.EscapeString(original), html.EscapeString(title), html.EscapeString(def.WorkAuthor))))
	add("epub/text/imprint.xhtml", xhtml("en", "Imprint", "frontmatter imprint", fmt.Sprintf(
		`<section class="imprint" epub:type="imprint"><h2>Imprint</h2>
<p>This ebook of the original %s text of <i>%s</i> by %s was generated by Mouseion from a pinned source file.</p>
<p>The text is the %s edition as transcribed by the Perseus Digital Library and annotated by %s.</p>
<p>It contains the original text only, exactly as Mouseion analyses it. Citation numbers are shown in the margin.</p>
</section>
`, classical.DisplayName(lang), html.EscapeString(title), html.EscapeString(def.WorkAuthor), html.EscapeString(def.EditionLabel), html.EscapeString(source))))

	var manifest, spine strings.Builder
	var navBody strings.Builder
	navBody.WriteString(`<nav epub:type="toc" id="toc"><h2>Contents</h2><ol>
<li><a href="text/titlepage.xhtml">Titlepage</a></li>
<li><a href="text/imprint.xhtml">Imprint</a></li>
`)
	for _, f := range files {
		name := "text/" + f.id + ".xhtml"
		body := f.body.String()
		if f.book != "" {
			body += "</section>\n"
		}
		add("epub/"+name, xhtml(lang, f.title, "bodymatter", body))
		manifest.WriteString(fmt.Sprintf(`<item href="%s" id="%s" media-type="application/xhtml+xml"/>`+"\n", name, f.id))
		spine.WriteString(fmt.Sprintf(`<itemref idref="%s"/>`+"\n", f.id))
		if f.book != "" {
			navBody.WriteString(fmt.Sprintf(`<li><a href="%s">%s</a>`, name, f.title))
			writeNav(&navBody, f.nav, "text/")
			navBody.WriteString("</li>\n")
		} else {
			navBody.WriteString(fmt.Sprintf(`<li><a href="%s">%s</a>`, name, html.EscapeString(title)))
			writeNav(&navBody, f.nav, "text/")
			navBody.WriteString("</li>\n")
		}
	}
	navBody.WriteString(`<li><a href="text/colophon.xhtml">Colophon</a></li>
</ol></nav>
<nav epub:type="landmarks" id="landmarks"><h2>Landmarks</h2><ol>
<li><a epub:type="bodymatter" href="text/` + files[0].id + `.xhtml">` + html.EscapeString(title) + `</a></li>
</ol></nav>
`)
	add("epub/colophon_placeholder", "")
	entries = entries[:len(entries)-1]
	add("epub/text/colophon.xhtml", xhtml("en", "Colophon", "backmatter colophon", fmt.Sprintf(
		`<section class="colophon" epub:type="colophon"><h2>Colophon</h2>
<p><i>%s</i><br/>was written by<br/>%s.</p>
<p>The original text is the %s edition, as transcribed by the Perseus Digital Library (canonical-%sLit) and annotated by<br/>%s,<br/>released under the <a href="https://creativecommons.org/licenses/by-sa/4.0/">Creative Commons Attribution-ShareAlike 4.0</a> licence.</p>
<p>This ebook is released under the same licence.</p>
<p>It was generated by Mouseion from Reading-unit definition <code>%s</code> revision %d, interpretation <code>%s</code>, generator %s.<br/>Source file SHA-256<br/><code>%s</code>.</p>
</section>
`, html.EscapeString(title), html.EscapeString(def.WorkAuthor), html.EscapeString(def.EditionLabel), map[string]string{"grc": "greek", "la": "latin"}[lang], html.EscapeString(source), def.Key, def.Revision, def.InterpretationVersion, generatorVersion, def.Source.SHA256)))
	add("epub/toc.xhtml", xhtml("en", "Table of Contents", "frontmatter", navBody.String()))

	opf := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid" xml:lang="en">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
<dc:identifier id="uid">%s</dc:identifier>
<dc:title id="title">%s</dc:title>
<dc:title id="original-title">%s</dc:title>
<meta refines="#original-title" property="title-type">expanded</meta>
<dc:creator id="author">%s</dc:creator>
<dc:language>%s</dc:language>
<dc:publisher>Mouseion</dc:publisher>
<dc:source>%s</dc:source>
<dc:rights>CC BY-SA 4.0</dc:rights>
<meta property="dcterms:modified">%s</meta>
</metadata>
<manifest>
<item href="css/core.css" id="core.css" media-type="text/css"/>
<item href="toc.xhtml" id="toc.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item href="text/titlepage.xhtml" id="titlepage" media-type="application/xhtml+xml"/>
<item href="text/imprint.xhtml" id="imprint" media-type="application/xhtml+xml"/>
%s<item href="text/colophon.xhtml" id="colophon" media-type="application/xhtml+xml"/>
</manifest>
<spine>
<itemref idref="titlepage"/>
<itemref idref="imprint"/>
%s<itemref idref="colophon"/>
</spine>
</package>
`, ident, html.EscapeString(title), html.EscapeString(original), html.EscapeString(def.WorkAuthor), lang, html.EscapeString(source), modified, manifest.String(), spine.String())
	add("epub/content.opf", opf)
	_ = numbers

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// MS-DOS time fields only: Modified would add an extra field to mimetype.
	dosDate, dosTime := uint16((2026-1980)<<9|1<<5|1), uint16(0)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "mimetype", Method: zip.Store, ModifiedDate: dosDate, ModifiedTime: dosTime})
	check(err)
	_, _ = w.Write([]byte("application/epub+zip"))
	for _, e := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate, ModifiedDate: dosDate, ModifiedTime: dosTime})
		check(err)
		_, _ = w.Write([]byte(e.data))
	}
	check(zw.Close())
	return buf.Bytes()
}

func writeNav(b *strings.Builder, items []navItem, _ string) {
	if len(items) == 0 {
		return
	}
	b.WriteString("<ol>")
	for _, it := range items {
		b.WriteString(fmt.Sprintf(`<li><a href="text/%s">%s</a>`, it.href, html.EscapeString(it.label)))
		writeNav(b, it.children, "")
		b.WriteString("</li>")
	}
	b.WriteString("</ol>\n")
}
