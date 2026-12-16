package study

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/riverqueue/river"
)

const (
	// notConfiguredDelay is how long a job waits when no provider is
	// configured. A missing provider is never an omission.
	notConfiguredDelay = 10 * time.Minute
)

// MaterialStore is what the worker needs from the store: the reads that
// prepare material, what its sentence preference reads, and the writes that
// settle it. *persistence.PostgresStore and the fixtures store satisfy it.
type MaterialStore interface {
	materialPreparationStore
	materialPreferenceStore
	materialSettlementStore
}

// materialPreparationStore is what preparing a material record reads: the
// record, the concordance and sentences the search scores, the reading it is
// gated on, the occurrences that resolve to the word, and the Primer source,
// refresh pin, retired occurrences, lemma mismatches, held state and Idiom
// sentences that shape the choice.
type materialPreparationStore interface {
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	sentenceReader
	materialEvidenceReader
	// StudyPrimerSource is the Book a Primer word's sentence comes from and
	// where its upcoming text starts, so Primer material is prepared from the
	// soonest upcoming occurrence there (ADR 0178 §6).
	StudyPrimerSource(ctx context.Context, owner, language string) (domain.StudyPrimerSource, error)
	// GetStudyPinnedOccurrence returns the occurrence a refresh was pinned to,
	// in the Book's current analysis, with its sentence (ADR 0154). It is how a
	// refresh is prepared from the same token instead of choosing a new
	// Representative sentence.
	GetStudyPinnedOccurrence(ctx context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.ConcordanceResultOccurrence, error)
	// ListRetiredStudyOccurrencesOfWord names the occurrences the learner
	// reported as an unsuitable context for the word (ADR 0135 §3). They are
	// never chosen again, whatever Analysis run they are now in.
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	ListStudyLemmaMismatches(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	// StudyItemHeld reads now whether the item is held by an open Wrong-word
	// report or a discard (ADR 0146 §5), so a refresh queued before the hold
	// asks no provider.
	StudyItemHeld(ctx context.Context, owner string, identity domain.StudyItem) (bool, error)
	idiomSentenceStore
}

// materialPreferenceStore is what a word's sentence search prefers by: the Book
// that earned its reading tier and what the learner's reading gave its
// Encounters.
type materialPreferenceStore interface {
	tierBookReader
	materialEncounterStore
}

// materialEncounterStore is the learner's reading history the met scan reads.
type materialEncounterStore interface {
	// LemmaEncounters reads what the learner's reading gave every identity of a
	// word's lemma lookup, so its Representative sentence prefers a sentence the
	// learner has met (#3270). The search reads it once and hands it to every
	// concordance page it reads (#3441).
	LemmaEncounters(ctx context.Context, owner, language, term string, upos domain.UPOS) (map[domain.LookupIdentity]domain.EncounterStats, error)
	// IdentityEncounters reads what the learner's reading gave one word. The
	// met scan reads it only for a word stored under a spelling the lemma
	// lookup canonicalizes differently, whose own Encounters the lookup's
	// reading does not hold.
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
}

// materialSettlementStore is what settling a prepared record writes: its
// ready, unpreparable or no-dictionary-entry outcome, a lemma mismatch, the
// seen and reading evidence behind the outcome, and a held refresh's deletion.
type materialSettlementStore interface {
	RecordStudyMaterialReady(ctx context.Context, owner, id string, content domain.StudyMaterialReadyContent) error
	RecordStudyMaterialUnpreparable(ctx context.Context, owner, id, reason string) error
	// RecordStudyMaterialNoDictionaryEntry records the no-dictionary-entry
	// omission with the dictionary pin it was made against, so the word is tried
	// again when the pin changes and not before.
	RecordStudyMaterialNoDictionaryEntry(ctx context.Context, owner, id, pin string) error
	// RecordStudyLemmaMismatch records that the provider answered
	// lemma_mismatch for the word on the occurrence, so the sentence is never
	// sent for the word again while its run is current (issue #2723).
	RecordStudyLemmaMismatch(ctx context.Context, owner string, identity domain.StudyItem, occurrence domain.StudyOccurrenceRef) error
	DeleteStudyRefresh(ctx context.Context, owner, id string) error
	seenEvidenceWriteStore
	readingEvidenceWriteStore
}

// tierBookReader names the Book that earned an item's reading tier (spec
// #3261).
type tierBookReader interface {
	// StudyTierBook is the Current reading for tier 1, the tier-2 Book whose
	// upcoming text placed the item, or "" when its tier has no Book preference.
	StudyTierBook(ctx context.Context, owner string, item domain.StudyItem) (string, error)
}

// materialOccurrenceStore reads the occurrences that resolve to a word's
// identity under current evidence, which an attempt records when it is found
// unpreparable.
type materialOccurrenceStore interface {
	ListStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
}

// materialEvidenceReader is the evidence a preparation attempt reads: the
// reading state it is gated on, and the occurrences that resolve to the word.
type materialEvidenceReader interface {
	readingEvidenceReader
	materialOccurrenceStore
}

// seenEvidenceWriteStore records what an attempt saw when a word is found
// unpreparable, so it is not tried again on the same evidence.
type seenEvidenceWriteStore interface {
	SetStudyMaterialEvidence(ctx context.Context, owner, id, evidence string) error
}

// readingEvidenceWriteStore records the reading evidence an attempt was made
// against when an item waits for text outside Read text, so planning skips it
// while the evidence is unchanged (spec #3261, issue #3314).
type readingEvidenceWriteStore interface {
	SetStudyMaterialReadingEvidence(ctx context.Context, owner, id, evidence string) error
}

// idiomSentenceStore finds an Idiom's candidate sentences.
type idiomSentenceStore interface {
	// ListStudyIdiomSentenceRefs names, in order, the sentences that contain
	// every word of an Idiom headword; LoadStudyIdiomSentences reads a batch of
	// them with their effective tokens (ADR 0137).
	ListStudyIdiomSentenceRefs(ctx context.Context, owner, language, headword string, words []string) ([]persistence.StudyIdiomSentenceRef, error)
	LoadStudyIdiomSentences(ctx context.Context, owner string, refs []persistence.StudyIdiomSentenceRef) ([]persistence.StudyIdiomSentence, error)
}

// Enricher is the per-word enrichment entry point: a contextual Gloss for a
// modern language, the evidence-assisted pass for a source-evidence language.
type Enricher interface {
	EnrichExternalContextual(ctx context.Context, candidate enrichment.Candidate) (enrichment.ContextualMeaning, error)
	EnrichEvidenceAssistedPass(ctx context.Context, candidate enrichment.Candidate, passageContext string) (enrichment.EvidenceAssistedMeaning, error)
	// EnrichIdiomCard is the Idiom's request under the idiom-card contract.
	EnrichIdiomCard(ctx context.Context, card enrichment.IdiomCard) (enrichment.ContextualMeaning, error)
}

// MaterialWorker prepares one word's Study material per River invocation. Its
// dependencies are optional so worker registration tests can validate the job
// type without a database or provider.
type MaterialWorker struct {
	river.WorkerDefaults[PrepareMaterialArgs]
	// Store is what preparing material reads.
	Store materialPreparationStore
	// Prefer is what the sentence search prefers a sentence by.
	Prefer materialPreferenceStore
	// Settle is what settling a prepared record writes.
	Settle   materialSettlementStore
	Enricher Enricher
	// Evidence is what a source-evidence language's material needs besides the
	// provider: its dictionary, its passage translations and the pass payload
	// gate. Without it such a word waits; a modern-language word never uses it.
	Evidence *SourceEvidence
	// Idioms makes a word's sentence prefer one where the word is not part of
	// an Idiom candidate; nil leaves the choice unchanged (ADR 0137 §3).
	Idioms *IdiomAvoidance
	// Dictionary supplies a modern-language word's candidate senses for its
	// contextual Gloss request (ADR 0173). Nil sends the request without them.
	Dictionary enrichment.LexicalProvider
}

// AddMaterialWorker registers the workers that prepare Study material: one for
// an ordinary word's or Idiom's material and one for a Primer word's. evidence
// is nil when no source-evidence language can be prepared, idioms is nil when
// no language's idiom switch is on, and dictionary is nil when none is
// configured.
func AddMaterialWorker(workers *river.Workers, store MaterialStore, enricher Enricher, evidence *SourceEvidence, idioms *IdiomAvoidance, dictionary enrichment.LexicalProvider) {
	material := &MaterialWorker{Store: store, Prefer: store, Settle: store, Enricher: enricher, Evidence: evidence, Idioms: idioms, Dictionary: dictionary}
	river.AddWorker(workers, material)
	river.AddWorker(workers, &PrimerMaterialWorker{Material: material})
}

// PreparePrimerMaterialArgs identifies one pending Study material record a
// Primer lane prepared. Its own River kind is how the worker knows to lift the
// Read-text restriction (ADR 0178 §6); it carries no source text.
type PreparePrimerMaterialArgs struct {
	OwnerID    string `json:"owner_id"`
	MaterialID string `json:"material_id" river:"unique"`
}

// Kind names the job for River.
func (PreparePrimerMaterialArgs) Kind() string { return "study_prepare_primer_material" }

// materialLane is which lane a preparation job came from. The lanes share one
// material record and one worker, but choose a word's sentence differently: a
// Primer word's sentence may come from outside Read text (ADR 0178 §6).
type materialLane int

const (
	laneNewWord materialLane = iota
	lanePrimer
)

// PrimerMaterialWorker prepares material for a Primer word. It shares the
// MaterialWorker's store, enricher and sentence gate, and lifts the Read-text
// restriction only here.
type PrimerMaterialWorker struct {
	river.WorkerDefaults[PreparePrimerMaterialArgs]
	Material *MaterialWorker
}

// Work prepares a Primer word's record from the soonest passing upcoming
// occurrence in the language's Primer source Book.
func (w *PrimerMaterialWorker) Work(ctx context.Context, job *river.Job[PreparePrimerMaterialArgs]) error {
	if job == nil || w.Material == nil {
		return errors.New("study: Primer material worker is not configured")
	}
	return w.Material.work(ctx, job.Args.OwnerID, job.Args.MaterialID, lanePrimer)
}

// Work prepares the record's sentence, Gloss and translation. A word with no
// usable sentence, or whose meaning cannot be defended, is recorded as
// unpreparable with its reason. A missing provider or a provider failure is
// never recorded: the job waits or fails and River retries it.
func (w *MaterialWorker) Work(ctx context.Context, job *river.Job[PrepareMaterialArgs]) error {
	if job == nil {
		return errors.New("study: material worker is not configured")
	}
	return w.work(ctx, job.Args.OwnerID, job.Args.MaterialID, laneNewWord)
}

// work prepares one record in its lane. A missing provider or store is never
// recorded: the job waits or fails and River retries it.
func (w *MaterialWorker) work(ctx context.Context, owner, id string, lane materialLane) error {
	if w.Store == nil || w.Prefer == nil || w.Settle == nil || w.Enricher == nil {
		return errors.New("study: material worker is not configured")
	}
	material, ok, err := w.materialToPrepare(ctx, owner, id)
	if !ok || err != nil {
		return err
	}
	if material.IsIdiom() {
		return w.workIdiom(ctx, owner, material)
	}
	if policy := cardpolicy.For(material.Language); policy.SourceEvidence {
		return w.workSourceEvidence(ctx, owner, material, policy)
	}
	return w.workWord(ctx, owner, material, lane)
}

// maxMismatchAttempts bounds the provider calls one word's preparation makes
// when the provider keeps answering lemma_mismatch (issue #2723). Once it is
// reached the word is unpreparable on this evidence; the mismatches are kept,
// so the next attempt after the evidence changes starts past them.
const maxMismatchAttempts = 3

// workWord prepares a word in a modern language. When the provider answers
// lemma_mismatch (the sentence uses a different lexeme), the answer is recorded
// and the word's next sentence is tried, in the same order, up to
// maxMismatchAttempts provider calls (issue #2723). A sentence already
// answered lemma_mismatch for the word in its current run is never sent again.
// Every other unresolved answer makes the word unpreparable at once.
func (w *MaterialWorker) workWord(ctx context.Context, owner string, material domain.StudyMaterial, lane materialLane) error {
	rejected, err := w.Store.ListStudyLemmaMismatches(ctx, owner, material.StudyItem)
	if err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		result, err := w.prepareWordFrom(ctx, owner, material, rejected, lane)
		if err != nil || !result.mismatched {
			return err
		}
		rejected = append(rejected, result.occurrence)
		// A refresh never looks past its pinned occurrence.
		if material.IsRefresh() || attempt >= maxMismatchAttempts {
			return w.unpreparableFor(ctx, owner, material, result.pinned, domain.StudyOmissionMeaning, "")
		}
	}
}

