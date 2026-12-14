package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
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
	ledger        domain.StudyPrimerBatchLedger
	placement     domain.StudyPlacement
	placements    int
	signalsReads  int
	signalsSpan   int
	offered       domain.StudyPrimerBatch
	takenBatch    string
	takenWords    []domain.StudyBatchItem
	takeErr       error
	declined      string
	declineErr    error
	answered      domain.StudyGrade
	answeredID    string
	answerErr     error
	preScreenedID string
	preScreenErr  error
	clearedID     string
	clearErr      error
	undoableCard  domain.StudyPrimerCard
	undoable      bool
	undoableErr   error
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

func (s *primerStudyStore) ListStudyPrimerCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return s.cards, s.cardsErr
}

func (s *primerStudyStore) ListStudyPrimerCardRecords(context.Context, string, string) ([]domain.StudyPrimerCardRecord, error) {
	return s.records, nil
}

func (s *primerStudyStore) StudyPrimerBatchLedger(context.Context, string, string, string) (domain.StudyPrimerBatchLedger, error) {
	return s.ledger, nil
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

func (s *primerStudyStore) RecordStudyPrimerBatchOffer(context.Context, string, string, string, time.Time) (domain.StudyPrimerBatch, error) {
	return s.offered, nil
}

func (s *primerStudyStore) TakeStudyPrimerBatch(_ context.Context, _, _ string, _ time.Time, _ int, batchID string, words []domain.StudyBatchItem) (domain.StudyPrimerBatch, error) {
	s.takenBatch, s.takenWords = batchID, words
	return domain.StudyPrimerBatch{ID: batchID, Outcome: domain.StudyPrimerBatchTaken}, s.takeErr
}

func (s *primerStudyStore) DeclineStudyPrimerBatch(_ context.Context, _, _ string, _ time.Time, _ int, batchID string) error {
	s.declined = batchID
	return s.declineErr
}

func (s *primerStudyStore) AnswerStudyPrimerCard(_ context.Context, _, _, cardID string, answer domain.StudyGrade, _ time.Time) error {
	s.answeredID, s.answered = cardID, answer
	return s.answerErr
}

func (s *primerStudyStore) PreScreenStudyPrimerCard(_ context.Context, _, _, cardID string, _ time.Time) error {
	s.preScreenedID = cardID
	return s.preScreenErr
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
// spans the New-word batch, its holds, the frequency floor and Primer, so the
// fake embeds that union and overrides only the reads the rules make.
type studyWorkStore struct {
	studyWorkLeftStore
	progress      []domain.StudyProgress
	progressReads int
	stream        domain.StudyStream
	streamReads   int
	signals       domain.StudyPrimerSignals
	signalsReads  int
	cards         []domain.StudyPrimerCard
	batchLedger   domain.StudyBatchLedger
	ledger        domain.StudyPrimerBatchLedger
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

func (s *studyWorkStore) StudyFrequencyTable(string) domain.StudyFrequencyTable { return nil }

func (s *studyWorkStore) ListStudyPrimerCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return s.cards, nil
}

func (s *studyWorkStore) StudyPrimerBatchLedger(context.Context, string, string, string) (domain.StudyPrimerBatchLedger, error) {
	return s.ledger, nil
}

func (s *studyWorkStore) StudyPrimerSignals(context.Context, string, string, int) (domain.StudyPrimerSignals, error) {
	s.signalsReads++
	return s.signals, nil
}

func (s *studyWorkStore) IdentityEncounters(context.Context, string, []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	return map[domain.LookupIdentity]domain.EncounterStats{}, nil
}

func (s *studyWorkStore) IdentityLookupCounts(context.Context, string, string, []domain.StudyItem) (map[domain.StudyItem]int64, error) {
	return map[domain.StudyItem]int64{}, nil
}

func (s *studyWorkStore) ListStudyCandidatesAmong(context.Context, string, string, []domain.StudyItem) ([]domain.StudyCandidate, error) {
	return s.stream.Candidates, nil
}

func (s *studyWorkStore) ListStudyPrimerCardRecords(context.Context, string, string) ([]domain.StudyPrimerCardRecord, error) {
	return nil, nil
}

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
}

// TestStudyPrimerOfferIsTheRankedReadyWords checks the offer reads the Primer
// span, skips an unmet-but-not-ready word, and ranks count then first
// occurrence.
func TestStudyPrimerOfferIsTheRankedReadyWords(t *testing.T) {
	t.Parallel()
	tisch, fenster, garten := primerWord("tisch"), primerWord("fenster"), primerWord("garten")
	store := &primerStudyStore{
		signals: domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{
			tisch: {Count: 3, First: 2}, fenster: {Count: 2, First: 5}, garten: {Count: 2, First: 1},
		}},
		todayMaterial: []domain.StudyMaterial{
			{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady},
			{ID: "m-fenster", StudyItem: fenster, State: domain.StudyMaterialReady},
			{ID: "m-garten", StudyItem: garten, State: domain.StudyMaterialPending},
		},
		stream: domain.StudyStream{Candidates: []domain.StudyCandidate{
			{StudyItem: tisch, Occurrences: 3}, {StudyItem: fenster, Occurrences: 4}, {StudyItem: garten, Occurrences: 5},
		}},
	}
	h := newPrimerTestHandler(nil)
	batch, err := h.primerOfferBatch(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), nil)
	require.NoError(t, err)
	require.Equal(t, []domain.StudyBatchItem{
		{StudyItem: tisch, MaterialID: "m-tisch"},
		{StudyItem: fenster, MaterialID: "m-fenster"},
	}, batch, "the count ranks first, then the soonest first occurrence; a pending word is not offered")
	assert.Equal(t, 5000, store.signalsSpan, "Today keeps its legacy 5,000-token span")
}

