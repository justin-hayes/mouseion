package persistence

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// EnsureStudyDayPlan returns the learner's daily plan for the language and
// Study day containing now, making it once and atomically if none exists
// (ADR 0193 §2, §3, §11). The winner of the unique parent claim reads the
// progress snapshot in its transaction, plans the day's review entries and
// inserts them with the parent in one transaction. A loser locks the committed
// plan row, reads its entries, and, when the plan has never held an entry,
// fills it once under the A4 rule in the same transaction (ADR 0193 A4).
func (s *PostgresStore) EnsureStudyDayPlan(ctx context.Context, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	studyDay := domain.StudyDay(now)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	var plan domain.StudyDayPlan
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudySettingTx(ctx, q, owner, language); err != nil {
			return err
		}
		row, err := q.ClaimStudyDayPlan(ctx, sqlcgen.ClaimStudyDayPlanParams{
			Owner: owner, Language: language, StudyDay: day,
			CreatedAt: now.UTC(),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			existing, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{
				Owner: owner, Language: language, StudyDay: day,
			})
			if err != nil {
				return fmt.Errorf("lock study day plan of day: %w", err)
			}
			plan, err = studyDayPlanWithItemsTx(ctx, q, existing)
			if err != nil {
				return err
			}
			plan, err = s.fillEmptyStudyDayPlanNewWordsTx(ctx, q, s.txStore(tx), plan, owner, language, now)
			return err
		}
		if err != nil {
			return fmt.Errorf("claim study day plan: %w", err)
		}
		plan, err = s.planAndInsertStudyDayPlanTx(ctx, q, s.txStore(tx), row, owner, language, now)
		return err
	})
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	return plan, nil
}

// fillEmptyStudyDayPlanNewWordsTx fills a plan that has never held an entry
// once when the A4 condition holds (ADR 0193 A4): the ready usable candidates
// reach New words a day, or no usable new-word candidate material is being
// prepared. A plan that already holds a row, a zero setting or a non-Acquiring
// status changes nothing. The caller holds the plan row lock.
func (s *PostgresStore) fillEmptyStudyDayPlanNewWordsTx(ctx context.Context, q *sqlcgen.Queries, txStore *PostgresStore, plan domain.StudyDayPlan, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	if plan.HasHeldEntry() {
		return plan, nil
	}
	statuses, err := txStore.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return plan, err
	}
	if domain.StudyStatusOf(statuses, language) != domain.StudyStatusAcquiring {
		return plan, nil
	}
	limit, err := txStore.StudyNewWordsPerDay(ctx, owner, language)
	if err != nil {
		return plan, err
	}
	if limit <= 0 {
		return plan, nil
	}
	progress, err := txStore.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return plan, err
	}
	ordered, eligible, readyCount, preparing, err := txStore.readNewWordFillCandidates(ctx, owner, language, progress, now)
	if err != nil {
		return plan, err
	}
	if readyCount == 0 {
		return plan, nil
	}
	if !domain.StudyDayPlanCanFillNewWords(plan, readyCount, limit, preparing) {
		return plan, nil
	}
	newWords := domain.PlanStudyDayNewWords(ordered, eligible, limit)
	planned := domain.SpreadStudyDayPlanItems(nil, newWords, nil, nil)
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(planned))
	for _, item := range planned {
		inserted, err := q.InsertStudyDayPlanItem(ctx, sqlcgen.InsertStudyDayPlanItemParams{
			Owner: owner, Plan: plan.ID, Position: item.Position, Kind: string(item.Kind),
			ItemKind: item.Item.ItemKind.String(), CanonicalLemma: item.Item.CanonicalLemma,
			Upos: string(item.Item.UPOS), LexicalDiscriminator: item.Item.LexicalDiscriminator,
		})
		if err != nil {
			return domain.StudyDayPlan{}, fmt.Errorf("insert study day plan item: %w", err)
		}
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(inserted, language))
	}
	return plan, nil
}

// readNewWordFillCandidates reads one material snapshot and derives both the
// ready usable new-word candidates and whether usable candidate material is
// being prepared (ADR 0193 A4). Both sides of the A4 condition see the same
// material state, so jobs settling between statements cannot freeze a short
// plan. Without unblocked ready material it returns no ready candidates
// without reading the Corpus.
func (s *PostgresStore) readNewWordFillCandidates(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyCandidate, map[domain.StudyItem]bool, int, bool, error) {
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, nil, 0, false, err
	}
	blocked, err := s.newWordBlockedIdentities(ctx, owner, language, progress, now)
	if err != nil {
		return nil, nil, 0, false, err
	}
	if !hasReadyUnblockedNewWordMaterial(material, blocked, language) {
		return nil, map[domain.StudyItem]bool{}, 0, false, nil
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, nil, 0, false, err
	}
	ordered, eligible, _, err := s.orderedStudyNewWordCandidatesFromMaterial(ctx, owner, language, material, blocked, readText)
	if err != nil {
		return nil, nil, 0, false, err
	}
	readyCount := len(domain.EligibleStudyDayNewWordCandidates(ordered, eligible))
	if readyCount == 0 {
		return ordered, eligible, 0, false, nil
	}
	preparing, err := s.newWordCandidateMaterialPreparingFromMaterial(ctx, owner, language, material, blocked, readText)
	if err != nil {
		return nil, nil, 0, false, err
	}
	return ordered, eligible, readyCount, preparing, nil
}

// newWordCandidateMaterialPreparingFromMaterial reports whether any usable
// new-word candidate material is being prepared: a pending current material
// that is still a current Corpus candidate and is not waiting on the current
// reading evidence (ADR 0193 A4).
func (s *PostgresStore) newWordCandidateMaterialPreparingFromMaterial(ctx context.Context, owner, language string, material []domain.StudyMaterial, blocked map[domain.StudyItem]bool, readText []domain.StudyBookReadText) (bool, error) {
	pending, identities := pendingNewWordCandidateMaterials(material, blocked, language, s.idiomsActive(language))
	if len(pending) == 0 {
		return false, nil
	}
	usable, err := s.newWordMaterialsAboveFloor(ctx, owner, language, pending, identities)
	if err != nil || len(usable) == 0 {
		return false, err
	}
	usable, err = s.currentNewWordCandidateMaterials(ctx, owner, language, usable)
	if err != nil || len(usable) == 0 {
		return false, err
	}
	analyses, err := s.StudyCurrentAnalyses(ctx, owner, language)
	if err != nil {
		return false, err
	}
	return domain.StudyNewWordMaterialPreparing(usable, domain.StudyReadingEvidenceFingerprint(readText, analyses)), nil
}

// currentNewWordCandidateMaterials keeps the pending materials whose identities
// are still current Corpus candidates, as new-word preparation selects them. A
// pending identity whose last source is gone is orphaned and is not being
// prepared.
func (s *PostgresStore) currentNewWordCandidateMaterials(ctx context.Context, owner, language string, pending []domain.StudyMaterial) ([]domain.StudyMaterial, error) {
	wanted, words := pendingNewWordCandidateIdentities(pending, language)
	current, err := s.currentNewWordCandidateIdentities(ctx, owner, language, wanted, words)
	if err != nil {
		return nil, err
	}
	kept := make([]domain.StudyMaterial, 0, len(pending))
	for _, item := range pending {
		if current[planIdentity(item.StudyItem, language)] {
			kept = append(kept, item)
		}
	}
	return kept, nil
}

func pendingNewWordCandidateIdentities(pending []domain.StudyMaterial, language string) (map[domain.StudyItem]bool, []domain.StudyItem) {
	wanted := make(map[domain.StudyItem]bool, len(pending))
	words := make([]domain.StudyItem, 0, len(pending))
	for _, item := range pending {
		identity := planIdentity(item.StudyItem, language)
		if wanted[identity] {
			continue
		}
		wanted[identity] = true
		if !identity.IsIdiom() {
			words = append(words, identity)
		}
	}
	return wanted, words
}

