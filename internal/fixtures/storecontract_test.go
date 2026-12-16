package fixtures

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/require"
)

// contractOwner is a learner with no fixture state, so every scenario starts
// from an empty reading. otherLearnerID owns Known rows the scenarios must
// never count for contractOwner.
const (
	contractOwner  = "contract-owner"
	otherLearnerID = "other-learner"
)

// contractHarness runs the shared store contracts against the in-memory store.
type contractHarness struct {
	store   *Store
	books   int
	devices int
}

func newContractHarness(*testing.T) storecontract.Harness {
	store := NewStore()
	return &contractHarness{store: store}
}

func TestStoreContracts(t *testing.T) {
	storecontract.Run(t, newContractHarness)
}

func (h *contractHarness) Owner() string      { return contractOwner }
func (h *contractHarness) OtherOwner() string { return otherLearnerID }

func (h *contractHarness) SeedBook(t *testing.T, owner string, seed storecontract.BookSeed) string {
	t.Helper()
	h.books++
	bookID := fmt.Sprintf("contract-book-%d", h.books)
	language := seed.Language
	if language == "" {
		language = storecontract.Language
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if seed.MetadataOnly {
		h.store.myBooks = append(h.store.myBooks, domain.MyBook{
			Book: domain.Book{ID: bookID, OwnerID: owner, Title: "Contract Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language},
		})
		if seed.SourceIdentifier != "" {
			h.store.aliases = append(h.store.aliases, domain.BookAlias{
				ID: "contract-source-alias-" + bookID, OwnerID: owner, BookID: bookID,
				AliasType: domain.AliasStrongBibliographic, Namespace: domain.NamespaceSourceIdentifier, Value: seed.SourceIdentifier,
			})
		}
		return bookID
	}
	h.store.books = append(h.store.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: bookID, OwnerID: owner, Language: language, Title: "Contract Book",
			MediaType: "application/epub+zip", ContentRevisionID: bookID + "-revision", ContentSnapshotID: bookID + "-snapshot",
		},
		BookID:  bookID,
		Signals: contractSignals(seed), AnalysisRunID: bookID + "-run", CorpusID: bookID + "-corpus",
	})
	if seed.SourceIdentifier != "" {
		h.store.aliases = append(h.store.aliases, domain.BookAlias{
			ID: "contract-source-alias-" + bookID, OwnerID: owner, BookID: bookID,
			AliasType: domain.AliasStrongBibliographic, Namespace: domain.NamespaceSourceIdentifier, Value: seed.SourceIdentifier,
		})
	}
	h.store.lemmaOccurrences[lemmaOccurrenceKey(owner, bookID)] = contractReviewOccurrences(owner, bookID, seed.Occurrences)
	if seed.Text != nil {
		_, extracted, _, err := seed.Text.Snapshot()
		if err != nil {
			t.Fatalf("seed the Book's text: %v", err)
		}
		h.store.seedBookTextLocked(owner, bookID, seed.Text.DocumentDigest, extracted.Units)
		h.store.bookTexts[len(h.store.bookTexts)-1].acceptedDigests = slices.Clone(seed.Text.AcceptedDigests)
		for _, digest := range seed.Text.AcceptedDigests {
			h.store.bookDocumentDigests = append(h.store.bookDocumentDigests, fixtureBookDigest{owner: owner, bookID: bookID, digest: digest})
		}
		for i, text := range h.store.bookTexts {
			if text.owner != owner || text.bookID != bookID {
				continue
			}
			for _, unit := range seed.Text.Units {
				if unit.Unselected {
					if h.store.bookTexts[i].unselected == nil {
						h.store.bookTexts[i].unselected = map[uint64]bool{}
					}
					h.store.bookTexts[i].unselected[uint64(unit.SpineIndex)] = true //nolint:gosec // a seed's small non-negative index
				}
			}
		}
		if seed.Text.EPUB != nil {
			h.store.bookTexts[len(h.store.bookTexts)-1].content, h.store.bookTexts[len(h.store.bookTexts)-1].contract = seed.Text.EPUB, extracted.SchemaVersion
		}
	}
	return bookID
}

