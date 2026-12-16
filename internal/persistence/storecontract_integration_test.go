//go:build integration

package persistence_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/analyzer/analyzertest"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/require"
)

// postgresHarness runs the shared store contracts against PostgreSQL.
type postgresHarness struct {
	ctx   context.Context
	store *persistence.PostgresStore
	owner string
	other string
	books int
	// wordBooks are the Books seeded with text: each unit's words are analysed
	// tokens of every analysis the harness completes for them.
	wordBooks map[string]bool
}

// newPostgresHarness gives each scenario its own cloned database and learners.
func newPostgresHarness(t *testing.T) storecontract.Harness {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	url, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, url)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)
	owner, err := store.CreateUser(ctx, "contract-owner")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "contract-other-owner")
	require.NoError(t, err)
	return &postgresHarness{ctx: ctx, store: store, owner: owner.ID, other: other.ID, wordBooks: map[string]bool{}}
}

func TestStoreContracts(t *testing.T) {
	t.Parallel()
	storecontract.Run(t, newPostgresHarness)
}

func (h *postgresHarness) GetBookDetail(owner, bookID string) (domain.MyBook, error) {
	return h.store.GetBookDetail(h.ctx, owner, bookID)
}

func (h *postgresHarness) GetBookDetailWithChapter(owner, bookID string) (domain.MyBook, error) {
	return h.store.GetBookDetailWithChapter(h.ctx, owner, bookID)
}

func (h *postgresHarness) ResolvePositionAnchors(owner, bookID string) error {
	locators := persistence.PositionAnchoringLocators{Place: epub.PlacePosition, PlaceClassical: epub.PlaceClassicalPosition}
	return persistence.ResolveBookPositionAnchorsWithPlanning(h.ctx, h.store.Pool(), owner, bookID, false, time.Now(), locators, nil)
}

