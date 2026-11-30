# Classical EPUB conventions and KOReader rendering

**Research date:** 2026-11-30

**Scope:** Wayfinder ticket #3031 (map #3030). What a well-formed classical (Greek and Latin) EPUB should contain, using Standard Ebooks (SE) as the quality model, and which of those features KOReader's crengine renders or ignores.

## Sources and versions

| Source | Revision read |
| --- | --- |
| SE Manual of Style, `standardebooks.org/manual/latest/single-page` | fetched 2026-11-30 |
| `standardebooks/tools` (the `se` CLI, templates, bundled epubcheck 5.3.0) | `e48ff5e3` |
| `koreader/crengine` | `a459d926` |
| `koreader/koreader` | `f748eaa9` |
| `koreader/koreader-fonts` | HEAD, 2026-11-30 |

Rendering claims come from reading crengine and KOReader source. **Nothing here was run on a device.** Items marked *(verify on device)* should be tested before the ADR relies on them.

## Recommendation in brief

Every feature is either **Rendered** (KOReader acts on it), **Ignored** (harmless, kept for correctness, accessibility, validation or other readers), or **Needs care** (works only if the generator avoids a pitfall).

| Feature | Verdict | Note |
| --- | --- | --- |
| EPUB 3 nav document (`nav epub:type="toc"`) | Rendered | crengine reads it in preference to NCX. |
| `toc.ncx` | Ignored for EPUB 3 | Only a fallback when no nav is found. Optional. |
| Landmarks `nav` | Ignored | crengine only uses it as a fallback when no `toc` nav exists. Keep for correctness. |
| `xml:lang="grc"` / `"la"` on content | Needs care | `la` gets a Latin pattern; `grc` gets no Greek pattern. See "Hyphenation". |
| Polytonic Greek as precomposed NFC | Rendered | Bundled Noto Serif and FreeSerif cover all of U+1F00-1FFF. |
| Embedded fonts | Unnecessary | Device fonts already cover polytonic Greek. Embedding is honoured only when the reader turns it on. |
| Semantic structure (`section`, `epub:type`) | Ignored | No visual effect; harmless and valuable elsewhere. |
| Verse as `p` > `span` lines with SE CSS | Rendered | Plain block/padding/indent CSS. |
| Citation `id`s on divisions and lines | Ignored by display; Rendered as link targets | Needed for ToC and cross-references. |
| Visible line or section numbers | Needs care | crengine has no CSS counters. Static `::before` with `attr()` is parsed. *(verify on device)* |
| Colophon / imprint / uncopyright pages | Rendered as ordinary pages | Plain XHTML. |
| `dc:` metadata (title, creator, language, source, rights) | Rendered in KOReader's book info | Not typographic. |
| epubcheck passing | Not a reader feature | Catches ToC, id and metadata errors before a device sees them. |

## Standard Ebooks practice that applies

### Document structure

- Every XHTML file is `<html ... xml:lang="LANG">` with EPUB and SE vocab prefixes (manual 1.1.2; `tools/se/data/templates/chapter-template.xhtml`).
- Structure is `section` or `article` elements nested to match the work, each with an `id` and an `epub:type` such as `chapter`, `part`, `z3998:subchapter`. Headings sit in a `header` with `h2`..`h6` and `epub:type="title"` (manual 1.x, 7.2).
- `id`s that are not otherwise standardised derive from the closest parent section: `parent-id` + `-` + element name + `-N` (manual 5.1.2.8).
- Individual items in a collection (one poem in a poetry book) are `article`; a poem inside a novel is a `blockquote` (manual 4.1.1.1.3, 7.5.5).

### Verse

- SE has no true poetry markup; it conscripts HTML (manual 7.5). A stanza is a `p`; each line is a `span`, followed by `<br/>` except the last line of the stanza.
- The wrapping element carries `epub:type="z3998:poem"` (whole poem), `z3998:verse` (fragment), `z3998:song` or `z3998:hymn` (manual 7.5.6).
- CSS makes lines blocks with a hanging indent: `p > span { display:block; padding-left:1em; text-indent:-1em }`, `span + br { display:none }`, `p + p { margin-top:1em }`. Indented lines use classes `i1`, `i2`, ... (manual 7.5.1-7.5.4).
- Elided lines use `<span class="elision">⋮</span>` (manual 7.5.7).
- **Line numbers.** The only line-number convention is an id: `<section-id>-line-N` on the `span` for a referenced line, where N counts lines from 1 across the flattened section, excluding headers (manual 5.1.2.9). SE does not print line numbers in the margin; it uses ids so endnotes and cross-references can link to a line. Printing numbers is a Mouseion choice, not an SE convention.
- **Prose citation divisions.** SE has no convention for Stephanus, Bekker or book.chapter.section numbers. The nearest practice is the id scheme above.

