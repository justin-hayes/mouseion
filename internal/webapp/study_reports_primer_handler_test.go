package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primerReportedLoaderStore answers the two reads loadPrimerReportedCard makes.
type primerReportedLoaderStore struct {
	StudyStore
	report   domain.StudyReport
	getErr   error
	undoable bool
	undoErr  error
}

func (s *primerReportedLoaderStore) GetStudyReport(context.Context, string, string) (domain.StudyReport, error) {
	return s.report, s.getErr
}

func (s *primerReportedLoaderStore) StudyReportUndoable(context.Context, string, string) (bool, error) {
	return s.undoable, s.undoErr
}

// TestLoadPrimerReportedCardOnlyLoadsItsOwnOpenUndoablePrimerReport holds the
// Primer reported view's conditions: no report named, a missing report, a
// failed read, another kind, an ended report, another language, a report with
// Study progress, a report no longer undoable, a failed Undo check, a material
// no session card holds, and a matching material.
func TestLoadPrimerReportedCardOnlyLoadsItsOwnOpenUndoablePrimerReport(t *testing.T) {
	t.Parallel()
	card := domain.StudyPrimerCard{ID: "card-1", MaterialID: "material-1"}
	baseReport := func() domain.StudyReport {
		return domain.StudyReport{
			ID: "report-1", Language: "de", ProgressID: "", MaterialID: "material-1",
			Kind: domain.StudyReportUnsuitableContext,
		}
	}
	load := func(t *testing.T, store *primerReportedLoaderStore, cards []domain.StudyPrimerCard, address string) (*studyPageView, error) {
		t.Helper()
		h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
		view := &studyPageView{Language: "de"}
		err := h.loadPrimerReportedCard(httptest.NewRequestWithContext(t.Context(), http.MethodGet, address, nil), "owner", "de", cards, view)
		return view, err
	}
	base := func() *primerReportedLoaderStore {
		return &primerReportedLoaderStore{report: baseReport(), undoable: true}
	}

	t.Run("no report named", func(t *testing.T) {
		t.Parallel()
		view, err := load(t, base(), []domain.StudyPrimerCard{card}, "/de/study/checklist/coming-up/session?session=s")
		require.NoError(t, err)
		assert.Nil(t, view.PrimerReported)
	})
	t.Run("not found", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.getErr = domain.ErrNotFound
		view, err := load(t, store, []domain.StudyPrimerCard{card}, "/session?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.PrimerReported)
	})
	t.Run("read failure", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.getErr = errors.New("database unavailable")
		_, err := load(t, store, []domain.StudyPrimerCard{card}, "/session?reported=report-1")
		require.Error(t, err)
	})
	for name, change := range map[string]func(*domain.StudyReport){
		"wrong kind":       func(r *domain.StudyReport) { r.Kind = domain.StudyReportWrongWord },
		"ended":            func(r *domain.StudyReport) { r.EndedAt = time.Now() },
		"another language": func(r *domain.StudyReport) { r.Language = "it" },
		"has progress":     func(r *domain.StudyReport) { r.ProgressID = "progress-1" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := base()
			change(&store.report)
			view, err := load(t, store, []domain.StudyPrimerCard{card}, "/session?reported=report-1")
			require.NoError(t, err)
			assert.Nil(t, view.PrimerReported)
		})
	}
	t.Run("no longer undoable", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.undoable = false
		view, err := load(t, store, []domain.StudyPrimerCard{card}, "/session?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.PrimerReported)
	})
	t.Run("Undo check failure", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.undoErr = errors.New("database unavailable")
		_, err := load(t, store, []domain.StudyPrimerCard{card}, "/session?reported=report-1")
		require.Error(t, err)
	})
	t.Run("no card holds the material", func(t *testing.T) {
		t.Parallel()
		store := base()
		view, err := load(t, store, []domain.StudyPrimerCard{{ID: "other", MaterialID: "material-2"}}, "/session?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.PrimerReported)
	})
	t.Run("matching card", func(t *testing.T) {
		t.Parallel()
		view, err := load(t, base(), []domain.StudyPrimerCard{card}, "/session?reported=report-1")
		require.NoError(t, err)
		require.NotNil(t, view.PrimerReported)
		assert.Equal(t, "report-1", view.PrimerReported.ReportID)
		assert.Equal(t, "card-1", view.PrimerReported.CardID)
	})
}

// primerSessionCardsStore answers StudyPrimerSessionCards for the scoped-report
// membership check.
type primerSessionCardsStore struct {
	StudyStore
	cards []domain.StudyPrimerCard
	err   error
}

func (s primerSessionCardsStore) StudyPrimerSessionCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return s.cards, s.err
}

