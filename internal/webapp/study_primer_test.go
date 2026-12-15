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
	takenCardID   string
	takeErr       error
	takeEmpty     bool
	materialReads int
	discards      []domain.StudyDiscard
	discardsErr   error
	discardedCard string
	discarded     domain.StudyDiscard
	discardErr    error

	checklistSession string
	checklistAnswer  domain.StudyPrimerChecklistAnswer
	checklistSkipped int
	checklistErr     error
}

func (s *primerStudyStore) RecordStudyPrimerChecklistPage(_ context.Context, _, _, sessionID string, answer domain.StudyPrimerChecklistAnswer) (int, error) {
	s.checklistSession, s.checklistAnswer = sessionID, answer
	return s.checklistSkipped, s.checklistErr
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

func (s *primerStudyStore) TakeStudyPrimerCardMaterial(_ context.Context, _, _, cardID string, _ time.Time) (domain.StudyPrimerCard, error) {
	s.takenCardID = cardID
	if s.takeErr != nil {
		return domain.StudyPrimerCard{}, s.takeErr
	}
	for i := range s.cards {
		if s.cards[i].ID != cardID {
			continue
		}
		if s.takeEmpty {
			return s.cards[i], nil
		}
		if s.cards[i].MaterialID == "" {
			for _, item := range s.todayMaterial {
				if item.StudyItem == s.cards[i].StudyItem && item.State == domain.StudyMaterialReady {
					s.cards[i].MaterialID = item.ID
					break
				}
			}
		}
		return s.cards[i], nil
	}
	return domain.StudyPrimerCard{}, domain.ErrNotFound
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
	s.materialReads++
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

// renderComingUpCardStep renders one Coming-up card step directly.
func renderComingUpCardStep(t *testing.T, view studyPageView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyChecklistComingUpCardStep("csrf", view).Render(t.Context(), &body))
	return body.String()
}

// TestStudyChecklistComingUpCardStepIsTheWordAndItsNotes renders the card
// step's Primer card: headword with article, reason, Gloss, part-of-speech and
// forms line, never the material's sentence, translation, encounter line or
// Book; the new Checklist actions carry the session and never offer Already
// known (ADR 0191 §6).
func TestStudyChecklistComingUpCardStepIsTheWordAndItsNotes(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerSessionID: "session-1",
		PrimerCard: &studyPrimerCardView{
			CardID: "card-1", BatchID: "session-1", ShowAnswer: false, OfferAlreadyKnown: true,
			Headword: "der Tisch", Gloss: "table", PartOfSpeech: "Noun", Forms: "der Tisch, die Tische",
			Reason:      &studyCardReason{Count: 12, BookTitle: "Study reading", Language: "de"},
			DiscardName: "Tisch", DiscardPartOfSpeech: "noun",
		},
	}
	page := renderComingUpCardStep(t, view)

	for _, shown := range []string{
		`id="study-primer-headword"`, `>der Tisch<`, `Coming up 12× in <em lang="de">Study reading</em>`,
		`id="study-primer-gloss"`, `>table<`, `id="study-primer-pos"`, `>Noun<`, `der Tisch, die Tische`,
		`action="/study/checklist/coming-up/cards/grades"`, `study-grade--again`, `study-grade--got-it`,
		`action="/study/checklist/coming-up/cards/discards"`, `id="study-primer-discard"`,
		`action="/study/checklist/coming-up/cards/reveals"`,
		`Never study <strong lang="de">Tisch</strong> (noun)<span class="sr-only"> everywhere</span>`,
		`<div class="study-card__back" data-study-answer hidden>`, `Show answer`,
		`name="session" value="session-1"`,
	} {
		assert.Contains(t, page, shown)
	}
	for _, hidden := range []string{
		"study-card__sentence", "study-card__translation", "data-study-encounters", ">From <",
		"Something wrong with this card?",
		"data-study-primer-already-known", `id="study-primer-already-known"`, `value="already-known"`,
		`id="study-pre-screened"`, `name="turned"`,
	} {
		assert.NotContains(t, page, hidden, "a Coming-up card carries %q", hidden)
	}
}

