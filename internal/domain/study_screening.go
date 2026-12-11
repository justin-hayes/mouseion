package domain

import "sort"

// ScreeningPageSize is how many words a Screening page shows (ADR 0179 §1). It
// is provisional and the same for every language.
const ScreeningPageSize = 40

// StudyScreeningCandidate is one effective vocabulary identity and the facts
// Screening decides on (ADR 0179 §3). The store supplies the Corpus facts; the
// caller supplies the learner state and the language's status and frequency
// table, so the rule is pure and every reader gives the same answer.
type StudyScreeningCandidate struct {
	StudyItem
	// Occurrences is the identity's Personal analyzed-Book occurrences, the
	// second order key.
	Occurrences int64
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
}

// StudyScreeningEligible reports whether a word may be screened (ADR 0179 §3):
// a word (never an Idiom) of an analyzable part of speech, in an Acquiring
// language with frequency data, above the Study frequency floor, with no Study
// progress, not Discarded or held, and met at least once in Read text. Not yet
// is added by the next ticket.
func StudyScreeningEligible(candidate StudyScreeningCandidate, status StudyStatus, table StudyFrequencyTable) bool {
	if candidate.IsIdiom() || !studyScreeningAnalyzablePOS(candidate.UPOS) {
		return false
	}
	if status != StudyStatusAcquiring || len(table) == 0 {
		return false
	}
	if candidate.InStudy || candidate.Held || candidate.Discarded || !candidate.InReadText {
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

// OrderStudyScreening orders words for a Screening page (ADR 0179 §4): summed
// External frequency evidence highest first, then Personal analyzed-Book
// occurrences, then ADR 0156's deterministic key. The reading tiers play no
// part. The input is not modified.
func OrderStudyScreening(candidates []StudyScreeningCandidate, table StudyFrequencyTable) []StudyScreeningCandidate {
	ordered := append([]StudyScreeningCandidate{}, candidates...)
	totals := make(map[StudyItem]float64, len(ordered))
	for _, candidate := range ordered {
		totals[candidate.StudyItem] = StudyFrequencyTotal(candidate.StudyItem, candidate.Forms, table)
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if totals[a.StudyItem] != totals[b.StudyItem] {
			return totals[a.StudyItem] > totals[b.StudyItem]
		}
		if a.Occurrences != b.Occurrences {
			return a.Occurrences > b.Occurrences
		}
		return studyKeyBefore(StudyCandidate{StudyItem: a.StudyItem}, StudyCandidate{StudyItem: b.StudyItem})
	})
	return ordered
}
