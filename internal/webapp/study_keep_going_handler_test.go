package webapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keepGoingHandlerNow is 09:00 on a Study day, the instant every Keep going
// handler test reasons at.
var keepGoingHandlerNow = time.Date(2026, time.November, 25, 9, 0, 0, 0, domain.StudyLocation())

// keepGoingEarlyWord is an Early review candidate: a non-Mature Review-state
// word due in five Study days, so Keep going may offer it and Today never does.
func keepGoingEarlyWord(lemma string, now time.Time) domain.StudyProgress {
	return domain.StudyProgress{
		ID:        "p-" + lemma,
		StudyItem: domain.WordItem("de", lemma, "NOUN", ""),
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Stability: 5, Difficulty: 5,
			ScheduledDays: 1, Reps: 6,
			Due: now.AddDate(0, 0, 5), LastReview: now.AddDate(0, 0, -5),
		},
	}
}

// loadedKeepGoingReason is the reason loadKeepGoingReason gives the card, over
// the library the reason may name Books from.
func loadedKeepGoingReason(t *testing.T, item domain.StudyProgress, reviewContext *domain.ReviewContext, reading domain.KeepGoingReading, books reasonBooks) *studyCardReason {
	t.Helper()
	h := &Handler{services: Services{Store: StoreDependencies{MyBooks: books}}}
	card := &studyCardView{}
	require.NoError(t, h.loadKeepGoingReason(t.Context(), "owner", "de", item, reviewContext, reading, keepGoingHandlerNow, card))
	return card.Reason
}

// renderedKeepGoingReason is an Early review card carrying the reason, drawn on
// the question side as Keep going draws it.
func renderedKeepGoingReason(t *testing.T, reason *studyCardReason) string {
	t.Helper()
	view := studySessionCardView()
	view.Card.Introduction = false
	view.Card.Reason = reason
	return renderStudyPage(t, view)
}

// Keep going says why it offered an Early review: the Started Book about to need
// the word most, else the Lookup count, else how many Study days until due. A
// Book that has left the library is not named; the reason falls through.
func TestStudyKeepGoingReasonNamesTheReadingEvidence(t *testing.T) {
	t.Parallel()
	word := keepGoingEarlyWord("anfang", keepGoingHandlerNow)
	other := keepGoingEarlyWord("zukunft", keepGoingHandlerNow)
	cases := []struct {
		name     string
		signals  domain.StudyReadingSignals
		shown    []string
		notShown []string
	}{
		{
			name:    "a word the Current reading is about to need names that Book",
			signals: domain.StudyReadingSignals{CurrentBookID: "book-reading", UpcomingCurrent: map[domain.StudyItem]int{word.StudyItem: 3}},
			shown:   []string{`Coming up 3× in <em lang="de">Study reading</em>`},
		},
		{
			name: "a word another Started Book is about to need names that Book",
			signals: domain.StudyReadingSignals{UpcomingOther: []domain.StudyBookUpcoming{{
				BookID: "book-other", Counts: map[domain.StudyItem]int{word.StudyItem: 2},
			}}},
			shown:    []string{`Coming up 2× in <em lang="de">Study other</em>`},
			notShown: []string{"Study reading"},
		},
		{
			name:     "a word with no reading evidence says when it is due",
			shown:    []string{"Due in 5 days"},
			notShown: []string{"Coming up", "You looked this up"},
		},
		{
			name: "a Current reading that is not about to need the word falls through to the due date",
			signals: domain.StudyReadingSignals{
				CurrentBookID:   "book-reading",
				UpcomingCurrent: map[domain.StudyItem]int{other.StudyItem: 3},
			},
			shown:    []string{"Due in 5 days"},
			notShown: []string{"Coming up", "You looked this up"},
		},
		{
			name:     "a word the learner looked up says so when no Book is about to need it",
			signals:  domain.StudyReadingSignals{LookupCounts: map[domain.StudyItem]int{word.StudyItem: 2}},
			shown:    []string{"You looked this up 2×"},
			notShown: []string{"Coming up"},
		},
		{
			name: "a Book that has left the library falls through to the Lookup count",
			signals: domain.StudyReadingSignals{
				CurrentBookID:   "book-missing",
				UpcomingCurrent: map[domain.StudyItem]int{word.StudyItem: 3},
				LookupCounts:    map[domain.StudyItem]int{word.StudyItem: 2},
			},
			shown:    []string{"You looked this up 2×"},
			notShown: []string{"Coming up"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reason := loadedKeepGoingReason(t, word, nil, domain.KeepGoingReading{Signals: tc.signals}, newWordReasonLibrary)
			require.NotNil(t, reason)
			page := renderedKeepGoingReason(t, reason)
			for _, text := range tc.shown {
				require.Contains(t, page, text)
			}
			for _, text := range tc.notShown {
				require.NotContains(t, page, text)
			}
		})
	}

	t.Run("an empty language tag takes the card's language", func(t *testing.T) {
		t.Parallel()
		reason := loadedKeepGoingReason(t, word, nil, domain.KeepGoingReading{Signals: domain.StudyReadingSignals{
			CurrentBookID:   "book-untagged",
			UpcomingCurrent: map[domain.StudyItem]int{word.StudyItem: 2},
		}}, newWordReasonLibrary)
		require.NotNil(t, reason)
		require.Equal(t, "de", reason.Language)
	})
}