// TestStudyChecklistComingUpCardStepNeverOffersAlreadyKnown holds ADR 0191 §6:
// before or after reveal, and on a repeat front, the card offers no Already
// known and no pre-screen undo; the repeat still shows Discard and reveal.
func TestStudyChecklistComingUpCardStepNeverOffersAlreadyKnown(t *testing.T) {
	t.Parallel()
	for name, showAnswer := range map[string]bool{"front": false, "revealed": true, "again repeat": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := studyPageView{
				Language: "de", LanguageLabel: "German", Available: true, Finished: true,
				PrimerSessionID: "session-1",
				PrimerCard: &studyPrimerCardView{
					CardID: "card-1", BatchID: "session-1", ShowAnswer: showAnswer, OfferAlreadyKnown: true,
					Headword: "der Tisch", Gloss: "table", DiscardName: "Tisch", DiscardPartOfSpeech: "noun",
				},
			}
			page := renderComingUpCardStep(t, view)
			assert.NotContains(t, page, `study-primer-already-known`)
			assert.NotContains(t, page, `study-pre-screened`)
			assert.NotContains(t, page, `value="already-known"`)
			if showAnswer {
				assert.NotContains(t, page, `data-study-answer hidden`, "a revealed back stays shown")
				assert.Contains(t, page, `id="study-primer-gloss"`)
			} else {
				assert.Contains(t, page, `id="study-primer-discard-front"`, "the front still offers Discard")
				assert.Contains(t, page, `action="/study/checklist/coming-up/cards/reveals"`)
			}
		})
	}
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

// checklistCardStepStore is a guarded card-step fake: one checked eligible
// card with its taken material in a taken session.
func checklistCardStepStore() *primerStudyStore {
	tisch := primerWord("tisch")
	return &primerStudyStore{
		session: domain.StudyPrimerBatch{ID: "session-1", Outcome: domain.StudyPrimerBatchTaken, Span: domain.PrimerSpanDefault},
		cards: []domain.StudyPrimerCard{{
			ID: "card-1", BatchID: "session-1", StudyItem: tisch, MaterialID: "material-1", CheckedAt: primerTestNow,
		}},
		signals: domain.StudyPrimerSignals{
			Source: domain.StudyPrimerSource{BookID: "book-1"},
			Words:  map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2, First: 0}},
		},
		todayMaterial: []domain.StudyMaterial{{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"}},
		material:      map[string]domain.StudyMaterial{"material-1": {ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"}},
		placement:     domain.StudyPlacement{Tier: domain.StudyTierFrequency},
	}
}

func cardActionPost(t *testing.T, handler func(primerStore, http.ResponseWriter, *http.Request), store *primerStudyStore, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	handler(store, response, request)
	return response
}

// TestStudyChecklistComingUpRevealGuardsAndRecordsTheTurn checks the Show answer
// action posts to the new card-step route, which records the turn only for a
// checked card of a session whose Checklist pages are done. A form with no
// session, an unchecked card, or a session still on its Checklist pages changes
// nothing (ADR 0191 §3, §6).
func TestStudyChecklistComingUpRevealGuardsAndRecordsTheTurn(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	form := url.Values{
		"language": {"de"}, "card": {"card-1"}, studyPrimerSessionParam: {"session-1"},
		"csrf_token": {strings.Repeat("x", 32)},
	}
	store := checklistCardStepStore()
	response := cardActionPost(t, h.revealStudyChecklistComingUpCard, store, "/study/checklist/coming-up/cards/reveals", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.revealedID)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/checklist/coming-up/session?session=session-1")

	unsessioned := checklistCardStepStore()
	formNoSession := url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}}
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, unsessioned, "/study/checklist/coming-up/cards/reveals", formNoSession)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))
	assert.Empty(t, unsessioned.revealedID)

	unchecked := checklistCardStepStore()
	unchecked.cards[0].CheckedAt = time.Time{}
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, unchecked, "/study/checklist/coming-up/cards/reveals", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, unchecked.revealedID, "a card action never bypasses the Checklist pages")

	unserved := checklistCardStepStore()
	unserved.cards[0].MaterialID = ""
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, unserved, "/study/checklist/coming-up/cards/reveals", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, unserved.revealedID, "a card action never reaches a card that has not taken its material")

	early := checklistCardStepStore()
	early.cards = append(early.cards, domain.StudyPrimerCard{
		ID: "card-2", BatchID: "session-1", StudyItem: primerWord("fenster"),
	})
	early.signals.Words[primerWord("fenster")] = domain.StudyPrimerSignal{Count: 2, First: 1}
	early.todayMaterial = append(early.todayMaterial, domain.StudyMaterial{ID: "material-2", StudyItem: primerWord("fenster"), State: domain.StudyMaterialReady})
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, early, "/study/checklist/coming-up/cards/reveals", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, early.revealedID, "the card step has not begun while an unchecked eligible card remains")

	missing := checklistCardStepStore()
	missing.sessionErr = domain.ErrNotFound
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, missing, "/study/checklist/coming-up/cards/reveals", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))

	failed := checklistCardStepStore()
	failed.revealErr = assert.AnError
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, failed, "/study/checklist/coming-up/cards/reveals", form)
	assert.Equal(t, http.StatusInternalServerError, response.Code)

	readFailure := checklistCardStepStore()
	readFailure.cardsErr = assert.AnError
	response = cardActionPost(t, h.revealStudyChecklistComingUpCard, readFailure, "/study/checklist/coming-up/cards/reveals", form)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// TestStudyPrimerCardLoaderLeavesAWaiterWithNoMaterialUnloaded holds that a
