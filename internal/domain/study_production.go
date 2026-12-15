package domain

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

// Production practice gives a Mature word a second, separate memory (ADR 0166,
// spec #3505). A Production card shows a sentence Study has already shown the
// word in, with the word blanked, and the learner recalls it and grades Again
// or Got it. Its grades never change Study progress, maturity, coverage or the
// evidence page, so nothing that reads Study progress reads these values.

// ProductionProgress is a word's production memory: its own FSRS state,
// scheduled by the same StudyScheduler as Study progress and created by its
// first production grade. It is words only, because an Idiom gets no Production
// card. A word that becomes ineligible keeps it.
type ProductionProgress struct {
	ID, OwnerID, ProgressID string
	Memory                  StudyMemory
	CreatedAt, UpdatedAt    time.Time
}

// StudyProductionReviewLog is one append-only production review-log row: the
// grade, the time and Study day, the memory either side of it, and the sentence
// used as the review log records it. ContextKind names the kind of sentence and
// ReviewContextID the Review context when one was.
type StudyProductionReviewLog struct {
	ID, OwnerID, ProductionID, MaterialID string
	Grade                                 StudyGrade
	ReviewedAt                            time.Time
	StudyDay                              string
	Before, After                         StudyMemory
	ContextKind                           ReviewContextKind
	ReviewContextID                       string
}

// StudyProductionGradeRecord is a production grade ready to be stored: the
// state the scheduler computed for it. ExpectedReps is the number of production
// grades the learner saw recorded when the card was shown, so a repeated tap of
// the same card is rejected rather than graded twice; a first production attempt
// presents 0. ContextKind and ReviewContextID say which sentence the card
// showed.
type StudyProductionGradeRecord struct {
	ProgressID      string
	ExpectedReps    int64
	Grade           StudyGrade
	ReviewedAt      time.Time
	StudyDay        string
	After           StudyMemory
	ContextKind     ReviewContextKind
	ReviewContextID string
	// PlanID, PlanItemID and PlanItemKind name the daily plan Production entry
	// this answer completes or counts, empty for an answer outside the plan.
	PlanID       string
	PlanItemID   string
	PlanItemKind StudyDayPlanItemKind
}

// StudyProductionSentence is one sentence a Production card may show: the
// word's Study material, or one of its used Review contexts, with the words and
// the source the card needs. ContextKind is ReviewContextIntroducing for the
// material and ReviewContextReview for a Review context, whose ID is then set.
type StudyProductionSentence struct {
	ContextKind                                      ReviewContextKind
	ReviewContextID                                  string
	BookID, CorpusID                                 string
	SentenceOrdinal, TokenOrdinal                    int64
	Sentence, TargetWord, Gloss, SentenceTranslation string
	// SentenceTranslationTargets is the sentence translation's English target
	// alignment, as stored: the excerpts the card's cue emphasises.
	SentenceTranslationTargets []string
	// MatchedTokenOrdinals are the tokens the card marks, as ordinals in the
	// sentence in sentence order: a separable verb's verb token and particles,
	// or an Italian Full lemma's verb and clitics written apart from it (ADR
	// 0067 decision 3, ADR 0186 §7). It is empty for any other word, for a
	// clitic written on the verb, and for a sentence prepared before marks were
	// stored, which marks the word alone.
	MatchedTokenOrdinals []int
}

// StudyProductionSentenceUse is the last time a Production card showed one
// sentence of a word: its Study material when ContextKind is introducing, a
// Review context otherwise. It is worked out from the production review log and
// never stored.
type StudyProductionSentenceUse struct {
	ContextKind     ReviewContextKind
	ReviewContextID string
	LastUsedAt      time.Time
}

// ProductionBandLow and ProductionBandHigh are the Production band's Zipf
// edges: a word in the band has language frequency at least ProductionBandLow
// and below ProductionBandHigh (ADR 0192 §2). They are provisional starting
// values; changing them is a one-line change.
const (
	ProductionBandLow  = 3.5
	ProductionBandHigh = 5.0
)

