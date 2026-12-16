package domain

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// FirstProductionsPerDay is how many first Production attempts a language
// plans per Study day (ADR 0193 §3).
const FirstProductionsPerDay = 5

// StudyProductionPlanWord is one study word's Production circumstances at plan
// creation. Production is the word's existing Production progress (zero when
// it has none); Eligibility is its current frequency mass and Production
// choice; HasUsableSentence reports whether it has at least one usable
// Production sentence in Read text.
type StudyProductionPlanWord struct {
	Progress          StudyProgress
	Production        ProductionProgress
	Eligibility       StudyProductionEligibility
	HasUsableSentence bool
}

// StudyDayPlanProduction is the Production part of a daily plan: the due
// Production reviews and up to FirstProductionsPerDay first attempts.
type StudyDayPlanProduction struct {
	ProductionReviews []StudyDayPlanItem
	FirstProductions  []StudyDayPlanItem
}

// StudyProductionReviewDue reports whether a word's Production progress is due
// at the start of the Study day at dayStart, and the effective due time its
// plan entry is ordered by. It mirrors StudyReviewDue's Study-day semantics: a
// Review-state memory is admitted when due before the next Study day starts
// (overdue or due later within the day), and a prior-day Learning or
// Relearning memory clamps its due time to the next Study-day boundary after
// its last review and is admitted when that effective due is no later than
// dayStart. A word with no Production progress, a new memory, or one answered
// this Study day is excluded.
func StudyProductionReviewDue(production ProductionProgress, dayStart time.Time) (time.Time, bool) {
	if production.ID == "" || production.Memory.State == StudyStateNew {
		return time.Time{}, false
	}
	last := production.Memory.LastReview
	if !last.IsZero() && !last.Before(dayStart) {
		return time.Time{}, false
	}
	due := production.Memory.Due
	switch production.Memory.State {
	case StudyStateNew:
		return time.Time{}, false
	case StudyStateReview:
		if !due.Before(NextStudyDayStart(dayStart)) {
			return time.Time{}, false
		}
		return due, true
	case StudyStateLearning, StudyStateRelearning:
		effective := due
		if !last.IsZero() {
			if boundary := NextStudyDayStart(last); boundary.Before(effective) {
				effective = boundary
			}
		}
		if effective.After(dayStart) {
			return time.Time{}, false
		}
		return effective, true
	default:
		return time.Time{}, false
	}
}

// PlanStudyDayProduction plans the day's Production entries under status:
// a production-review entry for each due eligible word with usable Production
// progress and at least one usable sentence, in due order; and up to
// FirstProductionsPerDay first-production entries from eligible words with no
// Production progress and a usable sentence, include choices first, then
// highest frequency, then the deterministic Study key. Paused plans hold no
// Production entries.
func PlanStudyDayProduction(words []StudyProductionPlanWord, dayStart time.Time, status StudyStatus) StudyDayPlanProduction {
	if status != StudyStatusAcquiring && status != StudyStatusMaintaining {
		return StudyDayPlanProduction{}
	}
	return StudyDayPlanProduction{
		ProductionReviews: planProductionReviews(words, dayStart),
		FirstProductions:  planFirstProductions(words),
	}
}

func planProductionReviews(words []StudyProductionPlanWord, dayStart time.Time) []StudyDayPlanItem {
	type dueReview struct {
		due  time.Time
		word StudyProductionPlanWord
	}
	var reviews []dueReview
	for _, word := range words {
		if !word.HasUsableSentence || !StudyProductionEligible(word.Progress, word.Eligibility) || word.Production.ID == "" {
			continue
		}
		due, ok := StudyProductionReviewDue(word.Production, dayStart)
		if ok {
			reviews = append(reviews, dueReview{due: due, word: word})
		}
	}
	sort.SliceStable(reviews, func(i, j int) bool {
		if !reviews[i].due.Equal(reviews[j].due) {
			return reviews[i].due.Before(reviews[j].due)
		}
		return studyItemKeyBefore(reviews[i].word.Progress.StudyItem, reviews[j].word.Progress.StudyItem)
	})
	items := make([]StudyDayPlanItem, 0, len(reviews))
	for _, review := range reviews {
		items = append(items, StudyDayPlanItem{
			Kind: StudyDayPlanProductionReview,
			Item: review.word.Progress.StudyItem,
		})
	}
	return items
}

// firstProductionCandidateWords chooses and orders the words a first
// Production attempt may be planned for: eligibility, a usable sentence and no
// Production progress, include choices first, then highest language frequency,
// then the deterministic Study key.
func firstProductionCandidateWords(words []StudyProductionPlanWord) []StudyProductionPlanWord {
	first := make([]StudyProductionPlanWord, 0, len(words))
	for _, word := range words {
		if word.HasUsableSentence && word.Production.ID == "" && StudyProductionEligible(word.Progress, word.Eligibility) {
			first = append(first, word)
		}
	}
	sort.SliceStable(first, func(i, j int) bool {
		a, b := first[i], first[j]
		aInclude, bInclude := a.Eligibility.Choice == StudyProductionInclude, b.Eligibility.Choice == StudyProductionInclude
		if aInclude != bInclude {
			return aInclude
		}
		if a.Eligibility.FrequencyMass != b.Eligibility.FrequencyMass {
			return a.Eligibility.FrequencyMass > b.Eligibility.FrequencyMass
		}
		return studyItemKeyBefore(a.Progress.StudyItem, b.Progress.StudyItem)
	})
	return first
}

func planFirstProductions(words []StudyProductionPlanWord) []StudyDayPlanItem {
	first := firstProductionCandidateWords(words)
	items := make([]StudyDayPlanItem, 0, min(len(first), FirstProductionsPerDay))
	seen := make(map[StudyItem]bool, len(first))
	for _, word := range first {
		if len(items) >= FirstProductionsPerDay {
			break
		}
		if seen[word.Progress.StudyItem] {
			continue
		}
		seen[word.Progress.StudyItem] = true
		items = append(items, StudyDayPlanItem{
			Kind: StudyDayPlanFirstProduction,
			Item: word.Progress.StudyItem,
		})
	}
	return items
}

// studyItemKeyBefore orders two Study items deterministically by kind,
// canonical lemma, UPOS, lexical discriminator and language.
func studyItemKeyBefore(a, b StudyItem) bool {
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

// StudyProductionSentenceBlankable reports whether a Production sentence's
// target word can be found whole in it, so the blank never gives the answer
// away.
func StudyProductionSentenceBlankable(sentence StudyProductionSentence) bool {
	target := strings.TrimSpace(sentence.TargetWord)
	if target == "" {
		return false
	}
	for from := 0; from <= len(sentence.Sentence); {
		index := strings.Index(sentence.Sentence[from:], target)
		if index < 0 {
			return false
		}
		start, end := from+index, from+index+len(target)
		if studyWordBoundary(sentence.Sentence, start, end) {
			return true
		}
		from = start + 1
	}
	return false
}

func studyWordBoundary(sentence string, start, end int) bool {
	if first, _ := utf8.DecodeRuneInString(sentence[start:end]); studyWordRune(first) {
		if previous, _ := utf8.DecodeLastRuneInString(sentence[:start]); studyWordRune(previous) {
			return false
		}
	}
	if last, _ := utf8.DecodeLastRuneInString(sentence[start:end]); studyWordRune(last) {
		if next, _ := utf8.DecodeRuneInString(sentence[end:]); studyWordRune(next) {
			return false
		}
	}
	return true
}

func studyWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
