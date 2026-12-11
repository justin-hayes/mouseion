package domain

import (
	"sort"
	"time"
)

// ScreeningPageSize is how many words a Screening page shows (ADR 0179 §1). It
// is provisional and the same for every language.
const ScreeningPageSize = 40

// ScreeningFirstReviewsPerDay is the most screened first reviews a Study day
// takes (ADR 0179 §7). It is provisional and the same for every language.
const ScreeningFirstReviewsPerDay = 40

// StudyScreeningCandidate is one effective vocabulary identity and the facts
// Screening decides on (ADR 0179 §3). The store supplies the Corpus facts; the
// caller supplies the learner state and the language's status and frequency
// table, so the rule is pure and every reader gives the same answer.
type StudyScreeningCandidate struct {
	StudyItem
	// Occurrences is the identity's Personal analyzed-Book occurrences, the
	// part-of-speech share's numerator and the second order key (ADR 0181).
	Occurrences int64
	// LemmaOccurrences is the Personal analyzed-Book occurrences of the
	// identity's lemma under every part of speech, including ones Screening
	// never offers and occurrences that are not Eligible occurrences, over the
	// same Books and after the same confirmed occurrence decisions. It is the
	// denominator of the part-of-speech share (ADR 0181 §1).
	LemmaOccurrences int64
	// Forms are the identity's distinct Corpus surface forms, which the floor
	// sums with the lemma (ADR 0160).
	Forms []string
	// InReadText is whether the identity occurs in the learner's Read text.
	InReadText bool
	// InStudy is whether the learner has Study progress in the identity,
	// withdrawn included.
	InStudy bool
	// Held is whether an open Wrong-word report holds the identity.
	Held bool
	// Discarded is whether the learner discarded the identity.
	Discarded bool
	// NotYet is whether the learner answered the identity Not yet on a
	// Screening page. Such a word never returns to Screening (ADR 0179 §9).
	NotYet bool
}

// StudyScreeningEligible reports whether a word may be screened (ADR 0179 §3):
// a word (never an Idiom) of an analyzable part of speech, in an Acquiring
// language with frequency data, above the Study frequency floor, with no Study
// progress, not Discarded, held or answered Not yet, and met at least once in
// Read text.
func StudyScreeningEligible(candidate StudyScreeningCandidate, status StudyStatus, table StudyFrequencyTable) bool {
	if candidate.IsIdiom() || !studyScreeningAnalyzablePOS(candidate.UPOS) {
		return false
	}
	if status != StudyStatusAcquiring || len(table) == 0 {
		return false
	}
	if candidate.InStudy || candidate.Held || candidate.Discarded || candidate.NotYet || !candidate.InReadText {
		return false
	}
	return !StudyFrequencyBelowFloor(candidate.StudyItem, candidate.Forms, table)
}

// studyScreeningAnalyzablePOS is the parts of speech Screening offers. It
// mirrors selection.DefaultConfig's AllowedPOS, which domain cannot import
// without a cycle; the candidate read already applies the same rule, so this
// check is the rule's own statement rather than the only guard.
func studyScreeningAnalyzablePOS(upos string) bool {
	switch upos {
	case "NOUN", "VERB", "ADJ", "ADV":
		return true
	}
	return false
}

// StudyScreeningReviewDay is one Study day's screened first reviews: how many
// words are scheduled on it and how many of those have already had their first
// review. Only the unreviewed ones count towards ScreeningFirstReviewsPerDay.
type StudyScreeningReviewDay struct {
	StudyDay  string
	Scheduled int
	Reviewed  int
}

// StudyScreeningAnswer is one confirmed Screening page waiting to be stored:
// the words the page showed, in Screening order, the ones the learner turned to
// Not yet, the ones they Discarded, and when the learner confirmed it. Every
// word of Words that is in neither other answer is Already known.
type StudyScreeningAnswer struct {
	Words      []StudyItem
	NotYet     []StudyItem
	Discarded  []StudyItem
	AnsweredAt time.Time
}

// StudyScreeningNotYet is a learner's Not yet answer on a Screening page
// (ADR 0179 §9): the word and when the page was confirmed. It claims nothing;
// the row only keeps the word out of Screening.
type StudyScreeningNotYet struct {
	OwnerID string
	StudyItem
	AnsweredAt time.Time
}

