// Package gdex scores German, Italian, Modern Greek and French sentences as
// representative vocabulary examples.
package gdex

import (
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
)

const (
	optimalMinimumLength = 10
	optimalMaximumLength = 20

	deixisPenalty      = 1.0 / 32.0
	namedEntityPenalty = 1.0 / 6.0
	subordinatePenalty = 1.0 / 8.0
)

const (
	reasonNoFiniteVerbAndSubject = "no finite verb and subject"
	reasonSubordinateTarget      = "target in subordinate clause"
	reasonDeicticContext         = "deictic context"
	reasonNamedEntityDensity     = "named-entity density"
	reasonOptimalLength          = "optimal length"
	reasonOutsideOptimalLength   = "outside optimal length"
)

// SentenceQuality is the deterministic result of scoring one sentence.
// Score is in [0, 1]. A sentence that fails the syntactic knock-out has a zero
// score and is not accepted; gradual factors rank accepted sentences.
type SentenceQuality struct {
	Accepted bool
	Score    float64
	Reasons  []string
}

// ScoreSentenceQuality scores a German sentence using its normalized tokens
// and dependency structure. targetIndices are zero-based token ordinals for
// all occurrences of the selected target. Identifying those occurrences is
// deliberately left to the caller. The named-entity density counts each Named
// entity span once plus every PROPN word outside any span; a sentence without
// entities therefore keeps the plain PROPN count (ADR 0148).
func ScoreSentenceQuality(sentence analyzer.Sentence, targetIndices []int) SentenceQuality {
	return scoreSentenceQuality(sentence, targetIndices, hasFiniteRootWithSubject, isGermanDeixis)
}

// ScoreItalianSentenceQuality scores an Italian sentence using its normalized
// tokens and dependency structure. Italian drops its subject pronouns, so the
// German finite-verb-and-subject knock-out would reject ordinary sentences;
// the Italian knock-out counts a finite verb carrying Person morphology as
// having a subject. The gradual factors match the German overlay, with the
// Italian deictic openers in place of the German list. targetIndices and the
// named-entity density are as in ScoreSentenceQuality.
func ScoreItalianSentenceQuality(sentence analyzer.Sentence, targetIndices []int) SentenceQuality {
	return scoreSentenceQuality(sentence, targetIndices, hasProDropFiniteRootWithSubject, isItalianDeixis)
}

// ScoreGreekSentenceQuality scores a Modern Greek sentence using its normalized
// tokens and dependency structure. Greek drops its subject pronouns, so it
// shares the Italian pro-drop knock-out: a finite verb carrying Person
// morphology counts as having a subject, and voice is never read. The Greek
// deictic factors count only strong pronouns, the listed space and time adverbs
// and the demonstrative sentence openers; the weak object clitics Greek attaches
// to a verb point at a referent the learner has already met, so they never
// count. targetIndices and the named-entity density are as in
// ScoreSentenceQuality.
func ScoreGreekSentenceQuality(sentence analyzer.Sentence, targetIndices []int) SentenceQuality {
	return scoreSentenceQuality(sentence, targetIndices, hasProDropFiniteRootWithSubject, isGreekDeixis)
}

// ScoreFrenchSentenceQuality scores a French sentence using its normalized
// tokens and dependency structure. French states its subjects, so it needs no
// pro-drop rule, but the analyzer marks the impersonal subjects (*il y a*, *il
// faut*, *il reste*) as expl:subj and causative subjects (*il a fait réparer*)
// as nsubj:caus, neither of which the German knock-out counts. The French
// knock-out keeps the German clause shape and counts every nsubj and csubj
// subtype plus expl:subj. The gradual factors match the German overlay, with the
// French deictic openers in place of the German list. targetIndices and the
// named-entity density are as in ScoreSentenceQuality.
func ScoreFrenchSentenceQuality(sentence analyzer.Sentence, targetIndices []int) SentenceQuality {
	return scoreSentenceQuality(sentence, targetIndices, hasFrenchFiniteRootWithSubject, isFrenchDeixis)
}