// SeedPrimerSource gives the language a Primer span holding the given words,
// as a fixture's seeded source Book does.
func (h *contractHarness) SeedPrimerSource(_ *testing.T, owner, language string, words map[domain.StudyItem]domain.StudyPrimerSignal) string {
	bookID := "contract-primer-book-" + language
	h.store.SeedStudyPrimerSignals(owner, language, bookID, words)
	return bookID
}

// contractSignals are the analysis signals of a seeded acquired Book: analysed,
// or with its content only when the seed leaves it unanalysed.
func contractSignals(seed storecontract.BookSeed) domain.AnalysisSignals {
	if seed.Unanalysed {
		return domain.AnalysisSignals{Content: domain.ContentCurrentEPUB}
	}
	return analyzedSignals
}

// contractReviewOccurrences lays the scenario's occurrences out in sentence order,
// one sentence each, the way the PostgreSQL harness stores them.
func contractReviewOccurrences(owner, bookID string, seeds []storecontract.OccurrenceSeed) []domain.LemmaReviewOccurrence {
	occurrences := make([]domain.LemmaReviewOccurrence, 0, len(seeds))
	start := int64(0)
	for ordinal, seed := range seeds {
		end := start + int64(utf8.RuneCountInString(seed.Surface))
		occurrences = append(occurrences, domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: bookID, CorpusID: bookID + "-corpus", AnalysisRunID: bookID + "-run",
			SourceDocumentID: "contract-unit", StartOffset: start, EndOffset: end,
			SentenceOrdinal: int64(ordinal), TokenOrdinal: 0, Surface: seed.Surface, RawLemma: seed.Lemma,
			CanonicalLemma: seed.Lemma, UPOS: seed.UPOS, LexicalDiscriminator: seed.LexicalDiscriminator, Dependency: seed.DependencyOrRoot(), SentenceText: seed.Surface,
		})
		start = end + 1
	}
	return occurrences
}

func (h *contractHarness) GetCurrentReadingAcrossLanguages(owner string) (domain.CurrentReading, error) {
	return h.store.GetCurrentReadingAcrossLanguages(context.Background(), owner)
}

func (h *contractHarness) ListLemmaReviewOccurrences(owner, bookID, surface string) ([]domain.LemmaReviewOccurrence, error) {
	return h.store.ListLemmaReviewOccurrences(context.Background(), owner, bookID, surface)
}

func (h *contractHarness) ListCorpusLemmaReviewOccurrences(owner, language, surface, lemma string) ([]domain.LemmaReviewOccurrence, error) {
	return h.store.ListCorpusLemmaReviewOccurrences(context.Background(), owner, language, surface, lemma)
}

func (h *contractHarness) ReadLemmaReviewProposal(proposal domain.LemmaReviewProposal) (domain.LemmaReviewPreview, error) {
	return h.store.ReadLemmaReviewProposal(context.Background(), proposal)
}

func (h *contractHarness) PutLemmaDecisionProposal(proposal domain.LemmaReviewProposal, expectedFingerprint string) error {
	return h.store.PutLemmaDecisionProposal(context.Background(), proposal, expectedFingerprint)
}

func (h *contractHarness) GetBookDetail(owner, bookID string) (domain.MyBook, error) {
	return h.store.GetBookDetail(context.Background(), owner, bookID)
}

func (h *contractHarness) GetBookDetailWithChapter(owner, bookID string) (domain.MyBook, error) {
	return h.store.GetBookDetailWithChapter(context.Background(), owner, bookID)
}

func (h *contractHarness) ImportPreviouslyRead(owner, bookID string, at time.Time) (domain.ReadingCompletion, error) {
	return h.store.ImportPreviouslyRead(context.Background(), owner, bookID, at)
}

func (h *contractHarness) CreateBook(book domain.Book) (domain.Book, error) {
	return h.store.CreateBook(context.Background(), book)
}

func (h *contractHarness) UpdateBookMetadata(owner, bookID, title, author, languageTag string) (domain.Book, error) {
	return h.store.UpdateBookMetadata(context.Background(), owner, bookID, title, author, languageTag)
}

func (h *contractHarness) MarkBookPreviouslyRead(owner, bookID string, at time.Time) error {
	return h.store.MarkBookPreviouslyRead(context.Background(), owner, bookID, at)
}

