package study

import (
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnreadOutsideReadText(t *testing.T) {
	read := readText{{BookID: "book", Ranges: []domain.StudyReadRange{{Start: 0, End: 100}}}}
	tests := []struct {
		name     string
		sentence persistence.StudyMaterialSentence
		want     bool
	}{
		{
			name:     "an occurrence inside Read text is not outside",
			sentence: persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{BookID: "book", StartOffset: 50}, CurrentBookStartOffset: 50},
			want:     false,
		},
		{
			name:     "an occurrence just before Read text's end is inside",
			sentence: persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{BookID: "book", StartOffset: 99}, CurrentBookStartOffset: 99},
			want:     false,
		},
		{
			name:     "an occurrence at Read text's exclusive end is outside",
			sentence: persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{BookID: "book", StartOffset: 100}, CurrentBookStartOffset: 100},
			want:     true,
		},
		{
			name:     "an occurrence beyond Read text is outside",
			sentence: persistence.StudyMaterialSentence{Current: domain.StudyOccurrenceRef{BookID: "book", StartOffset: 200}, CurrentBookStartOffset: 200},
			want:     true,
		},
		{
			name:     "an occurrence the current analysis does not hold is left to the correction check",
			sentence: persistence.StudyMaterialSentence{},
			want:     false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, unreadOutsideReadText(test.sentence, read))
		})
	}
}

// A material another request replaced meanwhile is dropped, and the word is
// prepared again like any other new word; no error fails the plan.
func TestPlanningDropsAWordWhoseOutsideMaterialWasReplacedMeanwhile(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	material, sentence := materialAt(haus, "m1", 100, 110)
	store := &planStore{
		stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
		material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:         []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 50}}}},
		supersedeErr: domain.ErrNotFound,
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.superseded)
	assert.Equal(t, []string{"haus"}, store.lemmas(), "the word is prepared again from Read text")
	assert.Len(t, client.jobs, 1)
}

// A failed supersede fails planning so River retries it.
func TestPlanningReportsAFailedOutsideMaterialSupersede(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	material, sentence := materialAt(haus, "m1", 100, 110)
	store := &planStore{
		stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
		material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:         []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 50}}}},
		supersedeErr: errors.New("database down"),
	}
	service, _ := newPlanner(t, store)

	err := service.PlanPreparation(t.Context(), "owner", "de")
	require.Error(t, err, "planning fails so River retries")
}

// A failed material read or refresh fails planning so River retries it.
func TestCurrentStudyMaterialReportsAReadFailure(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	errDown := errors.New("database down")
	tests := []struct {
		name     string
		store    *planStore
		progress []domain.StudyProgress
	}{
		{"current material", &planStore{materialListErr: errDown}, nil},
		{"material sentences", &planStore{sentencesErr: errDown}, nil},
		{"read text", &planStore{readTextErr: errDown}, nil},
		{"study refreshes", &planStore{refreshesErr: errDown}, []domain.StudyProgress{{StudyItem: haus}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			service := &Service{materialRead: test.store, refresh: test.store}

			_, err := service.currentStudyMaterial(t.Context(), "owner", "de", test.progress)
			require.Error(t, err)
			assert.ErrorIs(t, err, errDown)
		})
	}
}

// An Idiom's outside-Read-text material is superseded while its language's
// switch is on; with the switch off the Idiom keeps its material as it is
// (ADR 0154 §7).
func TestPlanningHandlesAnIdiomOutsideReadTextByItsSwitch(t *testing.T) {
	t.Parallel()
	idiom := domain.IdiomItem("de", "mit dem haus")
	material, sentence := materialAt(idiom, "m1", 100, 110)
	newStore := func() *planStore {
		return &planStore{
			stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
			material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
			read: []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 50}}}},
		}
	}

	t.Run("with the switch on the Idiom is prepared again", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		service, _ := newPlanner(t, store)
		service.WithIdioms(switchOn(&fakeIdiomIndex{}))

		plan(t, service)

		assert.Equal(t, []string{"m1"}, store.superseded)
	})
	t.Run("with the switch off the Idiom keeps its material", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		service, _ := newPlanner(t, store)
		service.WithIdioms(&IdiomAvoidance{Index: &fakeIdiomIndex{}, Enabled: func(string) bool { return false }})

		plan(t, service)

		assert.Empty(t, store.superseded)
	})
}
