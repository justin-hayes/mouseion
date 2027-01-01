package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// StudyReportKind is what a Study report says is wrong with a word's Study
// material (ADR 0135 §1).
type StudyReportKind string

const (
	// StudyReportWrongWord says the occurrence belongs to another vocabulary
	// identity. The word is held while the report is open.
	StudyReportWrongWord StudyReportKind = "wrong_word"
	// StudyReportUnsuitableContext says the identity is right but the context
	// does not teach the word's own meaning. The word is not held; the
	// reported sentence is retired as its context.
	StudyReportUnsuitableContext StudyReportKind = "unsuitable_context"
)

// ParseStudyReportKind reads a report kind from its stored or submitted name.
func ParseStudyReportKind(name string) (StudyReportKind, bool) {
	switch kind := StudyReportKind(name); kind {
	case StudyReportWrongWord, StudyReportUnsuitableContext:
		return kind, true
	}
	return "", false
}

// StudyReportEnd is how a Study report ended (ADR 0135 §2 and §3).
type StudyReportEnd string

const (
	// StudyReportEndCorrected and StudyReportEndExcluded: a Lemma correction or
	// an Occurrence exclusion was confirmed on the reported occurrence.
	StudyReportEndCorrected StudyReportEnd = "corrected"
	StudyReportEndExcluded  StudyReportEnd = "excluded"
	// StudyReportEndAnalysisUpdate: an Analysis update gave the occurrence
	// another effective vocabulary identity.
	StudyReportEndAnalysisUpdate StudyReportEnd = "analysis_update"
	// StudyReportEndOccurrenceGone: the occurrence no longer exists, for
	// example because its Book left the library.
	StudyReportEndOccurrenceGone StudyReportEnd = "occurrence_gone"
	// StudyReportEndDismissed: the learner dismissed a Wrong-word report.
	StudyReportEndDismissed StudyReportEnd = "dismissed"
	// StudyReportEndUndone: the learner undid an Unsuitable-context report.
	StudyReportEndUndone StudyReportEnd = "undone"
	// StudyReportEndRetired: the retired context is no longer relevant.
	StudyReportEndRetired StudyReportEnd = "retired"
)

// Repair reports whether the end is one the repair of the occurrence caused:
// a confirmed correction or exclusion, an Analysis update or a vanished
// occurrence. Dismissing and undoing have their own store operations.
func (e StudyReportEnd) Repair() bool {
	switch e {
	case StudyReportEndCorrected, StudyReportEndExcluded, StudyReportEndAnalysisUpdate, StudyReportEndOccurrenceGone, StudyReportEndRetired:
		return true
	case StudyReportEndDismissed, StudyReportEndUndone:
	}
	return false
}

// StudyReportNoteMax is the longest note, in characters, a report keeps.
const StudyReportNoteMax = 500

// CleanStudyReportNote trims a submitted note. It reports false for a note
// longer than StudyReportNoteMax.
func CleanStudyReportNote(note string) (string, bool) {
	note = strings.TrimSpace(note)
	return note, utf8.RuneCountInString(note) <= StudyReportNoteMax
}

// SameCueOccurrence reports whether two occurrences name the same sentence
// token in a card's cue: the Book, corpus, sentence and token.
func (r StudyOccurrenceRef) SameCueOccurrence(o StudyOccurrenceRef) bool {
	return r.BookID == o.BookID && r.CorpusID == o.CorpusID &&
		r.SentenceOrdinal == o.SentenceOrdinal && r.TokenOrdinal == o.TokenOrdinal
}

// StudyReportMatchesCue reports whether an open report is exactly the report a
// card's cue would make: the same material and reported sentence token.
func StudyReportMatchesCue(report StudyReport, materialID string, source StudyOccurrenceRef) bool {
	return report.MaterialID == materialID && report.Source.SameCueOccurrence(source)
}

// StudyReport is a learner's report that a sentence shown for a word is wrong
// (ADR 0135). It names the word, the material and the occurrence reported,
// copied from the sentence the card showed when the report was made. It is open
// until EndedAt.
type StudyReport struct {
	ID, OwnerID string
	StudyItem
	ProgressID, MaterialID string
	Kind                   StudyReportKind
	Note                   string
	// Source is the reported occurrence; it is also the retired (word,
	// occurrence) pair while an Unsuitable-context report is open.
	Source                     StudyOccurrenceRef
	Sentence, TargetWord       string
	Gloss, SentenceTranslation string
	// PreviousMaterialID, PreviousCorrectedAt, PreviousMeaningRefreshedAt and
	// PreviousLearnedMeaning are what Undo restores for an
	// Unsuitable-context report: the word's material, correction time, meaning
	// refresh time and learned meaning when it was reported. They are zero for
	// a Wrong-word report, which changes none of them.
	PreviousMaterialID         string
	PreviousCorrectedAt        time.Time
	PreviousMeaningRefreshedAt time.Time
	PreviousLearnedMeaning     string
	// PreviousLearnedCitations are the Learned meaning's citations when it was
	// reported, which Undo restores beside PreviousLearnedMeaning.
	PreviousLearnedCitations StudyCitations
	CreatedAt, EndedAt       time.Time
	EndReason                StudyReportEnd
}

// Open reports whether the report has not ended.
func (r StudyReport) Open() bool { return r.EndedAt.IsZero() }

// Retires reports whether the report retires its reported sentence as the
// word's context: an Unsuitable-context report not ended as undone (ADR 0135
// §3). Ending the report when the learner moves on keeps it retired.
func (r StudyReport) Retires() bool {
	return r.Kind == StudyReportUnsuitableContext && r.EndReason != StudyReportEndUndone
}

// Held reports whether the report holds its word: an open Wrong-word report.
func (r StudyReport) Held() bool { return r.Open() && r.Kind == StudyReportWrongWord }

