package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var primerTestNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

// primerStudyStore is a small local Primer store: it answers only the calls the
// tests make and leaves the rest of primerStore to the embedded nil, so an
// unexpected read panics.
type primerStudyStore struct {
	primerStore
	cards         []domain.StudyPrimerCard
	records       []domain.StudyPrimerCardRecord
	progress      []domain.StudyProgress
	material      map[string]domain.StudyMaterial
	todayMaterial []domain.StudyMaterial
	signals       domain.StudyPrimerSignals
	encounters    map[domain.LookupIdentity]domain.EncounterStats
	lookups       map[domain.StudyItem]int64
	stream        domain.StudyStream
	candidatesErr error
	placement     domain.StudyPlacement
	placements    int
	signalsReads  int
	signalsSpan   int
	answered      domain.StudyGrade
	answeredID    string
	answerErr     error
	preScreenedID string
	preScreenErr  error
	revealedID    string
	revealErr     error
	clearedID     string
	clearErr      error
	undoableCard  domain.StudyPrimerCard
	undoable      bool
	undoableErr   error
	session       domain.StudyPrimerBatch
	sessionErr    error
	cardsErr      error
	discards      []domain.StudyDiscard
	discardsErr   error
	discardedCard string
	discarded     domain.StudyDiscard
	discardErr    error
}

func (s *primerStudyStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return s.progress, nil
}

func (s *primerStudyStore) StudyPrimerSession(context.Context, string, string, string) (domain.StudyPrimerBatch, error) {
	return s.session, s.sessionErr
}

func (s *primerStudyStore) StudyPrimerSessionCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return s.cards, s.cardsErr
}

func (s *primerStudyStore) ListStudyPrimerCardRecords(context.Context, string, string) ([]domain.StudyPrimerCardRecord, error) {
	return s.records, nil
}

func (s *primerStudyStore) StudyPrimerSignals(_ context.Context, _, _ string, span int) (domain.StudyPrimerSignals, error) {
	s.signalsReads++
	s.signalsSpan = span
	return s.signals, nil
}

func (s *primerStudyStore) IdentityEncounters(context.Context, string, []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	return s.encounters, nil
}

func (s *primerStudyStore) IdentityLookupCounts(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem]int64, error) {
	return s.lookups, nil
}

func (s *primerStudyStore) ListStudyCandidatesAmong(context.Context, string, string, []domain.StudyItem) ([]domain.StudyCandidate, error) {
	if s.candidatesErr != nil {
		return nil, s.candidatesErr
	}
	return s.stream.Candidates, nil
}

func (s *primerStudyStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.todayMaterial, nil
}

func (s *primerStudyStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, nil
}

func (s *primerStudyStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return s.discards, s.discardsErr
}

func (s *primerStudyStore) DiscardStudyPrimerCard(_ context.Context, _, _, cardID string, _ time.Time) (domain.StudyDiscard, error) {
	s.discardedCard = cardID
	return s.discarded, s.discardErr
}

func (s *primerStudyStore) StudyFrequencyTable(string) domain.StudyFrequencyTable { return nil }

func (s *primerStudyStore) GetStudyMaterial(_ context.Context, _, id string) (domain.StudyMaterial, error) {
	material, ok := s.material[id]
	if !ok {
		return domain.StudyMaterial{}, domain.ErrNotFound
	}
	return material, nil
}

func (s *primerStudyStore) StudyPlacement(context.Context, string, domain.StudyItem) (domain.StudyPlacement, error) {
	s.placements++
	return s.placement, nil
}

func (s *primerStudyStore) AnswerStudyPrimerCard(_ context.Context, _, _, cardID string, answer domain.StudyGrade, _ time.Time) error {
	s.answeredID, s.answered = cardID, answer
	return s.answerErr
}

func (s *primerStudyStore) PreScreenStudyPrimerCard(_ context.Context, _, _, cardID string, _ time.Time) error {
	s.preScreenedID = cardID
	return s.preScreenErr
}

func (s *primerStudyStore) RevealStudyPrimerCard(_ context.Context, _, _, cardID string, _ time.Time) error {
	s.revealedID = cardID
	return s.revealErr
}

func (s *primerStudyStore) ClearStudyPrimerCardFirstAnswer(_ context.Context, _, _, cardID string, _ time.Time) error {
	s.clearedID = cardID
	return s.clearErr
}