func (h *contractHarness) ResolvePositionAnchors(owner, bookID string) error {
	return h.store.ResolveBookPositionAnchors(context.Background(), owner, bookID)
}

func (h *contractHarness) PositionAnchorCount(owner, bookID string) (int, error) {
	return h.store.PositionAnchorCount(owner, bookID), nil
}

func (h *contractHarness) ResolveOrCreateBookForAcquisition(owner, sourceIdentifier, language, title string) (string, error) {
	return h.store.ResolveOrCreateBookForAcquisition(context.Background(), owner, sourceIdentifier, language, title)
}

func (h *contractHarness) RecordEPUBAcquisitionFailure(record domain.EPUBAcquisitionFailureRecord) error {
	return h.store.RecordEPUBAcquisitionFailure(context.Background(), record)
}

func (h *contractHarness) ClearEPUBAcquisitionFailure(owner, bookID string) error {
	return h.store.ClearEPUBAcquisitionFailure(context.Background(), owner, bookID)
}

func (h *contractHarness) Store() storecontract.Store                        { return h }
func (h *contractHarness) LemmaReview() storecontract.LemmaReviewStore       { return h }
func (h *contractHarness) BookState() storecontract.BookStateStore           { return h }
func (h *contractHarness) Classical() storecontract.ClassicalStore           { return h }
func (h *contractHarness) Study() storecontract.StudyStore                   { return h }
func (h *contractHarness) StudyScreening() storecontract.StudyScreeningStore { return h }
func (h *contractHarness) StudyProgress() storecontract.StudyProgressStore   { return h }
func (h *contractHarness) StudyDayPlan() storecontract.StudyDayPlanStore     { return h }
func (h *contractHarness) StudyProduction() storecontract.StudyProductionStore {
	return h
}

func (h *contractHarness) StudyProductionChoices() storecontract.StudyProductionChoiceStore {
	return h
}

func (h *contractHarness) ListStudyProductionChoices(owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	return h.store.ListStudyProductionChoices(context.Background(), owner, language)
}

func (h *contractHarness) SetStudyProductionChoice(owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error) {
	return h.store.SetStudyProductionChoice(context.Background(), owner, language, progressID, choice, chosenAt)
}

func (h *contractHarness) StudyProductionChoiceUndoable(owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	return h.store.StudyProductionChoiceUndoable(context.Background(), owner, language, receipt)
}