// wordAttempt is the outcome of one provider call for a word: settled, or a
// lemma_mismatch on occurrence that preparation moves past.
type wordAttempt struct {
	mismatched bool
	occurrence domain.StudyOccurrenceRef
	// pinned is a refresh's pinned occurrence, for its failure fingerprint;
	// it is empty for ordinary material.
	pinned domain.ConcordanceResultOccurrence
}

// prepareWordFrom prepares the word from its best sentence that the provider
// has not rejected. It settles the record (ready, unpreparable or waiting)
// unless the provider answers lemma_mismatch, which it records and returns.
func (w *MaterialWorker) prepareWordFrom(ctx context.Context, owner string, material domain.StudyMaterial, rejected []domain.StudyOccurrenceRef, lane materialLane) (wordAttempt, error) {
	evidence, seen, outcome, reading, err := w.sentenceFor(ctx, owner, material, rejected, lane)
	switch {
	case err != nil:
		return wordAttempt{}, err
	case outcome == sentenceAwaitingRead:
		// Every passing sentence lies outside Read text: the word waits for the
		// reading evidence to change, and is not recorded unpreparable (spec
		// #3261, #3349). The evidence the search used is recorded, so later
		// plans skip it until it changes (#3314).
		return wordAttempt{}, w.recordReadingEvidence(ctx, owner, material, reading)
	case outcome == sentencePrimerUnavailable:
		// A Primer word with no passing upcoming sentence is simply not primed:
		// the search recorded the Primer source it was tried against, so it
		// takes no Primer place and is not scanned again until the reading
		// moves. It is not recorded unpreparable (ADR 0178 §6).
		return wordAttempt{}, nil
	case outcome == sentenceUnavailable:
		return wordAttempt{}, w.unpreparableFor(ctx, owner, material, seen, exhaustedReason(rejected), "")
	}
	meaning, err := w.Enricher.EnrichExternalContextual(ctx, enrichment.Candidate{
		Language: material.Language, CanonicalLemma: material.CanonicalLemma, UPOS: material.UPOS,
		TargetWord:      evidence.target,
		ExampleSentence: evidence.sentence,
		CandidateSenses: w.modernCandidateSenses(ctx, material, evidence),
	})
	switch {
	case errors.Is(err, enrichment.ErrExternalNotConfigured):
		return wordAttempt{}, river.JobSnooze(notConfiguredDelay)
	case err != nil:
		return wordAttempt{}, err
	case meaning.Resolved() && strings.TrimSpace(meaning.SentenceTranslation) != "":
		return wordAttempt{}, w.recordReady(ctx, owner, material.ID, evidence, meaning)
	case meaning.UnresolvedKind != enrichment.ContextualGlossUnresolvedLemmaMismatch:
		return wordAttempt{}, w.unpreparableFor(ctx, owner, material, seen, domain.StudyOmissionMeaning, "")
	}
	ref := evidence.occurrence.StudyRef()
	if err := w.Settle.RecordStudyLemmaMismatch(ctx, owner, material.StudyItem, ref); err != nil {
		return wordAttempt{}, err
	}
	return wordAttempt{mismatched: true, occurrence: ref, pinned: seen}, nil
}