// A ready Review context that shows a Distinct form is named before the word's
// reading evidence: the Started Book about to need the form most, or "New form"
// when none is (ADR 0165 decision 4).
func TestStudyKeepGoingReasonNamesTheDistinctFormTheContextShows(t *testing.T) {
	t.Parallel()
	word := keepGoingEarlyWord("haus", keepGoingHandlerNow)
	word.Memory.ScheduledDays = domain.MatureDays
	shown := domain.StudyEvidenceForms{word.StudyItem: {"haus": keepGoingHandlerNow}}
	reviewContext := &domain.ReviewContext{ProgressID: word.ID, Form: domain.StudyContextForm{Surface: "haeuser"}}

	t.Run("the Book about to need the form is named with its count", func(t *testing.T) {
		t.Parallel()
		reading := domain.KeepGoingReading{
			Shown: shown,
			Signals: domain.StudyReadingSignals{
				UpcomingForms: map[domain.StudyItem]domain.StudyUpcomingFormSet{
					word.StudyItem: {reviewContext.Form: {"book-reading": 1}},
				},
			},
		}
		reason := loadedKeepGoingReason(t, word, reviewContext, reading, newWordReasonLibrary)
		require.NotNil(t, reason)
		page := renderedKeepGoingReason(t, reason)
		require.Contains(t, page, `Coming up: "haeuser" 1× in <em lang="de">Study reading</em>`)
		require.NotContains(t, page, "New form:", "a form in upcoming text names the Book about to need it")
	})

	t.Run("no Started Book about to need the form says New form", func(t *testing.T) {
		t.Parallel()
		reason := loadedKeepGoingReason(t, word, reviewContext, domain.KeepGoingReading{Shown: shown}, newWordReasonLibrary)
		require.NotNil(t, reason)
		page := renderedKeepGoingReason(t, reason)
		require.Contains(t, page, `New form: "haeuser"`)
		require.NotContains(t, page, "Coming up", "no Started Book is about to need the form")
	})
}

// keepGoingReadingStore answers the two reads loadStudyKeepGoingReading makes and
// counts them. Every other read panics on the nil embedded interface.
type keepGoingReadingStore struct {
	StudyStore
	signals        domain.StudyReadingSignals
	candidates     []domain.StudyCandidate
	signalsReads   int
	candidateReads int
}

func (s *keepGoingReadingStore) StudyReadingSignals(context.Context, string, string) (domain.StudyReadingSignals, error) {
	s.signalsReads++
	return s.signals, nil
}

func (s *keepGoingReadingStore) ListStudyCandidatesAmong(_ context.Context, _, _ string, _ []domain.StudyItem) ([]domain.StudyCandidate, error) {
	s.candidateReads++
	return s.candidates, nil
}

// A Keep going pull reads the language-wide reading signals once, the one read
// that weights every candidate and explains the card, and the candidates'
// occurrences once.
func TestStudyKeepGoingReadsTheReadingSignalsOnce(t *testing.T) {
	t.Parallel()
	first := keepGoingEarlyWord("einmal", keepGoingHandlerNow)
	second := keepGoingEarlyWord("zweimal", keepGoingHandlerNow)
	store := &keepGoingReadingStore{candidates: []domain.StudyCandidate{{StudyItem: first.StudyItem, Occurrences: 3}}}
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}

	reading, err := h.loadStudyKeepGoingReading(t.Context(), "owner", "de", []domain.StudyProgress{first, second}, nil, nil, nil, keepGoingHandlerNow)
	require.NoError(t, err)
	assert.Equal(t, 1, store.signalsReads, "one language-wide read weights every candidate")
	assert.Equal(t, 1, store.candidateReads, "the card's occurrences are one read")
	assert.Equal(t, map[domain.StudyItem]int64{first.StudyItem: 3}, reading.Occurrences)
}