func (h *contractHarness) UndoStudyProductionChoice(owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error {
	return h.store.UndoStudyProductionChoice(context.Background(), owner, language, receipt, now)
}

func (h *contractHarness) ListStudyProduction(owner, language string) ([]domain.ProductionProgress, error) {
	return h.store.ListStudyProduction(context.Background(), owner, language)
}

func (h *contractHarness) RecordStudyProductionGrade(owner string, record domain.StudyProductionGradeRecord) error {
	return h.store.RecordStudyProductionGrade(context.Background(), owner, record)
}

func (h *contractHarness) ListStudyProductionReviewLog(owner, productionID string) ([]domain.StudyProductionReviewLog, error) {
	return h.store.ListStudyProductionReviewLog(context.Background(), owner, productionID)
}

func (h *contractHarness) ListStudyProductionSentenceUses(owner, language string) (map[string][]domain.StudyProductionSentenceUse, error) {
	return h.store.ListStudyProductionSentenceUses(context.Background(), owner, language)
}

func (h *contractHarness) StudyLanguageSettings() storecontract.StudyLanguageSettingStore {
	return h
}

func (h *contractHarness) StudyLanguageStatuses(owner string) (map[string]domain.StudyStatus, error) {
	return h.store.StudyLanguageStatuses(context.Background(), owner)
}

func (h *contractHarness) SetStudyLanguageStatus(owner, language string, status domain.StudyStatus, now time.Time) error {
	return h.store.SetStudyLanguageStatus(context.Background(), owner, language, status, now)
}

func (h *contractHarness) SetStudyStatusAndReplan(owner, language string, status domain.StudyStatus, now time.Time) error {
	return h.store.SetStudyStatusAndReplan(context.Background(), owner, language, status, now)
}

func (h *contractHarness) StudyLanguagePriorities(owner string) (map[string]int, error) {
	return h.store.StudyLanguagePriorities(context.Background(), owner)
}

func (h *contractHarness) SetStudyLanguagePriorities(owner string, positions map[string]int, now time.Time) error {
	return h.store.SetStudyLanguagePriorities(context.Background(), owner, positions, now)
}

func (h *contractHarness) StudyNewWordsPerDay(owner, language string) (domain.StudyNewWordsPerDay, error) {
	return h.store.StudyNewWordsPerDay(context.Background(), owner, language)
}

func (h *contractHarness) SetStudyNewWordsPerDay(owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	return h.store.SetStudyNewWordsPerDay(context.Background(), owner, language, value, now)
}
func (h *contractHarness) Positions() storecontract.PositionStore        { return h }
func (h *contractHarness) Kosync() storecontract.KosyncProgressStore     { return h }
func (h *contractHarness) Unlinked() storecontract.UnlinkedDocumentStore { return h }
func (h *contractHarness) Unlinks() storecontract.DocumentUnlinkStore    { return h }
func (h *contractHarness) Lookups() storecontract.LookupStore            { return h }
func (h *contractHarness) PageVisits() storecontract.PageVisitStore      { return h }
func (h *contractHarness) BookStatuses() storecontract.BookStatusStore   { return h }
func (h *contractHarness) Highlights() storecontract.HighlightStore      { return h }

func (h *contractHarness) AddClassicalReadingUnits(owner string, readingUnitKeys []string) (classical.AddReport, error) {
	return h.store.AddClassicalReadingUnits(context.Background(), owner, readingUnitKeys)
}

func (h *contractHarness) MarkClassicalReadingUnitPreviouslyRead(owner, readingUnitKey string) (domain.CatalogueReadResult, error) {
	return h.store.MarkClassicalReadingUnitPreviouslyRead(context.Background(), owner, readingUnitKey, time.Now())
}

func (h *contractHarness) ListOwnedClassicalReadingUnits(owner string) ([]classical.OwnedReadingUnit, error) {
	return h.store.ListOwnedClassicalReadingUnits(context.Background(), owner)
}

func (h *contractHarness) ListStudyLanguages(owner string) ([]domain.StudyLanguage, error) {
	return h.store.ListStudyLanguages(context.Background(), owner)
}

func (h *contractHarness) SeedClassicalCatalog(*testing.T) {
	h.store.setClassicalDefinitions(storecontract.ClassicalDefinitions())
}

func (h *contractHarness) SeedClassicalPreparationFailure(t *testing.T, owner, bookID string, stage domain.BookPreparationStage) {
	t.Helper()
	detail, err := h.store.GetBookDetail(context.Background(), owner, bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingUnit, "a classical failure needs a Reading unit")
	status := &domain.ClassicalPreparationStatus{
		Stage:           stage,
		Code:            storecontract.ClassicalPreparationCodeForStage(t, stage),
		FailureRevision: detail.ReadingUnit.Revision,
		CurrentRevision: detail.ReadingUnit.Revision,
		Withdrawn:       stage == domain.BookPreparationStageWithdrawn,
	}
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for i := range h.store.myBooks {
		book := &h.store.myBooks[i]
		if book.Book.OwnerID == owner && book.Book.ID == bookID {
			book.ClassicalPreparation = status
			return
		}
	}
	require.Failf(t, "Book not found", "Book %s does not exist for owner %s", bookID, owner)
}

func (h *contractHarness) Seeds() storecontract.Seeder { return h }

func (h *contractHarness) ListStudyProgress(owner, language string) ([]domain.StudyProgress, error) {
	return h.store.ListStudyProgress(context.Background(), owner, language)
}

func (h *contractHarness) EnsureStudyDayPlan(owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	return h.store.EnsureStudyDayPlan(context.Background(), owner, language, now)
}

func (h *contractHarness) GetStudyDayPlan(owner, language, studyDay string) (domain.StudyDayPlan, error) {
	return h.store.GetStudyDayPlan(context.Background(), owner, language, studyDay)
}

func (h *contractHarness) CountIncompleteStudyDayPlanItemsByLanguage(owner string, now time.Time) (map[string]int, error) {
	return h.store.CountIncompleteStudyDayPlanItemsByLanguage(context.Background(), owner, now)
}

func (h *contractHarness) StartStudyDayPlan(owner, planID string, now time.Time) error {
	return h.store.StartStudyDayPlan(context.Background(), owner, planID, now)
}

func (h *contractHarness) ShowStudyDayPlanItem(owner, planID, itemID string, now time.Time) error {
	return h.store.ShowStudyDayPlanItem(context.Background(), owner, planID, itemID, now)
}

func (h *contractHarness) RemoveStudyDayPlanItem(owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error {
	return h.store.RemoveStudyDayPlanItem(context.Background(), owner, planID, itemID, reason, now)
}

func (h *contractHarness) TopUpStudyDayPlanNewWords(owner, planID string, now time.Time) (domain.StudyDayPlan, error) {
	return h.store.TopUpStudyDayPlanNewWords(context.Background(), owner, planID, now)
}

func (h *contractHarness) SwapStaleStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	return h.store.SwapStaleStudyDayPlanNewWord(context.Background(), owner, planID, itemID, now)
}

func (h *contractHarness) PresentStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	return h.store.PresentStudyDayPlanNewWord(context.Background(), owner, planID, itemID, now)
}

