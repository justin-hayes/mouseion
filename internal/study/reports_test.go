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

var errReviewWordStore = errors.New("store failed")

// reviewWordStore is what the correction check reads, over fixed answers. It
// embeds the interface, so a read the test does not configure panics instead of
// returning a zero value.
type reviewWordStore struct {
	CorrectionStore
	material domain.StudyMaterial
	// materialErr, locatorErr, findErr, currentErr and listErr fail their reads;
	// writeErr fails every write.
	materialErr, locatorErr, findErr, currentErr, listErr, writeErr error
	locator                                                         domain.StudyOccurrenceRef
	valid                                                           []domain.StudyOccurrenceRef
	all                                                             []domain.StudyOccurrenceRef
	current                                                         []domain.StudyMaterial

	superseded []string
	withdrawn  []bool
	relocated  []domain.StudyOccurrenceRef
}

func (s *reviewWordStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, s.materialErr
}

func (s *reviewWordStore) StudyOccurrenceLocator(context.Context, string, domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	return s.locator, s.locatorErr
}

func (s *reviewWordStore) FindStudyOccurrences(context.Context, string, domain.StudyItem, domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	return s.valid, s.findErr
}

func (s *reviewWordStore) ListStudyOccurrences(context.Context, string, domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	return s.all, s.listErr
}

func (s *reviewWordStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.current, s.currentErr
}

func (s *reviewWordStore) SupersedeStudyMaterial(_ context.Context, _, materialID string) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.superseded = append(s.superseded, materialID)
	return nil
}

func (s *reviewWordStore) SetStudyWordWithdrawn(_ context.Context, _, _ string, withdrawn bool, _ time.Time) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.withdrawn = append(s.withdrawn, withdrawn)
	return nil
}

func (s *reviewWordStore) RelocateStudyMaterial(_ context.Context, _, _ string, ref domain.StudyOccurrenceRef) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.relocated = append(s.relocated, ref)
	return nil
}

var (
	// reviewWordSource is the occurrence the word's material was introduced in,
	// with the locator an Analysis update carries it across runs by.
	reviewWordSource = domain.StudyOccurrenceRef{
		BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 4, TokenOrdinal: 2,
		UnitID: "u", StartOffset: 40, EndOffset: 44,
	}
	// reviewWordMoved is the same token in a new analysis run.
	reviewWordMoved = domain.StudyOccurrenceRef{
		BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 7, TokenOrdinal: 0,
		UnitID: "u", StartOffset: 40, EndOffset: 44,
	}
	// reviewWordOther is another occurrence of the same word.
	reviewWordOther = domain.StudyOccurrenceRef{
		BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 9, TokenOrdinal: 1,
		UnitID: "u", StartOffset: 90, EndOffset: 94,
	}
)

// reviewWordMaterial is the word's current material, introduced in the source
// occurrence.
func reviewWordMaterial() domain.StudyMaterial {
	return domain.StudyMaterial{
		ID: "m1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), State: domain.StudyMaterialReady,
		BookID: reviewWordSource.BookID, AnalysisRunID: reviewWordSource.AnalysisRunID,
		CorpusID: reviewWordSource.CorpusID, SentenceOrdinal: reviewWordSource.SentenceOrdinal,
		TokenOrdinal: reviewWordSource.TokenOrdinal, Sentence: "Das Haus steht.",
	}
}

