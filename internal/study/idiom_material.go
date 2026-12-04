package study

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/textmatch"
	"github.com/riverqueue/river"
)

// Idiom sentences are read in batches of idiomBatch, in order, until
// maxIdiomChoices usable ones are found or the candidate sentences run out, so
// no cap on the sentences read can make an Idiom with candidates unpreparable.
const (
	idiomBatch      = 100
	maxIdiomChoices = 30
)

// idiomChoicesOf returns the Idiom's usable sentences, best first, from any
// store of Idiom sentences. Sentences of boostBook, the Book of the Idiom's
// most recent active Boost ("" for none), are read and ranked first (ADR 0141).
// A choice that skip accepts is left out before it counts towards the bound, so
// Fluency can set aside the sentences it has no use for. Sentences in a Started
// Book's unread part are left out; unreadOnly counts the ones that otherwise
// passed, so new material can wait instead of recording an omission (spec #3261).
func idiomChoicesOf(ctx context.Context, store idiomSentenceStore, owner string, reader *idiomReader, entry idiom.Entry, retired []domain.StudyOccurrenceRef, boostBook string, unread unreadParts, skip func(idiomChoice) bool) ([]idiomChoice, int, error) {
	refs, err := store.ListStudyIdiomSentenceRefs(ctx, owner, reader.language, entry.Headword, entry.Words)
	if err != nil {
		return nil, 0, err
	}
	boostFirst(refs, boostBook)
	var choices []idiomChoice
	unreadOnly := 0
	for start := 0; start < len(refs) && len(choices) < maxIdiomChoices; start += idiomBatch {
		batch, err := store.LoadStudyIdiomSentences(ctx, owner, refs[start:min(start+idiomBatch, len(refs))])
		if err != nil {
			return nil, 0, err
		}
		usable, skippedUnread, err := reader.usableSentences(ctx, entry, batch, retired, unread)
		if err != nil {
			return nil, 0, err
		}
		unreadOnly += skippedUnread
		for _, choice := range usable {
			if skip == nil || !skip(choice) {
				choices = append(choices, choice)
			}
		}
	}
	sort.SliceStable(choices, func(i, j int) bool { return betterBoostedChoice(choices[i], choices[j], boostBook) })
	return choices, unreadOnly, nil
}

// betterBoostedChoice puts a sentence of the Boost Book ahead of any other,
// then orders as betterIdiomChoice does.
func betterBoostedChoice(a, b idiomChoice, boostBook string) bool {
	if inA, inB := a.sentenceRef.BookID == boostBook, b.sentenceRef.BookID == boostBook; boostBook != "" && inA != inB {
		return inA
	}
	return betterIdiomChoice(a, b)
}

// boostFirst moves the Boost Book's sentences ahead of the rest, so the bound
// on the sentences read cannot leave them out.
func boostFirst(refs []persistence.StudyIdiomSentenceRef, boostBook string) {
	if boostBook == "" {
		return
	}
	slices.SortStableFunc(refs, func(a, b persistence.StudyIdiomSentenceRef) int {
		return cmp.Compare(boolRank(a.BookID != boostBook), boolRank(b.BookID != boostBook))
	})
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

// workIdiom prepares one Idiom's Study material (ADR 0137 "Idiom Study
// material"): the best candidate sentence, the Boost Book's first and never a retired one, goes to up to maxIdiomAttempts idiom-card requests, one per sentence,, and the confirmed Gloss,
// the sentence translation and the matched words are stored. An Idiom with no
// usable sentence, or whose sentence uses its words literally or has no
// defensible sense, is unpreparable with its reason. A missing provider or a
// provider failure is never recorded: the job waits or fails and River retries
// it. With the language's switch off nothing is prepared and the record stays
// pending.
func (w *MaterialWorker) workIdiom(ctx context.Context, owner string, material domain.StudyMaterial) error {
	headword, _ := material.Headword()
	reader := w.Idioms.reader(material.Language)
	if reader == nil {
		return nil
	}
	if material.IsRefresh() {
		return w.workIdiomRefresh(ctx, owner, material, reader)
	}
	entry, found, err := reader.entry(ctx, headword)
	if err != nil {
		return err
	}
	if !found {
		// The Idiom is a candidate only while the dictionary index lists it, so
		// this is the index changing under the job. It is recorded against the
		// index's version and tried again when that changes.
		return w.unpreparableNoDictionaryEntry(ctx, owner, material.ID, material.StudyItem, w.Idioms.IndexVersion)
	}
	retired, err := w.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, material.StudyItem)
	if err != nil {
		return err
	}
	boostBook, err := w.Store.GetStudyBoostBook(ctx, owner, material.StudyItem)
	if err != nil {
		return err
	}
	unread, err := readUnreadParts(ctx, w.Store, owner, material.Language)
	if err != nil {
		return err
	}
	choices, unreadOnly, err := idiomChoicesOf(ctx, w.Store, owner, reader, entry, retired, boostBook, unread, nil)
	if err != nil {
		return err
	}
	if len(choices) == 0 {
		if unreadOnly > 0 {
			// Every usable sentence is in the unread part of a Started Book: the
			// Idiom waits for the Reading position to move, and is not recorded
			// unpreparable (spec #3261).
			return nil
		}
		return w.unpreparable(ctx, owner, material.ID, material.StudyItem, domain.StudyOmissionSentenceQuality)
	}
	choice, meaning, reason, err := w.confirmIdiom(ctx, material, choices)
	if err != nil {
		return err
	}
	if reason != "" {
		return w.unpreparable(ctx, owner, material.ID, material.StudyItem, reason)
	}
	return w.recordIdiomReady(ctx, owner, material.ID, choice, meaning)
}