### Greek and Latin text

- Greek script is set in italics in SE's English-language books (manual 8.18.1). That rule exists for Greek quoted inside English prose and does not carry over to a book that is wholly Greek.
- Breathing marks and accents use **precomposed characters where they exist**; otherwise the combining mark (U+0313, U+0314), and spacing U+02BC / U+02BD only when no letter is involved (manual 8.18.2).
- `tools/se/typography.py:591` `normalize_greek` is the SE lint's own definition of well-formed Greek: NFKC, Latin look-alikes mapped to Greek (`a`→`α`, `o`→`ο`, `w`→`ω`, Latin iota→`ι`), circumflex U+0302 → perispomeni U+0342, dot below U+0323 → ypogegrammeni U+0345, marks ordered with breathing before other marks, and finally **NFC**. Lint messages `t-042`, `t-055`, `t-073` reject `‘`/`’` used as breathings, a lone `´`, and unnormalised Greek (`se_epub_lint.py:463-494`, `3385`, `3551`).
- Foreign text carries `xml:lang` using an IETF tag, on the highest-level element possible (manual 5.3.1). Whole blocks use block-level `xml:lang` (manual 8.2.9.6). Unknown language is `und` (8.2.9.8). Neither manual nor templates mention `grc`; SE's own Greek is quoted fragments.
- SE `core.css` sets `hyphens: auto` for body text and `hyphens: none` for epigraphs and headings (`data/templates/core.css`, `epigraph.css`).
- Fonts: SE ships no embedded text fonts in the EPUB; it relies on the reading system. Cover and title pages embed SVG-converted type only.

### Front and back matter, colophon, imprint

- Content order: titlepage first, imprint second, body, colophon second-to-last, uncopyright last (manual 6.3.1, 6.4.1, 6.6.1, 6.7.1). There is no separate cover page in the flow; the cover is an image in metadata.
- The **imprint** states the source of the transcription and of the page scans, with links, in the sentence "This particular ebook is based on a transcription from X and on digital scans from Y." It adjusts to "various sources" when several are used (manual 6.4.4).
- The **colophon** names the producer, transcribers and proofreaders, the original publication date (wrapped in `time`; BCE dates are not wrapped, manual 6.6.7.1.3), the translator when relevant, the cover art and its artist, and the typefaces used on the cover. Every proper name links to Wikipedia or is wrapped in `b epub:type="z3998:personal-name"` (manual 6.6.4). Anonymous parties use fixed strings (6.6.4.4).
- The **uncopyright** is a fixed template stating the public-domain status, with no variation (manual 6.7.2).
- SE's structure is fixed to its own publisher identity. For Mouseion the transferable parts are: state the source, state who contributed, state the licence. The wording and the logo are SE-specific.

### Navigation document

- The ToC is the EPUB 3 nav document. First child is `nav epub:type="toc"` with an `h2` and a nested `ol`; titlepage, imprint, colophon and uncopyright are listed; a half-title entry carries a nested `ol` for the contents; roman numerals are wrapped in `span epub:type="z3998:roman"` (manual 6.2.1).
- A second `nav epub:type="landmarks"` lists the start of body text and major back-matter sections (manual 6.2.2).
- For older readers SE's build also generates `toc.ncx` and a `guide` from the nav (`se_epub_build.py:1581-1636`). Its docstring: "Generate an toc.ncx file from the ToC for older readers."

### epubcheck

- The SE toolchain bundles epubcheck 5.3.0 (`tools/se/data/epubcheck/CHANGELOG.txt`) and runs it on the compatibility EPUB, failing the build on any error message (`se_epub_build.py:1706-1754`). Its own lint explicitly leaves dangling figure refs to epubcheck (`se_epub_lint.py:2254`) and validates CFIs itself because epubcheck does not (`se_epub_lint.py:4423`).
- For Mouseion, "passes epubcheck" is a pass/fail gate with no SE-specific rule set involved.