func (h *postgresHarness) PositionAnchorCount(owner, bookID string) (int, error) {
	var count int
	err := h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM reading_position_anchors a JOIN reading_position_reports r ON r.id = a.report_id WHERE r.owner_id = $1 AND r.book_id = $2`, owner, bookID).Scan(&count)
	return count, err
}

func (h *postgresHarness) ImportPreviouslyRead(owner, bookID string, at time.Time) (domain.ReadingCompletion, error) {
	return h.store.ImportPreviouslyRead(h.ctx, owner, bookID, at)
}

func (h *postgresHarness) CreateBook(book domain.Book) (domain.Book, error) {
	return h.store.CreateBook(h.ctx, book)
}

func (h *postgresHarness) UpdateBookMetadata(owner, bookID, title, author, languageTag string) (domain.Book, error) {
	return h.store.UpdateBookMetadata(h.ctx, owner, bookID, title, author, languageTag)
}

func (h *postgresHarness) MarkBookPreviouslyRead(owner, bookID string, at time.Time) error {
	return h.store.MarkBookPreviouslyRead(h.ctx, owner, bookID, at)
}

func (h *postgresHarness) ResolveOrCreateBookForAcquisition(owner, sourceIdentifier, language, title string) (string, error) {
	return h.store.ResolveOrCreateBookForAcquisition(h.ctx, owner, sourceIdentifier, language, title)
}

func (h *postgresHarness) RecordEPUBAcquisitionFailure(record domain.EPUBAcquisitionFailureRecord) error {
	return h.store.RecordEPUBAcquisitionFailure(h.ctx, record)
}

func (h *postgresHarness) ClearEPUBAcquisitionFailure(owner, bookID string) error {
	return h.store.ClearEPUBAcquisitionFailure(h.ctx, owner, bookID)
}

func (h *postgresHarness) Store() storecontract.Store                        { return h }
func (h *postgresHarness) LemmaReview() storecontract.LemmaReviewStore       { return h }
func (h *postgresHarness) BookState() storecontract.BookStateStore           { return h }
func (h *postgresHarness) Classical() storecontract.ClassicalStore           { return h }
func (h *postgresHarness) Study() storecontract.StudyStore                   { return h }
func (h *postgresHarness) StudyScreening() storecontract.StudyScreeningStore { return h }
func (h *postgresHarness) StudyProgress() storecontract.StudyProgressStore   { return h }
func (h *postgresHarness) StudyDayPlan() storecontract.StudyDayPlanStore     { return h }
func (h *postgresHarness) StudyProduction() storecontract.StudyProductionStore {
	return h
}

func (h *postgresHarness) StudyProductionChoices() storecontract.StudyProductionChoiceStore {
	return h
}

func (h *postgresHarness) ListStudyProductionChoices(owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	return h.store.ListStudyProductionChoices(h.ctx, owner, language)
}

func (h *postgresHarness) SetStudyProductionChoice(owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error) {
	return h.store.SetStudyProductionChoice(h.ctx, owner, language, progressID, choice, chosenAt)
}

func (h *postgresHarness) StudyProductionChoiceUndoable(owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	return h.store.StudyProductionChoiceUndoable(h.ctx, owner, language, receipt)
}

func (h *postgresHarness) UndoStudyProductionChoice(owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error {
	return h.store.UndoStudyProductionChoice(h.ctx, owner, language, receipt, now)
}

func (h *postgresHarness) ListStudyProduction(owner, language string) ([]domain.ProductionProgress, error) {
	return h.store.ListStudyProduction(h.ctx, owner, language)
}

func (h *postgresHarness) RecordStudyProductionGrade(owner string, record domain.StudyProductionGradeRecord) error {
	return h.store.RecordStudyProductionGrade(h.ctx, owner, record)
}

func (h *postgresHarness) ListStudyProductionReviewLog(owner, productionID string) ([]domain.StudyProductionReviewLog, error) {
	return h.store.ListStudyProductionReviewLog(h.ctx, owner, productionID)
}

func (h *postgresHarness) ListStudyProductionSentenceUses(owner, language string) (map[string][]domain.StudyProductionSentenceUse, error) {
	return h.store.ListStudyProductionSentenceUses(h.ctx, owner, language)
}

func (h *postgresHarness) StudyLanguageSettings() storecontract.StudyLanguageSettingStore {
	return h
}

func (h *postgresHarness) StudyLanguageStatuses(owner string) (map[string]domain.StudyStatus, error) {
	return h.store.StudyLanguageStatuses(h.ctx, owner)
}

func (h *postgresHarness) SetStudyLanguageStatus(owner, language string, status domain.StudyStatus, now time.Time) error {
	return h.store.SetStudyLanguageStatus(h.ctx, owner, language, status, now)
}

func (h *postgresHarness) SetStudyStatusAndReplan(owner, language string, status domain.StudyStatus, now time.Time) error {
	return h.store.SetStudyStatusAndReplan(h.ctx, owner, language, status, now)
}

func (h *postgresHarness) StudyLanguagePriorities(owner string) (map[string]int, error) {
	return h.store.StudyLanguagePriorities(h.ctx, owner)
}

func (h *postgresHarness) SetStudyLanguagePriorities(owner string, positions map[string]int, now time.Time) error {
	return h.store.SetStudyLanguagePriorities(h.ctx, owner, positions, now)
}

func (h *postgresHarness) StudyNewWordsPerDay(owner, language string) (domain.StudyNewWordsPerDay, error) {
	return h.store.StudyNewWordsPerDay(h.ctx, owner, language)
}

func (h *postgresHarness) SetStudyNewWordsPerDay(owner, language string, value domain.StudyNewWordsPerDay, now time.Time) error {
	return h.store.SetStudyNewWordsPerDay(h.ctx, owner, language, value, now)
}
func (h *postgresHarness) Positions() storecontract.PositionStore        { return h }
func (h *postgresHarness) Kosync() storecontract.KosyncProgressStore     { return h }
func (h *postgresHarness) Unlinked() storecontract.UnlinkedDocumentStore { return h }
func (h *postgresHarness) Unlinks() storecontract.DocumentUnlinkStore    { return h }
func (h *postgresHarness) Seeds() storecontract.Seeder                   { return h }
func (h *postgresHarness) Lookups() storecontract.LookupStore            { return h }
func (h *postgresHarness) PageVisits() storecontract.PageVisitStore      { return h }
func (h *postgresHarness) BookStatuses() storecontract.BookStatusStore   { return h }
func (h *postgresHarness) Highlights() storecontract.HighlightStore      { return h }

func (h *postgresHarness) AddClassicalReadingUnits(owner string, readingUnitKeys []string) (classical.AddReport, error) {
	return h.store.AddClassicalReadingUnits(h.ctx, owner, readingUnitKeys)
}

func (h *postgresHarness) MarkClassicalReadingUnitPreviouslyRead(owner, readingUnitKey string) (domain.CatalogueReadResult, error) {
	return h.store.MarkClassicalReadingUnitPreviouslyRead(h.ctx, owner, readingUnitKey, time.Now())
}

func (h *postgresHarness) ListOwnedClassicalReadingUnits(owner string) ([]classical.OwnedReadingUnit, error) {
	return h.store.ListOwnedClassicalReadingUnits(h.ctx, owner)
}

func (h *postgresHarness) ListStudyLanguages(owner string) ([]domain.StudyLanguage, error) {
	return h.store.ListStudyLanguages(h.ctx, owner)
}

func (h *postgresHarness) SeedClassicalCatalog(t *testing.T) {
	t.Helper()
	require.NoError(t, h.store.ReconcileClassicalManifest(h.ctx, storecontract.ClassicalDefinitions()))
}

func (h *postgresHarness) SeedClassicalPreparationFailure(t *testing.T, owner, bookID string, stage domain.BookPreparationStage) {
	t.Helper()
	detail, err := h.store.GetBookDetail(h.ctx, owner, bookID)
	require.NoError(t, err)
	require.NotNil(t, detail.ReadingUnit, "a classical failure needs a Reading unit")
	require.NoError(t, h.store.PutClassicalPreparationFailure(h.ctx, domain.ClassicalPreparationFailureRecord{
		OwnerID:            owner,
		BookID:             bookID,
		ReadingUnitKey:     detail.ReadingUnit.ReadingUnitKey,
		DefinitionRevision: detail.ReadingUnit.Revision,
		Stage:              stage,
		Code:               storecontract.ClassicalPreparationCodeForStage(t, stage),
	}))
}

func (h *postgresHarness) Owner() string      { return h.owner }
func (h *postgresHarness) OtherOwner() string { return h.other }

// exec runs one seeding statement and fails the test if it does not apply.
func (h *postgresHarness) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := h.store.Pool().Exec(h.ctx, sql, args...)
	require.NoError(t, err)
}

// SeedBook creates a Book with a completed analysis and the given candidate
// identities, as analysis and selection would, and marks it To Read when asked.
// Identities are seeded as analysis tokens, which the Reading freeze projects;
// an imported classical Book's tokens take the shape the import writer
// produces.
func (h *postgresHarness) SeedBook(t *testing.T, owner string, seed storecontract.BookSeed) string {
	t.Helper()
	h.books++
	identifier := fmt.Sprintf("contract-book-%d", h.books)
	language := seed.Language
	if language == "" {
		language = storecontract.Language
	}
	if seed.MetadataOnly {
		book, err := h.store.CreateBook(h.ctx, domain.Book{OwnerID: owner, Title: "Contract Book", MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language})
		require.NoError(t, err)
		if seed.SourceIdentifier != "" {
			require.NoError(t, h.store.AddBookAlias(h.ctx, owner, book.ID, domain.AliasStrongBibliographic, domain.NamespaceSourceIdentifier, seed.SourceIdentifier))
		}
		return book.ID
	}
	material := domain.SourceMaterial{OwnerID: owner, Language: language, SourceIdentifier: identifier, Title: "Contract Book", MediaType: "application/epub+zip", Content: []byte("text"), FullText: "text"}
	units := domain.ExtractedUnits{SchemaVersion: 1, Units: []domain.ExtractedUnit{{ID: domain.EPUBUnitID(0, "unit"), Order: 0, SpineIndex: 0, ManifestID: "unit", Text: "text", EndOffset: 4}}}
	var structure domain.SnapshotStructure
	if seed.Text != nil {
		var err error
		material.FullText, units, structure, err = seed.Text.Snapshot()
		require.NoError(t, err)
		material.DocumentDigest = seed.Text.DocumentDigest
		material.DocumentDigestOrigin = domain.DocumentDigestOriginCatalogFile
		if seed.Text.EPUB != nil {
			material.Content = seed.Text.EPUB
		}
	}
	source, err := h.store.PutSourceMaterialWithExtractedSnapshot(h.ctx, material, units, structure)
	require.NoError(t, err)
	if seed.Text != nil {
		for _, digest := range seed.Text.AcceptedDigests {
			require.NoError(t, h.store.FillContentRevisionDocumentDigest(h.ctx, owner, source.ContentRevisionID, digest, domain.DocumentDigestOriginLibraryFile))
		}
	}
	book, err := h.store.CreateBook(h.ctx, domain.Book{OwnerID: owner, Title: source.Title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language})
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(h.ctx, owner, book.ID, source.ID))
	if seed.SourceIdentifier != "" {
		require.NoError(t, h.store.AddBookAlias(h.ctx, owner, book.ID, domain.AliasStrongBibliographic, domain.NamespaceSourceIdentifier, seed.SourceIdentifier))
	}
	if seed.Text != nil {
		h.leaveUnitsOutOfStudy(t, owner, source.ID, seed.Text.Units)
	}
	if seed.Unanalysed {
		return book.ID
	}
	runID, corpusID := h.completeAnalysis(t, owner, book.ID, source.ID, identifier, language, seed.Imported)
	if seed.Text != nil {
		h.wordBooks[book.ID] = true
		h.seedUnitWords(t, owner, source.ID, runID, corpusID, language)
	}
	if len(seed.Occurrences) > 0 {
		h.seedLemmaOccurrences(t, owner, book.ID, source.ID, runID, corpusID, language, seed.Occurrences)
	}
	var imported []domain.SnapshotIdentity
	for _, identity := range seed.Vocabulary {
		if seed.Imported {
			imported = append(imported, identity)
			continue
		}
		testutil.SeedCorpusWords(t, h.ctx, h.store.Pool(), owner, corpusID, identity.Language, testutil.CorpusWord{
			Lemma: identity.CanonicalLemma, UPOS: identity.UPOS,
			LexicalDiscriminator: identity.LexicalDiscriminator, Headword: identity.Headword,
			Fragment: seed.DeclaresUnusable(identity), Occurrences: 5,
		})
	}
	if len(imported) > 0 {
		h.seedImportedVocabulary(t, owner, book.ID, source.ID, runID, corpusID, seed, imported)
	}
	return book.ID
}

// SeedPrimerSource creates a Started Book whose upcoming text holds each given
// word with its count, so the store's Primer span reads exactly those words.
func (h *postgresHarness) SeedPrimerSource(t *testing.T, owner, language string, words map[domain.StudyItem]domain.StudyPrimerSignal) string {
	t.Helper()
	h.books++
	identifier := fmt.Sprintf("contract-primer-%d", h.books)
	const fullText = "contract primer source"
	unitID := domain.EPUBUnitID(0, "primer")
	material := domain.SourceMaterial{
		OwnerID: owner, Language: language, SourceIdentifier: identifier, Title: "Contract Primer Book",
		MediaType: "application/epub+zip", Content: []byte(fullText), FullText: fullText,
	}
	units := domain.ExtractedUnits{SchemaVersion: 1, Units: []domain.ExtractedUnit{{
		ID: unitID, Order: 0, SpineIndex: 0, ManifestID: "primer", Text: fullText, EndOffset: uint64(len(fullText)),
	}}}
	source, err := h.store.PutSourceMaterialWithExtractedSnapshot(h.ctx, material, units, domain.SnapshotStructure{})
	require.NoError(t, err)
	book, err := h.store.CreateBook(h.ctx, domain.Book{OwnerID: owner, Title: source.Title, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageTag: language})
	require.NoError(t, err)
	require.NoError(t, h.store.LinkSourceToBook(h.ctx, owner, book.ID, source.ID))
	runID, corpusID := h.completeAnalysis(t, owner, book.ID, source.ID, identifier, language, false)

	items := make([]domain.StudyItem, 0, len(words))
	for item := range words {
		items = append(items, item)
	}
	slices.SortFunc(items, func(a, b domain.StudyItem) int { return strings.Compare(a.CanonicalLemma, b.CanonicalLemma) })
	var ordinal, offset int64
	for _, item := range items {
		count := max(words[item].Count, 1)
		sentence := testutil.CorpusSentence(language, testutil.CorpusWord{Lemma: item.CanonicalLemma, UPOS: item.UPOS})
		for range count {
			ordinal, offset = testutil.SeedCorpusSentence(t, h.ctx, h.store.Pool(), owner, corpusID, language, runID, unitID, ordinal, offset, sentence)
		}
	}
	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(h.ctx, tx, owner, book.ID, source.ID, runID, corpusID, language))
	require.NoError(t, tx.Commit(h.ctx))

	digest := fmt.Sprintf("contractprimer%d%032x", h.books, time.Now().UnixNano())
	device, err := h.store.CreateDevice(h.ctx, owner, "Contract Primer Device", fmt.Sprintf("contract-primer-device-%d", h.books), "keyhash")
	require.NoError(t, err)
	observed := time.Now().UTC()
	receipt, err := h.store.RecordBookStatuses(h.ctx, owner, device.ID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: digest, Title: book.Title, Authors: "Contract"}},
		Statuses: []domain.BookStatusReport{{
			Digest: digest, Status: domain.BookStatusReading,
			StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	require.NoError(t, h.store.LinkUnlinkedDocument(h.ctx, owner, digest, book.ID))
	return book.ID
}

// leaveUnitsOutOfStudy marks the seeded units flagged Unselected as not
// selected, as front and back matter would be. Units are immutable once
// written, so the seed lifts the guard for its own transaction only.
func (h *postgresHarness) leaveUnitsOutOfStudy(t *testing.T, owner, sourceID string, units []storecontract.UnitSeed) {
	t.Helper()
	var spine []int64
	for _, unit := range units {
		if unit.Unselected {
			spine = append(spine, int64(unit.SpineIndex))
		}
	}
	if len(spine) == 0 {
		return
	}
	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	testutil.Cleanup(t, "unit selection seed rollback", func() error { return txcleanup.Rollback(h.ctx, tx) })
	_, err = tx.Exec(h.ctx, `ALTER TABLE source_material_units DISABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	tag, err := tx.Exec(h.ctx, `UPDATE source_material_units SET selected = false WHERE owner_id = $1 AND spine_index = ANY($3) AND snapshot_id = (SELECT current_snapshot_id FROM source_materials WHERE owner_id = $1 AND id = $2)`, owner, sourceID, spine)
	require.NoError(t, err)
	require.EqualValues(t, len(spine), tag.RowsAffected())
	_, err = tx.Exec(h.ctx, `ALTER TABLE source_material_units ENABLE TRIGGER source_material_units_immutable`)
	require.NoError(t, err)
	require.NoError(t, tx.Commit(h.ctx))
}

