// Package storecontract holds the scenarios that pin Current reading lifecycle,
// lemma review, Book visibility, Reading buckets, previously read
// import, and Classical catalog membership behavior. Each store adapter that
// carries contractual transitions (ADR 0088) implements Harness and runs every
// scenario, so the fixtures and PostgreSQL adapters are held to the same
// outcomes.
//
// The package shares only the domain and Classical catalog types. Adapters
// supply the transitions and the seeding through Harness; they do not share
// adapter-specific types with this package.
package storecontract

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
)

// Language is the study language every scenario reads and writes.
const Language = "de"

// GreekLanguage is the imported classical study language whose discriminated
// identities the grc scenarios exercise. It never shares readings, Reserved
// vocabulary or counts with Language.
const GreekLanguage = "grc"

// BookSeed describes the analyzed Book a scenario needs.
type BookSeed struct {
	// Language is the Book's chosen study language. The empty value is
	// Language, so every modern-language scenario is unchanged.
	Language string
	// Imported reports that the Book's analysis is an imported classical
	// annotation rather than a modern analysis, so its vocabulary is seeded as
	// analysis tokens and its run carries a non-UD syntax state.
	Imported bool
	// Vocabulary is the identities the Book's analysis contributes. A Start
	// freezes the eligible ones into the reading's snapshot.
	Vocabulary []domain.SnapshotIdentity
	// Unusable names identities in Vocabulary that the Book's analysis holds
	// only as gate-rejected fragments, so a gated Start must not freeze them.
	// An adapter that models the gate by omission simply leaves them out of the
	// snapshot vocabulary.
	Unusable []domain.SnapshotIdentity
	// Occurrences are the observed tokens the Book's analysis contributes to
	// lemma review, in sentence order. Each one becomes its own sentence.
	Occurrences []OccurrenceSeed
	// MetadataOnly reports a Book with no acquired source, as a chosen Book
	// looks before its EPUB is acquired.
	MetadataOnly bool
	// SourceIdentifier is the connectionless source-identifier alias EPUB
	// ingest matches the Book by through ResolveOrCreateBookForAcquisition.
	SourceIdentifier string
	// Unanalysed reports a Book whose source is acquired, with its content
	// revision and text, but with no analysis run: nothing is in effect.
	Unanalysed bool
	// Text is the analysed text the Book's current analysis was built from. Nil
	// is a single unit and no Document digest.
	Text *BookTextSeed
}

// BookTextSeed is the analysed text of a seeded Book: the Document digest of
// its current content revision and the snapshot's units in reading order.
type BookTextSeed struct {
	DocumentDigest string
	// AcceptedDigests are further Document digests the revision accepts
	// (ADR 0149), as a Library file with the same text leaves behind.
	AcceptedDigests []string
	Units           []UnitSeed
	// EPUB, when set, replaces Units: the Book's text is the EPUB's v2
	// extraction and its bytes are the content revision, so a Device position
	// can be located in it.
	EPUB []byte
}

// Snapshot is the seeded text as an adapter stores it: the full text, the
// units, and the structure the snapshot records. An EPUB seed is extracted
// under the v2 contract; the unit seeds are laid out by Extracted.
func (s BookTextSeed) Snapshot() (string, domain.ExtractedUnits, domain.SnapshotStructure, error) {
	if s.EPUB == nil {
		fullText, units := s.Extracted()
		return fullText, units, domain.SnapshotStructure{}, nil
	}
	extraction, err := epub.ExtractV2(s.EPUB)
	if err != nil {
		return "", domain.ExtractedUnits{}, domain.SnapshotStructure{}, err
	}
	return extraction.Book.FullText, extraction.Book.ExtractedUnits, extraction.Structure, nil
}

// UnitSeed is one unit of a seeded Book's text. An empty Title is a unit whose
// title is only its manifest ID.
type UnitSeed struct {
	// SpineIndex is the unit's raw spine position; spine items with no unit
	// leave gaps.
	SpineIndex int
	Title      string
	// Unselected marks the unit as front or back matter the learner's Study
	// leaves out. It still has a place in the text.
	Unselected bool
}