// StudyProductionChoice is the learner's choice for a word's production
// practice (ADR 0192 §3, §4). The zero value means the learner has made no
// choice, so the Production band decides.
type StudyProductionChoice string

const (
	// StudyProductionInclude makes the word practise production whatever its
	// frequency, once it meets ADR 0166 §4's state conditions.
	StudyProductionInclude StudyProductionChoice = "include"
	// StudyProductionExclude stops the word practising production, whatever its
	// frequency, band or earlier include.
	StudyProductionExclude StudyProductionChoice = "exclude"
)

// ParseStudyProductionChoice reads a choice from its stored or submitted name.
func ParseStudyProductionChoice(name string) (StudyProductionChoice, bool) {
	switch choice := StudyProductionChoice(name); choice {
	case StudyProductionInclude, StudyProductionExclude:
		return choice, true
	}
	return "", false
}

// ErrInvalidStudyProductionChoice refuses a Production choice for an item that
// cannot have one (an Idiom) or a value that is not include or exclude.
var ErrInvalidStudyProductionChoice = errors.New("study: a production choice needs a word and a valid choice")

// StudyProductionChoiceRecord is one stored Production choice: the word's
// vocabulary identity, the learner's latest choice and when it was chosen, made
// and last updated. The learner owns it.
type StudyProductionChoiceRecord struct {
	ID, OwnerID string
	StudyItem
	Choice                         StudyProductionChoice
	ChosenAt, CreatedAt, UpdatedAt time.Time
}

// StudyProductionChoiceChange is what setting a choice did: the stored row,
// the choice it replaced (empty when there was none) and whether anything
// changed. A same-value repeat is a no-op that changes no time.
type StudyProductionChoiceChange struct {
	Current          StudyProductionChoiceRecord
	PreviousChoice   StudyProductionChoice
	PreviousChosenAt time.Time
	Changed          bool
}

// StudyProductionChoiceReceipt names a stored choice version for undo: the
// row, the exact updated_at the browser saw, and the choice it replaced. It is
// carried in a server-signed token and re-checked under lock.
type StudyProductionChoiceReceipt struct {
	ID                string
	ExpectedUpdatedAt time.Time
	PreviousChoice    StudyProductionChoice
	PreviousChosenAt  time.Time
	// StudyItem is the word the choice belongs to, carried so a same-day choice
	// undo can restore the word's ineligible Production plan entry.
	StudyItem StudyItem
}

// StudyProductionEligibility is the word's current Production circumstances:
// its language frequency (ADR 0192 §2) and the learner's latest Production
// choice (ADR 0192 §3). A word without frequency data, or with no matching
// evidence, has zero mass and is outside the band. An empty Choice means the
// learner has made no choice.
type StudyProductionEligibility struct {
	// FrequencyMass is StudyFrequencyTotal for the word's identity.
	FrequencyMass float64
	// Choice is the learner's latest Production choice for the word.
	Choice StudyProductionChoice
}

// StudyProductionCandidate is one word Keep going may serve a Production card
// for: its Study progress, its Production progress (ID empty for a first
// production attempt), its Production eligibility, the usable sentences the
// card may show and when each was last shown for production.
type StudyProductionCandidate struct {
	Progress   StudyProgress
	Production ProductionProgress
	// Eligibility is the word's Production circumstances, which
	// StudyProductionEligible checks with its Study state.
	Eligibility StudyProductionEligibility
	// Sentences are the word's usable sentences, the Study material first and
	// then its used Review contexts in their deterministic order.
	Sentences []StudyProductionSentence
	// Uses is the last production use of each sentence that has one.
	Uses []StudyProductionSentenceUse
}