func (s *primerStudyStore) StudyPrimerCardUndoable(context.Context, string, string, string) (domain.StudyPrimerCard, bool, error) {
	return s.undoableCard, s.undoable, s.undoableErr
}

func newPrimerTestHandler(dictionary enrichment.LexicalProvider) *Handler {
	return &Handler{services: Services{
		Store:      StoreDependencies{MyBooks: newWordReasonLibrary},
		Dictionary: dictionary, Clock: func() time.Time { return primerTestNow },
		StudyAvailable: func(string) bool { return true }, SessionLifetime: time.Hour,
	}}
}

// studyWorkStore is the work-left seam's test store: the shared Today read
// spans the New-word batch and the frequency floor, so the fake embeds that
// union and overrides only the reads the rules make.
type studyWorkStore struct {
	studyWorkLeftStore
	progress      []domain.StudyProgress
	progressReads int
	stream        domain.StudyStream
	streamReads   int
	batchLedger   domain.StudyBatchLedger
	todayMaterial []domain.StudyMaterial
}

func (s *studyWorkStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	s.progressReads++
	return s.progress, nil
}

func (s *studyWorkStore) StudyBatchLedger(context.Context, string, string, string) (domain.StudyBatchLedger, error) {
	return s.batchLedger, nil
}

func (s *studyWorkStore) GetStudyStreamAmong(context.Context, string, string, []domain.StudyItem) (domain.StudyStream, error) {
	s.streamReads++
	return s.stream, nil
}

func (s *studyWorkStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	return nil, nil
}

func (s *studyWorkStore) ListCurrentStudyMaterial(context.Context, string, string) ([]domain.StudyMaterial, error) {
	return s.todayMaterial, nil
}

func (s *studyWorkStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, nil
}

func (s *studyWorkStore) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return nil, nil
}

func (s *studyWorkStore) ListStudyPreScreenedWords(context.Context, string, string) ([]domain.StudyPreScreenedWord, error) {
	return nil, nil
}

func (s *studyWorkStore) StudyFrequencyTable(string) domain.StudyFrequencyTable { return nil }

func primerWord(lemma string) domain.StudyItem {
	return domain.WordItem("de", lemma, "NOUN", "")
}

// primerCSRFCookie is the CSRF cookie a direct handler test presents.
func primerCSRFCookie() *http.Cookie {
	return &http.Cookie{Name: csrfCookie, Value: strings.Repeat("x", 32), Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// TestStudyPrimerCardIsTheWordAndItsNotes renders a Primer card's Gloss-only
// view: headword with article, reason, Gloss, part-of-speech and forms line,
// and never the material's sentence, translation, encounter line or Book.
func TestStudyPrimerCardIsTheWordAndItsNotes(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-1", BatchID: "batch-1", ShowAnswer: false, OfferAlreadyKnown: true,
			Headword: "der Tisch", Gloss: "table", PartOfSpeech: "Noun", Forms: "der Tisch, die Tische",
			Reason:      &studyCardReason{Count: 12, BookTitle: "Study reading", Language: "de"},
			DiscardName: "Tisch", DiscardPartOfSpeech: "noun",
		},
		PrimerBatch: &studyBatchProgressView{Total: 10, Current: true},
	}
	page := renderStudyPage(t, view)

	for _, shown := range []string{
		`id="study-primer-headword"`, `>der Tisch<`, `Coming up 12× in <em lang="de">Study reading</em>`,
		`id="study-primer-gloss"`, `>table<`, `id="study-primer-pos"`, `>Noun<`, `der Tisch, die Tische`,
		`action="/study/primer/grades"`, `study-grade--again`, `study-grade--got-it`,
		`action="/study/primer/discards"`, `id="study-primer-discard"`,
		`Never study <strong lang="de">Tisch</strong> (noun)<span class="sr-only"> everywhere</span>`,
		`<div class="study-card__back" data-study-answer hidden>`, `Show answer`,
		`data-study-primer-already-known`, `id="study-primer-already-known"`, `value="already-known"`,
		`name="turned" value="0"`,
	} {
		assert.Contains(t, page, shown)
	}
	for _, hidden := range []string{
		"study-card__sentence", "study-card__translation", "data-study-encounters", ">From <",
		"Something wrong with this card?",
	} {
		assert.NotContains(t, page, hidden, "a Primer card carries %q", hidden)
	}
}