func (s *PostgresStore) currentNewWordCandidateIdentities(ctx context.Context, owner, language string, wanted map[domain.StudyItem]bool, words []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	current := make(map[domain.StudyItem]bool, len(wanted))
	if len(words) > 0 {
		candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, words)
		if err != nil {
			return nil, err
		}
		for _, candidate := range candidates {
			addWantedCandidate(current, wanted, candidate.StudyItem, language)
		}
	}
	if s.idiomsActive(language) {
		candidates, _, err := s.ListStudyIdiomCandidates(ctx, owner, language, s.studyIdiomIndexVersion)
		if err != nil {
			return nil, err
		}
		for _, candidate := range candidates {
			addWantedCandidate(current, wanted, candidate.StudyItem, language)
		}
	}
	return current, nil
}

func addWantedCandidate(current, wanted map[domain.StudyItem]bool, item domain.StudyItem, language string) {
	identity := planIdentity(item, language)
	if wanted[identity] {
		current[identity] = true
	}
}

func (s *PostgresStore) idiomsActive(language string) bool {
	return s.studyIdiomsActive != nil && s.studyIdiomsActive(language) && strings.TrimSpace(s.studyIdiomIndexVersion) != ""
}

// pendingNewWordCandidateMaterials keeps the pending current materials whose
// identities are usable new-word candidates.
func pendingNewWordCandidateMaterials(material []domain.StudyMaterial, blocked map[domain.StudyItem]bool, language string, idiomsActive bool) ([]domain.StudyMaterial, []domain.StudyItem) {
	pending := make([]domain.StudyMaterial, 0)
	identities := make([]domain.StudyItem, 0)
	for _, item := range material {
		if item.State != domain.StudyMaterialPending {
			continue
		}
		identity := planIdentity(item.StudyItem, language)
		if blocked[identity] || item.IsIdiom() && !idiomsActive {
			continue
		}
		pending = append(pending, item)
		identities = append(identities, identity)
	}
	return pending, identities
}

func (s *PostgresStore) newWordMaterialsAboveFloor(ctx context.Context, owner, language string, pending []domain.StudyMaterial, identities []domain.StudyItem) ([]domain.StudyMaterial, error) {
	above, err := s.identitiesAboveStudyFrequencyFloor(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	aboveSet := make(map[domain.StudyItem]bool, len(above))
	for _, identity := range above {
		aboveSet[identity] = true
	}
	usable := make([]domain.StudyMaterial, 0, len(pending))
	for _, item := range pending {
		if aboveSet[planIdentity(item.StudyItem, language)] {
			usable = append(usable, item)
		}
	}
	return usable, nil
}

// planStudyDayNewWords chooses a new plan's new-word entries under Acquiring:
// up to the language's New words a day setting, in reading-driven stream order,
// from candidates whose current ready material is usable in Read text (ADR 0193
// §3, §9; ADR 0156, ADR 0160). It skips non-Acquiring languages and a setting
// of zero without reading candidates. When applyA4 holds (the new plan has no
// reviews or Production entries, so its only possible entries are new words),
// it evaluates the A4 fill condition before planning any: a partial ready batch
// while usable candidate material is being prepared leaves the new plan with no
// entries (ADR 0193 A4). The caller's transaction supplies every read, so the
// plan is built from one snapshot.
func (s *PostgresStore) planStudyDayNewWords(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time, applyA4 bool) ([]domain.StudyDayPlanItem, error) {
	statuses, err := s.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return nil, err
	}
	if domain.StudyStatusOf(statuses, language) != domain.StudyStatusAcquiring {
		return nil, nil
	}
	limit, err := s.StudyNewWordsPerDay(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	if applyA4 {
		ordered, eligible, readyCount, preparing, err := s.readNewWordFillCandidates(ctx, owner, language, progress, now)
		if err != nil {
			return nil, err
		}
		if readyCount == 0 || !domain.StudyDayPlanCanFillNewWords(domain.StudyDayPlan{}, readyCount, limit, preparing) {
			return nil, nil
		}
		return domain.PlanStudyDayNewWords(ordered, eligible, limit), nil
	}
	candidates, err := s.readyNewWordCandidates(ctx, owner, language, progress, now)
	if err != nil {
		return nil, err
	}
	ready := make(map[domain.StudyItem]bool, len(candidates))
	ordered := make([]domain.StudyCandidate, 0, len(candidates))
	for _, identity := range candidates {
		ready[identity] = true
		ordered = append(ordered, domain.StudyCandidate{StudyItem: identity})
	}
	return domain.PlanStudyDayNewWords(ordered, ready, limit), nil
}

// readyNewWordCandidates returns the ready, usable new-word candidates in
// reading-driven stream order (ADR 0156, ADR 0160), without the setting's
// limit, for making a plan and for amending one later (ADR 0193 §3, §6, §9).
// It is the one eligibility loader; orderedStudyNewWordCandidates reads the
// same snapshot and carries each candidate's current material for presentation.
// A word's ready material is usable only in Read text on an Eligible occurrence
// (ADR 0180 §1).
func (s *PostgresStore) readyNewWordCandidates(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyItem, error) {
	ordered, eligible, _, err := s.orderedStudyNewWordCandidates(ctx, owner, language, progress, now)
	if err != nil {
		return nil, err
	}
	return domain.EligibleStudyDayNewWordCandidates(ordered, eligible), nil
}

// orderedStudyNewWordCandidates reads the eligible ready new-word candidates
// in reading-driven order and the set of their identities (ADR 0193 §3, §9;
// ADR 0156, ADR 0160). The predicate is the one new-word selection uses:
// current ready material whose sentence lies in Read text and whose current
// occurrence is an Eligible occurrence (ADR 0180 §1), not held, discarded,
// withdrawn, re-introducing, context-replaced or in study, above the frequency
// floor, and still a current Corpus candidate. Idiom candidates join in stream
// order when the idiom switch is on. The caller's transaction supplies every
// read, so callers reuse one snapshot.
func (s *PostgresStore) orderedStudyNewWordCandidates(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) ([]domain.StudyCandidate, map[domain.StudyItem]bool, map[domain.StudyItem]domain.StudyMaterial, error) {
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, nil, nil, err
	}
	blocked, err := s.newWordBlockedIdentities(ctx, owner, language, progress, now)
	if err != nil {
		return nil, nil, nil, err
	}
	// Without unblocked ready material there is no candidate, so the Corpus is
	// not read: an empty plan is checked again on every page (ADR 0193 A4).
	if !hasReadyUnblockedNewWordMaterial(material, blocked, language) {
		return nil, map[domain.StudyItem]bool{}, map[domain.StudyItem]domain.StudyMaterial{}, nil
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return nil, nil, nil, err
	}
	return s.orderedStudyNewWordCandidatesFromMaterial(ctx, owner, language, material, blocked, readText)
}

// hasReadyUnblockedNewWordMaterial reports whether the material snapshot holds
// a ready material whose identity is not blocked, the precondition for reading
// the Corpus while selecting new words.
func hasReadyUnblockedNewWordMaterial(material []domain.StudyMaterial, blocked map[domain.StudyItem]bool, language string) bool {
	return slices.ContainsFunc(material, func(item domain.StudyMaterial) bool {
		return item.State == domain.StudyMaterialReady && !blocked[planIdentity(item.StudyItem, language)]
	})
}

