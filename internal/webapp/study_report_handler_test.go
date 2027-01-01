package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reportCardForm is the form a fixture card's Report control submits.
func reportCardForm(card domain.StudyProgress, csrf, kind, note string) url.Values {
	return url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "progress": {card.ID},
		"reps": {strconv.FormatInt(card.Memory.Reps, 10)}, "material": {card.MaterialID},
		"kind": {kind}, "note": {note},
	}
}

// A report of a card that is not the one shown is refused, and nothing is
// recorded: a malformed count, an unknown kind, an oversized note, a language
// Study does not serve, an unknown card, a forged request and a card answered
// or replaced since it was shown all leave the learner's reports empty.
func TestStudyReportRefusesACardThatIsNotTheOneShown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	openReports := func(t *testing.T) []domain.StudyReport {
		t.Helper()
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		return reports
	}

	badRequest := func(t *testing.T, form url.Values) {
		t.Helper()
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		assert.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "Back to Study", "the error says what to do next")
	}
	t.Run("a malformed count", func(t *testing.T) {
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("reps", "x")
		badRequest(t, form)
	})
	t.Run("a negative count", func(t *testing.T) {
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("reps", "-1")
		badRequest(t, form)
	})
	t.Run("an unknown kind", func(t *testing.T) {
		badRequest(t, reportCardForm(card, csrf, "bug", ""))
	})
	t.Run("a note over the bound", func(t *testing.T) {
		badRequest(t, reportCardForm(card, csrf, "wrong_word", strings.Repeat("x", domain.StudyReportNoteMax+1)))
	})
	t.Run("a language Study does not serve", func(t *testing.T) {
		unserved, unservedCookies, unservedCSRF, unservedStore, unservedClock := studyFixtureSessionWith(t, func(services *Services) {
			services.StudyAvailable = func(language string) bool { return language != "el" }
		})
		unservedStore.SeedDueStudyReviews(fixtures.OwnerID, 1, unservedClock.Now())
		form := reportCardForm(onlyDueStudyWord(t, unservedStore), unservedCSRF, "wrong_word", "")
		form.Set("language", "el")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, unserved, "/study/reports", form, unservedCookies).Code)
	})
	t.Run("a forged request", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, "/study/reports", reportCardForm(card, "forged", "wrong_word", ""), cookies).Code)
	})
	t.Run("an unknown card", func(t *testing.T) {
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("progress", "00000000-0000-4000-8000-000000000001")
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/reports", form, cookies).Code)
	})
	t.Run("a card answered since it was shown", func(t *testing.T) {
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("reps", strconv.FormatInt(card.Memory.Reps+1, 10))
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/reports", form, cookies).Code, "a stale report is ignored and the learner goes on")
	})
	t.Run("a card of replaced material", func(t *testing.T) {
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("material", "00000000-0000-4000-8000-0000000000aa")
		assert.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/reports", form, cookies).Code)
	})

	assert.Empty(t, openReports(t), "a refused report records nothing")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.False(t, progress[0].Held, "the word stays unheld")
}

// A report of a card that is not answerable now, or whose plan kind names no
// active entry, is ignored and records nothing.
func TestStudyReportRefusesANotAnswerableCardAndAnUnmatchedPlan(t *testing.T) {
	t.Parallel()
	t.Run("a card not answerable now", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		clock.Set(clock.Now().Add(-48 * time.Hour))
		response := readingTestRequest(t, h, "/study/reports", reportCardForm(card, csrf, "wrong_word", ""), cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})
	t.Run("a plan kind with no active entry", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store, clock := studyFixtureSession(t)
		store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
		card := onlyDueStudyWord(t, store)
		form := reportCardForm(card, csrf, "wrong_word", "")
		form.Set("plan_kind", string(domain.StudyDayPlanNewWord))
		response := readingTestRequest(t, h, "/study/reports", form, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
		reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
		require.NoError(t, err)
		assert.Empty(t, reports)
	})
}

// hidingStudyProgressStore hides the learner's Study progress from reads, as
// when a card's word is gone, while forwarding every other read and write.
type hidingStudyProgressStore struct {
	StudyStore
	hidden bool
}

