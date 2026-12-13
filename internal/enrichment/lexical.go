package enrichment

import (
	"context"
	"strings"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// LexicalLookupRequest contains the lexical context needed to resolve one
// candidate. Sentence tokens are optional for providers without NLP context.
type LexicalLookupRequest struct {
	Language, CanonicalLemma string
	UPOS                     domain.UPOS
	TargetWord               string
	RepresentativeSentence   string
	SentenceTokens           []analyzer.Token
	// SyntaxState is the syntax state of the analysis run the sentence tokens
	// come from: "ud", "native_agdt" or "absent". Empty means "ud", the state
	// of every run that predates the field. Only a ud run's Dependency is a
	// relation this package may read as context.
	SyntaxState string
}

// SyntaxStateUD is the syntax state whose token relations are Universal
// Dependencies relations.
const SyntaxStateUD = "ud"

// LexicalSense is one ordered gloss sense with the context metadata retained
// by the local dictionary index.
type LexicalSense struct {
	EvidenceID string `json:"evidence_id,omitempty"`
	// Entry is the short handle of the dictionary entry a Lewis & Short pass
	// sense belongs to, assigned per request so stacked homographs stay apart.
	// It is empty everywhere else.
	Entry         string   `json:"entry,omitempty"`
	Source        string   `json:"source,omitempty"`
	Kind          string   `json:"kind,omitempty"`
	Origin        string   `json:"origin,omitempty"`
	Version       string   `json:"version,omitempty"`
	MatchStrength string   `json:"match_strength,omitempty"`
	Gloss         string   `json:"gloss"`
	Examples      []string `json:"examples,omitempty"`
	Topics        []string `json:"topics,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	Phrase        string   `json:"phrase,omitempty"`
	Gender        string   `json:"gender,omitempty"`
	Article       string   `json:"article,omitempty"`
	Plural        string   `json:"plural,omitempty"`
	IPA           string   `json:"ipa,omitempty"`
}

// LexicalEntry is the structured result of a local lexical lookup. Senses are
// ordered for display; the leading sense supplies the preferred morphology.
type LexicalEntry struct {
	Senses          []LexicalSense
	CandidateSenses []LexicalSense
	Gender          string
	Article         string
	Plural          string
	IPA             string
	PrincipalParts  string
	// HStatus is the French aspirated-h evidence Wiktionary records ("aspirated"
	// or empty for unknown). It is empty for every other language. Card export
	// resolves a French noun's article from it and never treats absence as mute h
	// (ADR 0102).
	HStatus string
	// Genitives, Genders and PluralOnly are an Ancient Greek noun's head-template
	// forms from the Kaikki entries (ADR 0168), for the Study forms line only.
	// Genitives are in the template's order with length marks stripped; Genders
	// are "Masc", "Fem" or "Neut" (two for a common-gender noun). All are empty
	// when no entry matches or the matching entries disagree.
	Genitives  []string
	Genders    []string
	PluralOnly bool
	// Feminines and Neuters are an Ancient Greek adjective's head-template forms
	// from the Kaikki entries (ADR 0171), for the Study forms line only, in the
	// template's order with length marks stripped. A two-ending adjective has no
	// Feminines. Both are empty when no entry matches or the matching entries
	// disagree.
	Feminines []string
	Neuters   []string
	// GreekVerbParts is an Ancient Greek verb's principal parts after the
	// present, from the Kaikki entries (ADR 0170), for the Study forms line only:
	// future, aorist, perfect active, perfect middle/passive and aorist passive,
	// with length marks stripped. A part the tables lack is empty, so every part
	// keeps its position. It is nil when no entry matches or the matching
	// entries disagree.
	GreekVerbParts []string
	// AdjectivalNoun is true when a German noun lookup used its masculine -er
	// entry in place of the requested weak -e lemma (ADR 0172), for the Study
	// forms line only. HasFemaleEquivalent is true when Kaikki records a female
	// equivalent of that masculine entry. Both are false for every other word.
	AdjectivalNoun        bool
	HasFemaleEquivalent   bool
	OmittedCandidateCount int
}

// LexicalProvider is the consent-free local lexical-provider seam. found=false
// is a normal result for an unindexed lemma and must not prevent card export.
type LexicalProvider interface {
	Name() string
	Version() string
	Lookup(context.Context, LexicalLookupRequest) (LexicalEntry, bool, error)
}

const (
	DefaultMaxTokens          = 10
	DefaultMaxCandidateSenses = 8
	MaxFallbackGlossRunes     = 200
	glossSeparator            = " · "
	minimumContextScore       = 2
	phraseContextMatchScore   = 100
)

// OrderSenses applies a deterministic, small Lesk-style context score. The
// original order is retained for ties, which makes the primary Wiktionary
// sense the fallback when the sentence provides no useful signal.
func OrderSenses(request LexicalLookupRequest, senses []LexicalSense) []LexicalSense {
	ordered := CloneLexicalSenses(senses)
	if len(ordered) < 2 {
		return ordered
	}
	contextWords := sentenceContext(request)
	scored := scoreSenses(request, ordered, contextWords)
	if maxSenseScore(scored) >= minimumContextScore {
		orderSensesByScore(scored)
	}
	for i, item := range scored {
		ordered[i] = item.sense
	}
	return ordered
}

// PreferReflexiveSenses ranks the French dictionary senses tagged reflexive
// first when a reflexive clitic attaches to the target verb (ADR 0187 §4).
// The preference is a stable partition: reflexive senses keep their existing
// order and every other sense keeps its existing order. A request in another
// language, or one whose sentence has no reflexive clitic attached to the
// target verb, keeps the dictionary order unchanged.
func PreferReflexiveSenses(request LexicalLookupRequest, senses []LexicalSense) []LexicalSense {
	ordered := CloneLexicalSenses(senses)
	if canonicalization.NormalizeLanguage(request.Language) != "fr" || len(ordered) < 2 {
		return ordered
	}
	if !reflexiveCliticAttached(request) {
		return ordered
	}
	preferred := make([]LexicalSense, 0, len(ordered))
	rest := make([]LexicalSense, 0, len(ordered))
	for _, sense := range ordered {
		if reflexiveSense(sense) {
			preferred = append(preferred, sense)
		} else {
			rest = append(rest, sense)
		}
	}
	if len(preferred) == 0 {
		return ordered
	}
	return append(preferred, rest...)
}

// reflexiveSense reports whether a dictionary sense carries Wiktionary's
// reflexive tag.
func reflexiveSense(sense LexicalSense) bool {
	for _, tag := range sense.Tags {
		if strings.EqualFold(strings.TrimSpace(tag), "reflexive") {
			return true
		}
	}
	return false
}

// reflexiveCliticAttached reports whether a reflexive clitic surface attaches
// to the target verb. Token relations decide when the request carries them;
// otherwise the representative sentence supplies the clause's surfaces.
func reflexiveCliticAttached(request LexicalLookupRequest) bool {
	target := normalizeWord(request.TargetWord)
	if target == "" {
		return false
	}
	if len(request.SentenceTokens) > 0 {
		return reflexiveCliticInTokens(request.SentenceTokens, target)
	}
	return reflexiveCliticInText(request.RepresentativeSentence, target)
}

// reflexiveCliticInTokens finds a reflexive clitic whose dependency head is the
// target token, or an auxiliary that itself heads the target token. It matches
// surface attachment, not one relation: the probe saw expl:pv, expl:pass, obj
// and iobj (ADR 0187 §2).
func reflexiveCliticInTokens(tokens []analyzer.Token, target string) bool {
	for index, token := range tokens {
		if !tokenNamesTarget(token, target) {
			continue
		}
		for _, candidate := range tokens {
			if !isFrenchReflexiveCliticSurface(candidate.Surface) || isSubjectRelation(candidate.Dependency) {
				continue
			}
			if reflexiveHeadReaches(tokens, int(candidate.Head), index) {
				return true
			}
		}
	}
	return false
}

// reflexiveHeadReaches reports whether a clitic's head chain reaches the target
// token. A clitic attached to an auxiliary counts when the auxiliary heads the
// target, as in s'est aperçue.
func reflexiveHeadReaches(tokens []analyzer.Token, head, target int) bool {
	if head == target {
		return true
	}
	if head < 0 || head >= len(tokens) {
		return false
	}
	parent := int(tokens[head].Head)
	return parent != head && parent == target
}

// tokenNamesTarget reports whether a token is the target verb, including a
// fused elided clitic such as m'attends.
func tokenNamesTarget(token analyzer.Token, target string) bool {
	if normalizeWord(token.Surface) == target || normalizeWord(token.CanonicalLemma) == target {
		return true
	}
	_, verb, ok := strings.Cut(strings.ReplaceAll(strings.ToLower(token.Surface), "\u2019", "'"), "'")
	return ok && normalizeWord(verb) == target
}

// reflexiveCliticInText finds a reflexive clitic surface in the clause before
// the target form. It accepts a bare clitic (me doutais), a clitic fused with
// the verb (s'aperçoit, m'attends), and a clitic fused with an auxiliary or an
// object clitic before the verb (s'est aperçue, s'y attendait).
func reflexiveCliticInText(sentence, target string) bool {
	fields := strings.Fields(sentence)
	for index, field := range fields {
		word := trimSentenceField(field)
		if word == "" || !textFieldNamesTarget(word, target) {
			continue
		}
		if fusedCliticNamesTarget(word, target) {
			return true
		}
		if previousReflexiveClitic(fields, index) {
			return true
		}
	}
	return false
}

// fusedCliticNamesTarget reports whether a field fuses a reflexive elision with
// the target form, as in s'aperçoit or m'attends.
func fusedCliticNamesTarget(word, target string) bool {
	prefix, rest, ok := strings.Cut(word, "'")
	return ok && reflexiveElisionPrefix(prefix) && strings.HasPrefix(rest, target)
}

// previousReflexiveClitic reports whether a reflexive clitic before the target
// attaches to it, allowing only auxiliaries and object or negative clitics
// between them.
func previousReflexiveClitic(fields []string, targetIndex int) bool {
	for previous := targetIndex - 1; previous >= 0 && previous >= targetIndex-4; previous-- {
		candidate := trimSentenceField(fields[previous])
		if candidate == "" {
			return false
		}
		if prefix, rest, ok := strings.Cut(candidate, "'"); ok && reflexiveElisionPrefix(prefix) {
			return rest == "" || isFrenchAuxiliary(rest) || isFrenchObjectClitic(rest)
		}
		if isBareFrenchReflexiveClitic(candidate) {
			return !isAmbiguousReflexiveSubject(candidate) || hasEarlierSameSubject(fields, previous, candidate)
		}
		if !isFrenchInterposedClitic(candidate) && !isFrenchAuxiliary(candidate) {
			return false
		}
	}
	return false
}

// textFieldNamesTarget reports whether a sentence field is the target form,
// including a fused elided clitic such as s'aperçoit.
func textFieldNamesTarget(field, target string) bool {
	if normalizeWord(field) == target {
		return true
	}
	_, verb, ok := strings.Cut(field, "'")
	return ok && normalizeWord(verb) == target
}

// isAmbiguousReflexiveSubject reports whether a clitic surface can also be a
// subject pronoun in French.
func isAmbiguousReflexiveSubject(surface string) bool {
	switch strings.ToLower(surface) {
	case "nous", "vous":
		return true
	default:
		return false
	}
}

// hasEarlierSameSubject reports whether the same nous/vous appears earlier in
// the sentence, which distinguishes the subject from the reflexive clitic.
func hasEarlierSameSubject(fields []string, before int, surface string) bool {
	surface = strings.ToLower(surface)
	for index := range before {
		if strings.ToLower(trimSentenceField(fields[index])) == surface {
			return true
		}
	}
	return false
}

// isFrenchReflexiveCliticSurface reports whether a surface is a reflexive
// clitic, including a fused elision such as m'attends or s'est.
func isFrenchReflexiveCliticSurface(surface string) bool {
	surface = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(surface), "\u2019", "'"))
	if isBareFrenchReflexiveClitic(surface) {
		return true
	}
	prefix, _, ok := strings.Cut(surface, "'")
	return ok && reflexiveElisionPrefix(prefix)
}

// isBareFrenchReflexiveClitic reports whether a surface is one of the reflexive
// clitic forms without a fused elision remainder.
func isBareFrenchReflexiveClitic(surface string) bool {
	switch strings.ToLower(surface) {
	case "me", "te", "se", "nous", "vous", "m'", "t'", "s'":
		return true
	default:
		return false
	}
}

// reflexiveElisionPrefix reports whether an apostrophe prefix is one of the
// reflexive elisions m', t' or s'.
func reflexiveElisionPrefix(prefix string) bool {
	switch strings.ToLower(prefix) {
	case "m", "t", "s":
		return true
	default:
		return false
	}
}

// isFrenchInterposedClitic reports whether a surface may sit between a reflexive
// clitic and its verb: a negative or an object/adverbial clitic.
func isFrenchInterposedClitic(surface string) bool {
	surface = strings.ToLower(strings.ReplaceAll(surface, "\u2019", "'"))
	switch surface {
	case "en", "y", "le", "la", "les", "lui", "leur", "l'", "ne", "n'":
		return true
	default:
		return false
	}
}

// isFrenchObjectClitic reports whether an elision's remainder is an object or
// adverbial clitic, as in s'y or m'en.
func isFrenchObjectClitic(surface string) bool {
	switch strings.ToLower(surface) {
	case "en", "y", "le", "la", "les", "lui", "leur":
		return true
	default:
		return false
	}
}

// isFrenchAuxiliary reports whether a surface is a form of avoir or être.
func isFrenchAuxiliary(surface string) bool {
	switch strings.ToLower(surface) {
	case "a", "ai", "as", "avons", "avez", "ont", "avais", "avait", "avions", "aviez", "avaient",
		"aurai", "auras", "aura", "aurons", "aurez", "auront", "aurais", "aurait", "aurions", "auriez", "auraient",
		"suis", "es", "est", "sommes", "êtes", "sont", "étais", "était", "étions", "étiez", "étaient",
		"serai", "seras", "sera", "serons", "serez", "seront", "serais", "serait", "serions", "seriez", "seraient",
		"sois", "soit", "soyons", "soyez", "soient":
		return true
	default:
		return false
	}
}

// isSubjectRelation reports whether a token's dependency is a subject relation.
func isSubjectRelation(dependency string) bool {
	base, _, _ := strings.Cut(dependency, ":")
	return base == "nsubj" || base == "csubj"
}

// trimSentenceField strips the punctuation a whitespace split leaves on a
// sentence word while keeping an apostrophe inside or at the end.
func trimSentenceField(field string) string {
	return strings.TrimFunc(field, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '\''
	})
}

// scoredSense pairs an ordered sense with its context score.
type scoredSense struct {
	sense LexicalSense
	score int
}

// scoreSenses names the ordering keys for every sense before any reordering.
func scoreSenses(request LexicalLookupRequest, senses []LexicalSense, contextWords map[string]bool) []scoredSense {
	scored := make([]scoredSense, len(senses))
	for i, sense := range senses {
		scored[i] = scoredSense{sense: sense, score: senseScore(request, sense, contextWords)}
	}
	return scored
}

// senseScore combines the two ordering keys: distinct sentence words shared
// with the sense, weighted one each, and a fixed-phrase match that dominates
// word overlap.
func senseScore(request LexicalLookupRequest, sense LexicalSense, contextWords map[string]bool) int {
	return senseContextScore(sense, contextWords) + sensePhraseScore(request, sense)
}

// senseContextScore counts distinct sentence words that also appear in the
// sense gloss, examples, topics, tags, or phrase.
func senseContextScore(sense LexicalSense, contextWords map[string]bool) int {
	score := 0
	for word := range senseWords(sense) {
		if contextWords[word] {
			score++
		}
	}
	return score
}

// sensePhraseScore rewards an exact phrase match in the representative
// sentence with phraseContextMatchScore.
func sensePhraseScore(request LexicalLookupRequest, sense LexicalSense) int {
	phrase := sensePhrase(sense.Phrase)
	if len(phrase) > 0 && containsPhrase(request.RepresentativeSentence, phrase) {
		return phraseContextMatchScore
	}
	return 0
}

func maxSenseScore(scored []scoredSense) int {
	maxScore := scored[0].score
	for _, item := range scored[1:] {
		if item.score > maxScore {
			maxScore = item.score
		}
	}
	return maxScore
}

// orderSensesByScore sorts by descending score with a stable insertion order.
// Stable order is intentional. In particular, a low-signal sentence must not
// displace the dictionary's primary sense.
func orderSensesByScore(scored []scoredSense) {
	for i := 1; i < len(scored); i++ {
		item := scored[i]
		j := i
		for j > 0 && scored[j-1].score < item.score {
			scored[j] = scored[j-1]
			j--
		}
		scored[j] = item
	}
}

func sentenceContext(request LexicalLookupRequest) map[string]bool {
	words := make(map[string]bool)
	if len(request.SentenceTokens) == 0 {
		addFieldSentenceContext(request, words)
		return words
	}
	addTokenSentenceContext(request, words)
	return words
}

// addFieldSentenceContext scores words from the plain representative sentence
// around the first field that matches the target.
func addFieldSentenceContext(request LexicalLookupRequest, words map[string]bool) {
	target := normalizeWord(request.TargetWord)
	if target == "" {
		return
	}
	fields := strings.Fields(request.RepresentativeSentence)
	for i, field := range fields {
		if normalizeWord(field) != target {
			continue
		}
		start, end := contextWindow(i, len(fields))
		for _, candidate := range fields[start:end] {
			if word := normalizeWord(candidate); isContextWord(request.Language, word) && word != target {
				words[word] = true
			}
		}
		return
	}
}

// addTokenSentenceContext scores lemmas and dependency relations from the token
// window around the first token that matches the target.
func addTokenSentenceContext(request LexicalLookupRequest, words map[string]bool) {
	target := normalizeWord(request.TargetWord)
	if target == "" {
		return
	}
	index := -1
	for i, token := range request.SentenceTokens {
		if normalizeWord(token.Surface) == target || normalizeWord(token.CanonicalLemma) == target {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	// A native AGDT or absent run stores a source label (or a placeholder) in
	// Dependency, which is not a UD relation and must not score a sense.
	readsUDRelations := request.SyntaxState == "" || request.SyntaxState == SyntaxStateUD
	start, end := contextWindow(index, len(request.SentenceTokens))
	for _, token := range request.SentenceTokens[start:end] {
		if word := normalizeWord(token.CanonicalLemma); isContextWord(request.Language, word) && word != target && contentPOS(token.UPOS) {
			words[word] = true
		}
		if relation := normalizeWord(token.Dependency); relation != "" && readsUDRelations {
			words[relation] = true
		}
	}
}

// contextWindow returns the five-token neighbourhood, clamped to the sequence.
func contextWindow(index, length int) (int, int) {
	start, end := index-5, index+6
	if start < 0 {
		start = 0
	}
	if end > length {
		end = length
	}
	return start, end
}

func senseWords(sense LexicalSense) map[string]bool {
	values := append([]string{sense.Gloss}, sense.Examples...)
	values = append(values, sense.Topics...)
	values = append(values, sense.Tags...)
	if sense.Phrase != "" {
		values = append(values, sense.Phrase)
	}
	words := make(map[string]bool)
	for _, value := range values {
		for field := range strings.FieldsSeq(value) {
			if word := normalizeWord(field); word != "" {
				words[word] = true
			}
		}
	}
	return words
}

func contentPOS(pos domain.UPOS) bool {
	// The normalization and SPACE stay: Stanza's SPACE is outside the domain
	// vocabulary, and contentPOS must keep excluding it without a parse rewrite.
	normalized := domain.UPOS(strings.ToUpper(strings.TrimSpace(string(pos))))
	switch normalized {
	case "", "SPACE", domain.UPOSPunctuation, domain.UPOSSymbol, domain.UPOSOther,
		domain.UPOSDeterminer, domain.UPOSAuxiliaryVerb, domain.UPOSPronoun:
		return false
	case domain.UPOSAdjective, domain.UPOSAdposition, domain.UPOSAdverb,
		domain.UPOSCoordinatingConjunction, domain.UPOSInterjection, domain.UPOSNoun,
		domain.UPOSNumeral, domain.UPOSParticle, domain.UPOSProperNoun,
		domain.UPOSSubordinatingConjunction, domain.UPOSVerb:
		return true
	default:
		return true
	}
}

func normalizeWord(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimFunc(value, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	return value
}

var contextStopWords = map[string]struct{}{
	// German, Italian, and English function words are not useful Lesk signal.
	// Italian reads these before its language branch below, which adds the
	// words that also leave vocabulary eligibility (#3876).
	"a": {}, "ai": {}, "al": {}, "alla": {}, "alle": {}, "agli": {}, "an": {}, "and": {}, "auf": {}, "aus": {}, "auch": {}, "bei": {}, "bin": {}, "bis": {}, "con": {}, "come": {}, "da": {}, "dal": {}, "dalle": {}, "dass": {}, "das": {}, "de": {}, "dei": {}, "degli": {}, "del": {}, "della": {}, "delle": {}, "der": {}, "des": {}, "die": {}, "di": {}, "e": {}, "ein": {}, "eine": {}, "einer": {}, "eines": {}, "el": {}, "en": {}, "er": {}, "es": {}, "è": {}, "for": {}, "from": {}, "gli": {}, "haben": {}, "hat": {}, "he": {}, "i": {}, "ich": {}, "il": {}, "im": {}, "in": {}, "is": {}, "ist": {}, "la": {}, "le": {}, "lo": {}, "ma": {}, "man": {}, "mein": {}, "mit": {}, "nach": {}, "nei": {}, "nel": {}, "nella": {}, "nelle": {}, "nicht": {}, "non": {}, "o": {}, "of": {}, "on": {}, "oder": {}, "per": {}, "she": {}, "si": {}, "sie": {}, "sind": {}, "so": {}, "sono": {}, "su": {}, "sugli": {}, "sui": {}, "sul": {}, "the": {}, "to": {}, "tra": {}, "tu": {}, "und": {}, "un": {}, "una": {}, "uno": {}, "was": {}, "we": {}, "wie": {}, "wir": {}, "with": {}, "wo": {}, "wird": {}, "zu": {},
}

var greekContextStopWords = map[string]struct{}{
	"από": {}, "απο": {}, "αν": {}, "αλλά": {}, "αλλα": {}, "για": {}, "η": {}, "ή": {},
	"και": {}, "κατά": {}, "με": {}, "μη": {}, "μην": {}, "να": {}, "ο": {}, "οι": {},
	"σε": {}, "στα": {}, "στο": {}, "στη": {}, "στην": {}, "στις": {}, "στους": {}, "τα": {},
	"τη": {}, "την": {}, "τις": {}, "το": {}, "του": {}, "των": {}, "τον": {}, "τους": {},
	"θα": {}, "που": {}, "πως": {}, "δεν": {}, "είμαι": {}, "ειμαι": {}, "είναι": {}, "ειναι": {},
	"ένας": {}, "ενας": {}, "ένα": {}, "ενα": {}, "μια": {}, "μία": {}, "μιας": {},
}

// frenchContextStopWords are basic French function words, including the elided
// n' and qu' surfaces. The words that also leave vocabulary eligibility — the
// negation adverbs ne/n' and pas, the answer non, literary point and restrictive
// que — arrive through functionContextStopWords below (ADR 0102, #3903).
var frenchContextStopWords = map[string]struct{}{
	"a": {}, "ai": {}, "as": {}, "au": {}, "aux": {}, "avec": {}, "ce": {}, "ces": {},
	"cet": {}, "cette": {}, "comme": {}, "d": {}, "dans": {}, "de": {}, "des": {}, "du": {},
	"elle": {}, "elles": {}, "en": {}, "est": {}, "et": {}, "eux": {}, "il": {}, "ils": {},
	"je": {}, "l": {}, "la": {}, "le": {}, "les": {}, "leur": {}, "leurs": {}, "lui": {},
	"ma": {}, "mais": {}, "me": {}, "mes": {}, "moi": {}, "mon": {}, "n": {},
	"nos": {}, "notre": {}, "nous": {}, "on": {}, "ont": {}, "ou": {}, "où": {}, "par": {},
	"pour": {}, "qu": {}, "qui": {}, "sa": {}, "se": {}, "ses": {},
	"si": {}, "son": {}, "sont": {}, "sur": {}, "ta": {}, "te": {}, "tes": {}, "toi": {},
	"ton": {}, "tu": {}, "un": {}, "une": {}, "vos": {}, "votre": {}, "vous": {}, "y": {},
}

// functionContextStopWords are the function words that leave vocabulary
// eligibility in their language (ADR 0140, #3876, #3903, #3936); they are no
// Lesk signal either. They derive from domain.FunctionWordLemmas, so they cannot
// drift from the eligibility list.
var functionContextStopWords = map[string]map[string]struct{}{
	"el":  lexicalFunctionWordSet("el"),
	"fr":  lexicalFunctionWordSet("fr"),
	"grc": lexicalFunctionWordSet("grc"),
	"la":  lexicalFunctionWordSet("la"),
	"it":  lexicalFunctionWordSet("it"),
}

// greekGraveFunctionWords are the grave-accent surface forms of the listed
// Greek function words, which running text uses before another word.
var greekGraveFunctionWords = []string{"δὲ", "καὶ", "τὲ", "μὲν", "γὰρ", "δὴ", "ἀλλὰ", "ἢ", "μὴ", "οὐδὲ", "μηδὲ"}

func lexicalFunctionWordSet(language string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, lemma := range domain.FunctionWordLemmas(language) {
		set[lemma] = struct{}{}
	}
	if language == "grc" {
		for _, form := range greekGraveFunctionWords {
			set[form] = struct{}{}
		}
	}
	return set
}

func isContextWord(language, word string) bool {
	if word == "" {
		return false
	}
	if _, stop := contextStopWords[word]; stop {
		return false
	}
	switch canonicalization.NormalizeLanguage(language) {
	case "el":
		if _, stop := greekContextStopWords[word]; stop {
			return false
		}
		_, stop := functionContextStopWords["el"][word]
		return !stop
	case "fr":
		if _, stop := frenchContextStopWords[word]; stop {
			return false
		}
		_, stop := functionContextStopWords["fr"][word]
		return !stop
	case "grc":
		_, stop := functionContextStopWords["grc"][word]
		return !stop
	case "la":
		// Dictionary text and surfaces write v and j; the list is canonical.
		_, stop := functionContextStopWords["la"][canonicalization.Latin().Canonical(word)]
		return !stop
	case "it":
		_, stop := functionContextStopWords["it"][word]
		return !stop
	default:
		return true
	}
}

func sensePhrase(value string) []string {
	var words []string
	for field := range strings.FieldsSeq(value) {
		if word := normalizeWord(field); word != "" {
			words = append(words, word)
		}
	}
	return words
}

func containsPhrase(sentence string, phrase []string) bool {
	if len(phrase) == 0 {
		return false
	}
	var words []string
	for field := range strings.FieldsSeq(sentence) {
		if word := normalizeWord(field); word != "" {
			words = append(words, word)
		}
	}
	for start := 0; start+len(phrase) <= len(words); start++ {
		matched := true
		for offset, word := range phrase {
			if words[start+offset] != word {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// CloneLexicalSenses returns a deep copy of dictionary senses and their slice
// metadata.
func CloneLexicalSenses(senses []LexicalSense) []LexicalSense {
	if senses == nil {
		return nil
	}
	result := make([]LexicalSense, len(senses))
	for i, sense := range senses {
		result[i] = sense
		result[i].Examples = append([]string(nil), sense.Examples...)
		result[i].Topics = append([]string(nil), sense.Topics...)
		result[i].Tags = append([]string(nil), sense.Tags...)
	}
	return result
}