// Extracted lays the seeded units out as a valid snapshot and returns it with
// its full text, so an adapter can store it.
func (s BookTextSeed) Extracted() (string, domain.ExtractedUnits) {
	var fullText []rune
	units := make([]domain.ExtractedUnit, 0, len(s.Units))
	for order, seed := range s.Units {
		manifest := "item-" + strconv.Itoa(seed.SpineIndex)
		unit := domain.ExtractedUnit{
			Order: uint64(order), SpineIndex: uint64(seed.SpineIndex), ManifestID: manifest, //nolint:gosec // a seed's small non-negative indexes
			Title: seed.Title, TitleSource: domain.UnitTitleHeading, Text: "Text of " + manifest, Linear: true,
			MediaType: "application/xhtml+xml",
		}
		unit.ID = domain.EPUBUnitID(unit.SpineIndex, manifest)
		if seed.Title == "" {
			unit.Title, unit.TitleSource = manifest, domain.UnitTitleManifestID
		}
		if order > 0 {
			fullText = append(fullText, '\n', '\n')
		}
		unit.StartOffset = uint64(len(fullText))
		fullText = append(fullText, []rune(unit.Text)...)
		unit.EndOffset = uint64(len(fullText))
		units = append(units, unit)
	}
	return string(fullText), domain.ExtractedUnits{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1, Units: units}
}

// OccurrenceSeed is one observed token of a Book's analysis. LexicalDiscriminator
// is empty for modern-language tokens and scheme-qualified for source homographs
// such as morpheus:2. Dependency is the analyzer's syntactic relation; empty
// means root, and compound:prt marks a separable verb particle.
type OccurrenceSeed struct {
	Surface, Lemma                   string
	UPOS                             domain.UPOS
	LexicalDiscriminator, Dependency string
}

// DependencyOrRoot is the seed's syntactic relation, root when it leaves it
// empty.
func (seed OccurrenceSeed) DependencyOrRoot() string {
	if seed.Dependency == "" {
		return "root"
	}
	return seed.Dependency
}

// DeclaresUnusable reports whether the seed names identity as one the Book's
// analysis cannot gate, so a gated Start must not freeze it.
func (seed BookSeed) DeclaresUnusable(identity domain.SnapshotIdentity) bool {
	return slices.Contains(seed.Unusable, identity)
}

// Harness is what an adapter implements to run the scenarios. Store exposes the
// operations under test, which return the adapter's own errors; Seeds builds the
// facts a scenario needs and fails the test on error.
type Harness interface { //nolint:interfacebloat // the harness exposes one accessor per store surface under test
	Store() Store
	LemmaReview() LemmaReviewStore
	BookState() BookStateStore
	Classical() ClassicalStore
	Study() StudyStore
	StudyProgress() StudyProgressStore
	StudyDayPlan() StudyDayPlanStore
	StudyProduction() StudyProductionStore
	StudyProductionChoices() StudyProductionChoiceStore
	StudyLanguageSettings() StudyLanguageSettingStore
	StudyCorrections() StudyCorrectionsStore
	StudyReports() StudyReportStore
	StudyDiscards() StudyDiscardStore
	StudyScreening() StudyScreeningStore
	Positions() PositionStore
	Kosync() KosyncProgressStore
	Unlinked() UnlinkedDocumentStore
	Unlinks() DocumentUnlinkStore
	Lookups() LookupStore
	Highlights() HighlightStore
	PageVisits() PageVisitStore
	BookStatuses() BookStatusStore
	Seeds() Seeder
}