// orderedStudyNewWordCandidatesFromMaterial is orderedStudyNewWordCandidates on
// a material snapshot the caller already read, so planning and the A4 fill
// decision share one material state. The caller has checked ready material.
//
//nolint:gocognit // the candidate eligibility checks share one snapshot read.
func (s *PostgresStore) orderedStudyNewWordCandidatesFromMaterial(ctx context.Context, owner, language string, material []domain.StudyMaterial, blocked map[domain.StudyItem]bool, readText []domain.StudyBookReadText) ([]domain.StudyCandidate, map[domain.StudyItem]bool, map[domain.StudyItem]domain.StudyMaterial, error) {
	sentences, err := s.ListStudyMaterialSentences(ctx, owner, language)
	if err != nil {
		return nil, nil, nil, err
	}
	identities := make([]domain.StudyItem, 0, len(material))
	readyMaterial := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	seen := make(map[domain.StudyItem]bool, len(material))
	for _, item := range material {
		identity := planIdentity(item.StudyItem, language)
		if blocked[identity] || item.State != domain.StudyMaterialReady || seen[identity] {
			continue
		}
		if !newWordMaterialUsable(item, sentences[item.ID], readText) {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
		readyMaterial[identity] = item
	}
	if len(identities) == 0 {
		return nil, map[domain.StudyItem]bool{}, map[domain.StudyItem]domain.StudyMaterial{}, nil
	}
	above, err := s.identitiesAboveStudyFrequencyFloor(ctx, owner, language, identities)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(above) == 0 {
		return nil, map[domain.StudyItem]bool{}, map[domain.StudyItem]domain.StudyMaterial{}, nil
	}
	aboveReady := make(map[domain.StudyItem]bool, len(above))
	for _, identity := range above {
		aboveReady[identity] = true
	}
	stream, err := s.GetStudyStreamAmong(ctx, owner, language, above)
	if err != nil {
		return nil, nil, nil, err
	}
	var idioms []domain.StudyCandidate
	if s.studyIdiomsActive != nil && s.studyIdiomsActive(language) && strings.TrimSpace(s.studyIdiomIndexVersion) != "" {
		candidates, _, err := s.ListStudyIdiomCandidates(ctx, owner, language, s.studyIdiomIndexVersion)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, candidate := range candidates {
			identity := planIdentity(candidate.StudyItem, language)
			if aboveReady[identity] {
				candidate.StudyItem = identity
				idioms = append(idioms, candidate)
			}
		}
	}
	ordered := stream.Ordered(idioms)
	eligible := make(map[domain.StudyItem]bool, len(ordered))
	for i := range ordered {
		ordered[i].StudyItem = planIdentity(ordered[i].StudyItem, language)
		eligible[ordered[i].StudyItem] = true
	}
	return ordered, eligible, readyMaterial, nil
}

// newWordBlockedIdentities names the identities today's new-word selection must
// skip: held, discarded, withdrawn, re-introducing or context-replaced words,
// and words already in study. An untouched legacy batch row does not block
// (ADR 0193 §10).
func (s *PostgresStore) newWordBlockedIdentities(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) (map[domain.StudyItem]bool, error) {
	blocked := map[domain.StudyItem]bool{}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	for _, identity := range append(domain.StudyHeldIdentities(reports), domain.StudyDiscardedIdentities(discards)...) {
		blocked[planIdentity(identity, language)] = true
	}
	for _, word := range progress {
		if domain.StudyNewWordProgressExcluded(word, now) {
			blocked[planIdentity(word.StudyItem, language)] = true
		}
	}
	return blocked, nil
}

// planIdentity is the normalized full identity of an item in the plan's
// language.
func planIdentity(item domain.StudyItem, language string) domain.StudyItem {
	item.Language = language
	return item
}

const newWordFrequencyBatch = 1000

// identitiesAboveStudyFrequencyFloor drops the identities below the Study
// frequency floor (ADR 0160), reading only their Corpus forms in batches. A
// language without frequency data keeps every identity, and an Idiom has no
// floor.
func (s *PostgresStore) identitiesAboveStudyFrequencyFloor(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyItem, error) {
	table := s.StudyFrequencyTable(language)
	if table == nil || len(identities) == 0 {
		return identities, nil
	}
	kept := make([]domain.StudyItem, 0, len(identities))
	for start := 0; start < len(identities); start += newWordFrequencyBatch {
		end := min(start+newWordFrequencyBatch, len(identities))
		forms, err := s.ListStudyFrequencyForms(ctx, owner, language, identities[start:end])
		if err != nil {
			return nil, err
		}
		for _, identity := range identities[start:end] {
			if !domain.StudyFrequencyBelowFloor(identity, forms[identity], table) {
				kept = append(kept, identity)
			}
		}
	}
	return kept, nil
}

// planAndInsertStudyDayPlanTx plans the winner's day and inserts its entries in
// the same transaction.
func (s *PostgresStore) planAndInsertStudyDayPlanTx(ctx context.Context, q *sqlcgen.Queries, txStore *PostgresStore, row sqlcgen.StudyDayPlan, owner, language string, now time.Time) (domain.StudyDayPlan, error) {
	plan := studyDayPlanFromRow(row)
	progress, err := txStore.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	statuses, err := txStore.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	status := domain.StudyStatusOf(statuses, language)
	dayStart := domain.StudyDayStart(now)
	production, err := txStore.planStudyDayProduction(ctx, owner, language, status, progress, dayStart)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	reviews := domain.PlanStudyDayReviews(progress, dayStart)
	onlyNewWords := len(reviews) == 0 && len(production.ProductionReviews) == 0 && len(production.FirstProductions) == 0
	newWords, err := txStore.planStudyDayNewWords(ctx, owner, language, progress, now, onlyNewWords)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	planned := domain.SpreadStudyDayPlanItems(reviews, newWords, production.ProductionReviews, production.FirstProductions)
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(planned))
	for _, item := range planned {
		inserted, err := q.InsertStudyDayPlanItem(ctx, sqlcgen.InsertStudyDayPlanItemParams{
			Owner: owner, Plan: row.ID, Position: item.Position, Kind: string(item.Kind),
			ItemKind: item.Item.ItemKind.String(), CanonicalLemma: item.Item.CanonicalLemma,
			Upos: string(item.Item.UPOS), LexicalDiscriminator: item.Item.LexicalDiscriminator,
		})
		if err != nil {
			return domain.StudyDayPlan{}, fmt.Errorf("insert study day plan item: %w", err)
		}
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(inserted, language))
	}
	return plan, nil
}

// planStudyDayProduction builds the Production planning words from the
// transaction's reads and plans the day's Production entries under status.
func (s *PostgresStore) planStudyDayProduction(ctx context.Context, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, dayStart time.Time) (domain.StudyDayPlanProduction, error) {
	if status != domain.StudyStatusAcquiring && status != domain.StudyStatusMaintaining || len(progress) == 0 {
		return domain.StudyDayPlanProduction{}, nil
	}
	words, err := s.studyProductionPlanWords(ctx, owner, language, progress)
	if err != nil {
		return domain.StudyDayPlanProduction{}, err
	}
	return domain.PlanStudyDayProduction(words, dayStart, status), nil
}

type studyProductionPlanReads struct {
	production map[string]domain.ProductionProgress
	choices    map[domain.StudyItem]domain.StudyProductionChoice
	material   map[string]domain.StudyMaterial
	positions  map[string]domain.StudyMaterialPosition
	contexts   map[string][]domain.ReviewContext
	retired    map[string][]domain.StudyOccurrenceRef
	readText   []domain.StudyBookReadText
	table      domain.StudyFrequencyTable
	forms      map[domain.StudyItem][]string
}

