package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingStudy fails the Study frequency floor's reads, so a test can prove a
// page keeps serving when the floor cannot be decided.
type failingStudy struct {
	studyFrequencyFormsStore
	frequencyFormsErr error
	inStudyErr        error
}

func (s failingStudy) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	if s.frequencyFormsErr != nil {
		return nil, s.frequencyFormsErr
	}
	return s.studyFrequencyFormsStore.ListStudyFrequencyForms(ctx, owner, language, identities)
}

func (s failingStudy) StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	if s.inStudyErr != nil {
		return nil, s.inStudyErr
	}
	return s.studyFrequencyFormsStore.StudyWordsInStudy(ctx, owner, language, identities)
}

// failingPageStudy is the working fixture store a page render reads, taking the
// frequency floor's reads from a failing seam.
type failingPageStudy struct {
	*fixtures.Store
	floor studyFrequencyFormsStore
}

func (s failingPageStudy) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	return s.floor.ListStudyFrequencyForms(ctx, owner, language, identities)
}

func (s failingPageStudy) StudyFrequencyTable(language string) domain.StudyFrequencyTable {
	return s.floor.StudyFrequencyTable(language)
}

func (s failingPageStudy) StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	return s.floor.StudyWordsInStudy(ctx, owner, language, identities)
}

func TestBookLookupsKeepServingWhenTheFloorCannotBeRead(t *testing.T) {
	t.Parallel()
	lookup := bookLookupOf("Ablaßhändler", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er liest über ", Surface: "Ablaßhändler", After: "."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"},
	})
	tests := []struct {
		name string
		fail func(studyFrequencyFormsStore) studyFrequencyFormsStore
	}{
		{"forms", func(inner studyFrequencyFormsStore) studyFrequencyFormsStore {
			return failingStudy{studyFrequencyFormsStore: inner, frequencyFormsErr: errors.New("database down")}
		}},
		{"progress", func(inner studyFrequencyFormsStore) studyFrequencyFormsStore {
			return failingStudy{studyFrequencyFormsStore: inner, inStudyErr: errors.New("database down")}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
			h, cookies, _, _ := fixtureSessionWithStore(t, store, func(s *Services) {
				s.Store.Lookups = &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{lookup}}}
				s.Store.Study = failingPageStudy{Store: store, floor: tt.fail(store)}
			})

			response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

			require.Equal(t, http.StatusOK, response.Code)
			assert.NotContains(t, response.Body.String(), "data-lookup-too-rare",
				"a failed floor read leaves the Lookups unmarked")
		})
	}
}

// Without a Study store, a Book's Lookups are listed but never marked as below
// the frequency floor: the page still serves (ADR 0160).
func TestBookLookupsServeWithoutAStudyStore(t *testing.T) {
	t.Parallel()
	lookup := bookLookupOf("Ablaßhändler", "", "", "", domain.LookupResolution{
		Tried: true, Resolved: true, Sentence: domain.LookupSentence{Before: "Er liest über ", Surface: "Ablaßhändler", After: "."},
		Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "ablaßhändler", UPOS: "NOUN"},
	})
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(s *Services) {
		s.Store.Lookups = &lookupsStub{page: domain.BookLookupsPage{Lookups: []domain.BookLookup{lookup}}}
		s.Store.Study = nil
	})

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "data-lookup-too-rare", "no Study store leaves the Lookups unmarked")
}

func TestBookLookupsViewDoesNotMarkANilIdentity(t *testing.T) {
	t.Parallel()
	var view bookLookupsView

	assert.False(t, view.tooRare(nil))
}

func TestStudyFrequencyTableIsNilWithoutAStudyStore(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	assert.Nil(t, h.studyFrequencyTable(h.services.Store.Study, "de"))
}

func TestAboveStudyFrequencyFloorItemsDropsBelowFloorWords(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}

	kept, err := h.aboveStudyFrequencyFloorItems(context.Background(), h.services.Store.Study, fixtures.OwnerID, "de", []domain.StudyItem{
		domain.WordItem("de", "ablaßhändler", "NOUN", ""), // below the floor
		domain.WordItem("de", "theologie", "NOUN", ""),    // above it
	})

	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{domain.WordItem("de", "theologie", "NOUN", "")}, kept)
}

// A taken-but-not-introduced word below the floor is dropped, while a word
// already in study keeps its progress and reviews (ADR 0160 decisions 2 and 5).
func TestUnintroducedAboveStudyFrequencyFloorDropsOnlyUnintroducedWords(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	taken := domain.StudyProgress{
		StudyItem: domain.WordItem("de", "ablaßhändler", "NOUN", ""), // below the floor
		Memory:    domain.StudyMemory{State: domain.StudyStateNew},
	}
	inStudy := domain.StudyProgress{
		StudyItem: domain.WordItem("de", "zisterne", "NOUN", ""), // below the floor, already in study
		Memory:    domain.StudyMemory{State: domain.StudyStateReview},
	}
	common := domain.StudyProgress{
		StudyItem: domain.WordItem("de", "theologie", "NOUN", ""), // above the floor
		Memory:    domain.StudyMemory{State: domain.StudyStateNew},
	}

	kept, err := h.unintroducedAboveStudyFrequencyFloor(context.Background(), store, fixtures.OwnerID, "de",
		[]domain.StudyProgress{taken, inStudy, common})

	require.NoError(t, err)
	assert.Equal(t, []domain.StudyProgress{inStudy, common}, kept,
		"only an unintroduced word below the floor is dropped")
}