func (s *hidingStudyProgressStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.hidden {
		return nil, nil
	}
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

// seedFixtureCardReviewContext gives the due card a used Review context on
// another occurrence than its Study material, so a report can name it.
func seedFixtureCardReviewContext(t *testing.T, store *fixtures.Store, card domain.StudyProgress) domain.ReviewContext {
	t.Helper()
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID)
	require.NoError(t, err)
	occurrence := domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SourceDocumentID: "fixture-due-unit", StartOffset: 100, EndOffset: 104,
		SentenceOrdinal: 7, TokenOrdinal: 1, Surface: "Wort", RawLemma: card.CanonicalLemma,
		CanonicalLemma: card.CanonicalLemma, UPOS: card.UPOS, Dependency: "root", SentenceText: "Hier steht ein Wort.",
	}
	store.SeedLemmaReviewOccurrence(occurrence)
	recSource := occurrence.StudyRef()
	sentence, err := store.StudyOccurrenceSentence(t.Context(), fixtures.OwnerID, recSource)
	require.NoError(t, err)
	require.NoError(t, store.RecordStudyReviewContext(t.Context(), fixtures.OwnerID, domain.ReviewContextRecord{
		ProgressID: card.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: recSource.BookID, AnalysisRunID: recSource.AnalysisRunID, CorpusID: recSource.CorpusID,
		SentenceOrdinal: recSource.SentenceOrdinal, TokenOrdinal: recSource.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: "Weg", Gloss: material.Gloss, SentenceTranslation: material.SentenceTranslation,
		Form: domain.StudyContextForm{Surface: "Weg"}, RankingStep: 1,
	}))
	contexts, err := store.ListStudyReviewContexts(t.Context(), fixtures.OwnerID, "de", card.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	return contexts[0]
}

// TestStudyReportUnknownCardIsNotFoundBeforeAConflict proves a recognition
// report form for a card whose progress is gone is a 404 even when another open
// report on its material conflicts, and writes nothing.
func TestStudyReportUnknownCardIsNotFoundBeforeAConflict(t *testing.T) {
	t.Parallel()
	for _, kind := range []domain.StudyReportKind{domain.StudyReportWrongWord, domain.StudyReportUnsuitableContext} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			var wrapper *hidingStudyProgressStore
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base, ok := services.Store.Study.(*fixtures.Store)
				require.True(t, ok)
				wrapper = &hidingStudyProgressStore{StudyStore: base}
				services.Store.Study = wrapper
			})
			store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
			card := onlyDueStudyWord(t, store)
			reviewContext := seedFixtureCardReviewContext(t, store, card)

			first := reportCardForm(card, csrf, string(kind), "")
			first.Set("context_kind", "review-context")
			first.Set("context_id", reviewContext.ID)
			opened := readingTestRequest(t, h, "/study/reports", first, cookies)
			require.Equal(t, http.StatusSeeOther, opened.Code)
			reportsBefore, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			require.Len(t, reportsBefore, 1)
			progressBefore, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			planBefore, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
			require.NoError(t, err)
			discardsBefore, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)

			// The open report names a Review context while the card's form
			// names the introducing sentence: same material, another cue, so
			// it conflicts. The card's progress is gone, so the unknown card
			// must be a 404.
			wrapper.hidden = true
			conflict := reportCardForm(card, csrf, string(kind), "")
			response := readingTestRequest(t, h, "/study/reports", conflict, cookies)
			require.Equal(t, http.StatusNotFound, response.Code)
			reportsAfter, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			assert.Equal(t, reportsBefore, reportsAfter, "the refused conflict writes no report")
			progressAfter, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Equal(t, progressBefore, progressAfter, "the refused conflict writes no progress")
			planAfter, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
			require.NoError(t, err)
			assert.Equal(t, planBefore, planAfter, "the refused conflict changes no plan")
			discardsAfter, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Equal(t, discardsBefore, discardsAfter, "the refused conflict writes no discard")
		})
	}
}