// workIdiomRefresh prepares an Idiom's replacement from the sentence its pinned
// occurrence now sits in: the same matched tokens are found there again, and no
// other sentence is chosen (ADR 0154 §7). The quality gate, named-entity veto,
// speaker-label restrictions and retired-sentence rule apply as to any Idiom. A
// failure is recorded against the pinned occurrence, so the earlier card stays
// and the same evidence is not tried again.
func (w *MaterialWorker) workIdiomRefresh(ctx context.Context, owner string, material domain.StudyMaterial, reader *idiomReader) error {
	occurrence, usable, err := w.idiomRefreshPinned(ctx, owner, material)
	if err != nil {
		return err
	}
	if !usable {
		return w.unpreparableFor(ctx, owner, material, occurrence, domain.StudyOmissionSentenceQuality, "")
	}
	headword, _ := material.Headword()
	entry, found, err := reader.entry(ctx, headword)
	if err != nil {
		return err
	}
	if !found {
		return w.unpreparableFor(ctx, owner, material, occurrence, domain.StudyOmissionNoDictionaryEntry, w.Idioms.IndexVersion)
	}
	pinned, found, err := w.idiomPinnedSentence(ctx, owner, occurrence)
	if err != nil {
		return err
	}
	if !found {
		return w.unpreparableFor(ctx, owner, material, occurrence, domain.StudyOmissionSentenceQuality, "")
	}
	choice, ok, err := reader.choose(ctx, entry, pinned, occurrence.StudyRef(), occurrence.TokenOrdinal)
	if err != nil {
		return err
	}
	if !ok {
		return w.unpreparableFor(ctx, owner, material, occurrence, domain.StudyOmissionSentenceQuality, "")
	}
	same, err := w.idiomRefreshKeepsItsWords(ctx, owner, material, pinned, choice)
	if err != nil {
		return err
	}
	if !same {
		// Another use of the Idiom in the same sentence is not the occurrence the
		// learner met: keep the earlier card.
		return w.unpreparableFor(ctx, owner, material, occurrence, domain.StudyOmissionSentenceQuality, "")
	}
	_, meaning, reason, err := w.confirmIdiom(ctx, material, []idiomChoice{choice})
	if err != nil {
		return err
	}
	if reason != "" {
		return w.unpreparableFor(ctx, owner, material, occurrence, reason, "")
	}
	return w.recordIdiomReady(ctx, owner, material.ID, choice, meaning)
}

// idiomRefreshPinned reads the occurrence a refresh was pinned to and reports
// whether it may still supply the Idiom's sentence: it exists in the Book's
// current analysis, is not excluded, speaker-labelled or unavailable, and its
// sentence is not retired.
func (w *MaterialWorker) idiomRefreshPinned(ctx context.Context, owner string, material domain.StudyMaterial) (domain.ConcordanceResultOccurrence, bool, error) {
	occurrence, err := w.Store.GetStudyPinnedOccurrence(ctx, owner, material.Language, material.Source())
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ConcordanceResultOccurrence{}, false, nil
	}
	if err != nil {
		return domain.ConcordanceResultOccurrence{}, false, err
	}
	if occurrence.Excluded || occurrence.StudyUnavailable || occurrence.SpeakerLabel {
		return occurrence, false, nil
	}
	retired, err := w.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, material.StudyItem)
	if err != nil {
		return occurrence, false, err
	}
	if domain.RetiredStudyOccurrence(retired, occurrence.StudyRef()) {
		return occurrence, false, nil
	}
	return occurrence, true, nil
}