// BookStateStore is the Book bucket, My Books, and previously read import
// surface under test.
type BookStateStore interface {
	// GetBookDetail returns the Book with its projection bucket.
	GetBookDetail(owner, bookID string) (domain.MyBook, error)
	// CreateBook creates a To Read Book with active My Books membership,
	// refusing a Book the domain does not validate (spec #3543).
	CreateBook(book domain.Book) (domain.Book, error)
	// UpdateBookMetadata replaces a Book's title, author and Book language,
	// refusing a candidate the domain does not validate.
	UpdateBookMetadata(owner, bookID, title, author, languageTag string) (domain.Book, error)
	ImportPreviouslyRead(owner, bookID string, at time.Time) (domain.ReadingCompletion, error)
	// MarkBookPreviouslyRead records an unstarted To Read Book as Previously
	// read at the caller's completion time in one transition. It refuses any
	// other bucket with domain.ErrPreviouslyReadIneligible, and a replay or an
	// already read Book changes nothing.
	MarkBookPreviouslyRead(owner, bookID string, at time.Time) error
	// ResolveOrCreateBookForAcquisition is EPUB ingest's Book resolution. It
	// returns the Book the source identifier already names, or creates a Book
	// for it. The Book is To Read either way.
	ResolveOrCreateBookForAcquisition(owner, sourceIdentifier, language, title string) (string, error)
	// RecordEPUBAcquisitionFailure records the latest failed EPUB acquisition
	// for a Book, replacing any previous record.
	RecordEPUBAcquisitionFailure(record domain.EPUBAcquisitionFailureRecord) error
	// ClearEPUBAcquisitionFailure deletes a Book's failure after a successful
	// acquisition. A missing row is not an error.
	ClearEPUBAcquisitionFailure(owner, bookID string) error
}

// PositionStore is the Reading position surface under test. The position
// itself is read from the Book detail (BookStateStore.GetBookDetail), and its
// chapter from GetBookDetailWithChapter.
type PositionStore interface {
	// GetBookDetailWithChapter is GetBookDetail with the Reading position's
	// chapter, or the stable reason there is none. GetBookDetail carries
	// neither, so Study and the lists never pay for the text.
	GetBookDetailWithChapter(owner, bookID string) (domain.MyBook, error)
	// ResolvePositionAnchors is the River job's work for the Book: it anchors
	// every device report that has a chapter and no anchor yet, against the
	// Book's current analysis. Running it again changes nothing.
	ResolvePositionAnchors(owner, bookID string) error
	// PositionAnchorCount is how many position anchors the Book's reports have,
	// whatever analysis they were made against.
	PositionAnchorCount(owner, bookID string) (int, error)
}

// ClassicalStore is the built-in Classical catalog surface under test. Add
// creates one To Read Book per current Reading unit; the list is owner-scoped
// and resumes an existing Book rather than creating a duplicate.
type ClassicalStore interface {
	AddClassicalReadingUnits(owner string, readingUnitKeys []string) (classical.AddReport, error)
	// MarkClassicalReadingUnitPreviouslyRead records one current Reading unit as
	// read outside Mouseion. It creates the Book as Read or records the
	// completion on the existing one with a Previously read record, leaving it
	// in Reading for the preparation route.
	MarkClassicalReadingUnitPreviouslyRead(owner, readingUnitKey string) (domain.CatalogueReadResult, error)
	ListOwnedClassicalReadingUnits(owner string) ([]classical.OwnedReadingUnit, error)
	// ListStudyLanguages includes the languages of Books in My Books.
	ListStudyLanguages(owner string) ([]domain.StudyLanguage, error)
}