// scoreSentenceQuality applies the shared GDEX knock-out and gradual factors
// with the language's clause test and deixis list.
func scoreSentenceQuality(sentence analyzer.Sentence, targetIndices []int, hasClause func([]analyzer.Token) bool, isDeictic func([]analyzer.Token, int, analyzer.Token) bool) SentenceQuality {
	quality := SentenceQuality{Reasons: make([]string, 0, 4)}
	if !hasClause(sentence.Tokens) {
		quality.Reasons = append(quality.Reasons, reasonNoFiniteVerbAndSubject)
		return quality
	}

	quality.Accepted = true
	factor := 1.0
	targetIndicesSet, validTargets := targetSet(sentence.Tokens, targetIndices)
	if allTargetsAreSubordinate(sentence.Tokens, validTargets) {
		factor *= 1 - 2*subordinatePenalty
		quality.Reasons = append(quality.Reasons, reasonSubordinateTarget)
	}

	deicticCount := 0
	for index, token := range sentence.Tokens {
		// The selected target is the hit in GDEX's token-factor model. Its
		// context should be scored, not the target itself.
		if !targetIndicesSet[index] && isDeictic(sentence.Tokens, index, token) {
			deicticCount++
		}
	}
	entityCount := namedEntityCount(sentence)
	if deicticCount > 0 {
		factor *= maxFactor(1 - deixisPenalty*float64(deicticCount))
		quality.Reasons = append(quality.Reasons, reasonDeicticContext)
	}
	if entityCount > 0 {
		factor *= maxFactor(1 - namedEntityPenalty*float64(entityCount))
		quality.Reasons = append(quality.Reasons, reasonNamedEntityDensity)
	}
	lengthFactor := optimalLengthFactor(len(sentence.Tokens))
	factor *= lengthFactor
	if lengthFactor == 1 {
		quality.Reasons = append(quality.Reasons, reasonOptimalLength)
	} else {
		quality.Reasons = append(quality.Reasons, reasonOutsideOptimalLength)
	}

	// The knock-out and gradual halves have equal weight, as in GDEX.
	quality.Score = 0.5 + 0.5*maxFactor(factor)
	return quality
}

// namedEntityCount is the sentence's named-entity density: each Named-entity
// span counts once, so a multi-word name counts once, plus every PROPN word
// outside any span, so a name the model missed still counts (ADR 0148). A
// sentence without entities therefore counts PROPN words exactly as before: a
// run whose language has no NER model, such as Modern Greek or an imported
// analysis, and a sentence in an NER run where the model predicted nothing both
// have no spans. Once #3060 lands, a representative sentence's target is outside
// every entity, so no span holds the target.
func namedEntityCount(sentence analyzer.Sentence) int {
	count := len(sentence.Entities)
	spanned := make(map[int]struct{}, count*2)
	for _, entity := range sentence.Entities {
		for ordinal := int(entity.FirstWord); ordinal <= int(entity.LastWord); ordinal++ {
			spanned[ordinal] = struct{}{}
		}
	}
	for ordinal, token := range sentence.Tokens {
		if !strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PROPN") {
			continue
		}
		if _, inside := spanned[ordinal]; inside {
			continue
		}
		count++
	}
	return count
}

// hasFiniteRootWithSubject is GDEX's German finite-verb-and-subject test: the
// root or one of its direct dependents is a finite verb, and that verb or the
// root has a subject. UD German roots compound tenses at the participle or
// infinitive and copula sentences at the predicate, so the finite verb is
// often an aux, aux:pass or cop dependent of the root.
func hasFiniteRootWithSubject(tokens []analyzer.Token) bool {
	for root, token := range tokens {
		if !strings.EqualFold(strings.TrimSpace(token.Dependency), "root") {
			continue
		}
		rootHasSubject := hasSubject(tokens, root)
		for verb, candidate := range tokens {
			if verb != root && !isDependentOf(tokens, verb, root) {
				continue
			}
			if isFiniteVerb(candidate) && (rootHasSubject || hasSubject(tokens, verb)) {
				return true
			}
		}
	}
	return false
}