// excludedOccurrences are the sentences a word's preparation never uses: those
// the learner retired as its context, and those the provider rejected for it
// (issue #2723). Both match by run and sentence.
func excludedOccurrences(retired, rejected []domain.StudyOccurrenceRef) []domain.StudyOccurrenceRef {
	return append(slices.Clip(retired), rejected...)
}

// exhaustedReason is why a word with no sentence left is unpreparable. Once the
// provider has rejected a sentence of the word in current evidence (the store
// lists no rejection from a replaced run), running out of sentences is the
// meaning omission a single rejection always was.
func exhaustedReason(rejected []domain.StudyOccurrenceRef) string {
	if len(rejected) > 0 {
		return domain.StudyOmissionMeaning
	}
	return domain.StudyOmissionSentenceQuality
}

// recordReady stores the material prepared from the chosen sentence.
func (w *MaterialWorker) recordReady(ctx context.Context, owner, id string, evidence sentenceChoice, meaning enrichment.ContextualMeaning) error {
	return w.Settle.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: evidence.occurrence.BookID, AnalysisRunID: evidence.occurrence.AnalysisRunID, CorpusID: evidence.occurrence.CorpusID,
		SentenceOrdinal: evidence.occurrence.SentenceOrdinal, TokenOrdinal: evidence.occurrence.TokenOrdinal,
		Sentence: evidence.sentence, TargetWord: evidence.target,
		Gloss: meaning.Gloss, SentenceTranslation: meaning.SentenceTranslation,
		SentenceTranslationTargets: meaning.SentenceTranslationTargets,
		MatchedTokenOrdinals:       evidence.marks,
	})
}

// materialToPrepare reads the job's record and reports whether it still needs
// preparing: a missing or settled record needs nothing, and a refresh of a word
// held since it was reserved is discarded instead.
func (w *MaterialWorker) materialToPrepare(ctx context.Context, owner, id string) (domain.StudyMaterial, bool, error) {
	material, err := w.Store.GetStudyMaterial(ctx, owner, id)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.StudyMaterial{}, false, nil
	}
	if err != nil {
		return domain.StudyMaterial{}, false, err
	}
	if material.State != domain.StudyMaterialPending {
		return domain.StudyMaterial{}, false, nil
	}
	discarded, err := w.discardHeldRefresh(ctx, owner, material)
	if discarded || err != nil {
		return domain.StudyMaterial{}, false, err
	}
	return material, true, nil
}

// discardHeldRefresh discards a refresh whose word became held after it was
// reserved (issue #3390): a held word's material is left as the report or
// discard found it, and no provider is asked for it. The earlier material stays
// current; once the hold ends, the next plan starts the refresh again if the
// sentence still differs. Ordinary material is never discarded here.
func (w *MaterialWorker) discardHeldRefresh(ctx context.Context, owner string, material domain.StudyMaterial) (bool, error) {
	if !material.IsRefresh() {
		return false, nil
	}
	held, err := w.Store.StudyItemHeld(ctx, owner, material.StudyItem)
	if err != nil || !held {
		return false, err
	}
	if err := w.Settle.DeleteStudyRefresh(ctx, owner, material.ID); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return false, err
	}
	return true, nil
}

// sentenceFor finds the sentence a word's material is prepared from: the
// Representative sentence for ordinary material, or the occurrence a refresh
// was pinned to for a refresh (ADR 0154). seen is that occurrence when the
// refresh was found, for the failure fingerprint. reading is the evidence the
// search decided against, so a waiting item records exactly that, never a state
// read after the fact. A refresh keeps its pinned occurrence and needs none.
func (w *MaterialWorker) sentenceFor(ctx context.Context, owner string, material domain.StudyMaterial, rejected []domain.StudyOccurrenceRef, lane materialLane) (sentenceChoice, domain.ConcordanceResultOccurrence, sentenceOutcome, readingEvidence, error) {
	if material.IsRefresh() {
		choice, seen, found, err := w.pinnedSentence(ctx, owner, material, rejected)
		if err != nil {
			return sentenceChoice{}, seen, sentenceUnavailable, readingEvidence{}, err
		}
		if found {
			return choice, seen, sentenceFound, readingEvidence{}, nil
		}
		return sentenceChoice{}, seen, sentenceUnavailable, readingEvidence{}, nil
	}
	if lane == lanePrimer {
		choice, found, err := w.primerSentence(ctx, owner, material, rejected)
		if err != nil {
			return sentenceChoice{}, domain.ConcordanceResultOccurrence{}, sentencePrimerUnavailable, readingEvidence{}, err
		}
		if found {
			return choice, domain.ConcordanceResultOccurrence{}, sentenceFound, readingEvidence{}, nil
		}
		return sentenceChoice{}, domain.ConcordanceResultOccurrence{}, sentencePrimerUnavailable, readingEvidence{}, nil
	}
	reading, err := readReadingEvidence(ctx, w.Store, owner, material.Language)
	if err != nil {
		return sentenceChoice{}, domain.ConcordanceResultOccurrence{}, sentenceUnavailable, readingEvidence{}, err
	}
	choice, outcome, err := w.representativeSentence(ctx, owner, material.StudyItem, reading.readText, rejected)
	return choice, domain.ConcordanceResultOccurrence{}, outcome, reading, err
}

// sentenceOutcome is what searching for a new word's sentence found, which tells
// a word with no passing sentence apart from one whose passing sentences all lie
// in the part of a Started Book the learner has not read yet (spec #3261).
type sentenceOutcome int

const (
	// sentenceFound is an accepted sentence in Read text.
	sentenceFound sentenceOutcome = iota
	// sentenceUnavailable is no sentence that passes the gate.
	sentenceUnavailable
	// sentenceAwaitingRead is every passing sentence lying outside Read text:
	// the word waits for the reading evidence to change instead of being
	// recorded unpreparable.
	sentenceAwaitingRead
	// sentencePrimerUnavailable is no upcoming occurrence passing the gate in
	// the Primer source Book. A Primer word is then not primed: the search
	// records the source it was tried against, and the lane counts and scans it
	// again only once the reading moves (ADR 0178 §6).
	sentencePrimerUnavailable
)

