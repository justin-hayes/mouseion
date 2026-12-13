package domain

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"time"
)

// StudyPreparationWindow is how many words, in stream order, Study material is
// kept prepared ahead: about one Study day's maximum offer of three batches of
// ten (ADR 0134, spec #2691).
const StudyPreparationWindow = 30

// StudyItemKind is which kind of thing a Study item is (ADR 0137 §1). The zero
// value is StudyItemWord, so an item built without naming a kind is a word.
type StudyItemKind int

const (
	// StudyItemWord is a word, keyed by its full vocabulary identity.
	StudyItemWord StudyItemKind = iota
	// StudyItemIdiom is an Idiom, keyed by language and headword.
	StudyItemIdiom
)

// String is the kind as stored: "word" or "idiom".
func (k StudyItemKind) String() string {
	if k == StudyItemIdiom {
		return "idiom"
	}
	return "word"
}

// ParseStudyItemKind reads a stored kind. It reports false for any other text.
func ParseStudyItemKind(text string) (StudyItemKind, bool) {
	switch text {
	case "word":
		return StudyItemWord, true
	case "idiom":
		return StudyItemIdiom, true
	}
	return StudyItemWord, false
}

// StudyItem is what Study progress, Study material, Review contexts and Study
// reports are owned by: learner (the caller's owner), study language and a key
// that depends on the kind (ADR 0137 §1).
//
// A word is keyed by its full vocabulary identity: lemma, part of speech and
// lexical discriminator (ADR 0134 §2). An Idiom is keyed by its headword, held
// in CanonicalLemma, with UPOS and LexicalDiscriminator empty. Two items of
// different kinds are never equal, so a word and an Idiom with the same text
// never collide in a map or a uniqueness rule.
type StudyItem struct {
	ItemKind                 StudyItemKind
	Language, CanonicalLemma string
	UPOS                     UPOS
	LexicalDiscriminator     string
}

// WordItem is the word item of a full vocabulary identity.
func WordItem(language, canonicalLemma string, upos UPOS, lexicalDiscriminator string) StudyItem {
	return StudyItem{Language: language, CanonicalLemma: canonicalLemma, UPOS: upos, LexicalDiscriminator: lexicalDiscriminator}
}

// IdiomItem is the Idiom item of a headword.
func IdiomItem(language, headword string) StudyItem {
	return StudyItem{ItemKind: StudyItemIdiom, Language: language, CanonicalLemma: headword}
}

// IsIdiom reports whether the item is an Idiom.
func (i StudyItem) IsIdiom() bool { return i.ItemKind == StudyItemIdiom }

// LookupIdentity is the Encounter and Lookup key of the word. An Idiom has no
// word identity, so it is never asked for as one.
func (i StudyItem) LookupIdentity() LookupIdentity {
	return LookupIdentity{
		Language: i.Language, CanonicalLemma: i.CanonicalLemma,
		UPOS: i.UPOS, LexicalDiscriminator: i.LexicalDiscriminator,
	}
}

// Headword is an Idiom's headword. It reports false for a word.
func (i StudyItem) Headword() (string, bool) {
	if !i.IsIdiom() {
		return "", false
	}
	return i.CanonicalLemma, true
}

// StudyCandidate is one effective vocabulary identity that Study could offer
// as a new word. Occurrences is the count that ranks it within its tier: a
// word's occurrences across every one of the learner's currently analyzed Books
// in Reading in the study language, whatever the Book's bucket; an Idiom's
// candidate count in the Corpus (ADR 0137 §4). Reading state orders candidates
// through the reading signals (spec #3261), not through Occurrences. Known and
// Reserved vocabulary are deliberately not part of a candidate: Study never
// consults them (ADR 0134 §3).
type StudyCandidate struct {
	StudyItem
	Occurrences int64
}

// StudyStream is what orders the Study stream: the candidates a store read and
// the reading signals that place new words in tiers. Every reader of the stream
// (preparation targets, New-word batches, the fixture server) orders it through
// Ordered, so the ordering input changes in one place.
type StudyStream struct {
	Candidates []StudyCandidate
	// Signals are the reading facts that place the language's new words in
	// tiers. The zero value places every item in today's frequency order.
	Signals StudyReadingSignals
}