// TestStudyPrimerOfferSkipsRetiredWordsAndTodaysBatch checks the offer's
// card-derived facts (ADR 0178 §5): a word first answered Got it on an earlier
// day is retired, and a word in today's batch is not offered again, while a
// word it does not name stays offerable.
func TestStudyPrimerOfferSkipsRetiredWordsAndTodaysBatch(t *testing.T) {
	t.Parallel()
	haus, hund, tisch := primerWord("haus"), primerWord("hund"), primerWord("tisch")
	store := &primerStudyStore{
		signals: domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{
			haus: {Count: 3, First: 1}, hund: {Count: 2, First: 2}, tisch: {Count: 2, First: 3},
		}},
		todayMaterial: []domain.StudyMaterial{
			{ID: "m-haus", StudyItem: haus, State: domain.StudyMaterialReady},
			{ID: "m-hund", StudyItem: hund, State: domain.StudyMaterialReady},
			{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady},
		},
		records: []domain.StudyPrimerCardRecord{
			{StudyItem: haus, StudyDay: "2026-11-24", FirstAnswer: domain.StudyPrimerAnswerGotIt},
			{StudyItem: hund, StudyDay: "2026-11-25", FirstAnswer: domain.StudyPrimerAnswerAgain},
		},
	}
	h := newPrimerTestHandler(nil)
	batch, err := h.primerOfferBatch(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), nil)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyBatchItem{{StudyItem: tisch, MaterialID: "m-tisch"}}, batch,
		"the retired word and today's batch word are not offered")
}

// TestStudyPrimerOfferOnlyUnderAcquiring checks a Maintaining language is never
// offered a Primer batch, and the offer read is not even made.
func TestStudyPrimerOfferOnlyUnderAcquiring(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de", Status: domain.StudyStatusMaintaining}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	served, err := h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.NoError(t, err)
	assert.False(t, served)
	assert.Zero(t, store.signalsReads, "no offer is computed under Maintaining")
}