// idiomRefreshKeepsItsWords reports whether the candidate matches the same set
// of tokens as the material it refreshes. A token is identified by its locator,
// its source span, which an Analysis update carries across runs; a sentence can
// hold the same Idiom more than once, so the anchor alone does not name the
// occurrence the learner met (ADR 0154 §7). Every token of a sentence shares
// its unit, and the anchor already matched by unit and span, so the spans
// distinguish the matched words.
func (w *MaterialWorker) idiomRefreshKeepsItsWords(ctx context.Context, owner string, material domain.StudyMaterial, sentence persistence.StudyIdiomSentence, choice idiomChoice) (bool, error) {
	if material.RefreshOfID == "" {
		return false, nil
	}
	original, err := w.Store.GetStudyMaterial(ctx, owner, material.RefreshOfID)
	if err != nil {
		return false, err
	}
	if len(original.MatchedTokenOrdinals) == 0 {
		return false, nil
	}
	previous, err := w.Store.ListCorpusSentences(ctx, owner, original.CorpusID, []int64{original.SentenceOrdinal})
	if err != nil {
		return false, err
	}
	old, ok := previous[original.SentenceOrdinal]
	if !ok {
		return false, nil
	}
	expected, ok := tokenSpans(old.Tokens, original.MatchedTokenOrdinals)
	if !ok {
		return false, nil
	}
	actual, ok := tokenSpans(sentence.Sentence.Tokens, choice.matched)
	if !ok || len(expected) != len(actual) {
		return false, nil
	}
	for span := range actual {
		if !expected[span] {
			return false, nil
		}
	}
	return true, nil
}

// tokenSpans are the source spans of the given token ordinals, by locator. A
// sentence's tokens share its unit, so the spans identify them across runs.
func tokenSpans(tokens []analyzer.Token, ordinals []int) (map[[2]uint64]bool, bool) {
	spans := make(map[[2]uint64]bool, len(ordinals))
	for _, ordinal := range ordinals {
		if ordinal < 0 || ordinal >= len(tokens) {
			return nil, false
		}
		spans[[2]uint64{tokens[ordinal].Location.StartOffset, tokens[ordinal].Location.EndOffset}] = true
	}
	return spans, true
}

// idiomPinnedSentence loads the sentence a pinned occurrence now sits in, with
// the analysed sentence and the learner's decisions applied to its tokens.
func (w *MaterialWorker) idiomPinnedSentence(ctx context.Context, owner string, occurrence domain.ConcordanceResultOccurrence) (persistence.StudyIdiomSentence, bool, error) {
	sentences, err := w.Store.ListCorpusSentences(ctx, owner, occurrence.CorpusID, []int64{occurrence.SentenceOrdinal})
	if err != nil {
		return persistence.StudyIdiomSentence{}, false, err
	}
	sentence, ok := sentences[occurrence.SentenceOrdinal]
	if !ok {
		return persistence.StudyIdiomSentence{}, false, nil
	}
	effective, err := w.Store.ListStudyEffectiveTokens(ctx, owner, occurrence.BookID, occurrence.AnalysisRunID, occurrence.CorpusID, []int64{occurrence.SentenceOrdinal})
	if err != nil {
		return persistence.StudyIdiomSentence{}, false, err
	}
	tokens := effective[occurrence.SentenceOrdinal]
	if len(tokens) == 0 {
		return persistence.StudyIdiomSentence{}, false, nil
	}
	return persistence.StudyIdiomSentence{
		BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
		SentenceOrdinal: occurrence.SentenceOrdinal, BookStartOffset: occurrence.BookStartOffset,
		Sentence: sentence, Effective: tokens,
	}, true, nil
}

// confirmIdiom asks the provider about each candidate sentence, best first,
// until one confirms the Idiom. When none does it returns the omission reason
// of the last answer: literal use or no defensible meaning. The Idiom is given
// up on only when every sentence tried came back literal or ambiguous
// (bounded by maxIdiomAttempts).
func (w *MaterialWorker) confirmIdiom(ctx context.Context, material domain.StudyMaterial, choices []idiomChoice) (idiomChoice, enrichment.ContextualMeaning, string, error) {
	headword, _ := material.Headword()
	reason := domain.StudyOmissionMeaning
	for _, choice := range choices[:min(len(choices), maxIdiomAttempts)] {
		meaning, err := w.Enricher.EnrichIdiomCard(ctx, enrichment.IdiomCard{
			Language: material.Language, Headword: headword, MatchedForms: choice.forms,
			Sentence: choice.sentence, Senses: boundedIdiomSenses(choice.senses),
		})
		if errors.Is(err, enrichment.ErrExternalNotConfigured) {
			return idiomChoice{}, meaning, "", river.JobSnooze(notConfiguredDelay)
		}
		if errors.Is(err, enrichment.ErrInvalidEvidenceCitation) {
			reason = domain.StudyOmissionMeaning // an answer the evidence cannot defend
			continue
		}
		if err != nil {
			return idiomChoice{}, meaning, "", err
		}
		// A confirmed Gloss cites the dictionary sense it rests on (ADR 0137 §1).
		if meaning.Resolved() && strings.TrimSpace(meaning.SentenceTranslation) != "" && len(meaning.CitedSenseIDs) > 0 {
			return choice, meaning, "", nil
		}
		reason = domain.StudyOmissionMeaning
		if meaning.UnresolvedKind == enrichment.ContextualGlossUnresolvedLiteralUse {
			reason = domain.StudyOmissionLiteralUse
		}
	}
	return idiomChoice{}, enrichment.ContextualMeaning{}, reason, nil
}

