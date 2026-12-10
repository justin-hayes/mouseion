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

	ended      []domain.StudyReportEnd
	withdrawn  []string
	superseded []string
}

func (s *reportStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, nil
}

func (s *reportStore) StudyOccurrenceLocator(context.Context, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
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

func (s *reportStore) RelocateStudyMaterial(context.Context, string, string, domain.StudyOccurrenceRef) error {
	return nil
}

// A report whose occurrence still resolves to its word stays open. A report of a
// word that never got Study progress still ends for what the evidence says, and
// there is nothing to withdraw or re-introduce.
func TestReconcileReportEndsANewWordsReportWithoutStudyProgress(t *testing.T) {
	t.Parallel()
	source := domain.StudyOccurrenceRef{BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 1, TokenOrdinal: 2}
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	report := domain.StudyReport{
		ID: "report", OwnerID: "owner", Kind: domain.StudyReportWrongWord,
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""), MaterialID: "material", Source: source,
	}
	material := domain.StudyMaterial{ID: "material", BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal}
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
