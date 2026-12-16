package webapp

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countingFormsStudy records every Study frequency forms read, and fails them
// while err is set.
type countingFormsStudy struct {
	studyFrequencyFormsStore
	mu    sync.Mutex
	reads [][]domain.StudyItem
	err   error
}

func (s *countingFormsStudy) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	s.mu.Lock()
	s.reads = append(s.reads, identities)
	err := s.err
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return s.studyFrequencyFormsStore.ListStudyFrequencyForms(ctx, owner, language, identities)
}

// timesRead is how often each identity's forms were read.
func (s *countingFormsStudy) timesRead() map[domain.StudyItem]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	times := map[domain.StudyItem]int{}
	for _, read := range s.reads {
		for _, identity := range read {
			times[identity]++
		}
	}
	return times
}

func TestStudyFrequencyFormsReadsEachWordOnceWhenShared(t *testing.T) {
	t.Parallel()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	katze := domain.WordItem("de", "katze", "NOUN", "")
	newHandler := func() (*Handler, *countingFormsStudy) {
		store := &countingFormsStudy{studyFrequencyFormsStore: fixtures.NewStore()}
		return &Handler{}, store
	}

	t.Run("a shared read asks the store only for words it has not read", func(t *testing.T) {
		t.Parallel()
		h, store := newHandler()
		ctx := withStudyFormsRead(t.Context(), fixtures.OwnerID, "de")

		first, err := h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{haus, hund})
		require.NoError(t, err)
		second, err := h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{hund, katze})
		require.NoError(t, err)

		require.Equal(t, [][]domain.StudyItem{{haus, hund}, {katze}}, store.reads)
		direct, err := store.studyFrequencyFormsStore.ListStudyFrequencyForms(t.Context(), fixtures.OwnerID, "de", []domain.StudyItem{haus, hund, katze})
		require.NoError(t, err)
		assert.Equal(t, direct[hund], second[hund], "a word read before keeps its forms")
		assert.Equal(t, direct[haus], first[haus])
		assert.NotContains(t, second, haus, "only the words asked for are returned")
	})
	t.Run("without a shared read every call reads", func(t *testing.T) {
		t.Parallel()
		h, store := newHandler()

		for range 2 {
			_, err := h.studyFrequencyForms(t.Context(), store, fixtures.OwnerID, "de", []domain.StudyItem{haus})
			require.NoError(t, err)
		}

		assert.Equal(t, 2, store.timesRead()[haus])
	})
	t.Run("a shared read for another learner or language is not used", func(t *testing.T) {
		t.Parallel()
		h, store := newHandler()

		for _, ctx := range []context.Context{
			withStudyFormsRead(t.Context(), "another-owner", "de"),
			withStudyFormsRead(t.Context(), fixtures.OwnerID, "it"),
		} {
			_, err := h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{haus})
			require.NoError(t, err)
			_, err = h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{haus})
			require.NoError(t, err)
		}

		assert.Equal(t, 4, store.timesRead()[haus])
	})
	t.Run("a failed read is returned and not remembered", func(t *testing.T) {
		t.Parallel()
		h, store := newHandler()
		ctx := withStudyFormsRead(t.Context(), fixtures.OwnerID, "de")
		store.err = errors.New("database down")

		_, err := h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{haus})
		require.EqualError(t, err, "database down")
		store.err = nil
		_, err = h.studyFrequencyForms(ctx, store, fixtures.OwnerID, "de", []domain.StudyItem{haus})
		require.NoError(t, err)

		assert.Equal(t, 2, store.timesRead()[haus], "the word is read again after the failure")
	})
}

// countingFormsPage is the working fixture store a page render reads, counting
// its frequency forms through countingFormsStudy: a full page still needs every
// Study read, though the frequency forms helpers take only their seam.
type countingFormsPage struct {
	*fixtures.Store
	forms *countingFormsStudy
}

func (s countingFormsPage) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return s.forms.ListStudyFrequencyForms(ctx, owner, language, identities)
}

// The Study page applies the frequency floor to its counts and to its batch
// offer; on a large library each read walks the words' Corpus forms, so the
// page reads each word's forms once (TestStudyBatchWorkOnTheScaleLibrary).
func TestStudyPageReadsEachWordsFrequencyFormsOnce(t *testing.T) {
	t.Parallel()
	inner := fixtures.NewStore().WithStudyFrequencies(func(string) domain.StudyFrequencyTable {
		return domain.StudyFrequencyTable{"fixture-waiting-0": 5.0, "fixture-waiting-1": 4.8}
	})
	require.NoError(t, inner.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 2))
	store := &countingFormsStudy{studyFrequencyFormsStore: inner}
	h, cookies, _, _ := fixtureSessionWithStore(t, inner, func(s *Services) {
		s.Store.Study = countingFormsPage{Store: inner, forms: store}
	})

	response := getAs(t, h, "/de/study/details", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	times := store.timesRead()
	require.NotEmpty(t, times, "the page applies the floor to some word")
	for identity, n := range times {
		assert.Equal(t, 1, n, "the page reads the forms of %s once", identity.CanonicalLemma)
	}
}