// StudyStore is the Study stream and Study material surface under test
// (ADR 0134). Candidates are unordered facts: the domain orders them. Material
// is owner-scoped and keyed by word; a word has one current record.
type StudyStore interface { //nolint:interfacebloat // the Study stream and Study material surface under test
	ListStudyCandidates(owner, language string) ([]domain.StudyCandidate, error)
	ListStudyCandidatesAmong(owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error)
	// ListStudyFrequencyForms is the distinct Corpus surface forms of each given
	// effective vocabulary identity, so the Study frequency floor can sum them
	// with the canonical lemma (ADR 0160). An identity with no eligible
	// occurrence is absent; an Idiom has no forms.
	ListStudyFrequencyForms(owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error)
	GetStudyStream(owner, language string) (domain.StudyStream, error)
	GetStudyStreamAmong(owner, language string, identities []domain.StudyItem) (domain.StudyStream, error)
	ListCurrentStudyMaterial(owner, language string) ([]domain.StudyMaterial, error)
	// StudyPrimerSignals is the Primer span of the language's Primer source
	// Book: each word's count and first position within the next span word
	// tokens (ADR 0178 §3, ADR 0190 §2). It is empty without a Started Book
	// whose current analysis has ready upcoming text.
	StudyPrimerSignals(owner, language string, span int) (domain.StudyPrimerSignals, error)
	GetStudyMaterial(owner, id string) (domain.StudyMaterial, error)
	CountStudyMaterial(owner, language string) (domain.StudyMaterialCounts, error)
	// ReserveStudyMaterial starts a word's material as pending. It reports
	// false when the word already has current material.
	ReserveStudyMaterial(owner string, identity domain.StudyItem) (string, bool, error)
	// RecordStudyMaterialReady and RecordStudyMaterialUnpreparable settle a
	// pending record; a missing, foreign or already settled record is
	// domain.ErrNotFound.
	RecordStudyMaterialReady(owner, id string, content domain.StudyMaterialReadyContent) error
	RecordStudyMaterialUnpreparable(owner, id, reason string) error
}

// StudyDayPlanStore is the daily plan surface under test (ADR 0193 §2, §5,
// §11): idempotent making, reading in position order, and the start/show marks.
//
//nolint:interfacebloat // one seam over daily plan making, amendment, presentation and forecast.
type StudyDayPlanStore interface {
	EnsureStudyDayPlan(owner, language string, now time.Time) (domain.StudyDayPlan, error)
	GetStudyDayPlan(owner, language, studyDay string) (domain.StudyDayPlan, error)
	CountIncompleteStudyDayPlanItemsByLanguage(owner string, now time.Time) (map[string]int, error)
	StartStudyDayPlan(owner, planID string, now time.Time) error
	ShowStudyDayPlanItem(owner, planID, itemID string, now time.Time) error
	RemoveStudyDayPlanItem(owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error
	TopUpStudyDayPlanNewWords(owner, planID string, now time.Time) (domain.StudyDayPlan, error)
	SwapStaleStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error)
	PresentStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyCard, error)
	// SetNoNewWordsToday sets or undoes No new words today on today's plan,
	// tombstoning or restoring unshown new words and re-spreading (ADR 0193 §6).
	SetNoNewWordsToday(owner, language string, disabled bool, now time.Time) error
	// SetStudyStatusAndReplan records the Study status and ensures and amends
	// today's plan in one operation (ADR 0193 §3, §6, §9).
	SetStudyStatusAndReplan(owner, language string, status domain.StudyStatus, now time.Time) error
	// StudyReviewForecast counts tomorrow's recognition and Production reviews
	// due on the next Study day (ADR 0193 §9).
	StudyReviewForecast(owner, language string, now time.Time) (int, error)
}