// completeAnalysis runs the Book's analysis to completion as analysis does,
// makes it the Book's current analysis, and returns its run and corpus IDs.
func (h *postgresHarness) completeAnalysis(t *testing.T, owner, bookID, sourceID, identifier, language string, imported bool) (string, string) {
	t.Helper()
	analysisRiver, err := analysis.NewClient(h.store.Pool(), h.store, &analyzertest.Fake{}, analyzertest.ReadyDepparseCapabilityProvider(), time.Now)
	require.NoError(t, err)
	handle, err := analysis.NewService(h.store.Pool(), analysisRiver).SubmitAnalysis(h.ctx, owner, sourceID)
	require.NoError(t, err)
	artifactHash := "sha256:" + identifier
	profile, version := "casefold", "1"
	if imported {
		profile, version = "ancient-greek/1", "1"
	}
	h.exec(t, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version) VALUES($1,$2,'1',$3,$4,'fake','1')`, artifactHash, language, profile, version)
	corpusID := uuid.NewString()
	h.exec(t, `INSERT INTO corpora(id,owner_id,source_material_id,artifact_hash,analysis_run_id,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count) VALUES($1,$2,$3,$4,$5,'complete',0,0,1,1,0,1,1,0)`, corpusID, owner, sourceID, artifactHash, handle.RunID)
	h.exec(t, `UPDATE analysis_runs SET state='completed',corpus_id=$2,completed_at=now(),updated_at=now() WHERE owner_id=$1 AND id=$3`, owner, corpusID, handle.RunID)
	h.exec(t, `UPDATE analysis_run_attempts SET state='completed',finalized_at=now() WHERE run_id=$1`, handle.RunID)
	h.exec(t, `UPDATE analysis_jobs SET corpus_id=$2,progress=100,updated_at=now() WHERE owner_id=$1 AND analysis_run_id=$3`, owner, corpusID, handle.RunID)
	if imported {
		h.exec(t, `UPDATE analysis_runs SET syntax_state='absent' WHERE owner_id=$1 AND id=$2`, owner, handle.RunID)
	}
	h.exec(t, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, owner, bookID, sourceID, handle.RunID)
	return handle.RunID, corpusID
}

// seedImportedVocabulary stores each imported identity's three occurrences in
// the Book's single extracted unit, then builds the Book's vocabulary count
// projection. Three in-Book occurrences qualify every identity for the Reading
// freeze, and the tokens carry the identity's source discriminator and headword.
// An identity the seed declares unusable gets fragments instead of gate-passing
// sentences.
func (h *postgresHarness) seedImportedVocabulary(t *testing.T, owner, bookID, sourceID, runID, corpusID string, seed storecontract.BookSeed, identities []domain.SnapshotIdentity) {
	t.Helper()
	unitID := domain.EPUBUnitID(0, "unit")
	ordinal, start := int64(0), int64(0)
	language := identities[0].Language
	for _, identity := range identities {
		word := testutil.CorpusWord{
			Lemma: identity.CanonicalLemma, UPOS: identity.UPOS,
			LexicalDiscriminator: identity.LexicalDiscriminator, Headword: identity.Headword,
			Fragment: seed.DeclaresUnusable(identity),
		}
		sentence := testutil.CorpusSentence(language, word)
		for range 3 {
			ordinal, start = testutil.SeedCorpusSentence(t, h.ctx, h.store.Pool(), owner, corpusID, language, runID, unitID, ordinal, start, sentence)
		}
	}
	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(h.ctx, tx, owner, bookID, sourceID, runID, corpusID, language))
	require.NoError(t, tx.Commit(h.ctx))
}

// seedLemmaOccurrences stores the scenario's occurrences as analysis would, one
// sentence each in the Book's extracted unit, then builds the Book's vocabulary
// count projection so lemma review previews are ready.
func (h *postgresHarness) seedLemmaOccurrences(t *testing.T, owner, bookID, sourceID, runID, corpusID, language string, seeds []storecontract.OccurrenceSeed) {
	t.Helper()
	unitID := domain.EPUBUnitID(0, "unit")
	start := int64(0)
	for ordinal, seed := range seeds {
		end := start + int64(utf8.RuneCountInString(seed.Surface))
		h.exec(t, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, owner, runID, corpusID, unitID, ordinal, seed.Surface, start, end)
		h.exec(t, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset) VALUES($1,$2,$3,$4,$5,0,$6,$7,$7,$8,$11,0,'{}',$9,$10)`, owner, language, runID, corpusID, ordinal, seed.Surface, seed.Lemma, string(seed.UPOS), start, end, seed.DependencyOrRoot())
		start = end + 1
	}
	tx, err := h.store.Pool().Begin(h.ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(h.ctx, tx, owner, bookID, sourceID, runID, corpusID, language))
	require.NoError(t, tx.Commit(h.ctx))
	h.seedContractReadSpan(t, owner, bookID, runID, corpusID, unitID, start)
}