// TestStudyPrimerIsDeferredForSourceEvidenceLanguages checks a Latin or Ancient
// Greek page offers no Primer batch, even with a Primer span and ready
// material, because their Primer cards are deferred (ADR 0178 §3).
func TestStudyPrimerIsDeferredForSourceEvidenceLanguages(t *testing.T) {
	t.Parallel()
	tisch := domain.WordItem("la", "bellum", "NOUN", "")
	store := &primerStudyStore{
		signals:       domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2}}},
		todayMaterial: []domain.StudyMaterial{{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady}},
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "la", Status: domain.StudyStatusAcquiring}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/la/study", nil)
	served, err := h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.NoError(t, err)
	assert.False(t, served)
	assert.Zero(t, store.signalsReads, "a source-evidence language's Primer step is not read")
	state, err := h.primerToday(t.Context(), store, newPrimerDay("owner", "la", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.False(t, state.Awaiting())
}

// TestStudyPrimerCardsAreServedAfterAStatusChange checks a taken batch is still
// served when the language became Maintaining after it was taken.
func TestStudyPrimerCardsAreServedAfterAStatusChange(t *testing.T) {
	t.Parallel()
	card := domain.StudyPrimerCard{ID: "card-1", BatchID: "batch-1", StudyItem: primerWord("tisch"), MaterialID: "material-1"}
	store := &primerStudyStore{
		cards:     []domain.StudyPrimerCard{card},
		material:  map[string]domain.StudyMaterial{"material-1": {ID: "material-1", Gloss: "table"}},
		placement: domain.StudyPlacement{Tier: domain.StudyTierFrequency},
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de", Status: domain.StudyStatusMaintaining}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	served, err := h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.NoError(t, err)
	assert.True(t, served, "the taken batch is served whatever the status now is")
	require.NotNil(t, view.PrimerCard)
	assert.Equal(t, "card-1", view.PrimerCard.CardID)
}

// TestStudyPrimerTakeAndDecline check the one-tap actions carry the offer's
// batch and, for a take, the words selected now.
func TestStudyPrimerTakeAndDecline(t *testing.T) {
	t.Parallel()
	tisch := primerWord("tisch")
	store := &primerStudyStore{
		signals:       domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2}}},
		todayMaterial: []domain.StudyMaterial{{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady}},
		ledger:        domain.StudyPrimerBatchLedger{},
	}
	h := newPrimerTestHandler(nil)
	take := url.Values{"language": {"de"}, "batch": {"batch-1"}, "csrf_token": {strings.Repeat("x", 32)}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/batches/take", strings.NewReader(take.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.takePrimerBatch(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "batch-1", store.takenBatch)
	assert.Equal(t, []domain.StudyBatchItem{{StudyItem: tisch, MaterialID: "material-1"}}, store.takenWords)

	decline := url.Values{"language": {"de"}, "batch": {"batch-1"}, "csrf_token": {strings.Repeat("x", 32)}}
	request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/batches/decline", strings.NewReader(decline.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response = httptest.NewRecorder()
	h.declinePrimerBatch(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "batch-1", store.declined)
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
// reaches the pre-screen write and returns with its Undo offered, while a card
// the form says is turned is refused without a write (ADR 0190 §5).
func TestStudyPrimerAlreadyKnownPreScreensTheCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	form := url.Values{"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"0"}, "csrf_token": {strings.Repeat("x", 32)}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.answerPrimerCard(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.preScreenedID)
	assert.Empty(t, store.answeredID, "Already known is not a grade")
	assert.Contains(t, response.Header().Get("Location"), studyPreScreenedParam+"=card-1")

	turned := url.Values{"language": {"de"}, "card": {"card-1"}, "grade": {"already-known"}, "turned": {"1"}, "csrf_token": {strings.Repeat("x", 32)}}
	request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/grades", strings.NewReader(turned.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	refused := &primerStudyStore{}
	response = httptest.NewRecorder()
	h.answerPrimerCard(refused, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, refused.preScreenedID, "a card the form says is turned takes no Already known")
	assert.Empty(t, refused.answeredID)
}

// TestStudyPrimerAlreadyKnownUndoTargetsTheCard checks the immediate Undo
// reaches its own write and keeps the learner on the page.
func TestStudyPrimerAlreadyKnownUndoTargetsTheCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{}
	h := newPrimerTestHandler(nil)
	form := url.Values{"language": {"de"}, "card": {"card-1"}, "csrf_token": {strings.Repeat("x", 32)}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/primer/already-known/undo", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.AddCookie(primerCSRFCookie())
	response := httptest.NewRecorder()
	h.undoPreScreenStudyPrimerCard(store, response, request)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "card-1", store.clearedID)
}