// StudyScreeningNotYetOnPage names the confirmed words the learner turned to
// Not yet. An answer for a word the confirmation skipped is ignored, because a
// page only answers the words it showed. Identities are compared as given; a
// caller normalizes them first.
func StudyScreeningNotYetOnPage(confirmed, notYet []StudyItem) map[StudyItem]bool {
	return studyScreeningAnswersOnPage(confirmed, notYet)
}

// StudyScreeningDiscardedOnPage names the confirmed words the learner answered
// Discard. An answer for a word the confirmation skipped is ignored, because a
// page only answers the words it showed. Identities are compared as given; a
// caller normalizes them first.
func StudyScreeningDiscardedOnPage(confirmed, discarded []StudyItem) map[StudyItem]bool {
	return studyScreeningAnswersOnPage(confirmed, discarded)
}

// studyScreeningAnswersOnPage keeps the answers that name a confirmed word.
func studyScreeningAnswersOnPage(confirmed, answers []StudyItem) map[StudyItem]bool {
	onPage := make(map[StudyItem]bool, len(confirmed))
	for _, item := range confirmed {
		onPage[item] = true
	}
	kept := make(map[StudyItem]bool, len(answers))
	for _, item := range answers {
		if onPage[item] {
			kept[item] = true
		}
	}
	return kept
}

// SpreadStudyScreeningFirstReviews gives each of words words, in Screening
// order, the start of the earliest Study day, from the next Study day on, that
// holds fewer than ScreeningFirstReviewsPerDay screened first reviews still
// awaiting their first review (ADR 0179 §7). load names the days that already
// hold screened words and how many of them have been reviewed; earlier days are
// history and never delay a new page.
func SpreadStudyScreeningFirstReviews(words int, load []StudyScreeningReviewDay, now time.Time) []time.Time {
	awaiting := make(map[string]int, len(load))
	for _, day := range load {
		waiting := max(day.Scheduled-day.Reviewed, 0)
		awaiting[day.StudyDay] += waiting
	}
	due := make([]time.Time, 0, words)
	for day := NextStudyDayStart(now); len(due) < words; day = NextStudyDayStart(day) {
		room := max(ScreeningFirstReviewsPerDay-awaiting[StudyDay(day)], 0)
		for range room {
			if len(due) == words {
				break
			}
			due = append(due, day)
		}
	}
	return due
}

// StudyScreeningPOSShare is an identity's part-of-speech share: its Personal
// analyzed-Book occurrences over those of its lemma under every part of speech
// (ADR 0181 §1). A lemma-wide total of zero or less gives a share of zero, so
// nothing divides by zero.
func StudyScreeningPOSShare(candidate StudyScreeningCandidate) float64 {
	if candidate.LemmaOccurrences <= 0 || candidate.Occurrences <= 0 {
		return 0
	}
	return min(float64(candidate.Occurrences)/float64(candidate.LemmaOccurrences), 1)
}

// StudyScreeningScore is the first Screening order key: the External frequency
// evidence of the lemma's own form, not summed with its surface forms,
// multiplied by the part-of-speech share (ADR 0181 §2). A lemma absent from the
// frequency table scores zero (ADR 0181 §4).
func StudyScreeningScore(candidate StudyScreeningCandidate, table StudyFrequencyTable) float64 {
	return StudyFrequencyTotal(candidate.StudyItem, nil, table) * StudyScreeningPOSShare(candidate)
}

// OrderStudyScreening orders words for a Screening page (ADR 0181, amending
// ADR 0179 §4): lemma frequency × part-of-speech share highest first, then
// Personal analyzed-Book occurrences, then ADR 0156's deterministic key. The
// reading tiers play no part, and the floor still sums the lemma's forms. The
// input is not modified.
func OrderStudyScreening(candidates []StudyScreeningCandidate, table StudyFrequencyTable) []StudyScreeningCandidate {
	ordered := append([]StudyScreeningCandidate{}, candidates...)
	scores := make(map[StudyItem]float64, len(ordered))
	for _, candidate := range ordered {
		scores[candidate.StudyItem] = StudyScreeningScore(candidate, table)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if scores[a.StudyItem] != scores[b.StudyItem] {
			return scores[a.StudyItem] > scores[b.StudyItem]
		}
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		return studyKeyBefore(StudyCandidate{StudyItem: a.StudyItem}, StudyCandidate{StudyItem: b.StudyItem})
	})
	return ordered
}