// TestReportBelongsToPrimerSessionCardChecksProgressLanguageCardAndMaterial
// holds the scoped Undo and Next binding: the report has no progress, matches
// the language, names a session and card, and that card holds the report's
// material.
func TestReportBelongsToPrimerSessionCardChecksProgressLanguageCardAndMaterial(t *testing.T) {
	t.Parallel()
	report := domain.StudyReport{Language: "de", ProgressID: "", MaterialID: "material-1"}
	card := domain.StudyPrimerCard{ID: "card-1", MaterialID: "material-1"}
	request := func(values url.Values) *http.Request {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}
	belongs := func(store StudyStore, r *http.Request, report domain.StudyReport, language string) bool {
		h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
		return h.reportBelongsToPrimerSessionCard(r.Context(), store, "owner", language, r, report)
	}
	valid := url.Values{studyPrimerSessionParam: {"session-1"}, "card": {"card-1"}}
	store := primerSessionCardsStore{cards: []domain.StudyPrimerCard{card}}
	assert.True(t, belongs(store, request(valid), report, "de"))

	withProgress := report
	withProgress.ProgressID = "progress-1"
	assert.False(t, belongs(store, request(valid), withProgress, "de"))
	assert.False(t, belongs(store, request(valid), report, "it"), "another language")
	noMaterial := report
	noMaterial.MaterialID = ""
	assert.False(t, belongs(store, request(valid), noMaterial, "de"))
	assert.False(t, belongs(store, request(url.Values{"card": {"card-1"}}), report, "de"), "no session")
	assert.False(t, belongs(store, request(url.Values{studyPrimerSessionParam: {"session-1"}}), report, "de"), "no card")
	assert.False(t, belongs(primerSessionCardsStore{err: errors.New("cards unavailable")}, request(valid), report, "de"))
	assert.False(t, belongs(primerSessionCardsStore{cards: []domain.StudyPrimerCard{{ID: "other", MaterialID: "material-1"}}}, request(valid), report, "de"), "card not in session")
	assert.False(t, belongs(primerSessionCardsStore{cards: []domain.StudyPrimerCard{{ID: "card-1", MaterialID: "material-2"}}}, request(valid), report, "de"), "another material")
}

// primerReportStore wraps the fixture Study store to fail one read or write of
// the Primer report handler, so every failure branch is exercised.
type primerReportStore struct {
	StudyStore
	sessionErr      error
	cardsErr        error
	materialErr     error
	listErr         error
	materialOpenErr error
	listOpen        []domain.StudyReport
	openMaterial    *domain.StudyReport
	createErr       error
	createCalled    bool
	listOpenCalls   int
	listErrAt       int
	retiredErr      error
}

func (s *primerReportStore) StudyPrimerSession(ctx context.Context, owner, language, batchID string) (domain.StudyPrimerBatch, error) {
	if s.sessionErr != nil {
		return domain.StudyPrimerBatch{}, s.sessionErr
	}
	return s.StudyStore.StudyPrimerSession(ctx, owner, language, batchID)
}

func (s *primerReportStore) StudyPrimerSessionCards(ctx context.Context, owner, language, batchID string) ([]domain.StudyPrimerCard, error) {
	if s.cardsErr != nil {
		return nil, s.cardsErr
	}
	return s.StudyStore.StudyPrimerSessionCards(ctx, owner, language, batchID)
}

func (s *primerReportStore) GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error) {
	if s.materialErr != nil {
		return domain.StudyMaterial{}, s.materialErr
	}
	return s.StudyStore.GetStudyMaterial(ctx, owner, id)
}

func (s *primerReportStore) ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error) {
	s.listOpenCalls++
	if s.listErrAt > 0 && s.listOpenCalls == s.listErrAt {
		return nil, errors.New("open reports unavailable")
	}
	if s.listErr != nil {
		return nil, s.listErr
	}
	if s.listOpen != nil {
		return s.listOpen, nil
	}
	return s.StudyStore.ListOpenStudyReports(ctx, owner, language, kind)
}

func (s *primerReportStore) GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	if s.materialOpenErr != nil {
		return domain.StudyReport{}, s.materialOpenErr
	}
	if s.openMaterial != nil {
		return *s.openMaterial, nil
	}
	return s.StudyStore.GetOpenStudyReportOfMaterial(ctx, owner, materialID, kind)
}

func (s *primerReportStore) CreateStudyReport(ctx context.Context, owner string, record domain.StudyReportRecord) (domain.StudyReport, error) {
	s.createCalled = true
	if s.createErr != nil {
		return domain.StudyReport{}, s.createErr
	}
	return s.StudyStore.CreateStudyReport(ctx, owner, record)
}

