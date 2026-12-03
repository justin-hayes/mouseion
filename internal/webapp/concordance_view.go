package webapp

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/a-h/templ"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// corpusSubtitle says what the Corpus page is for, naming the study language in
// English ("German"). It is empty when the page has no study language.
func corpusSubtitle(studyLanguage string) string {
	if studyLanguage == "" {
		return ""
	}
	name := studyLanguage
	if tag, err := language.Parse(studyLanguage); err == nil {
		if english := display.English.Tags().Name(tag); english != "" {
			name = english
		}
	}
	return "See every place a word appears in your " + name + " books."
}

// concordanceHeading is the applied lookup named in parts: the words that
// introduce it, the lemma or form itself and, for a lemma lookup that has one,
// its part of speech. A parallels lookup is one phrase with no term.
type concordanceHeading struct {
	Prefix, Term, Part string
}

// concordanceHeadingParts splits the applied-lookup heading so the page can
// show the lemma and its part of speech as such while the heading still reads
// "Forms of Krieg · noun".
func concordanceHeadingParts(lookup domain.ConcordanceLookup, result domain.ConcordanceResult) concordanceHeading {
	if concordanceConstruction(lookup) {
		return concordanceHeading{Prefix: "Parallels of " + concordanceConstructionHeading(lookup)}
	}
	term := concordanceHeadingTerm(lookup, result)
	if result.Match == domain.ConcordanceMatchLemma {
		return concordanceHeading{Prefix: "Forms of ", Term: term, Part: concordanceResultPartOfSpeech(lookup, result)}
	}
	return concordanceHeading{Prefix: "Word form ", Term: term}
}

// concordanceFormURL is the address of one form of the "Forms found" filter:
// the applied lemma lookup on page 1, narrowed to the form (or, for the empty
// form, to every form).
func concordanceFormURL(lookup domain.ConcordanceLookup, result domain.ConcordanceResult, form domain.ConcordanceForm) string {
	applied := concordanceAppliedLookup(lookup, result)
	applied.Form = form.Surface
	return vocabularyConcordancePageURL(1, applied)
}

// concordanceSwapAttributes are the htmx attributes of a link that replaces the
// results in place, with the same recovery rules as a new search.
func concordanceSwapAttributes(href string) templ.Attributes {
	const recovery = "target:#concordance-recovery select:#concordance-recovery swap:outerHTML push:false"
	return templ.Attributes{
		"hx-get": href, "hx-target": "#concordance-results", "hx-select": "#concordance-results",
		"hx-swap": "outerHTML", "hx-push-url": "true", "hx-sync": "#concordance-workflow:replace",
		"hx-config": "timeout:9s", "hx-indicator": "#concordance-pending",
		"hx-status:409": recovery, "hx-status:4xx": recovery, "hx-status:5xx": recovery,
	}
}

// concordanceFormChipAttributes are a form chip's swap attributes, plus
// aria-current on the form the lookup is narrowed to.
func concordanceFormChipAttributes(href string, applied bool) templ.Attributes {
	attributes := concordanceSwapAttributes(href)
	if applied {
		attributes["aria-current"] = "true"
	}
	return attributes
}

// concordanceTocHiddenText says how many matches the page leaves out because
// they sit in a Book's table of contents.
func concordanceTocHiddenText(hidden int64) string {
	if hidden == 1 {
		return "1 match in the table of contents is hidden"
	}
	return fmt.Sprintf("%d matches in the table of contents are hidden", hidden)
}

// concordanceSnippetRunes is how much of a sentence each side of the key word
// keeps in a row. The complete sentence is one disclosure away, so a row only
// has to show the key word in its surroundings, on a phone as well as a desktop.
const concordanceSnippetRunes = 90

// A sentence with authorial line breaks (verse, a play) is never cut: its lines
// are its structure and the summary shows each break.

// concordanceSnippetBefore keeps the end of the text before the key word,
// starting at a word boundary and marked with an ellipsis when it was cut.
func concordanceSnippetBefore(text string) string {
	if utf8.RuneCountInString(text) <= concordanceSnippetRunes || strings.Contains(text, "\n") {
		return text
	}
	runes := []rune(text)
	tail := runes[len(runes)-concordanceSnippetRunes:]
	if !unicode.IsSpace(runes[len(runes)-concordanceSnippetRunes-1]) {
		if cut := indexSpace(tail); cut >= 0 {
			tail = tail[cut+1:]
		}
	}
	return "… " + string(tail)
}

// concordanceSnippetAfter keeps the start of the text after the key word, ending
// at a word boundary and marked with an ellipsis when it was cut.
func concordanceSnippetAfter(text string) string {
	if utf8.RuneCountInString(text) <= concordanceSnippetRunes || strings.Contains(text, "\n") {
		return text
	}
	runes := []rune(text)
	head := runes[:concordanceSnippetRunes]
	if !unicode.IsSpace(runes[concordanceSnippetRunes]) {
		for cut, r := range slices.Backward(head) {
			if unicode.IsSpace(r) {
				head = head[:cut]
				break
			}
		}
	}
	return strings.TrimRightFunc(string(head), unicode.IsSpace) + " …"
}

func indexSpace(runes []rune) int {
	for i, r := range runes {
		if unicode.IsSpace(r) {
			return i
		}
	}
	return -1
}

// concordanceFormFiltered reports a lemma lookup narrowed to one form, so the
// page names the filter and always offers the way back to every form.
func concordanceFormFiltered(lookup domain.ConcordanceLookup, result domain.ConcordanceResult) bool {
	return lookup.Form != "" && result.Match == domain.ConcordanceMatchLemma
}
