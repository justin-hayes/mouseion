package webapp

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errProductionEligibilityRead = errors.New("database down")

// productionEligibilityTableStore is the embedded seam's frequency table read
// for productionEligibilityCountingStore; its other reads are left to the nil
// interface so an unexpected read panics.
type productionEligibilityTableStore struct {
	studyProductionEligibilityStore
	table domain.StudyFrequencyTable
}

func (s productionEligibilityTableStore) StudyFrequencyTable(string) domain.StudyFrequencyTable {
	return s.table
}

// productionEligibilityCountingStore answers the Study rules Production
// eligibility reads and counts the two that can fail. The frequency table read
// returns no error.
type productionEligibilityCountingStore struct {
	studyProductionEligibilityStore
	choices      map[domain.StudyItem]domain.StudyProductionChoice
	forms        map[domain.StudyItem][]string
	choicesErr   error
	formsErr     error
	choicesCalls int
	formsCalls   int
}

func newProductionEligibilityCountingStore(table domain.StudyFrequencyTable) *productionEligibilityCountingStore {
	return &productionEligibilityCountingStore{
		studyProductionEligibilityStore: productionEligibilityTableStore{table: table},
	}
}

func (s *productionEligibilityCountingStore) ListStudyProductionChoices(context.Context, string, string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	s.choicesCalls++
	if s.choicesErr != nil {
		return nil, s.choicesErr
	}
	return s.choices, nil
}

func (s *productionEligibilityCountingStore) ListStudyFrequencyForms(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	s.formsCalls++
	if s.formsErr != nil {
		return nil, s.formsErr
	}
	return s.forms, nil
}

// TestStudyProductionEligibilityWrapperUsesSharedRequestReads proves the
// web app's wrapper routes the Study rules eligibility reads through the
// handler's shared helpers, so one request reads Production choices and the
// word's Corpus forms once each. It also proves studyWordPractisesProduction's
// state check needs no read, and that a failed choices or forms read is
// returned.
func TestStudyProductionEligibilityWrapperUsesSharedRequestReads(t *testing.T) {
	t.Parallel()
	identity := domain.WordItem("de", "haus", domain.UPOS("NOUN"), "")
	mature := domain.StudyProgress{
		ID: "progress", OwnerID: "owner", StudyItem: identity,
		Memory: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays},
	}
	notMature := mature
	notMature.Memory.ScheduledDays = domain.MatureDays - 1

	t.Run("one request reads Production choices and Corpus forms once", func(t *testing.T) {
		t.Parallel()
		store := newProductionEligibilityCountingStore(domain.StudyFrequencyTable{"haus": 4.2})
		h := &Handler{}
		ctx := withStudyProductionChoicesRead(withStudyFormsRead(t.Context(), "owner", "de"), "owner", "de")
		for range 2 {
			practises, err := h.studyWordPractisesProduction(ctx, store, "owner", "de", mature)
			require.NoError(t, err)
			assert.True(t, practises)
		}
		assert.Equal(t, 1, store.choicesCalls, "the request reads Production choices once")
		assert.Equal(t, 1, store.formsCalls, "the request reads the word's Corpus forms once")
	})
	t.Run("a state-ineligible word reads no choices or forms", func(t *testing.T) {
		t.Parallel()
		store := newProductionEligibilityCountingStore(nil)
		store.choicesErr, store.formsErr = errProductionEligibilityRead, errProductionEligibilityRead
		h := &Handler{}
		practises, err := h.studyWordPractisesProduction(t.Context(), store, "owner", "de", notMature)
		require.NoError(t, err)
		assert.False(t, practises)
		assert.Zero(t, store.choicesCalls)
		assert.Zero(t, store.formsCalls)
	})
	t.Run("a language with no frequency table reads no forms", func(t *testing.T) {
		t.Parallel()
		store := newProductionEligibilityCountingStore(nil)
		store.formsErr = errProductionEligibilityRead
		h := &Handler{}
		practises, err := h.studyWordPractisesProduction(t.Context(), store, "owner", "de", mature)
		require.NoError(t, err)
		assert.False(t, practises)
		assert.Equal(t, 1, store.choicesCalls)
		assert.Zero(t, store.formsCalls)
	})
	t.Run("a choices read failure is returned", func(t *testing.T) {
		t.Parallel()
		store := newProductionEligibilityCountingStore(domain.StudyFrequencyTable{"haus": 4.2})
		store.choicesErr = errProductionEligibilityRead
		h := &Handler{}
		_, err := h.studyWordPractisesProduction(t.Context(), store, "owner", "de", mature)
		require.ErrorIs(t, err, errProductionEligibilityRead)
		assert.Zero(t, store.formsCalls)
	})
	t.Run("a forms read failure is returned", func(t *testing.T) {
		t.Parallel()
		store := newProductionEligibilityCountingStore(domain.StudyFrequencyTable{"haus": 4.2})
		store.formsErr = errProductionEligibilityRead
		h := &Handler{}
		_, err := h.studyWordPractisesProduction(t.Context(), store, "owner", "de", mature)
		require.ErrorIs(t, err, errProductionEligibilityRead)
		assert.Equal(t, 1, store.choicesCalls)
		assert.Equal(t, 1, store.formsCalls)
	})
}