// maxIdiomAttempts bounds how many candidate sentences one Idiom's preparation
// sends before giving up on it.
const maxIdiomAttempts = 3

func (w *MaterialWorker) recordIdiomReady(ctx context.Context, owner, id string, choice idiomChoice, meaning enrichment.ContextualMeaning) error {
	return w.Store.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: choice.sentenceRef.BookID, AnalysisRunID: choice.sentenceRef.AnalysisRunID, CorpusID: choice.sentenceRef.CorpusID,
		SentenceOrdinal: choice.sentenceRef.SentenceOrdinal, TokenOrdinal: int64(choice.matched[0]),
		Sentence: choice.sentence, TargetWord: strings.Join(choice.forms, " "),
		Gloss: meaning.Gloss, SentenceTranslation: meaning.SentenceTranslation,
		SentenceTranslationTargets: meaning.SentenceTranslationTargets,
		MatchedTokenOrdinals:       choice.matched,
		Cited:                      domain.StudyCitations{SenseIDs: meaning.CitedSenseIDs, EntryIDs: slices.Repeat([]string{choice.headword}, len(meaning.CitedSenseIDs)), DictionaryPin: choice.pin},
	})
}

// boundedIdiomSenses is the entry's senses the request may carry, as a deck's
// idiom request carries them.
func boundedIdiomSenses(senses []enrichment.LexicalSense) []enrichment.LexicalSense {
	if len(senses) > enrichment.DefaultMaxCandidateSenses {
		senses = senses[:enrichment.DefaultMaxCandidateSenses]
	}
	return enrichment.CloneLexicalSenses(senses)
}

// idiomChoice is the sentence chosen for an Idiom.
type idiomChoice struct {
	sentenceRef domain.StudyOccurrenceRef
	sentence    string
	// matched are the matched token ordinals in sentence order, forms their
	// surface forms.
	matched []int
	forms   []string
	quality sentencequality.SentenceQuality
	// senses are the matched entry's senses (every part of speech pooled).
	senses []enrichment.LexicalSense
	// pin is the dictionary entry's source and version, the pin its senses are cited against.
	pin string
	// headword names the dictionary entry the cited senses belong to.
	headword string
	offset   int64
	// form is the form the Idiom's matched words take in the sentence, for Fluency.
	form domain.FluencyForm
}

// entry finds the dictionary entry of the headword by looking up its words.
func (r *idiomReader) entry(ctx context.Context, headword string) (idiom.Entry, bool, error) {
	for word := range strings.FieldsSeq(headword) {
		entries, err := r.index.IdiomEntries(ctx, r.language, word)
		if err != nil {
			return idiom.Entry{}, false, fmt.Errorf("study: idiom entries: %w", err)
		}
		for _, entry := range entries {
			if entry.Headword == headword {
				return entry, true, nil
			}
		}
	}
	return idiom.Entry{}, false, nil
}

// usableSentences returns the sentences where the matcher finds the headword on
// the effective lemmas, that are not retired, that pass the sentence-quality
// gate and that lie outside every Started Book's unread part, in the order
// given. skippedUnread counts the sentences that only the unread part excluded.
func (r *idiomReader) usableSentences(ctx context.Context, entry idiom.Entry, sentences []persistence.StudyIdiomSentence, retired []domain.StudyOccurrenceRef, unread unreadParts) ([]idiomChoice, int, error) {
	var usable []idiomChoice
	skippedUnread := 0
	for _, sentence := range sentences {
		ref := domain.StudyOccurrenceRef{BookID: sentence.BookID, AnalysisRunID: sentence.AnalysisRunID, CorpusID: sentence.CorpusID, SentenceOrdinal: sentence.SentenceOrdinal}
		if domain.RetiredStudyOccurrence(retired, ref) {
			continue
		}
		choice, ok, err := r.choose(ctx, entry, sentence, ref, -1)
		if err != nil {
			return nil, 0, err
		}
		if !ok {
			continue
		}
		if unread.unreadAt(choice.sentenceRef.BookID, choice.offset) {
			skippedUnread++
			continue
		}
		usable = append(usable, choice)
	}
	return usable, skippedUnread, nil
}

