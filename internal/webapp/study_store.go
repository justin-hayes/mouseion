package webapp

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyStore is the wiring composite the dependency wiring passes as one store
// value to every Study handler group (ADR 0088). It carries each family's
// aggregate and the narrow stores no family absorbed, and declares no method of
// its own; no handler takes it, each takes the seam it calls.
type StudyStore interface {
	studyWiringStore
	studyOverviewStore
	primerStore
	studySessionBatchStore
	studyStatusStore
}

// studyWiringStore groups the narrow stores the composite still carries so
// wiring passes one value (ADR 0088). It exists only to keep the composite
// within interfacebloat's ten entries; no handler takes it, and each store it
// embeds has its own consumers.
type studyWiringStore interface {
	StudyReportStore
	StudyDiscardStore
	StudyDiscardUndoStore
	StudyMaterialPlacementStore
	StudyScreeningStore
	StudyEvidenceStore
	// studyFrequencyFormsStore is the Frequency forms and Book Lookups seam
	// (study_frequency_forms.go).
	studyFrequencyFormsStore
	// studyProductionChoiceStore is the Production choice read and write seam
	// (study_production_choices.go).
	studyProductionChoiceStore
}

// StudyScreeningStore is the Screening page's read and write (ADR 0179 §3-7):
// the words the learner could screen, with the Corpus facts the domain rule
// decides on, and a confirmed page's answers. The read never reads Study
// material, sentences, Glosses or the New-word reason.
type StudyScreeningStore interface {
	ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error)
	// RecordStudyScreeningPage stores a confirmed page's still-eligible words
	// in one transaction: each is Already known unless it is listed in NotYet.
	// It returns the words it skipped because they are no longer eligible.
	RecordStudyScreeningPage(ctx context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error)
	// CountStudyScreenedWords is how many words the learner has answered
	// Already known on a Screening page in the language.
	CountStudyScreenedWords(ctx context.Context, owner, language string) (int, error)
}

// StudyMaterialPlacementStore is where each current ready material's
// introducing occurrence sits in its Book's reading order, so the page can check
// it against Read text (spec #3261, #3349).
type StudyMaterialPlacementStore interface {
	ListStudyMaterialPositions(ctx context.Context, owner, language string) (map[string]domain.StudyMaterialPosition, error)
}

// StudyEvidenceStore is the Study evidence page's language-wide read: every
// Encounter and resolved Lookup with its moment and written form, and each
// word's Study history, computed from current facts and stored nowhere (#3272).
// StudyEvidenceForms is the same forms alone; Review-context preparation ranks
// against it (ADR 0165 decisions 3-4).
type StudyEvidenceStore interface {
	StudyEvidence(ctx context.Context, owner, language string) (domain.StudyEvidenceFacts, error)
	StudyEvidenceForms(ctx context.Context, owner, language string) (domain.StudyEvidenceForms, error)
}

// StudyGradeStore is the Today card: the word that is due, and grading it.
type StudyGradeStore interface {
	// NextStudyCard is the earliest due word, or domain.ErrNotFound.
	NextStudyCard(ctx context.Context, owner, language string, now time.Time) (domain.StudyCard, error)
	// NextStudyCardAmong is NextStudyCard choosing only among the given words,
	// so Today can leave out a word it does not show.
	NextStudyCardAmong(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) (domain.StudyCard, error)
	// RecordStudyGrade appends the review-log row and updates the word's
	// state; a card already graded is domain.ErrStudyStale.
	RecordStudyGrade(ctx context.Context, owner string, record domain.StudyGradeRecord) error
	// RecordStudyAlreadyKnown stores the Already-known answer on an
	// introduction as an event, never a grade, with the word's new state; an
	// introduction already answered is domain.ErrStudyStale.
	RecordStudyAlreadyKnown(ctx context.Context, owner string, record domain.StudyAlreadyKnownRecord) error
	// ListStudyReviewLog is a word's graded reviews, oldest first. An
	// Already-known answer is not among them: it is never a grade.
	ListStudyReviewLog(ctx context.Context, owner, progressID string) ([]domain.StudyReviewLog, error)
	// ListStudyProduction is the language's Production progress, read to choose
	// a Production card for a Mature word (ADR 0166).
	ListStudyProduction(ctx context.Context, owner, language string) ([]domain.ProductionProgress, error)
	// ListStudyProductionSentenceUses is, by Production progress ID, each
	// sentence the word's production log has shown and when a Production card
	// last showed it. It is the card's rotation (ADR 0166 decision 3).
	ListStudyProductionSentenceUses(ctx context.Context, owner, language string) (map[string][]domain.StudyProductionSentenceUse, error)
	// RecordStudyProductionGrade appends the production review-log row and
	// creates or updates the word's Production progress; a card already graded
	// is domain.ErrStudyStale.
	RecordStudyProductionGrade(ctx context.Context, owner string, record domain.StudyProductionGradeRecord) error
	StudyCorrectionsStore
}

