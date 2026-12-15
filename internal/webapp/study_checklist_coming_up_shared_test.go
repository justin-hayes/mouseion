package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checklistBookTitleFailure is a Reading store whose Book read fails.
type checklistBookTitleFailure struct{ ReadingStore }

func (checklistBookTitleFailure) GetBook(context.Context, string, string) (domain.Book, error) {
	return domain.Book{}, errors.New("book unavailable")
}

// TestStudyBookTitleDegradesWhenTheReadFails holds a failed Book read leaves
// the Coming-up source Book title out rather than failing the picker.
func TestStudyBookTitleDegradesWhenTheReadFails(t *testing.T) {
	t.Parallel()
	hHandler, _, _, _ := checklistFixtureSession(t, func(services *Services) {
		services.Store.Reading = checklistBookTitleFailure{ReadingStore: services.Store.Reading}
	})
	h, ok := hHandler.(*Handler)
	require.True(t, ok)
	assert.Empty(t, h.studyBookTitle(t.Context(), fixtures.OwnerID, fixtures.BookID))
}

// checklistSessionFormStore is a Primer-session store for the session-scoped
// form checks.
type checklistSessionFormStore struct {
	primerSessionStore
	sessionErr, cardsErr error
	cards                []domain.StudyPrimerCard
}

func (s checklistSessionFormStore) StudyPrimerSession(context.Context, string, string, string) (domain.StudyPrimerBatch, error) {
	return domain.StudyPrimerBatch{}, s.sessionErr
}

func (s checklistSessionFormStore) StudyPrimerSessionCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return s.cards, s.cardsErr
}

// TestStudySessionFormBackChecksTheSessionAndCard holds a Primer form's
// session scope: no session keeps its own page; a missing session, a failed
// card read or a card outside the session changes nothing; a matching card
// returns to the canonical Checklist session.
func TestStudySessionFormBackChecksTheSessionAndCard(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	request := func(values url.Values) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}

	back, scoped, ok := h.studySessionFormBack(t.Context(), checklistSessionFormStore{}, "owner", "de", request(url.Values{}))
	assert.Empty(t, back)
	assert.False(t, scoped)
	assert.True(t, ok)

	back, scoped, ok = h.studySessionFormBack(t.Context(), checklistSessionFormStore{sessionErr: errors.New("missing session")},
		"owner", "de", request(url.Values{studyPrimerSessionParam: {"session-1"}}))
	assert.Empty(t, back)
	assert.True(t, scoped)
	assert.False(t, ok)

	back, scoped, ok = h.studySessionFormBack(t.Context(), checklistSessionFormStore{cardsErr: errors.New("cards unavailable")},
		"owner", "de", request(url.Values{studyPrimerSessionParam: {"session-1"}, "card": {"card-1"}}))
	assert.Empty(t, back)
	assert.True(t, scoped)
	assert.False(t, ok)

	back, scoped, ok = h.studySessionFormBack(t.Context(), checklistSessionFormStore{cards: []domain.StudyPrimerCard{{ID: "other-card"}}},
		"owner", "de", request(url.Values{studyPrimerSessionParam: {"session-1"}, "card": {"card-1"}}))
	assert.Empty(t, back)
	assert.True(t, scoped)
	assert.False(t, ok)

	back, scoped, ok = h.studySessionFormBack(t.Context(), checklistSessionFormStore{cards: []domain.StudyPrimerCard{{ID: "card-1"}}},
		"owner", "de", request(url.Values{studyPrimerSessionParam: {"session-1"}, "card": {"card-1"}}))
	require.True(t, ok)
	assert.Equal(t, studyChecklistComingUpSessionPath("de", "session-1"), back)
	assert.True(t, scoped)
}