// TestStudyPrimerUndoOfferIsOnlyForAnUndoableCard checks the page's Undo offer
// is read from the query and shown only while the card is still answered
// Already known and not completed.
func TestStudyPrimerUndoOfferIsOnlyForAnUndoableCard(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		undoable:     true,
		undoableCard: domain.StudyPrimerCard{ID: "card-1", BatchID: "session-1", StudyItem: primerWord("tisch")},
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de"}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study?pre_screened=card-1", nil)
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", view))
	require.NotNil(t, view.PreScreened)
	assert.Equal(t, "card-1", view.PreScreened.CardID)
	assert.Equal(t, "Tisch (noun)", view.PreScreened.Name)

	otherSession := &studyPageView{Language: "de", PrimerSessionID: "session-2"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", otherSession))
	assert.Nil(t, otherSession.PreScreened, "the Undo belongs to the session that shows it")
	sameSession := &studyPageView{Language: "de", PrimerSessionID: "session-1"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", sameSession))
	require.NotNil(t, sameSession.PreScreened)

	store.undoable = false
	view = &studyPageView{Language: "de"}
	require.NoError(t, h.loadPreScreenedUndo(request, store, "owner", view))
	assert.Nil(t, view.PreScreened, "a card that moved on offers no Undo")

	view = &studyPageView{Language: "de"}
	require.NoError(t, h.loadPreScreenedUndo(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, "owner", view))
	assert.Nil(t, view.PreScreened)
}

// TestStudyPrimerCardRendersThePreScreenedUndo checks the Undo of an
// Already-known answer names the word and posts to its own route, so it shows
// on the next card and on the completion screen (ADR 0190 §5).
func TestStudyPrimerCardRendersThePreScreenedUndo(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PreScreened: &studyPreScreenedView{CardID: "card-1", Name: "Tisch (noun)"},
	}
	page := renderStudyPage(t, view)

	for _, shown := range []string{
		`id="study-pre-screened"`, `action="/study/primer/already-known/undo"`,
		`name="card" value="card-1"`, `Already known: Tisch (noun).`, `id="study-pre-screened-undo"`,
	} {
		assert.Contains(t, page, shown)
	}
}

// TestStudyPrimerTodayHoldsKeepGoingBack checks Keep going does not open while
// a taken Primer batch has cards to answer, and opens once they are done.
func TestStudyPrimerTodayHoldsKeepGoingBack(t *testing.T) {
	t.Parallel()
	card := domain.StudyPrimerCard{ID: "card-1", BatchID: "batch-1", StudyItem: primerWord("tisch")}
	store := &studyWorkStore{cards: []domain.StudyPrimerCard{card}}
	h := &Handler{}
	status := domain.StudyStatusAcquiring
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/keep-going", nil)
	_, open, err := h.studyKeepGoingReady(request, store, "owner", "de", status, nil, primerTestNow)
	require.NoError(t, err)
	assert.False(t, open, "Primer cards are Today's work and never Keep going's")

	store.cards = nil
	_, open, err = h.studyKeepGoingReady(request, store, "owner", "de", status, nil, primerTestNow)
	require.NoError(t, err)
	assert.True(t, open, "with no Primer work, Keep going opens as before")
}

// TestPrimerTodayReportsCardsAndOffers checks the work-left read counts a taken
// batch's cards and an undecided offer, and records neither.
func TestPrimerTodayReportsCardsAndOffers(t *testing.T) {
	t.Parallel()
	tisch := primerWord("tisch")
	store := &primerStudyStore{ledger: domain.StudyPrimerBatchLedger{}}
	h := newPrimerTestHandler(nil)
	state, err := h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.False(t, state.Awaiting(), "nothing is ready and nothing is on offer")

	store.signals = domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2}}}
	store.todayMaterial = []domain.StudyMaterial{{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady}}
	state, err = h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.True(t, state.OfferOnHand)

	store.ledger = domain.StudyPrimerBatchLedger{Declined: 1}
	state, err = h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.True(t, state.OfferOnHand, "a declined batch uses one of the day's places and the next offer follows")

	store.ledger = domain.StudyPrimerBatchLedger{Taken: domain.PrimerBatchesPerDay}
	state, err = h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.False(t, state.OfferOnHand, "the day's cap stops further offers")
}

