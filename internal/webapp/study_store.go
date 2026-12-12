package webapp

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyStore is the Study page's view of the learner's stream, Study material
// and Study progress, and the writes that take a New-word batch and grade a
// card. Both the PostgreSQL store and the fixtures store satisfy it
// (ADR 0088).
type StudyStore interface { //nolint:interfacebloat // the Study page's store is one seam over progress, batches, grades, corrections and reports
	CountStudyMaterial(ctx context.Context, owner, language string) (domain.StudyMaterialCounts, error)
	// CountOfferableStudyMaterial is, by kind, the language's ready new items a
	// future batch could still offer, in one aggregate read: not in study, not
	// held by an open Wrong-word report and not Discarded. Idioms count only
	// when idioms is true.
	CountOfferableStudyMaterial(ctx context.Context, owner, language string, idioms bool) (domain.StudyWaitingCounts, error)
	// GetStudyStream is what orders the stream preparation and batches are chosen
	// from: the candidates and the Current reading's coverage; the domain orders
	// them. ListCurrentStudyMaterial, with it, is in StudyCorrectionsStore.
	GetStudyStream(ctx context.Context, owner, language string) (domain.StudyStream, error)
	// GetStudyStreamAmong is the same fact for the given identities only,
	// without reading the library's other candidates.
	GetStudyStreamAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (domain.StudyStream, error)
	// ListStudyCandidatesAmong is the candidate read alone for the given
	// identities, without the language-wide reading signals, so a caller that
	// needs both reads each once (Keep going's score and reason).
	ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error)
	// ListStudyFrequencyForms reads the distinct Corpus surface forms of the
	// given identities for the Study frequency floor (ADR 0160).
	ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	// StudyFrequencyTable is the language's frequency table for the floor: the
	// embedded tables unless the store was given a test's small one.
	StudyFrequencyTable(language string) domain.StudyFrequencyTable
	// StudyReadingSignals is the reading facts that place new words in tiers: the
	// language-wide resolved Lookup counts, the Current reading's upcoming counts
	// and every Book's Read text.
	StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error)
	// StudyPrimerSignals is the Primer horizon of the language's Primer source
	// Book: each word's count and first position within the next PrimerHorizon
	// word tokens (ADR 0178 §3). It is empty without a Started Book whose
	// current analysis has ready upcoming text. IdentityEncounters and
	// IdentityLookupCounts are the two facts Primer selection reads of the
	// learner's reading.
	StudyPrimerSignals(ctx context.Context, owner, language string) (domain.StudyPrimerSignals, error)
	IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error)
	IdentityLookupCounts(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]int64, error)
	// StudyPrimerBatchLedger is the day's Primer batches by outcome.
	// RecordStudyPrimerBatchOffer returns the day's open offer, recording one
	// when none is open, and TakeStudyPrimerBatch marks it taken and writes its
	// cards. DeclineStudyPrimerBatch marks it declined. The take and decline
	// carry the day's cap; domain.ErrStudyBatchLimit means it is reached.
	StudyPrimerBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyPrimerBatchLedger, error)
	RecordStudyPrimerBatchOffer(ctx context.Context, owner, language, studyDay string, now time.Time) (domain.StudyPrimerBatch, error)
	TakeStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error)
	DeclineStudyPrimerBatch(ctx context.Context, owner, language string, now time.Time, batchLimit int, batchID string) error
	// ListStudyPrimerCards is the cards of the language's taken Primer batches
	// on a Study day, oldest batch first. ListStudyPrimerCardRecords is every
	// card of the language with its batch's Study day and first answer, the
	// facts Primer selection takes from the card rows across Study days
	// (ADR 0178 §5). AnswerStudyPrimerCard records one card's first answer, or
	// a later one; a completed card is domain.ErrStudyStale.
	ListStudyPrimerCards(ctx context.Context, owner, language, studyDay string) ([]domain.StudyPrimerCard, error)
	ListStudyPrimerCardRecords(ctx context.Context, owner, language string) ([]domain.StudyPrimerCardRecord, error)
	AnswerStudyPrimerCard(ctx context.Context, owner, language, cardID string, answer domain.StudyGrade, now time.Time) error
	// StudyPlacement is the tier the reading signals place one word in, and the
	// counts that earned it: the same placement StudyReadingSignals gives, read
	// by counting only that word in the upcoming text.
	StudyPlacement(ctx context.Context, owner string, item domain.StudyItem) (domain.StudyPlacement, error)
	// StudyReadText is every Book's Read text, so material prepared before a
	// Book was Started is not offered from outside it (spec #3261, #3349).
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
	// ListStudyReviewContexts is the language's Review contexts, oldest first;
	// progressID restricts them to one word, and empty reads every word.
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	// StudyWordsInStudy reports which of the given words the learner has Study
	// progress in, without reading the language's other words.
	StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error)
	// StudyLanguageStatuses is the Study status the learner chose per language;
	// a language with none is absent and is Acquiring. SetStudyLanguageStatus
	// records one and changes nothing else (ADR 0145).
	StudyLanguageStatuses(ctx context.Context, owner string) (map[string]domain.StudyStatus, error)
	SetStudyLanguageStatus(ctx context.Context, owner, language string, status domain.StudyStatus, now time.Time) error
	// StudyLanguagePriorities is the position the learner gave each study
	// language; a language not placed is absent. SetStudyLanguagePriorities
	// records positions together and changes no status (ADR 0145).
	StudyLanguagePriorities(ctx context.Context, owner string) (map[string]int, error)
	SetStudyLanguagePriorities(ctx context.Context, owner string, positions map[string]int, now time.Time) error
	// CountStudyReviewsDue is how many reviews are still due on the Study day
	// containing now: the count Today's finish line holds, read as one count.
	CountStudyReviewsDue(ctx context.Context, owner, language string, now time.Time) (int, error)
	// CountStudyReviewsDueByLanguage is that count for every language with some,
	// in one read; a language with none is absent.
	CountStudyReviewsDueByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error)
	// StudyBatchLedger reports the batches offered, taken and declined on a
	// Study day. RecordStudyBatchOffer raises the offered count, never lowers it.
	StudyBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyBatchLedger, error)
	RecordStudyBatchOffer(ctx context.Context, owner, language, studyDay string, offered int) error
	// TakeStudyBatch introduces the words of one batch, and DeclineStudyBatch
	// introduces none. Either returns domain.ErrStudyBatchLimit when the day's
	// batches are all answered.
	TakeStudyBatch(ctx context.Context, owner, language, studyDay string, now time.Time, batchLimit int, words []domain.StudyBatchItem) ([]domain.StudyProgress, error)
	DeclineStudyBatch(ctx context.Context, owner, language, studyDay string, batchLimit int) error
	// IntroduceStudyWord introduces one word from its ready Study material, new
	// and due now, without taking a batch slot: a Keep going introduction. A
	// carried-over word is taken again rather than introduced. A word whose
	// material is no longer ready, or that is already in study, held or
	// discarded, is domain.ErrNotFound.
	IntroduceStudyWord(ctx context.Context, owner, language string, now time.Time, word domain.StudyBatchItem) (domain.StudyProgress, error)
	// ListCorpusSentences reads sentences with their tokens, which an Idiom
	// card's matched words are taken from.
	ListCorpusSentences(ctx context.Context, owner, corpusID string, ordinals []int64) (map[int64]analyzer.Sentence, error)
	StudyGradeStore
	StudyReportStore
	StudyDiscardStore
	StudyDiscardUndoStore
	StudyEvidenceStore
	StudyMaterialPlacementStore
	StudyScreeningStore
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
// StudyEvidenceForms is the same forms alone. Review-context preparation ranks
// against it, and Keep going weighs and names the Distinct form a ready context
// would show (ADR 0165 decisions 3-4).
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
	// StudyOccurrenceState says whether a reported occurrence is still in the
	// current analysis of its Book, and whether the learner excluded or
	// corrected it.
	StudyOccurrenceState(ctx context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error)
}

// Study is the seam through which the page asks for Study material to be
// prepared ahead. It only enqueues durable work: a page request never calls a
// provider (ADR 0134 §8).
type Study interface {
	EnqueueStudyPreparation(ctx context.Context, owner, language string) error
	// EnqueueWithdrawnReview asks for the learner's withdrawn words in the
	// language to be checked against current evidence by a durable job, after
	// a change that may have brought their evidence back.
	EnqueueWithdrawnReview(ctx context.Context, owner, language string) error
	// EnqueueReviewContextPreparation asks for one Review context ahead for the
	// mature words whose next review is due by the end of the next Study day.
	EnqueueReviewContextPreparation(ctx context.Context, owner, language string) error
	// PlanReviewContexts asks for a Review context for at most limit of the given
	// Mature words that still need one, in the order given: the leading
	// candidates Keep going scored as if their context were ready (ADR 0164
	// decision 4).
	PlanReviewContexts(ctx context.Context, owner, language string, words []domain.StudyProgress, limit int) error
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
	UndoStudyDiscard(ctx context.Context, owner, id string) error
	StudyDiscardUndoable(ctx context.Context, owner, id string) (domain.StudyDiscard, bool, error)
}
