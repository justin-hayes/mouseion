package domain

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// Fluency is the ungraded third phase of Study (ADR 0134 §7, spec #2691): it
// shows mature words in other sentences from the library. Nothing here reads
// or writes a word's schedule beyond deciding whether it is mature.

const (
	// FluencyMaturityDays is the scheduled interval, in days, from which a
	// word is mature.
	FluencyMaturityDays = 21
	// FluencyContextsPerWord is how many Fluency contexts a mature word has at
	// most.
	FluencyContextsPerWord = 5
)

// IsStudyMature reports whether the word is mature: its current scheduled
// interval is at least FluencyMaturityDays. A lapse puts the word into
// relearning with a short interval, so it loses maturity until it is on a
// day-scale schedule of that length again. A withdrawn word is never mature.
func IsStudyMature(p StudyProgress) bool {
	return !p.Withdrawn && p.Memory.State == StudyStateReview && p.Memory.ScheduledDays >= FluencyMaturityDays
}

// FluencyUnlocked reports whether Fluency is reachable: the finish line is
// reached and no New-word batch on offer awaits an answer. A batch on offer
// must be taken or declined, including one offered after an earlier batch was
// taken. Once the learner has declined, Today offers no more: a batch still
// takeable then no longer holds Fluency back, and the learner may take it from
// inside Fluency. It is the one place the page and the Fluency response read
// the unlock rule.
func FluencyUnlocked(today StudyToday, ledger StudyBatchLedger, offerOnHand bool) bool {
	return today.Finished && (!offerOnHand || ledger.Declined > 0)
}

// FluencyAgreement is whether a Fluency context uses the word's learned
// meaning.
type FluencyAgreement string

const (
	// FluencyAgrees is a context whose contextual Gloss is the learned
	// meaning. Only these are shown.
	FluencyAgrees FluencyAgreement = "agrees"
	// FluencyDisagrees is a context that does not use the learned meaning. It
	// is kept, with its reason, Gloss and translation, so the occurrence is not
	// asked about again and as evidence of the word's other uses; it is never
	// shown.
	FluencyDisagrees FluencyAgreement = "disagrees"
)

// FluencyReason is why a Fluency context does or does not use the word's
// learned meaning. Only FluencyReasonSameMeaning agrees.
type FluencyReason string

const (
	FluencyReasonSameMeaning      FluencyReason = "same-meaning"
	FluencyReasonDifferentMeaning FluencyReason = "different-meaning"
	FluencyReasonIdiomatic        FluencyReason = "idiomatic"
	// FluencyReasonNotThisLemma is evidence only: it raises no Lemma review
	// flag.
	FluencyReasonNotThisLemma FluencyReason = "not-this-lemma"
	FluencyReasonUndefendable FluencyReason = "undefendable"
	// FluencyReasonLiteralUse and FluencyReasonAmbiguous are an Idiom context's
	// outcomes of the idiom-card request that is not a confirmed Gloss.
	FluencyReasonLiteralUse FluencyReason = "literal-use"
	FluencyReasonAmbiguous  FluencyReason = "ambiguous"
)

// ParseFluencyReason reads a reason from its stored or provider name.
func ParseFluencyReason(name string) (FluencyReason, bool) {
	switch reason := FluencyReason(name); reason {
	case FluencyReasonSameMeaning, FluencyReasonDifferentMeaning, FluencyReasonIdiomatic, FluencyReasonNotThisLemma, FluencyReasonUndefendable, FluencyReasonLiteralUse, FluencyReasonAmbiguous:
		return reason, true
	}
	return "", false
}

// Agreement is what the reason means for the learned meaning.
func (r FluencyReason) Agreement() FluencyAgreement {
	if r == FluencyReasonSameMeaning {
		return FluencyAgrees
	}
	return FluencyDisagrees
}

// SeparablePrefixDependency is the dependency tag of a separable verb's prefix
// token; its head is the verb it belongs to.
const SeparablePrefixDependency = "compound:prt"

// FluencyForm is the form a word takes in one occurrence: its surface form and
// morphological features, and whether it is a separable verb split from its
// prefix.
type FluencyForm struct {
	Surface  string
	Features string
	Split    bool
}