func (h *contractHarness) SetNoNewWordsToday(owner, language string, disabled bool, now time.Time) error {
	return h.store.SetNoNewWordsToday(context.Background(), owner, language, disabled, now)
}

func (h *contractHarness) StudyReviewForecast(owner, language string, now time.Time) (int, error) {
	return h.store.StudyReviewForecast(context.Background(), owner, language, now)
}

// SeedStudyPreScreen restores a Primer card first answered Already known, as a
// Pre-screened word computed on read.
func (h *contractHarness) SeedStudyPreScreen(_ *testing.T, owner, language string, identity domain.StudyItem, at time.Time) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.studyPrimerCards = append(h.store.studyPrimerCards, domain.StudyPrimerCard{
		ID:              fmt.Sprintf("contract-primer-card-%d", len(h.store.studyPrimerCards)+1),
		OwnerID:         owner,
		BatchID:         "contract-primer-batch",
		StudyItem:       domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
		Position:        len(h.store.studyPrimerCards),
		FirstAnswer:     domain.StudyPrimerAnswerAlreadyKnown,
		FirstAnsweredAt: at.UTC(),
		CheckedAt:       at.UTC(),
	})
}

func (h *contractHarness) SeedIntroducedStudyWord(t *testing.T, owner string, _ domain.StudyItem, materialID string, now time.Time) domain.StudyProgress {
	t.Helper()
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	for _, material := range h.store.studyMaterial {
		if material.OwnerID != owner || material.ID != materialID {
			continue
		}
		created := domain.StudyProgress{
			ID: h.store.nextStudyProgressIDLocked(), OwnerID: owner, StudyItem: material.StudyItem,
			MaterialID: material.ID, IntroducedAt: now.UTC(), LearnedMeaning: material.Gloss, LearnedCitations: material.Cited.Clone(),
			Memory: domain.NewStudyMemory(now), CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
		}
		h.store.studyProgress = append(h.store.studyProgress, created)
		return created
	}
	require.FailNow(t, "material not found for seeding an introduced word")
	return domain.StudyProgress{}
}

func (h *contractHarness) ListStudyPrimerCardRecords(owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	return h.store.ListStudyPrimerCardRecords(context.Background(), owner, language)
}

func (h *contractHarness) AnswerStudyPrimerCard(owner, language, cardID string, answer domain.StudyGrade, now time.Time) error {
	return h.store.AnswerStudyPrimerCard(context.Background(), owner, language, cardID, answer, now)
}

func (h *contractHarness) RevealStudyPrimerCard(owner, language, cardID string, now time.Time) error {
	return h.store.RevealStudyPrimerCard(context.Background(), owner, language, cardID, now)
}

func (h *contractHarness) StartStudyPrimerSession(owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	return h.store.StartStudyPrimerSession(context.Background(), owner, language, span, now, words)
}

func (h *contractHarness) StudyPrimerSession(owner, language, batchID string) (domain.StudyPrimerBatch, error) {
	return h.store.StudyPrimerSession(context.Background(), owner, language, batchID)
}

func (h *contractHarness) StudyPrimerSessionCards(owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	return h.store.StudyPrimerSessionCards(context.Background(), owner, language, batchID)
}