// racingReportStore models a double tap another tab won: the first repeat
// lookup misses the report that tab just wrote, the progress read then finds
// the word gone, and a later lookup finds the report. It also counts report
// writes and can fail progress reads.
type racingReportStore struct {
	StudyStore
	missFirstLookup bool
	hideProgress    bool
	failProgress    error
	openLookups     int
	writes          int
}

func (s *racingReportStore) GetOpenStudyReportOfMaterial(ctx context.Context, owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error) {
	s.openLookups++
	if s.missFirstLookup && s.openLookups == 1 {
		return domain.StudyReport{}, domain.ErrNotFound
	}
	return s.StudyStore.GetOpenStudyReportOfMaterial(ctx, owner, materialID, kind)
}

func (s *racingReportStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.failProgress != nil {
		return nil, s.failProgress
	}
	if s.hideProgress {
		return nil, nil
	}
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

func (s *racingReportStore) CreateStudyReport(ctx context.Context, owner string, record domain.StudyReportRecord) (domain.StudyReport, error) {
	s.writes++
	return s.StudyStore.CreateStudyReport(ctx, owner, record)
}

// TestStudyReportOfANearSimultaneousDoubleTapAnswersTheRepeat proves a tap
// whose first repeat lookup misses while another tab writes the report still
// answers that repeat, not a 404 and not a second write, once admission finds
// the word's progress gone.
func TestStudyReportOfANearSimultaneousDoubleTapAnswersTheRepeat(t *testing.T) {
	t.Parallel()
	var wrapper *racingReportStore
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		wrapper = &racingReportStore{StudyStore: base}
		services.Store.Study = wrapper
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	form := reportCardForm(card, csrf, "wrong_word", "")
	first := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	location := first.Header().Get("Location")
	opened, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, opened, 1)

	wrapper.openLookups, wrapper.writes = 0, 0
	wrapper.missFirstLookup, wrapper.hideProgress = true, true
	again := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, location, again.Header().Get("Location"), "the late tap answers the standing report")
	assert.Equal(t, 2, wrapper.openLookups, "the handler looks again after admission finds no card")
	assert.Zero(t, wrapper.writes, "an unknown card never calls the report write")
}

// TestStudyReportAnswersARepeatBeforeAdmission proves a repeat is answered as
// its report even when admission's progress read would fail.
func TestStudyReportAnswersARepeatBeforeAdmission(t *testing.T) {
	t.Parallel()
	var wrapper *racingReportStore
	h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
		base, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		wrapper = &racingReportStore{StudyStore: base}
		services.Store.Study = wrapper
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	form := reportCardForm(card, csrf, "wrong_word", "")
	first := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)

	wrapper.failProgress = errors.New("database down")
	again := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, first.Header().Get("Location"), again.Header().Get("Location"), "the repeat is answered before admission")
}

// TestStudyReportRecognisesARepeatWhenProgressIsGone proves a repeated
// recognition report is answered as that report even when the card's progress
// row is gone.
func TestStudyReportRecognisesARepeatWhenProgressIsGone(t *testing.T) {
	t.Parallel()
	for _, kind := range []domain.StudyReportKind{domain.StudyReportWrongWord, domain.StudyReportUnsuitableContext} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			var wrapper *hidingStudyProgressStore
			h, cookies, csrf, store, clock := studyFixtureSessionWith(t, func(services *Services) {
				base, ok := services.Store.Study.(*fixtures.Store)
				require.True(t, ok)
				wrapper = &hidingStudyProgressStore{StudyStore: base}
				services.Store.Study = wrapper
			})
			store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
			card := onlyDueStudyWord(t, store)
			form := reportCardForm(card, csrf, string(kind), "")
			first := readingTestRequest(t, h, "/study/reports", form, cookies)
			require.Equal(t, http.StatusSeeOther, first.Code)
			assert.NotEqual(t, "/de/study", first.Header().Get("Location"), "the first report issues its offer")

			wrapper.hidden = true
			again := readingTestRequest(t, h, "/study/reports", form, cookies)
			require.Equal(t, http.StatusSeeOther, again.Code)
			assert.Equal(t, first.Header().Get("Location"), again.Header().Get("Location"), "the repeat is answered as the report")
			reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", kind)
			require.NoError(t, err)
			assert.Len(t, reports, 1)
		})
	}
}

