package fixtures

// Contract status: contractual. Study reports (ADR 0135) must match the
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyAction is one Study action of a learner in a study language. primer
// marks a Primer card action (reveal, answer or Checklist confirmation), which
// closes only a Primer report's Undo window.
type studyAction struct {
	owner, language string
	primer          bool
}

// noteStudyActionLocked records an ordinary Study action, so Undo can refuse
// once one followed. The caller holds s.mu.
func (s *Store) noteStudyActionLocked(owner, language string) {
	s.noteStudyActionKindLocked(owner, language, false)
}

// notePrimerActionLocked records a Primer card action, which closes a Primer
// report's Undo window without closing a Today report's, Discard's or
// Production choice's Undo. The caller holds s.mu.
func (s *Store) notePrimerActionLocked(owner, language string) {
	s.noteStudyActionKindLocked(owner, language, true)
}

func (s *Store) noteStudyActionKindLocked(owner, language string, primer bool) {
	s.studyActions = append(s.studyActions, studyAction{
		owner: owner, language: canonicalization.NormalizeLanguage(language), primer: primer,
	})
}

// studyActionSince reports whether the learner took a Study action in the
// language after the first n actions. A Primer card action counts only when
// includePrimer is set, as it is for a Primer report's Undo (ADR 0191 §6).
func (s *Store) studyActionSince(owner, language string, n int, includePrimer bool) bool {
	for _, action := range s.studyActions[min(n, len(s.studyActions)):] {
		if action.owner == owner && action.language == language && (!action.primer || includePrimer) {
			return true
		}
	}
	return false
}

// studyHeldLocked reports whether the word has an open Wrong-word report or is
// discarded (ADR 0146 §5). The caller holds s.mu.
func (s *Store) studyHeldLocked(owner string, identity domain.StudyItem) bool {
	if s.studyDiscardedLocked(owner, identity) {
		return true
	}
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.StudyItem == identity && report.Held() {
			return true
		}
	}
	return false
}