// card with no material makes no material read and is not rendered as a card:
// the card step shows it as waiting instead (ADR 0191 §6).
func TestStudyPrimerCardLoaderLeavesAWaiterWithNoMaterialUnloaded(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de"}
	card := domain.StudyPrimerCard{ID: "card-1", BatchID: "batch-1", StudyItem: primerWord("tisch")}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study/checklist/coming-up/session", nil)
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	assert.Nil(t, view.PrimerCard)
	assert.Zero(t, store.materialReads, "a card with no material reads no Study material")
}

// TestStudyChecklistComingUpCardStepShowsPreparingCountInsteadOfACard holds the
// waiting-only state: with only waiting Not-yet cards left, the step shows how
// many are being prepared and no Primer card, and a served waiting card takes
// its material and keeps it across reloads (ADR 0191 §6).
func TestStudyChecklistComingUpCardStepShowsPreparingCountInsteadOfACard(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	tisch := primerWord("tisch")
	fenster := primerWord("fenster")
	store := &primerStudyStore{
		session: domain.StudyPrimerBatch{ID: "session-1", Outcome: domain.StudyPrimerBatchTaken, Span: domain.PrimerSpanDefault},
		cards: []domain.StudyPrimerCard{
			{ID: "card-1", BatchID: "session-1", StudyItem: tisch, CheckedAt: primerTestNow},
			{ID: "card-2", BatchID: "session-1", StudyItem: fenster, CheckedAt: primerTestNow},
		},
		signals: domain.StudyPrimerSignals{
			Source: domain.StudyPrimerSource{BookID: "book-1"},
			Words: map[domain.StudyItem]domain.StudyPrimerSignal{
				tisch: {Count: 2, First: 0}, fenster: {Count: 2, First: 1},
			},
		},
		todayMaterial: []domain.StudyMaterial{
			{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"},
			{ID: "material-2", StudyItem: fenster, State: domain.StudyMaterialPending},
		},
		material: map[string]domain.StudyMaterial{
			"material-1": {ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"},
		},
		placement: domain.StudyPlacement{Tier: domain.StudyTierFrequency},
	}
	// Only the waiting Not-yet card is left: the ready card is complete.
	store.cards[0].GotItAt = primerTestNow
	store.cards[0].FirstAnswer = domain.StudyPrimerAnswerGotIt

	view := studyChecklistComingUpSessionView{Page: studyPageView{
		Language: "de", LanguageLabel: "German", Available: true, Finished: true,
		PrimerSessionID: "session-1", PrimerSessionSpan: domain.PrimerSpanDefault, PrimerSessionTotal: 2,
		PrimerSessionPreparing: 1,
	}}
	assert.Equal(t, "1 being prepared", studyChecklistComingUpPreparingText(1))
	assert.Equal(t, "2 being prepared", studyChecklistComingUpPreparingText(2))

	// Drive the real card-step loader with the waiting card's material pending.
	stepCards := domain.StudyPrimerCardStepCards(store.cards, nil)
	queue := domain.StudyPrimerCardStepQueue(stepCards, store.todayMaterial, store.signals.Source)
	assert.Len(t, queue.Waiting, 1)
	view.Page.PrimerSessionPreparing = len(queue.Waiting)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study/checklist/coming-up/session?session=session-1", nil)
	require.NoError(t, h.loadStudyChecklistComingUpNextCard(request, store, "owner", "de", &view.Page, queue))
	assert.Nil(t, view.Page.PrimerCard, "while only waiting cards remain no card is shown")
	assert.Equal(t, 1, view.Page.PrimerSessionPreparing)
	assert.Empty(t, store.takenCardID, "no material is taken for a card still being prepared")

	// Once the word's material is ready, the card takes it and shows its Gloss.
	store.todayMaterial[1].State = domain.StudyMaterialReady
	store.todayMaterial[1].Gloss = "window"
	store.material["material-2"] = store.todayMaterial[1]
	queue = domain.StudyPrimerCardStepQueue(stepCards, store.todayMaterial, store.signals.Source)
	view = studyChecklistComingUpSessionView{Page: studyPageView{Language: "de", PrimerSessionID: "session-1"}}
	require.NoError(t, h.loadStudyChecklistComingUpNextCard(request, store, "owner", "de", &view.Page, queue))
	require.NotNil(t, view.Page.PrimerCard)
	assert.Equal(t, "card-2", store.takenCardID)
	require.NotNil(t, view.Page.PrimerBatch)
	assert.Equal(t, 2, view.Page.PrimerBatch.Total, "N of M keeps the completed ready card in progress")
	assert.Equal(t, 1, view.Page.PrimerBatch.Answered)

	// If the ready material vanished before the take, the card stays waiting.
	store.takeEmpty = true
	store.cards[1].MaterialID = ""
	view = studyChecklistComingUpSessionView{Page: studyPageView{Language: "de", PrimerSessionID: "session-1"}}
	require.NoError(t, h.loadStudyChecklistComingUpNextCard(request, store, "owner", "de", &view.Page, queue))
	assert.Nil(t, view.Page.PrimerCard)
	assert.Equal(t, 1, view.Page.PrimerSessionPreparing)
}

// TestStudyChecklistComingUpCardStepTakeFailureIsReported holds that a failed
// material take fails the session view rather than serving a card without its
// material.
func TestStudyChecklistComingUpCardStepTakeFailureIsReported(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	store := checklistCardStepStore()
	store.cards[0].MaterialID = ""
	store.takeErr = assert.AnError
	queue := domain.StudyPrimerCardStepQueue(store.cards, store.todayMaterial, store.signals.Source)
	require.Len(t, queue.Ready, 1)
	view := &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study/checklist/coming-up/session", nil)
	require.ErrorIs(t, h.loadStudyChecklistComingUpNextCard(request, store, "owner", "de", view, queue), assert.AnError)
	assert.Nil(t, view.PrimerCard)
}

// TestStudyPrimerAnswerRecordsTheAnswer checks Again and Got it reach the store
// with the card's first-answer state through the guarded card-step action.
func TestStudyPrimerAnswerRecordsTheAnswer(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	for grade, want := range map[string]domain.StudyGrade{"again": domain.StudyGradeAgain, "got-it": domain.StudyGradeGotIt} {
		store := checklistCardStepStore()
		form := url.Values{
			"language": {"de"}, "card": {"card-1"}, "grade": {grade},
			studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)},
		}
		response := cardActionPost(t, h.answerStudyChecklistComingUpCard, store, "/study/checklist/coming-up/cards/grades", form)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "card-1", store.answeredID)
		assert.Equal(t, want, store.answered)
	}
}