// StudyLanguageSettingStore is the Study status surface under test (ADR 0145).
type StudyLanguageSettingStore interface {
	// StudyLanguageStatuses is the status chosen per language; a language with
	// none is absent. SetStudyLanguageStatus records one.
	StudyLanguageStatuses(owner string) (map[string]domain.StudyStatus, error)
	SetStudyLanguageStatus(owner, language string, status domain.StudyStatus, now time.Time) error
	// StudyLanguagePriorities is the position placed per language; a language
	// not placed is absent. SetStudyLanguagePriorities records positions
	// together and changes no status.
	StudyLanguagePriorities(owner string) (map[string]int, error)
	SetStudyLanguagePriorities(owner string, positions map[string]int, now time.Time) error
	// StudyNewWordsPerDay is the language's New words a day setting; a NULL
	// column and no row read as the default 10, preserving an explicit 0.
	// SetStudyNewWordsPerDay records one and changes no status or priority.
	StudyNewWordsPerDay(owner, language string) (domain.StudyNewWordsPerDay, error)
	SetStudyNewWordsPerDay(owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error
}

// StudyProgressStore is the Study progress and review-log surface under test
// (ADR 0134): grading a card and reading its progress.
type StudyProgressStore interface { //nolint:interfacebloat // one seam over Study progress, its review log and its Review contexts
	// ListStudyProgress returns the words in study.
	ListStudyProgress(owner, language string) ([]domain.StudyProgress, error)
	// NextStudyCard is the earliest due word with its material, or
	// domain.ErrNotFound. RecordStudyGrade appends a review-log row and stores
	// the word's new state; a card graded twice is domain.ErrStudyStale.
	NextStudyCard(owner, language string, now time.Time) (domain.StudyCard, error)
	RecordStudyGrade(owner string, record domain.StudyGradeRecord) error
	ListStudyReviewLog(owner, progressID string) ([]domain.StudyReviewLog, error)
	// RecordStudyAlreadyKnown answers an introduction Already known: it stores
	// the Already-known event (never a review-log row) and the word's new
	// state. An introduction answered twice, or a card that is not an
	// introduction, is domain.ErrStudyStale.
	RecordStudyAlreadyKnown(owner string, record domain.StudyAlreadyKnownRecord) error
	ListStudyAlreadyKnownEvents(owner, language string) ([]domain.StudyAlreadyKnownEvent, error)
	// ListStudyReviewContexts returns the word's Review contexts, oldest first,
	// after the store has applied its usability rules. RecordStudyReviewContext
	// stores one assessed occurrence; a second row for the same occurrence is
	// domain.ErrReviewContextNotStored.
	ListStudyReviewContexts(owner, language, progressID string) ([]domain.ReviewContext, error)
	RecordStudyReviewContext(owner string, record domain.ReviewContextRecord) error
	// ListStudyPrimerCardRecords is every card with its batch's Study day and
	// first answer, the facts Primer selection reads across Study days.
	// AnswerStudyPrimerCard records the first answer or a later Got it; a card
	// answered twice is domain.ErrStudyStale, and another learner's is
	// domain.ErrNotFound.
	ListStudyPrimerCardRecords(owner, language string) ([]domain.StudyPrimerCardRecord, error)
	AnswerStudyPrimerCard(owner, language, cardID string, answer domain.StudyGrade, now time.Time) error
	// RevealStudyPrimerCard records that a card's front was turned; a card
	// answered Already known or Got it is domain.ErrStudyStale (ADR 0190 §5,
	// §7, §10).
	RevealStudyPrimerCard(owner, language, cardID string, now time.Time) error
	// StartStudyPrimerSession records a Primer session taken with its span and
	// writes its cards; StudyPrimerSession reads one named session, and
	// StudyPrimerSessionCards its cards in rank order (ADR 0190 §3, §10).
	StartStudyPrimerSession(owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error)
	StudyPrimerSession(owner, language, batchID string) (domain.StudyPrimerBatch, error)
	StudyPrimerSessionCards(owner, language, batchID string) ([]domain.StudyPrimerCard, error)
	// TakeStudyPrimerCardMaterial records the card word's current ready Study
	// material on a card holding none yet; a card holding material keeps it,
	// and a word with no current ready material leaves the card waiting. A
	// missing, foreign or wrong-language card is domain.ErrNotFound.
	TakeStudyPrimerCardMaterial(owner, language, cardID string, now time.Time) (domain.StudyPrimerCard, error)
	// RecordStudyPrimerChecklistPage confirms one Coming-up Checklist page in
	// one transaction: checked_at on every posted word, the pre-screen first
	// answer for Already known, the identity-keyed discard for Discard, and
	// Not yet left unanswered; stale posted words are skipped and counted.
	RecordStudyPrimerChecklistPage(owner, language, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error)
}

// StudyScreeningStore is the Screening page's read (ADR 0179 §3, ADR 0181): the
// effective vocabulary identities met in Read text, with their Personal
// analyzed-Book occurrences, their lemma's occurrences under every part of
// speech (the part-of-speech share's denominator) and the surface forms the
// frequency floor sums,
// leaving out a word the learner answered Not yet. The domain orders them and
// applies the remaining eligibility.
type StudyScreeningStore interface {
	ListStudyScreeningCandidates(owner, language string) ([]domain.StudyScreeningCandidate, error)
	// RecordStudyScreeningPage stores a confirmed page's still-eligible words
	// in one transaction: Already known unless listed in NotYet. It returns the
	// words it skipped.
	RecordStudyScreeningPage(owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error)
	// CountStudyScreenedWords is how many words the learner has screened.
	CountStudyScreenedWords(owner, language string) (int, error)
	// ListStudyPreScreenedWords is every word a Primer card first answered
	// Already known, with Study progress and the word's Read-text occurrences
	// (ADR 0190 §5, ADR 0194 §4).
	ListStudyPreScreenedWords(owner, language string) ([]domain.StudyPreScreenedWord, error)
	// RecordStudyPreScreenedEntrances stores the still-eligible words that
	// enter study now, sharing Screening's write path and first-review spread.
	RecordStudyPreScreenedEntrances(owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error)
}

// StudyProductionStore is the Production progress, log and grade surface under
// test (ADR 0166): a word's second FSRS memory, created by its first grade and
// never read by Study progress. The append-only trigger is SQL behavior with no
// contract seam; the migration test covers it. Deleting a word's Study progress
// takes its Production progress with it, as both stores show.
type StudyProductionStore interface {
	// ListStudyProduction returns each word's Production progress in the study
	// language, oldest first.
	ListStudyProduction(owner, language string) ([]domain.ProductionProgress, error)
	// RecordStudyProductionGrade appends the production review-log row and
	// stores the word's Production memory, creating the progress at a first
	// grade. A card graded twice is domain.ErrStudyStale; a word that is not
	// the learner's is domain.ErrNotFound.
	RecordStudyProductionGrade(owner string, record domain.StudyProductionGradeRecord) error
	// ListStudyProductionReviewLog returns a Production progress's graded
	// reviews, oldest first.
	ListStudyProductionReviewLog(owner, productionID string) ([]domain.StudyProductionReviewLog, error)
	// ListStudyProductionSentenceUses returns, by Production progress ID, each
	// sentence its log has shown and when a production card last showed it: the
	// word's Study material under introducing, a Review context under its own
	// id. It is the card's rotation, read from the log.
	ListStudyProductionSentenceUses(owner, language string) (map[string][]domain.StudyProductionSentenceUse, error)
}

// Store is the Current reading surface under test.
type Store interface {
	GetCurrentReadingAcrossLanguages(owner string) (domain.CurrentReading, error)
}

// LemmaReviewStore is the lemma review surface under test: occurrences and
// the previewed and confirmed vocabulary decisions.
type LemmaReviewStore interface {
	// ListLemmaReviewOccurrences returns the occurrences of surface in the
	// Book's current analysis, with any learner decision applied. An
	// empty surface returns every occurrence.
	ListLemmaReviewOccurrences(owner, bookID, surface string) ([]domain.LemmaReviewOccurrence, error)
	// ListCorpusLemmaReviewOccurrences returns the occurrences of one observed
	// form with one analyzer lemma in the current analysis of every Book of
	// the owner's My Books in the language, with any learner decision applied.
	ListCorpusLemmaReviewOccurrences(owner, language, surface, lemma string) ([]domain.LemmaReviewOccurrence, error)
	// ReadLemmaReviewProposal previews a proposal and returns the fingerprint a
	// confirm must present.
	ReadLemmaReviewProposal(proposal domain.LemmaReviewProposal) (domain.LemmaReviewPreview, error)
	// PutLemmaDecisionProposal confirms a previewed proposal against its
	// fingerprint and commits the decisions atomically.
	PutLemmaDecisionProposal(proposal domain.LemmaReviewProposal, expectedFingerprint string) error
}

// Seeder builds the learner, Book, and preparation facts a scenario starts from.
type Seeder interface {
	// Owner is the learner under test. OtherOwner is a second learner in the
	// same store whose learner state must never affect Owner.
	Owner() string
	OtherOwner() string

	// SeedBook creates an analyzed Book for owner and returns its ID.
	SeedBook(t *testing.T, owner string, seed BookSeed) string
	// SeedClassicalCatalog installs the Classical release the contract's Add
	// scenarios resolve Reading units from.
	SeedClassicalCatalog(t *testing.T)
	// SeedClassicalPreparationFailure records one settled preparation failure
	// for an already added Book. The adapter derives the Reading unit and
	// definition revision from the Book, exactly as a worker would.
	SeedClassicalPreparationFailure(t *testing.T, owner, bookID string, stage domain.BookPreparationStage)
	// SeedBookDocumentDigest gives the Book a content revision that carries the
	// Document digest. The revision is not the Book's current one, so the Book's
	// other revisions and digests are untouched.
	SeedBookDocumentDigest(t *testing.T, owner, bookID, digest string)
	// SeedBookAnalysis completes an analysis for a Book, as a worker publishing
	// one would: it becomes the Book's current analysis, replacing the one a Book
	// that was already analysed had.
	SeedBookAnalysis(t *testing.T, owner, bookID string)
	// SeedStudySentenceChange publishes another analysis of the Book that keeps
	// every token's locator (its unit and source span) and gives the sentence at
	// sentenceOrdinal new text, as an Analysis update that changed the sentence
	// boundaries does.
	SeedStudySentenceChange(t *testing.T, owner, bookID string, sentenceOrdinal int64, sentence string)
	// SeedDismissedDocument marks the owner's already pushed Document digest
	// dismissed, as dismissing an Unlinked document will.
	SeedDismissedDocument(t *testing.T, owner, digest string)
	// SeedLookupDecision makes the owner's Lookup at digest, word and time read
	// as resolution, as the resolve job would after the learner decision it
	// names: an occurrence with no identity (an exclusion) or a corrected one.
	// Adapters store the decision the resolution means, not the resolution.
	SeedLookupDecision(t *testing.T, owner, bookID, digest, word string, at time.Time, resolution domain.LookupResolution)
}

// primerSourceSeeder is the seeding seam a store adapter provides when a
// scenario needs a Primer span from a Started Book.
type primerSourceSeeder interface {
	// SeedPrimerSource gives the language a Primer source whose upcoming text
	// holds each given word with its count, as a Started Book would, and
	// returns the source Book ID.
	SeedPrimerSource(t *testing.T, owner, language string, words map[domain.StudyItem]domain.StudyPrimerSignal) string
}

// studyWordSeeder is the seeding seam a store adapter provides to put a word
// into Study for scenarios that are not about the plan's new-word selection.
type studyWordSeeder interface {
	SeedIntroducedStudyWord(t *testing.T, owner string, identity domain.StudyItem, materialID string, now time.Time) domain.StudyProgress
}

// studyPreScreenSeeder is the seeding seam a store adapter provides to restore
// a Primer Already-known answer on a word without a Primer session write, as a
// pre-screen released by a Lookup before ADR 0194 becomes Pre-screened again on
// read.
type studyPreScreenSeeder interface {
	SeedStudyPreScreen(t *testing.T, owner, language string, identity domain.StudyItem, at time.Time)
}

// seedStudyPreScreen restores a Pre-screened word through the adapter's seeding
// seam.
func seedStudyPreScreen(t *testing.T, h Harness, owner, language string, identity domain.StudyItem, at time.Time) {
	t.Helper()
	seeder, ok := h.Seeds().(studyPreScreenSeeder)
	if !ok {
		t.Fatalf("store adapter %T does not support seeding a Pre-screened word", h.Seeds())
	}
	seeder.SeedStudyPreScreen(t, owner, language, identity, at)
}

// seedIntroducedStudyWord puts a word with ready material into Study, new and
// due now, through the adapter's seeding seam. It is for scenarios whose
// subject is not new-word selection.
func seedIntroducedStudyWord(t *testing.T, h Harness, owner string, identity domain.StudyItem, materialID string, now time.Time) domain.StudyProgress {
	t.Helper()
	seeder, ok := h.Seeds().(studyWordSeeder)
	if !ok {
		t.Fatalf("store adapter %T does not support seeding an introduced Study word", h.Seeds())
	}
	return seeder.SeedIntroducedStudyWord(t, owner, identity, materialID, now)
}

// seedPrimerSource seeds the language's Primer source through the adapter's
// seeding seam.
func seedPrimerSource(t *testing.T, h Harness, owner string, words map[domain.StudyItem]domain.StudyPrimerSignal) {
	t.Helper()
	seeder, ok := h.Seeds().(primerSourceSeeder)
	if !ok {
		t.Fatalf("store adapter %T does not support seeding a Primer source", h.Seeds())
	}
	seeder.SeedPrimerSource(t, owner, Language, words)
}

// Scenario is one behavior every adapter must hold.
type Scenario struct {
	Name string
	Run  func(t *testing.T, h Harness)
}

// Scenarios returns every store contract scenario.
func Scenarios() []Scenario {
	scenarios := lifecycleScenarios()
	scenarios = append(scenarios, lemmaReviewScenarios()...)
	scenarios = append(scenarios, greekScenarios()...)
	scenarios = append(scenarios, classicalScenarios()...)
	scenarios = append(scenarios, classicalPreparationFailureScenarios()...)
	scenarios = append(scenarios, studyScenarios()...)
	scenarios = append(scenarios, studyDayPlanScenarios()...)
	scenarios = append(scenarios, studyLanguageSettingScenarios()...)
	scenarios = append(scenarios, studyCorrectionsScenarios()...)
	scenarios = append(scenarios, studyReportScenarios()...)
	scenarios = append(scenarios, studyDiscardScenarios()...)
	scenarios = append(scenarios, studyScreeningScenarios()...)
	scenarios = append(scenarios, studyEligibilityScenarios()...)
	scenarios = append(scenarios, studyFrequencyFormsScenarios()...)
	scenarios = append(scenarios, studyReviewContextScenarios()...)
	scenarios = append(scenarios, studyProductionScenarios()...)
	scenarios = append(scenarios, studyProductionChoiceScenarios()...)
	scenarios = append(scenarios, chosenBookScenarios()...)
	scenarios = append(scenarios, readingPositionScenarios()...)
	scenarios = append(scenarios, positionThinningScenarios()...)
	scenarios = append(scenarios, statisticsPositionScenarios()...)
	scenarios = append(scenarios, statisticsLinkScenarios()...)
	scenarios = append(scenarios, readingChapterScenarios()...)
	scenarios = append(scenarios, positionAnchorScenarios()...)
	scenarios = append(scenarios, kosyncProgressScenarios()...)
	scenarios = append(scenarios, documentLinkScenarios()...)
	scenarios = append(scenarios, unlinkedDocumentScenarios()...)
	scenarios = append(scenarios, documentUnlinkScenarios()...)
	scenarios = append(scenarios, unlinkedDismissScenarios()...)
	scenarios = append(scenarios, ambiguousDocumentScenarios()...)
	scenarios = append(scenarios, titleAmbiguityScenarios()...)
	scenarios = append(scenarios, lookupScenarios()...)
	scenarios = append(scenarios, highlightScenarios()...)
	scenarios = append(scenarios, highlightDeleteScenarios()...)
	scenarios = append(scenarios, pageVisitScenarios()...)
	scenarios = append(scenarios, bookStatusScenarios()...)
	scenarios = append(scenarios, pluginDocumentScenarios()...)
	scenarios = append(scenarios, statisticsDocumentScenarios()...)
	return append(scenarios, bookStateScenarios()...)
}

// Run runs every scenario as a parallel subtest, each against a fresh harness,
// so a harness must share no mutable state between the harnesses it creates.
func Run(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Helper()
	for _, scenario := range Scenarios() {
		t.Run(scenario.Name, func(t *testing.T) {
			t.Parallel()
			scenario.Run(t, newHarness(t))
		})
	}
}