// studyProductionPlanWords builds each progress word's Production planning
// circumstances from one transaction-bound read of the language's Production
// data.
func (s *PostgresStore) studyProductionPlanWords(ctx context.Context, owner, language string, progress []domain.StudyProgress) ([]domain.StudyProductionPlanWord, error) {
	reads, err := s.readStudyProductionPlanInputs(ctx, owner, language, progress)
	if err != nil {
		return nil, err
	}
	words := make([]domain.StudyProductionPlanWord, 0, len(progress))
	for _, word := range progress {
		words = append(words, domain.StudyProductionPlanWord{
			Progress:   word,
			Production: reads.production[word.ID],
			Eligibility: domain.StudyProductionEligibility{
				FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
				Choice:        reads.choices[word.StudyItem],
			},
			HasUsableSentence: studyProductionSentenceUsable(reads, word),
		})
	}
	return words, nil
}

func (s *PostgresStore) readStudyProductionPlanInputs(ctx context.Context, owner, language string, progress []domain.StudyProgress) (studyProductionPlanReads, error) {
	production, err := s.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	choices, err := s.ListStudyProductionChoices(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	positions, err := s.ListStudyMaterialPositions(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	contexts, err := s.listStudyReviewContextsForPlan(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	retiredByIdentity, err := s.retiredStudyOccurrencesByIdentity(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	table := s.StudyFrequencyTable(language)
	forms, err := s.studyProductionPlanForms(ctx, owner, language, progress, table)
	if err != nil {
		return studyProductionPlanReads{}, err
	}
	productionByProgress := make(map[string]domain.ProductionProgress, len(production))
	for _, item := range production {
		productionByProgress[item.ProgressID] = item
	}
	materialByID := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		materialByID[item.ID] = item
	}
	contextsByProgress := make(map[string][]domain.ReviewContext)
	for _, reviewContext := range contexts {
		contextsByProgress[reviewContext.ProgressID] = append(contextsByProgress[reviewContext.ProgressID], reviewContext)
	}
	retiredByProgress := make(map[string][]domain.StudyOccurrenceRef, len(progress))
	for _, word := range progress {
		retiredByProgress[word.ID] = retiredByIdentity[word.StudyItem]
	}
	return studyProductionPlanReads{
		production: productionByProgress, choices: choices, material: materialByID,
		positions: positions, contexts: contextsByProgress, retired: retiredByProgress,
		readText: readText, table: table, forms: forms,
	}, nil
}

func (s *PostgresStore) studyProductionPlanForms(ctx context.Context, owner, language string, progress []domain.StudyProgress, table domain.StudyFrequencyTable) (map[domain.StudyItem][]string, error) {
	if table == nil {
		return map[domain.StudyItem][]string{}, nil
	}
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, word := range progress {
		if domain.StudyProductionEligible(word, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
			identities = append(identities, word.StudyItem)
		}
	}
	return s.ListStudyFrequencyForms(ctx, owner, language, identities)
}

func studyProductionSentenceUsable(reads studyProductionPlanReads, word domain.StudyProgress) bool {
	material, ok := reads.material[word.MaterialID]
	if !ok {
		return false
	}
	sentences := domain.StudyProductionSentences(material, reads.positions[word.MaterialID], reads.contexts[word.ID], reads.readText, reads.retired[word.ID])
	return slices.ContainsFunc(sentences, domain.StudyProductionSentenceBlankable)
}

// GetStudyDayPlan returns the learner's daily plan and its entries in position
// order. domain.ErrNotFound means no plan exists for the language and day.
func (s *PostgresStore) GetStudyDayPlan(ctx context.Context, owner, language, studyDay string) (domain.StudyDayPlan, error) {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyDayPlan{}, err
	}
	q := s.queries()
	row, err := q.GetStudyDayPlan(ctx, sqlcgen.GetStudyDayPlanParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDayPlan{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyDayPlan{}, fmt.Errorf("get study day plan: %w", err)
	}
	plan := studyDayPlanFromRow(row)
	rows, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: plan.ID})
	if err != nil {
		return domain.StudyDayPlan{}, fmt.Errorf("list study day plan items: %w", err)
	}
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(rows))
	for _, itemRow := range rows {
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(itemRow, plan.Language))
	}
	return plan, nil
}

// CountIncompleteStudyDayPlanItemsByLanguage counts each language's incomplete
// entries in the daily plan for the Study day containing now, in one read
// across languages: entries neither completed nor removed (ADR 0193 §5). A
// language with none left is absent.
func (s *PostgresStore) CountIncompleteStudyDayPlanItemsByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error) {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.pool).CountIncompleteStudyDayPlanItemsByLanguage(ctx, sqlcgen.CountIncompleteStudyDayPlanItemsByLanguageParams{
		Owner: owner, StudyDay: day,
	})
	if err != nil {
		return nil, fmt.Errorf("count incomplete study day plan items by language: %w", err)
	}
	remaining := make(map[string]int, len(rows))
	for _, row := range rows {
		remaining[row.Language] = int(row.Remaining)
	}
	return remaining, nil
}

// StudyDayPlanHeldLanguages reports, in one read across languages, which
// languages' daily plans for the Study day containing now have held an entry:
// at least one item row, removed rows included (ADR 0193 A4). A language whose
// plan has never held an entry is absent.
func (s *PostgresStore) StudyDayPlanHeldLanguages(ctx context.Context, owner string, now time.Time) (map[string]bool, error) {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return nil, err
	}
	languages, err := sqlcgen.New(s.pool).ListStudyDayPlanHeldLanguages(ctx, sqlcgen.ListStudyDayPlanHeldLanguagesParams{
		Owner: owner, StudyDay: day,
	})
	if err != nil {
		return nil, fmt.Errorf("list study day plan held languages: %w", err)
	}
	held := make(map[string]bool, len(languages))
	for _, language := range languages {
		held[language] = true
	}
	return held, nil
}

// StartStudyDayPlan records when Today first served a card from the plan or
// first showed its finished state; a later call changes nothing.
func (s *PostgresStore) StartStudyDayPlan(ctx context.Context, owner, planID string, now time.Time) error {
	if !validUUID(planID) {
		return nil
	}
	if err := sqlcgen.New(s.pool).StartStudyDayPlan(ctx, sqlcgen.StartStudyDayPlanParams{StartedAt: now.UTC(), Owner: owner, ID: planID}); err != nil {
		return fmt.Errorf("start study day plan: %w", err)
	}
	return nil
}

// ShowStudyDayPlanItem records when the server first served the plan entry as
// the session's current card; a later call changes nothing.
func (s *PostgresStore) ShowStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, now time.Time) error {
	if !validUUID(planID) || !validUUID(itemID) {
		return nil
	}
	if err := sqlcgen.New(s.pool).ShowStudyDayPlanItem(ctx, sqlcgen.ShowStudyDayPlanItemParams{ShownAt: now.UTC(), Owner: owner, Plan: planID, ID: itemID}); err != nil {
		return fmt.Errorf("show study day plan item: %w", err)
	}
	return nil
}

func studyDayPlanFromRow(row sqlcgen.StudyDayPlan) domain.StudyDayPlan {
	plan := domain.StudyDayPlan{
		ID: row.ID, OwnerID: row.OwnerID, Language: row.Language,
		StudyDay:    row.StudyDay.Time.Format(time.DateOnly),
		AnswerCount: row.AnswerCount,
		CreatedAt:   row.CreatedAt, StartedAt: timestampTime(row.StartedAt),
	}
	return plan
}

