// Package idiom finds dictionary-evidenced idioms in an analyzed sentence.
package idiom

import (
	"slices"
	"sort"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"golang.org/x/text/unicode/norm"
)

const (
	// MatcherVersion identifies the matching rules frozen into a candidate's
	// provenance. A rule change requires a new version.
	MatcherVersion = "idiom-matcher/2"
	// GermanMatcherVersion identifies the German rules: a verb entry's verb
	// matches in any position and the entry's other words match its dependents.
	GermanMatcherVersion = "idiom-matcher/3"
	// FrenchMatcherVersion identifies the French rules: a headword needs two to
	// five words, counting analyzed words for the minimum (an elision splits one
	// written word in two) and written words for the maximum (a contraction
	// expands without lengthening the headword), and a reflexive headword word
	// matches any person's reflexive clitic attached to the entry's verb
	// (ADR 0187 §2).
	FrenchMatcherVersion = "idiom-matcher/5"
	// GreekMatcherVersion identifies the Greek rules: a headword needs two to
	// four words, and a weak-pronoun headword word matches any person's
	// indirect-object clitic attached to the entry's verb; object clitics stay
	// literal (ADR 0188 §5).
	GreekMatcherVersion = "idiom-matcher/6"
	// DefaultGapBound is the initial bounded number of other tokens allowed
	// between consecutive words of a headword.
	DefaultGapBound = 2
	// maxVerbHeadSteps is how many head hops a German verb entry's other words
	// may take to reach the verb.
	maxVerbHeadSteps = 3

	minWords = 2
	maxWords = 4
	// frenchMaxWords is the written headword's bound: *au fur et à mesure* is
	// five written words whose contraction expands to six analyzed ones. The
	// minimum counts analyzed words instead, because an elision splits one
	// written word into two (*d'accord* is *d'* *accord*) (ADR 0114).
	frenchMaxWords = 5
)

// Parameters are the named, versioned matching rules a candidate records.
type Parameters struct {
	Version  string
	GapBound int
	// VerbAnchored selects the German rule for a verb entry: its last word is
	// its verb and matches a verb or auxiliary in any position, while every
	// other word matches one of the verb's dependents. Other entries keep
	// ordered matching with GapBound.
	VerbAnchored bool
}

// DefaultParameters returns the reviewed matching rules.
func DefaultParameters() Parameters {
	return Parameters{Version: MatcherVersion, GapBound: DefaultGapBound}
}

// ParametersForLanguage returns the matching rules for language. Italian shares
// the reviewed defaults; French matches under a version for its
// two-to-five-word headword bound, Greek under a version for its weak-pronoun
// word class, and German anchors verb entries on the verb under its own matcher
// version.
func ParametersForLanguage(language string) Parameters {
	switch language {
	case "de":
		return Parameters{Version: GermanMatcherVersion, GapBound: DefaultGapBound, VerbAnchored: true}
	case "fr":
		return Parameters{Version: FrenchMatcherVersion, GapBound: DefaultGapBound}
	case "el":
		return Parameters{Version: GreekMatcherVersion, GapBound: DefaultGapBound}
	}
	return DefaultParameters()
}

// Entry is one multi-word dictionary or reviewed-list entry that could be an
// idiom. Words are the language-normalized component words; a German entry's
// Idiom placeholders stay in the list (they are part of the headword) but
// Placeholders names their positions so MatchingWords leaves them out of
// matching. Reflexives names a French reflexive or Greek weak-pronoun
// word-class position (ADR 0187 §2, ADR 0188 §5): such a word is required and
// matches a clitic of that class attached to the entry's verb, so it is a
// matched word, not a placeholder. Headword keeps the source's display form.
type Entry struct {
	Language     string
	Headword     string
	UPOS         domain.UPOS
	Words        []string
	Placeholders []int
	Reflexives   []int
	Senses       []enrichment.LexicalSense
	Source       string
	Version      string
}