// hasProDropFiniteRootWithSubject is the finite-verb-and-subject test for the
// languages that leave the subject pronoun out. It keeps the German clause
// shape (a finite verb at the root or among its direct dependents) but accepts
// the verb's Person morphology as subject evidence: the agreement the verb
// carries is the only subject the parse can show. Italian and Modern Greek both
// use it. Voice is never read, because a second-person singular mediopassive is
// tagged active.
func hasProDropFiniteRootWithSubject(tokens []analyzer.Token) bool {
	for root, token := range tokens {
		if !strings.EqualFold(strings.TrimSpace(token.Dependency), "root") {
			continue
		}
		rootHasSubject := hasSubject(tokens, root)
		for verb, candidate := range tokens {
			if verb != root && !isDependentOf(tokens, verb, root) {
				continue
			}
			if isFiniteVerb(candidate) && (rootHasSubject || hasSubject(tokens, verb) || hasPerson(candidate)) {
				return true
			}
		}
	}
	return false
}

// hasPerson reports whether the verb's agreement identifies a subject. A
// finite verb in a pro-drop language always agrees with its subject in person,
// even when no subject pronoun or noun is written.
func hasPerson(token analyzer.Token) bool {
	return strings.TrimSpace(token.Morphology["Person"]) != ""
}

// hasFrenchFiniteRootWithSubject is the French finite-verb-and-subject test. It
// keeps the German clause shape (a finite verb at the root or among its direct
// dependents) and the German subject evidence, widened to the subject relations
// the French analyzer emits.
func hasFrenchFiniteRootWithSubject(tokens []analyzer.Token) bool {
	for root, token := range tokens {
		if !strings.EqualFold(strings.TrimSpace(token.Dependency), "root") {
			continue
		}
		rootHasSubject := hasFrenchSubject(tokens, root)
		for verb, candidate := range tokens {
			if verb != root && !isDependentOf(tokens, verb, root) {
				continue
			}
			if isFiniteVerb(candidate) && (rootHasSubject || hasFrenchSubject(tokens, verb)) {
				return true
			}
		}
	}
	return false
}

// hasFrenchSubject counts the subject relations the French analyzer emits: nsubj
// and its subtypes (*nsubj:caus* for *il a fait réparer*), csubj and its
// subtypes, and the impersonal expletive *expl:subj* (*il y a*, *il faut*, *il
// reste*).
func hasFrenchSubject(tokens []analyzer.Token, head int) bool {
	for index, dependent := range tokens {
		if !isDependentOf(tokens, index, head) {
			continue
		}
		dependency := strings.ToLower(strings.TrimSpace(dependent.Dependency))
		if dependency == "expl:subj" ||
			dependency == "nsubj" || strings.HasPrefix(dependency, "nsubj:") ||
			dependency == "csubj" || strings.HasPrefix(dependency, "csubj:") {
			return true
		}
	}
	return false
}

// isDependentOf reports whether the token at index attaches directly to head.
// A token is not its own dependent, although a root may carry its own index.
func isDependentOf(tokens []analyzer.Token, index, head int) bool {
	return index != head && int64(tokens[index].Head) == int64(head)
}

func hasSubject(tokens []analyzer.Token, head int) bool {
	for index, dependent := range tokens {
		if !isDependentOf(tokens, index, head) {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(dependent.Dependency)) {
		case "nsubj", "nsubj:pass", "csubj":
			return true
		}
	}
	return false
}

func isFiniteVerb(token analyzer.Token) bool {
	upos := strings.ToUpper(strings.TrimSpace(string(token.UPOS)))
	if upos != "AUX" && upos != "VERB" {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(token.Morphology["VerbForm"]), "Fin")
}

func targetSet(tokens []analyzer.Token, indices []int) (map[int]bool, []int) {
	set := make(map[int]bool, len(indices))
	valid := make([]int, 0, len(indices))
	for _, index := range indices {
		if index < 0 || index >= len(tokens) || set[index] {
			continue
		}
		set[index] = true
		valid = append(valid, index)
	}
	return set, valid
}