// TestStudyPrimerOldAlreadyKnownWritesNothing holds ADR 0191 §6: Already known
// is answered on the Coming-up Checklist page; the old card grade and old undo
// record nothing and return to the canonical session.
func TestStudyPrimerOldAlreadyKnownWritesNothing(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	store := checklistCardStepStore()
	form := url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"},
		studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)},
	}
	response := cardActionPost(t, h.answerStudyChecklistComingUpCard, store, "/study/primer/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/coming-up/session?session=session-1", response.Header().Get("Location"))
	assert.Empty(t, store.answeredID)
	assert.Empty(t, store.preScreenedID)

	undo := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/already-known/undo", strings.NewReader(url.Values{
		"language": {"de"}, "card": {"card-1"}, studyPrimerSessionParam: {"session-1"},
		"csrf_token": {strings.Repeat("x", 32)},
	}.Encode()))
	undo.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	undo.AddCookie(primerCSRFCookie())
	undoResponse := httptest.NewRecorder()
	h.retiredPrimerAlreadyKnownUndo(undoResponse, undo)
	require.Equal(t, http.StatusSeeOther, undoResponse.Code)
	assert.Equal(t, "/de/study/checklist/coming-up/session?session=session-1", undoResponse.Header().Get("Location"))
	assert.Empty(t, store.clearedID, "the old card-level pre-screen undo writes nothing")
}