// matchingWords returns the headword words the matcher reads. A German entry's
// Idiom placeholders, named by their positions in Placeholders, are left out. A
// French or Greek entry's clitic word-class positions stay in: matching fills
// them with a clitic and checks its attachment to the verb (ADR 0187 §2,
// ADR 0188 §5).
func (e Entry) matchingWords() []string {
	if len(e.Placeholders) == 0 {
		return e.Words
	}
	matching := make([]string, 0, len(e.Words))
	for index, word := range e.Words {
		if !slices.Contains(e.Placeholders, index) {
			matching = append(matching, word)
		}
	}
	return matching
}

// MatchingWords returns the headword words Study's candidate-sentence lookup
// reads. A German entry's Idiom placeholders are left out, so a sentence may
// fill one with any word or leave it out (ADR 0158 §3). A French reflexive or
// Greek weak-pronoun word-class position is left out too, so a first-person
// clitic (*je m'en prends*) is not required to appear as the headword's *s'*:
// the lookup needs the other words, and Study re-runs the matcher on each
// candidate sentence, which still requires the clitic (ADR 0187 §2,
// ADR 0188 §5). The headword keeps both for display. The derivation records the
// positions in the index, so no language word list is duplicated here.
func (e Entry) MatchingWords() []string {
	if len(e.Placeholders) == 0 && !e.hasReflexives() {
		return e.Words
	}
	matching := make([]string, 0, len(e.Words))
	for index, word := range e.Words {
		if slices.Contains(e.Placeholders, index) || e.isReflexive(index) {
			continue
		}
		matching = append(matching, word)
	}
	return matching
}

// hasReflexives reports whether the entry carries a clitic word class. The
// derivation records the positions for French and Greek only.
func (e Entry) hasReflexives() bool {
	return (e.Language == "fr" || e.Language == "el") && len(e.Reflexives) > 0
}

// isReflexive reports whether index is a French reflexive or Greek weak-pronoun
// word-class position.
func (e Entry) isReflexive(index int) bool {
	return e.hasReflexives() && slices.Contains(e.Reflexives, index)
}

// Token is one analyzed sentence token. Ordinal is its position in the
// sentence. CanonicalLemma is the analyzer's normalized lemma. UPOS,
// Dependency and Head are the analyzed syntax the language's rules may read;
// Head is the ordinal of the token's head within its sentence.
type Token struct {
	Ordinal        int
	Surface        string
	CanonicalLemma string
	UPOS           domain.UPOS
	Dependency     string
	Head           uint32
}

// Provenance records why a candidate exists: the matching rules and the entry's
// dictionary or reviewed-list evidence.
type Provenance struct {
	MatcherVersion string
	GapBound       int
	Source         string
	Version        string
}

// Candidate is one idiom entry matched in a sentence. MatchedTokenOrdinals are
// in sentence order.
type Candidate struct {
	Entry                Entry
	MatchedTokenOrdinals []int
	Provenance           Provenance
}

// MatchUnanchored returns the idiom candidates in tokens. By default every word
// of an entry's headword must match a token by case-folded surface form or
// canonical lemma, in headword order, with at most parameters.GapBound other
// tokens between consecutive words; a headword must have two to four words (an
// Italian contraction expands to two analyzed tokens without lengthening the
// headword, a German entry's Idiom placeholders do not count, and French counts
// analyzed words for its minimum and written words for its maximum, five). A
// French headword's reflexive word class must match a reflexive clitic attached
// to the entry's verb (ADR 0187 §2), and a Greek headword's weak-pronoun word
// class must match an indirect-object clitic of any person attached to the
// entry's verb (ADR 0188 §5). When parameters anchor verb entries and the
// entry is a VERB headword, its last word is the verb and matches a verb or
// auxiliary token in any position while the entry's other words match tokens
// that reach it through their heads. Entries that share a headword and source
// are pooled into one candidate carrying every part of speech's senses.
// Overlapping candidates resolve to the longest headword, then the earliest
// sentence position. MatchUnanchored is pure: it performs no I/O and does not
// mutate its inputs.
func MatchUnanchored(parameters Parameters, tokens []Token, entries []Entry) []Candidate {
	if len(tokens) == 0 || len(entries) == 0 {
		return nil
	}
	if parameters.Version == "" {
		parameters = DefaultParameters()
	}
	if parameters.GapBound < 0 {
		parameters.GapBound = 0
	}
	candidates := make([]Candidate, 0)
	for _, entry := range poolEntries(entries) {
		candidate, found := matchEntry(parameters, tokens, entry)
		if found {
			candidates = append(candidates, candidate)
		}
	}
	return resolveOverlaps(candidates)
}