// CreateStudyReport records a Study report of the word's current Study
// material. A card answered since it was shown is domain.ErrStudyStale, and
// reporting the same material again while its report is open returns that
// report.
//
//nolint:gocognit // the report, sentence retirement and plan removal commit together.
func (s *Store) CreateStudyReport(_ context.Context, owner string, record domain.StudyReportRecord) (domain.StudyReport, error) {
	if _, ok := domain.ParseStudyReportKind(string(record.Kind)); !ok {
		return domain.StudyReport{}, fmt.Errorf("create study report: unknown kind %q", record.Kind)
	}
	if !record.ValidContext() {
		return domain.StudyReport{}, fmt.Errorf("create study report: context kind %q does not match context %q", record.ContextKind, record.ReviewContextID)
	}
	note, ok := domain.CleanStudyReportNote(record.Note)
	if !ok {
		return domain.StudyReport{}, fmt.Errorf("create study report: note is longer than %d characters", domain.StudyReportNoteMax)
	}
	if !record.ValidProductionCue() {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if record.ProgressID == "" {
		return s.createMaterialStudyReportLocked(owner, record, note)
	}
	progress := s.progressByIDLocked(owner, record.ProgressID)
	if existing, ok, err := s.repeatedOrStaleReportLocked(owner, progress, record); err != nil || ok {
		return existing, err
	}
	material, ok := s.currentReadyMaterialLocked(owner, progress.Language, progress.MaterialID)
	if !ok {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	source := material.Source()
	sentence, targetWord, gloss, translation := material.Sentence, material.TargetWord, material.Gloss, material.SentenceTranslation
	if record.ReviewContextID != "" {
		reviewContext, ok := s.reviewContextLocked(owner, progress.ID, record.ReviewContextID)
		if !ok {
			return domain.StudyReport{}, domain.ErrStudyStale
		}
		source = reviewContext.Source()
		sentence, targetWord, gloss, translation = reviewContext.Sentence, reviewContext.TargetWord, reviewContext.Gloss, reviewContext.SentenceTranslation
	}
	report := domain.StudyReport{
		ID: fmt.Sprintf("fixture-study-report-%d", len(s.studyReports)+1), OwnerID: owner, StudyItem: progress.StudyItem,
		ProgressID: progress.ID, MaterialID: material.ID, Kind: record.Kind, Note: note, Source: source,
		Sentence: sentence, TargetWord: targetWord, Gloss: gloss, SentenceTranslation: translation,
		CreatedAt: record.CreatedAt.UTC(),
	}
	if record.Kind == domain.StudyReportUnsuitableContext && record.ReviewContextID == "" {
		report.PreviousMaterialID, report.PreviousCorrectedAt, report.PreviousMeaningRefreshedAt, report.PreviousLearnedMeaning = progress.MaterialID, progress.CorrectedAt, progress.MeaningRefreshedAt, progress.LearnedMeaning
		report.PreviousLearnedCitations = progress.LearnedCitations.Clone()
	}
	// A Review-context report leaves the word's Study material alone: its
	// sentence is retired for the word, and nothing is re-introduced.
	if record.ReviewContextID == "" {
		s.supersedeReportedLocked(record.Kind, material.ID)
	}
	s.noteStudyActionLocked(owner, progress.Language)
	if err := s.removeReportedWordFromPlanLocked(owner, progress.Language, progress.StudyItem, record); err != nil {
		return domain.StudyReport{}, err
	}
	if s.studyReportSeq == nil {
		s.studyReportSeq = map[string]int{}
	}
	s.studyReportSeq[report.ID] = len(s.studyActions)
	if record.Kind == domain.StudyReportWrongWord && progress.Memory.Reps == 0 {
		// A word never graded stays unintroduced while it is held: it has no
		// Study progress to hold. The stored report keeps naming the word.
		s.removeStudyProgressLocked(owner, progress.ID)
		stored := report
		stored.ProgressID = ""
		s.studyReports = append(s.studyReports, stored)
		return report, nil
	}
	s.studyReports = append(s.studyReports, report)
	return report, nil
}

// createMaterialStudyReportLocked records a material-only report (a Primer
// card's report) under the store lock: the word has no Study progress row, so
// the report copies the ready current material and holds or retires it. The
// caller holds s.mu.
func (s *Store) createMaterialStudyReportLocked(owner string, record domain.StudyReportRecord, note string) (domain.StudyReport, error) {
	if record.ReviewContextID != "" || record.HasProductionCue() {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	material, ok := s.materialByIDLocked(owner, record.MaterialID)
	if !ok {
		return domain.StudyReport{}, errNotFound
	}
	existing, found := s.openStudyReportForMaterialLocked(owner, material.StudyItem, material.ID, record.Kind)
	if found {
		if !domain.StudyReportMatchesCue(existing, material.ID, material.Source()) {
			return domain.StudyReport{}, domain.ErrStudyStale
		}
		return existing, nil
	}
	if material.IsIdiom() || material.State != domain.StudyMaterialReady || material.IsRefresh() {
		return domain.StudyReport{}, domain.ErrStudyStale
	}
	report := domain.StudyReport{
		ID: fmt.Sprintf("fixture-study-report-%d", len(s.studyReports)+1), OwnerID: owner, StudyItem: material.StudyItem,
		MaterialID: material.ID, Kind: record.Kind, Note: note, Source: material.Source(),
		Sentence: material.Sentence, TargetWord: material.TargetWord, Gloss: material.Gloss, SentenceTranslation: material.SentenceTranslation,
		CreatedAt: record.CreatedAt.UTC(),
	}
	s.supersedeReportedLocked(record.Kind, material.ID)
	s.noteStudyActionLocked(owner, material.Language)
	if err := s.removeReportedWordFromPlanLocked(owner, material.Language, material.StudyItem, record); err != nil {
		return domain.StudyReport{}, err
	}
	s.studyReports = append(s.studyReports, report)
	if s.studyReportSeq == nil {
		s.studyReportSeq = map[string]int{}
	}
	s.studyReportSeq[report.ID] = len(s.studyActions)
	return report, nil
}

// openStudyReportForMaterialLocked finds the open report a new report would
// repeat: a Wrong-word report of the word's vocabulary identity, or an
// Unsuitable-context report of the material. The caller holds s.mu.
func (s *Store) openStudyReportForMaterialLocked(owner string, identity domain.StudyItem, material string, kind domain.StudyReportKind) (domain.StudyReport, bool) {
	if kind == domain.StudyReportWrongWord {
		for _, report := range s.studyReports {
			if report.OwnerID == owner && report.Open() && report.Kind == kind && report.StudyItem == identity {
				return report, true
			}
		}
		return domain.StudyReport{}, false
	}
	return s.openReportOfMaterialLocked(owner, material, kind)
}

// fixtureSameSentence reports whether two occurrences are in the same sentence
// of the same analysis run.
func fixtureSameSentence(a, b domain.StudyOccurrenceRef) bool {
	return a.BookID == b.BookID && a.AnalysisRunID == b.AnalysisRunID && a.CorpusID == b.CorpusID && a.SentenceOrdinal == b.SentenceOrdinal
}

// removeReportedWordFromPlanLocked takes the reported word's active entries out
// of the day's plan: a Wrong-word report holds it (§7 held), while an
// Unsuitable-context report leaves with reason reintroduced, whether it was on
// the introducing material or a Review context (ADR 0157 §12). A Production
// card's Review-context report removes only the word's Production entries and
// leaves its recognition review to be served. The caller holds s.mu.
func (s *Store) removeReportedWordFromPlanLocked(owner, language string, identity domain.StudyItem, record domain.StudyReportRecord) error {
	switch record.Kind {
	case domain.StudyReportWrongWord:
		return s.removeStudyDayPlanItemsForIdentityLocked(owner, language, identity, domain.StudyDayPlanRemovedHeld, record.CreatedAt)
	case domain.StudyReportUnsuitableContext:
		if record.HasProductionCue() && record.ReviewContextID != "" {
			return s.removeStudyDayPlanProductionItemsForIdentityLocked(owner, language, identity, domain.StudyDayPlanRemovedReintroduced, record.CreatedAt)
		}
		return s.removeStudyDayPlanItemsForIdentityLocked(owner, language, identity, domain.StudyDayPlanRemovedReintroduced, record.CreatedAt)
	}
	return nil
}

// repeatedOrStaleReportLocked is the check a report makes under the word's lock:
// a repeat of a report that stands returns it, and a card answered or whose
// material was replaced since it was shown is stale. A word with no Study
// progress is missing unless a report of its material stands. The caller holds
// s.mu.
func (s *Store) repeatedOrStaleReportLocked(owner string, progress *domain.StudyProgress, record domain.StudyReportRecord) (domain.StudyReport, bool, error) {
	if progress == nil {
		// A word reported before its first graded review has no progress left: a
		// repeat of that report is the report, not a missing word. A Wrong-word
		// report is looked up by identity, as the Primer path does.
		if existing, ok, err := s.repeatedProgressGoneReportLocked(owner, record); err != nil || ok {
			return existing, ok, err
		}
		return domain.StudyReport{}, false, errNotFound
	}
	if existing, ok := s.repeatedStudyReportLocked(owner, *progress, record); ok {
		if !s.fixtureReportCueMatchesLocked(owner, *progress, record, existing) {
			return domain.StudyReport{}, false, domain.ErrStudyStale
		}
		return existing, true, nil
	}
	// The material the learner was shown is compared under the lock.
	if progress.Withdrawn || progress.Memory.Reps != record.ExpectedReps || (record.MaterialID != "" && progress.MaterialID != record.MaterialID) {
		return domain.StudyReport{}, false, domain.ErrStudyStale
	}
	if record.HasProductionCue() {
		if err := s.validateStudyReportProductionCueLocked(owner, *progress, record); err != nil {
			return domain.StudyReport{}, false, err
		}
	}
	return domain.StudyReport{}, false, nil
}

// repeatedProgressGoneReportLocked finds the open report a repeat names when
// the progress row is gone. The caller holds s.mu.
func (s *Store) repeatedProgressGoneReportLocked(owner string, record domain.StudyReportRecord) (domain.StudyReport, bool, error) {
	if record.Kind != domain.StudyReportWrongWord {
		existing, ok := s.openReportOfMaterialLocked(owner, record.MaterialID, record.Kind)
		return existing, ok, nil
	}
	material, ok := s.materialByIDLocked(owner, record.MaterialID)
	if !ok {
		return domain.StudyReport{}, false, nil
	}
	existing, found := s.openStudyReportForMaterialLocked(owner, material.StudyItem, material.ID, record.Kind)
	if !found {
		return domain.StudyReport{}, false, nil
	}
	if !domain.StudyReportMatchesCue(existing, material.ID, material.Source()) {
		return domain.StudyReport{}, false, domain.ErrStudyStale
	}
	return existing, true, nil
}

// fixtureReportCueMatchesLocked reports whether an open report repeats the
// record's material and sentence cue. The caller holds s.mu.
func (s *Store) fixtureReportCueMatchesLocked(owner string, progress domain.StudyProgress, record domain.StudyReportRecord, report domain.StudyReport) bool {
	materialID := record.MaterialID
	if materialID == "" {
		materialID = progress.MaterialID
	}
	if report.MaterialID != materialID {
		return false
	}
	var source domain.StudyOccurrenceRef
	if record.ReviewContextID != "" {
		reviewContext, ok := s.reviewContextLocked(owner, progress.ID, record.ReviewContextID)
		if !ok {
			return false
		}
		source = reviewContext.Source()
	} else {
		material, ok := s.materialByIDLocked(owner, materialID)
		if !ok {
			return false
		}
		source = material.Source()
	}
	return domain.StudyReportMatchesCue(report, materialID, source)
}

// validateStudyReportProductionCueLocked checks a Production card's report cue
// under the store lock: the Production rep count still matches, the named daily
// plan entry is still active in the report's Study day, and the sentence shown
// is a usable one of the word. The caller holds s.mu.
func (s *Store) validateStudyReportProductionCueLocked(owner string, progress domain.StudyProgress, record domain.StudyReportRecord) error {
	if !record.ValidProductionCue() {
		return domain.ErrStudyStale
	}
	reps := int64(0)
	if production := s.studyProductionByWordLocked(owner, progress.ID); production != nil {
		reps = production.Memory.Reps
	}
	if reps != *record.ExpectedProductionReps {
		return domain.ErrStudyStale
	}
	plan := s.findStudyDayPlanByIDLocked(owner, record.PlanID)
	if plan == nil || plan.Language != progress.Language || plan.StudyDay != domain.StudyDay(record.CreatedAt) {
		return domain.ErrStudyStale
	}
	item := studyDayPlanItemByID(plan, record.PlanItemID)
	if item == nil || !studyDayPlanItemAnswers(*item, progress, record.PlanKind) {
		return domain.ErrStudyStale
	}
	retired := s.retiredLocked(owner, func(r domain.StudyReport) bool { return r.StudyItem == progress.StudyItem })
	if record.ReviewContextID != "" {
		reviewContext, ok := s.reviewContextLocked(owner, progress.ID, record.ReviewContextID)
		if !ok || reviewContext.Agreement != domain.LearnedMeaningAgrees || !s.usedReviewContextsLocked(owner)[reviewContext.ID] ||
			domain.RetiredStudyOccurrence(retired, reviewContext.Source()) {
			return domain.ErrStudyStale
		}
		return nil
	}
	material, ok := s.materialByIDLocked(owner, record.MaterialID)
	if !ok || material.StudyItem != progress.StudyItem || domain.RetiredStudyOccurrence(retired, material.Source()) {
		return domain.ErrStudyStale
	}
	return nil
}

// materialByIDLocked finds one stored Study material, current or superseded,
// of the learner. The caller holds s.mu.
func (s *Store) materialByIDLocked(owner, id string) (domain.StudyMaterial, bool) {
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == id {
			return item, true
		}
	}
	return domain.StudyMaterial{}, false
}

// supersedeReportedLocked re-introduces the word of an Unsuitable-context
// report: its reported material is replaced, so new material is prepared from
// another context (ADR 0135 §3). The caller holds s.mu.
func (s *Store) supersedeReportedLocked(kind domain.StudyReportKind, materialID string) {
	if s.studySuperseded == nil {
		s.studySuperseded = map[string]bool{}
	}
	if kind == domain.StudyReportUnsuitableContext {
		s.studySuperseded[materialID] = true
	}
	for _, item := range s.studyMaterial {
		if item.RefreshOfID == materialID && !s.studySuperseded[item.ID] {
			s.studySuperseded[item.ID] = true
		}
	}
}

// repeatedStudyReportLocked finds the open report a new report would repeat: a
// Wrong-word report of the word, or an Unsuitable-context report of the
// material the learner was shown (the word's current material when the record
// names none). The caller holds s.mu.
func (s *Store) repeatedStudyReportLocked(owner string, progress domain.StudyProgress, record domain.StudyReportRecord) (domain.StudyReport, bool) {
	material := record.MaterialID
	if material == "" {
		material = progress.MaterialID
	}
	return s.openStudyReportForMaterialLocked(owner, progress.StudyItem, material, record.Kind)
}

// openReportOfMaterialLocked finds the open report of the kind on the material.
// The caller holds s.mu.
func (s *Store) openReportOfMaterialLocked(owner, material string, kind domain.StudyReportKind) (domain.StudyReport, bool) {
	for _, report := range s.studyReports {
		if material != "" && report.OwnerID == owner && report.Open() && report.Kind == kind && report.MaterialID == material {
			return report, true
		}
	}
	return domain.StudyReport{}, false
}

// GetOpenStudyReportOfMaterial returns the open report of the kind on the Study
// material, including one whose word has no Study progress.
func (s *Store) GetOpenStudyReportOfMaterial(_ context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if report, ok := s.openReportOfMaterialLocked(owner, materialID, kind); ok {
		return report, nil
	}
	return domain.StudyReport{}, errNotFound
}

// RetireClosedStudyReports ends, as retired, the learner's open
// Unsuitable-context reports in the language whose Undo window has closed
// because another Study action followed. Their sentences stay retired.
func (s *Store) RetireClosedStudyReports(_ context.Context, owner, language string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyReports {
		report := &s.studyReports[i]
		if report.OwnerID == owner && report.Open() && report.Kind == domain.StudyReportUnsuitableContext && report.Language == canonicalization.NormalizeLanguage(language) &&
			s.studyActionSince(owner, report.Language, s.studyReportSeq[report.ID], report.ProgressID == "") {
			report.EndedAt, report.EndReason = now.UTC(), domain.StudyReportEndRetired
		}
	}
	return nil
}

// GetStudyReport returns one report, open or ended.
func (s *Store) GetStudyReport(_ context.Context, owner, id string) (domain.StudyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.ID == id {
			return report, nil
		}
	}
	return domain.StudyReport{}, errNotFound
}

// GetOpenStudyReport returns the word's open report of the kind.
func (s *Store) GetOpenStudyReport(_ context.Context, owner, language, progressID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.Language == canonicalization.NormalizeLanguage(language) && report.ProgressID == progressID && report.Kind == kind && report.Open() {
			return report, nil
		}
	}
	return domain.StudyReport{}, errNotFound
}