// reportNotFoundStore fails the report write as if the card was removed
// between admission and the store's lock.
type reportNotFoundStore struct {
	*fixtures.Store
}

func (s reportNotFoundStore) CreateStudyReport(context.Context, string, domain.StudyReportRecord) (domain.StudyReport, error) {
	return domain.StudyReport{}, domain.ErrNotFound
}

// A store refusal of a recognition report (gone since admission) returns to
// Today rather than reporting the card unknown.
func TestStudyReportTreatsAStoreGoneWriteAsARedirect(t *testing.T) {
	t.Parallel()
	var base *fixtures.Store
	h, cookies, csrf, _, clock := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		base = store
		services.Store.Study = reportNotFoundStore{Store: store}
	})
	base.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, base)
	response := readingTestRequest(t, h, "/study/reports", reportCardForm(card, csrf, "wrong_word", ""), cookies)
	assert.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	reports, err := base.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, reports)
}

// A report of an ungraded new word is repeated harmlessly: the report that
// stands is the answer, and Today goes on.
func TestStudyReportOfANewWordIsRepeatedHarmlessly(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	require.Contains(t, getAs(t, h, "/de/study", cookies).Body.String(), "Show answer", "opening Today presents its first planned new word")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	card := progress[0]
	require.Zero(t, card.Memory.Reps, "the introduction card has no graded review")
	plan, err := store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(clock.Now()))
	require.NoError(t, err)
	var entry domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
			entry = item
		}
	}
	require.NotEmpty(t, entry.ID)

	form := reportCardForm(card, csrf, "wrong_word", "not a tree")
	form.Set("plan_kind", string(entry.Kind))
	first := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	assert.Equal(t, "/study?finished=today&language=de", first.Header().Get("Location"), "the last card's report lands on the overview")
	again := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, "/study?finished=today&language=de", again.Header().Get("Location"))

	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Len(t, reports, 1, "one report")
	assert.Equal(t, "not a tree", reports[0].Note)
}

// The Reported words page names each held word, its Book, the date it was
// reported, its note and the repair link, and says when nothing is held. The
// unprefixed route redirects to the language's page.
func TestStudyReportsPageListsTheLearnersOpenReports(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)

	empty := getAs(t, h, "/de/study/reports", cookies)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Contains(t, empty.Body.String(), "No words are held.")

	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/reports", reportCardForm(card, csrf, "wrong_word", "  wrong lemma  "), cookies).Code)
	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	book, err := store.GetBook(t.Context(), fixtures.OwnerID, fixtures.BookID)
	require.NoError(t, err)

	list := getAs(t, h, "/de/study/reports", cookies)
	require.Equal(t, http.StatusOK, list.Code)
	body := list.Body.String()
	assert.Contains(t, body, "wrong lemma", "the note is trimmed")
	assert.Contains(t, body, book.Title)
	assert.Contains(t, body, "2026-11-25", "the date of the report")
	assert.Contains(t, body, `<mark class="study-card__target">Wort</mark>`, "the sentence with the word marked")
	assert.Contains(t, body, "/study/reports/"+reports[0].ID+"/remediation")
	assert.NotContains(t, body, "No words are held.")

	unprefixed := getAs(t, h, "/study/reports", cookies)
	assert.Equal(t, http.StatusSeeOther, unprefixed.Code, "the unprefixed route redirects to the language's page")
	assert.Equal(t, "/de/study/reports", unprefixed.Header().Get("Location"))
	assert.Contains(t, getAs(t, h, "/de/study/details", cookies).Body.String(), "Reported words")
}