func (h *contractHarness) TakeStudyPrimerCardMaterial(owner, language, cardID string, now time.Time) (domain.StudyPrimerCard, error) {
	return h.store.TakeStudyPrimerCardMaterial(context.Background(), owner, language, cardID, now)
}

func (h *contractHarness) RecordStudyPrimerChecklistPage(owner, language, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error) {
	return h.store.RecordStudyPrimerChecklistPage(context.Background(), owner, language, sessionID, answer)
}

func (h *contractHarness) NextStudyCard(owner, language string, now time.Time) (domain.StudyCard, error) {
	return h.store.NextStudyCard(context.Background(), owner, language, now)
}

func (h *contractHarness) RecordStudyGrade(owner string, record domain.StudyGradeRecord) error {
	return h.store.RecordStudyGrade(context.Background(), owner, record)
}

func (h *contractHarness) RecordStudyAlreadyKnown(owner string, record domain.StudyAlreadyKnownRecord) error {
	return h.store.RecordStudyAlreadyKnown(context.Background(), owner, record)
}

func (h *contractHarness) ListStudyAlreadyKnownEvents(owner, language string) ([]domain.StudyAlreadyKnownEvent, error) {
	return h.store.ListStudyAlreadyKnownEvents(context.Background(), owner, language)
}

func (h *contractHarness) ListStudyReviewLog(owner, progressID string) ([]domain.StudyReviewLog, error) {
	return h.store.ListStudyReviewLog(context.Background(), owner, progressID)
}

func (h *contractHarness) ListStudyReviewContexts(owner, language, progressID string) ([]domain.ReviewContext, error) {
	return h.store.ListStudyReviewContexts(context.Background(), owner, language, progressID)
}

func (h *contractHarness) RecordStudyReviewContext(owner string, record domain.ReviewContextRecord) error {
	return h.store.RecordStudyReviewContext(context.Background(), owner, record)
}

func (h *contractHarness) GetStudyStream(owner, language string) (domain.StudyStream, error) {
	return h.store.GetStudyStream(context.Background(), owner, language)
}

func (h *contractHarness) GetStudyStreamAmong(owner, language string, identities []domain.StudyItem) (domain.StudyStream, error) {
	return h.store.GetStudyStreamAmong(context.Background(), owner, language, identities)
}

func (h *contractHarness) StudyPrimerSignals(owner, language string, span int) (domain.StudyPrimerSignals, error) {
	return h.store.StudyPrimerSignals(context.Background(), owner, language, span)
}

func (h *contractHarness) ListStudyCandidatesAmong(owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error) {
	return h.store.ListStudyCandidatesAmong(context.Background(), owner, language, identities)
}

func (h *contractHarness) ListStudyCandidates(owner, language string) ([]domain.StudyCandidate, error) {
	return h.store.ListStudyCandidates(context.Background(), owner, language)
}

func (h *contractHarness) ListStudyFrequencyForms(owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return h.store.ListStudyFrequencyForms(context.Background(), owner, language, identities)
}

func (h *contractHarness) ListStudyScreeningCandidates(owner, language string) ([]domain.StudyScreeningCandidate, error) {
	return h.store.ListStudyScreeningCandidates(context.Background(), owner, language)
}

func (h *contractHarness) RecordStudyScreeningPage(owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	return h.store.RecordStudyScreeningPage(context.Background(), owner, language, answer)
}

func (h *contractHarness) CountStudyScreenedWords(owner, language string) (int, error) {
	return h.store.CountStudyScreenedWords(context.Background(), owner, language)
}

func (h *contractHarness) ListStudyPreScreenedWords(owner, language string) ([]domain.StudyPreScreenedWord, error) {
	return h.store.ListStudyPreScreenedWords(context.Background(), owner, language)
}

func (h *contractHarness) RecordStudyPreScreenedEntrances(owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	return h.store.RecordStudyPreScreenedEntrances(context.Background(), owner, language, identities, now)
}

func (h *contractHarness) ListCurrentStudyMaterial(owner, language string) ([]domain.StudyMaterial, error) {
	return h.store.ListCurrentStudyMaterial(context.Background(), owner, language)
}