func studyDayPlanItemFromRow(row sqlcgen.StudyDayPlanItem, language string) domain.StudyDayPlanItem {
	return domain.StudyDayPlanItem{
		ID: row.ID, PlanID: row.PlanID, Position: row.Position,
		Kind: domain.StudyDayPlanItemKind(row.Kind),
		Item: domain.StudyItem{
			ItemKind: studyItemKind(row.ItemKind), Language: language,
			CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
			LexicalDiscriminator: row.LexicalDiscriminator,
		},
		ShownAt:       timestampTime(row.ShownAt),
		CompletedAt:   timestampTime(row.CompletedAt),
		RemovedAt:     timestampTime(row.RemovedAt),
		RemovedReason: domain.StudyDayPlanRemovalReason(pgText(row.RemovedReason)),
		ReturnsAfter:  nullableIntPtr(row.ReturnsAfter),
	}
}

func studyDayPlanWithItems(row sqlcgen.StudyDayPlan, rows []sqlcgen.StudyDayPlanItem) domain.StudyDayPlan {
	plan := studyDayPlanFromRow(row)
	plan.Items = make([]domain.StudyDayPlanItem, 0, len(rows))
	for _, itemRow := range rows {
		plan.Items = append(plan.Items, studyDayPlanItemFromRow(itemRow, plan.Language))
	}
	return plan
}

func timestampTime(value pgtype.Timestamptz) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func nullableIntPtr(value pgtype.Int4) *int {
	if !value.Valid {
		return nil
	}
	v := int(value.Int32)
	return &v
}

// SwapStaleStudyDayPlanNewWord checks a planned new-word entry at its turn: if
// it is unshown and its identity is stale, it replaces the entry's identity in
// place with the next eligible ready candidate, even after the first card has
// been shown (ADR 0193 §6). The entry's row, position, counts and removal state
// do not change; the candidate's progress row is locked before the plan row.
// It returns the entry to serve and whether it was swapped. A stale entry with
// no ready candidate is returned unchanged and unshown for a later turn to
// retry. A shown entry is never swapped. ErrNotFound means the plan or entry is
// not an active new-word entry of today's plan.
//
//nolint:funlen,gocognit // one transaction validates staleness, locks in order, and swaps in place.
func (s *PostgresStore) SwapStaleStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyDayPlanItem, bool, error) {
	if !validUUID(planID) || !validUUID(itemID) {
		return domain.StudyDayPlanItem{}, false, ErrNotFound
	}
	now = now.UTC()
	var (
		result  domain.StudyDayPlanItem
		swapped bool
	)
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		planRow, err := q.GetStudyDayPlanByID(ctx, sqlcgen.GetStudyDayPlanByIDParams{Owner: owner, ID: planID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get study day plan: %w", err)
		}
		if planRow.StudyDay.Time.Format(time.DateOnly) != domain.StudyDay(now) {
			return ErrNotFound
		}
		itemRows, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: planID})
		if err != nil {
			return fmt.Errorf("list study day plan items: %w", err)
		}
		entryRow, found := planItemByID(itemRows, itemID)
		if !found {
			return ErrNotFound
		}
		entry := studyDayPlanItemFromRow(entryRow, planRow.Language)
		if entry.Kind != domain.StudyDayPlanNewWord || !entry.Active() {
			return ErrNotFound
		}
		if !entry.ShownAt.IsZero() {
			result = entry
			return nil
		}
		language := planRow.Language
		txStore := s.txStore(tx)
		plan := studyDayPlanWithItems(planRow, itemRows)
		progress, err := txStore.ListStudyProgress(ctx, owner, language)
		if err != nil {
			return err
		}
		ordered, eligible, _, err := txStore.orderedStudyNewWordCandidates(ctx, owner, language, progress, now)
		if err != nil {
			return err
		}
		if !domain.StudyDayPlanNewWordStale(plan, entry, eligible) {
			result = entry
			return nil
		}
		chosen, ok := domain.NextStudyDayPlanNewWordCandidate(plan, entry, ordered, eligible)
		if !ok {
			result = entry
			return nil
		}
		chosenIdentity := planIdentity(chosen.Item, language)
		if _, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
			Owner: owner, ItemKind: chosenIdentity.ItemKind.String(), Language: chosenIdentity.Language,
			CanonicalLemma: chosenIdentity.CanonicalLemma, Upos: string(chosenIdentity.UPOS),
			LexicalDiscriminator: chosenIdentity.LexicalDiscriminator,
		}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock study progress of identity: %w", err)
		}
		lockedPlan, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: planID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study day plan: %w", err)
		}
		if lockedPlan.StudyDay.Time.Format(time.DateOnly) != domain.StudyDay(now) {
			return ErrNotFound
		}
		itemRows, err = q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: planID})
		if err != nil {
			return fmt.Errorf("list study day plan items: %w", err)
		}
		entryRow, found = planItemByID(itemRows, itemID)
		if !found {
			return ErrNotFound
		}
		reloaded := studyDayPlanItemFromRow(entryRow, lockedPlan.Language)
		if reloaded.Kind != domain.StudyDayPlanNewWord || !reloaded.Active() || !reloaded.ShownAt.IsZero() || reloaded.Item != entry.Item {
			return ErrNotFound
		}
		progress, err = txStore.ListStudyProgress(ctx, owner, language)
		if err != nil {
			return err
		}
		ordered, eligible, _, err = txStore.orderedStudyNewWordCandidates(ctx, owner, language, progress, now)
		if err != nil {
			return err
		}
		lockedWithItems := studyDayPlanWithItems(lockedPlan, itemRows)
		if !eligible[chosenIdentity] || !domain.StudyDayPlanNewWordStale(lockedWithItems, reloaded, eligible) ||
			studyDayPlanUsesIdentity(lockedWithItems, language, chosenIdentity) {
			result = reloaded
			return nil
		}
		stillOffered := false
		for _, candidate := range ordered {
			if planIdentity(candidate.StudyItem, language) == chosenIdentity {
				stillOffered = true
				break
			}
		}
		if !stillOffered {
			result = reloaded
			return nil
		}
		rows, err := q.SwapStudyDayPlanNewWordItem(ctx, sqlcgen.SwapStudyDayPlanNewWordItemParams{
			NewItemKind: chosenIdentity.ItemKind.String(), NewCanonicalLemma: chosenIdentity.CanonicalLemma,
			NewUpos: string(chosenIdentity.UPOS), NewLexicalDiscriminator: chosenIdentity.LexicalDiscriminator,
			Owner: owner, Plan: planID, Item: itemID,
			OldItemKind: reloaded.Item.ItemKind.String(), OldCanonicalLemma: reloaded.Item.CanonicalLemma,
			OldUpos: string(reloaded.Item.UPOS), OldLexicalDiscriminator: reloaded.Item.LexicalDiscriminator,
		})
		if err != nil {
			return fmt.Errorf("swap study day plan new word: %w", err)
		}
		if rows != 1 {
			return ErrNotFound
		}
		reloaded.Item = chosenIdentity
		result, swapped = reloaded, true
		return nil
	})
	if err != nil {
		return domain.StudyDayPlanItem{}, false, err
	}
	return result, swapped, nil
}

// studyDayPlanUsesIdentity reports whether any entry in the plan holds the
// identity, active, completed or removed.
func studyDayPlanUsesIdentity(plan domain.StudyDayPlan, language string, identity domain.StudyItem) bool {
	for _, item := range plan.Items {
		if planIdentity(item.Item, language) == identity {
			return true
		}
	}
	return false
}

// planItemHasIdentity reports whether an entry names the word identity.
func planItemHasIdentity(item domain.StudyDayPlanItem, identity domain.StudyItem) bool {
	return item.Item.ItemKind == identity.ItemKind && item.Item.CanonicalLemma == identity.CanonicalLemma &&
		item.Item.UPOS == identity.UPOS && item.Item.LexicalDiscriminator == identity.LexicalDiscriminator
}

func studyDayPlanItemIsProduction(item domain.StudyDayPlanItem) bool {
	return item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction
}