// choose reads the sentence's Idiom candidates on its effective tokens and
// scores the one of the entry's headword. An anchor at or above zero restricts
// the choice to a candidate that holds that token ordinal, as a refresh re-finds
// its own occurrence and not another use of the Idiom in the sentence.
func (r *idiomReader) choose(ctx context.Context, entry idiom.Entry, sentence persistence.StudyIdiomSentence, ref domain.StudyOccurrenceRef, anchor int64) (idiomChoice, bool, error) {
	candidates, err := idiom.CandidatesInSentence(ctx, r.index, r.avoidance.Parameters, r.language, sentence.Effective)
	if err != nil {
		return idiomChoice{}, false, fmt.Errorf("study: idiom candidates: %w", err)
	}
	for _, candidate := range candidates {
		if candidate.Entry.Headword != entry.Headword {
			continue
		}
		if anchor >= 0 && !slices.Contains(candidate.MatchedTokenOrdinals, int(anchor)) {
			continue
		}
		forms, matched := matchedForms(sentence.Sentence.Tokens, candidate.MatchedTokenOrdinals)
		if len(forms) == 0 {
			return idiomChoice{}, false, nil
		}
		// A Named entity is never an Idiom (CONTEXT.md, ADR 0148); a run
		// without entities keeps the match unchanged.
		if matchedTokensInsideNamedEntity(sentence.Sentence.Entities, matched) {
			return idiomChoice{}, false, nil
		}
		text := strings.TrimSpace(sentence.Sentence.Text)
		quality := sentencequality.ScoreSentenceQuality(r.language, sentence.Sentence.Tokens[matched[0]].Surface, sentence.BookStartOffset, sentence.Sentence)
		if !quality.Accepted {
			return idiomChoice{}, false, nil
		}
		ref.TokenOrdinal = int64(matched[0])
		return idiomChoice{sentenceRef: ref, sentence: text, matched: matched, forms: forms, quality: quality, senses: candidate.Entry.Senses, pin: entryPin(candidate.Entry), headword: candidate.Entry.Headword, offset: sentence.BookStartOffset, form: idiomFormOf(sentence.Sentence.Tokens, matched)}, true, nil
	}
	return idiomChoice{}, false, nil
}

// matchedTokensInsideNamedEntity reports whether any matched word lies inside a
// Named entity of the sentence. Such a match is a name, never an Idiom
// (CONTEXT.md, ADR 0148); a sentence with no entities has no such span.
func matchedTokensInsideNamedEntity(entities []analyzer.NamedEntity, ordinals []int) bool {
	for _, ordinal := range ordinals {
		if insideNamedEntity(entities, int64(ordinal)) {
			return true
		}
	}
	return false
}

// matchedForms are the surface forms of the matched tokens, in sentence order,
// with the ordinals they stand at. A token the sentence does not have is
// skipped.
func matchedForms(tokens []analyzer.Token, ordinals []int) ([]string, []int) {
	forms := make([]string, 0, len(ordinals))
	kept := make([]int, 0, len(ordinals))
	for _, ordinal := range ordinals {
		if ordinal < 0 || ordinal >= len(tokens) {
			continue
		}
		if form := textmatch.CleanLexicalSurface(tokens[ordinal].Surface); form != "" {
			forms, kept = append(forms, form), append(kept, ordinal)
		}
	}
	return forms, kept
}

// entryPin names the dictionary revision an entry's senses come from.
func entryPin(entry idiom.Entry) string {
	if pin := strings.Trim(entry.Source+"/"+entry.Version, "/"); pin != "" {
		return pin
	}
	return "idiom-entry"
}

// betterIdiomChoice orders by descending GDEX score, descending quality
// score, then source position.
func betterIdiomChoice(a, b idiomChoice) bool {
	switch {
	case a.quality.GDEXScore != b.quality.GDEXScore:
		return a.quality.GDEXScore > b.quality.GDEXScore
	case a.quality.Score != b.quality.Score:
		return a.quality.Score > b.quality.Score
	case a.offset != b.offset:
		return a.offset < b.offset
	default:
		return a.sentenceRef.SentenceOrdinal < b.sentenceRef.SentenceOrdinal
	}
}