// poolEntries merges the entries that share a language, headword and source
// into one entry. A dictionary can list one headword under several parts of
// speech (di fronte is both an adjective and an adverb); matching them
// separately would keep only one entry's senses, so the provider could not see
// the sense the sentence uses. The pooled senses follow part-of-speech order,
// then each entry's own sense order, so the result does not depend on the
// lookup order. A repeated part of speech is dropped. UPOS lists every pooled
// part of speech, joined with "+".
func poolEntries(entries []Entry) []Entry {
	type poolKey struct{ language, headword, source string }
	groups := make(map[poolKey][]Entry, len(entries))
	order := make([]poolKey, 0, len(entries))
	for _, entry := range entries {
		key := poolKey{entry.Language, entry.Headword, entry.Source}
		group, seen := groups[key]
		if !seen {
			order = append(order, key)
		}
		if slices.ContainsFunc(group, func(member Entry) bool { return member.UPOS == entry.UPOS }) {
			continue
		}
		groups[key] = append(group, entry)
	}
	pooled := make([]Entry, 0, len(order))
	for _, key := range order {
		group := groups[key]
		sort.SliceStable(group, func(left, right int) bool { return group[left].UPOS < group[right].UPOS })
		entry := group[0]
		if len(group) > 1 {
			parts := make([]string, 0, len(group))
			var senses []enrichment.LexicalSense
			for _, member := range group {
				parts = append(parts, string(member.UPOS))
				senses = append(senses, member.Senses...)
			}
			entry.UPOS = domain.UPOS(strings.Join(parts, "+"))
			entry.Senses = senses
		}
		pooled = append(pooled, entry)
	}
	return pooled
}

func matchEntry(parameters Parameters, tokens []Token, entry Entry) (Candidate, bool) {
	// The word bound is counted the way matching reads the entry. An Italian
	// contraction expands to two analyzed tokens without lengthening the
	// headword and a German placeholder does not count (ADR 0114, ADR 0158 §3).
	// French counts the analysis's words for its minimum, because an elision
	// splits one written word into two (*d'accord* is *d'* *accord*), and the
	// written headword's words for its maximum, because a contraction expands
	// without lengthening it (*au* is *à* *le*).
	if !withinWordBounds(entry) {
		return Candidate{}, false
	}
	words := entry.matchingWords()
	foldApostrophe := entry.Language == "el"
	if foldApostrophe {
		// The derivation records a Greek elision's typographic apostrophe as
		// the ASCII one, while the analysis keeps the source's U+2019. Fold
		// both sides for Greek only.
		words = foldGreekApostrophes(words)
	}
	var ordinals []int
	if parameters.VerbAnchored && verbEntry(entry.UPOS) {
		ordinals = matchVerbDependents(tokens, words)
	} else {
		var reflexives []int
		if entry.hasReflexives() {
			reflexives = entry.Reflexives
		}
		if positions, found := searchWords(parameters.GapBound, tokens, words, 0, 0, -1, nil, foldApostrophe, reflexives, entry.Language); found {
			ordinals = make([]int, len(positions))
			for index, position := range positions {
				ordinals[index] = tokens[position].Ordinal
			}
		}
	}
	if ordinals == nil {
		return Candidate{}, false
	}
	return Candidate{
		Entry:                entry,
		MatchedTokenOrdinals: ordinals,
		Provenance: Provenance{
			MatcherVersion: parameters.Version,
			GapBound:       parameters.GapBound,
			Source:         entry.Source,
			Version:        entry.Version,
		},
	}, true
}