// A pull with nothing to score reads no reading evidence: an ending page pays
// nothing.
func TestStudyKeepGoingReadsNoReadingSignalsWithNothingToScore(t *testing.T) {
	t.Parallel()
	dueToday := keepGoingEarlyWord("heute", keepGoingHandlerNow)
	dueToday.Memory.Due = keepGoingHandlerNow.Add(-time.Hour)
	dueToday.Memory.LastReview = keepGoingHandlerNow.AddDate(0, 0, -3)
	store := &keepGoingReadingStore{}
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}

	reading, err := h.loadStudyKeepGoingReading(t.Context(), "owner", "de", []domain.StudyProgress{dueToday}, nil, nil, nil, keepGoingHandlerNow)
	require.NoError(t, err)
	assert.Zero(t, store.signalsReads)
	assert.Zero(t, store.candidateReads)
	assert.Equal(t, domain.KeepGoingReading{}, reading)
}

// cardStateStudyStore answers studyCardState's progress read and the Review
// context data the selector reads for a rotating word.
type cardStateStudyStore struct {
	StudyStore
	progress []domain.StudyProgress
}

func (s *cardStateStudyStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return s.progress, nil
}

func (s *cardStateStudyStore) ListStudyReviewContexts(context.Context, string, string, string) ([]domain.ReviewContext, error) {
	return []domain.ReviewContext{}, nil
}

func (s *cardStateStudyStore) StudyReadText(context.Context, string, string) ([]domain.StudyBookReadText, error) {
	return []domain.StudyBookReadText{}, nil
}

func (s *cardStateStudyStore) StudyEvidenceForms(context.Context, string, string) (domain.StudyEvidenceForms, error) {
	return domain.StudyEvidenceForms{}, nil
}

// A Keep going form may answer an Early review that Today does not have due; a
// Mature one still needs its ready Review context. Today never loosens its own
// protection.
func TestStudyCardStateAcceptsAnEarlyReviewOnlyInKeepGoing(t *testing.T) {
	t.Parallel()
	early := keepGoingEarlyWord("frueh", keepGoingHandlerNow)
	due := keepGoingEarlyWord("heute", keepGoingHandlerNow)
	due.Memory.Due = keepGoingHandlerNow.Add(-time.Hour)
	due.Memory.LastReview = keepGoingHandlerNow.AddDate(0, 0, -3)
	mature := keepGoingEarlyWord("reif", keepGoingHandlerNow)
	mature.Memory.ScheduledDays = domain.MatureDays

	cases := []struct {
		name      string
		word      domain.StudyProgress
		id        string
		keepGoing bool
		want      studyCardStateOf
	}{
		{"an Early review in Keep going", early, early.ID, true, studyCardDue},
		{"an Early review in Today is not due", early, early.ID, false, studyCardNotDue},
		{"a due card stays Today's", due, due.ID, false, studyCardDue},
		{"a Mature Early review needs a ready Review context", mature, mature.ID, true, studyCardNotDue},
		{"an unknown card", early, "missing", true, studyCardUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{services: Services{Store: StoreDependencies{Study: &cardStateStudyStore{progress: []domain.StudyProgress{tc.word}}}}}
			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/study/reports", nil)
			request.Form = url.Values{}
			if tc.keepGoing {
				request.Form.Set("keep-going", "1")
			}
			state, err := h.studyCardState(request, "owner", "de", tc.id, keepGoingHandlerNow)
			require.NoError(t, err)
			require.Equal(t, tc.want, state)
		})
	}
}

// A Paused language has no Keep going: the page sends the learner back to Today
// before it loads a card.
func TestStudyKeepGoingSendsAPausedLanguageBackToToday(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusPaused, clock.Now()))

	page := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/de/study", page.Header().Get("Location"))
}

// keepGoingServedProgress is the progress ID of the card a Keep going page
// serves, read from its forms.
func keepGoingServedProgress(t *testing.T, page string) string {
	t.Helper()
	match := regexp.MustCompile(`name="progress" value="([^"]+)"`).FindStringSubmatch(page)
	require.NotEmpty(t, match, "the page serves a card")
	return match[1]
}

