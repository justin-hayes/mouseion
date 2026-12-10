package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reviewWordStore is the evidence ReviewWord reads, and the changes it applies.
type reviewWordStore struct {
	material    domain.StudyMaterial
	materialErr error
	located     domain.StudyOccurrenceRef
	locateErr   error
	valid       []domain.StudyOccurrenceRef
	findErr     error
	all         []domain.StudyOccurrenceRef
	allErr      error
	current     []domain.StudyMaterial
	currentErr  error
	superseded  []string
	withdrawn   []bool
	relocated   []domain.StudyOccurrenceRef
}

func (s *reviewWordStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, s.materialErr
}

func (s *reviewWordStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.current, s.currentErr
}

func (s *reviewWordStore) StudyOccurrenceLocator(context.Context, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	return s.located, s.locateErr
}

func (s *reviewWordStore) FindStudyOccurrences(context.Context, string, domain.StudyItem, domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	return s.valid, s.findErr
}

func (s *reviewWordStore) ListStudyOccurrences(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return s.all, s.allErr
}

func (s *reviewWordStore) SupersedeStudyMaterial(_ context.Context, _, materialID string) error {
	s.superseded = append(s.superseded, materialID)
	return nil
}

func (s *reviewWordStore) SetStudyWordWithdrawn(_ context.Context, _, _ string, withdrawn bool, _ time.Time) error {
	s.withdrawn = append(s.withdrawn, withdrawn)
	return nil
}

func (s *reviewWordStore) RelocateStudyMaterial(_ context.Context, _, _ string, ref domain.StudyOccurrenceRef) error {
	s.relocated = append(s.relocated, ref)
	return nil
}

// ReviewWord applies what current evidence requires of a word: a word whose
// occurrence is gone is re-introduced or withdrawn, a relocated one keeps its
// material, and a withdrawn word returns when evidence reappears.
func TestReviewWordAppliesTheWordsEvidence(t *testing.T) {
	t.Parallel()
	source := domain.StudyOccurrenceRef{BookID: "book", AnalysisRunID: "run-1", CorpusID: "corpus-1", SentenceOrdinal: 4, TokenOrdinal: 2}
	located := source
	located.AnalysisRunID, located.CorpusID = "run-2", "corpus-2"
	located.UnitID, located.StartOffset, located.EndOffset = "unit", 10, 15
	other := source
	other.SentenceOrdinal = 5
	further := located
	further.AnalysisRunID, further.CorpusID = "run-3", "corpus-3"

	base := func() *reviewWordStore {
		return &reviewWordStore{
			material: domain.StudyMaterial{ID: "material-1", StudyItem: domain.WordItem("de", "haus", "NOUN", "")},
			located:  source,
			valid:    []domain.StudyOccurrenceRef{source},
		}
	}
	word := func(withdrawn bool) domain.StudyProgress {
		return domain.StudyProgress{ID: "progress-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), MaterialID: "material-1", Withdrawn: withdrawn}
	}

	t.Run("an occurrence that still resolves needs nothing", func(t *testing.T) {
		t.Parallel()
		store := base()
		changed, err := ReviewWord(t.Context(), store, "owner", word(false), time.Now())
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Empty(t, store.withdrawn)
		assert.Empty(t, store.superseded)
	})
	t.Run("a word is withdrawn when no occurrence resolves", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locateErr, store.valid = domain.ErrNotFound, nil
		changed, err := ReviewWord(t.Context(), store, "owner", word(false), time.Now())
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, []bool{true}, store.withdrawn)
	})
	t.Run("a word is re-introduced when its occurrence moved", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locateErr, store.valid = domain.ErrNotFound, []domain.StudyOccurrenceRef{other}
		changed, err := ReviewWord(t.Context(), store, "owner", word(false), time.Now())
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, []string{"material-1"}, store.superseded)
	})
	t.Run("a relocated occurrence keeps its material", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.located, store.valid = located, []domain.StudyOccurrenceRef{further}
		changed, err := ReviewWord(t.Context(), store, "owner", word(false), time.Now())
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Equal(t, []domain.StudyOccurrenceRef{further}, store.relocated)
		assert.Empty(t, store.superseded)
	})
	t.Run("a withdrawn word returns when its sentence resolves again", func(t *testing.T) {
		t.Parallel()
		store := base()
		changed, err := ReviewWord(t.Context(), store, "owner", word(true), time.Now())
		require.NoError(t, err)
		assert.False(t, changed, "the word keeps its material")
		assert.Equal(t, []bool{false}, store.withdrawn)
		assert.Empty(t, store.superseded)
	})
	t.Run("a withdrawn word is re-introduced from other evidence", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locateErr, store.valid = domain.ErrNotFound, []domain.StudyOccurrenceRef{other}
		store.current = []domain.StudyMaterial{{ID: "material-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), State: domain.StudyMaterialReady}}
		changed, err := ReviewWord(t.Context(), store, "owner", word(true), time.Now())
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, []bool{false}, store.withdrawn)
		assert.Equal(t, []string{"material-1"}, store.superseded)
	})
	t.Run("a withdrawn word stays on the evidence that failed", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locateErr, store.all = domain.ErrNotFound, []domain.StudyOccurrenceRef{other}
		store.current = []domain.StudyMaterial{{
			ID: "material-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
			State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: domain.StudyEvidenceFingerprint(store.all),
		}}
		changed, err := ReviewWord(t.Context(), store, "owner", word(true), time.Now())
		require.NoError(t, err)
		assert.False(t, changed)
		assert.Empty(t, store.withdrawn)
		assert.Empty(t, store.superseded)
	})
	t.Run("a withdrawn word returns when the failed evidence changed", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locateErr, store.all = domain.ErrNotFound, []domain.StudyOccurrenceRef{other, further}
		store.current = []domain.StudyMaterial{{
			ID: "material-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
			State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{other}),
		}}
		changed, err := ReviewWord(t.Context(), store, "owner", word(true), time.Now())
		require.NoError(t, err)
		assert.True(t, changed)
		assert.Equal(t, []bool{false}, store.withdrawn)
		assert.Equal(t, []string{"material-1"}, store.superseded)
	})
	t.Run("a failed read is returned", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.materialErr = errors.New("database unavailable")
		_, err := ReviewWord(t.Context(), store, "owner", word(false), time.Now())
		require.Error(t, err)
	})
}