// pinnedSentence prepares a refresh from the occurrence it was pinned to, now
// in its new sentence. It applies the same quality gate, named-entity veto,
// speaker-label restrictions, retired-sentence rule and lexical identity as a
// Representative sentence, but never looks for another occurrence. A sentence
// the provider rejected for the word (rejected) is not sent again.
func (w *MaterialWorker) pinnedSentence(ctx context.Context, owner string, material domain.StudyMaterial, rejected []domain.StudyOccurrenceRef) (sentenceChoice, domain.ConcordanceResultOccurrence, bool, error) {
	occurrence, err := w.Store.GetStudyPinnedOccurrence(ctx, owner, material.Language, material.Source())
	if errors.Is(err, domain.ErrNotFound) {
		return sentenceChoice{}, domain.ConcordanceResultOccurrence{}, false, nil
	}
	if err != nil {
		return sentenceChoice{}, domain.ConcordanceResultOccurrence{}, false, err
	}
	if occurrence.Excluded || occurrence.StudyUnavailable || occurrence.SpeakerLabel ||
		!domain.StudyOccurrenceIdentifies(material.StudyItem, occurrence.Excluded, occurrence.EffectiveLemma, occurrence.UPOS) {
		return sentenceChoice{}, occurrence, false, nil
	}
	retired, err := w.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, material.StudyItem)
	if err != nil {
		return sentenceChoice{}, occurrence, false, err
	}
	if domain.RetiredStudyOccurrence(excludedOccurrences(retired, rejected), occurrence.StudyRef()) {
		return sentenceChoice{}, occurrence, false, nil
	}
	sentences, err := w.Store.ListCorpusSentences(ctx, owner, occurrence.CorpusID, []int64{occurrence.SentenceOrdinal})
	if err != nil {
		return sentenceChoice{}, occurrence, false, err
	}
	sentence, ok := sentences[occurrence.SentenceOrdinal]
	if !ok || effectiveDiscriminator(occurrence, sentence) != material.LexicalDiscriminator {
		return sentenceChoice{}, occurrence, false, nil
	}
	if targetInsideNamedEntity(sentence, occurrence) {
		return sentenceChoice{}, occurrence, false, nil
	}
	quality := sentencequality.ScoreSentenceQuality(material.Language, occurrence.Surface, occurrence.BookStartOffset, sentence)
	if !quality.Accepted {
		return sentenceChoice{}, occurrence, false, nil
	}
	return sentenceChoice{
		occurrence: occurrence, sentence: strings.TrimSpace(occurrence.SentenceText), target: occurrence.Surface,
		quality: quality, form: studyContextFormOf(sentence.Tokens, occurrence.TokenOrdinal), marks: componentMarks(material.StudyItem, sentence.Tokens, sentence.MultiwordTokens, occurrence.TokenOrdinal), citations: sentence.Citations,
	}, occurrence, true, nil
}

// unpreparableFor records a failed preparation. A refresh remembers the pinned
// occurrence it saw, so planning does not try it again on the same evidence; a
// new-word omission records the word's whole occurrence list.
func (w *MaterialWorker) unpreparableFor(ctx context.Context, owner string, material domain.StudyMaterial, seen domain.ConcordanceResultOccurrence, reason, pin string) error {
	if !material.IsRefresh() {
		if reason == domain.StudyOmissionNoDictionaryEntry {
			return w.unpreparableNoDictionaryEntry(ctx, owner, material.ID, material.StudyItem, pin)
		}
		return w.unpreparable(ctx, owner, material.ID, material.StudyItem, reason)
	}
	evidence := material.Source()
	if seen.BookID != "" {
		evidence = seen.StudyRef()
	}
	if err := w.Settle.SetStudyMaterialEvidence(ctx, owner, material.ID, domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{evidence})); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if reason == domain.StudyOmissionNoDictionaryEntry {
		return w.Settle.RecordStudyMaterialNoDictionaryEntry(ctx, owner, material.ID, pin)
	}
	return w.Settle.RecordStudyMaterialUnpreparable(ctx, owner, material.ID, reason)
}

// unpreparable records the occurrences the attempt saw and then the omission.
func (w *MaterialWorker) unpreparable(ctx context.Context, owner, id string, identity domain.StudyItem, reason string) error {
	if err := w.recordSeenEvidence(ctx, owner, id, identity); err != nil {
		return err
	}
	return w.Settle.RecordStudyMaterialUnpreparable(ctx, owner, id, reason)
}

// unpreparableNoDictionaryEntry records the occurrences the attempt saw and then
// the no-dictionary-entry omission with the pin of the dictionary that was asked.
func (w *MaterialWorker) unpreparableNoDictionaryEntry(ctx context.Context, owner, id string, identity domain.StudyItem, pin string) error {
	if err := w.recordSeenEvidence(ctx, owner, id, identity); err != nil {
		return err
	}
	return w.Settle.RecordStudyMaterialNoDictionaryEntry(ctx, owner, id, pin)
}

// recordReadingEvidence remembers the reading evidence a waiting item was tried
// against: every Book's Read text and the language's current analyses at the
// moment the search decided. Planning skips the item while that evidence is
// unchanged (spec #3261, issue #3314).
func (w *MaterialWorker) recordReadingEvidence(ctx context.Context, owner string, material domain.StudyMaterial, evidence readingEvidence) error {
	if err := w.Settle.SetStudyMaterialReadingEvidence(ctx, owner, material.ID, evidence.fingerprint()); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

func (w *MaterialWorker) recordSeenEvidence(ctx context.Context, owner, id string, identity domain.StudyItem) error {
	var seen []domain.StudyOccurrenceRef
	var err error
	if identity.IsIdiom() {
		// An Idiom's evidence is its candidate sentences.
		if w.Idioms != nil && w.Idioms.Index != nil {
			seen, err = idiomEvidence(ctx, w.Store, w.Idioms, owner, identity)
		}
	} else {
		seen, err = w.Store.ListStudyOccurrences(ctx, owner, identity)
	}
	if err != nil {
		return err
	}
	return w.Settle.SetStudyMaterialEvidence(ctx, owner, id, domain.StudyEvidenceFingerprint(seen))
}

// sentenceChoice is the Representative sentence chosen for a word.
type sentenceChoice struct {
	occurrence domain.ConcordanceResultOccurrence
	sentence   string
	target     string
	quality    sentencequality.SentenceQuality
	// form is the form the word takes in the occurrence, for a Study context.
	form domain.StudyContextForm
	// marks are a German separable verb's verb and particles, or an Italian
	// Full lemma's verb and separate clitics, which the card marks together;
	// nil for any other word and for a clitic written on the verb.
	marks []int
	// citations are the cited source sections the sentence touches; they are
	// empty for a modern-language analysis.
	citations []string
	// inIdiom is set when the word's token lies inside an Idiom candidate and
	// the language's idiom switch is on; the sentence then ranks behind any
	// sentence where it does not.
	inIdiom bool
	// metAt is when the learner last met this occurrence while reading, zero
	// when they have not. It places the sentence in the met preference (#3270).
	metAt time.Time
}

// occurrenceKey identifies one assessed occurrence of a word.
type occurrenceKey struct {
	analysisRunID           string
	sentenceOrd, tokenOrdin int64
}

// studyContextFormOf describes the form the token at ordinal takes: its surface, its
// morphological features in a fixed order, and whether a separable particle of
// the verb is split off as its own token.
func studyContextFormOf(tokens []analyzer.Token, ordinal int64) domain.StudyContextForm {
	if ordinal < 0 || ordinal >= int64(len(tokens)) {
		return domain.StudyContextForm{}
	}
	token := tokens[ordinal]
	return domain.NewStudyContextForm(token.Surface, token.Morphology, len(separableParticles(tokens, ordinal)) > 0)
}

// componentMarks are the tokens a card marks for the word at ordinal (ADR 0067
// decision 3, ADR 0186 §7): the observed word plus its components, in sentence
// order. A German separable verb marks its compound:prt particles; an Italian
// Full lemma marks its clitic dependents when they are written as their own
// tokens (*ce l'ho fatta*, *c'entra*). A clitic written on the verb
// (*prendertela*, *farcela*) belongs to the target's Multiword token, which the
// card bolds as one written form already, so it is not a separate mark. A word
// with no component returns nil and keeps its single-span marking.
func componentMarks(identity domain.StudyItem, tokens []analyzer.Token, multiwords []analyzer.MultiwordToken, ordinal int64) []int {
	components := separableParticles(tokens, ordinal)
	if domain.IsItalianFullLemma(identity.Language, identity.CanonicalLemma) {
		components = append(components, cliticComponents(tokens, multiwords, ordinal)...)
	}
	if len(components) == 0 {
		return nil
	}
	components = append(components, int(ordinal))
	sort.Ints(components)
	return components
}

// cliticComponents are the ordinals of an Italian Full lemma's clitic
// dependents: PRON tokens in the expl, obj or iobj relation whose head is the
// verb at ordinal, in sentence order. A clitic inside the target's Multiword
// token is part of the written form the card bolds as a whole and is not a
// separate component; a clitic written as its own token, before the verb or
// apart from it, is. A stressed pronoun in an oblique relation is not a clitic
// of the expression.
func cliticComponents(tokens []analyzer.Token, multiwords []analyzer.MultiwordToken, ordinal int64) []int {
	var clitics []int
	for index, other := range tokens {
		if int64(index) == ordinal || int64(other.Head) != ordinal || other.UPOS != domain.UPOSPronoun {
			continue
		}
		// The producer's clitic read accepts obj, iobj and any expl subtype
		// (expl:pv included), so a component it recovered is marked here.
		switch {
		case other.Dependency == "obj", other.Dependency == "iobj",
			strings.HasPrefix(other.Dependency, "expl"):
			if sentencequality.WrittenFormOf(multiwords, int64(index)) == "" {
				clitics = append(clitics, index)
			}
		}
	}
	return clitics
}

// separableParticles are the ordinals of the compound:prt tokens headed by the
// token at ordinal.
func separableParticles(tokens []analyzer.Token, ordinal int64) []int {
	var particles []int
	for index, other := range tokens {
		if other.Dependency == domain.SeparablePrefixDependency && int64(other.Head) == ordinal && int64(index) != ordinal {
			particles = append(particles, index)
		}
	}
	return particles
}

// primerSentence chooses a Primer word's sentence: the soonest upcoming
// occurrence in the language's Primer source Book that passes the
// sentence-quality gate, in reading order, preferring one outside every Idiom
// candidate (ADR 0178 §6). The Read-text restriction is lifted only here: the
// Book's text from the start of its upcoming text may supply the sentence,
// because a Primer card never shows it. A sentence the provider rejected for the
// word is skipped as a retired one is. It reports false when no upcoming
// occurrence passes, so the word is simply not primed.
func (w *MaterialWorker) primerSentence(ctx context.Context, owner string, material domain.StudyMaterial, rejected []domain.StudyOccurrenceRef) (sentenceChoice, bool, error) {
	source, err := w.Store.StudyPrimerSource(ctx, owner, material.Language)
	if err != nil || source.BookID == "" {
		return sentenceChoice{}, false, err
	}
	retired, err := w.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, material.StudyItem)
	if err != nil {
		return sentenceChoice{}, false, err
	}
	retired = excludedOccurrences(retired, rejected)
	// The source Book's upcoming text is the whole of its Read text for this
	// one search: an occurrence before the start or in another Book is skipped
	// as outside Read text.
	read := readText{{BookID: source.BookID, Ranges: []domain.StudyReadRange{{Start: source.StartOffset, End: domain.StudyReadToEnd}}}}
	reader := w.Idioms.reader(material.Language)
	var soonest, soonestOutside *sentenceChoice
	for page := 1; ; page++ {
		choices, inSource, hasNext, err := w.primerPageChoices(ctx, owner, material, source, retired, reader, read, page)
		if err != nil {
			return sentenceChoice{}, false, err
		}
		soonest, soonestOutside = primerSoonest(choices, soonest, soonestOutside)
		// The concordance lists the priority Book first and in reading order, so
		// once its occurrences end there is nothing sooner left to read.
		if soonestOutside != nil || !inSource || !hasNext {
			break
		}
	}
	if soonestOutside != nil {
		return *soonestOutside, true, nil
	}
	if soonest != nil {
		return *soonest, true, nil
	}
	// Keep the word out of the Primer window and off every later scan until the
	// reading moves. It is no outcome: the material stays pending (ADR 0178 §6).
	if err := w.recordPrimerSource(ctx, owner, material, source); err != nil {
		return sentenceChoice{}, false, err
	}
	return sentenceChoice{}, false, nil
}