## What KOReader (crengine) does with it

### Table of contents

`crengine/src/epubfmt.cpp:1698-1710`: for an EPUB 3 package with a nav item, crengine parses the nav first. The source comment explains the choice: Sigil ships a stale `toc.ncx` in EPUB 3 but keeps nav up to date. NCX is read only when no nav ToC was found or the page map is missing (`:1792`). Inside the nav, `epub:type="toc"` is preferred and `landmarks` is used only as a fallback (`:1715-1762`).

**Consequence:** the nav is authoritative; NCX can be omitted for KOReader. Nested `ol` becomes nested ToC levels. This is where citation hierarchy (work → book → chapter) shows up on the device.

### Language and hyphenation

- crengine matches the language tag against a fixed table (`crengine/src/textlang.cpp:55-115`), tries the full tag then the part before the first `-` (`:181-205`), and otherwise falls back to **English_US** (`textlang.h:29`).
- The table has `la` → `Latin.pattern` and `la-lit` → `Latin_liturgical.pattern`. It has `el` → `Greek.pattern`. It has **no `grc` entry**, and `grc` is not among the aliases in KOReader (`readertypography.lua:69`, `el` aliased only to `ell`).
- `Greek.pattern` is not modern Greek. Its header reads "Unicode hyphenation patterns for Ancient Greek ... File name: hyph-grc.tex" by D. Filippou, and it contains the U+1F00-1FFF polytonic letters (`cr3gui/data/hyph/Greek.pattern`, checked: 155 non-basic characters including Greek Extended). The `el` tag selects it.
- So `xml:lang="grc"` yields English patterns, which do not break Greek words in practice; `xml:lang="el"` would yield proper ancient-Greek hyphenation but mislabels the text for screen readers and other tools. Per-element language is honoured only when KOReader's "embedded language tags" setting is on, which is its default (`readertypography.lua:139`; the crengine default `TEXTLANG_DEFAULT_EMBEDDED_LANGS_ENABLED` is false, `textlang.h:25`, and KOReader overrides it). The book-level main language comes from the `dc:language` metadata. The reader can also pick a dictionary by hand in the typography menu.
- Hyphenation can be disabled in CSS with `hyphens: none` (`lvstsheet.cpp:50-55,171`). Soft hyphens can be inserted by the generator and honoured when the hyphenation mode is "soft hyphens only".

### Fonts

- KOReader bundles `NotoSerif-{Regular,Italic,Bold,BoldItalic}`, `NotoSans`, `FreeSerif`, `FreeSans` (`koreader-fonts`; `koreader/Makefile:156` installs `resources/fonts`).
- Checked with fontTools: `NotoSerif-Regular`, `NotoSerif-Italic` and `FreeSerif` each map all 233 assigned code points in U+1F00-1FFF plus U+0313, U+0342 and U+0345. Polytonic Greek therefore renders on the device with no embedding, in the default serif.
- Embedded fonts (`@font-face`) are parsed (`lvstsheet.cpp:2644`) but only used when "embedded fonts" is enabled in the reader (`credocument.lua:1363`, setting `crengine.doc.embedded.fonts.enabled`). The user's own fonts can also be set as fallback fonts (`readerfont.lua:347`). Embedding would cost size and provide nothing a stock device lacks.
- Precomposed vs. combining: Unicode FAQ guidance used by SE (NFC) maximises the chance each glyph is a single cmap entry. Both forms are in the bundled fonts; mark-stacking quality for non-precomposed sequences depends on the font's GPOS and was not tested.

### CSS