// StudyCorrectionsStore is the surface that lets Study react to a Lemma
// correction, an Occurrence exclusion or an Analysis update (ADR 0134 §6).
type StudyCorrectionsStore interface {
	// ListStudyOccurrences reads the occurrences that resolve to a word's
	// identity under current evidence; GetStudyMaterial reads the material a
	// word was introduced in.
	ListStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	// FindStudyOccurrences is the correction check's cheaper read: the source
	// when it still resolves to the identity, else one valid occurrence, so its
	// cost does not grow with how often the word occurs.
	FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	// SupersedeStudyMaterial replaces a word's material so it is prepared
	// again, and SetStudyWordWithdrawn withdraws a word or returns it, keeping
	// its progress.
	SupersedeStudyMaterial(ctx context.Context, owner, materialID string) error
	SetStudyWordWithdrawn(ctx context.Context, owner, progressID string, withdrawn bool, now time.Time) error
	// CompleteStudyReintroductions moves each word whose new material is ready
	// onto it, and withdraws one whose new material cannot be prepared.
	CompleteStudyReintroductions(ctx context.Context, owner, language string, now time.Time) error
	// CompleteStudyRefreshes moves each word onto its ready refresh after an
	// Analysis update changed its sentence, keeping its schedule and correction
	// time. A refresh whose preparation failed is not applied (ADR 0154).
	CompleteStudyRefreshes(ctx context.Context, owner, language string, now time.Time) error
	// StudyOccurrenceLocator completes an occurrence with the unit and token
	// span an Analysis update carries decisions across runs by, and
	// RelocateStudyMaterial names where a word's material now comes from when an
	// Analysis update re-published its introducing occurrence unchanged.
	StudyOccurrenceLocator(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error)
	RelocateStudyMaterial(ctx context.Context, owner, materialID string, ref domain.StudyOccurrenceRef) error
}