// StudyProductionEligible reports whether the word practises production
// (ADR 0192 §3): it first meets ADR 0166 §4's conditions - in study and Mature,
// not held, withdrawn, discarded or re-introducing, not an Idiom - and then
// either the learner's latest choice is include (whatever its frequency, even
// a language without frequency data), or it has no choice and its language
// frequency is in the Production band. An exclude choice, or an invalid one,
// never practises production. Usable sentences are a separate card-serving
// prerequisite, checked by the caller. A word that stops being eligible keeps
// its Production progress.
func StudyProductionEligible(p StudyProgress, eligibility StudyProductionEligibility) bool {
	if !IsStudyMature(p) || p.IsIdiom() || p.Held || p.Reintroducing {
		return false
	}
	switch eligibility.Choice {
	case StudyProductionInclude:
		return true
	case StudyProductionExclude:
		return false
	case "":
		return inProductionBand(eligibility.FrequencyMass)
	default:
		return false
	}
}

// inProductionBand reports whether a word's summed probability mass lies in the
// Production band: at least ProductionBandLow and below ProductionBandHigh in
// Zipf units, compared in the probability mass StudyFrequencyTotal returns.
func inProductionBand(mass float64) bool {
	return mass >= math.Pow(10, ProductionBandLow) && mass < math.Pow(10, ProductionBandHigh)
}

// StudyProductionSentences returns the sentences a Production card may show for
// a word: its Study material and its used Review contexts, each with a
// translation and lying in Read text, in a deterministic order. The material
// comes first; the contexts follow in rank order, then analysis run, occurrence
// and id, as NextReadyReviewContext orders them. The creation time is never
// compared: the choice must not depend on read order.
func StudyProductionSentences(material StudyMaterial, position StudyMaterialPosition, contexts []ReviewContext, readText []StudyBookReadText) []StudyProductionSentence {
	var sentences []StudyProductionSentence
	if StudyProductionSentenceUsable(material, position, readText) {
		sentences = append(sentences, StudyProductionSentence{
			ContextKind: ReviewContextIntroducing,
			BookID:      material.BookID, CorpusID: material.CorpusID,
			SentenceOrdinal: material.SentenceOrdinal, TokenOrdinal: material.TokenOrdinal,
			Sentence: material.Sentence, TargetWord: material.TargetWord,
			Gloss: material.Gloss, SentenceTranslation: material.SentenceTranslation,
			SentenceTranslationTargets: material.SentenceTranslationTargets,
			MatchedTokenOrdinals:       material.MatchedTokenOrdinals,
		})
	}
	used := make([]ReviewContext, 0, len(contexts))
	for _, context := range contexts {
		if productionContextUsable(context, readText) {
			used = append(used, context)
		}
	}
	sort.SliceStable(used, func(i, j int) bool {
		// A Production card cannot read the forms Study has shown, so a Distinct
		// form takes no part in this order.
		return reviewContextUsedBefore(used[i], used[j], false, false)
	})
	for _, context := range used {
		sentences = append(sentences, StudyProductionSentence{
			ContextKind: ReviewContextReview, ReviewContextID: context.ID,
			BookID: context.BookID, CorpusID: context.CorpusID,
			SentenceOrdinal: context.SentenceOrdinal, TokenOrdinal: context.TokenOrdinal,
			Sentence: context.Sentence, TargetWord: context.TargetWord,
			Gloss: context.Gloss, SentenceTranslation: context.SentenceTranslation,
			SentenceTranslationTargets: context.SentenceTranslationTargets,
			MatchedTokenOrdinals:       context.MatchedTokenOrdinals,
		})
	}
	return sentences
}

// productionContextUsable reports whether a Review context can cue a Production
// card: a graded review has shown it, it carries a translation, and its
// occurrence lies in the Book's Read text.
func productionContextUsable(context ReviewContext, readText []StudyBookReadText) bool {
	return context.Used && strings.TrimSpace(context.SentenceTranslation) != "" &&
		InStudyReadText(readText, context.BookID, context.BookStartOffset)
}

