package analysis

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/sourcecheck"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// ErrSourceStructureUpdateChanged reports that the checked source structure
// offer, the expected source evidence, or the running extraction contract
// changed after the learner was shown it. Nothing is adopted or queued.
var ErrSourceStructureUpdateChanged = errors.New("source structure update offer changed")

// sourceStructureStore is the persistence the source structure update needs:
// the advisory offer and decision reads, the confirmation's exact source and
// durable check reads, and the owner analysis lock it takes in its adoption
// transaction.
type sourceStructureStore interface {
	SourceStructureUpdateOffers(ctx context.Context, owner string, sourceIDs []string, targetContractVersion int, conventionSet string) ([]persistence.SourceStructureUpdateOffer, error)
	SourceStructureDecisionCounts(ctx context.Context, owner string, sourceIDs []string) ([]persistence.SourceStructureDecisionCount, error)
	SourceStructureAdoptionSource(ctx context.Context, owner, sourceID string) (persistence.SourceStructureAdoptionSource, error)
	GetSourceStructureCheck(ctx context.Context, key domain.SourceStructureCheckKey) (domain.SourceStructureCheck, bool, error)
	LockOwnerAnalysisTx(ctx context.Context, tx pgx.Tx, owner string) error
}

// SourceStructureUpdateCandidates returns, by source ID, the Books whose
// current evidence has a successful update-available structure check for the
// configured target. The counts disclose the confirmed decisions on the
// published analysis that will not carry over. Candidates are advisory: the
// submit path revalidates the check, target and expected source under lock.
func (s *Service) SourceStructureUpdateCandidates(ctx context.Context, owner string, sourceIDs []string) (map[string]domain.SourceStructureUpdateCandidate, error) {
	candidates := map[string]domain.SourceStructureUpdateCandidate{}
	ids := validSourceIDs(sourceIDs)
	target := sourcecheck.ConfiguredTarget()
	configuredTarget := target.Validate() == nil
	if s == nil {
		return candidates, nil
	}
	store := s.analysisPersistence()
	if store == nil || strings.TrimSpace(owner) == "" || len(ids) == 0 || !configuredTarget {
		return candidates, nil
	}
	offers, err := store.SourceStructureUpdateOffers(ctx, owner, ids, target.ContractVersion, target.ConventionSet)
	if err != nil {
		return nil, err
	}
	for _, offer := range offers {
		candidates[offer.SourceMaterialID] = domain.SourceStructureUpdateCandidate{
			ContentRevisionID:     offer.ContentRevisionID,
			SnapshotID:            offer.SnapshotID,
			TargetContractVersion: offer.TargetContractVersion,
			ConventionSet:         offer.ConventionSet,
			ResultIdentity:        offer.ResultIdentity,
		}
	}
	if len(candidates) == 0 {
		return candidates, nil
	}
	countIDs := make([]string, 0, len(candidates))
	for id := range candidates {
		countIDs = append(countIDs, id)
	}
	return s.attachStructureDecisionCounts(ctx, owner, candidates, countIDs)
}

// attachStructureDecisionCounts adds the confirmed decisions on each Book's
// published analysis to the offered updates.
func (s *Service) attachStructureDecisionCounts(ctx context.Context, owner string, candidates map[string]domain.SourceStructureUpdateCandidate, sourceIDs []string) (map[string]domain.SourceStructureUpdateCandidate, error) {
	counts, err := s.analysisPersistence().SourceStructureDecisionCounts(ctx, owner, sourceIDs)
	if err != nil {
		return nil, err
	}
	for _, count := range counts {
		if existing, ok := candidates[count.SourceMaterialID]; ok {
			existing.LemmaCorrections = count.LemmaCorrections
			existing.OccurrenceExclusions = count.OccurrenceExclusions
			candidates[count.SourceMaterialID] = existing
		}
	}
	return candidates, nil
}

