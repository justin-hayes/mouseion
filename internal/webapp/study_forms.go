package webapp

import (
	"context"
	"log"
	"strings"
	"unicode"
	"unicode/utf8"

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
// have a forms line: German, Italian, Modern Greek and French nouns and verbs,
// and Ancient Greek nouns, verbs and adjectives. Every other language and part
// of speech has none.
func studyFormsApply(language string, upos domain.UPOS) bool {
	upos = domain.UPOS(strings.ToUpper(strings.TrimSpace(string(upos))))
	switch canonicalization.NormalizeLanguage(language) {
	case "de", "it", "el", "fr":
		return upos == "NOUN" || upos == "VERB"
	case "grc":
		return upos == "NOUN" || upos == "ADJ" || upos == "VERB"
	default:
		return false
	}
}

// studyFormsLine is the key forms a Study card shows after its part of speech,
// from the word's dictionary entry: a noun's article and plural ("der Krieg,
// die Kriege"), a German verb's principal parts in the dictionary's order, an
// Italian verb's principal parts and auxiliary, a Modern Greek verb's aorist, or
// a French verb's past participle and auxiliary. A missing field is left out,
// and it is empty when nothing is left.
func studyFormsLine(language string, upos domain.UPOS, headword string, entry enrichment.LexicalEntry) string {
	if !studyFormsApply(language, upos) {
		return ""
	}
	language = canonicalization.NormalizeLanguage(language)
	if strings.EqualFold(strings.TrimSpace(string(upos)), "VERB") {
		switch language {
		case "grc":
			return ancientGreekVerbForms(strings.TrimSpace(headword), entry)
		case "el":
			return modernGreekVerbForms(entry.PrincipalParts)
		case "it":
			return italianPrincipalParts(entry.PrincipalParts)
		case "fr":
			return frenchVerbForms(entry.PrincipalParts)
		}
		return germanPrincipalParts(entry.PrincipalParts)
	}
	if language == "grc" && strings.EqualFold(strings.TrimSpace(string(upos)), "ADJ") {
		return ancientGreekAdjectiveForms(strings.TrimSpace(headword), entry)
	}
	switch language {
	case "fr":
		return frenchNounForms(strings.TrimSpace(headword), entry)
	case "grc":
		return ancientGreekNounForms(strings.TrimSpace(headword), entry)
	}
	if language == "de" && entry.AdjectivalNoun {
		return germanAdjectivalNounForms(strings.TrimSpace(headword), entry.HasFemaleEquivalent)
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

// germanAdjectivalNounForms is a German Adjectival noun's three shapes, built
// from the weak headword (ADR 0172 decision 4): the weak singular with its
// article, the strong masculine after ein and the weak plural. The article is
// "der/die" when Kaikki records a female equivalent and "der" alone when it does
// not. The dictionary's own article and plural are ignored for these words.
func germanAdjectivalNounForms(headword string, hasFemaleEquivalent bool) string {
	if headword == "" {
		return ""
	}
	article := "der"
	if hasFemaleEquivalent {
		article = "der/die"
	}
	return withArticle(article, headword) + ", ein " + headword + "r, die " + headword + "n"
}

// frenchNounForms applies ADR 0102's French article rule to a noun's dictionary
// entry: le/la before a consonant or an aspirated h; l' with a gender label
// before a vowel; the bare headword with a label for any other h or an uncertain
// initial such as y; the bare headword when the gender is missing or conflicting.
// The plural is always preceded by les, and "invariable" repeats the headword.
// It is empty when there is no article, label or plural to show.
func frenchNounForms(headword string, entry enrichment.LexicalEntry) string {
	var article, label string
	switch strings.TrimSpace(entry.Gender) {
	case "Masc":
		article, label = "le", "(m.)"
	case "Fem":
		article, label = "la", "(f.)"
	}
	singular := headword
	if label != "" {
		first, _ := utf8.DecodeRuneInString(strings.ToLower(headword))
		switch {
		case first == 'h' && strings.TrimSpace(entry.HStatus) == "aspirated":
			singular = withArticle(article, headword)
		case strings.ContainsRune(frenchElisionVowels, first):
			singular = withArticle("l'", headword) + " " + label
		case first == 'h' || first == 'y' || !unicode.IsLetter(first):
			singular = headword + " " + label
		default:
			singular = withArticle(article, headword)
		}
	}
	plural := strings.TrimSpace(entry.Plural)
	if plural == "invariable" {
		plural = headword
	}
	if plural != "" {
		return singular + ", " + withArticle("les", plural)
	}
	if singular == headword {
		return ""
	}
	return singular
}

// ancientGreekNounForms is an Ancient Greek noun's headword, full genitive and
// article ("λόγος, λόγου, ὁ"), from the head template's forms (ADR 0168). Several
// genitives are joined by " / " in the template's order. A common-gender noun
// shows both articles, and a plural-only noun the nominative plural article. A
// missing genitive or gender is left out; it is empty when both are missing.
func ancientGreekNounForms(headword string, entry enrichment.LexicalEntry) string {
	var genitives, articles []string
	for _, genitive := range entry.Genitives {
		if genitive = strings.TrimSpace(genitive); genitive != "" {
			genitives = append(genitives, genitive)
		}
	}
	for _, gender := range entry.Genders {
		if article := ancientGreekArticle(gender, entry.PluralOnly); article != "" {
			articles = append(articles, article)
		}
	}
	if len(genitives) == 0 && len(articles) == 0 {
		return ""
	}
	parts := []string{headword}
	if len(genitives) > 0 {
		parts = append(parts, strings.Join(genitives, " / "))
	}
	if len(articles) > 0 {
		parts = append(parts, strings.Join(articles, ", "))
	}
	return strings.Join(parts, ", ")
}

// ancientGreekAdjectiveForms is an Ancient Greek adjective's headword and full
// nominative singular forms ("ἀγαθός, ἀγαθή, ἀγαθόν"; "ἄδικος, ἄδικον" for a
// two-ending adjective), from the head template (ADR 0171). Alternatives within
// one slot are joined by " / " in the template's order. It is empty without a
// neuter, so a card never shows a half line.
func ancientGreekAdjectiveForms(headword string, entry enrichment.LexicalEntry) string {
	neuters := trimmedForms(entry.Neuters)
	if len(neuters) == 0 {
		return ""
	}
	parts := []string{headword}
	if feminines := trimmedForms(entry.Feminines); len(feminines) > 0 {
		parts = append(parts, strings.Join(feminines, " / "))
	}
	parts = append(parts, strings.Join(neuters, " / "))
	return strings.Join(parts, ", ")
}

func trimmedForms(forms []string) []string {
	var kept []string
	for _, form := range forms {
		if form = strings.TrimSpace(form); form != "" {
			kept = append(kept, form)
		}
	}
	return kept
}

// ancientGreekVerbForms is an Ancient Greek verb's headword followed by its
// principal parts, joined by " · " (ADR 0170): future, aorist, perfect active,
// perfect middle/passive and aorist passive. A part the tables lack shows as
// "—" in its slot so every part keeps its position. It is empty when every part
// is missing, because the present alone is no line.
func ancientGreekVerbForms(headword string, entry enrichment.LexicalEntry) string {
	parts := []string{headword}
	found := false
	for slot := range ancientGreekVerbPartCount {
		part := ""
		if slot < len(entry.GreekVerbParts) {
			part = strings.TrimSpace(entry.GreekVerbParts[slot])
		}
		if part == "" {
			part = "—"
		} else {
			found = true
		}
		parts = append(parts, part)
	}
	if !found {
		return ""
	}
	return strings.Join(parts, principalPartsSeparator)
}

// ancientGreekVerbPartCount is the principal parts after the present.
const ancientGreekVerbPartCount = 5

// ancientGreekArticle is the definite article of a gender: ὁ, ἡ, τό in the
// singular, and οἱ, αἱ, τά in the nominative plural.
func ancientGreekArticle(gender string, plural bool) string {
	articles := map[string][2]string{"Masc": {"ὁ", "οἱ"}, "Fem": {"ἡ", "αἱ"}, "Neut": {"τό", "τά"}}[strings.TrimSpace(gender)]
	if plural {
		return articles[1]
	}
	return articles[0]
}

// frenchElisionVowels are the letters before which le and la elide to l'.
const frenchElisionVowels = "aeiouáàâãäéèêëíìîïóòôõöúùûüæœ"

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

// modernGreekVerbForms lists a Modern Greek verb's stored aorist, and its
// passive aorist when the dictionary records one: "έγραψα, γράφτηκα". A
// deponent's single stored part is its own aorist. It is empty unless the value
// holds one or two non-empty parts.
func modernGreekVerbForms(stored string) string {
	parts := strings.Split(stored, principalPartsSeparator)
	if len(parts) > 2 {
		return ""
	}
	for i, part := range parts {
		if parts[i] = strings.TrimSpace(part); parts[i] == "" {
			return ""
		}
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

// frenchVerbForms lists a French verb's stored forms: the past participle and,
// in parentheses, the auxiliary or auxiliaries it takes ("venu (être)";
// "passé (avoir/être)"). It is empty unless the value holds two non-empty
// parts, so a card never shows a half line.
func frenchVerbForms(stored string) string {
	parts := strings.Split(stored, principalPartsSeparator)
	if len(parts) != 2 {
		return ""
	}
	for i, part := range parts {
		if parts[i] = strings.TrimSpace(part); parts[i] == "" {
			return ""
		}
	}
	return parts[0] + " (" + parts[1] + ")"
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