// Show answer without the script names the card it was on, so a candidate that
// would now rank above it cannot swap the card under the answer; a name that is
// no longer eligible falls back to the selector's choice.
func TestStudyKeepGoingRevealsTheCardItNames(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	// Maintaining offers Early reviews only, so the two seeded words are the
	// page's whole field.
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, clock.Now()))
	first := store.SeedEarlyStudyWord(fixtures.OwnerID, "de", "zuerst", 5, clock.Now())
	second := store.SeedEarlyStudyWord(fixtures.OwnerID, "de", "danach", 8, clock.Now())

	served := keepGoingServedProgress(t, getAs(t, h, "/de/study/keep-going", cookies).Body.String())
	other := first
	if served == first {
		other = second
	}

	revealed := getAs(t, h, "/de/study/keep-going?answer=1&keep-going=1&card="+other, cookies)
	require.Equal(t, http.StatusOK, revealed.Code)
	body := revealed.Body.String()
	assert.Contains(t, body, `name="progress" value="`+other+`"`, "the card shown is the one named")
	assert.NotContains(t, body, "data-study-answer hidden", "the answer is shown")

	fallback := getAs(t, h, "/de/study/keep-going?answer=1&keep-going=1&card=gone", cookies)
	require.Equal(t, http.StatusOK, fallback.Code)
	assert.Contains(t, fallback.Body.String(), `name="progress" value="`+served+`"`, "the selector's card is revealed instead")
}

// keepGoingRevealStore answers the one Study material read a named reveal
// makes.
type keepGoingRevealStore struct {
	StudyStore
	material domain.StudyMaterial
}

func (s keepGoingRevealStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, nil
}

// A named reveal carries the word's ready Review context, so the answer shows
// the sentence the Early review was offered for.
func TestStudyKeepGoingRevealCardCarriesItsReadyReviewContext(t *testing.T) {
	t.Parallel()
	now := keepGoingHandlerNow
	item := keepGoingEarlyWord("anfang", now)
	reviewContext := domain.ReviewContext{ID: "context-1", OwnerID: "owner", ProgressID: item.ID, Sentence: "Am Anfang war das Wort."}
	readyContexts := map[string]domain.ReviewContext{item.ID: reviewContext}
	h := &Handler{services: Services{Store: StoreDependencies{Study: keepGoingRevealStore{}}}}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/de/study/keep-going?answer=1&keep-going=1&card="+url.QueryEscape(item.ID), nil)

	card, ok, err := h.keepGoingRevealCard(request, "owner", []domain.StudyProgress{item}, readyContexts, now)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotNil(t, card.Context)
	assert.Equal(t, reviewContext, *card.Context)
	assert.Equal(t, item.ID, card.Progress.ID)
}

// A pending repeat is served instead of stopping, and its grade is accepted. A
// learning repeat comes from a word Keep going introduced: Again leaves it in a
// learning step, and Today does not count it.
func TestStudyKeepGoingServesAPendingLearningRepeatAndGradesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	// Opening Today prepares the day's New-word batch; declining it leaves
	// Today Done with the word ready for a Keep going introduction.
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	opening := getAs(t, h, "/de/study/keep-going", cookies)
	require.Equal(t, http.StatusOK, opening.Code)
	introducedID := keepGoingServedProgress(t, opening.Body.String())
	introduced := studySeededWord(t, studyHandlerProgress(t, store), introducedID)
	require.Equal(t, domain.StudyStateNew, introduced.Memory.State, "Keep going introduces a new word")

	again := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {introduced.ID}, "reps": {strconv.FormatInt(introduced.Memory.Reps, 10)}, "grade": {"again"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	require.Equal(t, "/de/study/keep-going", again.Header().Get("Location"))

	graded := studySeededWord(t, studyHandlerProgress(t, store), introducedID)
	require.Equal(t, domain.StudyStateLearning, graded.Memory.State)
	require.True(t, graded.Memory.Due.After(clock.Now()), "the repeat is not due yet")

	// Maintaining leaves no new word to outrank the pending repeat.
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, clock.Now()))
	page := getAs(t, h, "/de/study/keep-going", cookies).Body.String()
	require.Contains(t, page, `name="progress" value="`+introducedID+`"`, "Keep going serves the pending learning repeat")
	assert.NotContains(t, page, "Nothing worth studying now")

	gotIt := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {graded.ID}, "reps": {strconv.FormatInt(graded.Memory.Reps, 10)}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, gotIt.Code)
	answered := studySeededWord(t, studyHandlerProgress(t, store), introducedID)
	assert.Greater(t, answered.Memory.Reps, graded.Memory.Reps, "the pending repeat's grade is stored")
	assert.Equal(t, domain.StudyStateReview, answered.Memory.State)
}