// Ordered returns the stream's candidates, with the given Idiom candidates
// ranked among them, in stream order. The stream is not modified.
func (s StudyStream) Ordered(idioms []StudyCandidate) []StudyCandidate {
	all := make([]StudyCandidate, 0, len(s.Candidates)+len(idioms))
	all = append(append(all, s.Candidates...), idioms...)
	return OrderStudyStream(all, s.Signals).Candidates
}

// OrderStudyStream returns the candidates in stream order, with where each was
// placed. The reading signals place the candidates in tiers (spec #3261): tier 1
// words, upcoming in the Current reading and looked up at least once in the
// language, lead; tier 2 words, upcoming at least UpcomingMinCount times in the
// Current reading, follow tier 1; tier 3 words, upcoming as often in another
// Started Book, follow tier 2. Tier 1 and 2 rank by the count in the Current
// reading. Tier 3 ranks by the count in its best Book; the Book read most
// recently only chooses which Book names the placement, never the order between
// words. Tier 4 words, looked up at least LookupMinCount times in the language,
// follow tier 3 and rank by their count. Every tier breaks remaining ties by
// today's frequency order across the Books in Reading (an Idiom's count is its
// candidate count in the Corpus), then by kind (words before Idioms) and key, so
// the order is deterministic. Idioms take no part in the reading tiers. The
// input is not modified.
func OrderStudyStream(candidates []StudyCandidate, signals StudyReadingSignals) StudyOrder {
	ordered := append([]StudyCandidate{}, candidates...)
	placements := make(map[StudyItem]StudyPlacement, len(candidates))
	for _, candidate := range candidates {
		placements[candidate.StudyItem] = StudyPlacementOf(candidate.StudyItem, signals)
	}
	// The placement is read once per candidate, so the sort never recomputes it
	// per comparison.
	sort.SliceStable(ordered, func(i, j int) bool { return studyStreamBefore(ordered[i], ordered[j], placements) })
	return StudyOrder{Candidates: ordered, Placements: placements}
}

// studyStreamBefore reports whether a comes before b in stream order, reading
// the placements the caller computed once.
func studyStreamBefore(a, b StudyCandidate, placements map[StudyItem]StudyPlacement) bool {
	placementA, placementB := placements[a.StudyItem], placements[b.StudyItem]
	if placementA.Tier != placementB.Tier {
		return placementA.Tier < placementB.Tier
	}
	if before, decided := studyTierEvidenceBefore(placementA, placementB); decided {
		return before
	}
	return studyFrequencyBefore(a, b)
}

// studyTierEvidenceBefore ranks two items of the same tier by the evidence that
// placed them, reporting whether it decided the order. Every tier falls through
// to today's frequency order for remaining ties.
func studyTierEvidenceBefore(a, b StudyPlacement) (before, decided bool) {
	switch a.Tier {
	case StudyTierUpcomingLookedUp, StudyTierUpcomingCurrent:
		if a.UpcomingCount != b.UpcomingCount {
			return a.UpcomingCount > b.UpcomingCount, true
		}
	case StudyTierUpcomingOther:
		// The tier Book's Last read chose the placement's Book, not the order
		// between two words: an equal count falls through to frequency.
		if a.UpcomingCount != b.UpcomingCount {
			return a.UpcomingCount > b.UpcomingCount, true
		}
	case StudyTierLookedUp:
		if a.LookupCount != b.LookupCount {
			return a.LookupCount > b.LookupCount, true
		}
	case StudyTierFrequency:
		// Tier 5 ranks by frequency alone.
	}
	return false, false
}

// studyFrequencyBefore is today's order: occurrences, then the key.
func studyFrequencyBefore(a, b StudyCandidate) bool {
	if a.Occurrences != b.Occurrences {
		return a.Occurrences > b.Occurrences
	}
	return studyKeyBefore(a, b)
}