// TestStudyPrimerCardOffersAlreadyKnownOnlyOnTheFront holds ADR 0190 §5: the
// recognition claim is offered before the Gloss is shown and never after, and
// the forms carry the rendered side so the handler refuses a turned one.
func TestStudyPrimerCardOffersAlreadyKnownOnlyOnTheFront(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-1", BatchID: "batch-1", ShowAnswer: true, OfferAlreadyKnown: true,
			Headword: "der Tisch", Gloss: "table", DiscardName: "Tisch", DiscardPartOfSpeech: "noun",
		},
		PrimerBatch: &studyBatchProgressView{Total: 1, Current: true},
	}
	page := renderStudyPage(t, view)

	assert.NotContains(t, page, `id="study-primer-already-known"`, "a turned card does not offer Already known")
	assert.Contains(t, page, `name="turned" value="1"`, "the rendered answer side is carried by the forms")

	repeat := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-1", BatchID: "batch-1", ShowAnswer: false, OfferAlreadyKnown: false,
			Headword: "der Tisch", Gloss: "table", DiscardName: "Tisch", DiscardPartOfSpeech: "noun",
		},
		PrimerBatch: &studyBatchProgressView{Total: 1, Current: true},
	}
	repeatPage := renderStudyPage(t, repeat)
	assert.NotContains(t, repeatPage, `id="study-primer-already-known"`, "an Again repeat does not offer the claim again")
	assert.Contains(t, repeatPage, `id="study-primer-discard-front"`, "the repeat still offers Discard")
}

// TestStudyPrimerCardLoadsItsOwnGlossOnlyView checks the loader reads the
// material's Gloss, the dictionary's article and forms line, and the New-word
// reason, and carries none of the material's sentence.
func TestStudyPrimerCardLoadsItsOwnGlossOnlyView(t *testing.T) {
	t.Parallel()
	tisch := primerWord("tisch")
	store := &primerStudyStore{
		material: map[string]domain.StudyMaterial{"material-1": {
			ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table",
			Sentence: "Der Tisch ist aus Holz.", SentenceTranslation: "The table is wooden.", BookID: "book-reading",
		}},
		placement: domain.StudyPlacement{Tier: domain.StudyTierUpcomingCurrent, UpcomingCount: 12, BookID: "book-reading"},
	}
	lexicon := formsLexicon{entry: enrichment.LexicalEntry{Article: "der", Plural: "Tische"}, found: true}
	h := newPrimerTestHandler(lexicon)
	view := &studyPageView{Language: "de"}
	card := domain.StudyPrimerCard{ID: "card-1", BatchID: "batch-1", StudyItem: tisch, MaterialID: "material-1"}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	require.NotNil(t, view.PrimerCard)
	primer := view.PrimerCard
	assert.Equal(t, "der Tisch", primer.Headword)
	assert.Equal(t, "der Tisch, die Tische", primer.Forms)
	assert.Equal(t, "table", primer.Gloss)
	assert.Equal(t, "Noun", primer.PartOfSpeech)
	assert.True(t, primer.OfferAlreadyKnown, "an unanswered card offers Already known")
	require.NotNil(t, primer.Reason)
	assert.Equal(t, 12, primer.Reason.Count)
	assert.NotContains(t, primer.Gloss, "Holz")

	card.FirstAnswer = domain.StudyPrimerAnswerAgain
	view = &studyPageView{Language: "de"}
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	assert.False(t, view.PrimerCard.OfferAlreadyKnown, "an Again repeat does not offer Already known")

	// The server records the turn, so the loader shows the back even on a plain
	// page load and stops offering the recognition claim (ADR 0190 §5, §10).
	card = domain.StudyPrimerCard{ID: "card-1", BatchID: "batch-1", StudyItem: tisch, MaterialID: "material-1", RevealedAt: primerTestNow}
	view = &studyPageView{Language: "de"}
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	assert.True(t, view.PrimerCard.ShowAnswer, "a revealed card keeps its back")
	assert.False(t, view.PrimerCard.OfferAlreadyKnown, "a revealed card does not offer Already known")
}