// withinWordBounds reports whether the entry's word count is inside the bounds
// matching reads it with (see matchEntry).
func withinWordBounds(entry Entry) bool {
	writtenWords := len(strings.Fields(entry.Headword)) - len(entry.Placeholders)
	if entry.Language == "fr" {
		return len(entry.matchingWords()) >= minWords && writtenWords <= frenchMaxWords
	}
	return writtenWords >= minWords && writtenWords <= maxWords
}

// matchVerbDependents matches a verb-anchored German headword. The last word is
// the verb and may match a verb or auxiliary token in any position; every other
// word must match a distinct token whose head chain reaches that verb within
// maxVerbHeadSteps hops without passing through another verb that heads its own
// clause. The returned ordinals are in sentence order.
func matchVerbDependents(tokens []Token, words []string) []int {
	if len(words) < 2 || len(tokens) == 0 {
		return nil
	}
	positions := make(map[int]int, len(tokens))
	for index, token := range tokens {
		positions[token.Ordinal] = index
	}
	verbWord := words[len(words)-1]
	for verbPosition, token := range tokens {
		if token.UPOS != domain.UPOSVerb && token.UPOS != domain.UPOSAuxiliaryVerb {
			continue
		}
		if !tokenMatches(verbWord, token, false) {
			continue
		}
		used := make([]bool, len(tokens))
		used[verbPosition] = true
		matched := []int{verbPosition}
		if !matchVerbWords(tokens, positions, words[:len(words)-1], verbPosition, used, &matched) {
			continue
		}
		ordinals := make([]int, len(matched))
		for index, position := range matched {
			ordinals[index] = tokens[position].Ordinal
		}
		sort.Ints(ordinals)
		return ordinals
	}
	return nil
}

// matchVerbWords assigns every non-verb word of a verb-anchored headword to a
// distinct token that reaches the verb. It tries the earliest token for each
// word and backtracks, so the choice is deterministic.
func matchVerbWords(tokens []Token, positions map[int]int, words []string, verbPosition int, used []bool, matched *[]int) bool {
	if len(words) == 0 {
		return true
	}
	for position := range tokens {
		if used[position] || !tokenMatches(words[0], tokens[position], false) {
			continue
		}
		if !headReachesVerb(tokens, positions, position, verbPosition) {
			continue
		}
		used[position] = true
		*matched = append(*matched, position)
		if matchVerbWords(tokens, positions, words[1:], verbPosition, used, matched) {
			return true
		}
		*matched = (*matched)[:len(*matched)-1]
		used[position] = false
	}
	return false
}

// headReachesVerb reports whether token start's head chain reaches the verb
// within maxVerbHeadSteps hops. A VERB or AUX token that heads another clause
// ends the walk, and a token with no surface form or lemma (an excluded
// occurrence, which carries no syntax) ends it too, so its zero head never
// becomes a false edge. An auxiliary or modal attached to the verb does not
// break the chain.
func headReachesVerb(tokens []Token, positions map[int]int, start, verbPosition int) bool {
	current := start
	for range maxVerbHeadSteps {
		headPosition, ok := positions[int(tokens[current].Head)]
		if !ok || headPosition == current {
			return false
		}
		current = headPosition
		if current == verbPosition {
			return true
		}
		if excludedToken(tokens[current]) {
			return false
		}
		if (tokens[current].UPOS == domain.UPOSVerb || tokens[current].UPOS == domain.UPOSAuxiliaryVerb) && headsClause(tokens[current].Dependency) {
			return false
		}
	}
	return false
}