// The Reported words page names a Book that left the library and links no
// repair for it.
func TestStudyReportsPageNamesABookThatLeftTheLibrary(t *testing.T) {
	t.Parallel()
	report := domain.StudyReport{
		ID: "report-1", OwnerID: fixtures.OwnerID, StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		ProgressID: "progress-1", MaterialID: "material-1", Kind: domain.StudyReportWrongWord,
		Source: domain.StudyOccurrenceRef{BookID: "gone-book"}, Sentence: "Das Haus.", TargetWord: "Haus",
		CreatedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC),
	}
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.Store.Study = openReportsStore{reports: []domain.StudyReport{report}}
		services.Store.Reading = missingBookStore{}
	})

	page := getAs(t, h, "/de/study/reports", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), studyReportMissingBook)
	assert.NotContains(t, page.Body.String(), `class="study-report-review"`, "a Book that left the library offers no repair")
}

// openReportsStore answers the one read the Reported words page makes.
type openReportsStore struct {
	StudyStore
	reports []domain.StudyReport
}

func (s openReportsStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return s.reports, nil
}

// The shell reads the Study chip on every page; it shows nothing here.
func (openReportsStore) CountIncompleteStudyDayPlanItemsByLanguage(context.Context, string, time.Time) (map[string]int, error) {
	return map[string]int{}, nil
}

func (openReportsStore) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return map[string]domain.StudyStatus{}, nil
}

// missingBookStore names no Book, as one that left the library.
type missingBookStore struct {
	ReadingStore
}

func (missingBookStore) GetBook(context.Context, string, string) (domain.Book, error) {
	return domain.Book{}, domain.ErrNotFound
}

// The shell's header reads the learner's Books for its attention count; this
// library has none.
func (missingBookStore) ListMyBooksWithEvidence(context.Context, string) ([]domain.MyBook, error) {
	return nil, nil
}

// Dismissing a report is refused for a forged request, another language and an
// unknown report; the report is released only for its own learner, and the
// word's due time moves later by the time it was held.
func TestStudyReportIsDismissedOnlyForItsOwnLearnerAndLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/reports", reportCardForm(card, csrf, "wrong_word", ""), cookies).Code)
	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	report := reports[0]
	path := "/study/reports/" + report.ID + "/dismiss"

	t.Run("a forged request", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, readingTestRequest(t, h, path, url.Values{"csrf_token": {"forged"}, "language": {"de"}}, cookies).Code)
	})
	t.Run("another language", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}, "language": {"it"}}, cookies).Code, "the report is of another language")
	})
	t.Run("an unknown report", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, readingTestRequest(t, h, "/study/reports/00000000-0000-4000-8000-000000000001/dismiss", url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies).Code)
	})
	open, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, open, 1, "a refusal keeps the report")

	held := 30 * time.Hour
	clock.Set(report.CreatedAt.Add(held))
	response := readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?finished=reports&language=de", response.Header().Get("Location"),
		"dismissing the last open report lands on the overview with the completion message")
	overview := getAs(t, h, response.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	assert.Contains(t, overview.Body.String(), `id="study-completion-notice"`)
	assert.Contains(t, overview.Body.String(), "German: no reported words left.")
	open, err = store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, open, "the entry leaves Reported words")
	released, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, released, 1)
	assert.False(t, released[0].Held)
	assert.True(t, card.Memory.Due.Add(held).Equal(released[0].Memory.Due), "due moved by %v, got %v", held, released[0].Memory.Due)
	assert.Equal(t, card.Memory.Reps, released[0].Memory.Reps, "nothing else changed")

	repeat := readingTestRequest(t, h, path, url.Values{"csrf_token": {csrf}, "language": {"de"}}, cookies)
	require.Equal(t, http.StatusSeeOther, repeat.Code, "a second tap changes nothing")
	assert.Equal(t, "/de/study/reports", repeat.Header().Get("Location"),
		"a no-op repeat returns to Reported words without a completion message")
}