func (h *contractHarness) GetStudyMaterial(owner, id string) (domain.StudyMaterial, error) {
	return h.store.GetStudyMaterial(context.Background(), owner, id)
}

func (h *contractHarness) CountStudyMaterial(owner, language string) (domain.StudyMaterialCounts, error) {
	return h.store.CountStudyMaterial(context.Background(), owner, language)
}

func (h *contractHarness) ReserveStudyMaterial(owner string, identity domain.StudyItem) (string, bool, error) {
	return h.store.ReserveStudyMaterial(context.Background(), owner, identity)
}

func (h *contractHarness) RecordStudyMaterialReady(owner, id string, content domain.StudyMaterialReadyContent) error {
	return h.store.RecordStudyMaterialReady(context.Background(), owner, id, content)
}

func (h *contractHarness) RecordStudyMaterialUnpreparable(owner, id, reason string) error {
	return h.store.RecordStudyMaterialUnpreparable(context.Background(), owner, id, reason)
}

func (h *contractHarness) SeedDevice(_ *testing.T, _, name string) string {
	h.devices++
	id := fmt.Sprintf("contract-device-%d", h.devices)
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if h.store.deviceNames == nil {
		h.store.deviceNames = map[string]string{}
	}
	h.store.deviceNames[id] = name
	return id
}

func (h *contractHarness) SeedDismissedDocument(_ *testing.T, owner, digest string) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	key := kosyncKey{owner, digest}
	doc := h.store.kosyncProgress[key]
	doc.dismissed = true
	h.store.kosyncProgress[key] = doc
}

// SeedLookupDecision stores the resolution the decision means: the fixtures
// store's Lookups carry their resolution, and applying decisions is the
// persistence store's concern.
func (h *contractHarness) SeedLookupDecision(_ *testing.T, owner, _, digest, word string, at time.Time, resolution domain.LookupResolution) {
	h.store.SeedLookupResolution(owner, digest, word, at, resolution)
}

func (h *contractHarness) SeedBookAnalysis(_ *testing.T, owner, bookID string) {
	h.store.mu.Lock()
	analysed := h.store.analysisGenerationLocked(owner, bookID) > 0
	for i, book := range h.store.books {
		if book.BookID == bookID {
			h.store.books[i].Signals = analyzedSignals
		}
	}
	h.store.mu.Unlock()
	if analysed {
		h.store.SeedReanalysis(owner, bookID) // another analysis of an analysed Book
	}
}

// SeedStudySentenceChange publishes another analysis of the Book that keeps
// every token's locator and gives the sentence at sentenceOrdinal new text.
func (h *contractHarness) SeedStudySentenceChange(_ *testing.T, owner, bookID string, sentenceOrdinal int64, sentence string) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	if h.store.reanalyses == nil {
		h.store.reanalyses = map[string]int{}
	}
	key := owner + "/" + bookID
	h.store.reanalyses[key]++
	generation := 1 + h.store.reanalyses[key]
	runID, corpusID := fmt.Sprintf("%s-run-%d", bookID, generation), fmt.Sprintf("%s-corpus-%d", bookID, generation)
	occurrences := h.store.lemmaOccurrences[lemmaOccurrenceKey(owner, bookID)]
	if h.store.studyLocatorAliases == nil {
		h.store.studyLocatorAliases = map[string]domain.StudyOccurrenceRef{}
	}
	for i := range occurrences {
		moved := occurrences[i]
		h.store.studyLocatorAliases[studyLocatorKey(owner, moved.AnalysisRunID, moved.CorpusID, moved.SentenceOrdinal, moved.TokenOrdinal)] = domain.StudyOccurrenceRef{
			BookID: moved.BookID, AnalysisRunID: moved.AnalysisRunID, CorpusID: moved.CorpusID,
			SentenceOrdinal: moved.SentenceOrdinal, TokenOrdinal: moved.TokenOrdinal,
			UnitID: moved.SourceDocumentID, StartOffset: moved.StartOffset, EndOffset: moved.EndOffset,
		}
		occurrences[i].AnalysisRunID, occurrences[i].CorpusID = runID, corpusID
		if occurrences[i].SentenceOrdinal == sentenceOrdinal {
			occurrences[i].SentenceText = sentence
		}
	}
}