// excludedToken reports whether a token carries no analyzed word. An excluded
// Occurrence keeps its sentence position but matches nothing and has no head of
// its own, so a head-chain walk must not pass through it.
func excludedToken(token Token) bool {
	return strings.TrimSpace(token.Surface) == "" && strings.TrimSpace(token.CanonicalLemma) == ""
}

// headsClause reports whether a verb or auxiliary with dependency heads its own
// clause, so a head-chain walk that reaches it has left the verb's clause. An
// open clausal complement (xcomp) heads its own clause too. A Universal
// Dependencies relation may carry a subtype, which does not change the clause
// it heads.
func headsClause(dependency string) bool {
	switch base, _, _ := strings.Cut(dependency, ":"); base {
	case "root", "advcl", "ccomp", "xcomp", "acl", "conj", "parataxis", "csubj":
		return true
	}
	return false
}

// verbEntry reports whether a headword's (possibly pooled) part of speech
// includes VERB, whose last word is the entry's verb.
func verbEntry(upos domain.UPOS) bool {
	return slices.Contains(strings.Split(string(upos), "+"), "VERB")
}

// searchWords finds the earliest token sequence that matches every headword
// word, backtracking over candidate positions. A clitic word-class position
// matches that language's clitic surface, and every class word must hang off
// the matched verb; a sequence whose class words do not is not a match.
func searchWords(
	gapBound int,
	tokens []Token,
	words []string,
	wordIndex, start, lastPosition int,
	matched []int,
	foldApostrophe bool,
	reflexives []int,
	language string,
) ([]int, bool) {
	if wordIndex == len(words) {
		if !reflexivesAttached(tokens, matched, reflexives) {
			return nil, false
		}
		return clonePositions(matched), true
	}
	for position := start; position < len(tokens); position++ {
		if lastPosition >= 0 && position-lastPosition-1 > gapBound {
			break
		}
		if !headwordWordMatches(wordIndex, words[wordIndex], tokens[position], foldApostrophe, reflexives, language) {
			continue
		}
		next := append(clonePositions(matched), position)
		if sequence, found := searchWords(gapBound, tokens, words, wordIndex+1, position+1, position, next, foldApostrophe, reflexives, language); found {
			return sequence, true
		}
	}
	return nil, false
}

// headwordWordMatches reports whether a token fills one headword word: a clitic
// word-class position accepts that language's clitic surface, every other
// position compares the surface or lemma.
func headwordWordMatches(wordIndex int, word string, token Token, foldApostrophe bool, reflexives []int, language string) bool {
	if slices.Contains(reflexives, wordIndex) {
		return isWordClassClitic(language, token)
	}
	return tokenMatches(word, token, foldApostrophe)
}

// isWordClassClitic reports whether a token is a clitic surface of the
// language's word class. ADR 0187 §2 matches the clitic's surface, not its
// lemma or one dependency relation: the probe saw expl:pv, expl:pass, obj and
// iobj. A subject is not a clitic even when its surface is nous/vous or
// μας/σας/τους, so a subject relation cannot fill the class.
func isWordClassClitic(language string, token Token) bool {
	if isSubjectRelation(token.Dependency) {
		return false
	}
	surface := strings.ToLower(strings.ReplaceAll(
		strings.TrimSpace(norm.NFC.String(token.Surface)), "\u2019", "'"))
	switch language {
	case "fr":
		switch surface {
		case "me", "te", "se", "nous", "vous", "m'", "t'", "s'":
			return true
		}
	case "el":
		// ADR 0188 §5: the person-fixed indirect-object clitic matches any
		// person's weak pronoun. Object clitics (τη, τα) stay literal.
		switch surface {
		case "μου", "σου", "του", "της", "μας", "σας", "τους":
			return true
		}
	}
	return false
}

// isSubjectRelation reports whether a token's dependency is a subject relation.
func isSubjectRelation(dependency string) bool {
	base, _, _ := strings.Cut(dependency, ":")
	return base == "nsubj" || base == "csubj"
}