// studyKeyBefore orders by kind (words before Idioms) and key, the
// deterministic tie-break.
func studyKeyBefore(a, b StudyCandidate) bool {
	if a.ItemKind != b.ItemKind {
		return a.ItemKind < b.ItemKind
	}
	if a.CanonicalLemma != b.CanonicalLemma {
		return a.CanonicalLemma < b.CanonicalLemma
	}
	if a.UPOS != b.UPOS {
		return a.UPOS < b.UPOS
	}
	if a.LexicalDiscriminator != b.LexicalDiscriminator {
		return a.LexicalDiscriminator < b.LexicalDiscriminator
	}
	return a.Language < b.Language
}

// StudyMaterialState is where a word's Study material is in its preparation.
type StudyMaterialState string

const (
	// StudyMaterialPending is a word whose material is being prepared.
	StudyMaterialPending StudyMaterialState = "pending"
	// StudyMaterialReady is a word whose sentence, Gloss and translation exist.
	StudyMaterialReady StudyMaterialState = "ready"
	// StudyMaterialUnpreparable is a word with no usable sentence or no
	// defensible meaning. It is skipped in the stream with its reason.
	StudyMaterialUnpreparable StudyMaterialState = "unpreparable"
)

// StudyPreparationPlaces names the items that take no place in the new-word
// preparation window although their material could: the items waiting on
// reading evidence that has not changed (issue #3315) and those whose ready
// material lies outside Read text of a word not yet introduced. The second is
// Primer material (ADR 0178 §6): the Primer lane prepares it from upcoming
// text, and since the word cannot be offered until the learner reads it, it
// must not crowd out a word the New-word lane can prepare now.
type StudyPreparationPlaces struct {
	Waiting         map[StudyItem]bool
	OutsideReadText map[StudyItem]bool
}

// StudyPreparationTargets returns the items, in stream order, whose material
// should exist now: the first StudyPreparationWindow candidates that are
// neither unpreparable nor taking no place. An item whose material is already
// ready or pending still counts toward the window, so preparation stays about
// one day ahead and no further. An item that takes no place is passed over, so
// the window reaches the next candidates in stream order; once its reading
// evidence changes it counts again in its stream position (issue #3315).
// states holds each item's current material state; a missing item has no
// material yet. ordered must already be in stream order.
func StudyPreparationTargets(ordered []StudyCandidate, states map[StudyItem]StudyMaterialState, places StudyPreparationPlaces) []StudyCandidate {
	targets := make([]StudyCandidate, 0, StudyPreparationWindow)
	for _, candidate := range ordered {
		if !StudyTakesPreparationPlace(candidate.StudyItem, states, places) {
			continue
		}
		targets = append(targets, candidate)
		if len(targets) == StudyPreparationWindow {
			break
		}
	}
	return targets
}

// StudyTakesPreparationPlace reports whether a word takes a place in the
// preparation window: it is not unpreparable and takes neither of the places
// that hold a word out of the window (StudyPreparationPlaces), so it counts
// towards StudyPreparationWindow (issue #3315, ADR 0178 §6). Planning stops
// once enough words that take a place have passed.
func StudyTakesPreparationPlace(item StudyItem, states map[StudyItem]StudyMaterialState, places StudyPreparationPlaces) bool {
	return states[item] != StudyMaterialUnpreparable && !places.Waiting[item] && !places.OutsideReadText[item]
}

// StudyWaitingOnReading names the items whose material waits on exactly this
// reading evidence: a pending item tried against evidence that has not changed
// since (spec #3261, issue #3314). A waiting item takes no place in the
// preparation window until the evidence changes (issue #3315).
func StudyWaitingOnReading(material []StudyMaterial, readingEvidence string) map[StudyItem]bool {
	waiting := make(map[StudyItem]bool)
	for _, item := range material {
		if item.WaitingOnReading(readingEvidence) {
			waiting[item.StudyItem] = true
		}
	}
	return waiting
}