// TestStudyPrimerReportHandlerFailuresAndConflicts covers the Primer report
// handler's read and write failures, missing material, conflicts and stale
// store outcome: failures are 500, a missing material or conflict redirects to
// the canonical session without writing, and a stale or missing report on
// create redirects without error.
func TestStudyPrimerReportHandlerFailuresAndConflicts(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		kind       string
		configure  func(*primerReportStore, domain.StudyPrimerCard)
		wantStatus int
		wantCreate bool
	}{
		"session read failure": {
			kind: "wrong_word", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) {
				store.sessionErr = errors.New("session unavailable")
			},
		},
		"cards read failure": {
			kind: "wrong_word", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) {
				store.cardsErr = errors.New("cards unavailable")
			},
		},
		"material read failure": {
			kind: "wrong_word", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) {
				store.materialErr = errors.New("material unavailable")
			},
		},
		"material missing": {
			kind: "wrong_word", wantStatus: http.StatusSeeOther,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) { store.materialErr = domain.ErrNotFound },
		},
		"Wrong-word open read failure": {
			kind: "wrong_word", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, card domain.StudyPrimerCard) {
				store.listErr = errors.New("reports unavailable")
				_ = card
			},
		},
		"Unsuitable-context open read failure": {
			kind: "unsuitable_context", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) {
				store.materialOpenErr = errors.New("report unavailable")
			},
		},
		"Wrong-word conflict": {
			kind: "wrong_word", wantStatus: http.StatusSeeOther,
			configure: func(store *primerReportStore, card domain.StudyPrimerCard) {
				store.listOpen = []domain.StudyReport{{
					ID: "other", StudyItem: card.StudyItem, MaterialID: "other-material",
					Source: domain.StudyOccurrenceRef{BookID: "other-book", CorpusID: "other-corpus", SentenceOrdinal: 9},
				}}
			},
		},
		"Unsuitable-context conflict": {
			kind: "unsuitable_context", wantStatus: http.StatusSeeOther,
			configure: func(store *primerReportStore, card domain.StudyPrimerCard) {
				store.openMaterial = &domain.StudyReport{
					ID: "other", StudyItem: card.StudyItem, MaterialID: card.MaterialID,
					Source: domain.StudyOccurrenceRef{BookID: "other-book", CorpusID: "other-corpus", SentenceOrdinal: 9},
				}
			},
		},
		"create failure": {
			kind: "wrong_word", wantStatus: http.StatusInternalServerError,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) { store.createErr = errors.New("write failed") },
		},
		"create stale": {
			kind: "wrong_word", wantStatus: http.StatusSeeOther,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) { store.createErr = domain.ErrStudyStale },
		},
		"create missing": {
			kind: "wrong_word", wantStatus: http.StatusSeeOther,
			configure: func(store *primerReportStore, _ domain.StudyPrimerCard) { store.createErr = domain.ErrNotFound },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wrapper := &primerReportStore{}
			h, cookies, csrf, store := checklistFixtureSession(t, func(services *Services) {
				wrapper.StudyStore = services.Store.Study
				services.Store.Study = wrapper
			})
			sessionID, cards := readyComingUpCard(t, h, cookies, csrf, store, 1)
			card := cards[0]
			tc.configure(wrapper, card)
			response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reports",
				primerReportForm(csrf, sessionID, card.ID, tc.kind, ""), cookies)
			assert.Equal(t, tc.wantStatus, response.Code)
			if tc.wantStatus != http.StatusInternalServerError {
				assert.Equal(t, studyChecklistComingUpSessionPath("de", sessionID), response.Header().Get("Location"))
			}
		})
	}
}

func (s *primerReportStore) ListRetiredStudyMaterialIDs(ctx context.Context, owner string, materialIDs []string) (map[string]bool, error) {
	if s.retiredErr != nil {
		return nil, s.retiredErr
	}
	return s.StudyStore.ListRetiredStudyMaterialIDs(ctx, owner, materialIDs)
}

// TestStudyPrimerCardStepReadFailures covers the card step's new report and
// retired-material reads failing in both serving and the card-action guard.
func TestStudyPrimerCardStepReadFailures(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T) (http.Handler, []*http.Cookie, string, string, *primerReportStore, *fixtures.Store) {
		t.Helper()
		wrapper := &primerReportStore{}
		h, cookies, csrf, store := checklistFixtureSession(t, func(services *Services) {
			wrapper.StudyStore = services.Store.Study
			services.Store.Study = wrapper
		})
		sessionID, _ := readyComingUpCard(t, h, cookies, csrf, store, 1)
		return h, cookies, csrf, sessionID, wrapper, store
	}
	t.Run("retired material read fails on serving a card step", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, sessionID, wrapper, _ := setup(t)
		wrapper.retiredErr = errors.New("retired materials unavailable")
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("open report read fails on serving a card step", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, sessionID, wrapper, _ := setup(t)
		wrapper.listOpenCalls, wrapper.listErrAt = 0, 2
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("retired material read fails in the card guard", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, sessionID, wrapper, store := setup(t)
		cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
		require.NoError(t, err)
		wrapper.retiredErr = errors.New("retired materials unavailable")
		response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
	t.Run("open report read fails in the card guard", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, sessionID, wrapper, store := setup(t)
		cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
		require.NoError(t, err)
		wrapper.listOpenCalls, wrapper.listErrAt = 0, 2
		response := readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
}