- crengine implements a large CSS subset (`lvstsheet.cpp`). Relevant to a generated classical EPUB: `display:block`, `padding`, `margin`, `text-indent` (including negative), `text-align`, `hyphens`, `font-style`, `font-variant`, `font-feature-settings`, `::before`/`::after` with `content` including `attr()` (`lvstsheet.cpp:1525-1545`).
- **Namespaces are not handled.** `@namespace` is accepted and ignored: "we don't handle prefixes and namespaces, all elements and CSS selectors are/target a single global namespace" (`lvstsheet.cpp:2630`). SE's `[epub|type~="z3998:poem"]` selectors may therefore not match. Generated CSS should select on classes (`.verse`, `.line`) as well as, or instead of, `epub:type`. *(verify on device)*
- CSS counters (`counter-reset`, `counter-increment`, `counter()`) are not implemented; only `@counter-style` for list markers is recognised (`lvstsheet.cpp:2619,2672`). A search found no counter evaluation for `content`.
- Users can switch off the book's embedded CSS or override it (`credocument.lua:1357`), so a book must stay readable with its stylesheet disabled. The semantic markup does that job.

### Line numbers

KOReader has no line-number display for reflowed documents. Options, in order of cost:

1. **Marginal numbers via `::before { content: attr(data-n) }`** on every fifth line (generator writes `data-n="5"`). The parser supports `attr()` in `content`. *(verify on device, in particular that the pseudo-element on a `display:block` span lays out as a margin number rather than inline text.)*
2. **Numbers as real text** in a separate `span class="ln"` per fifth line. Always renders, but pollutes selection, Highlights, and Lookup context unless the span is excluded from them, which crengine cannot do.
3. **No visible numbers.** Rely on the ToC and `-line-N` ids.

Option 3 is the one that cannot damage Highlights, Lookups and the Document digest. Visible numbers are worth deciding deliberately.

## Recommended feature list for the generator

Each item carries its verdict from the table above.

1. **EPUB 3 package** with a nav document whose nested `ol` follows the citation hierarchy (work → Constituent book → division). *Rendered.*
2. `toc.ncx` and `guide` for legacy readers. *Ignored by KOReader; optional.*
3. **Landmarks nav** (start of text, colophon). *Ignored by KOReader; keep.*
4. **One content file per citation division** (or per Constituent book, split at a size cap), with `section`/`article` + `epub:type` + stable `id`s using the SE derivation. *Ignored for display; supplies ToC targets.*
5. **Verse as `p > span` lines** with a hanging-indent class-based stylesheet; `z3998:poem` / `z3998:verse` on the wrapper. *Rendered (style by class).*
6. **Line `id`s** on every line (`<id>-line-N`); optionally `data-n` on every fifth line. *Ids ignored in display but give link targets.*
7. **Language tags:** `xml:lang` and `dc:language` as the true ISO code (`grc`, `la`). Decision needed on `grc` hyphenation (see open questions). *Needs care.*
8. **Greek in NFC with SE's `normalize_greek` rules**: precomposed letters, perispomeni U+0342, ypogegrammeni U+0345, no `‘`/`’` breathings. *Rendered with the bundled fonts.*
9. **No embedded fonts.** *N/A.*
10. **`hyphens: none` on headings and titles**; body hyphenation left to the reader. *Rendered.*
11. **Title page, imprint, colophon, uncopyright-equivalent** as plain XHTML at the SE positions, stating source, contributors and licence per layer. *Rendered as pages.*
12. **`dc:` metadata**: title, creator, language, identifier, source, rights, date. *Shown in KOReader's book information.*
13. **Cover:** an image declared in metadata (`cover-image`), with no cover page in the reading flow, as SE does. *Rendered by KOReader as the library cover.*
14. **epubcheck 5.x clean** as a build gate. *Not a reader feature.*

## Open questions for the grilling

- **`grc` hyphenation.** Options: (a) tag text `grc` and accept no hyphenation; (b) tag `grc` and insert soft hyphens from the same patterns (`hyph-grc`) at build time, which works under the user's default mode only if soft hyphens are honoured, not confirmed here; (c) tag `el`, which hyphenates but mislabels. Recommendation: (a) at first, since polytonic lines are short and justified-text rivers are tolerable, and measure.
- **Visible line numbers.** Which of options 1-3 above. Option 1 needs an on-device test.
- **Namespace selectors.** Confirm class-based selectors are enough, or test that `[epub|type~=...]` matches.
- **Livy-scale Books.** crengine builds one document tree per book. Size limits and render time were not measured; the ticket map lists this separately.
- **Colophon content.** What each layer's licence requires on the page belongs to ADR 0111 and `doc/third-party-data.md`, not to SE practice.