// StudyWaitingWords counts the words whose material waits on exactly this
// reading evidence and that Study would still prepare: not in study, not
// discarded and not held by an open report. An Idiom is not a word and does not
// count (spec #3349). A word below the Study frequency floor is not one Study
// would offer, so it does not count either (ADR 0160); the caller supplies that
// decision, and a nil tooRare excludes nothing (a language without frequency
// data). The evidence page shows the count.
func StudyWaitingWords(material []StudyMaterial, readingEvidence string, progress []StudyProgress, unoffered []StudyItem, tooRare func(StudyItem) bool) int {
	blocked := studyIdentitySet(progress, unoffered)
	count := 0
	for _, item := range material {
		if item.IsIdiom() || blocked[item.StudyItem] {
			continue
		}
		if !item.WaitingOnReading(readingEvidence) {
			continue
		}
		if tooRare != nil && tooRare(item.StudyItem) {
			continue
		}
		count++
	}
	return count
}

// StudyMaterial is one word's Study material: the introducing study context
// (its Representative sentence and source occurrence), the contextual Gloss,
// the sentence translation and any English target alignment. The evidence
// fields are empty until the material is ready, and an unpreparable word keeps
// only its reason.
type StudyMaterial struct {
	ID, OwnerID string
	StudyItem
	State          StudyMaterialState
	OmissionReason string
	// Source occurrence: the Book, analysis run, corpus, sentence and token the
	// Representative sentence was taken from.
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss                           string
	SentenceTranslation             string
	// SentenceTranslationTargets is the English target alignment, if any.
	SentenceTranslationTargets []string
	// Cited is the dictionary senses the Gloss rests on and the pin they were
	// made against. It is empty for modern-language material.
	Cited StudyCitations
	// Passage is the translated passage the Representative sentence sits in. It
	// is empty when no passage applies.
	Passage StudyPassage
	// MatchedTokenOrdinals are the tokens the card marks, as ordinals in the
	// sentence in sentence order: an Idiom's matched words, or a separable
	// verb's verb token and particles (ADR 0067 decision 3). It is empty for
	// any other word, and for material prepared before particles were stored.
	MatchedTokenOrdinals []int
	// EvidenceFingerprint identifies the occurrences the attempt to prepare an
	// unpreparable word's material saw; see StudyEvidenceFingerprint.
	EvidenceFingerprint string
	// ReadingEvidenceFingerprint identifies the reading evidence a waiting item
	// was tried against: the language's unread-part starts and current analyses.
	// It is empty for an item that has not waited, and planning skips the item
	// while this matches the current reading evidence (spec #3261, issue #3314).
	ReadingEvidenceFingerprint string
	// OmissionDictionaryPin is the dictionary pin a no-dictionary-entry omission
	// was recorded against. It is empty for any other material.
	OmissionDictionaryPin string
	// RefreshOfID names the material this record replaces after an Analysis
	// update changed its sentence (ADR 0154). It is empty on ordinary material
	// and on a completed refresh, whose record is then simply current.
	RefreshOfID          string
	CreatedAt, UpdatedAt time.Time
}

// IsRefresh reports whether the record is an in-flight replacement of another
// material: it is prepared from the same occurrence in its new sentence and is
// not the word's current material until completion (ADR 0154).
func (m StudyMaterial) IsRefresh() bool { return m.RefreshOfID != "" }

// StudyRefresh is an in-flight replacement of a word's Study material: the
// pending or unpreparable record that points at the material it refreshes,
// with what a failed attempt saw and why it failed.
type StudyRefresh struct {
	ID, MaterialID        string
	State                 StudyMaterialState
	EvidenceFingerprint   string
	OmissionReason        string
	OmissionDictionaryPin string
}

// RetriesAgainstDictionary reports whether a no-dictionary-entry failure of a
// refresh is worth trying again against the now-loaded dictionary, as
// StudyMaterial.RetriesAgainstDictionary does for ordinary material.
func (r StudyRefresh) RetriesAgainstDictionary(currentPin string) bool {
	return retriesAgainstDictionary(r.State, r.OmissionReason, r.OmissionDictionaryPin, currentPin)
}

