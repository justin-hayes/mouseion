//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedReadyWords prepares count German new words above the floor and clears
// today's plan, so the next plan is made from ready material.
func (s *studyHarness) seedReadyWords(count int) {
	s.t.Helper()
	words := studyWindowWords[:count]
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	corpus := make([]testutil.CorpusWord, 0, len(words))
	for i, lemma := range words {
		corpus = append(corpus, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: len(words) - i})
	}
	s.seedBook("reading", corpus...)
	opened := getAs(s.t, s.h, "/de/study", s.cookies)
	require.Contains(s.t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
}

// seedReviewedWords prepares count further ready words and puts them in study
// as day-scale reviews due an hour ago, last answered two days ago.
func (s *studyHarness) seedReviewedWords(count int) {
	s.t.Helper()
	words := studyWindowWords[30 : 30+count]
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	corpus := make([]testutil.CorpusWord, 0, len(words))
	for _, lemma := range words {
		corpus = append(corpus, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.seedBook("reviews", corpus...)
	s.prepare("de")
	now := s.clock.Now()
	for _, lemma := range words {
		var materialID string
		require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT id::text FROM study_material
 WHERE owner_id=$1 AND language='de' AND canonical_lemma=$2 AND state='ready' AND superseded_at IS NULL AND refresh_of_id IS NULL
 ORDER BY created_at LIMIT 1`, s.owner.ID, lemma).Scan(&materialID))
		_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES ($1, 'de', $2, 'NOUN', $3, $4, $2, 'review', $5, 5, 5, 1, 1, $6)`,
			s.owner.ID, lemma, materialID, now.Add(-72*time.Hour), now.Add(-time.Hour), now.Add(-48*time.Hour))
		require.NoError(s.t, err)
	}
}

func TestStudyNewWordsPerDaySettingShapesTodayPlanWithReviews(t *testing.T) {
	t.Parallel()
	for _, setting := range []domain.StudyNewWordsPerDay{0, 10, 30} {
		t.Run(fmt.Sprintf("setting_%d", setting), func(t *testing.T) {
			t.Parallel()
			s := newStudyHarness(t)
			s.seedReadyWords(30)
			now := s.clock.Now()
			s.seedReviews(3, now.Add(-time.Hour))
			require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", setting, now))

			plan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
			require.NoError(t, err)
			var newWords []domain.StudyDayPlanItem
			for _, item := range plan.Items {
				if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
					newWords = append(newWords, item)
				}
			}
			require.Len(t, newWords, int(setting), "the plan holds the setting's ready new words")
			for i, item := range plan.Items {
				assert.Equal(t, int64(i)<<32, item.Position, "creation stores sparse positions")
			}
			if setting > 0 {
				// The new words sit among the reviews, not all before or after.
				var firstNew, lastNew, reviewsBefore, reviewsAfter int
				for i, item := range plan.Items {
					if item.Kind == domain.StudyDayPlanNewWord {
						if firstNew == 0 {
							firstNew = i + 1
						}
						lastNew = i
					}
				}
				for _, item := range plan.Items[:firstNew-1] {
					if item.Kind == domain.StudyDayPlanReview {
						reviewsBefore++
					}
				}
				for _, item := range plan.Items[lastNew+1:] {
					if item.Kind == domain.StudyDayPlanReview {
						reviewsAfter++
					}
				}
				assert.GreaterOrEqual(t, reviewsBefore+reviewsAfter, 1, "new words are spread among the reviews")
			}
		})
	}

	t.Run("fresh Maintaining and Paused plans hold no new words", func(t *testing.T) {
		t.Parallel()
		for _, status := range []domain.StudyStatus{domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
			t.Run(string(status), func(t *testing.T) {
				t.Parallel()
				s := newStudyHarness(t)
				s.seedReadyWords(30)
				now := s.clock.Now()
				require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, now))
				plan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
				require.NoError(t, err)
				for _, item := range plan.Items {
					assert.NotEqual(t, domain.StudyDayPlanNewWord, item.Kind)
				}
			})
		}
	})
}