// A report on a Review-context card sends the context the card showed, and the
// store copies the context's occurrence while the report still names the word's
// material.
func TestStudyReportOnAReviewContextUsesTheContextTheCardShowed(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	material, err := store.GetStudyMaterial(t.Context(), fixtures.OwnerID, card.MaterialID)
	require.NoError(t, err)
	// The fixture's due word has no canned occurrence of its own, so seed one
	// that identifies it and record the context on that occurrence.
	occurrence := domain.LemmaReviewOccurrence{
		OwnerID: fixtures.OwnerID, BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
		SourceDocumentID: "fixture-due-unit", StartOffset: 100, EndOffset: 104,
		SentenceOrdinal: 7, TokenOrdinal: 1, Surface: "Wort", RawLemma: card.CanonicalLemma,
		CanonicalLemma: card.CanonicalLemma, UPOS: card.UPOS, Dependency: "root", SentenceText: "Hier steht ein Wort.",
	}
	store.SeedLemmaReviewOccurrence(occurrence)
	recSource := occurrence.StudyRef()
	sentence, err := store.StudyOccurrenceSentence(t.Context(), fixtures.OwnerID, recSource)
	require.NoError(t, err)
	require.NoError(t, store.RecordStudyReviewContext(t.Context(), fixtures.OwnerID, domain.ReviewContextRecord{
		ProgressID: card.ID, Agreement: domain.LearnedMeaningAgrees, Reason: domain.LearnedMeaningReasonSameMeaning,
		BookID: recSource.BookID, AnalysisRunID: recSource.AnalysisRunID, CorpusID: recSource.CorpusID,
		SentenceOrdinal: recSource.SentenceOrdinal, TokenOrdinal: recSource.TokenOrdinal,
		Sentence: sentence.Text, TargetWord: "Weg", Gloss: material.Gloss, SentenceTranslation: material.SentenceTranslation,
		Form: domain.StudyContextForm{Surface: "Weg"}, RankingStep: 1,
	}))
	contexts, err := store.ListStudyReviewContexts(t.Context(), fixtures.OwnerID, "de", card.ID)
	require.NoError(t, err)
	require.Len(t, contexts, 1)
	reviewContext := contexts[0]

	form := reportCardForm(card, csrf, "wrong_word", "another word")
	form.Set("context_kind", "review-context")
	form.Set("context_id", reviewContext.ID)
	response := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"), "reporting the day's last card lands on the overview")

	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	report := reports[0]
	assert.Equal(t, reviewContext.Source(), report.Source, "the report names the context's occurrence")
	assert.Equal(t, reviewContext.Sentence, report.Sentence, "the report copies the context's sentence")
	assert.Equal(t, card.MaterialID, report.MaterialID, "the report still names the word's material")
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.True(t, progress[0].Held)
	assert.Equal(t, card.Memory, progress[0].Memory, "the review is not graded")
}

// A recognition report naming a Review context another report retired is
// stale even on the next Study day, when admission no longer needs the removed
// plan entry, while the repeated Unsuitable-context report still answers.
func TestStudyReportOnARetiredReviewContextIsStaleTheNextDay(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	reviewContext := seedFixtureCardReviewContext(t, store, card)

	firstForm := reportCardForm(card, csrf, "unsuitable_context", "not this meaning")
	firstForm.Set("context_kind", "review-context")
	firstForm.Set("context_id", reviewContext.ID)
	firstForm.Set("plan_kind", string(domain.StudyDayPlanReview))
	firstForm.Set("study_day", domain.StudyDay(clock.Now()))
	first := readingTestRequest(t, h, "/study/reports", firstForm, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	require.Contains(t, first.Header().Get("Location"), "reported=", "the first report issues its Undo screen")

	clock.Set(time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)) // the next Study day
	secondForm := reportCardForm(card, csrf, "wrong_word", "another word")
	secondForm.Set("context_kind", "review-context")
	secondForm.Set("context_id", reviewContext.ID)
	secondForm.Set("plan_kind", string(domain.StudyDayPlanReview))
	secondForm.Set("study_day", "2026-11-25")
	second := readingTestRequest(t, h, "/study/reports", secondForm, cookies)
	require.Equal(t, http.StatusSeeOther, second.Code)
	assert.Equal(t, "/de/study", second.Header().Get("Location"), "the stale report returns to Today")

	wrong, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, wrong, "the report naming the retired context writes nothing")
	retired, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	require.Len(t, retired, 1)
	assert.Equal(t, "reported="+retired[0].ID, strings.TrimPrefix(first.Header().Get("Location"), "/de/study?"))
}