// StudyReportRecord is a report ready to be stored. ExpectedReps is the number
// of grades the learner saw recorded when the card was shown, so a report of a
// card that has since been answered is rejected like a repeated grade
// (ErrStudyStale). The store copies the occurrence, sentence, Gloss and
// translation from the sentence the card showed. MaterialID is the material the
// learner was shown: when it is set, the report of a card whose material was
// replaced since is ErrStudyStale, and a repeat of a report open on that
// material returns the report.
//
// ContextKind and ReviewContextID name the sentence the card showed: the
// introducing material, or the Review context a Mature review rotated to
// (ADR 0157 §12). A Review-context report copies its sentence from the context
// and leaves the word's Study material alone; the material it names is still
// the word's current one.
//
// ExpectedProductionReps, StudyDayShown, PlanID, PlanItemID and PlanKind are
// the optional Production card cue: when ExpectedProductionReps is set (0 for
// a first Production attempt), the store also checks under the word's lock
// that the card's Production rep count still matches. The report may name the
// daily plan entry of the Production kind, which must still be active in the
// report's Study day, or name no plan entry when StudyDayShown is a Study day
// before the report's Study day, as a report after the Study day changed.
// StudyDayShown is empty for a report with no Production cue.
// ExpectedProductionReps nil leaves the cue unchecked, as a recognition card's
// report.
type StudyReportRecord struct {
	ProgressID             string
	MaterialID             string
	ContextKind            ReviewContextKind
	ReviewContextID        string
	ExpectedReps           int64
	Kind                   StudyReportKind
	Note                   string
	CreatedAt              time.Time
	ExpectedProductionReps *int64
	StudyDayShown          string
	PlanID                 string
	PlanItemID             string
	PlanKind               StudyDayPlanItemKind
}

// HasProductionCue reports whether the record names a Production card's cue.
func (r StudyReportRecord) HasProductionCue() bool {
	return r.ExpectedProductionReps != nil
}

// PlanRemoval says which of the reported word's active plan entries a report
// removes: the removal reason, whether only Production entries leave, and
// whether anything is removed (ADR 0193 §7). A Production card's Review-context
// report removes only its Production entries: the word's Study material is
// unaffected and nothing is re-introduced (ADR 0157 §12).
func (r StudyReportRecord) PlanRemoval() (reason StudyDayPlanRemovalReason, productionOnly, removes bool) {
	switch r.Kind {
	case StudyReportWrongWord:
		return StudyDayPlanRemovedHeld, false, true
	case StudyReportUnsuitableContext:
		if r.HasProductionCue() && r.ReviewContextID != "" {
			return StudyDayPlanRemovedReintroduced, true, true
		}
		return StudyDayPlanRemovedReintroduced, false, true
	}
	return "", false, false
}

// ValidProductionCue reports whether a record's Production cue is complete: a
// non-negative Production rep count and either the daily plan entry's ID, item
// ID and a Production plan entry kind, or no plan entry at all when the Study
// day shown is before the report's Study day. Naming only some plan fields is
// invalid. A record with no Production cue must name none of them and carry no
// Study day shown.
func (r StudyReportRecord) ValidProductionCue() bool {
	if !r.HasProductionCue() {
		return r.PlanID == "" && r.PlanItemID == "" && r.PlanKind == "" && r.StudyDayShown == ""
	}
	if *r.ExpectedProductionReps < 0 {
		return false
	}
	if r.PlanID == "" && r.PlanItemID == "" && r.PlanKind == "" {
		return StudyDayShownBefore(r.StudyDayShown, r.CreatedAt)
	}
	return r.PlanID != "" && r.PlanItemID != "" &&
		(r.PlanKind == StudyDayPlanProductionReview || r.PlanKind == StudyDayPlanFirstProduction)
}

// ValidContext reports whether the record names the sentence its ContextKind
// says: no context for the introducing material (or a card from before Review
// contexts), and a context exactly for a Review context.
func (r StudyReportRecord) ValidContext() bool {
	if r.ContextKind == "" {
		return r.ReviewContextID == ""
	}
	kind, ok := ParseReviewContextKind(string(r.ContextKind))
	if !ok {
		return false
	}
	return (kind == ReviewContextReview) == (r.ReviewContextID != "")
}

// StudyHeldDue is the due time of a word after its Wrong-word report ended
// without a repair: it moves later by the time it was held, so the report
// never makes the word overdue (ADR 0135 §2).
func StudyHeldDue(due, reportedAt, now time.Time) time.Time {
	if !now.After(reportedAt) {
		return due
	}
	return due.Add(now.Sub(reportedAt))
}

// StudyHeldIdentities names the words the open Wrong-word reports hold. A New-
// word batch passes them over, including a word the report left with no Study
// progress.
func StudyHeldIdentities(reports []StudyReport) []StudyItem {
	var held []StudyItem
	for _, report := range reports {
		if report.Held() {
			held = append(held, report.StudyItem)
		}
	}
	return held
}

// StudyOccurrenceState is what current evidence says about one occurrence a
// report names: whether it is still in the current analysis of its Book, and
// whether the learner excluded it or corrected its lemma.
type StudyOccurrenceState struct {
	Present, Excluded, Corrected bool
}

// EndReason is why a Wrong-word report of an occurrence that no longer resolves
// to the word's identity ends: the occurrence is gone, the learner excluded or
// corrected it, or an Analysis update gave it another identity.
func (s StudyOccurrenceState) EndReason() StudyReportEnd {
	switch {
	case !s.Present:
		return StudyReportEndOccurrenceGone
	case s.Excluded:
		return StudyReportEndExcluded
	case s.Corrected:
		return StudyReportEndCorrected
	}
	return StudyReportEndAnalysisUpdate
}