// TestStudyTodayDoesNotIntroduceAReadyParticleMaterialBeforePlanningReplacesIt
// holds that Today's plan selection and first presentation refuse a ready
// new-word material whose current occurrence is a Separable particle, even
// while another Eligible occurrence exists and the background planner has not
// run; preparation then replaces the material from the Eligible occurrence
// (ADR 0180 §1).
func TestStudyTodayDoesNotIntroduceAReadyParticleMaterialBeforePlanningReplacesIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.preparedBook(testutil.CorpusWord{Lemma: "fort", UPOS: "ADV", Occurrences: 2})
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, material, 1)
	original := material[0]
	require.Equal(t, domain.StudyMaterialReady, original.State)
	plan, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	require.Len(t, plan.Items, 1)
	entry := plan.Items[0]
	require.Equal(t, domain.StudyDayPlanNewWord, entry.Kind)
	require.Equal(t, "fort", entry.Item.CanonicalLemma)

	// The occurrence the ready material names becomes a Separable particle;
	// the Book still holds another Eligible occurrence of the word.
	tag, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET dependency='compound:prt'
 WHERE owner_id=$1 AND analysis_run_id=$2 AND corpus_id=$3 AND sentence_ordinal=$4 AND token_ordinal=$5`,
		s.owner.ID, original.AnalysisRunID, original.CorpusID, original.SentenceOrdinal, original.TokenOrdinal)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "exactly the material's occurrence becomes a Separable particle")
	occurrences, err := s.store.ListStudyOccurrences(s.ctx, s.owner.ID, domain.WordItem("de", "fort", "ADV", ""))
	require.NoError(t, err)
	require.Len(t, occurrences, 1, "another Eligible occurrence of the word remains")

	// The background planner has not run since the tag: the planned entry's
	// first presentation refuses the Separable particle material, so Today
	// neither introduces the word nor shows the stale card.
	response := getAs(t, s.h, "/de/study", s.cookies)
	assert.False(t, pageHasCard(response.Body.String()), "no card is served from the Separable particle material")
	progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "the word is not introduced from the particle material")
	stored, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(t, err)
	require.Len(t, stored.Items, 1)
	assert.True(t, stored.Items[0].ShownAt.IsZero(), "the refused entry stays unshown")
	assert.True(t, stored.Items[0].Active())

	// Running preparation replaces the material from the Eligible occurrence
	// and Today then serves that replacement, never the stale material.
	s.prepare("de")
	material, err = s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, material, 1)
	replacement := material[0]
	assert.NotEqual(t, original.ID, replacement.ID, "material from a Separable particle is replaced")
	assert.NotEqual(t, original.SentenceOrdinal, replacement.SentenceOrdinal, "the replacement comes from another Eligible occurrence")
	page := s.page()
	require.True(t, pageHasCard(page), "the word is introduced from its Eligible occurrence")
	assert.Contains(t, page, replacement.ID)
	assert.NotContains(t, page, original.ID, "the stale Separable particle card is never served")
}

// TestStudyTodayServesNewWordsInStoredBlendOrder grades a review and checks
// the next served card is the planned new word placed beside it.
func TestStudyTodayServesNewWordsInStoredBlendOrder(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(10)
	s.seedReviewedWords(3)
	now := s.clock.Now()
	require.NoError(t, s.store.SetStudyNewWordsPerDay(s.ctx, s.owner.ID, "de", 10, now))
	_, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", now)
	require.NoError(t, err)

	page := s.page()
	require.Contains(t, page, `study-card__kind--review`, "the first spread card is a review")
	require.Equal(t, http.StatusSeeOther, s.gradePlanCard(page).Code)
	next := s.page()
	assert.Contains(t, next, `study-card__kind--new`, "the planned new word placed next is served")
}

func TestStudyNewWordsPerDayFormPersistsAndRePlansToday(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedReadyWords(30)
	now := s.clock.Now()

	// Today's first open makes the day's plan; the setting form now lives on
	// the Study details page.
	require.NotContains(t, s.page(), `action="/study/new-words-per-day"`, "Today no longer renders the setting form")
	page := getAs(t, s.h, "/de/study/details", s.cookies).Body.String()
	require.Contains(t, page, `action="/study/new-words-per-day"`, "the plain setting form is on Study details")
	require.Contains(t, page, `name="new_words_per_day"`)
	require.Contains(t, page, `<option value="10" selected>10</option>`)
	require.Contains(t, page, `type="submit">Save</button>`)

	// The default Acquiring plan holds ten ready new words.
	planBefore := s.dayPlan("de", domain.StudyDay(now))
	countNewWords := func(plan domain.StudyDayPlan) int {
		count := 0
		for _, item := range plan.Items {
			if item.Kind == domain.StudyDayPlanNewWord && item.Active() {
				count++
			}
		}
		return count
	}
	require.Equal(t, 10, countNewWords(planBefore))

	// Save 20: it persists, changes nothing in today's plan, and returns to
	// Study details with the next-day message derived from the saved value.
	s.clearPlanJobs()
	response := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"))
	assert.Equal(t, 1, s.planJobsFor("de"), "changing the setting queues Study preparation")
	saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
	assert.Equal(t, 10, countNewWords(s.dayPlan("de", domain.StudyDay(now))), "raising leaves today's plan unchanged")
	details := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, details, "German: New words a day is now 20. The extra words start with your next Study day.")
	assert.Contains(t, details, `<option value="20" selected>20</option>`)

	// Saving the same value queues nothing.
	s.clearPlanJobs()
	require.Equal(t, http.StatusSeeOther, s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}}).Code)
	assert.Zero(t, s.planJobsFor("de"), "saving the same setting queues no preparation")

	// Invalid, foreign and unsupported input is refused.
	for _, bad := range []string{"", "7", "-5", "31", "ten"} {
		resp := s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {bad}})
		assert.Equal(t, http.StatusBadRequest, resp.Code, bad)
	}
	assert.Equal(t, http.StatusNotFound, s.post("/study/new-words-per-day", url.Values{"language": {"la"}, "new_words_per_day": {"20"}}).Code)

	// The next Study day's plan takes the setting.
	s.clock.Set(now.Add(24 * time.Hour))
	s.clearTodayPlan()
	next, err := s.store.EnsureStudyDayPlan(s.ctx, s.owner.ID, "de", s.clock.Now())
	require.NoError(t, err)
	assert.Equal(t, 20, countNewWords(next), "the next day's plan takes the new setting")
}

func TestStudyFirstPlanOfANewLanguageIsFilledOnce(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
	lemmaA, lemmaB := studyWindowWords[0], studyWindowWords[1]
	s.seedBook("first", testutil.CorpusWord{Lemma: lemmaA, UPOS: "NOUN", Occurrences: 1}, testutil.CorpusWord{Lemma: lemmaB, UPOS: "NOUN", Occurrences: 1})
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	counts, err := s.store.CountStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, 2, counts.Preparing, "the words' material is still being prepared")
	studyDay := domain.StudyDay(s.clock.Now())

	// While material is being prepared, the never-held plan stays empty and
	// Today shows its ordinary empty state instead of redirecting as finished.
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), `id="study-idle"`)
	assert.Contains(t, page.Body.String(), "Nothing to study right now.")
	empty := s.dayPlan("de", studyDay)
	assert.Empty(t, empty.Items)
	assert.False(t, empty.Finished(), "a plan with no entry rows is not finished")
	assert.True(t, empty.StartedAt.IsZero(), "an empty page does not start the session")

	// Once no material is being prepared, opening Study fills the plan once.
	s.prepareKeepingPlan()
	page = getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	assert.Contains(t, page.Body.String(), "Show answer", "the filled plan serves its first card")
	filled := s.dayPlan("de", studyDay)
	entries := newWordEntries(filled)
	require.Len(t, entries, 2, "the ready words fill the plan")
	planned := map[string]bool{}
	for _, entry := range entries {
		planned[entry.Item.CanonicalLemma] = true
	}
	assert.True(t, planned[lemmaA])
	assert.True(t, planned[lemmaB])
	assert.False(t, filled.StartedAt.IsZero(), "serving a card starts the plan")

	// Later material adds nothing because the plan has held an entry.
	lemmaC := studyWindowWords[2]
	s.seedBook("later", testutil.CorpusWord{Lemma: lemmaC, UPOS: "NOUN", Occurrences: 1})
	s.prepareKeepingPlan()
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	later := s.dayPlan("de", studyDay)
	assert.Len(t, newWordEntries(later), 2, "later material adds nothing to a filled first plan")
	for _, entry := range later.Items {
		assert.NotEqual(t, lemmaC, entry.Item.CanonicalLemma)
	}

	t.Run("material waiting for more reading does not count as being prepared", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(studyWindowWords...)}))
		unread := studyWindowWords[0]
		read := studyWindowWords[1]
		unreadBook := s.seedBook("unread", testutil.CorpusWord{Lemma: unread, UPOS: "NOUN", Occurrences: 1})
		s.clearBookReadText(t, unreadBook)
		s.seedBook("read", testutil.CorpusWord{Lemma: read, UPOS: "NOUN", Occurrences: 1})
		s.startStudy()

		material := s.materialByLemma()
		require.Equal(t, domain.StudyMaterialPending, material[unread].State)
		require.NotEmpty(t, material[unread].ReadingEvidenceFingerprint, "the unread word waits on the current reading evidence")
		require.Equal(t, domain.StudyMaterialReady, material[read].State)

		page := getAs(t, s.h, "/de/study", s.cookies)
		require.Equal(t, http.StatusOK, page.Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entries := newWordEntries(plan)
		require.Len(t, entries, 1, "the ready word fills the never-held plan while the other waits for reading")
		assert.Equal(t, read, entries[0].Item.CanonicalLemma)
	})
}

func TestStudyNewWordIntroductionAgainAndGotItAndDiscardUndo(t *testing.T) {
	t.Parallel()
	t.Run("Again and Got it keep the plan's entries and answer rules", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared() // two ready words; today's plan holds both
		page := s.page()
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Len(t, plan.Items, 2)
		first := s.currentCard()
		require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "again").Code)
		plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Equal(t, 1, plan.AnswerCount)
		require.True(t, plan.Items[0].Active(), "Again leaves the entry incomplete")
		require.NotNil(t, plan.Items[0].ReturnsAfter)
		assert.Equal(t, domain.StudyStateLearning, s.progressByID(first.ID).Memory.State)

		secondCard := s.currentCard()
		require.NotEqual(t, first.ID, secondCard.ID, "the unanswered planned word comes first")
		assert.Equal(t, "/de/study", s.answer("/study/grades", secondCard, url.Values{"grade": {"got-it"}}))
		plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Equal(t, 2, plan.AnswerCount)
		assert.False(t, plan.Items[1].CompletedAt.IsZero(), "Got it completes its entry")
		assert.Len(t, s.reviewLog(secondCard.ID), 1, "Got it is a grade")

		// When no fresh card remains, the pending Again repeat is served.
		repeat := s.currentCard()
		assert.Equal(t, first.ID, repeat.ID, "Today serves the pending repeat")
		assert.Equal(t, "/study?finished=today&language=de", s.answer("/study/grades", repeat, url.Values{"grade": {"got-it"}}), "the last answer lands on the overview with today's completion")
		plan = s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		assert.Equal(t, 3, plan.AnswerCount)
		assert.True(t, plan.Finished())
		assert.Len(t, s.reviewLog(first.ID), 2)
	})

	t.Run("Discarding a planned new word leaves the plan and undo restores its place", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.prepared()
		s.page()
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Len(t, plan.Items, 2)
		card := s.currentCard()
		require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
		stored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		removed := planItemForLemma(t, stored, card.CanonicalLemma)
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, removed.RemovedReason)
		assert.Equal(t, 1, stored.Remaining())
		discards := s.discards()
		require.Len(t, discards, 1)

		undo := s.post("/study/discards/"+discards[0].ID+"/undo", url.Values{"language": {"de"}})
		require.Equal(t, http.StatusSeeOther, undo.Code)
		restored := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		entry := planItemForLemma(t, restored, card.CanonicalLemma)
		assert.True(t, entry.Active(), "same-day undo restores the same entry")
		assert.Equal(t, plan.Items[0].Position, entry.Position)
		assert.Equal(t, 2, restored.Remaining())
	})
}

func TestStudyNewWordAgainJustBeforeFiveStartsTheNextDayAsRecognition(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepare("de")
	s.clearTodayPlan()
	page := s.page()
	require.Contains(t, page, `study-card__kind--new`)
	word := s.currentCard()

	// 04:55 Europe/Berlin on 26 November is still the 25 November Study day.
	s.clock.Set(time.Date(2026, 11, 26, 3, 55, 0, 0, time.UTC))
	page = s.page()
	require.Equal(t, http.StatusSeeOther, s.gradePlanCardAs(page, "again").Code)
	assert.Equal(t, domain.StudyStateLearning, s.progressByID(word.ID).Memory.State)

	// 05:05 Europe/Berlin starts 26 November: the prior-day graded learning
	// card is admitted as a recognition review entry.
	s.clock.Set(time.Date(2026, 11, 26, 4, 5, 0, 0, time.UTC))
	next := s.page()
	plan := s.dayPlan("de", "2026-11-26")
	require.Len(t, plan.Items, 1)
	assert.Equal(t, domain.StudyDayPlanReview, plan.Items[0].Kind)
	assert.Equal(t, "haus", plan.Items[0].Item.CanonicalLemma)
	assert.Contains(t, next, `name="plan_kind" value="review"`)
}

func TestStudyRetiredBatchAddressesRedirectAndRecordNothingOverPostgres(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.page()
	planBefore := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	progressBefore := s.progress()

	for _, path := range []string{"/study/batches/take", "/study/batches/decline"} {
		get := getAs(t, s.h, path, s.cookies)
		assert.Equal(t, http.StatusFound, get.Code, path)
		assert.Equal(t, "/de/study", get.Header().Get("Location"), path)
		post := s.post(path, url.Values{"language": {"de"}, "offer": {"1"}})
		assert.Equal(t, http.StatusSeeOther, post.Code, path)
		assert.Equal(t, "/de/study", post.Header().Get("Location"), path)
	}
	assert.Equal(t, planBefore, s.dayPlan("de", domain.StudyDay(s.clock.Now())))
	assert.Equal(t, progressBefore, s.progress())
}

func TestStudyOverviewCountsIncompletePlanEntriesWithoutANewWordFigure(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.seedBook("fresh",
		testutil.CorpusWord{Lemma: "licht", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "mond", UPOS: "NOUN", Occurrences: 1})
	s.prepare("de")
	s.clearTodayPlan()
	overview := getAs(t, s.h, "/study", s.cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	body := overview.Body.String()
	_, rows := overviewRowsFromPage(t, body)
	assert.NotContains(t, rows["de"], "New words left in today's plan")
	assert.NotContains(t, rows["de"], `study-overview__new-words`)
	assert.Contains(t, rows["de"], "4 cards left", "the row counts the plan's incomplete entries, new words included")
	assert.NotContains(t, body, "more new word", "the waiting line is retired")
	assert.NotContains(t, body, "batches left")

	reading := getAs(t, s.h, "/reading", s.cookies).Body.String()
	assert.Contains(t, reading, `aria-label="Study, 4 reviews due"`, "the due chip still counts every incomplete plan entry")
}