// RetriesAgainstDictionary reports whether a no-dictionary-entry omission is
// worth trying again: the loaded dictionary's pin for the language is known and
// is not the one the omission was recorded against (#2775). A meaning or
// sentence-quality omission is never retried here, and an unknown pin never
// retries, since without a dictionary there is nothing new to ask.
func (m StudyMaterial) RetriesAgainstDictionary(currentPin string) bool {
	return retriesAgainstDictionary(m.State, m.OmissionReason, m.OmissionDictionaryPin, currentPin)
}

// WaitingOnReading reports whether a pending item was tried against exactly
// this reading evidence: its only passing sentences lay outside Read text, and
// nothing that could supply another has changed since. A later
// plan then asks for the same sentences again, so the item is skipped until the
// evidence changes (spec #3261, issue #3314). An item with no recorded attempt
// is never skipped.
func (m StudyMaterial) WaitingOnReading(readingEvidence string) bool {
	return m.State == StudyMaterialPending &&
		m.ReadingEvidenceFingerprint != "" && m.ReadingEvidenceFingerprint == readingEvidence
}

// retriesAgainstDictionary is the one retry rule of a no-dictionary-entry
// omission, shared by ordinary material and a refresh.
func retriesAgainstDictionary(state StudyMaterialState, reason, omittedPin, currentPin string) bool {
	currentPin = strings.TrimSpace(currentPin)
	return state == StudyMaterialUnpreparable && reason == StudyOmissionNoDictionaryEntry &&
		currentPin != "" && omittedPin != currentPin
}

// StudyCitations are the dictionary senses a source-evidence Gloss rests on
// (ADR 0138 §2): the source's native sense IDs, the native ID of the entry each
// sense belongs to and the pinned dictionary revision they were made against.
// SenseIDs and EntryIDs are parallel: EntryIDs[i] is the entry of SenseIDs[i],
// because a native sense ID may be shared by stacked homograph entries and the
// sense alone would not say which one was cited. They are empty for a
// modern-language word, whose Learned meaning is a Gloss alone.
type StudyCitations struct {
	SenseIDs, EntryIDs []string
	// DictionaryPin is the pinned dictionary revision. It is set exactly when
	// SenseIDs is not empty.
	DictionaryPin string
}

// Clone returns citations that share no slice with the receiver.
func (c StudyCitations) Clone() StudyCitations {
	c.SenseIDs, c.EntryIDs = append([]string{}, c.SenseIDs...), append([]string{}, c.EntryIDs...)
	return c
}

// Empty reports whether nothing is cited.
func (c StudyCitations) Empty() bool {
	return len(c.SenseIDs) == 0 && strings.TrimSpace(c.DictionaryPin) == ""
}

// Valid reports whether the citations are all or nothing: a pin comes with at
// least one cited sense, and every cited sense names its entry.
func (c StudyCitations) Valid() bool {
	if (len(c.SenseIDs) > 0) != (strings.TrimSpace(c.DictionaryPin) != "") {
		return false
	}
	return len(c.EntryIDs) == len(c.SenseIDs)
}

// ReadyValid reports whether the citations may stand on a ready row. Empty
// citations do (a modern-language word); cited ones are valid and name no blank
// entry or sense.
func (c StudyCitations) ReadyValid() bool {
	if !c.Valid() {
		return false
	}
	return c.Empty() || (!slices.Contains(c.EntryIDs, "") && !slices.Contains(c.SenseIDs, ""))
}

// Has reports whether the sense of the entry is cited.
func (c StudyCitations) Has(entryID, senseID string) bool {
	for i, id := range c.SenseIDs {
		if id == senseID && i < len(c.EntryIDs) && c.EntryIDs[i] == entryID {
			return true
		}
	}
	return false
}

// EntrySet is the distinct entries the cited senses belong to, in citation order.
func (c StudyCitations) EntrySet() []string {
	var entries []string
	for _, id := range c.EntryIDs {
		if !slices.Contains(entries, id) {
			entries = append(entries, id)
		}
	}
	return entries
}

// StudyPassage is the translated passage a Representative sentence sits in: its
// text, the cited sections as one range label and the pin of the translation it
// came from. The three are set together.
type StudyPassage struct {
	Text, Citation, TranslationPin string
}