// A repeated Unsuitable-context report of the same card returns to the same
// Undo screen, and records one report.
func TestStudyReportRepeatsReturnToTheSameUndoOffer(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := studyFixtureSession(t)
	store.SeedDueStudyReviews(fixtures.OwnerID, 1, clock.Now())
	card := onlyDueStudyWord(t, store)
	form := reportCardForm(card, csrf, "unsuitable_context", "not this meaning")

	first := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)
	location := first.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, "/de/study?reported="), location)
	again := readingTestRequest(t, h, "/study/reports", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, location, again.Header().Get("Location"), "a double tap returns to the same Undo screen")

	reports, err := store.ListOpenStudyReports(t.Context(), fixtures.OwnerID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Len(t, reports, 1)
}

// reportedCardStore answers the reads loadReportedCard makes of one report.
type reportedCardStore struct {
	StudyStore
	report      domain.StudyReport
	getErr      error
	undoable    bool
	undoErr     error
	material    domain.StudyMaterial
	materialErr error
	locate      func(domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error)
}

func (s reportedCardStore) GetStudyReport(context.Context, string, string) (domain.StudyReport, error) {
	return s.report, s.getErr
}

func (s reportedCardStore) StudyReportUndoable(context.Context, string, string) (bool, error) {
	return s.undoable, s.undoErr
}

func (s reportedCardStore) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return s.material, s.materialErr
}

func (s reportedCardStore) StudyOccurrenceLocator(_ context.Context, _ string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	if s.locate == nil {
		return ref, nil
	}
	return s.locate(ref)
}

func (reportedCardStore) ListCorpusSentences(context.Context, string, string, []int64) (map[int64]analyzer.Sentence, error) {
	return map[int64]analyzer.Sentence{}, nil
}