// reflexivesAttached reports whether every clitic word-class word matched a
// clitic whose head is the entry's matched verb. A headword with no class word
// has nothing to check.
func reflexivesAttached(tokens []Token, matched, reflexives []int) bool {
	if len(reflexives) == 0 {
		return true
	}
	verbOrdinal, ok := matchedVerbOrdinal(tokens, matched)
	if !ok {
		return false
	}
	for _, wordIndex := range reflexives {
		if wordIndex < 0 || wordIndex >= len(matched) {
			return false
		}
		if int(tokens[matched[wordIndex]].Head) != verbOrdinal {
			return false
		}
	}
	return true
}

// matchedVerbOrdinal returns the ordinal of the matched word's verb. An
// auxiliary counts only when no verb is among the matched tokens.
func matchedVerbOrdinal(tokens []Token, matched []int) (int, bool) {
	auxiliary := -1
	for _, position := range matched {
		if tokens[position].UPOS == domain.UPOSVerb {
			return tokens[position].Ordinal, true
		}
		if tokens[position].UPOS == domain.UPOSAuxiliaryVerb && auxiliary < 0 {
			auxiliary = tokens[position].Ordinal
		}
	}
	return auxiliary, auxiliary >= 0
}

func clonePositions(positions []int) []int {
	return append([]int(nil), positions...)
}

// foldGreekApostrophes rewrites a Greek headword word's typographic apostrophe
// to the ASCII one the analysis matches.
func foldGreekApostrophes(words []string) []string {
	folded := make([]string, len(words))
	for index, word := range words {
		folded[index] = strings.ReplaceAll(norm.NFC.String(word), "\u2019", "'")
	}
	return folded
}

func tokenMatches(word string, token Token, foldApostrophe bool) bool {
	word = norm.NFC.String(word)
	surface := norm.NFC.String(token.Surface)
	lemma := norm.NFC.String(token.CanonicalLemma)
	if foldApostrophe {
		word = strings.ReplaceAll(word, "\u2019", "'")
		surface = strings.ReplaceAll(surface, "\u2019", "'")
		lemma = strings.ReplaceAll(lemma, "\u2019", "'")
	}
	return strings.EqualFold(surface, word) || strings.EqualFold(lemma, word)
}

func resolveOverlaps(candidates []Candidate) []Candidate {
	sort.SliceStable(candidates, func(left, right int) bool {
		leftLength := len(candidates[left].Entry.matchingWords())
		rightLength := len(candidates[right].Entry.matchingWords())
		if leftLength != rightLength {
			return leftLength > rightLength
		}
		leftStart, rightStart := firstOrdinal(candidates[left]), firstOrdinal(candidates[right])
		if leftStart != rightStart {
			return leftStart < rightStart
		}
		if candidates[left].Entry.Headword != candidates[right].Entry.Headword {
			return candidates[left].Entry.Headword < candidates[right].Entry.Headword
		}
		return candidates[left].Entry.Source < candidates[right].Entry.Source
	})
	used := make(map[int]bool)
	accepted := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if overlapsUsed(candidate, used) {
			continue
		}
		for _, ordinal := range candidate.MatchedTokenOrdinals {
			used[ordinal] = true
		}
		accepted = append(accepted, candidate)
	}
	sort.SliceStable(accepted, func(left, right int) bool {
		leftStart, rightStart := firstOrdinal(accepted[left]), firstOrdinal(accepted[right])
		if leftStart != rightStart {
			return leftStart < rightStart
		}
		return accepted[left].Entry.Headword < accepted[right].Entry.Headword
	})
	return accepted
}

func firstOrdinal(candidate Candidate) int {
	if len(candidate.MatchedTokenOrdinals) == 0 {
		return 0
	}
	return candidate.MatchedTokenOrdinals[0]
}

func overlapsUsed(candidate Candidate, used map[int]bool) bool {
	for _, ordinal := range candidate.MatchedTokenOrdinals {
		if used[ordinal] {
			return true
		}
	}
	return false
}