// seedContractReadSpan places one counting Read span over the unit's sentences,
// so a Book seeded for the Study contract has Read text in the new rule. The
// scenarios that read Review contexts predate Read text deciding them.
func (h *postgresHarness) seedContractReadSpan(t *testing.T, owner, bookID, runID, corpusID, unitID string, end int64) {
	t.Helper()
	device, err := h.store.CreateDevice(h.ctx, owner, "Contract Read", "contract-read-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	testutil.SeedBookReadSpan(t, h.ctx, h.store.Pool(), owner, device.ID, bookID, runID, corpusID, unitID, 0, end, time.Now())
}

func (h *postgresHarness) GetCurrentReadingAcrossLanguages(owner string) (domain.CurrentReading, error) {
	return h.store.GetCurrentReadingAcrossLanguages(h.ctx, owner)
}

func (h *postgresHarness) ListLemmaReviewOccurrences(owner, bookID, surface string) ([]domain.LemmaReviewOccurrence, error) {
	return h.store.ListLemmaReviewOccurrences(h.ctx, owner, bookID, surface)
}

func (h *postgresHarness) ListCorpusLemmaReviewOccurrences(owner, language, surface, lemma string) ([]domain.LemmaReviewOccurrence, error) {
	return h.store.ListCorpusLemmaReviewOccurrences(h.ctx, owner, language, surface, lemma)
}

func (h *postgresHarness) ReadLemmaReviewProposal(proposal domain.LemmaReviewProposal) (domain.LemmaReviewPreview, error) {
	return h.store.ReadLemmaReviewProposal(h.ctx, proposal)
}

func (h *postgresHarness) PutLemmaDecisionProposal(proposal domain.LemmaReviewProposal, expectedFingerprint string) error {
	return h.store.PutLemmaDecisionProposal(h.ctx, proposal, expectedFingerprint)
}

func (h *postgresHarness) GetStudyStream(owner, language string) (domain.StudyStream, error) {
	return h.store.GetStudyStream(h.ctx, owner, language)
}

func (h *postgresHarness) GetStudyStreamAmong(owner, language string, identities []domain.StudyItem) (domain.StudyStream, error) {
	return h.store.GetStudyStreamAmong(h.ctx, owner, language, identities)
}

func (h *postgresHarness) StudyPrimerSignals(owner, language string, span int) (domain.StudyPrimerSignals, error) {
	return h.store.StudyPrimerSignals(h.ctx, owner, language, span)
}

func (h *postgresHarness) ListStudyCandidatesAmong(owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error) {
	return h.store.ListStudyCandidatesAmong(h.ctx, owner, language, identities)
}

func (h *postgresHarness) ListStudyCandidates(owner, language string) ([]domain.StudyCandidate, error) {
	return h.store.ListStudyCandidates(h.ctx, owner, language)
}

func (h *postgresHarness) ListStudyFrequencyForms(owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return h.store.ListStudyFrequencyForms(h.ctx, owner, language, identities)
}

func (h *postgresHarness) ListStudyScreeningCandidates(owner, language string) ([]domain.StudyScreeningCandidate, error) {
	return h.store.ListStudyScreeningCandidates(h.ctx, owner, language)
}

func (h *postgresHarness) RecordStudyScreeningPage(owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	return h.store.RecordStudyScreeningPage(h.ctx, owner, language, answer)
}

func (h *postgresHarness) CountStudyScreenedWords(owner, language string) (int, error) {
	return h.store.CountStudyScreenedWords(h.ctx, owner, language)
}

func (h *postgresHarness) ListStudyPreScreenedWords(owner, language string) ([]domain.StudyPreScreenedWord, error) {
	return h.store.ListStudyPreScreenedWords(h.ctx, owner, language)
}

func (h *postgresHarness) RecordStudyPreScreenedEntrances(owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	return h.store.RecordStudyPreScreenedEntrances(h.ctx, owner, language, identities, now)
}

func (h *postgresHarness) ListCurrentStudyMaterial(owner, language string) ([]domain.StudyMaterial, error) {
	return h.store.ListCurrentStudyMaterial(h.ctx, owner, language)
}

func (h *postgresHarness) GetStudyMaterial(owner, id string) (domain.StudyMaterial, error) {
	return h.store.GetStudyMaterial(h.ctx, owner, id)
}

func (h *postgresHarness) CountStudyMaterial(owner, language string) (domain.StudyMaterialCounts, error) {
	return h.store.CountStudyMaterial(h.ctx, owner, language)
}

func (h *postgresHarness) ReserveStudyMaterial(owner string, identity domain.StudyItem) (string, bool, error) {
	return h.store.ReserveStudyMaterial(h.ctx, owner, identity)
}

func (h *postgresHarness) RecordStudyMaterialReady(owner, id string, content domain.StudyMaterialReadyContent) error {
	return h.store.RecordStudyMaterialReady(h.ctx, owner, id, content)
}

func (h *postgresHarness) ListStudyProgress(owner, language string) ([]domain.StudyProgress, error) {
	return h.store.ListStudyProgress(h.ctx, owner, language)
}

func (h *postgresHarness) EnsureStudyDayPlan(owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	return h.store.EnsureStudyDayPlan(h.ctx, owner, language, now)
}

func (h *postgresHarness) GetStudyDayPlan(owner, language, studyDay string) (domain.StudyDayPlan, error) {
	return h.store.GetStudyDayPlan(h.ctx, owner, language, studyDay)
}

func (h *postgresHarness) CountIncompleteStudyDayPlanItemsByLanguage(owner string, now time.Time) (map[string]int, error) {
	return h.store.CountIncompleteStudyDayPlanItemsByLanguage(h.ctx, owner, now)
}

func (h *postgresHarness) StartStudyDayPlan(owner, planID string, now time.Time) error {
	return h.store.StartStudyDayPlan(h.ctx, owner, planID, now)
}

func (h *postgresHarness) ShowStudyDayPlanItem(owner, planID, itemID string, now time.Time) error {
	return h.store.ShowStudyDayPlanItem(h.ctx, owner, planID, itemID, now)
}

func (h *postgresHarness) RemoveStudyDayPlanItem(owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error {
	return h.store.RemoveStudyDayPlanItem(h.ctx, owner, planID, itemID, reason, now)
}

func (h *postgresHarness) TopUpStudyDayPlanNewWords(owner, planID string, now time.Time) (domain.StudyDayPlan, error) {
	return h.store.TopUpStudyDayPlanNewWords(h.ctx, owner, planID, now)
}

func (h *postgresHarness) SwapStaleStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	return h.store.SwapStaleStudyDayPlanNewWord(h.ctx, owner, planID, itemID, now)
}

func (h *postgresHarness) PresentStudyDayPlanNewWord(owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	return h.store.PresentStudyDayPlanNewWord(h.ctx, owner, planID, itemID, now)
}

func (h *postgresHarness) SetNoNewWordsToday(owner, language string, disabled bool, now time.Time) error {
	return h.store.SetNoNewWordsToday(h.ctx, owner, language, disabled, now)
}

func (h *postgresHarness) StudyReviewForecast(owner, language string, now time.Time) (int, error) {
	return h.store.StudyReviewForecast(h.ctx, owner, language, now)
}

// SeedStudyPreScreen restores a Primer card first answered Already known, as a
// pre-screen released by a Lookup before ADR 0194 becomes Pre-screened again on
// read.
func (h *postgresHarness) SeedStudyPreScreen(t *testing.T, owner, language string, identity domain.StudyItem, at time.Time) {
	t.Helper()
	var batchID string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at)
VALUES ($1, $2, $3, 'taken', $4, $4)
RETURNING id::text`, owner, language, at.UTC().Format(time.DateOnly), at.UTC()).Scan(&batchID))
	_, err := h.store.Pool().Exec(h.ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, "position",
                               first_answer, first_answered_at, checked_at)
VALUES ($1, $2, $3, $4, $5, $6, 0, 'already-known', $7, $7)`,
		owner, batchID, language, identity.CanonicalLemma, string(identity.UPOS), identity.LexicalDiscriminator, at.UTC())
	require.NoError(t, err)
}

