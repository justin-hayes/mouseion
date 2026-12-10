package study

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeUnreadStore is the store surface keeping an unmet word's material needs.
type fakeUnreadStore struct {
	met           map[domain.LookupIdentity]domain.EncounterStats
	encountersErr error
	superseded    []string
	supersedeErr  error
}

func (s *fakeUnreadStore) IdentityEncounters(context.Context, string, []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	return s.met, s.encountersErr
}

func (s *fakeUnreadStore) SupersedeStudyMaterial(_ context.Context, _, materialID string) error {
	if s.supersedeErr != nil {
		return s.supersedeErr
	}
	s.superseded = append(s.superseded, materialID)
	return nil
}

// unreadItem is one current material of a German word or Idiom whose sentence
// lies outside Read text, with the occurrence its material names.
func unreadItem(item domain.StudyItem, own domain.EncounterOccurrenceKey) unreadMaterial {
	return unreadMaterial{
		material: domain.StudyMaterial{ID: "m1", StudyItem: item, State: domain.StudyMaterialReady},
		sentence: persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{
			BookID: own.BookID, UnitID: own.UnitID, StartOffset: own.Start, EndOffset: own.End,
		}},
	}
}

func TestKeepUnreadMaterialKeepsAnUnmetWordsMaterial(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	item := unreadItem(domain.WordItem("de", "haus", "NOUN", ""), own)
	store := &fakeUnreadStore{}

	kept, err := keepUnreadMaterial(context.Background(), store, "owner", []unreadMaterial{item})
	require.NoError(t, err)

	assert.True(t, kept["m1"], "a word with no Read-text sentence keeps its material")
	assert.Empty(t, store.superseded, "a kept word is not prepared again")
}

func TestKeepUnreadMaterialKeepsAWordMetAtItsOwnSentence(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	item := unreadItem(domain.WordItem("de", "haus", "NOUN", ""), own)
	met := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	store := &fakeUnreadStore{met: map[domain.LookupIdentity]domain.EncounterStats{
		encounterIdentityOf(item.material.StudyItem): {OccurrenceLast: map[domain.EncounterOccurrenceKey]time.Time{own: met}},
	}}

	kept, err := keepUnreadMaterial(context.Background(), store, "owner", []unreadMaterial{item})
	require.NoError(t, err)

	assert.True(t, kept["m1"], "the sentence the learner met is the one decision 7 prefers")
	assert.Empty(t, store.superseded, "a kept word is not prepared again")
}

func TestKeepUnreadMaterialPreparesAWordMetElsewhereAgain(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	other := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 200, End: 204}
	item := unreadItem(domain.WordItem("de", "haus", "NOUN", ""), own)
	met := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	store := &fakeUnreadStore{met: map[domain.LookupIdentity]domain.EncounterStats{
		encounterIdentityOf(item.material.StudyItem): {OccurrenceLast: map[domain.EncounterOccurrenceKey]time.Time{other: met}},
	}}

	kept, err := keepUnreadMaterial(context.Background(), store, "owner", []unreadMaterial{item})
	require.NoError(t, err)

	assert.False(t, kept["m1"])
	assert.Equal(t, []string{"m1"}, store.superseded, "the word is prepared again from the sentence it was met in")
}

func TestKeepUnreadMaterialPreparesAnIdiomAgain(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	item := unreadItem(domain.IdiomItem("de", "mit dem haus"), own)
	store := &fakeUnreadStore{}

	kept, err := keepUnreadMaterial(context.Background(), store, "owner", []unreadMaterial{item})
	require.NoError(t, err)

	assert.False(t, kept["m1"], "priming never prepares an Idiom, so its material keeps its rule")
	assert.Equal(t, []string{"m1"}, store.superseded)
}

func TestKeepUnreadMaterialLeavesAMaterialReplacedMeanwhile(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	item := unreadItem(domain.WordItem("de", "haus", "NOUN", ""), own)
	store := &fakeUnreadStore{
		met:          metElsewhere(item.material.StudyItem),
		supersedeErr: domain.ErrNotFound,
	}

	kept, err := keepUnreadMaterial(context.Background(), store, "owner", []unreadMaterial{item})
	require.NoError(t, err)

	assert.False(t, kept["m1"])
}

func TestKeepUnreadMaterialReportsAFailedReadOrWrite(t *testing.T) {
	own := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 100, End: 104}
	item := unreadItem(domain.WordItem("de", "haus", "NOUN", ""), own)

	_, err := keepUnreadMaterial(context.Background(), &fakeUnreadStore{encountersErr: errors.New("database down")}, "owner", []unreadMaterial{item})
	require.Error(t, err, "planning fails so River retries")

	_, err = keepUnreadMaterial(context.Background(), &fakeUnreadStore{met: metElsewhere(item.material.StudyItem), supersedeErr: errors.New("database down")}, "owner", []unreadMaterial{item})
	require.Error(t, err, "planning fails so River retries")
}

// metElsewhere is what the learner's reading gave a word it met at another
// sentence than its material's.
func metElsewhere(item domain.StudyItem) map[domain.LookupIdentity]domain.EncounterStats {
	other := domain.EncounterOccurrenceKey{BookID: "book", UnitID: "unit", Start: 200, End: 204}
	return map[domain.LookupIdentity]domain.EncounterStats{
		encounterIdentityOf(item): {OccurrenceLast: map[domain.EncounterOccurrenceKey]time.Time{other: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)}},
	}
}
