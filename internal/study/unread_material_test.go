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

// unreadCandidate is one current material with the occurrence the current
// analysis holds for it: outside Read text when bookStart is beyond readText's
// range, unlocated when it is empty.
func unreadCandidate(id string, item domain.StudyItem, bookStart int64) (domain.StudyMaterial, persistence.StudyMaterialSentence) {
	sentence := persistence.StudyMaterialSentence{CurrentBookStartOffset: bookStart}
	if bookStart != 0 {
		sentence.Current = domain.StudyOccurrenceRef{
			BookID: "book", UnitID: "unit", StartOffset: bookStart, EndOffset: bookStart + 4,
		}
	}
	return domain.StudyMaterial{ID: id, StudyItem: item, State: domain.StudyMaterialReady}, sentence
}

// outsideReadText is a Book whose Read text ends before offset 100.
var outsideReadText = readText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: 100}}}}

func TestUnreadMaterialsSelectsOnlyUnmetWordsOutsideReadText(t *testing.T) {
	studied := domain.WordItem("de", "studied", "NOUN", "")
	outside := domain.WordItem("de", "outside", "NOUN", "")
	read := domain.WordItem("de", "read", "NOUN", "")
	unlocated := domain.WordItem("de", "unlocated", "NOUN", "")
	idiom := domain.IdiomItem("de", "mit dem haus")

	material := make([]domain.StudyMaterial, 0)
	sentences := make(map[string]persistence.StudyMaterialSentence)
	for _, candidate := range []struct {
		id        string
		item      domain.StudyItem
		bookStart int64
	}{
		{"studied", studied, 200},
		{"outside", outside, 200},
		{"read", read, 50},
		{"unlocated", unlocated, 0},
		{"idiom", idiom, 200},
	} {
		item, sentence := unreadCandidate(candidate.id, candidate.item, candidate.bookStart)
		material = append(material, item)
		sentences[candidate.id] = sentence
	}
	inStudy := map[domain.StudyItem]struct{}{studied: {}}

	service := &Service{}
	selected := service.unreadMaterials(material, inStudy, sentences, outsideReadText)
	require.Len(t, selected, 1, "only a word not in study, located outside Read text, is decided")
	assert.Equal(t, "outside", selected[0].material.ID)

	service.WithIdioms(&IdiomAvoidance{Index: &fakeIdiomIndex{}, Enabled: func(string) bool { return true }})
	selected = service.unreadMaterials(material, inStudy, sentences, outsideReadText)
	require.Len(t, selected, 2, "an enabled Idiom keeps the rule it had")
	assert.Equal(t, "idiom", selected[1].material.ID)
}

func TestKeepNotIntroducedDropsAWordSupersededElsewhere(t *testing.T) {
	sentence := persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{BookID: "book", UnitID: "unit", StartOffset: 200, EndOffset: 204}, CurrentBookStartOffset: 200}
	item := domain.StudyMaterial{ID: "m1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), State: domain.StudyMaterialReady, BookID: "book"}
	service := &Service{}

	keep, err := service.keepNotIntroduced(context.Background(), "owner", item, sentence, map[string]bool{}, outsideReadText)
	require.NoError(t, err)
	assert.False(t, keep, "a word the learner met elsewhere was superseded and is not kept")

	keep, err = service.keepNotIntroduced(context.Background(), "owner", item, sentence, map[string]bool{"m1": true}, outsideReadText)
	require.NoError(t, err)
	assert.True(t, keep, "a kept material stays current")
}

// A word whose kept material lies outside Read text takes no place in the
// new-word preparation window: it cannot be offered until the learner reads its
// sentence, so it must not crowd out a word the lane can prepare now
// (ADR 0178 §6).
func TestStudyOutsideReadTextNamesOnlyKeptOutsideMaterials(t *testing.T) {
	t.Parallel()
	kept := []domain.StudyMaterial{
		{ID: "outside", StudyItem: domain.WordItem("de", "haus", "NOUN", "")},
		{ID: "read", StudyItem: domain.WordItem("de", "hund", "NOUN", "")},
	}

	// A material the plan superseded is in no kept slice: it is prepared again
	// and takes its place as pending material.
	outside := studyOutsideReadText(kept, map[string]bool{"outside": true, "superseded": true})

	assert.Equal(t, map[domain.StudyItem]bool{domain.WordItem("de", "haus", "NOUN", ""): true}, outside,
		"a superseded material is no longer current and takes no place by this rule")
}