// SubordinateDependencies are the Universal Dependencies relations that open
// a subordinate clause. The measurement harness reads the same set, so the two
// cannot drift.
var SubordinateDependencies = map[string]struct{}{
	"acl": {}, "advcl": {}, "ccomp": {}, "csubj": {},
}

func allTargetsAreSubordinate(tokens []analyzer.Token, targets []int) bool {
	if len(targets) == 0 {
		return false
	}
	for _, target := range targets {
		if !isInSubordinateSubtree(tokens, target) {
			return false
		}
	}
	return true
}

func isInSubordinateSubtree(tokens []analyzer.Token, index int) bool {
	seen := make(map[int]bool)
	for index >= 0 && index < len(tokens) && !seen[index] {
		seen[index] = true
		if _, ok := SubordinateDependencies[strings.ToLower(strings.TrimSpace(tokens[index].Dependency))]; ok {
			return true
		}
		if uint64(tokens[index].Head) >= uint64(len(tokens)) {
			break
		}
		head := int(tokens[index].Head)
		if head == index {
			break
		}
		index = head
	}
	return false
}

// These terms follow the German space/time and sentence-initial deixis terms
// used by GDEX. SCONJ is excluded because words such as "damit" and "da" can
// function as conjunctions rather than deictic adverbs.
var germanSpaceTimeDeixis = map[string]struct{}{
	"hier": {}, "dort": {}, "dorthin": {}, "da": {}, "dahin": {},
	"jetzt": {}, "gestern": {}, "daraufhin": {}, "bald": {},
	"anschließend": {}, "damals": {}, "einst": {}, "kürzlich": {},
	"neulich": {},
}

var germanSentenceInitialDeixis = map[string]struct{}{
	"später": {}, "spätere": {}, "heute": {}, "vorgestern": {},
	"morgen": {}, "übermorgen": {}, "dann": {}, "danach": {},
	"hinterher": {}, "deshalb": {}, "deswegen": {}, "damit": {},
}

var germanPersonalDeixis = map[string]struct{}{
	"prs": {}, "dem": {}, "ind": {}, "neg": {}, "tot": {},
}

func isGermanDeixis(_ []analyzer.Token, index int, token analyzer.Token) bool {
	if strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PRON") {
		if _, ok := germanPersonalDeixis[strings.ToLower(strings.TrimSpace(token.Morphology["PronType"]))]; ok {
			return true
		}
	}
	if strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "SCONJ") {
		return false
	}
	surface := strings.ToLower(strings.TrimSpace(token.Surface))
	if _, ok := germanSpaceTimeDeixis[surface]; ok {
		return true
	}
	if index == 0 {
		_, ok := germanSentenceInitialDeixis[surface]
		return ok
	}
	return false
}

// The Italian deictic openers are the demonstratives and the local or temporal
// adverbs GDEX's German list also treats as pointing back at the surrounding
// text. They count only at the sentence opening, where a card built from the
// sentence would lack the referent.
var italianSentenceInitialDeixis = map[string]struct{}{
	"questo": {}, "quello": {}, "lì": {}, "allora": {},
}

func isItalianDeixis(tokens []analyzer.Token, index int, token analyzer.Token) bool {
	if !isSentenceInitial(tokens, index) {
		return false
	}
	_, ok := italianSentenceInitialDeixis[strings.ToLower(strings.TrimSpace(token.Surface))]
	return ok
}

// isSentenceInitial reports whether only punctuation precedes index. A dialogue
// dash or an opening quotation mark therefore does not hide an opener.
func isSentenceInitial(tokens []analyzer.Token, index int) bool {
	for previous := range index {
		if !strings.EqualFold(strings.TrimSpace(string(tokens[previous].UPOS)), "PUNCT") {
			return false
		}
	}
	return true
}