// validSourceIDs filters to IDs PostgreSQL can compare as uuid[].
func validSourceIDs(sourceIDs []string) []string {
	ids := make([]string, 0, len(sourceIDs))
	seen := make(map[string]struct{}, len(sourceIDs))
	for _, id := range sourceIDs {
		id = strings.TrimSpace(id)
		if _, err := uuid.Parse(id); err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// loadAdoptionSource is the exact evidence a confirmation reads outside the
// adopting transaction and revalidates under the source lock.
func (s *Service) loadAdoptionSource(ctx context.Context, owner, sourceID string) (persistence.SourceStructureAdoptionSource, error) {
	store := s.analysisPersistence()
	if store == nil {
		return persistence.SourceStructureAdoptionSource{}, domain.ErrAnalysisJobNotFound
	}
	source, err := store.SourceStructureAdoptionSource(ctx, owner, sourceID)
	if errors.Is(err, persistence.ErrNotFound) {
		return persistence.SourceStructureAdoptionSource{}, domain.ErrAnalysisJobNotFound
	}
	if err != nil {
		return persistence.SourceStructureAdoptionSource{}, err
	}
	return source, nil
}

// SubmitSourceStructureUpdate adopts the checked extraction of a Book's
// retained bytes and atomically queues its one snapshot-bound analysis. The
// expected revision, snapshot, target and checked result are revalidated under
// the owner and source locks, so a stale form or concurrent source change
// adopts nothing. An active Reading is allowed: its published analysis and
// confirmed decisions stay until the new run publishes.
func (s *Service) SubmitSourceStructureUpdate(ctx context.Context, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation) (result domain.AnalysisJobHandle, err error) {
	if s == nil || s.client == nil || strings.TrimSpace(owner) == "" || strings.TrimSpace(sourceID) == "" {
		return domain.AnalysisJobHandle{}, errors.New("analysis owner and source are required")
	}
	store := s.analysisPersistence()
	if store == nil {
		return domain.AnalysisJobHandle{}, errors.New("analysis owner and source are required")
	}
	extracted, err := s.checkedStructureExtraction(ctx, owner, bookID, sourceID, expected)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	tx, err := store.Begin(ctx)
	if err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("begin source structure adoption: %w", err)
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	if err = store.LockOwnerAnalysisTx(ctx, tx, owner); err != nil {
		return domain.AnalysisJobHandle{}, fmt.Errorf("lock source structure adoption: %w", err)
	}
	result, err = s.adoptAndQueueStructure(ctx, tx, owner, bookID, sourceID, expected, extracted)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	return result, nil
}

// checkedStructureExtraction re-reads the retained bytes, verifies the checked
// offer and returns the extraction the transaction may adopt. It performs no
// writes.
func (s *Service) checkedStructureExtraction(ctx context.Context, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation) (domain.ExtractedSnapshot, error) {
	source, err := s.loadCheckedStructureSource(ctx, owner, bookID, sourceID, expected)
	if err != nil {
		return domain.ExtractedSnapshot{}, err
	}
	check, found, err := s.analysisPersistence().GetSourceStructureCheck(ctx, domain.SourceStructureCheckKey{
		OwnerID: owner, SourceMaterialID: sourceID, ContentRevisionID: expected.ContentRevisionID,
		SnapshotID: expected.SnapshotID, TargetContractVersion: expected.TargetContractVersion,
		ConventionSet: expected.ConventionSet,
	})
	if err != nil {
		return domain.ExtractedSnapshot{}, fmt.Errorf("load source structure check: %w", err)
	}
	if !found || check.Outcome != domain.SourceStructureUpdateAvailable || check.ResultIdentity != expected.ResultIdentity {
		return domain.ExtractedSnapshot{}, ErrSourceStructureUpdateChanged
	}
	extraction, err := epub.ExtractV2(source.RetainedData)
	if err != nil {
		return domain.ExtractedSnapshot{}, fmt.Errorf("re-extract retained source for structure adoption: %w", err)
	}
	extracted := domain.ExtractedSnapshot{
		ContentRevisionID: expected.ContentRevisionID,
		Units:             extraction.Book.ExtractedUnits,
		Structure:         extraction.Structure,
	}
	if extracted.Units.SchemaVersion != expected.TargetContractVersion || extracted.Structure.ConventionSet != expected.ConventionSet {
		return domain.ExtractedSnapshot{}, ErrSourceStructureUpdateChanged
	}
	if sourcecheck.ResultIdentity(extracted) != expected.ResultIdentity {
		return domain.ExtractedSnapshot{}, ErrSourceStructureUpdateChanged
	}
	return extracted, nil
}

// loadCheckedStructureSource resolves the Book's current EPUB source and
// verifies that it still matches the confirmed revision and target. It never
// extracts or writes.
func (s *Service) loadCheckedStructureSource(ctx context.Context, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation) (persistence.SourceStructureAdoptionSource, error) {
	target := sourcecheck.Target{ContractVersion: expected.TargetContractVersion, ConventionSet: expected.ConventionSet}
	if err := target.Validate(); err != nil || target != sourcecheck.ConfiguredTarget() {
		return persistence.SourceStructureAdoptionSource{}, ErrSourceStructureUpdateChanged
	}
	source, err := s.loadAdoptionSource(ctx, owner, sourceID)
	if err != nil {
		return persistence.SourceStructureAdoptionSource{}, err
	}
	if bookID != "" && source.BookID != bookID {
		return persistence.SourceStructureAdoptionSource{}, domain.ErrAnalysisJobNotFound
	}
	if source.Source.MediaType != epub.MediaType() {
		return persistence.SourceStructureAdoptionSource{}, ErrEPUBRequired
	}
	if source.ContentRevisionID != expected.ContentRevisionID || len(source.RetainedData) == 0 {
		return persistence.SourceStructureAdoptionSource{}, ErrSourceStructureUpdateChanged
	}
	return source, nil
}

// adoptAndQueueStructure switches to the exact checked snapshot and queues its
// analysis in the caller's transaction.
func (s *Service) adoptAndQueueStructure(ctx context.Context, tx pgx.Tx, owner, bookID, sourceID string, expected domain.SourceStructureUpdateExpectation, extracted domain.ExtractedSnapshot) (domain.AnalysisJobHandle, error) {
	adoptedSnapshotID, err := persistence.AdoptExtractedSnapshot(ctx, tx, persistence.ExtractedSnapshotAdoption{
		OwnerID: owner, SourceMaterialID: sourceID,
		ContentRevisionID: expected.ContentRevisionID, ExpectedSnapshotID: expected.SnapshotID,
		Units: extracted.Units, Structure: extracted.Structure,
	})
	if err != nil {
		if errors.Is(err, persistence.ErrSourceEvidenceChanged) {
			return domain.AnalysisJobHandle{}, ErrSourceStructureUpdateChanged
		}
		return domain.AnalysisJobHandle{}, err
	}
	args, err := s.loadSubmissionInputs(ctx, tx, owner, bookID, sourceID)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if args.SnapshotID != adoptedSnapshotID {
		return domain.AnalysisJobHandle{}, fmt.Errorf("adopted snapshot %s does not match analysis submission %s", adoptedSnapshotID, args.SnapshotID)
	}
	result, handled, err := s.submitExistingRun(ctx, tx, owner, args, nil)
	if err != nil {
		return domain.AnalysisJobHandle{}, err
	}
	if !handled {
		result, err = s.createAnalysisRun(ctx, tx, owner, args)
		if err != nil {
			return domain.AnalysisJobHandle{}, err
		}
	}
	return result, nil
}