// Empty reports whether no passage applies.
func (p StudyPassage) Empty() bool { return strings.TrimSpace(p.Text) == "" }

// Valid reports whether the passage is all or nothing.
func (p StudyPassage) Valid() bool {
	text := strings.TrimSpace(p.Text) != ""
	return text == (strings.TrimSpace(p.Citation) != "") && text == (strings.TrimSpace(p.TranslationPin) != "")
}

// StudyMaterialCounts is what the Study page reports about preparation: the
// words whose material is ready, the words being prepared, and the words
// skipped as unpreparable.
type StudyMaterialCounts struct {
	Ready, Preparing, Unpreparable int
}

// StudyMaterialReadyContent is the prepared content recorded when a word's
// material becomes ready.
type StudyMaterialReadyContent struct {
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss                           string
	SentenceTranslation             string
	SentenceTranslationTargets      []string
	// Cited and Passage are empty for modern-language material. A
	// source-evidence word's material carries its citations and pin, and its
	// passage when one applies.
	Cited   StudyCitations
	Passage StudyPassage
	// MatchedTokenOrdinals are an Idiom's matched words in the sentence, a
	// separable verb's verb token and particles, or an Italian Full lemma's
	// verb and clitics written apart from it; any other word has none, and a
	// clitic written on the verb is covered by its Multiword written form.
	MatchedTokenOrdinals []int
}

// Complete reports whether the sentence, target word, Gloss and translation
// are all present: material is never ready without them. Its citations and
// passage are each all or nothing.
func (c StudyMaterialReadyContent) Complete() bool {
	for _, text := range []string{c.Sentence, c.TargetWord, c.Gloss, c.SentenceTranslation} {
		if strings.TrimSpace(text) == "" {
			return false
		}
	}
	return c.Cited.ReadyValid() && c.Passage.Valid()
}

// Study material omission reasons. A sentence-quality omission and a meaning
// omission are terminal; a provider omission is retried and never recorded.
const (
	StudyOmissionSentenceQuality = "sentence-quality"
	StudyOmissionMeaning         = "meaning"
	// StudyOmissionLiteralUse is the omission of an Idiom whose sentence uses
	// its words literally (ADR 0137 "Idiom Study material"). It is terminal.
	StudyOmissionLiteralUse = "literal-use"
	// StudyOmissionNoDictionaryEntry is the omission of a source-evidence word
	// the configured dictionary has no entry for (ADR 0138 §1). It is terminal:
	// no provider is asked.
	StudyOmissionNoDictionaryEntry = "no-dictionary-entry"
	// StudyOmissionScreening is the superseded placeholder a Screening page's
	// Already known answer writes; real material replaces it before the first
	// review (ADR 0179 §6, §8).
	StudyOmissionScreening = "screening"
)

// ErrInvalidStudyMaterial rejects Study material input that names no word or
// records no reason for an omission.
var ErrInvalidStudyMaterial = errors.New("study: invalid study material")

// IdiomCandidateCount is one Idiom headword's candidate count across the
// Corpus: the sum of its per-Book counts and the number of Books containing it.
type IdiomCandidateCount struct {
	Headword   string
	Candidates int64
	Books      int64
}

// IdiomStudyCandidates are the Idioms of a language as Study candidates: each
// headword is an Idiom item whose Occurrences is its candidate count across the
// Corpus (ADR 0137 §4).
func IdiomStudyCandidates(language string, counts []IdiomCandidateCount) []StudyCandidate {
	candidates := make([]StudyCandidate, 0, len(counts))
	for _, count := range counts {
		if count.Candidates <= 0 {
			continue
		}
		candidates = append(candidates, StudyCandidate{
			StudyItem: IdiomItem(language, count.Headword), Occurrences: count.Candidates,
		})
	}
	return candidates
}

// CorpusIdiomCounts is the Corpus sum of Idiom candidate counts. PendingBooks
// counts the Books whose counts are not ready yet: while it is above zero a
// headword missing from Counts may only be waiting, not have no candidates.
type CorpusIdiomCounts struct {
	Counts       []IdiomCandidateCount
	PendingBooks int64
}