func (h *postgresHarness) SeedIntroducedStudyWord(t *testing.T, owner string, identity domain.StudyItem, materialID string, now time.Time) domain.StudyProgress {
	t.Helper()
	var id string
	err := h.store.Pool().QueryRow(h.ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning,
                            learned_sense_ids, learned_entry_ids, learned_dictionary_pin, state, due, created_at, updated_at)
SELECT m.owner_id, m.item_kind, m.language, m.canonical_lemma, m.upos, m.lexical_discriminator, m.id, $2, m.gloss,
       m.cited_sense_ids, m.cited_entry_ids, m.dictionary_pin, 'new', $2, $2, $2
  FROM study_material m WHERE m.owner_id = $1 AND m.id = $3::uuid
ON CONFLICT (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator) DO NOTHING
RETURNING id::text`, owner, now.UTC(), materialID).Scan(&id)
	require.NoError(t, err)
	progress, err := h.store.GetStudyProgress(h.ctx, owner, id)
	require.NoError(t, err)
	progress.StudyItem = identity
	return progress
}

func (h *postgresHarness) ListStudyPrimerCardRecords(owner, language string) ([]domain.StudyPrimerCardRecord, error) {
	return h.store.ListStudyPrimerCardRecords(h.ctx, owner, language)
}

func (h *postgresHarness) AnswerStudyPrimerCard(owner, language, cardID string, answer domain.StudyGrade, now time.Time) error {
	return h.store.AnswerStudyPrimerCard(h.ctx, owner, language, cardID, answer, now)
}

func (h *postgresHarness) RevealStudyPrimerCard(owner, language, cardID string, now time.Time) error {
	return h.store.RevealStudyPrimerCard(h.ctx, owner, language, cardID, now)
}

func (h *postgresHarness) StartStudyPrimerSession(owner, language string, span int, now time.Time, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	return h.store.StartStudyPrimerSession(h.ctx, owner, language, span, now, words)
}

func (h *postgresHarness) StudyPrimerSession(owner, language, batchID string) (domain.StudyPrimerBatch, error) {
	return h.store.StudyPrimerSession(h.ctx, owner, language, batchID)
}

func (h *postgresHarness) StudyPrimerSessionCards(owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	return h.store.StudyPrimerSessionCards(h.ctx, owner, language, batchID)
}

func (h *postgresHarness) TakeStudyPrimerCardMaterial(owner, language, cardID string, now time.Time) (domain.StudyPrimerCard, error) {
	return h.store.TakeStudyPrimerCardMaterial(h.ctx, owner, language, cardID, now)
}

func (h *postgresHarness) RecordStudyPrimerChecklistPage(owner, language, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error) {
	return h.store.RecordStudyPrimerChecklistPage(h.ctx, owner, language, sessionID, answer)
}

func (h *postgresHarness) NextStudyCard(owner, language string, now time.Time) (domain.StudyCard, error) {
	return h.store.NextStudyCard(h.ctx, owner, language, now)
}

func (h *postgresHarness) RecordStudyGrade(owner string, record domain.StudyGradeRecord) error {
	return h.store.RecordStudyGrade(h.ctx, owner, record)
}

func (h *postgresHarness) RecordStudyAlreadyKnown(owner string, record domain.StudyAlreadyKnownRecord) error {
	return h.store.RecordStudyAlreadyKnown(h.ctx, owner, record)
}

func (h *postgresHarness) ListStudyAlreadyKnownEvents(owner, language string) ([]domain.StudyAlreadyKnownEvent, error) {
	return h.store.ListStudyAlreadyKnownEvents(h.ctx, owner, language)
}

func (h *postgresHarness) ListStudyReviewLog(owner, progressID string) ([]domain.StudyReviewLog, error) {
	return h.store.ListStudyReviewLog(h.ctx, owner, progressID)
}

func (h *postgresHarness) ListStudyReviewContexts(owner, language, progressID string) ([]domain.ReviewContext, error) {
	return h.store.ListStudyReviewContexts(h.ctx, owner, language, progressID)
}

func (h *postgresHarness) RecordStudyReviewContext(owner string, record domain.ReviewContextRecord) error {
	return h.store.RecordStudyReviewContext(h.ctx, owner, record)
}

func (h *postgresHarness) RecordStudyMaterialUnpreparable(owner, id, reason string) error {
	return h.store.RecordStudyMaterialUnpreparable(h.ctx, owner, id, reason)
}

func (h *postgresHarness) SeedDevice(t *testing.T, owner, name string) string {
	t.Helper()
	h.books++
	device, err := h.store.CreateDevice(h.ctx, owner, name, fmt.Sprintf("contract-device-%d", h.books), "key-hash")
	require.NoError(t, err)
	return device.ID
}

// SeedDismissedDocument dismisses the owner's pushed Document digest.
func (h *postgresHarness) SeedDismissedDocument(t *testing.T, owner, digest string) {
	t.Helper()
	tag, err := h.store.Pool().Exec(h.ctx, `UPDATE kosync_documents SET dismissed_at = now() WHERE owner_id = $1 AND document_digest = $2`, owner, digest)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "the digest was pushed before it was dismissed")
}

// SeedLookupDecision records the learner decision the resolution names on the
// occurrence the Lookup resolved to: an exclusion for a nil Identity, or a
// correction to the identity's lemma. When the resolution names a Multiword
// token's words, it also records that token and each word's decision. A later
// call replaces the first.
func (h *postgresHarness) SeedLookupDecision(t *testing.T, owner, bookID, digest, word string, at time.Time, resolution domain.LookupResolution) {
	t.Helper()
	require.True(t, resolution.Resolved, "the seeded Lookup resolved")
	var runID, corpusID, unitID string
	var start, end, sentence, token int64
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `
		SELECT r.analysis_run_id::text, c.id::text, r.unit_id, r.span_start, r.span_end, r.sentence_ordinal, r.token_ordinal
		  FROM lookups l
		  JOIN document_links k ON k.owner_id = l.owner_id AND k.document_digest = l.document_digest AND k.book_id = $5
		  JOIN lookup_resolutions r ON r.lookup_id = l.id
		  JOIN corpora c ON c.owner_id = l.owner_id AND c.analysis_run_id = r.analysis_run_id
		 WHERE l.owner_id = $1 AND l.document_digest = $2 AND l.word = $3 AND l.looked_up_at = $4`,
		owner, digest, word, at, bookID).Scan(&runID, &corpusID, &unitID, &start, &end, &sentence, &token))
	h.seedLookupMultiword(t, owner, bookID, runID, corpusID, unitID, sentence, token, resolution.Words)
	h.seedLookupCorrection(t, owner, bookID, corpusID, runID, unitID, start, end, resolution.Identity)
}

// seedLookupMultiword records the Multiword token a seeded resolution names and
// each of its words' decisions, so the store reads the words from the analysis
// as it does for a resolved Lookup.
func (h *postgresHarness) seedLookupMultiword(t *testing.T, owner, bookID, runID, corpusID, unitID string, sentence, first int64, words []domain.LookupWord) {
	t.Helper()
	if len(words) == 0 {
		return
	}
	last := first + int64(len(words)) - 1
	rows, err := h.store.Pool().Query(h.ctx, `
		SELECT token_ordinal, surface, start_offset, end_offset
		  FROM corpus_tokens
		 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4
		   AND token_ordinal BETWEEN $5 AND $6
		 ORDER BY token_ordinal`, owner, runID, corpusID, sentence, first, last)
	require.NoError(t, err)
	t.Cleanup(func() { rows.Close() })
	type tokenAt struct {
		ordinal    int64
		surface    string
		start, end int64
	}
	var tokens []tokenAt
	for rows.Next() {
		var at tokenAt
		require.NoError(t, rows.Scan(&at.ordinal, &at.surface, &at.start, &at.end))
		tokens = append(tokens, at)
	}
	require.NoError(t, rows.Err())
	require.Len(t, tokens, len(words), "the analysis has the Multiword's words")
	written := make([]string, len(tokens))
	for i, at := range tokens {
		require.Equal(t, words[i].Surface, at.surface, "the seeded word is the analysis token")
		written[i] = at.surface
	}
	h.exec(t, `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (analysis_run_id,sentence_ordinal,first_word_ordinal)
		DO UPDATE SET corpus_id=EXCLUDED.corpus_id, last_word_ordinal=EXCLUDED.last_word_ordinal,
		              written_form=EXCLUDED.written_form, start_offset=EXCLUDED.start_offset, end_offset=EXCLUDED.end_offset`,
		owner, runID, corpusID, sentence, first, last, strings.Join(written, " "), tokens[0].start, tokens[len(tokens)-1].end)
	for i, at := range tokens {
		h.seedLookupCorrection(t, owner, bookID, corpusID, runID, unitID, at.start, at.end, words[i].Identity)
	}
}

// seedLookupCorrection records one occurrence's effective identity as the
// decision it means: an exclusion for a nil identity, or a lemma correction.
func (h *postgresHarness) seedLookupCorrection(t *testing.T, owner, bookID, corpusID, runID, unitID string, start, end int64, identity *domain.LookupIdentity) {
	t.Helper()
	var lemma, profile, version *string
	if identity != nil {
		lemma, profile, version = &identity.CanonicalLemma, new("test"), new("1")
	}
	h.exec(t, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (owner_id,book_id,analysis_run_id,source_document_id,start_offset,end_offset)
		DO UPDATE SET canonical_lemma=EXCLUDED.canonical_lemma, normalization_profile=EXCLUDED.normalization_profile,
		              normalization_version=EXCLUDED.normalization_version, excluded=EXCLUDED.excluded, updated_at=now()`,
		owner, bookID, corpusID, runID, unitID, start, end, lemma, profile, version, identity == nil)
}