// The reported card is shown once more only for the learner's own open,
// undoable Unsuitable-context report in the page's language; a card reported on
// a Review context says so.
func TestStudyReportedCardIsShownOnlyForItsOwnOpenUndoableReport(t *testing.T) {
	t.Parallel()
	source := domain.StudyOccurrenceRef{BookID: "book", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 4, TokenOrdinal: 2}
	other := source
	other.SentenceOrdinal = 5
	material := func() domain.StudyMaterial {
		return domain.StudyMaterial{
			ID: "material-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
			BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
			SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
			Sentence: "Das Haus.", TargetWord: "Haus", Gloss: "a house", SentenceTranslation: "The house.",
		}
	}
	report := func() domain.StudyReport {
		return domain.StudyReport{
			ID: "report-1", OwnerID: "owner", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
			ProgressID: "progress-1", MaterialID: "material-1", Kind: domain.StudyReportUnsuitableContext,
			Source: source, Sentence: "Das Haus.", TargetWord: "Haus", Gloss: "a house", SentenceTranslation: "The house.",
		}
	}
	load := func(t *testing.T, store reportedCardStore, address string) (*studyPageView, error) {
		t.Helper()
		h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
		view := &studyPageView{Language: "de"}
		err := h.loadReportedCard(httptest.NewRequestWithContext(t.Context(), http.MethodGet, address, nil), "owner", view)
		return view, err
	}
	base := func() reportedCardStore {
		return reportedCardStore{report: report(), undoable: true, material: material()}
	}

	t.Run("no report named", func(t *testing.T) {
		t.Parallel()
		view, err := load(t, base(), "/de/study")
		require.NoError(t, err)
		assert.Nil(t, view.Reported)
	})
	t.Run("a report that is not found", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.getErr = domain.ErrNotFound
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.Reported)
	})
	t.Run("a failed read", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.getErr = errors.New("database unavailable")
		_, err := load(t, store, "/de/study?reported=report-1")
		require.Error(t, err)
	})
	t.Run("a Wrong-word report", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.report.Kind = domain.StudyReportWrongWord
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.Reported)
	})
	t.Run("an ended report", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.report.EndedAt = time.Now()
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.Reported)
	})
	t.Run("another language", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.report.StudyItem = domain.WordItem("it", "haus", "NOUN", "")
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.Reported)
	})
	t.Run("a report no longer undoable", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.undoable = false
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		assert.Nil(t, view.Reported, "an Undo another action ended is not offered")
	})
	t.Run("a failed Undo check", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.undoErr = errors.New("database unavailable")
		_, err := load(t, store, "/de/study?reported=report-1")
		require.Error(t, err)
	})
	t.Run("a failed material read", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.materialErr = errors.New("database unavailable")
		_, err := load(t, store, "/de/study?reported=report-1")
		require.Error(t, err)
	})
	t.Run("a failed occurrence read", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locate = func(domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
			return domain.StudyOccurrenceRef{}, errors.New("database unavailable")
		}
		_, err := load(t, store, "/de/study?reported=report-1")
		require.Error(t, err)
	})
	t.Run("an open report on the introducing sentence", func(t *testing.T) {
		t.Parallel()
		view, err := load(t, base(), "/de/study?reported=report-1")
		require.NoError(t, err)
		require.NotNil(t, view.Reported)
		assert.Equal(t, "report-1", view.Reported.ReportID)
		assert.False(t, view.Reported.ReviewContext)
		assert.Equal(t, "a house", view.Reported.Gloss)
		assert.Equal(t, "The house.", view.Reported.Translation)
	})
	t.Run("an open report on a Review context", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.report.Source = other
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		require.NotNil(t, view.Reported)
		assert.True(t, view.Reported.ReviewContext, "the reported sentence is not the word's material")
	})
	t.Run("a lost occurrence is shown from its report", func(t *testing.T) {
		t.Parallel()
		store := base()
		store.locate = func(domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
			return domain.StudyOccurrenceRef{}, domain.ErrNotFound
		}
		view, err := load(t, store, "/de/study?reported=report-1")
		require.NoError(t, err)
		require.NotNil(t, view.Reported)
		assert.False(t, view.Reported.ReviewContext, "an occurrence that is gone is compared as it was stored")
	})
}

// listWithdrawnWordsStore answers the occurrence read listWithdrawnWords makes
// for a withdrawn word.
type listWithdrawnWordsStore struct {
	occurrences map[string][]domain.StudyOccurrenceRef
}

func (s listWithdrawnWordsStore) FindStudyOccurrences(_ context.Context, _ string, item domain.StudyItem, _ domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	return s.occurrences[item.CanonicalLemma], nil
}

// Study details names a word withdrawn with no suitable context as such, and a
// word withdrawn by a correction as gone or waiting, by whether an occurrence
// remains.
func TestStudyListWithdrawnWordsNamesWithdrawnWords(t *testing.T) {
	t.Parallel()
	study := listWithdrawnWordsStore{occurrences: map[string][]domain.StudyOccurrenceRef{
		"wald": {{BookID: "book", AnalysisRunID: "run", CorpusID: "corpus"}},
	}}
	h := &Handler{}
	progress := []domain.StudyProgress{
		{StudyItem: domain.WordItem("de", "buch", "NOUN", ""), Withdrawn: true, WithdrawnReason: domain.StudyWithdrawnNoSuitableContext},
		{StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Withdrawn: true},
		{StudyItem: domain.WordItem("de", "wald", "NOUN", ""), Withdrawn: true},
	}

	words, err := h.listWithdrawnWords(t.Context(), study, "owner", "de", progress)
	require.NoError(t, err)
	formatted := func(lemma string) string { return lemmadisplay.Format("de", lemma, "NOUN") }
	require.Equal(t, studyWithdrawnWords{
		NoSuitableContext:  []string{formatted("buch")},
		Withdrawn:          []string{formatted("haus")},
		WaitingForSentence: []string{formatted("wald")},
	}, words)
}