// studyDayPlanItemIsRecognition reports whether the entry is recognition work:
// a recognition review or a new-word introduction (ADR 0207 §1).
func studyDayPlanItemIsRecognition(item domain.StudyDayPlanItem) bool {
	return item.Kind == domain.StudyDayPlanReview || item.Kind == domain.StudyDayPlanNewWord
}

func respreadStudyDayPlanItems(items []domain.StudyDayPlanItem) ([]domain.StudyDayPlanItem, error) {
	respread, err := domain.RespreadStudyDayPlanItems(items)
	if err != nil {
		return nil, fmt.Errorf("respread study day plan items: %w", err)
	}
	return respread, nil
}

// removeStudyDayPlanItemsForIdentityTx marks the word's active entries in the
// plan for the Study day containing actionAt as removed for reason, then
// re-spreads the active unshown entries, in the caller's transaction (ADR 0193
// §4, §7). The word's progress row is locked before the plan row, the order
// every plan mutation follows; a day with no plan has nothing to remove.
func removeStudyDayPlanItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := removeStudyDayPlanItemsForIdentityMatchingTx(ctx, q, owner, language, identity, reason, actionAt,
		func(domain.StudyDayPlanItem) bool { return true })
	return err
}

// removeStudyDayPlanProductionItemsForIdentityTx removes only the word's active
// Production entries (production-review, first-production) from the plan for
// the Study day containing actionAt, leaving recognition and new-word entries
// active. It is what an Unsuitable-context report of a Production card's Review
// context does (ADR 0157 §12): nothing is re-introduced, and the recognition
// review still to be served stays in Today.
func removeStudyDayPlanProductionItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := removeStudyDayPlanItemsForIdentityMatchingTx(ctx, q, owner, language, identity, reason, actionAt, studyDayPlanItemIsProduction)
	return err
}

// removeStudyDayPlanRecognitionItemsForIdentityTx removes only the word's
// active recognition and new-word entries from the plan for the Study day
// containing actionAt, leaving Production entries active (ADR 0207 §1).
func removeStudyDayPlanRecognitionItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) error {
	_, err := removeStudyDayPlanItemsForIdentityMatchingTx(ctx, q, owner, language, identity, reason, actionAt, studyDayPlanItemIsRecognition)
	return err
}

// removeStudyDayPlanRecognitionItemsForIdentityReturningTx is
// removeStudyDayPlanRecognitionItemsForIdentityTx that names the recognition
// entries it removed, so the action's Undo restores exactly those (ADR 0207
// §1, §3).
func removeStudyDayPlanRecognitionItemsForIdentityReturningTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time) ([]string, error) {
	return removeStudyDayPlanItemsForIdentityMatchingTx(ctx, q, owner, language, identity, reason, actionAt, studyDayPlanItemIsRecognition)
}

// removeStudyDayPlanItemsForIdentityMatchingTx marks the word's active entries
// matching remove in the plan for the Study day containing actionAt as removed
// for reason, then re-spreads the active unshown entries, in the caller's
// transaction (ADR 0193 §4, §7). It returns the IDs of the entries it removed.
func removeStudyDayPlanItemsForIdentityMatchingTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt time.Time, remove func(domain.StudyDayPlanItem) bool) ([]string, error) {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(actionAt))
	if err != nil {
		return nil, err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return nil, err
	}
	before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
	var removed []string
	for i := range plan.Items {
		item := &plan.Items[i]
		if !item.Active() || !planItemHasIdentity(*item, identity) || !remove(*item) {
			continue
		}
		item.RemovedAt, item.RemovedReason = actionAt.UTC(), reason
		removed = append(removed, item.ID)
	}
	if len(removed) == 0 {
		return nil, nil
	}
	respread, err := respreadStudyDayPlanItems(plan.Items)
	if err != nil {
		return nil, err
	}
	if err := applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, respread); err != nil {
		return nil, err
	}
	return removed, nil
}

// restoreStudyDayPlanItemsByIDTx clears the removal of exactly the named
// recognition entries an action removed for reason, in the plan for the Study
// day containing actionAt, in the caller's transaction (ADR 0206 §4, §8; ADR
// 0207 §3–4). Each entry comes back in place at the position it kept as a
// tombstone and nothing else moves. Saved IDs of Production entries - including
// those an older mark receipt named before the recognition-only rule - are
// ignored; so is an entry completed or removed for another reason since, and
// every later Study day.
func restoreStudyDayPlanItemsByIDTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, ids []string, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) error {
	if len(ids) == 0 || !domain.SameStudyDay(actionAt, now) {
		return nil
	}
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(actionAt))
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
	changed := false
	for i := range plan.Items {
		item := &plan.Items[i]
		if !slices.Contains(ids, item.ID) || !studyDayPlanItemIsRecognition(*item) || item.RemovedAt.IsZero() || item.RemovedReason != reason || !item.CompletedAt.IsZero() {
			continue
		}
		item.RemovedAt, item.RemovedReason = time.Time{}, ""
		changed = true
	}
	if !changed {
		return nil
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, plan.Items)
}

// restoreStudyDayPlanItemsForIdentityTx clears the removal of the word's
// entries removed for reason at actionAt in the plan for the Study day
// containing actionAt, re-spreading the active unshown entries, in the caller's
// transaction (ADR 0193 §4, §7). Only entries this action removed come back: a
// tombstone from an earlier action, even on the same day, stays removed. It
// restores nothing on a later Study day: an undo next day leaves the old plan
// as it stands.
func restoreStudyDayPlanItemsForIdentityTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, reason domain.StudyDayPlanRemovalReason, actionAt, now time.Time) error {
	if !domain.SameStudyDay(actionAt, now) {
		return nil
	}
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(domain.StudyDay(actionAt))
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
	changed := false
	for i := range plan.Items {
		item := &plan.Items[i]
		if item.RemovedAt.IsZero() || !item.RemovedAt.Equal(actionAt) || item.RemovedReason != reason || !item.CompletedAt.IsZero() || !planItemHasIdentity(*item, identity) {
			continue
		}
		item.RemovedAt, item.RemovedReason = time.Time{}, ""
		changed = true
	}
	if !changed {
		return nil
	}
	respread, err := respreadStudyDayPlanItems(plan.Items)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, respread)
}

// studyItemOfPlanIdentity builds a word's Study identity from the stored
// columns plan and discard rows key it by.
func studyItemOfPlanIdentity(itemKind, language, canonicalLemma, upos, lexicalDiscriminator string) domain.StudyItem {
	return domain.StudyItem{
		ItemKind: studyItemKind(itemKind), Language: language, CanonicalLemma: canonicalLemma,
		UPOS: domain.UPOS(upos), LexicalDiscriminator: lexicalDiscriminator,
	}
}