// TestStudyPrimerCardStepLoadsItsOwnGlossOnlyView checks the card step's loader
// reads the material Gloss, dictionary article and forms line, and reason, with
// none of the material's sentence.
func TestStudyPrimerCardStepLoadsItsOwnGlossOnlyView(t *testing.T) {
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
	view := &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	card := domain.StudyPrimerCard{ID: "card-1", BatchID: "session-1", StudyItem: tisch, MaterialID: "material-1", CheckedAt: primerTestNow}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study/checklist/coming-up/session", nil)
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	require.NotNil(t, view.PrimerCard)
	primer := view.PrimerCard
	assert.Equal(t, "der Tisch", primer.Headword)
	assert.Equal(t, "der Tisch, die Tische", primer.Forms)
	assert.Equal(t, "table", primer.Gloss)
	assert.Equal(t, "Noun", primer.PartOfSpeech)
	require.NotNil(t, primer.Reason)
	assert.Equal(t, 12, primer.Reason.Count)
	assert.NotContains(t, primer.Gloss, "Holz")

	card = domain.StudyPrimerCard{ID: "card-1", BatchID: "session-1", StudyItem: tisch, MaterialID: "material-1", RevealedAt: primerTestNow, CheckedAt: primerTestNow}
	view = &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	require.NoError(t, h.loadStudyPrimerCard(request, store, "owner", view, card))
	assert.True(t, view.PrimerCard.ShowAnswer, "a revealed card keeps its back")
}

