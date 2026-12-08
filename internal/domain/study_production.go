package domain

import (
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
}

// StudyProductionCandidate is one word Keep going may serve a Production card
// for: its Study progress, its Production progress (ID empty for a first
// production attempt) and the Study material sentence the card would show.
type StudyProductionCandidate struct {
	Progress   StudyProgress
	Production ProductionProgress
	Material   StudyMaterial
}

// StudyProductionEligible reports whether a word may be served a Production card
// (ADR 0166 decision 4): it is in study and Mature, not held, withdrawn,
// discarded or re-introducing, not an Idiom, and its Study material carries a
// translation and lies in Read text. A word that stops being eligible keeps its
// Production progress. position is where the material's occurrence sits in the
// Book's reading order; a zero position is unknown and is treated as Read text,
// as Today treats material whose position the store does not report.
func StudyProductionEligible(p StudyProgress, material StudyMaterial, position StudyMaterialPosition, readText []StudyBookReadText) bool {
	return StudyProductionStateEligible(p) && StudyProductionSentenceUsable(material, position, readText)
}

// StudyProductionStateEligible reports whether the word's own state allows a
// Production card: in study, Mature, not held, withdrawn, discarded or
// re-introducing, and not an Idiom. It is the part of StudyProductionEligible
// that reads no sentence.
func StudyProductionStateEligible(p StudyProgress) bool {
	return IsStudyMature(p) && !p.IsIdiom() && !p.Held && !p.Reintroducing
}

// StudyProductionSentenceUsable reports whether a Study material can cue a
// Production card: it has a translation, and its introducing occurrence lies in
// the Book's Read text. An unknown position is usable: nothing has evidence it
// is outside Read text.
func StudyProductionSentenceUsable(material StudyMaterial, position StudyMaterialPosition, readText []StudyBookReadText) bool {
	if strings.TrimSpace(material.SentenceTranslation) == "" {
		return false
	}
	if position.BookID == "" {
		return true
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