// recordPrimerSource remembers the Primer source a word's search was tried
// against, so planning counts and scans it again only when that source differs
// (ADR 0178 §6). It records a source marker, not an outcome.
func (w *MaterialWorker) recordPrimerSource(ctx context.Context, owner string, material domain.StudyMaterial, source domain.StudyPrimerSource) error {
	if err := w.Settle.SetStudyMaterialReadingEvidence(ctx, owner, material.ID, domain.StudyPrimerSourceFingerprint(source)); err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	return nil
}

// primerPageChoices reads one page of the word's concordance for the Primer
// source Book and returns its accepted occurrences, whether the page held any
// of the Book's occurrences, and whether another page follows.
func (w *MaterialWorker) primerPageChoices(ctx context.Context, owner string, material domain.StudyMaterial, source domain.StudyPrimerSource, retired []domain.StudyOccurrenceRef, reader *idiomReader, read readText, page int) ([]sentenceChoice, bool, bool, error) {
	result, err := w.Store.ListVocabularyConcordance(ctx, owner, material.Language, domain.ConcordanceLookup{
		Language: material.Language, Term: material.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
		UPOS: material.UPOS, Priority: source.BookID, Page: page, OmitLookupCounts: true,
	})
	if err != nil {
		return nil, false, false, err
	}
	choices, _, err := scoreOccurrences(ctx, w.Store, owner, material.StudyItem, result.Occurrences, retired, reader, read)
	if err != nil {
		return nil, false, false, err
	}
	inSource := false
	for _, occurrence := range result.Occurrences {
		if occurrence.BookID == source.BookID {
			inSource = true
			break
		}
	}
	return choices, inSource, result.HasNext, nil
}

// primerSoonest records the soonest accepted occurrence, and beside it the
// soonest that lies outside every Idiom candidate. The search reads with the
// source Book's upcoming text as its Read text, so every choice is already an
// upcoming occurrence there.
func primerSoonest(choices []sentenceChoice, soonest, soonestOutside *sentenceChoice) (*sentenceChoice, *sentenceChoice) {
	for _, choice := range choices {
		if soonest == nil {
			copied := choice
			soonest = &copied
		}
		if soonestOutside == nil && !choice.inIdiom {
			copied := choice
			soonestOutside = &copied
		}
	}
	return soonest, soonestOutside
}

// representativeSentence chooses the word's Representative sentence from
// current evidence with the existing sentence-quality gate and ranking: a
// sentence the learner has met while reading, the latest Encounter first, then
// the Book that earned its reading tier, and finally the whole Corpus's best
// (ADR 0156, spec #3261). A book preference is only the Book's already-read
// part; an item in a tier with no Book preference, such as tier 3, falls
// straight through to the Corpus. The concordance lists the preferred Book's
// occurrences first and is read page by page until the choice is settled or the
// evidence is exhausted. A met sentence can appear later, so the search reads on
// until every met occurrence has been seen. Sentences outside Read text are
// filtered out before the search decides a page settled, so an eligible read
// sentence later in the concordance is still found (spec #3261, #3349).
// sentenceUnavailable is reported only when every occurrence fails the gate;
// sentenceAwaitingRead when every passing sentence is outside Read text. A
// sentence the provider rejected for the word (rejected, issue #2723) is
// skipped as a retired one is.
func (w *MaterialWorker) representativeSentence(ctx context.Context, owner string, identity domain.StudyItem, read readText, rejected []domain.StudyOccurrenceRef) (sentenceChoice, sentenceOutcome, error) {
	priority, err := w.Prefer.StudyTierBook(ctx, owner, identity)
	if err != nil {
		return sentenceChoice{}, sentenceUnavailable, err
	}
	retired, err := w.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, identity)
	if err != nil {
		return sentenceChoice{}, sentenceUnavailable, err
	}
	retired = excludedOccurrences(retired, rejected)
	met, err := readMetScan(ctx, w.Prefer, owner, identity)
	if err != nil {
		return sentenceChoice{}, sentenceUnavailable, err
	}
	reader := w.Idioms.reader(identity.Language)
	search := newSearch(priority, reader != nil)
	outsideRead, err := w.scanConcordance(ctx, owner, identity, priority, retired, read, reader, search, met)
	if err != nil {
		return sentenceChoice{}, sentenceUnavailable, err
	}
	choice, found, err := search.best()
	if err != nil {
		return sentenceChoice{}, sentenceUnavailable, err
	}
	if found {
		return choice, sentenceFound, nil
	}
	if outsideRead > 0 {
		return sentenceChoice{}, sentenceAwaitingRead, nil
	}
	return sentenceChoice{}, sentenceUnavailable, nil
}