// The Greek space and time adverbs mirror the German list: they point at the
// situation of the utterance rather than at a referent the sentence itself
// supplies. They count wherever they appear, as the German terms do.
var greekSpaceTimeDeixis = map[string]struct{}{
	"εδώ": {}, "εκεί": {}, "τότε": {}, "σήμερα": {}, "χθες": {}, "αύριο": {},
}

// The Greek demonstratives count only as sentence openers, where a card built
// from the sentence would lack the referent, as the Italian openers do.
var greekSentenceInitialDeixis = map[string]struct{}{
	"αυτός": {}, "αυτή": {}, "αυτό": {},
}

// greekWeakPronounSurfaces are the unstressed object pronouns Greek attaches to
// a verb. They are clitics, not pointing words: the referent is in the
// discourse, and the learner has already met it, so they never count as deixis.
// The accented enclitic spellings are listed beside the proclitic ones.
var greekWeakPronounSurfaces = map[string]struct{}{
	"μ": {}, "σ": {}, "τ": {},
	"με": {}, "μέ": {}, "σε": {}, "σέ": {},
	"μου": {}, "μού": {}, "σου": {}, "σού": {}, "του": {}, "τού": {},
	"της": {}, "τής": {}, "μας": {}, "μάς": {}, "σας": {}, "σάς": {},
	"τους": {}, "τούς": {}, "τον": {}, "τόν": {}, "την": {}, "τήν": {},
	"τη": {}, "τή": {}, "το": {}, "τό": {}, "τα": {}, "τά": {},
	"τις": {}, "τίς": {},
}

// isGreekDeixis counts a strong personal pronoun wherever it appears, a listed
// space or time adverb, and a demonstrative at the sentence opening. Weak
// object clitics never count, however the tagger labels them.
func isGreekDeixis(tokens []analyzer.Token, index int, token analyzer.Token) bool {
	surface := strings.ToLower(strings.TrimSpace(token.Surface))
	if strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PRON") &&
		strings.EqualFold(strings.TrimSpace(token.Morphology["PronType"]), "Prs") {
		return !isGreekWeakPronoun(surface)
	}
	if _, ok := greekSpaceTimeDeixis[surface]; ok {
		return true
	}
	if !isSentenceInitial(tokens, index) {
		return false
	}
	_, ok := greekSentenceInitialDeixis[surface]
	return ok
}

// isGreekWeakPronoun reports whether surface is an unstressed object pronoun.
// A clitic written with an apostrophe (μ', σ', τ') keeps only its consonant.
func isGreekWeakPronoun(surface string) bool {
	surface = strings.TrimSuffix(surface, "'")
	surface = strings.TrimSuffix(surface, "’")
	_, ok := greekWeakPronounSurfaces[surface]
	return ok
}

// The French deictic openers are the demonstrative pronouns and the local or
// temporal adverbs GDEX's German list also treats as pointing back at the
// surrounding text. They count only at the sentence opening, where a card built
// from the sentence would lack the referent.
var frenchSentenceInitialDeixis = map[string]struct{}{
	"ceci": {}, "cela": {}, "ça": {}, "ici": {}, "là": {}, "alors": {},
}

func isFrenchDeixis(tokens []analyzer.Token, index int, token analyzer.Token) bool {
	for previous := range index {
		if !strings.EqualFold(strings.TrimSpace(string(tokens[previous].UPOS)), "PUNCT") {
			return false
		}
	}
	_, ok := frenchSentenceInitialDeixis[strings.ToLower(strings.TrimSpace(token.Surface))]
	return ok
}

func optimalLengthFactor(length int) float64 {
	switch {
	case length >= optimalMinimumLength && length <= optimalMaximumLength:
		return 1
	case length < optimalMinimumLength:
		if length < optimalMinimumLength/2 {
			return 0
		}
		return 1 - float64(optimalMinimumLength-length)/float64(optimalMinimumLength/2)
	case length > 2*optimalMaximumLength:
		return 0
	default:
		return float64(2*optimalMaximumLength-length) / float64(optimalMaximumLength)
	}
}

func maxFactor(factor float64) float64 {
	if factor < 0 {
		return 0
	}
	return factor
}