// TestStudyPrimerRevealRecordsTheTurn checks the Show answer action posts to the
// server, which records the turn for a card its session holds (ADR 0190 §5,
// §10). A form with no session changes nothing.
func TestStudyPrimerRevealRecordsTheTurn(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		session: domain.StudyPrimerBatch{ID: "session-1"},
		cards:   []domain.StudyPrimerCard{{ID: "card-1", BatchID: "session-1"}},
	}
	h := newPrimerTestHandler(nil)
	post := func(store *primerStudyStore, values url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/reveals", strings.NewReader(values.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(primerCSRFCookie())
		response := httptest.NewRecorder()
		h.revealStudyPrimerCard(store, response, request)
		return response
	}

	response := post(store, url.Values{
		"language": {"de"}, "card": {"card-1"}, studyPrimerSessionParam: {"session-1"},
		"csrf_token": {strings.Repeat("x", 32)},
	})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.revealedID)

	refused := &primerStudyStore{}
	response = post(refused, url.Values{
		"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)},
	})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, refused.revealedID, "a form with no Priming session reveals nothing")
}

// TestStudyPrimerPreparingLeavesOutWordsTheLaneStoppedTrying checks the session's
// count of the words still being prepared: it drops the words whose pending
// material was already tried against this Primer source without a passing
// sentence, and it counts the session ledger's span (ADR 0190 §3, §8).
func TestStudyPrimerPreparingLeavesOutWordsTheLaneStoppedTrying(t *testing.T) {
	t.Parallel()
	source := domain.StudyPrimerSource{BookID: "book-1"}
	ready := primerWord("bereit")
	pending := primerWord("wartend")
	stopped := primerWord("aufgegeben")
	store := &primerStudyStore{
		signals: domain.StudyPrimerSignals{
			Source: source,
			Words: map[domain.StudyItem]domain.StudyPrimerSignal{
				ready: {Count: 2, First: 0}, pending: {Count: 2, First: 1}, stopped: {Count: 2, First: 2},
			},
		},
		todayMaterial: []domain.StudyMaterial{
			{ID: "material-ready", StudyItem: ready, State: domain.StudyMaterialReady},
			{ID: "material-pending", StudyItem: pending, State: domain.StudyMaterialPending},
			{
				ID: "material-stopped", StudyItem: stopped, State: domain.StudyMaterialPending,
				ReadingEvidenceFingerprint: domain.StudyPrimerSourceFingerprint(source),
			},
		},
	}
	h := newPrimerTestHandler(nil)

	preparing, err := h.studyPrimerPreparing(t.Context(), store, "owner", "de", domain.PrimerSpanLong)

	require.NoError(t, err)
	assert.Equal(t, 1, preparing, "only the word the lane can still prepare counts")
	assert.Equal(t, domain.PrimerSpanLong, store.signalsSpan, "the session ledger's span is counted")
}

// TestStudyPrimerAnswerRecordsTheAnswer checks Again and Got it reach the store
// with the card's first-answer state.
func TestStudyPrimerAnswerRecordsTheAnswer(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	form := url.Values{"language": {"de"}, "card": {"card-1"}, "grade": {"again"}, "csrf_token": {strings.Repeat("x", 32)}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.answerPrimerCard(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.answeredID)
	assert.Equal(t, domain.StudyGradeAgain, store.answered)
}

// TestStudyPrimerAlreadyKnownPreScreensTheCard checks the front-only answer
// reaches the pre-screen write from a Priming session and returns with its Undo
// offered, while a turned card, a form with no session and a session that does
// not hold the card are refused without a write (ADR 0190 §5).
func TestStudyPrimerAlreadyKnownPreScreensTheCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		session: domain.StudyPrimerBatch{ID: "session-1"},
		cards:   []domain.StudyPrimerCard{{ID: "card-1", BatchID: "session-1"}},
	}
	h := newPrimerTestHandler(nil)
	form := url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)},
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.answerPrimerCard(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.preScreenedID)
	assert.Empty(t, store.answeredID, "Already known is not a grade")
	assert.Contains(t, response.Header().Get("Location"), studyPreScreenedParam+"=card-1")

	post := func(store *primerStudyStore, values url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(values.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(primerCSRFCookie())
		response := httptest.NewRecorder()
		h.answerPrimerCard(store, response, request)
		return response
	}

	refused := &primerStudyStore{}
	response = post(refused, url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"0"},
		studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)},
	})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, refused.preScreenedID, "a session that does not hold the card takes no Already known")

	response = post(refused, url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"0"},
		"csrf_token": {strings.Repeat("x", 32)},
	})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, refused.preScreenedID, "Already known is a Priming action, not a Today one")
	assert.Empty(t, refused.answeredID)

	refused = &primerStudyStore{session: domain.StudyPrimerBatch{ID: "session-1"}, cards: []domain.StudyPrimerCard{{ID: "card-1", BatchID: "session-1"}}}
	response = post(refused, url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"1"},
		studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)},
	})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, refused.preScreenedID, "a card the form says is turned takes no Already known")
	assert.Empty(t, refused.answeredID)
}