// reviewWordProgress is the word's progress, introduced in that material.
func reviewWordProgress() domain.StudyProgress {
	return domain.StudyProgress{ID: "p1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), MaterialID: "m1"}
}

func TestReviewWordAppliesWhatTheEvidenceRequires(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

	t.Run("an occurrence that still resolves leaves the word alone", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordSource}}
		changed, err := ReviewWord(t.Context(), store, "owner", reviewWordProgress(), now)
		require.NoError(t, err)
		require.False(t, changed)
		assert.Empty(t, store.superseded)
		assert.Empty(t, store.withdrawn)
		assert.Empty(t, store.relocated)
	})

	t.Run("the same token re-published unchanged moves the material to the new run", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordMoved}}
		changed, err := ReviewWord(t.Context(), store, "owner", reviewWordProgress(), now)
		require.NoError(t, err)
		require.False(t, changed, "a relocation changes no progress")
		assert.Equal(t, []domain.StudyOccurrenceRef{reviewWordMoved}, store.relocated, "the material names the new run")
		assert.Empty(t, store.superseded)
		assert.Empty(t, store.withdrawn)
	})

	t.Run("a corrected-away occurrence with another valid one is re-introduced", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordOther}}
		changed, err := ReviewWord(t.Context(), store, "owner", reviewWordProgress(), now)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, []string{"m1"}, store.superseded, "the material is replaced")
		assert.Empty(t, store.withdrawn)
	})

	t.Run("no valid occurrence withdraws the word and keeps its progress", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource}
		changed, err := ReviewWord(t.Context(), store, "owner", reviewWordProgress(), now)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, []bool{true}, store.withdrawn)
		assert.Empty(t, store.superseded)
	})

	t.Run("an unlocated source is matched by its key", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{material: reviewWordMaterial(), locatorErr: domain.ErrNotFound, valid: []domain.StudyOccurrenceRef{reviewWordSource}}
		changed, err := ReviewWord(t.Context(), store, "owner", reviewWordProgress(), now)
		require.NoError(t, err)
		require.False(t, changed, "the source occurrence still resolves")
		assert.Empty(t, store.relocated, "an already-current occurrence is not relocated")
	})

	t.Run("a withdrawn word returns when its occurrence resolves again", func(t *testing.T) {
		t.Parallel()
		word := reviewWordProgress()
		word.Withdrawn = true
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordSource}}
		changed, err := ReviewWord(t.Context(), store, "owner", word, now)
		require.NoError(t, err)
		require.False(t, changed, "returning changes no material")
		assert.Equal(t, []bool{false}, store.withdrawn)
		assert.Empty(t, store.superseded)
	})

	t.Run("a withdrawn word whose evidence reappears elsewhere returns and is re-introduced", func(t *testing.T) {
		t.Parallel()
		word := reviewWordProgress()
		word.Withdrawn = true
		store := &reviewWordStore{
			material: reviewWordMaterial(), locator: reviewWordSource, all: []domain.StudyOccurrenceRef{reviewWordOther},
			current: []domain.StudyMaterial{{ID: "m2", StudyItem: word.StudyItem, State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: domain.StudyEvidenceFingerprint(nil)}},
		}
		changed, err := ReviewWord(t.Context(), store, "owner", word, now)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, []bool{false}, store.withdrawn, "the word returns")
		assert.Equal(t, []string{"m2"}, store.superseded, "the failed replacement is replaced")
	})

	t.Run("a withdrawn word whose material is gone returns and waits for new material", func(t *testing.T) {
		t.Parallel()
		word := reviewWordProgress()
		word.Withdrawn = true
		store := &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordOther}}
		changed, err := ReviewWord(t.Context(), store, "owner", word, now)
		require.NoError(t, err)
		require.True(t, changed)
		assert.Equal(t, []bool{false}, store.withdrawn, "the word returns")
		assert.Empty(t, store.superseded, "it has no material to replace")
	})

	t.Run("a withdrawn word is not retried on the evidence that failed", func(t *testing.T) {
		t.Parallel()
		word := reviewWordProgress()
		word.Withdrawn = true
		failed := []domain.StudyOccurrenceRef{reviewWordOther}
		store := &reviewWordStore{
			material: reviewWordMaterial(), locator: reviewWordSource, all: failed,
			current: []domain.StudyMaterial{{ID: "m2", StudyItem: word.StudyItem, State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: domain.StudyEvidenceFingerprint(failed)}},
		}
		changed, err := ReviewWord(t.Context(), store, "owner", word, now)
		require.NoError(t, err)
		require.False(t, changed, "the same evidence starts nothing")
		assert.Empty(t, store.withdrawn)
		assert.Empty(t, store.superseded)
	})

	t.Run("an Idiom is left to the Idiom review", func(t *testing.T) {
		t.Parallel()
		store := &reviewWordStore{}
		word := domain.StudyProgress{ID: "i1", StudyItem: domain.IdiomItem("de", "mit dem haus"), MaterialID: "m1"}
		changed, err := ReviewWord(t.Context(), store, "owner", word, now)
		require.NoError(t, err)
		require.False(t, changed)
	})
}

func TestReviewWordReturnsAStoreFailure(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	withdrawn := reviewWordProgress()
	withdrawn.Withdrawn = true

	tests := []struct {
		name  string
		word  domain.StudyProgress
		store *reviewWordStore
	}{
		{"the material cannot be read", reviewWordProgress(), &reviewWordStore{materialErr: errReviewWordStore}},
		{"the locator cannot be read", reviewWordProgress(), &reviewWordStore{material: reviewWordMaterial(), locatorErr: errReviewWordStore}},
		{"the occurrences cannot be found", reviewWordProgress(), &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, findErr: errReviewWordStore}},
		{"a withdrawn word's current material cannot be read", withdrawn, &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, currentErr: errReviewWordStore}},
		{"a withdrawn word's occurrences cannot be listed", withdrawn, &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, listErr: errReviewWordStore, current: []domain.StudyMaterial{{ID: "m2", StudyItem: withdrawn.StudyItem, State: domain.StudyMaterialUnpreparable}}}},
		{"a returning word cannot be released", withdrawn, &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordSource}, writeErr: errReviewWordStore}},
		{"a returning word cannot be released before its re-introduction", withdrawn, &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordOther}, writeErr: errReviewWordStore}},
		{"withdrawing the word fails", reviewWordProgress(), &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, writeErr: errReviewWordStore}},
		{"relocating the material fails", reviewWordProgress(), &reviewWordStore{material: reviewWordMaterial(), locator: reviewWordSource, valid: []domain.StudyOccurrenceRef{reviewWordMoved}, writeErr: errReviewWordStore}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := ReviewWord(t.Context(), test.store, "owner", test.word, now)
			require.ErrorIs(t, err, errReviewWordStore)
		})
	}
}