// SeedBookAnalysis completes an analysis for the Book's source and publishes it.
// A Book that is analysed already gets another run, which replaces the current
// analysis as a re-analysis does.
func (h *postgresHarness) SeedBookAnalysis(t *testing.T, owner, bookID string) {
	t.Helper()
	h.books++
	var sourceID, language string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT s.id::text, s.language FROM source_materials s WHERE s.owner_id = $1 AND s.book_id = $2`, owner, bookID).Scan(&sourceID, &language))
	identifier := fmt.Sprintf("contract-reanalysis-%d", h.books)
	var runID, corpusID string
	var current string
	err := h.store.Pool().QueryRow(h.ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2`, owner, bookID).Scan(&current)
	if err == nil {
		runID, corpusID = h.reanalyse(t, owner, bookID, sourceID, current, identifier, language)
	} else {
		require.ErrorIs(t, err, pgx.ErrNoRows)
		runID, corpusID = h.completeAnalysis(t, owner, bookID, sourceID, identifier, language, false)
	}
	if h.wordBooks[bookID] {
		h.seedUnitWords(t, owner, sourceID, runID, corpusID, language)
	}
}

// SeedStudySentenceChange publishes another analysis of the Book that keeps
// every token's locator and gives the sentence at sentenceOrdinal new text, as
// an Analysis update that changed the sentence boundaries does.
func (h *postgresHarness) SeedStudySentenceChange(t *testing.T, owner, bookID string, sentenceOrdinal int64, sentence string) {
	t.Helper()
	h.books++
	var sourceID, language, current string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT s.id::text, s.language FROM source_materials s WHERE s.owner_id = $1 AND s.book_id = $2`, owner, bookID).Scan(&sourceID, &language))
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT id::text FROM analysis_runs WHERE owner_id = $1 AND id = (SELECT analysis_run_id FROM book_current_analyses WHERE owner_id = $1 AND book_id = $2)`, owner, bookID).Scan(&current))
	identifier := fmt.Sprintf("contract-sentence-change-%d", h.books)
	runID, newCorpus := h.reanalyse(t, owner, bookID, sourceID, current, identifier, language)
	h.exec(t, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset)