// StudyProductionSentenceChoice returns the sentence a Production card shows from
// the word's usable sentences: the one used least recently for production, with
// a never-used sentence oldest of all. Among equally recent sentences it avoids
// the one the word's latest recognition review showed, when another is equally
// recent: the rotation must not repeat the recognition card's sentence for its
// own sake, but the least recently produced sentence still comes first. Equal
// candidates keep the order StudyProductionSentences gives. ok is false when
// there is no usable sentence.
func StudyProductionSentenceChoice(sentences []StudyProductionSentence, uses []StudyProductionSentenceUse, latest *StudyReviewLog) (StudyProductionSentence, bool) {
	if len(sentences) == 0 {
		return StudyProductionSentence{}, false
	}
	lastUse := productionSentenceLastUse(uses)
	chosen, chosenUse := oldestProductionSentence(sentences, lastUse)
	if latest != nil && latest.showsProductionSentence(chosen) {
		return productionSentenceAvoidingRecognition(chosen, chosenUse, sentences, lastUse, latest), true
	}
	return chosen, true
}

// productionSentenceLastUse maps each sentence to its newest production use.
func productionSentenceLastUse(uses []StudyProductionSentenceUse) map[studyProductionSentenceRef]time.Time {
	lastUse := make(map[studyProductionSentenceRef]time.Time, len(uses))
	for _, use := range uses {
		ref := studyProductionSentenceRef{kind: use.ContextKind, contextID: use.ReviewContextID}
		if previous, ok := lastUse[ref]; !ok || use.LastUsedAt.After(previous) {
			lastUse[ref] = use.LastUsedAt
		}
	}
	return lastUse
}

// oldestProductionSentence is the sentence used least recently, with a
// never-used sentence oldest of all. The first of equally recent sentences wins.
func oldestProductionSentence(sentences []StudyProductionSentence, lastUse map[studyProductionSentenceRef]time.Time) (StudyProductionSentence, time.Time) {
	chosen := sentences[0]
	chosenUse := lastUse[chosen.ref()]
	for _, sentence := range sentences[1:] {
		if use := lastUse[sentence.ref()]; use.Before(chosenUse) {
			chosen, chosenUse = sentence, use
		}
	}
	return chosen, chosenUse
}

// productionSentenceAvoidingRecognition is the first equally recent sentence
// that is not the latest recognition review's, or chosen when there is none.
func productionSentenceAvoidingRecognition(chosen StudyProductionSentence, chosenUse time.Time, sentences []StudyProductionSentence, lastUse map[studyProductionSentenceRef]time.Time, latest *StudyReviewLog) StudyProductionSentence {
	for _, sentence := range sentences {
		if sentence.ref() == chosen.ref() || !lastUse[sentence.ref()].Equal(chosenUse) {
			continue
		}
		if !latest.showsProductionSentence(sentence) {
			return sentence
		}
	}
	return chosen
}

// studyProductionSentenceRef names a sentence in the production log.
type studyProductionSentenceRef struct {
	kind      ReviewContextKind
	contextID string
}

// ref is the sentence's key in the production log.
func (s StudyProductionSentence) ref() studyProductionSentenceRef {
	return studyProductionSentenceRef{kind: s.ContextKind, contextID: s.ReviewContextID}
}

// showsProductionSentence reports whether a recognition review showed the
// sentence. A review logged before D1 names no kind and is the introducing
// sentence, as the review log defaults it.
func (log StudyReviewLog) showsProductionSentence(sentence StudyProductionSentence) bool {
	if log.ContextKind == ReviewContextReview {
		return sentence.ContextKind == ReviewContextReview && sentence.ReviewContextID == log.ReviewContextID
	}
	return sentence.ContextKind == ReviewContextIntroducing
}

// StudyProductionSentenceUsable reports whether a Study material can cue a
// Production card: it has a translation, and its introducing occurrence lies in
// the Book's Read text in the current analysis (CONTEXT.md, Read text). A ready
// material always has a Book; a position the current analysis no longer holds
// is unknown, so the sentence cannot be shown to lie in Read text and is not
// usable.
func StudyProductionSentenceUsable(material StudyMaterial, position StudyMaterialPosition, readText []StudyBookReadText) bool {
	if strings.TrimSpace(material.SentenceTranslation) == "" {
		return false
	}
	if position.BookID == "" {
		return false
	}
	return InStudyReadText(readText, position.BookID, position.BookStartOffset)
}