func (s *Store) openStudyReportsLocked(match func(domain.StudyReport) bool) []domain.StudyReport {
	var reports []domain.StudyReport
	for _, report := range s.studyReports {
		if report.Open() && match(report) {
			reports = append(reports, report)
		}
	}
	return reports
}

// ListOpenStudyReports returns the learner's open reports of the kind in the
// study language, oldest first.
func (s *Store) ListOpenStudyReports(_ context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openStudyReportsLocked(func(r domain.StudyReport) bool {
		return r.OwnerID == owner && r.Language == canonicalization.NormalizeLanguage(language) && r.Kind == kind
	}), nil
}

// ListOpenWrongWordReportsForBook returns the learner's open Wrong-word reports
// whose reported occurrence is in the Book.
func (s *Store) ListOpenWrongWordReportsForBook(_ context.Context, owner, bookID string) ([]domain.StudyReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openStudyReportsLocked(func(r domain.StudyReport) bool {
		return r.OwnerID == owner && r.Source.BookID == bookID && r.Kind == domain.StudyReportWrongWord
	}), nil
}

// ListRetiredStudyOccurrences returns the occurrences retired as the word's
// context by its open Unsuitable-context reports, each with its locator.
func (s *Store) ListRetiredStudyOccurrences(_ context.Context, owner, progressID string) ([]domain.StudyOccurrenceRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retiredLocked(owner, func(r domain.StudyReport) bool { return r.ProgressID == progressID }), nil
}