SELECT owner_id,$3,$4,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset FROM corpus_sentences WHERE owner_id = $1 AND analysis_run_id = $2`, owner, current, runID, newCorpus)
	h.exec(t, `UPDATE corpus_sentences SET sentence_text = $4 WHERE owner_id = $1 AND analysis_run_id = $2 AND sentence_ordinal = $3`, owner, runID, sentenceOrdinal, sentence)
	h.exec(t, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword)
SELECT owner_id,language,$3,$4,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset,lexical_discriminator,headword FROM corpus_tokens WHERE owner_id = $1 AND analysis_run_id = $2`, owner, current, runID, newCorpus)
}

// reanalyse completes another run over the current run's content and snapshot
// and publishes it in place of the current analysis.
func (h *postgresHarness) reanalyse(t *testing.T, owner, bookID, sourceID, current, identifier, language string) (string, string) {
	t.Helper()
	var runID string
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at)
SELECT owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,$3,'completed',now() FROM analysis_runs WHERE owner_id = $1 AND id = $2 RETURNING id::text`, owner, current, identifier).Scan(&runID))
	artifactHash := "sha256:" + identifier
	h.exec(t, `INSERT INTO normalized_corpus_artifacts(content_hash,language,schema_version,normalization_profile,normalization_version,analyzer_name,analyzer_version) VALUES($1,$2,'1','casefold','1','fake','1')`, artifactHash, language)
	corpusID := uuid.NewString()
	h.exec(t, `INSERT INTO corpora(id,owner_id,source_material_id,artifact_hash,analysis_run_id,status,analyzable_token_count,distinct_lemma_count,sentence_count,normalized_token_count,empty_sentence_count,median_sentence_token_count,p90_sentence_token_count,long_sentence_count) VALUES($1,$2,$3,$4,$5,'complete',0,0,1,1,0,1,1,0)`, corpusID, owner, sourceID, artifactHash, runID)
	h.exec(t, `UPDATE analysis_runs SET corpus_id = $3 WHERE owner_id = $1 AND id = $2`, owner, runID, corpusID)
	h.exec(t, `UPDATE book_current_analyses SET analysis_run_id = $3, promoted_at = now() WHERE owner_id = $1 AND book_id = $2`, owner, bookID, runID)
	return runID, corpusID
}

// seedUnitWords analyses the text of the source's current snapshot as the
// contract fixtures model it: each unit is one sentence and each of its
// whitespace-separated words a noun whose lemma is the word in lower case.
func (h *postgresHarness) seedUnitWords(t *testing.T, owner, sourceID, runID, corpusID, language string) {
	t.Helper()
	rows, err := h.store.Pool().Query(h.ctx, `SELECT u.unit_id, u.text FROM source_material_units u JOIN source_materials m ON m.owner_id = u.owner_id AND m.id = u.source_material_id AND m.current_snapshot_id = u.snapshot_id WHERE u.owner_id = $1 AND u.source_material_id = $2 ORDER BY u.unit_order`, owner, sourceID)
	require.NoError(t, err)
	type unit struct{ id, text string }
	var units []unit
	for rows.Next() {
		var u unit
		require.NoError(t, rows.Scan(&u.id, &u.text))
		units = append(units, u)
	}
	rows.Close()
	require.NoError(t, rows.Err())
	for ordinal, u := range units {
		h.exec(t, `INSERT INTO corpus_sentences(owner_id,analysis_run_id,corpus_id,unit_id,sentence_ordinal,sentence_text,start_offset,end_offset) VALUES($1,$2,$3,$4,$5,$6,0,$7)`, owner, runID, corpusID, u.id, ordinal, u.text, utf8.RuneCountInString(u.text))
		runes, token := []rune(u.text), 0
		for start := 0; start < len(runes); {
			if unicode.IsSpace(runes[start]) {
				start++
				continue
			}
			end := start
			for end < len(runes) && !unicode.IsSpace(runes[end]) {
				end++
			}
			word := string(runes[start:end])
			h.exec(t, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8,'NOUN','root',0,'{}',$9,$10)`, owner, language, runID, corpusID, ordinal, token, word, strings.ToLower(word), start, end)
			token++
			start = end
		}
	}
}

