package webapp

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingStudy fails the Study frequency floor's reads, so a test can prove a
// page keeps serving when the floor cannot be decided.
type failingStudy struct {
	StudyStore
	frequencyFormsErr error
	inStudyErr        error
}

func (s failingStudy) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	if s.frequencyFormsErr != nil {
		return nil, s.frequencyFormsErr
	}
	return s.StudyStore.ListStudyFrequencyForms(ctx, owner, language, identities)
}

func (s failingStudy) StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	if s.inStudyErr != nil {
		return nil, s.inStudyErr
	}
	return s.StudyStore.StudyWordsInStudy(ctx, owner, language, identities)
}

func TestBookLookupsKeepServingWhenTheFloorCannotBeRead(t *testing.T) {
	t.Parallel()
	lookup := bookLookupOf("Ablaßhändler", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er liest über ", Surface: "Ablaßhändler", After: "."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"},
	})
	tests := []struct {
		name string
		fail func(StudyStore) StudyStore
	}{
		{"forms", func(inner StudyStore) StudyStore {
			return failingStudy{StudyStore: inner, frequencyFormsErr: errors.New("database down")}
		}},
		{"progress", func(inner StudyStore) StudyStore {
			return failingStudy{StudyStore: inner, inStudyErr: errors.New("database down")}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
			h, cookies, _, _ := fixtureSessionWithStore(t, store, func(s *Services) {
				s.Store.Lookups = &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{lookup}}}
				s.Store.Study = tt.fail(store)
			})

			response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

			require.Equal(t, http.StatusOK, response.Code)
			assert.NotContains(t, response.Body.String(), "data-lookup-too-rare",
				"a failed floor read leaves the Lookups unmarked")
		})
	}
}

func TestBookLookupsViewDoesNotMarkANilIdentity(t *testing.T) {
	t.Parallel()
	var view bookLookupsView

	assert.False(t, view.tooRare(nil))
}

func TestStudyFrequencyTableIsNilWithoutAStudyStore(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	assert.Nil(t, h.studyFrequencyTable("de"))
}

func TestAboveStudyFrequencyFloorItemsDropsBelowFloorWords(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}

	kept, err := h.aboveStudyFrequencyFloorItems(context.Background(), fixtures.OwnerID, "de", []domain.StudyItem{
		domain.WordItem("de", "ablaßhändler", "NOUN", ""), // below the floor
		domain.WordItem("de", "theologie", "NOUN", ""),    // above it
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{domain.WordItem("de", "theologie", "NOUN", "")}, kept)
}

func TestAboveStudyFrequencyFloorItemsReturnsTheReadError(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: failingStudy{
		StudyStore: store, frequencyFormsErr: errors.New("database down"),
	}}}}

	kept, err := h.aboveStudyFrequencyFloorItems(context.Background(), fixtures.OwnerID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
	})

	require.Error(t, err)
	assert.Nil(t, kept)
}

func TestUnintroducedAboveStudyFrequencyFloorReturnsTheReadError(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: failingStudy{
		StudyStore: store, frequencyFormsErr: errors.New("database down"),
	}}}}
	progress := []domain.StudyProgress{{
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Memory:    domain.StudyMemory{State: domain.StudyStateNew},
	}}

	kept, err := h.unintroducedAboveStudyFrequencyFloor(context.Background(), fixtures.OwnerID, "de", progress)

	require.Error(t, err)
	assert.Nil(t, kept)
}