// ListRetiredStudyOccurrencesOfWord is ListRetiredStudyOccurrences by the word's
// vocabulary identity.
func (s *Store) ListRetiredStudyOccurrencesOfWord(_ context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retiredLocked(owner, func(r domain.StudyReport) bool { return r.StudyItem == identity }), nil
}

// ListRetiredStudyMaterialIDs returns the given Study materials whose sentence
// a non-undone Unsuitable-context report retired for the word's identity,
// whether the report named the material itself or its sentence as a Review
// context.
func (s *Store) ListRetiredStudyMaterialIDs(_ context.Context, owner string, materialIDs []string) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	wanted := make(map[string]bool, len(materialIDs))
	for _, id := range materialIDs {
		wanted[id] = true
	}
	retired := map[string]bool{}
	for _, material := range s.studyMaterial {
		if material.OwnerID != owner || !wanted[material.ID] {
			continue
		}
		for _, report := range s.studyReports {
			if report.OwnerID != owner || !report.Retires() || report.StudyItem != material.StudyItem {
				continue
			}
			if report.MaterialID == material.ID || fixtureSameSentence(report.Source, material.Source()) {
				retired[material.ID] = true
				break
			}
		}
	}
	return retired, nil
}

// retiredLocked names the sentences the word's retiring reports retired: its
// Unsuitable-context reports not ended as undone.
func (s *Store) retiredLocked(owner string, match func(domain.StudyReport) bool) []domain.StudyOccurrenceRef {
	refs := []domain.StudyOccurrenceRef{}
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.Retires() && match(report) {
			refs = append(refs, s.sentencesRetiredLocked(owner, report.Source)...)
		}
	}
	return refs
}