func (h *contractHarness) SeedBookDocumentDigest(_ *testing.T, owner, bookID, digest string) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.bookDocumentDigests = append(h.store.bookDocumentDigests, fixtureBookDigest{owner: owner, bookID: bookID, digest: digest})
}

func (h *contractHarness) RecordKosyncPush(owner, deviceID string, push domain.KosyncPush, at time.Time) error {
	return h.store.RecordKosyncPush(context.Background(), owner, deviceID, push, at)
}

func (h *contractHarness) KosyncProgress(owner, document string) (domain.KosyncProgress, error) {
	return h.store.KosyncProgress(context.Background(), owner, document)
}

func (h *contractHarness) PositionReportCount(_ *testing.T, owner, bookID string) int {
	return h.store.PositionReportCount(owner, bookID)
}

func (h *contractHarness) ListUnlinkedDocuments(owner string) ([]domain.UnlinkedDocument, error) {
	return h.store.ListUnlinkedDocuments(context.Background(), owner)
}

func (h *contractHarness) ListConfirmedDocumentLinks(owner string) ([]domain.ConfirmedDocumentLink, error) {
	return h.store.ListConfirmedDocumentLinks(context.Background(), owner)
}

func (h *contractHarness) UnlinkDocument(owner, bookID, digest string) error {
	return h.store.UnlinkDocument(context.Background(), owner, bookID, digest)
}

func (h *contractHarness) DismissUnlinkedDocument(owner, digest string, at time.Time) error {
	return h.store.DismissUnlinkedDocument(context.Background(), owner, digest, at)
}

func (h *contractHarness) LinkUnlinkedDocument(owner, digest, bookID string) error {
	return h.store.LinkUnlinkedDocument(context.Background(), owner, digest, bookID)
}

func (h *contractHarness) ListAmbiguousDocuments(owner string) ([]domain.AmbiguousDocument, error) {
	return h.store.ListAmbiguousDocuments(context.Background(), owner)
}

func (h *contractHarness) ResolveAmbiguousDocument(owner, digest, bookID string) error {
	return h.store.ResolveAmbiguousDocument(context.Background(), owner, digest, bookID)
}

func (h *contractHarness) RecordLookups(owner, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	return h.store.RecordLookups(context.Background(), owner, deviceID, batch, at)
}

func (h *contractHarness) RecordHighlights(owner, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error) {
	return h.store.RecordHighlights(context.Background(), owner, deviceID, batch, at)
}

func (h *contractHarness) ResolveBookHighlights(owner, bookID string) error {
	return h.store.ResolveBookHighlights(context.Background(), owner, bookID)
}

func (h *contractHarness) IsSentenceHighlighted(owner, bookID, unit string, sentenceOrdinal int64) (bool, error) {
	return h.store.IsSentenceHighlighted(context.Background(), owner, bookID, unit, sentenceOrdinal)
}

func (h *contractHarness) StoredHighlights(owner, digest string) (int, error) {
	return h.store.storedHighlights(owner, digest), nil
}

func (h *contractHarness) BookHighlights(owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error) {
	return h.store.BookHighlights(context.Background(), owner, bookID, offset, limit)
}

func (h *contractHarness) BookLookups(owner, bookID string, offset, limit int) (domain.BookLookupsPage, error) {
	return h.store.BookLookups(context.Background(), owner, bookID, offset, limit)
}

func (h *contractHarness) RecordPageVisits(owner, deviceID string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error) {
	return h.store.RecordPageVisits(context.Background(), owner, deviceID, batch, at)
}

func (h *contractHarness) RecordBookStatuses(owner, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error) {
	return h.store.RecordBookStatuses(context.Background(), owner, deviceID, batch, at)
}

func (h *contractHarness) BookReadingTime(owner, bookID string) (domain.BookReadingTime, error) {
	return h.store.BookReadingTime(context.Background(), owner, bookID)
}

func (h *contractHarness) BookReadingDays(owner, bookID string, offset, limit int) (domain.BookReadingDays, error) {
	return h.store.BookReadingDays(context.Background(), owner, bookID, offset, limit)
}

func (h *contractHarness) ResolveBookLookups(owner, bookID string) error {
	return h.store.ResolveBookLookups(context.Background(), owner, bookID)
}
