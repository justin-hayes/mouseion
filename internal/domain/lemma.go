package domain

import (
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
)

// IsLemma reports whether a canonical lemma contains at least one Unicode
// letter. Digits and punctuation may accompany a letter in a lexical form.
func IsLemma(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// functionWords are the closed per-language lists of function words that never
// become vocabulary, grouped by the part of speech that would otherwise admit
// them: French negation (ADR 0102) plus the answer non, literary point and
// restrictive que (#3903), the Ancient Greek and Latin conjunctions, particles
// and negations (ADR 0140), the Italian negations, conjunctions and
// generalisers (#3876), and the Modern Greek function words δε, μα and καν
// (#3936).
// French, the classical languages and Modern Greek list only ADV words; Italian
// lists né as both ADV and CCONJ, because the reviewed corpus reads it as a
// conjunction while the pinned treebank tags it a negation adverb. Lemmas are
// canonical (Latin folds v to u; Greek is NFC plus casefold), so the Modern
// Greek words are lowercase and unaccented. The dictionary has none of them as
// an ADV headword: δε is a particle variant of δεν, μα a conjunction or
// particle, and καν a conjunction. A word matches by canonical lemma plus part
// of speech, so a content-word homograph tagged NOUN, VERB or ADJ stays
// eligible, and real adverbs are not listed.
var functionWords = map[string]map[string][]string{
	"el": {"ADV": {"δε", "μα", "καν"}},
	"fr": {"ADV": {"ne", "pas", "non", "point", "que"}},
	"grc": {
		"ADV": {
			"δέ", "καί", "τε", "μέν", "γάρ", "οὖν", "δή", "ἄν", "ἀλλά", "γε", "ἤ", "ἄρα",
			"τοίνυν", "μέντοι", "οὐ", "οὐκ", "οὐχ", "μή", "μη", "οὐδέ", "μηδέ",
		},
	},
	"la": {
		"ADV": {
			"et", "ue", "uel", "nec", "atque", "enim", "nam", "uero", "igitur", "ergo", "itaque",
			"tamen", "quoque", "quidem", "etiam", "non", "ne", "nonne", "num", "haud",
		},
	},
	"it": {
		"ADV":   {"non", "mica", "eccetera", "né"},
		"CCONJ": {"né"},
	},
}

var functionWordSets = func() map[string]map[string]map[string]struct{} {
	sets := make(map[string]map[string]map[string]struct{}, len(functionWords))
	for language, words := range functionWords {
		byUPOS := make(map[string]map[string]struct{}, len(words))
		for upos, lemmas := range words {
			set := make(map[string]struct{}, len(lemmas))
			for _, lemma := range lemmas {
				set[lemma] = struct{}{}
			}
			byUPOS[upos] = set
		}
		sets[language] = byUPOS
	}
	return sets
}()

// FunctionWordLemmas returns a copy of the language's closed function-word
// list (canonical lemmas), across the parts of speech that admit each word,
// each lemma once, or nil when the language has none. Context stopwords reuse
// it so the two lists cannot drift.
func FunctionWordLemmas(language string) []string {
	words := functionWords[canonicalization.NormalizeLanguage(language)]
	if words == nil {
		return nil
	}
	var lemmas []string
	seen := make(map[string]struct{}, len(words))
	for _, byUPOS := range words {
		for _, lemma := range byUPOS {
			if _, ok := seen[lemma]; ok {
				continue
			}
			seen[lemma] = struct{}{}
			lemmas = append(lemmas, lemma)
		}
	}
	return lemmas
}

// IsVocabularyStopword reports whether a canonical lemma with the given part of
// speech is a function word that never becomes vocabulary in its language, even
// though its part of speech is otherwise eligible: French ADV ne/n' (lemma ne),
// ADV pas, and the answer non, literary point and restrictive que (#3903), the
// Ancient Greek and Latin ADV function words, the Italian ADV words non, mica,
// eccetera and né plus the CCONJ né, and the Modern Greek ADV words δε, μα and
// καν. Every other language is unaffected, and so is a homograph with another
// part of speech, such as French NOUN pas.
func IsVocabularyStopword(language, lemma string, upos UPOS) bool {
	set := functionWordSets[canonicalization.NormalizeLanguage(language)][strings.ToUpper(strings.TrimSpace(string(upos)))]
	_, stop := set[strings.TrimSpace(lemma)]
	return stop
}

// IsAdmissibleLemma reports whether a canonical lemma may become a vocabulary
// identity in its language. Every language needs a lemma with a letter
// (IsLemma). Latin (ADR 0132) additionally rejects a lemma that contains a
// full stop (the praenomen abbreviations M. and C.), a digit, or a letter
// outside the Latin script (Greek-script lemmas). Modern Greek (#3943) rejects
// a letter outside the Greek script, so a Latin-script loanword such as email
// is inadmissible while a diaeresis (a combining mark) and final sigma (a Greek
// letter) pass. Such a token stays in the text but never becomes an identity, a
// card or Recurring vocabulary.
func IsAdmissibleLemma(language, lemma string) bool {
	lemma = strings.TrimSpace(lemma)
	if !IsLemma(lemma) {
		return false
	}
	switch canonicalization.NormalizeLanguage(language) {
	case "la":
		for _, r := range lemma {
			switch {
			case r == '.', unicode.IsDigit(r):
				return false
			case unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r):
				return false
			}
		}
	case "el":
		for _, r := range lemma {
			if unicode.IsLetter(r) && !unicode.Is(unicode.Greek, r) {
				return false
			}
		}
	}
	return true
}