// Again on an Early review leaves a relearning repeat pending: Keep going
// serves it at once and accepts its grade.
func TestStudyKeepGoingServesAPendingRelearningRepeatAndGradesIt(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	// Maintaining offers Early reviews only, so the seeded word is the page's
	// whole field.
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, clock.Now()))
	id := store.SeedEarlyStudyWord(fixtures.OwnerID, "de", "wiederholung", 5, clock.Now())

	word := studySeededWord(t, studyHandlerProgress(t, store), id)
	again := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {word.ID}, "reps": {strconv.FormatInt(word.Memory.Reps, 10)}, "grade": {"again"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	require.Equal(t, "/de/study/keep-going", again.Header().Get("Location"))

	graded := studySeededWord(t, studyHandlerProgress(t, store), id)
	require.Equal(t, domain.StudyStateRelearning, graded.Memory.State)
	require.True(t, graded.Memory.Due.After(clock.Now()), "the repeat is not due yet")

	page := getAs(t, h, "/de/study/keep-going", cookies).Body.String()
	require.Contains(t, page, `name="progress" value="`+id+`"`, "Keep going serves the pending repeat instead of ending")

	gotIt := readingTestRequest(t, h, "/study/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {graded.ID}, "reps": {strconv.FormatInt(graded.Memory.Reps, 10)}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, gotIt.Code)
	assert.Greater(t, studySeededWord(t, studyHandlerProgress(t, store), id).Memory.Reps, graded.Memory.Reps, "the pending repeat's grade is stored")
}

// studySeededWord is the progress row with the given ID, from a store read.
func studySeededWord(t *testing.T, progress []domain.StudyProgress, id string) domain.StudyProgress {
	t.Helper()
	for _, word := range progress {
		if word.ID == id {
			return word
		}
	}
	require.FailNowf(t, "seeded word not found", "progress %q is not in the store's read", id)
	return domain.StudyProgress{}
}

// A report or a discard made in Keep going returns the learner there and holds
// the word, as the same action does in Today.
func TestStudyKeepGoingReportsAndDiscardsReturnToKeepGoing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, clock.Now()))
	reportedID := store.SeedEarlyStudyWord(fixtures.OwnerID, "de", "gemeldet", 5, clock.Now())
	discardedID := store.SeedEarlyStudyWord(fixtures.OwnerID, "de", "verworfen", 5, clock.Now())
	reported := studySeededWord(t, studyHandlerProgress(t, store), reportedID)
	discarded := studySeededWord(t, studyHandlerProgress(t, store), discardedID)

	form := url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {reported.ID}, "reps": {strconv.FormatInt(reported.Memory.Reps, 10)},
		"material": {reported.MaterialID}, "kind": {"wrong_word"}, "note": {""},
	}
	response := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/de/study/keep-going", response.Header().Get("Location"), "a report returns to Keep going")
	require.True(t, studySeededWord(t, studyHandlerProgress(t, store), reported.ID).Held, "a reported word is held")

	form = url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "keep-going": {"1"},
		"progress": {discarded.ID}, "reps": {strconv.FormatInt(discarded.Memory.Reps, 10)},
		"material": {discarded.MaterialID},
	}
	response = readingTestRequest(t, h, "/study/discards", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.True(t, strings.HasPrefix(response.Header().Get("Location"), "/de/study/keep-going"), "a discard returns to Keep going")
	require.True(t, studySeededWord(t, studyHandlerProgress(t, store), discarded.ID).Held, "a discarded word is held")
}

// A taken batch's unanswered cards are Today's: neither the plain Keep going
// page nor a reveal without Keep going's marker may serve them.
func TestStudyKeepGoingLeavesATakenBatchInToday(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := studyFixtureSession(t)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	takeStudyHandlerBatch(t, h, cookies, csrf)

	for _, path := range []string{"/de/study/keep-going", "/de/study/keep-going?answer=1"} {
		page := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusSeeOther, page.Code, path)
		require.Equal(t, "/de/study", page.Header().Get("Location"), path)
	}
}

// A retired run's address is the ordinary Today, so a Done one still offers
// Keep going.
func TestStudyKeepGoingIsOfferedOnARetiredRunsAddress(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := studyFixtureSession(t)
	// Opening Study records the day's offer; declining it makes Today Done.
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Learn these words")
	declineStudyHandlerBatch(t, h, cookies, csrf, "1")

	page := getAs(t, h, "/de/study?run=1", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), `id="study-keep-going"`, "a retired run's address offers Keep going")
}