// sentencesRetiredLocked names the sentence of a report in every run it is
// known in: the run it was reported in and the runs that carry the reported
// token with the same source span, surface and source lemma. The caller holds
// s.mu.
func (s *Store) sentencesRetiredLocked(owner string, source domain.StudyOccurrenceRef) []domain.StudyOccurrenceRef {
	refs := []domain.StudyOccurrenceRef{source}
	var token *domain.LemmaReviewOccurrence
	for _, occurrences := range s.lemmaOccurrences {
		for i := range occurrences {
			item := &occurrences[i]
			if item.OwnerID == owner && item.AnalysisRunID == source.AnalysisRunID && item.CorpusID == source.CorpusID &&
				item.SentenceOrdinal == source.SentenceOrdinal && item.TokenOrdinal == source.TokenOrdinal {
				token = item
			}
		}
	}
	if token == nil {
		return refs
	}
	for _, occurrences := range s.lemmaOccurrences {
		for _, item := range occurrences {
			if item.OwnerID == owner && item.BookID == token.BookID && item.AnalysisRunID != token.AnalysisRunID &&
				item.SourceDocumentID == token.SourceDocumentID && item.StartOffset == token.StartOffset && item.EndOffset == token.EndOffset &&
				item.Surface == token.Surface && item.RawLemma == token.RawLemma {
				refs = append(refs, domain.StudyOccurrenceRef{
					BookID: item.BookID, AnalysisRunID: item.AnalysisRunID, CorpusID: item.CorpusID,
					SentenceOrdinal: item.SentenceOrdinal, TokenOrdinal: item.TokenOrdinal,
				})
			}
		}
	}
	return refs
}