// PresentStudyDayPlanNewWord serves a planned new-word entry as the session's
// current card and marks the entry shown and its plan started in the same
// transaction (ADR 0193 §4, §5, §11). On the entry's first presentation it
// resolves the word's current ready material usable in Read text, creates a
// progress row for it or rebinds an untouched legacy row (state new, no reps),
// never second-guessing a graded entry. A later presentation, such as the
// entry's Again repeat or a Show answer reveal, serves the progress and
// material already bound to it without rebinding or moving its marks. The
// word's progress row is locked before the plan row, the order every plan
// mutation follows. ErrNotFound means the entry is not active in today's plan
// for that word, or its material is no longer usable: nothing is written then.
//
//nolint:funlen,gocognit,nestif // one transaction validates, resolves or rebinds progress, and marks the plan.
func (s *PostgresStore) PresentStudyDayPlanNewWord(ctx context.Context, owner, planID, itemID string, now time.Time) (domain.StudyCard, error) {
	if !validUUID(planID) || !validUUID(itemID) {
		return domain.StudyCard{}, ErrNotFound
	}
	now = now.UTC()
	var card domain.StudyCard
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		planRow, err := q.GetStudyDayPlanByID(ctx, sqlcgen.GetStudyDayPlanByIDParams{Owner: owner, ID: planID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get study day plan: %w", err)
		}
		if planRow.StudyDay.Time.Format(time.DateOnly) != domain.StudyDay(now) {
			return ErrNotFound
		}
		items, err := q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: planID})
		if err != nil {
			return fmt.Errorf("list study day plan items: %w", err)
		}
		entryRow, found := planItemByID(items, itemID)
		if !found {
			return ErrNotFound
		}
		entry := studyDayPlanItemFromRow(entryRow, planRow.Language)
		if entry.Kind != domain.StudyDayPlanNewWord || !entry.Active() {
			return ErrNotFound
		}
		identity := planIdentity(entry.Item, planRow.Language)
		initialUnshown := entry.ShownAt.IsZero()
		txStore := s.txStore(tx)
		var resolvedMaterial domain.StudyMaterial
		if initialUnshown {
			progressList, err := txStore.ListStudyProgress(ctx, owner, planRow.Language)
			if err != nil {
				return err
			}
			_, eligible, materials, err := txStore.orderedStudyNewWordCandidates(ctx, owner, planRow.Language, progressList, now)
			if err != nil {
				return err
			}
			if domain.StudyDayPlanNewWordStale(studyDayPlanWithItems(planRow, items), entry, eligible) {
				return ErrNotFound
			}
			material, ok := materials[identity]
			if !ok {
				return ErrNotFound
			}
			resolvedMaterial = material
		}
		// Lock the word's progress row first where one exists, before the plan.
		_, err = q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
			Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language,
			CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock study progress of identity: %w", err)
		}
		lockedPlan, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: planID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study day plan: %w", err)
		}
		if lockedPlan.StudyDay.Time.Format(time.DateOnly) != domain.StudyDay(now) {
			return ErrNotFound
		}
		items, err = q.ListStudyDayPlanItems(ctx, sqlcgen.ListStudyDayPlanItemsParams{Owner: owner, Plan: planID})
		if err != nil {
			return fmt.Errorf("list study day plan items: %w", err)
		}
		entryRow, found = planItemByID(items, itemID)
		if !found {
			return ErrNotFound
		}
		entry = studyDayPlanItemFromRow(entryRow, planRow.Language)
		if entry.Kind != domain.StudyDayPlanNewWord || !entry.Active() || entry.Item != identity || entry.ShownAt.IsZero() != initialUnshown {
			return ErrNotFound
		}
		held, err := q.IsStudyItemHeld(ctx, sqlcgen.IsStudyItemHeldParams{
			Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language,
			CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator,
		})
		if err != nil {
			return fmt.Errorf("check study hold: %w", err)
		}
		if held {
			return ErrNotFound
		}
		progressList, err := txStore.ListStudyProgress(ctx, owner, planRow.Language)
		if err != nil {
			return err
		}
		current := progressByIdentity(progressList, identity)
		material := resolvedMaterial
		var progress domain.StudyProgress
		switch {
		case current == nil:
			if material.ID == "" {
				material, err = txStore.resolveNewWordMaterial(ctx, owner, planRow.Language, identity)
				if err != nil {
					return err
				}
			}
			row, err := q.IntroduceStudyWord(ctx, sqlcgen.IntroduceStudyWordParams{
				Now: now, Owner: owner, Material: material.ID, Language: planRow.Language,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("introduce study word: %w", err)
			}
			progress = studyProgressFromRow(row)
		case domain.StudyUntouchedNewWord(*current):
			if current.Withdrawn || current.StudyContextReplaced(now) {
				return ErrNotFound
			}
			if !entry.ShownAt.IsZero() {
				material, err = txStore.boundNewWordMaterial(ctx, owner, current.MaterialID)
				if err != nil {
					return err
				}
				progress = *current
			} else {
				if material.ID == "" {
					material, err = txStore.resolveNewWordMaterial(ctx, owner, planRow.Language, identity)
					if err != nil {
						return err
					}
				}
				row, err := q.RebindUntouchedStudyProgress(ctx, sqlcgen.RebindUntouchedStudyProgressParams{
					Now: now, Owner: owner, ID: current.ID, Material: material.ID,
				})
				if errors.Is(err, pgx.ErrNoRows) {
					return ErrNotFound
				}
				if err != nil {
					return fmt.Errorf("rebind untouched study progress: %w", err)
				}
				progress = studyProgressFromRow(row)
			}
		default:
			if entry.ShownAt.IsZero() || current.Withdrawn || current.Reintroducing || current.StudyContextReplaced(now) {
				return ErrNotFound
			}
			material, err = txStore.boundNewWordMaterial(ctx, owner, current.MaterialID)
			if err != nil {
				return err
			}
			progress = *current
		}
		if err := q.StartStudyDayPlan(ctx, sqlcgen.StartStudyDayPlanParams{StartedAt: now, Owner: owner, ID: planID}); err != nil {
			return fmt.Errorf("start study day plan: %w", err)
		}
		if err := q.ShowStudyDayPlanItem(ctx, sqlcgen.ShowStudyDayPlanItemParams{ShownAt: now, Owner: owner, Plan: planID, ID: itemID}); err != nil {
			return fmt.Errorf("show study day plan item: %w", err)
		}
		card = domain.StudyCard{Progress: progress, Material: material}
		return nil
	})
	if err != nil {
		return domain.StudyCard{}, err
	}
	return card, nil
}

// planItemByID finds an entry in a plan's listed items.
func planItemByID(items []sqlcgen.StudyDayPlanItem, id string) (sqlcgen.StudyDayPlanItem, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return sqlcgen.StudyDayPlanItem{}, false
}

// progressByIdentity finds the progress row matching a plan identity.
func progressByIdentity(progress []domain.StudyProgress, identity domain.StudyItem) *domain.StudyProgress {
	for i := range progress {
		if progress[i].ItemKind == identity.ItemKind && progress[i].CanonicalLemma == identity.CanonicalLemma &&
			progress[i].UPOS == identity.UPOS && progress[i].LexicalDiscriminator == identity.LexicalDiscriminator {
			return &progress[i]
		}
	}
	return nil
}

// resolveNewWordMaterial finds the word's current ready material that is usable
// in Read text on an Eligible occurrence. ErrNotFound when there is none,
// failing closed rather than showing a sentence outside Read text or a
// Separable particle (ADR 0180 §1).
func (s *PostgresStore) resolveNewWordMaterial(ctx context.Context, owner, language string, identity domain.StudyItem) (domain.StudyMaterial, error) {
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return domain.StudyMaterial{}, err
	}
	sentences, err := s.ListStudyMaterialSentences(ctx, owner, language)
	if err != nil {
		return domain.StudyMaterial{}, err
	}
	readText, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return domain.StudyMaterial{}, err
	}
	for _, item := range material {
		if planIdentity(item.StudyItem, language) != identity {
			continue
		}
		if newWordMaterialUsable(item, sentences[item.ID], readText) {
			return item, nil
		}
	}
	return domain.StudyMaterial{}, ErrNotFound
}