// TestStudyPrimerAlreadyKnownUndoTargetsTheCard checks the immediate Undo from
// a Priming session that holds the card reaches its own write and keeps the
// learner on the page, while a form with no session changes nothing.
func TestStudyPrimerAlreadyKnownUndoTargetsTheCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		session: domain.StudyPrimerBatch{ID: "session-1"},
		cards:   []domain.StudyPrimerCard{{ID: "card-1", BatchID: "session-1"}},
	}
	h := newPrimerTestHandler(nil)
	post := func(store *primerStudyStore, values url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/already-known/undo", strings.NewReader(values.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(primerCSRFCookie())
		response := httptest.NewRecorder()
		h.undoPreScreenStudyPrimerCard(store, response, request)
		return response
	}

	form := url.Values{"language": {"de"}, "card": {"card-1"}, studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)}}
	response := post(store, form)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.clearedID)

	unsessioned := &primerStudyStore{}
	response = post(unsessioned, url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, unsessioned.clearedID, "the Undo belongs to a Priming session")
}

// TestStudyPrimerUndoOfferIsOnlyForAnUndoableCard checks the page's Undo offer
// is read from the query and shown only in the Priming session that holds the
// card, while the card is still answered Already known and not completed.
func TestStudyPrimerUndoOfferIsOnlyForAnUndoableCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		undoable:     true,
		undoableCard: domain.StudyPrimerCard{ID: "card-1", BatchID: "session-1", StudyItem: primerWord("tisch")},
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?pre_screened=card-1", nil)
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", view))
	require.NotNil(t, view.PreScreened)
	assert.Equal(t, "card-1", view.PreScreened.CardID)
	assert.Equal(t, "Tisch (noun)", view.PreScreened.Name)

	otherSession := &studyPageView{Language: "de", PrimerSessionID: "session-2"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", otherSession))
	assert.Nil(t, otherSession.PreScreened, "the Undo belongs to the session that shows it")
	unsessioned := &studyPageView{Language: "de"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", unsessioned))
	assert.Nil(t, unsessioned.PreScreened, "Today's page no longer offers the Undo")

	store.undoable = false
	view = &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", view))
	assert.Nil(t, view.PreScreened, "a card that moved on offers no Undo")

	view = &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	require.NoError(t, h.loadPreScreenedUndo(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, "owner", view))
	assert.Nil(t, view.PreScreened)
}

// TestStudyPrimerCardRendersThePreScreenedUndo checks the Undo of an
// Already-known answer names the word and posts to its own route on the Priming
// page, where it shows on the next card and on the completion screen, and that
// Today no longer renders it (ADR 0190 §5).
func TestStudyPrimerCardRendersThePreScreenedUndo(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PrimerSessionID: "session-1", PrimerSessionTotal: 1,
		PreScreened: &studyPreScreenedView{CardID: "card-1", Name: "Tisch (noun)"},
	}
	var body bytes.Buffer
	require.NoError(t, StudyPrimingSessionPage(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	page := body.String()

	for _, shown := range []string{
		`id="study-pre-screened"`, `action="/study/primer/already-known/undo"`,
		`name="card" value="card-1"`, `Already known: Tisch (noun).`, `id="study-pre-screened-undo"`,
	} {
		assert.Contains(t, page, shown)
	}

	today := view
	today.PrimerSessionID, today.PrimerSessionTotal = "", 0
	assert.NotContains(t, renderStudyPage(t, today), `id="study-pre-screened"`,
		"Today no longer offers a Primer action")
}

// TestStudyPrimerCardTakesTheFocusLayout checks a Primer card is the focus
// layout's card, as a Priming session serves it (ADR 0190 §3).
func TestStudyPrimerCardTakesTheFocusLayout(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerCard:  &studyPrimerCardView{CardID: "card-1", Headword: "der Tisch", Gloss: "table"},
		PrimerBatch: &studyBatchProgressView{Total: 1, Current: true},
	}
	require.True(t, studyFocused(view))
	page := renderStudyPage(t, view)
	assert.Contains(t, page, `id="study-primer-heading"`)
	assert.Contains(t, page, `id="study-batch-progress"`)
	assert.NotContains(t, page, `id="study-primer-batch-heading"`, "Today offers no Primer batch")
}

// TestStudyPrimerAnswersAreRefusedWithTheWrongCSRF keeps the actions behind the
// same form protection as every other Study action.
func TestStudyPrimerAnswersAreRefusedWithTheWrongCSRF(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	form := url.Values{"language": {"de"}, "card": {"card-1"}, "grade": {"again"}, "csrf_token": {"forged"}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.answerPrimerCard(store, response, request)
	assert.Equal(t, http.StatusForbidden, response.Code)
	assert.Empty(t, store.answeredID)
}

// TestStudyPrimerDiscardTakesTheWordOutOfTheRestOfTheSession checks a
// discarded word is not served again from its session, nothing replaces it, and
// Undo (the discard gone) returns the card where it was.
func TestStudyPrimerDiscardTakesTheWordOutOfTheRestOfTheSession(t *testing.T) {
	t.Parallel()
	tisch, fenster := primerWord("tisch"), primerWord("fenster")
	store := &primerStudyStore{
		cards: []domain.StudyPrimerCard{
			{ID: "card-tisch", BatchID: "session-1", StudyItem: tisch, MaterialID: "material-tisch"},
			{ID: "card-fenster", BatchID: "session-1", StudyItem: fenster, MaterialID: "material-fenster"},
		},
		material: map[string]domain.StudyMaterial{
			"material-tisch":   {ID: "material-tisch", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"},
			"material-fenster": {ID: "material-fenster", StudyItem: fenster, State: domain.StudyMaterialReady, Gloss: "window"},
		},
		placement: domain.StudyPlacement{Tier: domain.StudyTierFrequency},
		discards:  []domain.StudyDiscard{{ID: "discard-1", StudyItem: tisch}},
	}
	h := newPrimerTestHandler(nil)
	cards, err := h.loadStudyPrimerSessionCards(t.Context(), store, "owner", "de", "session-1")
	require.NoError(t, err)
	card, ok := domain.NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "card-fenster", card.ID, "the discarded word is not served")
	total, answered, _ := domain.StudyPrimerBatchProgress(cards, card.ID)
	assert.Equal(t, 1, total, "the session shrinks; nothing replaces the word")
	assert.Equal(t, 0, answered)

	// Undo deletes the discard; the card returns to its place in the session.
	store.discards = nil
	cards, err = h.loadStudyPrimerSessionCards(t.Context(), store, "owner", "de", "session-1")
	require.NoError(t, err)
	card, ok = domain.NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "card-tisch", card.ID, "Undo restores the card to the session")
	total, _, _ = domain.StudyPrimerBatchProgress(cards, card.ID)
	assert.Equal(t, 2, total)
}

// TestStudyPrimerDiscardHandlerOffersUndoOnTheNextCard checks the discard is
// written by vocabulary identity and redirects to the next card with the Undo
// offer; a stale or missing card, or a bad request, changes nothing more.
func TestStudyPrimerDiscardHandlerOffersUndoOnTheNextCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{discarded: domain.StudyDiscard{ID: "discard-1", StudyItem: primerWord("tisch")}}
	h := newPrimerTestHandler(nil)
	post := func(form url.Values) *httptest.ResponseRecorder {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/discards", strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		request.AddCookie(primerCSRFCookie())
		response := httptest.NewRecorder()
		h.discardStudyPrimerCard(store, response, request)
		return response
	}

	response := post(url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}})
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.discardedCard)
	assert.Contains(t, response.Header().Get("Location"), "discarded=discard-1", "the next card offers Undo")

	store.discardedCard = ""
	for _, err := range []error{domain.ErrStudyStale, domain.ErrNotFound} {
		store.discardErr = err
		response = post(url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}})
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.NotContains(t, response.Header().Get("Location"), "discarded=", "a refused discard offers no Undo")
	}
	store.discardErr = assert.AnError
	response = post(url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}})
	assert.Equal(t, http.StatusInternalServerError, response.Code, "a failed discard is not silently dropped")
	store.discardErr = nil

	response = post(url.Values{"language": {"de"}, "csrf_token": {strings.Repeat("x", 32)}})
	assert.Equal(t, http.StatusBadRequest, response.Code, "a discard with no card is not a discard")

	store.discardedCard = ""
	forged := url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {"forged"}}
	response = post(forged)
	assert.Equal(t, http.StatusForbidden, response.Code)
	assert.Empty(t, store.discardedCard)
}