// scanConcordance reads the word's concordance page by page into search until
// the choice is settled and every met occurrence has been seen, or the evidence
// is exhausted. It returns how many gate-passing occurrences lay outside Read
// text.
func (w *MaterialWorker) scanConcordance(ctx context.Context, owner string, identity domain.StudyItem, priority string, retired []domain.StudyOccurrenceRef, read readText, reader *idiomReader, search *search, met metScan) (int, error) {
	lookupPriority := priority
	if lookupPriority == "" {
		lookupPriority = domain.ConcordancePriorityNone
	}
	outsideRead := 0
	for page := 1; ; page++ {
		result, err := w.Store.ListVocabularyConcordance(ctx, owner, identity.Language, domain.ConcordanceLookup{
			Language: identity.Language, Term: identity.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: identity.UPOS, Priority: lookupPriority, Page: page, Encounters: met.encounters, OmitLookupCounts: true,
		})
		if err != nil {
			return 0, err
		}
		choices, skippedOutsideRead, err := w.scoreOccurrences(ctx, owner, identity, result.Occurrences, retired, reader, read)
		if err != nil {
			return 0, err
		}
		outsideRead += skippedOutsideRead
		search.add(result.Occurrences, choices)
		met.see(result.Occurrences)
		if (search.settled() && met.complete()) || !result.HasNext {
			return outsideRead, nil
		}
	}
}

// encounterIdentityOf is the vocabulary identity an Encounter is keyed by.
func encounterIdentityOf(identity domain.StudyItem) domain.LookupIdentity {
	return domain.LookupIdentity{
		Language: identity.Language, CanonicalLemma: identity.CanonicalLemma,
		UPOS: identity.UPOS, LexicalDiscriminator: identity.LexicalDiscriminator,
	}
}

// metScan names the occurrences the learner has met while reading and which of
// them the search has seen, so the search reads on until every met candidate is
// considered (#3270).
type metScan struct {
	// encounters is the whole lemma lookup's reading the keys come from. Every
	// concordance page marks its met occurrences from it, so the scan reads the
	// history once, not once per page (#3441).
	encounters map[domain.LookupIdentity]domain.EncounterStats
	keys       map[domain.EncounterOccurrenceKey]struct{}
	seen       map[domain.EncounterOccurrenceKey]struct{}
}

// readMetScan reads the Encounters of the word's lemma lookup and the met
// occurrences of the word among them. A word stored under a spelling the
// lookup canonicalizes differently (a legacy item) keys its own Encounters
// under that spelling, so they are read for it as before (#3441).
func readMetScan(ctx context.Context, store materialEncounterStore, owner string, identity domain.StudyItem) (metScan, error) {
	encounters, err := store.LemmaEncounters(ctx, owner, identity.Language, identity.CanonicalLemma, identity.UPOS)
	if err != nil {
		return metScan{}, err
	}
	lookup := encounterIdentityOf(identity)
	own := encounters
	// A lemma with no lookup key has already failed LemmaEncounters above.
	if key, keyErr := persistence.LemmaLookupKey(identity.Language, identity.CanonicalLemma); keyErr == nil && key != identity.CanonicalLemma {
		if own, err = store.IdentityEncounters(ctx, owner, []domain.LookupIdentity{lookup}); err != nil {
			return metScan{}, err
		}
	}
	last := own[lookup].OccurrenceLast
	keys := make(map[domain.EncounterOccurrenceKey]struct{}, len(last))
	for key := range last {
		keys[key] = struct{}{}
	}
	return metScan{encounters: encounters, keys: keys, seen: make(map[domain.EncounterOccurrenceKey]struct{}, len(keys))}, nil
}

// see records which of the met occurrences a page held.
func (m metScan) see(occurrences []domain.ConcordanceResultOccurrence) {
	for _, occurrence := range occurrences {
		key := domain.EncounterOccurrenceKey{
			BookID: occurrence.BookID, UnitID: occurrence.UnitID,
			Start: occurrence.UnitStartOffset, End: occurrence.UnitEndOffset,
		}
		if _, ok := m.keys[key]; ok {
			m.seen[key] = struct{}{}
		}
	}
}

// complete reports that every met occurrence has been seen.
func (m metScan) complete() bool { return len(m.seen) == len(m.keys) }

// search is the sentence search of one word. With the idiom switch on it runs
// the Idiom-avoiding search and, beside it, the search as it ran before Idioms,
// which stops reading where it always did and is the fallback when no sentence
// lies outside every Idiom candidate.
type search struct {
	preferred *sentenceSearch
	existing  sentenceSearch
}

func newSearch(priority string, avoidIdioms bool) *search {
	result := &search{existing: sentenceSearch{priority: priority}}
	if avoidIdioms {
		result.preferred = &sentenceSearch{priority: priority, preferOutsideIdiom: true}
	}
	return result
}

func (s *search) add(occurrences []domain.ConcordanceResultOccurrence, choices []sentenceChoice) {
	// The existing search is the fallback when no sentence lies outside every
	// Idiom candidate, and it stops reading where it always did. A page that
	// shows a met occurrence is still read, since a met sentence can lie beyond
	// that early stop (#3270). Once it has settled, only the page's met
	// sentences join it, so a met sentence the gate rejects leaves today's
	// choice as it was.
	switch {
	case !s.existing.settled():
		s.existing.add(occurrences, choices)
	case showsMetOccurrence(occurrences):
		s.existing.add(occurrences, metChoices(choices))
	}
	if s.preferred != nil {
		s.preferred.add(occurrences, choices)
	}
}

// metChoices keeps the choices whose occurrence the learner has met.
func metChoices(choices []sentenceChoice) []sentenceChoice {
	kept := make([]sentenceChoice, 0, len(choices))
	for _, choice := range choices {
		if !choice.metAt.IsZero() {
			kept = append(kept, choice)
		}
	}
	return kept
}

// showsMetOccurrence reports whether the page holds an occurrence the learner
// met while reading.
func showsMetOccurrence(occurrences []domain.ConcordanceResultOccurrence) bool {
	for _, occurrence := range occurrences {
		if !occurrence.LastMet.IsZero() {
			return true
		}
	}
	return false
}

func (s *search) settled() bool {
	return s.existing.settled() && (s.preferred == nil || s.preferred.settled())
}

func (s *search) best() (sentenceChoice, bool, error) {
	if s.preferred != nil {
		if choice, found, err := s.preferred.best(); found || err != nil {
			return choice, found, err
		}
	}
	return s.existing.best()
}

// sentenceSearch collects accepted sentences page by page: a sentence the
// learner has met while reading, the priority Book's (the Book that earned the
// item's reading tier), and the Corpus's.
type sentenceSearch struct {
	priority          string
	met               []sentenceChoice
	inBook, elsewhere []sentenceChoice
	pastBook          bool
	// preferOutsideIdiom limits the search to sentences where the word is
	// outside every Idiom candidate (ADR 0137 §3).
	preferOutsideIdiom bool
}

// sentencePreference is one step of the introducing-sentence preference: its
// candidates and how they are ranked among themselves. Steps are tried in
// order, so a later step is reached only when every earlier one has no passing
// sentence.
type sentencePreference struct {
	candidates []sentenceChoice
	choose     func([]sentenceChoice) (sentenceChoice, bool)
}