// NewFluencyForm builds the form an occurrence takes from its written surface,
// its morphological features and whether a separable prefix is split from it.
// The features are rendered in a stable order, so the same analysis gives the
// same form whether it is read from a sentence or from an upcoming-text row.
func NewFluencyForm(surface string, morphology map[string]string, split bool) FluencyForm {
	return FluencyForm{Surface: surface, Features: fluencyFeatures(morphology), Split: split}
}

// fluencyFeatures renders morphological features as the stable form key Fluency
// stores and compares: sorted keys joined as key=value.
func fluencyFeatures(morphology map[string]string) string {
	if len(morphology) == 0 {
		return ""
	}
	keys := make([]string, 0, len(morphology))
	for key := range morphology {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	features := make([]string, 0, len(keys))
	for _, key := range keys {
		features = append(features, key+"="+morphology[key])
	}
	return strings.Join(features, "|")
}

// Key is the form's identity apart from its surface: its morphological
// features and whether it is split.
func (f FluencyForm) Key() string {
	if f.Split {
		return f.Features + "|split"
	}
	return f.Features
}

func (f FluencyForm) surfaceKey() string { return caseFoldVocabularySurface(f.Surface) }

// FluencyCandidate is one occurrence of a mature word that could become a
// Fluency context.
type FluencyCandidate struct {
	// Key identifies the occurrence, so the ranking is deterministic.
	Key  string
	Form FluencyForm
	// InIdiom is set when the word lies inside an Idiom candidate of the
	// sentence and the language's idiom switch is on. Such a candidate ranks
	// behind every candidate outside one (ADR 0137 §3).
	InIdiom bool
	// Quality is the sentence's score under the existing sentence-quality
	// rules, higher first.
	Quality float64
}

// RankFluencyCandidates orders candidates to prefer a different form: each
// pick is, in turn, the candidate that adds a new set of morphological
// features (a split separable verb counts as one), then one that adds only a
// new surface form, then one of a form already chosen, so different sentences
// of the same form come after. The word's introducing form counts as chosen.
// A candidate inside an Idiom candidate comes after every other. Ties go to the
// higher sentence quality, then to the key. The input is not modified.
func RankFluencyCandidates(introduced FluencyForm, candidates []FluencyCandidate) []FluencyCandidate {
	remaining := append([]FluencyCandidate{}, candidates...)
	seenKeys := map[string]bool{introduced.Key(): true}
	seenSurfaces := map[string]bool{introduced.surfaceKey(): true}
	ranked := make([]FluencyCandidate, 0, len(remaining))
	for len(remaining) > 0 {
		best := 0
		for i := 1; i < len(remaining); i++ {
			if fluencyCandidateBefore(remaining[i], remaining[best], seenKeys, seenSurfaces) {
				best = i
			}
		}
		pick := remaining[best]
		ranked = append(ranked, pick)
		seenKeys[pick.Form.Key()] = true
		seenSurfaces[pick.Form.surfaceKey()] = true
		remaining = append(remaining[:best], remaining[best+1:]...)
	}
	return ranked
}

func fluencyNovelty(c FluencyCandidate, seenKeys, seenSurfaces map[string]bool) int {
	switch {
	case !seenKeys[c.Form.Key()]:
		return 2
	case !seenSurfaces[c.Form.surfaceKey()]:
		return 1
	}
	return 0
}

func fluencyCandidateBefore(a, b FluencyCandidate, seenKeys, seenSurfaces map[string]bool) bool {
	if a.InIdiom != b.InIdiom {
		return !a.InIdiom
	}
	if na, nb := fluencyNovelty(a, seenKeys, seenSurfaces), fluencyNovelty(b, seenKeys, seenSurfaces); na != nb {
		return na > nb
	}
	if a.Quality != b.Quality {
		return a.Quality > b.Quality
	}
	return a.Key < b.Key
}

// FluencyContextNeedsRefresh reports whether a stored Fluency context's sentence
// differs from the sentence that holds the same token in the Book's current
// analysis. Such a context is hidden and its slot freed, so Fluency prepares a
// new one in its place (ADR 0154 §6). An occurrence the current analysis does
// not hold, or one whose token moved, is left to the correction check.
func FluencyContextNeedsRefresh(e StudySentenceEvidence) bool {
	_, action := ReviewStudySentence(e)
	return action == StudyRefreshRefresh
}

// FluencyContext is one stored Fluency context of a mature word: another
// sentence where the word has its learned meaning.
type FluencyContext struct {
	ID, OwnerID, ProgressID string
	// ItemKind is the kind of the Study item the context belongs to.
	ItemKind  StudyItemKind
	Agreement FluencyAgreement
	// Reason is why the context does or does not use the learned meaning.
	Reason FluencyReason
	// Source occurrence of the sentence.
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	// Gloss is the contextual Gloss the provider gave this occurrence, and
	// SentenceTranslation its translation. A disagreeing context keeps both as
	// evidence of the word's other meanings.
	Gloss                      string
	SentenceTranslation        string
	SentenceTranslationTargets []string
	// Form is the form the context was chosen for.
	Form FluencyForm
	// Cited are the dictionary senses the context's Gloss cites, for a
	// source-evidence language; they are empty for a modern language.
	Cited     StudyCitations
	CreatedAt time.Time
	// LastResponseAt is when the learner last answered the context, zero when
	// never.
	LastResponseAt time.Time
	// Responses are the learner's answers to the context, oldest first. They
	// are the evidence the weighted rotation reads.
	Responses []FluencyResponseEvent
}

// FluencyResponseEvent is one answer to a Fluency context and when it was given.
type FluencyResponseEvent struct {
	Response FluencyResponse
	At       time.Time
}

// FluencyCard is a Fluency context with the word it belongs to.
type FluencyCard struct {
	Context  FluencyContext
	Progress StudyProgress
}

// StudyReviewRotates reports whether a graded review uses a prepared Review
// context rather than the word's introducing sentence (ADR 0157 §2). Only a
// Mature word rotates: learning, relearning and same-day repeats keep the
// introducing sentence, and an Idiom is learned from its one fixed wording.
func StudyReviewRotates(p StudyProgress) bool {
	return !p.IsIdiom() && IsStudyMature(p)
}

// ReviewContextKind is the kind of sentence a graded review showed: the word's
// introducing Study material, or a prepared Review context. It is stored on
// the review log; a review before D1 has neither.
type ReviewContextKind string

const (
	// ReviewContextIntroducing is the word's introducing Study material.
	ReviewContextIntroducing ReviewContextKind = "introducing"
	// ReviewContextReview is a prepared Review context.
	ReviewContextReview ReviewContextKind = "review-context"
)

// ParseReviewContextKind reads a context kind from its stored or submitted
// name. An empty name is not a kind; callers that preserve old reviews default
// it to introducing.
func ParseReviewContextKind(name string) (ReviewContextKind, bool) {
	switch kind := ReviewContextKind(name); kind {
	case ReviewContextIntroducing, ReviewContextReview:
		return kind, true
	}
	return "", false
}

// ReviewContext is one stored sentence a Mature word can be reviewed in: another
// occurrence of the word that agrees with its Learned meaning (ADR 0157 §13).
// It is words only; preparation never selects an Idiom.
type ReviewContext struct {
	ID, OwnerID, ProgressID string
	// ItemKind is the kind of the word the context belongs to. It is derived
	// from the progress row, never stored on the context.
	ItemKind  StudyItemKind
	Agreement FluencyAgreement
	// Reason is why the context does or does not use the learned meaning.
	Reason FluencyReason
	// Source occurrence of the sentence.
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	// Gloss is the contextual Gloss the provider gave this occurrence, and
	// SentenceTranslation its translation. A disagreeing context keeps both as
	// evidence of the word's other meanings.
	Gloss                      string
	SentenceTranslation        string
	SentenceTranslationTargets []string
	// Form is the form the context was chosen for, and RankingStep the
	// preparation step that chose it (1–4).
	Form        FluencyForm
	RankingStep int
	// SeededFromFluencyContextID names the agreeing Fluency context this one was
	// copied from; empty when it was assessed by a provider.
	SeededFromFluencyContextID string
	// Cited are the dictionary senses the context's Gloss cites, for a
	// source-evidence language; they are empty for a modern language.
	Cited StudyCitations
	// Used is true once a graded review has shown the context. A used context is
	// never shown again.
	Used bool
	// Retired is true when an Unsuitable-context report retired the context's
	// sentence for the word (ADR 0157 §12). A retiring report never graded the
	// context, so a retired context is unused and is never shown or counted as
	// ready again. It is derived from the word's reports, never stored.
	Retired bool
	// Stale is true when the context must not be shown: its sentence is no
	// longer the sentence holding its token in the Book's current analysis, or
	// the word's Learned meaning changed after the context was created (ADR
	// 0157 §10). The store sets it when it reads the context; a used context is
	// never stale. It is kept as evidence but no longer ready.
	Stale     bool
	CreatedAt time.Time
}

// Source is the occurrence the context's sentence comes from.
func (c ReviewContext) Source() StudyOccurrenceRef {
	return StudyOccurrenceRef{
		BookID: c.BookID, AnalysisRunID: c.AnalysisRunID, CorpusID: c.CorpusID,
		SentenceOrdinal: c.SentenceOrdinal, TokenOrdinal: c.TokenOrdinal,
	}
}

// ReviewContextRecord is a Review context ready to be stored.
type ReviewContextRecord struct {
	ProgressID                      string
	Agreement                       FluencyAgreement
	Reason                          FluencyReason
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss, SentenceTranslation      string
	SentenceTranslationTargets      []string
	Form                            FluencyForm
	RankingStep                     int
	SeededFromFluencyContextID      string
	// Cited are empty for a modern language.
	Cited StudyCitations
}

// ErrReviewContextNotStored is returned when a context was not stored because
// the occurrence was already assessed for the word.
var ErrReviewContextNotStored = errors.New("study: review context was not stored")

// ReviewContextPreparationWindowEnd is the end of the next Study day: the
// start of the Study day after the next one. A word whose review is due before
// it gets its next Review context prepared. Computing it from two Study-day
// starts keeps the window correct across daylight-saving changes.
func ReviewContextPreparationWindowEnd(now time.Time) time.Time {
	return NextStudyDayStart(NextStudyDayStart(now))
}

// ReviewContextScan is a recorded scan that found a word's Corpus exhausted
// (ADR 0157 §9). ProgressID is the word, ExhaustedAt when the scan began, and
// LastLapseAt the word's newest "again" review, the zero time when it never
// lapsed.
type ReviewContextScan struct {
	ProgressID               string
	ExhaustedAt, LastLapseAt time.Time
}

// Exhausts reports whether the scan still stands for a word: it is later than
// both the newest change to the language's Corpus and the word's last lapse.
// Nothing clears a scan; it stops applying once either time moves past it.
func (s ReviewContextScan) Exhausts(corpusChangedAt time.Time) bool {
	return s.ExhaustedAt.After(corpusChangedAt) && s.ExhaustedAt.After(s.LastLapseAt)
}

// ReviewContextsNeeded reports which words have no ready Review context and
// need one prepared one ahead: a Mature word, not held, whose next review is
// due by the end of the next Study day (ADR 0157 §7). A ready context is an
// agreeing one no graded review has used, that is not stale, and that no report
// has retired. A word whose scan still exhausts its Corpus is left out until
// the Corpus changes or the word lapses (ADR 0157 §9).
func ReviewContextsNeeded(progress []StudyProgress, contexts []ReviewContext, scans []ReviewContextScan, corpusChangedAt, now time.Time) []StudyProgress {
	ready := map[string]bool{}
	for _, context := range contexts {
		if context.Agreement == FluencyAgrees && !context.Used && !context.Stale && !context.Retired {
			ready[context.ProgressID] = true
		}
	}
	exhausted := map[string]bool{}
	for _, scan := range scans {
		if scan.Exhausts(corpusChangedAt) {
			exhausted[scan.ProgressID] = true
		}
	}
	windowEnd := ReviewContextPreparationWindowEnd(now)
	var needed []StudyProgress
	for _, item := range progress {
		if !StudyReviewRotates(item) || item.Held || ready[item.ID] || exhausted[item.ID] {
			continue
		}
		if StudyReviewDue(item).Before(windowEnd) {
			needed = append(needed, item)
		}
	}
	return needed
}

func studyIdentityBefore(a, b StudyItem) bool {
	if a.CanonicalLemma != b.CanonicalLemma {
		return a.CanonicalLemma < b.CanonicalLemma
	}
	if a.UPOS != b.UPOS {
		return a.UPOS < b.UPOS
	}
	if a.LexicalDiscriminator != b.LexicalDiscriminator {
		return a.LexicalDiscriminator < b.LexicalDiscriminator
	}
	return a.ItemKind < b.ItemKind
}

// FluencyResponse is the learner's answer to a Fluency card. Fluency is
// ungraded: a response is evidence and never changes Study progress.
type FluencyResponse string

const (
	// FluencyRecognised is a context the learner recognised.
	FluencyRecognised FluencyResponse = "recognised"
	// FluencyNotRecognised is a context the learner did not recognise.
	FluencyNotRecognised FluencyResponse = "not-recognised"
)

// ParseFluencyResponse reads a response from its stored or submitted name.
func ParseFluencyResponse(name string) (FluencyResponse, bool) {
	switch response := FluencyResponse(name); response {
	case FluencyRecognised, FluencyNotRecognised:
		return response, true
	}
	return "", false
}

// FluencyResponseRecord is a response ready to be stored.
type FluencyResponseRecord struct {
	ContextID   string
	Response    FluencyResponse
	RespondedAt time.Time
}

// FluencyContextRecord is a context ready to be stored. The store refuses an
// agreeing context beyond FluencyContextsPerWord for the word, and one for an
// occurrence it already holds.
type FluencyContextRecord struct {
	ProgressID                      string
	Agreement                       FluencyAgreement
	Reason                          FluencyReason
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss, SentenceTranslation      string
	SentenceTranslationTargets      []string
	Form                            FluencyForm
	// Cited are empty for a modern language.
	Cited StudyCitations
}

// ErrFluencyContextNotStored is returned when a context was not stored because
// the word already has its contexts or the occurrence was already assessed.
var ErrFluencyContextNotStored = errors.New("study: fluency context was not stored")

// FluencyScan records that a scan of a Mature word's Corpus found no
// unassessed candidate (#2817). ExhaustedAt is when that scan began and
// LastLapseAt when the word was last answered Again; the zero time means never.
type FluencyScan struct {
	ProgressID               string
	ExhaustedAt, LastLapseAt time.Time
}

// Exhausts reports whether the scan still stands for a word: it is later than
// both the newest change to the language's Corpus and the word's last lapse.
// Nothing clears a scan; it stops applying once either time moves past it.
func (s FluencyScan) Exhausts(corpusChangedAt time.Time) bool {
	return s.ExhaustedAt.After(corpusChangedAt) && s.ExhaustedAt.After(s.LastLapseAt)
}

// FluencyContextsNeeded reports whether a mature word still lacks contexts:
// fewer than FluencyContextsPerWord agree. A word whose scan still exhausts its
// Corpus is left out until the Corpus changes or the word lapses; otherwise
// words whose candidates ran out stay listed, and the preparation job asks
// about each occurrence only once.
func FluencyContextsNeeded(progress []StudyProgress, contexts []FluencyContext, scans []FluencyScan, corpusChangedAt time.Time) []StudyProgress {
	agreeing := map[string]int{}
	for _, context := range contexts {
		if context.Agreement == FluencyAgrees {
			agreeing[context.ProgressID]++
		}
	}
	exhausted := map[string]bool{}
	for _, scan := range scans {
		if scan.Exhausts(corpusChangedAt) {
			exhausted[scan.ProgressID] = true
		}
	}
	var needed []StudyProgress
	for _, item := range progress {
		if IsStudyMature(item) && !item.Held && agreeing[item.ID] < FluencyContextsPerWord && !exhausted[item.ID] {
			needed = append(needed, item)
		}
	}
	return needed
}