// StudyFirstProductionCount is how many first production attempts the learner
// made on the current Study day: the Production progress rows created on or
// after the day's start and before the next day's start. Counting Study day
// starts keeps it right across daylight-saving changes, and it reads the rows
// Keep going already loaded, so it needs no stored count.
func StudyFirstProductionCount(production []ProductionProgress, now time.Time) int {
	start, end := StudyDayStart(now), NextStudyDayStart(now)
	count := 0
	for _, item := range production {
		if !item.CreatedAt.Before(start) && item.CreatedAt.Before(end) {
			count++
		}
	}
	return count
}

// StudyKeepGoingFirstProductionsAllowed reports whether Keep going may offer a
// first production attempt at now: the day's first production attempts are
// below KeepGoingFirstProductionsPerDay. A production review is a word with
// Production progress, so it never counts and is never capped (ADR 0166
// decision 7).
func StudyKeepGoingFirstProductionsAllowed(production []ProductionProgress, now time.Time) bool {
	return StudyFirstProductionCount(production, now) < KeepGoingFirstProductionsPerDay
}

// NewProductionMemory is the state of a word's production before its first
// attempt: new and due now, as a word's introduction is. The scheduler's
// introducing rule gives a Got it on it the next Study day.
func NewProductionMemory(now time.Time) StudyMemory {
	return NewStudyMemory(now)
}

// productionDueRepeat reports whether the Production progress is a due
// same-day repeat: a learning or relearning memory whose card is due now. A
// Review-state production memory is scored as an Early review instead.
func productionDueRepeat(p ProductionProgress, now time.Time) bool {
	return p.ID != "" && p.Memory.State != StudyStateReview && !p.Memory.Due.After(now.UTC())
}

// productionPendingRepeat reports whether the Production progress is a
// same-day repeat that is not due yet but comes back later in the current Study
// day. The guards are productionDueRepeat's, with the due-time check relaxed:
// a repeat due exactly at the next Study-day boundary is still a same-day
// repeat.
func productionPendingRepeat(p ProductionProgress, now time.Time) bool {
	if p.ID == "" || p.Memory.State == StudyStateReview {
		return false
	}
	due := p.Memory.Due.UTC()
	return due.After(now.UTC()) && !due.After(NextStudyDayStart(now))
}

// productionPendingRepeatChoice is the soonest Production repeat that is not due
// yet, or none. Equal due times keep the candidate order by Production ID, as
// productionRepeats does.
func productionPendingRepeatChoice(candidates []StudyProductionCandidate, now time.Time) (StudyProductionCandidate, bool) {
	soonest := StudyProductionCandidate{}
	found := false
	for _, candidate := range candidates {
		if !productionPendingRepeat(candidate.Production, now) {
			continue
		}
		if !found || productionPendingBefore(candidate.Production, soonest.Production) {
			soonest, found = candidate, true
		}
	}
	return soonest, found
}

// productionPendingBefore orders two pending Production repeats: the sooner due
// first, ties by Production ID.
func productionPendingBefore(a, b ProductionProgress) bool {
	if !a.Memory.Due.Equal(b.Memory.Due) {
		return a.Memory.Due.Before(b.Memory.Due)
	}
	return a.ID < b.ID
}

// productionRepeats are the due production repeats Keep going serves first,
// among the candidates that are still eligible, earliest due first.
func productionRepeats(candidates []StudyProductionCandidate, now time.Time) []StudyProductionCandidate {
	var repeats []StudyProductionCandidate
	for _, candidate := range candidates {
		if productionDueRepeat(candidate.Production, now) {
			repeats = append(repeats, candidate)
		}
	}
	sort.SliceStable(repeats, func(i, j int) bool {
		a, b := repeats[i].Production, repeats[j].Production
		if !a.Memory.Due.Equal(b.Memory.Due) {
			return a.Memory.Due.Before(b.Memory.Due)
		}
		return a.ID < b.ID
	})
	return repeats
}