// StudyReportStore is the Study report part of the Study store (ADR 0135). A
// report is of the sentence the learner was shown: the word's current Study
// material, or the Review context it rotated to, and the store copies the
// reported occurrence from it. An open Wrong-word report holds the word, which
// ListStudyProgress reports as Held. CreateStudyReport returns the open report
// when the same material is reported twice, and domain.ErrStudyStale for a card
// answered since it was shown. EndStudyReport ends a report whose occurrence was
// repaired or is gone, releasing a Wrong-word report's word at the start of the
// next Study day, DismissStudyReport ends a Wrong-word report without a
// repair and moves the word's due time by the time it was held, and
// UndoStudyReport restores an Unsuitable-context report's word; it is
// domain.ErrStudyStale once another Study action followed.
type StudyReportStore interface {
	CreateStudyReport(ctx context.Context, owner string, record domain.StudyReportRecord) (domain.StudyReport, error)
	GetStudyReport(ctx context.Context, owner, id string) (domain.StudyReport, error)
	GetOpenStudyReport(ctx context.Context, owner, language, progressID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	// GetOpenStudyReportOfMaterial finds the open report of the kind on a Study
	// material, including one whose word has no Study progress left.
	GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
	// ListOpenWrongWordReportsForBook is what the Book's Lemma review lists next
	// to its Lemma review flags.
	ListOpenWrongWordReportsForBook(ctx context.Context, owner, bookID string) ([]domain.StudyReport, error)
	StudyReportEndingStore
	// StudyReportUndoable is whether Undo is still offered: the report is open
	// and no other Study action followed.
	StudyReportUndoable(ctx context.Context, owner, id string) (bool, error)
	StudyReportEvidenceStore
}

// StudyReportEndingStore is how a report ends. RetireClosedStudyReports ends, as
// retired, the learner's open Unsuitable-context reports in the language whose
// Undo window has closed because another Study action followed; their sentences
// stay retired.
type StudyReportEndingStore interface {
	EndStudyReport(ctx context.Context, owner, id string, reason domain.StudyReportEnd, now time.Time) error
	DismissStudyReport(ctx context.Context, owner, id string, now time.Time) error
	UndoStudyReport(ctx context.Context, owner, id string, now time.Time) error
	RetireClosedStudyReports(ctx context.Context, owner, language string, now time.Time) error
}

// StudyReportEvidenceStore is what Study reports leave on the word's evidence
// and what current evidence says of a reported occurrence: the occurrences open
// Unsuitable-context reports retired, read when material and Review contexts
// are chosen, and the state reconciliation ends a report by.
type StudyReportEvidenceStore interface {
	// ListRetiredStudyOccurrences names the occurrences the word's
	// Unsuitable-context reports not ended as undone retired as its context.
	ListRetiredStudyOccurrences(ctx context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error)
	// ListRetiredStudyOccurrencesOfWord is the same by the word's vocabulary
	// identity, for material preparation, which knows no progress row.
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	// ListRetiredStudyMaterialIDs returns the given materials whose sentence a
	// non-undone Unsuitable-context report retired for the word's identity, so
	// a Primer card step leaves a reported card out and Undo returns it.
	ListRetiredStudyMaterialIDs(ctx context.Context, owner string, materialIDs []string) (map[string]bool, error)
	// StudyOccurrenceState says whether a reported occurrence is still in the
	// current analysis of its Book, and whether the learner excluded or
	// corrected it.
	StudyOccurrenceState(ctx context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error)
}

// Study is the seam through which the page asks for Study material to be
// prepared ahead. It only enqueues durable work: a page request never calls a
// provider (ADR 0134 §8).
//
//nolint:interfacebloat // the one Study service seam pages call for preparation, planning and forecast.
type Study interface {
	EnqueueStudyPreparation(ctx context.Context, owner, language string) error
	// EnqueuePrimerPreparation asks for Study material for every unready
	// qualifying Primer word within span, once per word: the queueing a Primer
	// session start with a longer span does (ADR 0190 §8).
	EnqueuePrimerPreparation(ctx context.Context, owner, language string, span int) error
	// EnqueueReviewContextPreparation asks for one Review context ahead for the
	// mature words whose next review is due by the end of the next Study day.
	EnqueueReviewContextPreparation(ctx context.Context, owner, language string) error
	// EnsureStudyDayPlan makes or reads the learner's daily plan for the
	// language and Study day containing now (ADR 0193 §2, §11).
	EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error)
	// TopUpStudyDayPlanNewWords tops today's plan up to New words a day from
	// candidates whose material has since become ready, until the first card
	// has been shown (ADR 0193 §6).
	TopUpStudyDayPlanNewWords(ctx context.Context, owner, planID string, now time.Time) (domain.StudyDayPlan, error)
	// SwapStaleStudyDayPlanNewWord swaps an unshown stale planned new word at
	// its turn for the next ready candidate, in place (ADR 0193 §6).
	SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error)
	// PresentStudyDayPlanNewWord serves a planned new-word entry as Today's
	// card, binding its progress and material and marking it shown (ADR 0193
	// §4, §5).
	PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error)
	// SetStudyNewWordsPerDay records the New words a day setting and amends
	// today's plan in the same operation (ADR 0193 §6, §9).
	SetStudyNewWordsPerDay(ctx context.Context, owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error
	// SetNoNewWordsToday sets or undoes No new words today on today's plan
	// (ADR 0193 §6, §9).
	SetNoNewWordsToday(ctx context.Context, owner, language string, disabled bool, now time.Time) error
	// SetStudyStatus records the language's Study status and ensures and amends
	// today's plan in the same operation (ADR 0193 §3, §6, §9).
	SetStudyStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	// StudyReviewForecast returns tomorrow's forecast count: recognition and
	// Production reviews due on the next Study day (ADR 0193 §9).
	StudyReviewForecast(ctx context.Context, owner, language string, now time.Time) (int, error)
	// IdiomCandidates are the language's Idioms in the stream, with their
	// Corpus candidate counts; none while the language's idiom switch is off.
	IdiomsActive(language string) bool
	IdiomCandidates(ctx context.Context, owner, language string) ([]domain.StudyCandidate, error)
	// ReviewIdiom checks an Idiom in study against current evidence and applies
	// what that requires; it reports whether the Idiom's progress or material
	// changed (ADR 0137 §5).
	ReviewIdiom(ctx context.Context, owner string, word domain.StudyProgress, now time.Time) (bool, error)
	// KeepIdiomReviewable returns an Idiom waiting for new material to its last
	// material while the language's idiom switch is off, so it is still reviewed.
	KeepIdiomReviewable(ctx context.Context, owner string, word domain.StudyProgress) (bool, error)
}

// StudyDiscardStore is the Study discard part of the Study store (ADR 0146). A
// discard is the learner's answer that Study never offers an item. The store
// locks the word the card showed, so DiscardStudyItem of a card answered or
// replaced since is domain.ErrStudyStale and a repeat of a discard that
// removed the word's never-graded progress returns that discard.
// DiscardStudyPrimerCard is the same answer from a Primer card, by vocabulary
// identity: priming writes no Study progress, so the discard removes none and
// Undo only lifts it.
// ListStudyDiscards is the language's discards, oldest first.
// RestoreStudyDiscard deletes a discard so Study may offer the item again; one
// that kept its Study progress has its due time moved later by the time it was
// discarded. A discard that is missing, foreign or restored is ErrNotFound.
type StudyDiscardStore interface {
	DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error)
	DiscardStudyPrimerCard(ctx context.Context, owner, language, cardID string, now time.Time) (domain.StudyDiscard, error)
	ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error)
	RestoreStudyDiscard(ctx context.Context, owner, id string, now time.Time) error
}

// StudyDiscardUndoStore is the Undo of a discard (ADR 0146). UndoStudyDiscard
// reverses the discard as if it never happened, putting a word whose
// never-graded progress it removed back into its batch; it is
// domain.ErrStudyStale once another Study action of the learner in the language
// followed. StudyDiscardUndoable returns the discard while Undo is offered.
type StudyDiscardUndoStore interface {
	UndoStudyDiscard(ctx context.Context, owner, id string, now time.Time) error
	StudyDiscardUndoable(ctx context.Context, owner, id string) (domain.StudyDiscard, bool, error)
}