// retiredOccurrencesByIdentityLocked names the retired occurrences of the
// owner's words in one study language, keyed by the word's vocabulary identity.
// The caller holds s.mu.
func (s *Store) retiredOccurrencesByIdentityLocked(owner, language string) map[domain.StudyItem][]domain.StudyOccurrenceRef {
	language = canonicalization.NormalizeLanguage(language)
	retired := map[domain.StudyItem][]domain.StudyOccurrenceRef{}
	for _, report := range s.studyReports {
		if report.OwnerID != owner || report.Language != language || !report.Retires() {
			continue
		}
		retired[report.StudyItem] = append(retired[report.StudyItem], s.sentencesRetiredLocked(owner, report.Source)...)
	}
	return retired
}

// hasRetiringReportLocked reports whether the word has an Unsuitable-context
// report that retires a context. The caller holds s.mu.
func (s *Store) hasRetiringReportLocked(owner, progressID string) bool {
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.ProgressID == progressID && report.Retires() {
			return true
		}
	}
	return false
}

// contextReportedAtLocked is when the word's latest retiring report was made,
// zero when it has none. The caller holds s.mu.
func (s *Store) contextReportedAtLocked(owner, progressID string) time.Time {
	var latest time.Time
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.ProgressID == progressID && report.Retires() && report.CreatedAt.After(latest) {
			latest = report.CreatedAt
		}
	}
	return latest
}