// newWordMaterialUsable reports whether a current ready material can serve a
// new word: its introducing sentence lies in Read text and, for a word, its
// current occurrence is an Eligible occurrence (ADR 0180 §1). An Idiom's
// occurrence is a matched word, not a vocabulary identity. A material the
// current analysis does not hold has no sentence facts and fails closed.
func newWordMaterialUsable(item domain.StudyMaterial, sentence StudyMaterialSentence, readText []domain.StudyBookReadText) bool {
	if sentence.Current.BookID == "" {
		return false
	}
	position := domain.StudyMaterialPosition{BookID: sentence.Current.BookID, BookStartOffset: sentence.CurrentBookStartOffset}
	if !domain.StudyNewWordMaterialUsable(item, position, readText) {
		return false
	}
	return item.IsIdiom() || domain.OccurrenceEligible(item.Language, sentence.EffectiveLemma, sentence.UPOS, sentence.Dependency)
}

// boundNewWordMaterial returns the material already bound to a new-word plan
// entry's progress row, for its Again repeat or Show answer reveal. It must
// still be ready; a material replaced since it was shown is not served.
func (s *PostgresStore) boundNewWordMaterial(ctx context.Context, owner, materialID string) (domain.StudyMaterial, error) {
	material, err := s.GetStudyMaterial(ctx, owner, materialID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return domain.StudyMaterial{}, ErrNotFound
		}
		return domain.StudyMaterial{}, err
	}
	if material.State != domain.StudyMaterialReady {
		return domain.StudyMaterial{}, ErrNotFound
	}
	return material, nil
}

// studyPlanAnswer is one graded answer on a daily plan entry: Got it completes
// the entry, and Again leaves it incomplete with its return gap.
type studyPlanAnswer struct {
	PlanID, PlanItemID string
	Kind               domain.StudyDayPlanItemKind
	StudyDay           string
	AnsweredAt         time.Time
	Complete           bool
}

// RemoveStudyDayPlanItem removes one active incomplete plan entry with its
// reason, keeping its position and writing no grade, then re-spreads the active
// unshown entries (ADR 0193 §4, §7).
//
//nolint:gocognit // one transaction validates the plan and entry, removes it and applies the spread.
func (s *PostgresStore) RemoveStudyDayPlanItem(ctx context.Context, owner, planID, itemID string, reason domain.StudyDayPlanRemovalReason, now time.Time) error {
	if !validUUID(planID) || !validUUID(itemID) {
		return nil
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		locked, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: planID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock study day plan: %w", err)
		}
		plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
		if err != nil {
			return err
		}
		before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
		changed := false
		for i := range plan.Items {
			item := &plan.Items[i]
			if item.ID != itemID || !item.Active() {
				continue
			}
			item.RemovedAt, item.RemovedReason = now.UTC(), reason
			changed = true
		}
		if !changed {
			return nil
		}
		respread, err := respreadStudyDayPlanItems(plan.Items)
		if err != nil {
			return err
		}
		return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, respread)
	})
}

// restoreEligibleIneligibleProductionPlanItemsTx clears the word's ineligible
// Production tombstones in the current Study day's plan when the word currently
// practises production and still has a usable Production sentence, in the
// caller's transaction. A word that lapsed, stays excluded or lost its last cue
// keeps its tombstone; other removal reasons and other days are untouched.
func (s *PostgresStore) restoreEligibleIneligibleProductionPlanItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language string, identity domain.StudyItem, now time.Time) error {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	var word *domain.StudyProgress
	for i := range progress {
		if studyProductionIdentity(progress[i].StudyItem) == studyProductionIdentity(identity) {
			word = &progress[i]
			break
		}
	}
	if word == nil {
		return nil
	}
	reads, err := s.readStudyProductionPlanInputs(ctx, owner, language, []domain.StudyProgress{*word})
	if err != nil {
		return err
	}
	eligibility := domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
		Choice:        reads.choices[word.StudyItem],
	}
	if !domain.StudyProductionEligible(*word, eligibility) || !studyProductionSentenceUsable(reads, *word) {
		return nil
	}
	return restoreIneligibleStudyDayPlanProductionItemsTx(ctx, q, owner, language, domain.StudyDay(now), word.StudyItem)
}

func restoreIneligibleStudyDayPlanProductionItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language, studyDay string, item domain.StudyItem) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
	changed := false
	for i := range plan.Items {
		entry := &plan.Items[i]
		if !studyDayPlanItemIsProduction(*entry) || entry.RemovedReason != domain.StudyDayPlanRemovedIneligible ||
			!entry.CompletedAt.IsZero() || !planItemHasIdentity(*entry, item) {
			continue
		}
		entry.RemovedAt, entry.RemovedReason = time.Time{}, ""
		changed = true
	}
	if !changed {
		return nil
	}
	respread, err := respreadStudyDayPlanItems(plan.Items)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, respread)
}

// removeIneligibleStudyDayPlanProductionItemsTx tombstones every active
// incomplete Production entry of the word in the Study day's plan, then
// re-spreads the active unshown entries (ADR 0193 §4, §7).
func removeIneligibleStudyDayPlanProductionItemsTx(ctx context.Context, q *sqlcgen.Queries, owner, language, studyDay string, item domain.StudyItem, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return err
	}
	before := append([]domain.StudyDayPlanItem(nil), plan.Items...)
	changed := false
	for i := range plan.Items {
		entry := &plan.Items[i]
		if !studyDayPlanItemIsProduction(*entry) || !entry.Active() || !planItemHasIdentity(*entry, item) {
			continue
		}
		entry.RemovedAt, entry.RemovedReason = now.UTC(), domain.StudyDayPlanRemovedIneligible
		changed = true
	}
	if !changed {
		return nil
	}
	respread, err := respreadStudyDayPlanItems(plan.Items)
	if err != nil {
		return err
	}
	return applyStudyDayPlanAmendmentTx(ctx, q, owner, plan.ID, before, respread)
}

// answerStudyDayPlanItemTx records one committed answer on the plan entry in
// the caller's transaction. The progress row is locked before the plan row, the
// order every plan mutation follows. An entry that is not active or does not
// match the word's identity and kind for the answer's Study day leaves the
// transaction stale, so an old form never updates yesterday's entry or counter.
func answerStudyDayPlanItemTx(ctx context.Context, q *sqlcgen.Queries, owner string, before domain.StudyProgress, answer studyPlanAnswer, day pgtype.Date) error {
	if !validUUID(answer.PlanID) || !validUUID(answer.PlanItemID) {
		return domain.ErrStudyStale
	}
	if answer.Kind == "" {
		return domain.ErrStudyStale
	}
	locked, err := q.LockStudyDayPlan(ctx, sqlcgen.LockStudyDayPlanParams{Owner: owner, ID: answer.PlanID})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyStale
	}
	if err != nil {
		return fmt.Errorf("lock study day plan: %w", err)
	}
	if locked.StudyDay.Time.Format(time.DateOnly) != answer.StudyDay || locked.Language != before.Language {
		return domain.ErrStudyStale
	}
	rows, err := q.AnswerStudyDayPlanItem(ctx, sqlcgen.AnswerStudyDayPlanItemParams{
		Complete: answer.Complete, AnsweredAt: answer.AnsweredAt.UTC(),
		AgainGap: domain.AgainGap,
		Owner:    owner, Plan: answer.PlanID, Item: answer.PlanItemID, StudyDay: day,
		Kind: string(answer.Kind), ItemKind: before.ItemKind.String(),
		CanonicalLemma: before.CanonicalLemma, Upos: string(before.UPOS),
		LexicalDiscriminator: before.LexicalDiscriminator,
	})
	if err != nil {
		return fmt.Errorf("answer study day plan item: %w", err)
	}
	if rows == 0 {
		return domain.ErrStudyStale
	}
	if err := q.IncrementStudyDayPlanAnswers(ctx, sqlcgen.IncrementStudyDayPlanAnswersParams{Owner: owner, ID: answer.PlanID}); err != nil {
		return fmt.Errorf("increment study day plan answers: %w", err)
	}
	return nil
}