// SeedBookDocumentDigest adds a content revision accepting the digest to the
// Book's source, as a superseded file would leave behind. The digest is held
// only in the revision's digest set; the revision's own column stays NULL.
func (h *postgresHarness) SeedBookDocumentDigest(t *testing.T, owner, bookID, digest string) {
	t.Helper()
	h.books++
	_, err := h.store.Pool().Exec(h.ctx, `
WITH revision AS (
  INSERT INTO source_content_revisions (owner_id, source_material_id, digest_version, content_digest, content, full_text)
  SELECT s.owner_id, s.id, 0, 'legacy:contract-' || $4::text, ''::bytea, ''
    FROM source_materials s WHERE s.owner_id = $1 AND s.book_id = $2
  RETURNING owner_id, revision_id)
INSERT INTO source_content_revision_document_digests (owner_id, revision_id, document_digest, origin)
SELECT owner_id, revision_id, $3, 'catalog_file' FROM revision`, owner, bookID, digest, strconv.Itoa(h.books))
	require.NoError(t, err)
}

func (h *postgresHarness) RecordKosyncPush(owner, deviceID string, push domain.KosyncPush, at time.Time) error {
	return h.store.RecordKosyncPush(h.ctx, owner, deviceID, push, at)
}

func (h *postgresHarness) KosyncProgress(owner, document string) (domain.KosyncProgress, error) {
	return h.store.KosyncProgress(h.ctx, owner, document)
}

func (h *postgresHarness) PositionReportCount(t *testing.T, owner, bookID string) int {
	t.Helper()
	var count int
	require.NoError(t, h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM reading_position_reports WHERE owner_id = $1 AND book_id = $2`, owner, bookID).Scan(&count))
	return count
}

func (h *postgresHarness) ListUnlinkedDocuments(owner string) ([]domain.UnlinkedDocument, error) {
	return h.store.ListUnlinkedDocuments(h.ctx, owner)
}

func (h *postgresHarness) ListConfirmedDocumentLinks(owner string) ([]domain.ConfirmedDocumentLink, error) {
	return h.store.ListConfirmedDocumentLinks(h.ctx, owner)
}

func (h *postgresHarness) UnlinkDocument(owner, bookID, digest string) error {
	return h.store.UnlinkDocument(h.ctx, owner, bookID, digest)
}

func (h *postgresHarness) DismissUnlinkedDocument(owner, digest string, at time.Time) error {
	return h.store.DismissUnlinkedDocument(h.ctx, owner, digest, at)
}

func (h *postgresHarness) LinkUnlinkedDocument(owner, digest, bookID string) error {
	return h.store.LinkUnlinkedDocument(h.ctx, owner, digest, bookID)
}

func (h *postgresHarness) ListAmbiguousDocuments(owner string) ([]domain.AmbiguousDocument, error) {
	return h.store.ListAmbiguousDocuments(h.ctx, owner)
}

func (h *postgresHarness) ResolveAmbiguousDocument(owner, digest, bookID string) error {
	return h.store.ResolveAmbiguousDocument(h.ctx, owner, digest, bookID)
}

func (h *postgresHarness) RecordLookups(owner, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	return h.store.RecordLookups(h.ctx, owner, deviceID, batch, at)
}

func (h *postgresHarness) RecordHighlights(owner, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error) {
	return h.store.RecordHighlights(h.ctx, owner, deviceID, batch, at)
}

func (h *postgresHarness) BookHighlights(owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error) {
	return h.store.BookHighlights(h.ctx, owner, bookID, offset, limit)
}

func (h *postgresHarness) ResolveBookHighlights(owner, bookID string) error {
	return h.store.ResolveBookHighlights(h.ctx, owner, bookID)
}

func (h *postgresHarness) IsSentenceHighlighted(owner, bookID, unit string, sentenceOrdinal int64) (bool, error) {
	return h.store.IsSentenceHighlighted(h.ctx, owner, bookID, unit, sentenceOrdinal)
}

func (h *postgresHarness) StoredHighlights(owner, digest string) (int, error) {
	var stored int
	err := h.store.Pool().QueryRow(h.ctx, `SELECT count(*) FROM highlights WHERE owner_id = $1 AND document_digest = $2`, owner, digest).Scan(&stored)
	return stored, err
}

func (h *postgresHarness) BookLookups(owner, bookID string, offset, limit int) (domain.BookLookupsPage, error) {
	return h.store.BookLookups(h.ctx, owner, bookID, offset, limit)
}

func (h *postgresHarness) RecordPageVisits(owner, deviceID string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error) {
	return h.store.RecordPageVisits(h.ctx, owner, deviceID, batch, at)
}

func (h *postgresHarness) RecordBookStatuses(owner, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error) {
	return h.store.RecordBookStatuses(h.ctx, owner, deviceID, batch, at)
}

func (h *postgresHarness) BookReadingTime(owner, bookID string) (domain.BookReadingTime, error) {
	return h.store.BookReadingTime(h.ctx, owner, bookID)
}

func (h *postgresHarness) BookReadingDays(owner, bookID string, offset, limit int) (domain.BookReadingDays, error) {
	return h.store.BookReadingDays(h.ctx, owner, bookID, offset, limit)
}

func (h *postgresHarness) ResolveBookLookups(owner, bookID string) error {
	return h.store.ResolveBookLookups(h.ctx, owner, bookID)
}