// outsideIdiom counts the choices outside every Idiom candidate.
func outsideIdiom(choices []sentenceChoice) []sentenceChoice {
	kept := make([]sentenceChoice, 0, len(choices))
	for _, choice := range choices {
		if !choice.inIdiom {
			kept = append(kept, choice)
		}
	}
	return kept
}

func (s *sentenceSearch) inPriorityBook(occurrence domain.ConcordanceResultOccurrence) bool {
	return s.priority != "" && occurrence.BookID == s.priority
}

func (s *sentenceSearch) add(occurrences []domain.ConcordanceResultOccurrence, choices []sentenceChoice) {
	for _, choice := range choices {
		switch {
		case !choice.metAt.IsZero():
			s.met = append(s.met, choice)
		case s.inPriorityBook(choice.occurrence):
			s.inBook = append(s.inBook, choice)
		default:
			s.elsewhere = append(s.elsewhere, choice)
		}
	}
	for _, occurrence := range occurrences {
		s.pastBook = s.pastBook || !s.inPriorityBook(occurrence)
	}
}

// settled reports that one more page cannot change the choice. A met sentence
// settles it (#3270). Otherwise the concordance lists the priority Book's
// occurrences first, so once it has moved past them an accepted sentence in it
// settles the choice; with no priority Book the first page with an accepted
// sentence settles it, as it always has.
func (s *sentenceSearch) settled() bool {
	met, inBook, elsewhere := s.met, s.inBook, s.elsewhere
	if s.preferOutsideIdiom {
		met, inBook, elsewhere = outsideIdiom(met), outsideIdiom(inBook), outsideIdiom(elsewhere)
	}
	return len(met) > 0 || (len(inBook) > 0 && s.pastBook) || (s.priority == "" && len(elsewhere) > 0)
}

// preferences are the search's steps in order: a sentence the learner has met
// while reading, the latest Encounter first (#3270); then the priority Book's;
// then the Corpus's.
func (s *sentenceSearch) preferences() []sentencePreference {
	return []sentencePreference{
		{candidates: s.met, choose: latestMetChoice},
		{candidates: s.inBook, choose: bestChoice},
		{candidates: s.elsewhere, choose: bestChoice},
	}
}

// best returns the first preference step that has a passing sentence.
func (s *sentenceSearch) best() (sentenceChoice, bool, error) {
	for _, preference := range s.preferences() {
		candidates := preference.candidates
		if s.preferOutsideIdiom {
			// Only a sentence outside every Idiom candidate; the caller falls
			// back to the existing search.
			candidates = outsideIdiom(candidates)
		}
		if best, ok := preference.choose(candidates); ok {
			return best, true, nil
		}
	}
	return sentenceChoice{}, false, nil
}

// scoreOccurrences keeps the occurrences of the word's full identity whose
// sentence the gate accepts. An occurrence belongs to the identity only when
// its effective lexical discriminator matches: a corrected occurrence carries
// none, and any other carries its token's. A retired occurrence is skipped.
// An occurrence outside Read text is skipped too, and counted as skippedOutsideRead
// so the caller can tell a word waiting for the reading evidence to change from
// one with no passing sentence (spec #3261, #3349).
func (w *MaterialWorker) scoreOccurrences(ctx context.Context, owner string, identity domain.StudyItem, occurrences []domain.ConcordanceResultOccurrence, retired []domain.StudyOccurrenceRef, reader *idiomReader, read readText) ([]sentenceChoice, int, error) {
	return scoreOccurrences(ctx, w.Store, owner, identity, occurrences, retired, reader, read)
}

// sentenceReader is what scoring occurrences needs of the store.
type sentenceReader interface {
	ListCorpusSentences(ctx context.Context, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error)
	// ListStudyEffectiveTokens are the sentences' tokens with Lemma corrections
	// and Occurrence exclusions applied, which Idiom matching reads.
	ListStudyEffectiveTokens(ctx context.Context, owner, book, run, corpus string, ordinals []int64) (map[int64][]analyzer.Token, error)
}

// occurrenceScanStore is what scanning a word's other occurrences needs: the
// concordance pages and the sentences the quality gate reads.
type occurrenceScanStore interface {
	ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (domain.ConcordanceResult, error)
	sentenceReader
}

// otherScoredOccurrences reads the word's concordance page by page and keeps
// the occurrences the sentence-quality gate accepts, leaving out the
// occurrences already assessed, the word's own introducing sentence, wherever
// else the library repeats that text, and every sentence outside Read text.
// complete reports whether the read reached the end of the concordance;
// skippedOutsideRead counts the passing occurrences left outside Read text.
func otherScoredOccurrences(ctx context.Context, store occurrenceScanStore, owner string, word domain.StudyProgress, material domain.StudyMaterial, assessed map[occurrenceKey]bool, retired []domain.StudyOccurrenceRef, reader *idiomReader, read readText, maxPages int) (kept []sentenceChoice, complete bool, skippedOutsideRead int, err error) {
	introducing := strings.TrimSpace(material.Sentence)
	for page := 1; page <= maxPages; page++ {
		result, err := store.ListVocabularyConcordance(ctx, owner, word.Language, domain.ConcordanceLookup{
			Language: word.Language, Term: word.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: word.UPOS, Priority: domain.ConcordancePriorityNone, Page: page, OmitLookupCounts: true,
		})
		if err != nil {
			return nil, false, 0, err
		}
		choices, skipped, err := scoreOccurrences(ctx, store, owner, word.StudyItem, result.Occurrences, retired, reader, read)
		if err != nil {
			return nil, false, 0, err
		}
		skippedOutsideRead += skipped
		for _, choice := range choices {
			occurrence := choice.occurrence
			if !assessed[occurrenceKey{occurrence.AnalysisRunID, occurrence.SentenceOrdinal, occurrence.TokenOrdinal}] && choice.sentence != introducing {
				kept = append(kept, choice)
			}
		}
		if !result.HasNext {
			return kept, true, skippedOutsideRead, nil
		}
	}
	// The page cap stopped the read: occurrences may remain beyond it.
	return kept, false, skippedOutsideRead, nil
}

func scoreOccurrences(ctx context.Context, store sentenceReader, owner string, identity domain.StudyItem, occurrences []domain.ConcordanceResultOccurrence, retired []domain.StudyOccurrenceRef, reader *idiomReader, read readText) ([]sentenceChoice, int, error) {
	usable := make([]domain.ConcordanceResultOccurrence, 0, len(occurrences))
	ordinals := map[string][]int64{}
	scopes := map[string]domain.ConcordanceResultOccurrence{}
	for _, occurrence := range occurrences {
		if occurrence.Excluded || occurrence.StudyUnavailable || occurrence.SpeakerLabel || domain.RetiredStudyOccurrence(retired, occurrence.StudyRef()) {
			continue
		}
		usable = append(usable, occurrence)
		ordinals[occurrence.CorpusID] = append(ordinals[occurrence.CorpusID], occurrence.SentenceOrdinal)
		scopes[occurrence.CorpusID] = occurrence
	}
	sentences, effective, err := loadScoredSentences(ctx, store, owner, ordinals, scopes, reader != nil)
	if err != nil {
		return nil, 0, err
	}
	choices := make([]sentenceChoice, 0, len(usable))
	skippedOutsideRead := 0
	for _, occurrence := range usable {
		sentence, ok := sentences[occurrence.CorpusID][occurrence.SentenceOrdinal]
		if !ok {
			continue
		}
		choice, scored, err := scoreOccurrence(ctx, identity, occurrence, sentence, effective[occurrence.CorpusID][occurrence.SentenceOrdinal], reader, read)
		if err != nil {
			return nil, 0, err
		}
		switch scored {
		case scoredAccepted:
			choices = append(choices, choice)
		case scoredOutsideRead:
			skippedOutsideRead++
		case scoredSkipped:
		}
	}
	return choices, skippedOutsideRead, nil
}