func (s *Store) openReportIndexLocked(owner, id string) int {
	for i, report := range s.studyReports {
		if report.OwnerID == owner && report.ID == id && report.Open() {
			return i
		}
	}
	return -1
}

// nextStudyProgressIDLocked returns an ID no word has had, even one since
// removed. The caller holds s.mu.
func (s *Store) nextStudyProgressIDLocked() string {
	s.studyProgressSeq++
	return fmt.Sprintf("fixture-study-progress-%d", s.studyProgressSeq)
}

// removeStudyProgressLocked drops a word's Study progress, and the Production
// progress and production review log that exist only because of it, as the
// foreign keys cascade. The caller holds s.mu.
func (s *Store) removeStudyProgressLocked(owner, id string) {
	production := map[string]bool{}
	for i := range s.studyProduction {
		if s.studyProduction[i].OwnerID == owner && s.studyProduction[i].ProgressID == id {
			production[s.studyProduction[i].ID] = true
		}
	}
	if len(production) > 0 {
		s.studyProduction = slices.DeleteFunc(s.studyProduction, func(item domain.ProductionProgress) bool {
			return item.OwnerID == owner && production[item.ID]
		})
		s.studyProductionLog = slices.DeleteFunc(s.studyProductionLog, func(entry domain.StudyProductionReviewLog) bool {
			return entry.OwnerID == owner && production[entry.ProductionID]
		})
	}
	for i := range s.studyReports {
		if s.studyReports[i].OwnerID == owner && s.studyReports[i].ProgressID == id {
			s.studyReports[i].ProgressID = ""
		}
	}
	for i := range s.studyProgress {
		if s.studyProgress[i].OwnerID == owner && s.studyProgress[i].ID == id {
			s.studyProgress = append(s.studyProgress[:i], s.studyProgress[i+1:]...)
			return
		}
	}
}

func (s *Store) progressByIDLocked(owner, id string) *domain.StudyProgress {
	for i := range s.studyProgress {
		if s.studyProgress[i].OwnerID == owner && s.studyProgress[i].ID == id {
			return &s.studyProgress[i]
		}
	}
	return nil
}

