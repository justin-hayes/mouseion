package domain

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// This file holds the Mature threshold, the Today-done rule and the
// learned-meaning agreement and Study-context form that Study material and
// Review contexts share.

const (
	// MatureDays is the scheduled interval, in days, from which a
	// word is Mature.
	MatureDays = 21
	// FluencyContextsPerWord is how many retired contexts a mature word has at
	// most.
	FluencyContextsPerWord = 5
)

// IsStudyMature reports whether the word is mature: its current scheduled
// interval is at least MatureDays. A lapse puts the word into
// relearning with a short interval, so it loses maturity until it is on a
// day-scale schedule of that length again. A withdrawn word is never mature.
func IsStudyMature(p StudyProgress) bool {
	return !p.Withdrawn && p.Memory.State == StudyStateReview && p.Memory.ScheduledDays >= MatureDays
}

// TodayDone reports whether Today has nothing left: the finish line is reached
// and no New-word batch on offer awaits an answer. A batch on offer must be
// taken or declined, including one offered after an earlier batch was taken.
// Once the learner has declined, Today offers no more, and a batch still
// takeable no longer holds Today open. It is the one place the page, the Study
// run and the batch rules read the day's end.
func TodayDone(today StudyToday, ledger StudyBatchLedger, offerOnHand bool) bool {
	return today.Finished && (!offerOnHand || ledger.Declined > 0)
}

// LearnedMeaningAgreement is whether a study context uses the word's Learned
// meaning.
type LearnedMeaningAgreement string

const (
	// LearnedMeaningAgrees is a context whose contextual Gloss is the learned
	// meaning. Only these are shown.
	LearnedMeaningAgrees LearnedMeaningAgreement = "agrees"
	// LearnedMeaningDisagrees is a context that does not use the learned meaning. It
	// is kept, with its reason, Gloss and translation, so the occurrence is not
	// asked about again and as evidence of the word's other uses; it is never
	// shown.
	LearnedMeaningDisagrees LearnedMeaningAgreement = "disagrees"
)

// LearnedMeaningReason is why a study context does or does not use the word's
// Learned meaning. Only LearnedMeaningReasonSameMeaning agrees.
type LearnedMeaningReason string

const (
	LearnedMeaningReasonSameMeaning      LearnedMeaningReason = "same-meaning"
	LearnedMeaningReasonDifferentMeaning LearnedMeaningReason = "different-meaning"
	LearnedMeaningReasonIdiomatic        LearnedMeaningReason = "idiomatic"
	// LearnedMeaningReasonNotThisLemma is evidence only: it raises no Lemma review
	// flag.
	LearnedMeaningReasonNotThisLemma LearnedMeaningReason = "not-this-lemma"
	LearnedMeaningReasonUndefendable LearnedMeaningReason = "undefendable"
	// LearnedMeaningReasonLiteralUse and LearnedMeaningReasonAmbiguous are an Idiom context's
	// outcomes of the idiom-card request that is not a confirmed Gloss.
	LearnedMeaningReasonLiteralUse LearnedMeaningReason = "literal-use"
	LearnedMeaningReasonAmbiguous  LearnedMeaningReason = "ambiguous"
)

// ParseLearnedMeaningReason reads a reason from its stored or provider name.
func ParseLearnedMeaningReason(name string) (LearnedMeaningReason, bool) {
	switch reason := LearnedMeaningReason(name); reason {
	case LearnedMeaningReasonSameMeaning, LearnedMeaningReasonDifferentMeaning, LearnedMeaningReasonIdiomatic, LearnedMeaningReasonNotThisLemma, LearnedMeaningReasonUndefendable, LearnedMeaningReasonLiteralUse, LearnedMeaningReasonAmbiguous:
		return reason, true
	}
	return "", false
}

// Agreement is what the reason means for the learned meaning.
func (r LearnedMeaningReason) Agreement() LearnedMeaningAgreement {
	if r == LearnedMeaningReasonSameMeaning {
		return LearnedMeaningAgrees
	}
	return LearnedMeaningDisagrees
}

// SeparablePrefixDependency is the dependency tag of a separable verb's prefix
// token; its head is the verb it belongs to.
const SeparablePrefixDependency = "compound:prt"

// StudyContextForm is the form a word takes in one occurrence: its surface form and
// morphological features, and whether it is a separable verb split from its
// prefix.
type StudyContextForm struct {
	Surface  string
	Features string
	Split    bool
}

// NewStudyContextForm builds the form an occurrence takes from its written surface,
// its morphological features and whether a separable prefix is split from it.
// The features are rendered in a stable order, so the same analysis gives the
// same form whether it is read from a sentence or from an upcoming-text row.
func NewStudyContextForm(surface string, morphology map[string]string, split bool) StudyContextForm {
	return StudyContextForm{Surface: surface, Features: studyContextFeatures(morphology), Split: split}
}

// studyContextFeatures renders morphological features as the stable form key
// Study compares: sorted keys joined as key=value.
func studyContextFeatures(morphology map[string]string) string {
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
func (f StudyContextForm) Key() string {
	if f.Split {
		return f.Features + "|split"
	}
	return f.Features
}

func (f StudyContextForm) surfaceKey() string { return caseFoldVocabularySurface(f.Surface) }

// FluencyCandidate is one occurrence of a mature word that could become a
// context. It is retired with the remaining context types.
type FluencyCandidate struct {
	// Key identifies the occurrence, so the ranking is deterministic.
	Key  string
	Form StudyContextForm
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
func RankFluencyCandidates(introduced StudyContextForm, candidates []FluencyCandidate) []FluencyCandidate {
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

// FluencyContext is one stored context of a mature word: another sentence
// where the word has its Learned meaning. It is retired with the remaining
// context types.
type FluencyContext struct {
	ID, OwnerID, ProgressID string
	// ItemKind is the kind of the Study item the context belongs to.
	ItemKind  StudyItemKind
	Agreement LearnedMeaningAgreement
	// Reason is why the context does or does not use the learned meaning.
	Reason LearnedMeaningReason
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
	Form StudyContextForm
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

// FluencyResponseEvent is one answer to a context and when it was given.
type FluencyResponseEvent struct {
	Response FluencyResponse
	At       time.Time
}

// FluencyCard is a context with the word it belongs to.
type FluencyCard struct {
	Context  FluencyContext
	Progress StudyProgress
}

// FluencyResponse is the learner's answer to a retired context card. It is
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
	Agreement                       LearnedMeaningAgreement
	Reason                          LearnedMeaningReason
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss, SentenceTranslation      string
	SentenceTranslationTargets      []string
	Form                            StudyContextForm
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
		if context.Agreement == LearnedMeaningAgrees {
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