// TestStudyPrimerOfferIsNotLimitedByTheBacklogBrake checks a review backlog that
// stops New-word batches still leaves the Primer offer, because a Primer batch
// adds no reviews (ADR 0178 §4).
func TestStudyPrimerOfferIsNotLimitedByTheBacklogBrake(t *testing.T) {
	t.Parallel()
	tisch := primerWord("tisch")
	store := &primerStudyStore{
		signals:       domain.StudyPrimerSignals{Source: domain.StudyPrimerSource{BookID: "book-reading"}, Words: map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2}}},
		todayMaterial: []domain.StudyMaterial{{ID: "material-1", StudyItem: tisch, State: domain.StudyMaterialReady}},
	}
	h := newPrimerTestHandler(nil)
	progress := make([]domain.StudyProgress, 0, domain.StudyBrakeNoBatchForecast)
	for i := range domain.StudyBrakeNoBatchForecast {
		progress = append(progress, domain.StudyProgress{
			StudyItem: domain.WordItem("de", "due-"+strconv.Itoa(i), "NOUN", ""),
			Memory:    domain.StudyMemory{State: domain.StudyStateReview, Due: primerTestNow.Add(-time.Hour)},
		})
	}
	require.Zero(t, domain.StudyBatchesAllowed(domain.StudyStatusAcquiring, domain.StudyForecast(progress, primerTestNow)),
		"the backlog brake leaves no New-word batch")
	state, err := h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, progress)
	require.NoError(t, err)
	assert.True(t, state.OfferOnHand, "the Primer offer does not read the backlog brake")
}

