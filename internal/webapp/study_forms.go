package webapp

import (
	"context"
	"log"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// principalPartsSeparator is how the dictionary index joins a verb's
// principal parts.
const principalPartsSeparator = " · "

// loadCardForms looks the card's word up in the dictionary index and gives its
// answer side the word's key forms (issue #3201). The card's sentence is the
// lookup's context, so a homograph's forms follow the sense the sentence
// favours. The forms come from the index only, never from Corpus analysis: no
// index, no entry, or a failed read leaves the line off, and the card renders
// as it would without one.
func (h *Handler) loadCardForms(ctx context.Context, language string, progress domain.StudyProgress, face *cardFace) {
	lexical := h.services.Dictionary
	if lexical == nil || progress.IsIdiom() || !studyFormsApply(language, progress.UPOS) {
		return
	}
	entry, found, err := lexical.Lookup(ctx, enrichment.LexicalLookupRequest{
		Language: language, CanonicalLemma: progress.CanonicalLemma, UPOS: progress.UPOS,
		TargetWord: face.Target, RepresentativeSentence: face.Before + face.Target + face.After,
	})
	if err != nil {
		log.Printf("mouseion: look up Study card forms: %v", err)
		return
	}
	if found {
		face.Forms = studyFormsLine(language, progress.UPOS, face.Headword, entry)
	}
}

// studyFormsApply reports whether a word of the language and part of speech can
// have a forms line: nouns in German, Italian and Modern Greek, and German and
// Italian verbs. Every other language and part of speech has none.
func studyFormsApply(language, upos string) bool {
	upos = strings.ToUpper(strings.TrimSpace(upos))
	switch canonicalization.NormalizeLanguage(language) {
	case "de":
		return upos == "NOUN" || upos == "VERB"
	case "it":
		return upos == "NOUN" || upos == "VERB"
	case "el":
		return upos == "NOUN"
	default:
		return false
	}
}

// studyFormsLine is the key forms a Study card shows after its part of speech,
// from the word's dictionary entry: a noun's article and plural ("der Krieg,
// die Kriege"), or a German verb's principal parts in the dictionary's order.
// A missing field is left out, and it is empty when nothing is left.
func studyFormsLine(language, upos, headword string, entry enrichment.LexicalEntry) string {
	if !studyFormsApply(language, upos) {
		return ""
	}
	language = canonicalization.NormalizeLanguage(language)
	if strings.EqualFold(strings.TrimSpace(upos), "VERB") {
		if language == "it" {
			return italianPrincipalParts(entry.PrincipalParts)
		}
		return germanPrincipalParts(entry.PrincipalParts)
	}
	article, plural := strings.TrimSpace(entry.Article), strings.TrimSpace(entry.Plural)
	if article == "" && plural == "" {
		return ""
	}
	line := withArticle(article, strings.TrimSpace(headword))
	if plural != "" {
		line += ", " + withArticle(pluralArticle(language, entry.Gender), plural)
	}
	return line
}

// germanPrincipalParts lists a German verb's principal parts, comma-separated
// in the dictionary's order, or nothing when any part is missing.
func germanPrincipalParts(stored string) string {
	var parts []string
	for part := range strings.SplitSeq(stored, principalPartsSeparator) {
		if part = strings.TrimSpace(part); part == "" {
			return ""
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}

// italianPrincipalParts lists an Italian verb's stored parts: the first three
// (first-person present, past historic, past participle) comma-separated, and
// the auxiliary, when stored, in parentheses ("vado, andai, andato (essere)").
// It is empty unless the value holds three or four non-empty parts.
func italianPrincipalParts(stored string) string {
	parts := strings.Split(stored, principalPartsSeparator)
	if len(parts) != 3 && len(parts) != 4 {
		return ""
	}
	for i, part := range parts {
		if parts[i] = strings.TrimSpace(part); parts[i] == "" {
			return ""
		}
	}
	line := strings.Join(parts[:3], ", ")
	if len(parts) == 4 {
		line += " (" + parts[3] + ")"
	}
	return line
}

// pluralArticle is the nominative plural definite article of a noun: German's
// is always die, Modern Greek's follows the gender (οι, or τα for a neuter) and
// is unknown without one. Italian's is never shown.
func pluralArticle(language, gender string) string {
	switch language {
	case "de":
		return "die"
	case "el":
		switch strings.TrimSpace(gender) {
		case "Masc", "Fem":
			return "οι"
		case "Neut":
			return "τα"
		}
	}
	return ""
}

// withArticle puts an article before a form; an elided article (l') joins it
// without a space.
func withArticle(article, form string) string {
	switch {
	case article == "":
		return form
	case strings.HasSuffix(article, "'") || strings.HasSuffix(article, "’"):
		return article + form
	default:
		return article + " " + form
	}
}