// scoredOccurrence is one occurrence's place in a word's sentence search.
type scoredOccurrence int

const (
	// scoredAccepted is a gate-passing occurrence in Read text.
	scoredAccepted scoredOccurrence = iota
	// scoredSkipped is an occurrence that is not this word's, or whose sentence
	// the gate rejects.
	scoredSkipped
	// scoredOutsideRead is a gate-passing occurrence outside Read text.
	scoredOutsideRead
)

// scoreOccurrence applies the full-identity check, the named-entity veto, the
// sentence-quality gate and the no-spoiler rule to one occurrence.
func scoreOccurrence(ctx context.Context, identity domain.StudyItem, occurrence domain.ConcordanceResultOccurrence, sentence analyzer.Sentence, effective []analyzer.Token, reader *idiomReader, read readText) (sentenceChoice, scoredOccurrence, error) {
	if effectiveDiscriminator(occurrence, sentence) != identity.LexicalDiscriminator || targetInsideNamedEntity(sentence, occurrence) {
		return sentenceChoice{}, scoredSkipped, nil
	}
	quality := sentencequality.ScoreSentenceQuality(identity.Language, occurrence.Surface, occurrence.BookStartOffset, sentence)
	if !quality.Accepted {
		return sentenceChoice{}, scoredSkipped, nil
	}
	if !read.inReadText(occurrence.BookID, occurrence.BookStartOffset) {
		return sentenceChoice{}, scoredOutsideRead, nil
	}
	inIdiom, err := reader.inCandidate(ctx, effectiveOrRaw(effective, sentence.Tokens), occurrence.TokenOrdinal)
	if err != nil {
		return sentenceChoice{}, scoredSkipped, err
	}
	return sentenceChoice{occurrence: occurrence, sentence: strings.TrimSpace(occurrence.SentenceText), target: occurrence.Surface, quality: quality, form: studyContextFormOf(sentence.Tokens, occurrence.TokenOrdinal), marks: componentMarks(identity, sentence.Tokens, sentence.MultiwordTokens, occurrence.TokenOrdinal), citations: sentence.Citations, inIdiom: inIdiom, metAt: occurrence.LastMet}, scoredAccepted, nil
}

// insideNamedEntity reports whether the word at ordinal lies inside any Named
// entity of the sentence, whatever its type. Such a word is never a
// representative sentence's target, so a card never bolds part of a name (ADR
// 0148 decision 5). A run without entities has no spans and no word is inside
// one.
func insideNamedEntity(entities []analyzer.NamedEntity, ordinal int64) bool {
	for _, entity := range entities {
		if ordinal >= int64(entity.FirstWord) && ordinal <= int64(entity.LastWord) {
			return true
		}
	}
	return false
}

// targetInsideNamedEntity reports whether the occurrence's target word, or the
// anchor the card will bold for the target surface, lies inside a Named entity.
// The card marks the first text match of the target, or a Multiword token's
// written form, not necessarily the scored occurrence, so targetAnchorInside
// resolves the same anchor sentencequality scores (ADR 0148 decision 5).
func targetInsideNamedEntity(sentence analyzer.Sentence, occurrence domain.ConcordanceResultOccurrence) bool {
	return insideNamedEntity(sentence.Entities, occurrence.TokenOrdinal) ||
		targetAnchorInsideNamedEntity(sentence, occurrence.Surface)
}

// targetAnchorInsideNamedEntity reports whether the anchor the card will bold
// for target overlaps any entity word. A later name that happens to share the
// surface never vetoes a safe earlier anchor.
func targetAnchorInsideNamedEntity(sentence analyzer.Sentence, target string) bool {
	if len(sentence.Entities) == 0 {
		return false
	}
	start, end, ok := sentencequality.AnchorSpan(sentence, target)
	if !ok {
		return false
	}
	for _, entity := range sentence.Entities {
		for ordinal := int(entity.FirstWord); ordinal <= int(entity.LastWord) && ordinal < len(sentence.Tokens); ordinal++ {
			word := sentence.Tokens[ordinal].Location
			if word.StartOffset < end && word.EndOffset > start {
				return true
			}
		}
	}
	return false
}

// loadScoredSentences reads the sentences of the occurrences being scored by
// corpus. With effective set it also reads their effective tokens, which Idiom
// candidates are matched on: a Lemma correction or Occurrence exclusion the
// learner made changes what matches.
func loadScoredSentences(ctx context.Context, store sentenceReader, owner string, ordinals map[string][]int64, scopes map[string]domain.ConcordanceResultOccurrence, withEffective bool) (map[string]map[int64]analyzer.Sentence, map[string]map[int64][]analyzer.Token, error) {
	sentences := make(map[string]map[int64]analyzer.Sentence, len(ordinals))
	effective := make(map[string]map[int64][]analyzer.Token, len(ordinals))
	for corpusID, list := range ordinals {
		loaded, err := store.ListCorpusSentences(ctx, owner, corpusID, list)
		if err != nil {
			return nil, nil, err
		}
		sentences[corpusID] = loaded
		if !withEffective {
			continue
		}
		scope := scopes[corpusID]
		if effective[corpusID], err = store.ListStudyEffectiveTokens(ctx, owner, scope.BookID, scope.AnalysisRunID, corpusID, list); err != nil {
			return nil, nil, err
		}
	}
	return sentences, effective, nil
}

// effectiveOrRaw is the sentence's effective tokens, or its persisted tokens
// when none were read.
func effectiveOrRaw(effective, persisted []analyzer.Token) []analyzer.Token {
	if len(effective) == len(persisted) && effective != nil {
		return effective
	}
	return persisted
}

// effectiveDiscriminator is the lexical discriminator an occurrence counts
// under: none after a Lemma correction, otherwise its token's.
func effectiveDiscriminator(occurrence domain.ConcordanceResultOccurrence, sentence analyzer.Sentence) string {
	if occurrence.Corrected || occurrence.TokenOrdinal < 0 || occurrence.TokenOrdinal >= int64(len(sentence.Tokens)) {
		return ""
	}
	return sentence.Tokens[occurrence.TokenOrdinal].LexicalDiscriminator
}

// bestChoice orders accepted sentences by descending GDEX score, descending
// quality score, then source position, so the choice is deterministic.
func bestChoice(choices []sentenceChoice) (sentenceChoice, bool) {
	if len(choices) == 0 {
		return sentenceChoice{}, false
	}
	sort.SliceStable(choices, func(i, j int) bool { return qualityLess(choices[i], choices[j]) })
	return choices[0], true
}

// qualityLess is the quality ranking: descending GDEX score, descending quality
// score, then source position.
func qualityLess(a, b sentenceChoice) bool {
	switch {
	case a.quality.GDEXScore != b.quality.GDEXScore:
		return a.quality.GDEXScore > b.quality.GDEXScore
	case a.quality.Score != b.quality.Score:
		return a.quality.Score > b.quality.Score
	case a.occurrence.BookStartOffset != b.occurrence.BookStartOffset:
		return a.occurrence.BookStartOffset < b.occurrence.BookStartOffset
	case a.occurrence.SentenceOrdinal != b.occurrence.SentenceOrdinal:
		return a.occurrence.SentenceOrdinal < b.occurrence.SentenceOrdinal
	default:
		return a.sentence < b.sentence
	}
}

// latestMetChoice is the met sentence whose latest Encounter is later. A tie on
// the Encounter falls back to the quality ranking, so the choice is
// deterministic.
func latestMetChoice(choices []sentenceChoice) (sentenceChoice, bool) {
	if len(choices) == 0 {
		return sentenceChoice{}, false
	}
	sort.SliceStable(choices, func(i, j int) bool {
		a, b := choices[i], choices[j]
		if !a.metAt.Equal(b.metAt) {
			return a.metAt.After(b.metAt)
		}
		return qualityLess(a, b)
	})
	return choices[0], true
}
