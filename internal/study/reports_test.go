package study

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reportStore is the evidence and open reports one reconciliation reads, with
// what its changes recorded. Only the methods the workflow reads are
// meaningful; the rest panic on the embedded nil interface if a changed path
// needs one.
type reportStore struct {
	ReportStore
	material domain.StudyMaterial
	valid    []domain.StudyOccurrenceRef
	state    domain.StudyOccurrenceState
	reports  []domain.StudyReport
	// locate completes a ref with the locator an Analysis update carries it
	// across runs by; nil means it is not located any more.
	locate func(domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, bool)

	ended      []domain.StudyReportEnd
	withdrawn  []string
	superseded []string
	relocated  []domain.StudyOccurrenceRef
}

func (s *reportStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, nil
}

func (s *reportStore) StudyOccurrenceLocator(_ context.Context, _ string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	if s.locate != nil {
		if located, ok := s.locate(ref); ok {
			return located, nil
		}
	}
	return domain.StudyOccurrenceRef{}, domain.ErrNotFound
}

func (s *reportStore) FindStudyOccurrences(context.Context, string, domain.StudyItem, domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	return slices.Clone(s.valid), nil
}

func (s *reportStore) ListStudyOccurrences(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return slices.Clone(s.valid), nil
}

func (s *reportStore) StudyOccurrenceState(context.Context, string, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error) {
	return s.state, nil
}

func (s *reportStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return slices.Clone(s.reports), nil
}

func (s *reportStore) ListOpenWrongWordReportsForBook(context.Context, string, string) ([]domain.StudyReport, error) {
	return slices.Clone(s.reports), nil
}

func (s *reportStore) EndStudyReport(_ context.Context, _, _ string, reason domain.StudyReportEnd, _ time.Time) error {
	s.ended = append(s.ended, reason)
	return nil
}

func (s *reportStore) SetStudyWordWithdrawn(_ context.Context, _, id string, withdrawn bool, _ time.Time) error {
	if withdrawn {
		s.withdrawn = append(s.withdrawn, id)
	}
	return nil
}

func (s *reportStore) SupersedeStudyMaterial(_ context.Context, _, id string) error {
	s.superseded = append(s.superseded, id)
	return nil
}

func (s *reportStore) RelocateStudyMaterial(_ context.Context, _, _ string, ref domain.StudyOccurrenceRef) error {
	s.relocated = append(s.relocated, ref)
	return nil
}

func reportSeed() (domain.StudyOccurrenceRef, domain.StudyMaterial, domain.StudyReport) {
	source := domain.StudyOccurrenceRef{BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, TokenOrdinal: 2}
	material := domain.StudyMaterial{ID: "material", BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal}
	report := domain.StudyReport{
		ID: "report", OwnerID: "owner", Kind: domain.StudyReportWrongWord,
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""), MaterialID: material.ID, Source: source,
	}
	return source, material, report
}

// located gives an occurrence the stable locator an Analysis update carries
// decisions across runs by.
func located(ref domain.StudyOccurrenceRef) domain.StudyOccurrenceRef {
	ref.UnitID, ref.StartOffset, ref.EndOffset = "unit-1", 40, 45
	return ref
}

// A report whose occurrence still resolves to its word stays open. A report of a
// word that never got Study progress still ends for what the evidence says, and
// there is nothing to withdraw or re-introduce.
func TestReconcileReportEndsANewWordsReportWithoutStudyProgress(t *testing.T) {
	t.Parallel()
	source, material, report := reportSeed()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		state   domain.StudyOccurrenceState
		valid   []domain.StudyOccurrenceRef
		wantEnd []domain.StudyReportEnd
	}{
		{name: "the occurrence still resolves", state: domain.StudyOccurrenceState{Present: true}, valid: []domain.StudyOccurrenceRef{source}},
		{name: "the learner corrected it", state: domain.StudyOccurrenceState{Present: true, Corrected: true}, wantEnd: []domain.StudyReportEnd{domain.StudyReportEndCorrected}},
		{name: "the occurrence is gone", wantEnd: []domain.StudyReportEnd{domain.StudyReportEndOccurrenceGone}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &reportStore{material: material, state: test.state, valid: test.valid, reports: []domain.StudyReport{report}}
			require.NoError(t, ReconcileReports(t.Context(), store, "owner", "de", now))
			assert.Equal(t, test.wantEnd, store.ended)
			assert.Empty(t, store.withdrawn, "a report with no progress has no word to withdraw")
			assert.Empty(t, store.superseded, "nor a material to re-introduce")
		})
	}
}

// A repaired report of a word with progress ends for its own reason and applies
// the evidence's action: an exclusion with no other occurrence withdraws the
// word, and a correction with another valid occurrence re-introduces it.
func TestReconcileReportWithdrawsOrReintroducesTheReportedWord(t *testing.T) {
	t.Parallel()
	source, material, report := reportSeed()
	report.ProgressID = "progress"
	other := source
	other.SentenceOrdinal = 9
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name          string
		state         domain.StudyOccurrenceState
		valid         []domain.StudyOccurrenceRef
		wantEnd       domain.StudyReportEnd
		wantWithdrawn []string
		wantSupersede []string
	}{
		{
			name: "excluded with no other occurrence", state: domain.StudyOccurrenceState{Present: true, Excluded: true},
			wantEnd: domain.StudyReportEndExcluded, wantWithdrawn: []string{"progress"},
		},
		{
			name: "corrected with another valid occurrence", state: domain.StudyOccurrenceState{Present: true, Corrected: true},
			valid: []domain.StudyOccurrenceRef{other}, wantEnd: domain.StudyReportEndCorrected, wantSupersede: []string{material.ID},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &reportStore{material: material, state: test.state, valid: test.valid, reports: []domain.StudyReport{report}}
			require.NoError(t, ReconcileReports(t.Context(), store, "owner", "de", now))
			assert.Equal(t, []domain.StudyReportEnd{test.wantEnd}, store.ended)
			assert.Equal(t, test.wantWithdrawn, store.withdrawn)
			assert.Equal(t, test.wantSupersede, store.superseded)
		})
	}
}

// An Analysis update that keeps the reported occurrence's identity leaves the
// report open and carries the held word's material to the new run.
func TestReconcileReportRelocatesTheHeldWordAfterAnAnalysisUpdate(t *testing.T) {
	t.Parallel()
	source, material, report := reportSeed()
	report.ProgressID = "progress"
	moved := located(source)
	moved.AnalysisRunID, moved.CorpusID, moved.SentenceOrdinal = "run-2", "corpus-2", 7
	store := &reportStore{
		material: material, state: domain.StudyOccurrenceState{Present: true},
		valid:   []domain.StudyOccurrenceRef{located(moved)},
		locate:  func(ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, bool) { return located(ref), true },
		reports: []domain.StudyReport{report},
	}
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	require.NoError(t, ReconcileReports(t.Context(), store, "owner", "de", now))
	assert.Empty(t, store.ended, "the occurrence still resolves, so the report stays open")
	assert.Equal(t, []domain.StudyOccurrenceRef{located(moved)}, store.relocated, "the held word's material follows the occurrence")
}
