package domain

import (
	"sort"
	"strings"
)

// This file holds the Mature threshold, the Today-done rule and the
// learned-meaning agreement and Study-context form that Study material and
// Review contexts share.

const (
	// MatureDays is the scheduled interval, in days, from which a
	// word is Mature.
	MatureDays = 21
)

// IsStudyMature reports whether the word is mature: its current scheduled
// interval is at least MatureDays. A lapse puts the word into
// relearning with a short interval, so it loses maturity until it is on a
// day-scale schedule of that length again. A withdrawn word is never mature.
func IsStudyMature(p StudyProgress) bool {
	return !p.Withdrawn && p.Memory.State == StudyStateReview && p.Memory.ScheduledDays >= MatureDays
}

// TodayDone reports whether Today has nothing left: the finish line is reached,
// the day's Primer step holds nothing more, and no New-word batch on offer
// awaits an answer. A batch on offer must be taken or declined, including one
// offered after an earlier batch was taken. Once the learner has declined, Today
// offers no more, and a batch still takeable no longer holds Today open. The
// Primer step follows the same rule: an offered batch, or a taken batch's cards,
// holds Today open until answered; a declined batch does not. It is the one
// place the page, the Study run and the batch rules read the day's end.
func TodayDone(today StudyToday, ledger StudyBatchLedger, offerOnHand bool, primer StudyPrimerToday) bool {
	return today.Finished && !primer.Awaiting() && (!offerOnHand || ledger.Declined > 0)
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