// TestStudyPrimerLoadIsNotPartOfTheOrdinaryPage checks a Primer card takes the
// focus layout and a Primer offer does too.
func TestStudyPrimerLoadIsNotPartOfTheOrdinaryPage(t *testing.T) {
	t.Parallel()
	view := studyPageView{
		Language: "de", Available: true, Finished: true,
		PrimerOffer: &studyPrimerOfferView{BatchID: "batch-1", Words: 10},
	}
	require.True(t, studyFocused(view))
	page := renderStudyPage(t, view)
	assert.Contains(t, page, `id="study-primer-batch-heading"`)
	assert.Contains(t, page, `10 words from your upcoming reading are ready to learn.`)
	assert.Contains(t, page, `action="/study/primer/batches/take"`)
	assert.Contains(t, page, `action="/study/primer/batches/decline"`)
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

// TestStudyPrimerDiscardTakesTheWordOutOfTheRestOfTheBatch checks a discarded
// word is not served again from its taken batch, nothing replaces it, and Undo
// (the discard gone) returns the card where it was.
func TestStudyPrimerDiscardTakesTheWordOutOfTheRestOfTheBatch(t *testing.T) {
	t.Parallel()
	tisch, fenster := primerWord("tisch"), primerWord("fenster")
	store := &primerStudyStore{
		cards: []domain.StudyPrimerCard{
			{ID: "card-tisch", BatchID: "batch-1", StudyItem: tisch, MaterialID: "material-tisch"},
			{ID: "card-fenster", BatchID: "batch-1", StudyItem: fenster, MaterialID: "material-fenster"},
		},
		material: map[string]domain.StudyMaterial{
			"material-tisch":   {ID: "material-tisch", StudyItem: tisch, State: domain.StudyMaterialReady, Gloss: "table"},
			"material-fenster": {ID: "material-fenster", StudyItem: fenster, State: domain.StudyMaterialReady, Gloss: "window"},
		},
		placement: domain.StudyPlacement{Tier: domain.StudyTierFrequency},
		discards:  []domain.StudyDiscard{{ID: "discard-1", StudyItem: tisch}},
		ledger:    domain.StudyPrimerBatchLedger{Taken: 1},
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de", Status: domain.StudyStatusAcquiring}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	served, err := h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.NoError(t, err)
	require.True(t, served)
	require.NotNil(t, view.PrimerCard)
	assert.Equal(t, "card-fenster", view.PrimerCard.CardID, "the discarded word is not served")
	require.NotNil(t, view.PrimerBatch)
	assert.Equal(t, 1, view.PrimerBatch.Total, "the batch shrinks; nothing replaces the word")
	assert.Equal(t, 0, view.PrimerBatch.Answered)

	state, err := h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.NoError(t, err)
	assert.True(t, state.CardsOutstanding, "the word still to answer is Today's work")

	// Undo deletes the discard; the card returns to its place in the batch.
	store.discards = nil
	view = &studyPageView{Language: "de", Status: domain.StudyStatusAcquiring}
	served, err = h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.NoError(t, err)
	require.True(t, served)
	require.NotNil(t, view.PrimerCard)
	assert.Equal(t, "card-tisch", view.PrimerCard.CardID, "Undo restores the card to the batch")
	require.NotNil(t, view.PrimerBatch)
	assert.Equal(t, 2, view.PrimerBatch.Total)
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
// batch that would offer a discarded word.
func TestStudyPrimerDiscardReadFailure(t *testing.T) {
	t.Parallel()
	store := &primerStudyStore{
		cards:       []domain.StudyPrimerCard{{ID: "card-1", BatchID: "batch-1", StudyItem: primerWord("tisch")}},
		discardsErr: assert.AnError,
	}
	h := newPrimerTestHandler(nil)
	view := &studyPageView{Language: "de", Status: domain.StudyStatusAcquiring}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)
	_, err := h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.ErrorIs(t, err, assert.AnError)
	_, err = h.primerToday(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), domain.StudyStatusAcquiring, nil)
	require.ErrorIs(t, err, assert.AnError)

	store.cardsErr = assert.AnError
	_, err = h.loadStudyPrimer(request, store, "owner", view, nil, primerTestNow)
	require.ErrorIs(t, err, assert.AnError, "a failed card read serves nothing")
}

// TestStudyPrimerOfferPropagatesCandidateReadFailure ensures a candidate read
// error fails the Primer offer rather than silently ranking with zero counts.
func TestStudyPrimerOfferPropagatesCandidateReadFailure(t *testing.T) {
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
	_, err := h.primerOfferBatch(t.Context(), store, newPrimerDay("owner", "de", primerTestNow), nil)
	require.ErrorIs(t, err, assert.AnError)
}

// TestStudyWorkLeftSkipsUnneededUpcomingReads checks that the Study overview
// stops checking batch and Primer offers as soon as an earlier rule already
// keeps Today open (#3677).
func TestStudyWorkLeftSkipsUnneededUpcomingReads(t *testing.T) {
	t.Parallel()
	lang := domain.StudyPriorityLanguage{Language: "de", Name: "German", Served: true, Status: domain.StudyStatusAcquiring}
	tisch := primerWord("tisch")
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/study", nil)

	t.Run("due reviews short-circuit before progress, batch and Primer reads", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 2, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Zero(t, store.progressReads)
		assert.Zero(t, store.streamReads)
		assert.Zero(t, store.signalsReads)
	})

	t.Run("unintroduced words short-circuit before batch and Primer reads", func(t *testing.T) {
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
		assert.Zero(t, store.signalsReads)
	})

	t.Run("an open New-word batch skips the Primer read", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{
			todayMaterial: []domain.StudyMaterial{{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady}},
			stream:        domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: tisch, Occurrences: 5}}},
			signals: domain.StudyPrimerSignals{
				Source: domain.StudyPrimerSource{BookID: "book-reading"},
				Words:  map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2, First: 1}},
			},
		}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Equal(t, 1, store.streamReads)
		assert.Zero(t, store.signalsReads, "an undecided New-word batch already keeps Today open")
	})

	t.Run("when no New-word batch holds Today open, Primer decides", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{
			batchLedger:   domain.StudyBatchLedger{Declined: 1},
			todayMaterial: []domain.StudyMaterial{{ID: "m-tisch", StudyItem: tisch, State: domain.StudyMaterialReady}},
			stream:        domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: tisch, Occurrences: 5}}},
			signals: domain.StudyPrimerSignals{
				Source: domain.StudyPrimerSource{BookID: "book-reading"},
				Words:  map[domain.StudyItem]domain.StudyPrimerSignal{tisch: {Count: 2, First: 1}},
			},
		}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.True(t, left)
		assert.Equal(t, 1, store.signalsReads)
	})

	t.Run("nothing due, no batch and no Primer leaves Today done", func(t *testing.T) {
		t.Parallel()
		store := &studyWorkStore{}
		h := &Handler{}
		left, err := h.studyWorkLeft(request, store, "owner", lang, 0, primerTestNow)
		require.NoError(t, err)
		assert.False(t, left)
		assert.Equal(t, 1, store.signalsReads)
	})
}