// EndStudyReport ends an open report because its occurrence was repaired or is
// gone. A repaired Wrong-word report releases its word, due at the start of the
// next Study day. A report that is missing, foreign or already ended is ErrNotFound.
func (s *Store) EndStudyReport(_ context.Context, owner, id string, reason domain.StudyReportEnd, now time.Time) error {
	if !reason.Repair() {
		return fmt.Errorf("end study report: %q is not a repair", reason)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.openReportIndexLocked(owner, id)
	if index < 0 {
		return errNotFound
	}
	report := &s.studyReports[index]
	report.EndedAt, report.EndReason = now.UTC(), reason
	if report.Kind != domain.StudyReportWrongWord {
		return nil
	}
	if progress := s.progressByIDLocked(owner, report.ProgressID); progress != nil {
		progress.Memory.Due = domain.NextStudyDayStart(now).UTC()
		progress.UpdatedAt = now.UTC()
	}
	return nil
}

// DismissStudyReport ends an open Wrong-word report without a repair and moves
// the word's due time later by the time it was held.
func (s *Store) DismissStudyReport(_ context.Context, owner, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.openReportIndexLocked(owner, id)
	if index < 0 || s.studyReports[index].Kind != domain.StudyReportWrongWord {
		return errNotFound
	}
	report := &s.studyReports[index]
	report.EndedAt, report.EndReason = now.UTC(), domain.StudyReportEndDismissed
	if progress := s.progressByIDLocked(owner, report.ProgressID); progress != nil {
		progress.Memory.Due = domain.StudyHeldDue(progress.Memory.Due, report.CreatedAt, now).UTC()
		progress.UpdatedAt = now.UTC()
	}
	return nil
}

// UndoStudyReport ends an open Unsuitable-context report as undone and returns
// the word to the material it had. It is domain.ErrStudyStale once another
// Study action of the learner followed the report.
func (s *Store) UndoStudyReport(_ context.Context, owner, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.openReportIndexLocked(owner, id)
	if index < 0 || s.studyReports[index].Kind != domain.StudyReportUnsuitableContext {
		return errNotFound
	}
	report := &s.studyReports[index]
	if s.studyActionSince(owner, report.Language, s.studyReportSeq[report.ID], report.ProgressID == "") {
		return domain.ErrStudyStale
	}
	report.EndedAt, report.EndReason = now.UTC(), domain.StudyReportEndUndone
	progress := s.progressByIDLocked(owner, report.ProgressID)
	if progress == nil {
		if report.PreviousMaterialID != "" || report.MaterialID == "" {
			return nil
		}
		s.makeStudyMaterialCurrentLocked(owner, report.StudyItem, report.MaterialID)
		return nil
	}
	if report.PreviousMaterialID == "" {
		return nil
	}
	s.makeStudyMaterialCurrentLocked(owner, progress.StudyItem, report.PreviousMaterialID)
	progress.MaterialID, progress.LearnedMeaning, progress.CorrectedAt, progress.MeaningRefreshedAt = report.PreviousMaterialID, report.PreviousLearnedMeaning, report.PreviousCorrectedAt, report.PreviousMeaningRefreshedAt
	progress.LearnedCitations = report.PreviousLearnedCitations.Clone()
	if progress.WithdrawnReason == domain.StudyWithdrawnNoSuitableContext {
		progress.Withdrawn = false
	}
	progress.WithdrawnReason = ""
	progress.UpdatedAt = now.UTC()
	return nil
}

// makeStudyMaterialCurrentLocked makes materialID the item's current material
// again, superseding any other current material. The caller holds s.mu.
func (s *Store) makeStudyMaterialCurrentLocked(owner string, identity domain.StudyItem, materialID string) {
	for _, material := range s.studyMaterial {
		if material.OwnerID == owner && material.StudyItem == identity && material.ID != materialID && !s.studySuperseded[material.ID] {
			s.studySuperseded[material.ID] = true
		}
	}
	delete(s.studySuperseded, materialID)
}

// StudyOccurrenceState reads the occurrence a report names: present while an
// analyzed Book of the language holds it, with the learner's exclusion or
// correction of it.
func (s *Store) StudyOccurrenceState(_ context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, book := range s.books {
		if book.Source.OwnerID != owner || book.Source.Language != language || book.BookID != source.BookID {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			if occurrence.AnalysisRunID != source.AnalysisRunID || occurrence.SentenceOrdinal != source.SentenceOrdinal || occurrence.TokenOrdinal != source.TokenOrdinal {
				continue
			}
			key := fixtureLemmaCorrectionKey(owner, book.BookID, occurrence.AnalysisRunID, occurrence.StartOffset, occurrence.EndOffset)
			return domain.StudyOccurrenceState{Present: true, Excluded: s.lemmaExclusions[key], Corrected: s.lemmaCorrections[key] != ""}, nil
		}
	}
	return domain.StudyOccurrenceState{}, nil
}

// StudyReportUndoable reports whether the report is an open Unsuitable-context
// report that no other Study action has followed.
func (s *Store) StudyReportUndoable(_ context.Context, owner, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.openReportIndexLocked(owner, id)
	if index < 0 || s.studyReports[index].Kind != domain.StudyReportUnsuitableContext {
		return false, nil
	}
	report := s.studyReports[index]
	return !s.studyActionSince(owner, report.Language, s.studyReportSeq[report.ID], report.ProgressID == ""), nil
}