func TestAboveStudyFrequencyFloorItemsReturnsTheReadError(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{}

	kept, err := h.aboveStudyFrequencyFloorItems(context.Background(), failingStudy{
		studyFrequencyFormsStore: store, frequencyFormsErr: errors.New("database down"),
	}, fixtures.OwnerID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
	})

	require.Error(t, err)
	assert.Nil(t, kept)
}

func TestUnintroducedAboveStudyFrequencyFloorReturnsTheReadError(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{}
	progress := []domain.StudyProgress{{
		StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Memory:    domain.StudyMemory{State: domain.StudyStateNew},
	}}

	kept, err := h.unintroducedAboveStudyFrequencyFloor(context.Background(), failingStudy{
		studyFrequencyFormsStore: store, frequencyFormsErr: errors.New("database down"),
	}, fixtures.OwnerID, "de", progress)

	require.Error(t, err)
	assert.Nil(t, kept)
}

// readyFixtureWord gives the fixture learner a ready material record for a word,
// so a handler test states what Today counts and offers without preparing
// anything.
func readyFixtureWord(t *testing.T, store *fixtures.Store, identity domain.StudyItem) {
	t.Helper()
	id, created, err := store.ReserveStudyMaterial(t.Context(), fixtures.OwnerID, identity)
	require.NoError(t, err)
	require.True(t, created)
	bookID := fixtures.BookID
	if identity.Language != "de" {
		bookID = ""
	}
	require.NoError(t, store.RecordStudyMaterialReady(t.Context(), fixtures.OwnerID, id, domain.StudyMaterialReadyContent{
		BookID:              bookID,
		Sentence:            "Hier steht " + identity.CanonicalLemma + ".",
		TargetWord:          identity.CanonicalLemma,
		Gloss:               "the meaning",
		SentenceTranslation: "Here it stands.",
	}))
}

// The new-word figures leave out a word below the floor and a word already in
// study, counting only the candidate a batch could still introduce (ADR 0160
// decisions 2 and 5). The in-study word is above the floor, so only the
// in-study exclusion can remove it.
func TestStudyNewWordCountsLeaveWordsBelowTheFloorAndInStudyOut(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	below := domain.WordItem("de", "ablaßhändler", "NOUN", "")
	above := domain.WordItem("de", "eingehen", "VERB", "")
	inStudy := domain.WordItem("de", "theologie", "NOUN", "")
	readyFixtureWord(t, store, below)
	readyFixtureWord(t, store, above)
	store.SeedMatureStudyWord(fixtures.OwnerID, inStudy, domain.StudyMaterialReadyContent{
		Sentence: "Hier steht theologie.", TargetWord: "theologie", Gloss: "the meaning", SentenceTranslation: "Here it stands.",
	}, time.Now())
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)

	counts, idioms, err := h.newWordMaterialCounts(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, fixtures.OwnerID, "de", progress)

	require.NoError(t, err)
	assert.Equal(t, domain.StudyMaterialCounts{Ready: 1}, counts,
		"only the above-floor candidate outside study is counted")
	assert.Equal(t, domain.StudyMaterialCounts{}, idioms)
}

// A daily plan never holds a word below the floor: another ready word fills
// the place instead (ADR 0160, ADR 0193 §3).
func TestPlanNewWordsNeverIncludesAWordBelowTheFloor(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(bookLookupFrequencies)
	below := domain.WordItem("de", "ablaßhändler", "NOUN", "")
	above := domain.WordItem("de", "theologie", "NOUN", "")
	readyFixtureWord(t, store, below)
	readyFixtureWord(t, store, above)
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: below})
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: above})

	plan, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", time.Now())

	require.NoError(t, err)
	var newWords []domain.StudyItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			newWords = append(newWords, item.Item)
		}
	}
	require.Len(t, newWords, 1, "the below-floor word takes no place in the plan")
	assert.Equal(t, above, newWords[0], "the above-floor word is offered")
}

// A hyphenated word wordfreq tokenizes on the hyphen still clears the floor: the
// absent form combines its parts' frequencies, so the plan can hold it
// (ADR 0160). The committed table holds grand and mère but never grand-mère.
func TestPlanNewWordsOffersAHyphenatedWordAboveTheFloor(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"grand": 5.79, "mère": 5.45}
		}
		return nil
	})
	grandMère := domain.WordItem("de", "grand-mère", "NOUN", "")
	readyFixtureWord(t, store, grandMère)
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: grandMère})

	plan, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", time.Now())

	require.NoError(t, err)
	var newWords []domain.StudyItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			newWords = append(newWords, item.Item)
		}
	}
	require.Len(t, newWords, 1, "the hyphenated word clears the floor")
	assert.Equal(t, grandMère, newWords[0], "the plan holds it")
}