// TestStudyPrimerCardStepAnswersAreRefusedWithTheWrongCSRF keeps the actions
// behind the same form protection as every other Study action.
func TestStudyPrimerCardStepAnswersAreRefusedWithTheWrongCSRF(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	store := checklistCardStepStore()
	form := url.Values{
		"language": {"de"}, "card": {"card-1"}, "grade": {"again"},
		studyPrimerSessionParam: {"session-1"}, "csrf_token": {"forged"},
	}
	response := cardActionPost(t, h.answerStudyChecklistComingUpCard, store, "/study/checklist/coming-up/cards/grades", form)
	assert.Equal(t, http.StatusForbidden, response.Code)
	assert.Empty(t, store.answeredID)
}

// TestStudyPrimerDiscardUndoIsShownOnTheNextCard checks the next card of the
// card step carries the shared Discard Undo offer and the session field that
// returns Undo to the canonical session.
func TestStudyPrimerDiscardUndoIsShownOnTheNextCard(t *testing.T) {
	t.Parallel()
	view := studyChecklistComingUpSessionView{Page: studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PrimerSessionID: "session-1", PrimerSessionTotal: 2,
		PrimerCard: &studyPrimerCardView{
			CardID: "card-2", BatchID: "session-1",
			Headword: "Fenster", Gloss: "window", PartOfSpeech: "Noun",
			DiscardName: "Fenster", DiscardPartOfSpeech: "noun",
		},
		Discarded: &studyDiscardedView{DiscardID: "discard-1", Name: "Tisch (noun)"},
	}}
	var body bytes.Buffer
	require.NoError(t, StudyChecklistComingUpSession(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	page := body.String()
	assert.Contains(t, page, `id="study-discarded"`)
	assert.Contains(t, page, `action="/study/discards/discard-1/undo"`)
	assert.Contains(t, page, `Discarded Tisch (noun) everywhere.`)
	assert.Contains(t, page, `name="session" value="session-1"`, "Undo returns to the canonical session")
	assert.Contains(t, page, `id="study-primer-headword"`, "the Undo offer sits above the next card")
}

// TestStudyPrimerDiscardHandlerOffersUndoOnTheNextCard checks the discard is
// written through the guarded card-step action and redirects to the canonical
// session with the Undo offer; a stale or missing card changes nothing more.
func TestStudyPrimerDiscardHandlerOffersUndoOnTheNextCard(t *testing.T) {
	t.Parallel()
	h := newPrimerTestHandler(nil)
	post := func(store *primerStudyStore, form url.Values) *httptest.ResponseRecorder {
		return cardActionPost(t, h.discardStudyChecklistComingUpCard, store, "/study/checklist/coming-up/cards/discards", form)
	}
	form := url.Values{
		"language": {"de"}, "card": {"card-1"}, studyPrimerSessionParam: {"session-1"},
		"csrf_token": {strings.Repeat("x", 32)},
	}
	store := checklistCardStepStore()
	store.discarded = domain.StudyDiscard{ID: "discard-1", StudyItem: primerWord("tisch")}
	response := post(store, form)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.discardedCard)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/checklist/coming-up/session?")
	assert.Contains(t, response.Header().Get("Location"), "discarded=discard-1", "the next card offers Undo")

	for _, err := range []error{domain.ErrStudyStale, domain.ErrNotFound} {
		store = checklistCardStepStore()
		store.discardErr = err
		response = post(store, form)
		assert.Equal(t, http.StatusSeeOther, response.Code)
		assert.NotContains(t, response.Header().Get("Location"), "discarded=", "a refused discard offers no Undo")
	}
	store = checklistCardStepStore()
	store.discardErr = assert.AnError
	response = post(store, form)
	assert.Equal(t, http.StatusInternalServerError, response.Code, "a failed discard is not silently dropped")

	store = checklistCardStepStore()
	response = post(store, url.Values{"language": {"de"}, studyPrimerSessionParam: {"session-1"}, "csrf_token": {strings.Repeat("x", 32)}})
	assert.Equal(t, http.StatusBadRequest, response.Code, "a discard with no card is not a discard")
	assert.Empty(t, store.discardedCard)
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
