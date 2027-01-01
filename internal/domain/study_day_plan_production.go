package domain

import (
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// FirstProductionsPerDay is how many first Production attempts a language
// plans per Study day (ADR 0193 §3).
const FirstProductionsPerDay = 5

// StudyProductionFacts is what a store read for one learner and one study
// language when it plans Production cards: Study progress, Production progress,
// current Study material and Review contexts as lists; Production choices,
// retired occurrences and Corpus forms keyed by Study item; material positions
// keyed by material ID; the Book Read text; and the language's frequency table.
// The domain indexes every fact by word itself.
type StudyProductionFacts struct {
	Progress   []StudyProgress
	Production []ProductionProgress
	Material   []StudyMaterial
	Contexts   []ReviewContext
	Choices    map[StudyItem]StudyProductionChoice
	Retired    map[StudyItem][]StudyOccurrenceRef
	Forms      map[StudyItem][]string
	Positions  map[string]StudyMaterialPosition
	ReadText   []StudyBookReadText
	Table      StudyFrequencyTable
}

// studyProductionPlanWord is one study word's Production circumstances at plan
// creation. production is the word's existing Production progress (zero when
// it has none); eligibility is its current frequency mass and Production
// choice; hasUsableSentence reports whether it has at least one usable
// Production sentence in Read text that can be blanked.
type studyProductionPlanWord struct {
	progress          StudyProgress
	production        ProductionProgress
	eligibility       StudyProductionEligibility
	hasUsableSentence bool
}

// practisesWithUsableSentence reports whether the word practises Production
// and has at least one usable sentence that can be blanked.
func (w studyProductionPlanWord) practisesWithUsableSentence() bool {
	return w.hasUsableSentence && StudyProductionEligible(w.progress, w.eligibility)
}

// studyProductionWordIndex is StudyProductionFacts indexed by word once for
// planning or a single-word check.
type studyProductionWordIndex struct {
	production map[string]ProductionProgress
	material   map[string]StudyMaterial
	contexts   map[string][]ReviewContext
}

// indexByWord indexes the facts' lists by word and material once.
func (f StudyProductionFacts) indexByWord() studyProductionWordIndex {
	index := studyProductionWordIndex{
		production: make(map[string]ProductionProgress, len(f.Production)),
		material:   make(map[string]StudyMaterial, len(f.Material)),
		contexts:   make(map[string][]ReviewContext),
	}
	for _, item := range f.Production {
		index.production[item.ProgressID] = item
	}
	for _, item := range f.Material {
		index.material[item.ID] = item
	}
	for _, item := range f.Contexts {
		index.contexts[item.ProgressID] = append(index.contexts[item.ProgressID], item)
	}
	return index
}

// planWord turns one word and the indexed facts into its planning
// circumstances.
func (f StudyProductionFacts) planWord(word StudyProgress, index studyProductionWordIndex) studyProductionPlanWord {
	return studyProductionPlanWord{
		progress:   word,
		production: index.production[word.ID],
		eligibility: StudyProductionEligibility{
			FrequencyMass: StudyFrequencyTotal(word.StudyItem, f.Forms[word.StudyItem], f.Table),
			Choice:        f.Choices[word.StudyItem],
		},
		hasUsableSentence: f.hasUsableBlankableSentence(word, index),
	}
}

// hasUsableBlankableSentence reports whether the word's current material or
// one of its used Review contexts is a usable Production sentence that
// StudyProductionSentenceBlankable accepts.
func (f StudyProductionFacts) hasUsableBlankableSentence(word StudyProgress, index studyProductionWordIndex) bool {
	material, ok := index.material[word.MaterialID]
	if !ok {
		return false
	}
	sentences := StudyProductionSentences(
		material, f.Positions[word.MaterialID], index.contexts[word.ID], f.ReadText, f.Retired[word.StudyItem])
	return slices.ContainsFunc(sentences, StudyProductionSentenceBlankable)
}

// PractisesWithUsableSentence reports whether the word currently practises
// Production (StudyProductionEligible) and has at least one usable Production
// sentence that StudyProductionSentenceBlankable accepts. Undoing a Production
// choice asks this before restoring a plan entry; planning applies the same
// rule.
func (f StudyProductionFacts) PractisesWithUsableSentence(word StudyProgress) bool {
	return f.planWord(word, f.indexByWord()).practisesWithUsableSentence()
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

// StudyPlansProduction reports whether a Study status plans Production cards:
// Acquiring and Maintaining do; Paused and any unknown status do not.
func StudyPlansProduction(status StudyStatus) bool {
	return status == StudyStatusAcquiring || status == StudyStatusMaintaining
}

// StudyProductionFormsNeeded returns the Study items whose Corpus forms an
// adapter must read for Production planning, in progress order: each word
// StudyProductionEligible accepts with an include choice. It takes no choices,
// so a word with a Production choice stays in the list, as today: an include
// word is still ordered by frequency, and the choice decides eligibility when
// planning.
func StudyProductionFormsNeeded(progress []StudyProgress) []StudyItem {
	var needed []StudyItem
	for _, word := range progress {
		if StudyProductionEligible(word, StudyProductionEligibility{Choice: StudyProductionInclude}) {
			needed = append(needed, word.StudyItem)
		}
	}
	return needed
}

// PlanStudyDayProduction plans the day's Production entries from facts under
// status: a production-review entry for each due eligible word with usable
// Production progress and at least one usable sentence, in due order; and up to
// FirstProductionsPerDay first-production entries from eligible words with no
// Production progress and a usable sentence, include choices first, then
// highest frequency, then the deterministic Study key. Paused and unknown
// statuses plan no Production entries.
func PlanStudyDayProduction(facts StudyProductionFacts, dayStart time.Time, status StudyStatus) StudyDayPlanProduction {
	if !StudyPlansProduction(status) {
		return StudyDayPlanProduction{}
	}
	index := facts.indexByWord()
	words := make([]studyProductionPlanWord, 0, len(facts.Progress))
	for _, word := range facts.Progress {
		words = append(words, facts.planWord(word, index))
	}
	return StudyDayPlanProduction{
		ProductionReviews: planProductionReviews(words, dayStart),
		FirstProductions:  planFirstProductions(words),
	}
}

func planProductionReviews(words []studyProductionPlanWord, dayStart time.Time) []StudyDayPlanItem {
	type dueReview struct {
		due  time.Time
		word studyProductionPlanWord
	}
	var reviews []dueReview
	for _, word := range words {
		if !word.practisesWithUsableSentence() || word.production.ID == "" {
			continue
		}
		due, ok := StudyProductionReviewDue(word.production, dayStart)
		if ok {
			reviews = append(reviews, dueReview{due: due, word: word})
		}
	}
	sort.SliceStable(reviews, func(i, j int) bool {
		if !reviews[i].due.Equal(reviews[j].due) {
			return reviews[i].due.Before(reviews[j].due)
		}
		return studyItemKeyBefore(reviews[i].word.progress.StudyItem, reviews[j].word.progress.StudyItem)
	})
	items := make([]StudyDayPlanItem, 0, len(reviews))
	for _, review := range reviews {
		items = append(items, StudyDayPlanItem{
			Kind: StudyDayPlanProductionReview,
			Item: review.word.progress.StudyItem,
		})
	}
	return items
}

// firstProductionCandidateWords chooses and orders the words a first
// Production attempt may be planned for: eligibility, a usable sentence and no
// Production progress, include choices first, then highest language frequency,
// then the deterministic Study key.
func firstProductionCandidateWords(words []studyProductionPlanWord) []studyProductionPlanWord {
	first := make([]studyProductionPlanWord, 0, len(words))
	for _, word := range words {
		if word.practisesWithUsableSentence() && word.production.ID == "" {
			first = append(first, word)
		}
	}
	sort.SliceStable(first, func(i, j int) bool {
		a, b := first[i], first[j]
		aInclude, bInclude := a.eligibility.Choice == StudyProductionInclude, b.eligibility.Choice == StudyProductionInclude
		if aInclude != bInclude {
			return aInclude
		}
		if a.eligibility.FrequencyMass != b.eligibility.FrequencyMass {
			return a.eligibility.FrequencyMass > b.eligibility.FrequencyMass
		}
		return studyItemKeyBefore(a.progress.StudyItem, b.progress.StudyItem)
	})
	return first
}

func planFirstProductions(words []studyProductionPlanWord) []StudyDayPlanItem {
	first := firstProductionCandidateWords(words)
	items := make([]StudyDayPlanItem, 0, min(len(first), FirstProductionsPerDay))
	seen := make(map[StudyItem]bool, len(first))
	for _, word := range first {
		if len(items) >= FirstProductionsPerDay {
			break
		}
		if seen[word.progress.StudyItem] {
			continue
		}
		seen[word.progress.StudyItem] = true
		items = append(items, StudyDayPlanItem{
			Kind: StudyDayPlanFirstProduction,
			Item: word.progress.StudyItem,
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
