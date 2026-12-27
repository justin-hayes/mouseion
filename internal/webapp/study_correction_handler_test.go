package webapp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

var errCorrectionNoticeStore = errors.New("store failed")

// correctionNoticeStore answers the correction check's occurrence read over
// fixed rows. It embeds the Study store, so an unconfigured read panics.
type correctionNoticeStore struct {
	occurrences map[domain.StudyItem][]domain.StudyOccurrenceRef
	err         error
}

func (s *correctionNoticeStore) FindStudyOccurrences(_ context.Context, _ string, identity domain.StudyItem, _ domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.occurrences[identity], nil
}

func reviewableWord(identity domain.StudyItem) domain.StudyProgress {
	return domain.StudyProgress{
		ID: "p1", StudyItem: identity, MaterialID: "m1",
		Memory: domain.StudyMemory{State: domain.StudyStateReview, Due: time.Date(2026, 11, 25, 21, 0, 0, 0, time.UTC), LastReview: time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)},
	}
}

func TestStudyCountAwaitingMaterialNamesAwaitingWords(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	weg := domain.WordItem("de", "weg", "NOUN", "")
	correction := reviewableWord(haus)
	correction.Withdrawn = true

	tests := []struct {
		name        string
		word        domain.StudyProgress
		wantFirst   int
		wantReintro int
	}{
		{
			name: "a withdrawn word with no occurrence left",
			word: correction,
		},
		{
			name: "a withdrawn word whose occurrences remain waits for a usable sentence",
			word: correction,
		},
		{
			name: "a word withdrawn for having no suitable context says so",
			word: func() domain.StudyProgress {
				word := correction
				word.WithdrawnReason = domain.StudyWithdrawnNoSuitableContext
				return word
			}(),
		},
		{
			name: "a word waiting for its re-introduced material",
			word: func() domain.StudyProgress {
				word := reviewableWord(weg)
				word.Reintroducing = true
				return word
			}(),
			wantReintro: 1,
		},
		{
			name: "a migrated word waiting for its first material",
			word: func() domain.StudyProgress {
				word := reviewableWord(weg)
				word.Reintroducing, word.AwaitingFirstMaterial = true, true
				return word
			}(),
			wantFirst: 1,
		},
		{
			name: "an ordinary word is no correction notice",
			word: reviewableWord(weg),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{}
			firstMaterial, reintroducing := h.countAwaitingMaterial([]domain.StudyProgress{test.word}, now)
			require.Equal(t, test.wantFirst, firstMaterial)
			require.Equal(t, test.wantReintro, reintroducing)
		})
	}
}

func TestStudyListWithdrawnWordsNamesEachWordsState(t *testing.T) {
	t.Parallel()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	weg := domain.WordItem("de", "weg", "NOUN", "")
	correction := reviewableWord(haus)
	correction.Withdrawn = true

	tests := []struct {
		name     string
		word     domain.StudyProgress
		occurred []domain.StudyOccurrenceRef
		want     studyWithdrawnWords
	}{
		{
			name: "a withdrawn word with no occurrence left",
			word: correction,
			want: studyWithdrawnWords{Withdrawn: []string{"Haus"}},
		},
		{
			name:     "a withdrawn word whose occurrences remain waits for a usable sentence",
			word:     correction,
			occurred: []domain.StudyOccurrenceRef{{BookID: "b", AnalysisRunID: "r", CorpusID: "c", SentenceOrdinal: 1, TokenOrdinal: 0}},
			want:     studyWithdrawnWords{WaitingForSentence: []string{"Haus"}},
		},
		{
			name: "a word withdrawn for having no suitable context says so",
			word: func() domain.StudyProgress {
				word := correction
				word.WithdrawnReason = domain.StudyWithdrawnNoSuitableContext
				return word
			}(),
			want: studyWithdrawnWords{NoSuitableContext: []string{"Haus"}},
		},
		{
			name: "a word waiting for its re-introduced material",
			word: func() domain.StudyProgress {
				word := reviewableWord(weg)
				word.Reintroducing = true
				return word
			}(),
		},
		{
			name: "a migrated word waiting for its first material",
			word: func() domain.StudyProgress {
				word := reviewableWord(weg)
				word.Reintroducing, word.AwaitingFirstMaterial = true, true
				return word
			}(),
		},
		{
			name: "an ordinary word is no correction notice",
			word: reviewableWord(weg),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &correctionNoticeStore{occurrences: map[domain.StudyItem][]domain.StudyOccurrenceRef{test.word.StudyItem: test.occurred}}
			h := &Handler{}
			got, err := h.listWithdrawnWords(t.Context(), store, "owner", "de", []domain.StudyProgress{test.word})
			require.NoError(t, err)
			require.Equal(t, test.want.Withdrawn, got.Withdrawn)
			require.Equal(t, test.want.WaitingForSentence, got.WaitingForSentence)
			require.Equal(t, test.want.NoSuitableContext, got.NoSuitableContext)
		})
	}
}

func TestStudyListWithdrawnWordsReturnsAFailedOccurrenceRead(t *testing.T) {
	t.Parallel()
	word := reviewableWord(domain.WordItem("de", "haus", "NOUN", ""))
	word.Withdrawn = true
	store := &correctionNoticeStore{err: errCorrectionNoticeStore}
	h := &Handler{}
	_, err := h.listWithdrawnWords(t.Context(), store, "owner", "de", []domain.StudyProgress{word})
	require.ErrorIs(t, err, errCorrectionNoticeStore)
}

func TestStudyCardNoteShowsAChangedMeaningUntilItIsAnswered(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	review := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(-time.Hour), LastReview: now.Add(-48 * time.Hour)}
	card := func(progress domain.StudyProgress) studyCardView {
		return *newStudyCardView("de", domain.StudyCard{
			Progress: progress,
			Material: domain.StudyMaterial{Sentence: "Das Haus steht.", TargetWord: "Haus"},
		}, true)
	}

	changed := domain.StudyProgress{Memory: review, MeaningRefreshedAt: now.Add(-time.Minute)}
	t.Run("a refreshed meaning is noted on the next card", func(t *testing.T) {
		require.True(t, card(changed).MeaningChanged)
	})
	t.Run("answering clears the note", func(t *testing.T) {
		answered := changed
		answered.Memory.LastReview = now.Add(-time.Minute)
		require.False(t, card(answered).MeaningChanged)
	})
	t.Run("a correction outranks the note", func(t *testing.T) {
		corrected := changed
		corrected.CorrectedAt = now.Add(-30 * time.Second)
		require.False(t, card(corrected).MeaningChanged)
		require.True(t, card(corrected).Corrected)
	})
}
