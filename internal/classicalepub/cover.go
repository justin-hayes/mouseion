package classicalepub

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// The cover mirrors the web GeneratedCover: the language on top, the text's
// title, a rule, and the author on a Greek or Latin surface. It is a plain SVG
// with generic font families only, so it embeds no font and reads identically
// on every Device.
const (
	coverWidth  = 600
	coverHeight = 900
	coverMargin = 54
	// coverOnCover is the text colour of the web cover surface.
	coverOnCover = "#F2E6CC"
	// coverGreek and coverLatin are the web cover surfaces.
	coverGreek = "#22384F"
	coverLatin = "#6A3326"

	coverLabelFontSize  = 20
	coverNormalFontSize = 42
	coverLongFontSize   = 34
	coverLongerFontSize = 28
	coverAuthorFontSize = 26

	coverTitleBottom = 736
	coverRuleY       = 770
	coverAuthorY     = 824
	coverLabelY      = 92
)

// coverTitleLong and coverTitleLonger are the rune counts the web GeneratedCover
// uses to set a title smaller; they match generatedCoverLongTitle and
// generatedCoverLongerTitle.
const (
	coverTitleLong   = 22
	coverTitleLonger = 44
)

// coverValues is the text and tone the SVG shows.
type coverValues struct {
	Surface   string
	Label     string
	Title     string
	TitleLang string
	Author    string
	TitleSize int
}

// newCoverValues computes the cover the same way the web newGeneratedCover
// does, without importing the web package.
func newCoverValues(in Input) coverValues {
	values := coverValues{
		Surface:   coverGreek,
		Label:     coverLanguageLabel(in.Language),
		Title:     strings.TrimSpace(in.WorkTitle),
		TitleLang: "en",
		Author:    strings.TrimSpace(in.WorkAuthor),
		TitleSize: coverNormalFontSize,
	}
	if in.Language == "la" {
		values.Surface = coverLatin
	}
	if original := distinctCoverTitle(in.WorkTitle, in.OriginalTitle); original != "" {
		values.Title = original
		values.TitleLang = strings.TrimSpace(in.Language)
	}
	switch length := utf8.RuneCountInString(values.Title); {
	case length > coverTitleLonger:
		values.TitleSize = coverLongerFontSize
	case length > coverTitleLong:
		values.TitleSize = coverLongFontSize
	}
	return values
}

// distinctCoverTitle is the original title to show: empty when it only repeats
// the English title, ignoring case and spacing (ADR 0132).
func distinctCoverTitle(title, original string) string {
	fold := func(value string) string { return strings.ToLower(strings.Join(strings.Fields(value), " ")) }
	if fold(original) == fold(title) {
		return ""
	}
	return strings.TrimSpace(original)
}

// coverLanguageLabel names the Definition language the way the web cover does.
func coverLanguageLabel(language string) string {
	switch language {
	case "grc":
		return "Greek"
	case "la":
		return "Latin"
	}
	return strings.ToUpper(strings.TrimSpace(language))
}

// coverSVG renders the fixed cover image. Its bytes depend only on Input.
func coverSVG(in Input) []byte {
	values := newCoverValues(in)
	var svg strings.Builder
	svg.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	fmt.Fprintf(&svg, `<svg xmlns="http://www.w3.org/2000/svg" version="1.1" width="%d" height="%d" viewBox="0 0 %d %d" role="img">`+"\n",
		coverWidth, coverHeight, coverWidth, coverHeight)
	fmt.Fprintf(&svg, `<rect width="%d" height="%d" fill="%s"/>`+"\n", coverWidth, coverHeight, values.Surface)
	fmt.Fprintf(&svg, `<text class="cover__language" x="%d" y="%d" font-family="sans-serif" font-size="%d" font-weight="600" letter-spacing="4" fill="%s">%s</text>`+"\n",
		coverMargin, coverLabelY, coverLabelFontSize, coverOnCover, xmlText(values.Label))

	lines := coverTitleLines(values.Title, values.TitleSize)
	lineHeight := values.TitleSize * 115 / 100
	firstBaseline := coverTitleBottom - (len(lines)-1)*lineHeight
	for index, line := range lines {
		fmt.Fprintf(&svg, `<text class="cover__title" x="%d" y="%d" text-anchor="middle" xml:lang="%s" font-family="serif" font-size="%d" font-weight="600" fill="%s">%s</text>`+"\n",
			coverWidth/2, firstBaseline+index*lineHeight, xmlText(values.TitleLang), values.TitleSize, coverOnCover, xmlText(line))
	}

	fmt.Fprintf(&svg, `<line class="cover__rule" x1="%d" y1="%d" x2="%d" y2="%d" stroke="%s" stroke-width="2"/>`+"\n",
		coverWidth/2-20, coverRuleY, coverWidth/2+20, coverRuleY, coverOnCover)
	fmt.Fprintf(&svg, `<text class="cover__author" x="%d" y="%d" text-anchor="middle" font-family="serif" font-size="%d" font-style="italic" fill="%s">%s</text>`+"\n",
		coverWidth/2, coverAuthorY, coverAuthorFontSize, coverOnCover, xmlText(values.Author))
	svg.WriteString("</svg>\n")
	return []byte(svg.String())
}

// coverTitleLines wraps a title at word boundaries so every sizing step fits
// the cover. A word longer than a line stays on its own line.
func coverTitleLines(title string, fontSize int) []string {
	words := strings.Fields(title)
	if len(words) == 0 {
		return nil
	}
	maxRunes := coverTitleLineRunes(fontSize)
	lines := make([]string, 0, len(words))
	current := ""
	for _, word := range words {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if current != "" && utf8.RuneCountInString(candidate) > maxRunes {
			lines = append(lines, current)
			current = word
			continue
		}
		current = candidate
	}
	return append(lines, current)
}

// coverTitleLineRunes is how many runes fit the cover at a title size. The
// estimate mirrors the web cover's padded face and serif title.
func coverTitleLineRunes(fontSize int) int {
	switch fontSize {
	case coverLongerFontSize:
		return 32
	case coverLongFontSize:
		return 26
	default:
		return 21
	}
}