// TestStudyPrimerDiscardUndoIsShownOnTheNextCard checks the next Primer card
// carries the Undo offer of the discard just made.
func TestStudyPrimerDiscardUndoIsShownOnTheNextCard(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-2", BatchID: "batch-1",
			Headword: "Fenster", Gloss: "window", PartOfSpeech: "Noun",
			DiscardName: "Fenster", DiscardPartOfSpeech: "noun",
		},
		Discarded: &studyDiscardedView{DiscardID: "discard-1", Name: "Tisch (noun)"},
	}
	page := renderStudyPage(t, view)
	assert.Contains(t, page, `id="study-discarded"`)
	assert.Contains(t, page, `action="/study/discards/discard-1/undo"`)
	assert.Contains(t, page, `Discarded Tisch (noun) everywhere.`)
	assert.Contains(t, page, `id="study-primer-headword"`, "the Undo offer sits above the next card")
}

// TestStudyPrimerDiscardReadFailure keeps a failed discard read from serving a
// session that would offer a discarded word.
func TestStudyPrimerDiscardReadFailure(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		cards:       []domain.StudyPrimerCard{{ID: "card-1", BatchID: "session-1", StudyItem: primerWord("tisch")}},
		discardsErr: assert.AnError,
	}
	h := newPrimerTestHandler(nil)
	_, err := h.loadStudyPrimerSessionCards(t.Context(), store, "owner", "de", "session-1")
	require.ErrorIs(t, err, assert.AnError)

	store.cardsErr = assert.AnError
	_, err = h.loadStudyPrimerSessionCards(t.Context(), store, "owner", "de", "session-1")
	require.ErrorIs(t, err, assert.AnError, "a failed card read serves nothing")
}

// TestPrimerSpanSelectionPropagatesCandidateReadFailure ensures a candidate
// read error fails the selection rather than silently ranking with zero counts.
func TestPrimerSpanSelectionPropagatesCandidateReadFailure(t *testing.T) {
	t.Parallel()
	tisch := primerWord("tisch")
	store := &primerStudyStore{
		signals: domain.StudyPrimerSignals{
			Source: domain.StudyPrimerSource{BookID: "book-reading"},
			Words:  map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2, First: 1}},
		},
		todayMaterial: []domain.StudyMaterial{{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady}},
		candidatesErr: assert.AnError,
	}
	h := newPrimerTestHandler(nil)
	_, _, _, err := h.primerSpanSelection(t.Context(), store, newPrimerDay("owner", "de"), nil, domain.PrimerSpanDefault)
	require.ErrorIs(t, err, assert.AnError)
}

// TestStudyWorkLeftStopsAtTheFirstRuleKeepingTodayOpen checks that the Study
// overview stops checking the batch offer as soon as an earlier rule already
// keeps Today open (#3677).
func TestStudyWorkLeftStopsAtTheFirstRuleKeepingTodayOpen(t *testing.T) {
	t.Parallel()
	lang := domain.StudyPriorityLanguage{Language: "de", Name: "German", Served: true, Status: domain.StudyStatusAcquiring}
	tisch := primerWord("tisch")
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/study", nil)

	t.Run("due reviews short-circuit before progress and the batch", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 2, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Zero(t, store.progressReads)
		assert.Zero(t, store.streamReads)
	})

	t.Run("unintroduced words short-circuit before the batch", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{
			progress: []domain.StudyProgress{{
				StudyItem:    tisch,
				IntroducedAt: primerTestNow,
				Memory:       domain.StudyMemory{State: domain.StudyStateNew},
			}},
		}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Zero(t, store.streamReads)
	})

	t.Run("an open New-word batch keeps Today open", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{
			todayMaterial: []domain.StudyMaterial{{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady}},
			stream:        domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: tisch, Occurrences: 5}}},
		}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Equal(t, 1, store.streamReads)
	})

	t.Run("nothing due and no batch leaves Today done", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.False(t, left)
	})
}
