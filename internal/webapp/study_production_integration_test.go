//go:build integration

package webapp

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionBandTable puts each Production test word in the Production band,
// with stated numbers rather than real wordfreq data (spec #4092 Testing
// Decisions).
var productionBandTable = domain.StudyFrequencyTable{"haus": 4.2, "buch": 4.2, "maus": 4.2}

// newProductionHarness is a German harness whose dictionary index holds "haus",
// so a Production answer shows the word's forms. Its analyzed Book carries the
// words the Production seeds use, with Read text over the whole Book. No word
// is due and no new word waits, so Today's plan can show a Production card.
func newProductionHarness(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t)})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": productionBandTable}))
	s.clock.Set(berlinTime(t, 25, 9))
	s.seedBook("production",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "maus", UPOS: "NOUN", Occurrences: 1})
	return s
}

// productionOccurrence is the seeded Production Book's current-analysis
// occurrence of a lemma.
type productionOccurrence struct {
	BookID, RunID, CorpusID       string
	SentenceOrdinal, TokenOrdinal int64
	Sentence, TargetWord          string
}

// productionOccurrenceOf finds the seeded Production Book's current-analysis
// occurrence of a lemma, so a material points into Read text as prepared
// material does.
func (s *studyHarness) productionOccurrenceOf(t *testing.T, lemma string) productionOccurrence {
	t.Helper()
	var occurrence productionOccurrence
	err := s.store.Pool().QueryRow(s.ctx, `
SELECT cai.book_id::text, cs.analysis_run_id::text, cs.corpus_id::text,
       cs.sentence_ordinal, ct.token_ordinal, cs.sentence_text, ct.surface
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id AND cs.corpus_id=cai.corpus_id
  JOIN corpus_tokens ct ON ct.owner_id=cs.owner_id AND ct.analysis_run_id=cs.analysis_run_id AND ct.corpus_id=cs.corpus_id AND ct.sentence_ordinal=cs.sentence_ordinal
 WHERE cai.owner_id=$1 AND ct.canonical_lemma=$2
 ORDER BY cai.book_id, cs.sentence_ordinal, ct.token_ordinal
 LIMIT 1`, s.owner.ID, lemma).Scan(
		&occurrence.BookID, &occurrence.RunID, &occurrence.CorpusID,
		&occurrence.SentenceOrdinal, &occurrence.TokenOrdinal, &occurrence.Sentence, &occurrence.TargetWord)
	require.NoError(t, err, "the seeded Production Book holds %q", lemma)
	return occurrence
}

// seedProductionWord puts "haus" in study on a Mature schedule, with ready
// material carrying a translated sentence, not due today, so Today's plan can
// offer its first Production attempt.
func (s *studyHarness) seedProductionWord() domain.StudyProgress {
	s.t.Helper()
	return s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
}

// seedProductionWordFor is seedProductionWord for one of the seeded Book's
// words, with the Gloss and translation the card shows.
func (s *studyHarness) seedProductionWordFor(lemma, gloss, translation string) domain.StudyProgress {
	s.t.Helper()
	return s.seedProductionWordWithTargets(lemma, gloss, translation, nil)
}

// seedProductionWordWithTargets is seedProductionWordFor whose sentence
// translation carries the given English target alignment.
func (s *studyHarness) seedProductionWordWithTargets(lemma, gloss, translation string, targets []string) domain.StudyProgress {
	s.t.Helper()
	return s.seedProductionWordIn("de", lemma, "NOUN", gloss, translation, targets)
}

// seedProductionWordIn is seedProductionWordWithTargets for any study language
// and part of speech.
func (s *studyHarness) seedProductionWordIn(language, lemma, upos, gloss, translation string, targets []string) domain.StudyProgress {
	s.t.Helper()
	occurrence := s.productionOccurrenceOf(s.t, lemma)
	if targets == nil {
		targets = []string{}
	}
	targetsJSON, err := json.Marshal(targets)
	require.NoError(s.t, err)
	now := s.clock.Now()
	var id string
	err = s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation, sentence_translation_targets)
  VALUES ($1, $2, $3, $4, 'ready', $5, $6, $7, $8, $9, $10, $11, $12, $13, $14::jsonb)
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
  state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, $2, $3, $4, id, $15, $12, 'review', $16, 5, 5, $17, 6, $18 FROM m
RETURNING id::text`,
		s.owner.ID, language, lemma, upos, occurrence.BookID, occurrence.RunID, occurrence.CorpusID,
		occurrence.SentenceOrdinal, occurrence.TokenOrdinal, occurrence.Sentence, occurrence.TargetWord,
		gloss, translation, targetsJSON,
		now.AddDate(0, 0, -60), now.AddDate(0, 0, 30), domain.MatureDays, now.AddDate(0, 0, -30)).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByIDIn(language, id)
}

// progressByIDIn is progressByID in any study language.
func (s *studyHarness) progressByIDIn(language, id string) domain.StudyProgress {
	s.t.Helper()
	progress, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, language)
	require.NoError(s.t, err)
	for _, item := range progress {
		if item.ID == id {
			return item
		}
	}
	s.t.Fatalf("no study progress %s in %s", id, language)
	return domain.StudyProgress{}
}

// productionProgress is the word's stored Production progress.
func (s *studyHarness) productionProgress(progressID string) (domain.ProductionProgress, bool) {
	s.t.Helper()
	rows, err := s.store.ListStudyProduction(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range rows {
		if item.ProgressID == progressID {
			return item, true
		}
	}
	return domain.ProductionProgress{}, false
}

// productionLog is the word's stored production review log.
func (s *studyHarness) productionLog(progressID string) []domain.StudyProductionReviewLog {
	s.t.Helper()
	production, ok := s.productionProgress(progressID)
	if !ok {
		return nil
	}
	logs, err := s.store.ListStudyProductionReviewLog(s.ctx, s.owner.ID, production.ID)
	require.NoError(s.t, err)
	return logs
}

// TestStudyTodayServesAProductionCardForAMatureWord is the Production area's
// essential end-to-end path (spec #3620): Today's daily plan offers a Mature
// word its Production card, blanking the word over the sentence's translation
// cue. The card's exact markup, its reveal and its rotation are render and
// domain tests.
func TestStudyTodayServesAProductionCardForAMatureWord(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedProductionWordWithTargets("haus", "a building", "Here stands the house in the sentence.", []string{"house"})

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	item, ok := planItemForLemmaKind(plan, "haus", domain.StudyDayPlanFirstProduction)
	require.True(t, ok, "Today's plan holds the Mature word's first Production attempt")
	t.Run("the Mature word gets a Production card with its translation cue", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-production-heading"`, "the Mature word gets a Production card")
		require.Contains(t, page, "Production")
		require.Contains(t, page, `id="study-production-translation"`)
		require.Contains(t, page, "Here stands the <mark>house</mark> in the sentence.", "the translation is the cue, its English target alignment emphasised")
	})
	t.Run("the sentence is blanked above its cue", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<span class="study-card__blank" data-study-replaced><span class="sr-only">Blank</span></span>`, "the word is blanked")
		require.Contains(t, page, `<mark class="study-card__target" data-study-answer hidden>`, "the word is present but hidden before the answer")
		require.Less(t, strings.Index(page, `class="study-card__blank"`), strings.Index(page, `id="study-production-translation"`), "the translation is below the blank")
	})
	t.Run("the answer side's More menu waits hidden with Don't practise producing, Discard and Report", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
		require.Contains(t, page, `class="study-more"`)
		require.Contains(t, page, `id="study-dont-practise-producing"`)
		require.Contains(t, page, `<span>Don't practise producing <strong lang="de">Haus</strong> (noun)</span>`)
		require.Contains(t, page, `id="study-discard"`)
		require.Contains(t, page, `<span>Never study <strong lang="de">Haus</strong> (noun)<span class="sr-only"> everywhere</span></span>`)
		require.Less(t, strings.Index(page, `id="study-dont-practise-producing"`), strings.Index(page, `id="study-discard"`))
		require.Less(t, strings.Index(page, `id="study-discard"`), strings.Index(page, `id="study-report"`), "Report follows Discard")
		require.Contains(t, page, `id="study-report"`)
		require.NotContains(t, page, `class="study-session__more"`)
		require.NotContains(t, page, "Already known", "a Production card never offers Already known")
	})
	t.Run("the card carries no retired reason line or marker", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "data-study-reason")
		require.NotContains(t, page, `name="keep-going"`)
		require.NotContains(t, page, `name="card"`)
	})
	t.Run("Show answer fills the blank and names the word", func(t *testing.T) {
		t.Parallel()
		revealed := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
		require.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>haus</mark>`, "Show answer marks the word in its sentence")
		require.Contains(t, revealed, `<span class="study-card__blank" data-study-replaced hidden>`, "the answer hides the blank it fills")
		require.Contains(t, revealed, `id="study-production-headword"`, "the answer names the citation headword")
		require.Contains(t, revealed, "das Haus, die Häuser", "the answer gives the dictionary forms the question side did not")
		require.NotContains(t, revealed, `id="study-production-pos"`, "the part-of-speech hint gives way to the headword row")
	})
	t.Run("the Production form's Show answer reveals the planned card", func(t *testing.T) {
		t.Parallel()
		revealed := getAs(t, s.h, "/de/study?answer=1&production=1&context_kind=introducing&plan_kind="+string(item.Kind), s.cookies).Body.String()
		require.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>haus</mark>`, "the named Production card's answer is shown")
		require.Contains(t, revealed, `id="study-production-headword"`)
	})
}

// TestStudyTodayProductionGradeWritesOnlyProductionState is the Production
// area's second essential end-to-end path (spec #3620): grading the card the
// page served creates the word's Production progress and leaves Study progress,
// maturity and the review log untouched.
func TestStudyTodayProductionGradeWritesOnlyProductionState(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	require.Empty(t, s.productionLog(word.ID), "no production grade yet")

	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"), "the final grade lands on the overview with today's completion")

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok, "the first grade creates Production progress")
	assert.EqualValues(t, 1, production.Memory.Reps)
	assert.Equal(t, domain.StudyStateReview, production.Memory.State, "Got it graduates the production memory, as an introduction")
	assert.EqualValues(t, 1, production.Memory.ScheduledDays, "an introducing Got it is due the next Study day")
	assert.True(t, domain.NextStudyDayStart(s.clock.Now()).Equal(production.Memory.Due))
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeGotIt, logs[0].Grade)
	assert.Equal(t, word.MaterialID, logs[0].MaterialID)
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind)

	// Study progress, the review log and maturity are untouched.
	after := s.progressByID(word.ID)
	assert.Equal(t, word.Memory.Reps, after.Memory.Reps, "a production grade never grades the recognition card")
	assert.Equal(t, word.Memory.ScheduledDays, after.Memory.ScheduledDays)
	assert.True(t, domain.IsStudyMature(after), "production never ends maturity")
	assert.Empty(t, s.reviewLog(word.ID), "a production grade never writes the review log")

	// A repeated tap of the same card is ignored.
	again := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Len(t, s.productionLog(word.ID), 1, "a repeated tap grades once")
}

// TestStudyTodayServesNoProductionCardOutsideTheProductionBand proves Today's
// plan withholds Production cards for a Mature word above the band, below the
// band, or absent from its covered language's table.
func TestStudyTodayServesNoProductionCardOutsideTheProductionBand(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		table domain.StudyFrequencyTable
	}{
		{"above the band", domain.StudyFrequencyTable{"haus": 5.0, "buch": 4.2, "maus": 4.2}},
		{"below the band", domain.StudyFrequencyTable{"haus": 3.4, "buch": 4.2, "maus": 4.2}},
		{"word absent from the table", domain.StudyFrequencyTable{"buch": 4.2, "maus": 4.2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newProductionHarness(t)
			s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": tc.table}))
			s.seedProductionWord()

			page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
			assert.NotContains(t, page, `id="study-production-heading"`, "a word outside the band gets no Production card")
			assert.NotContains(t, page, `id="study-card-heading"`)
			plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
			assert.Empty(t, planProductionItems(plan))
		})
	}
}

// TestStudyTodayServesNoProductionCardForLatinWord proves a language without
// frequency data has no Production band, so even a card-ready Mature Latin word
// gets no Production card (ADR 0192 §2, §3).
func TestStudyTodayServesNoProductionCardForLatinWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyLatin()})
	s.clock.Set(berlinTime(t, 25, 9))
	s.seedBookIn("la", "production", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 1})
	word := s.seedProductionWordIn("la", "dico", "VERB", "to say", "Here says the word in the sentence.", nil)
	require.True(t, domain.IsStudyMature(word), "the Latin word is card-ready: Mature with a ready material")
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(t, err)
	require.Equal(t, domain.StudyMaterialReady, material.State)

	response := getAs(t, s.h, "/la/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, response.Code)
	page := response.Body.String()
	assert.NotContains(t, page, `id="study-production-heading"`, "a language without frequency data has no Production band")
	plan := s.dayPlan("la", domain.StudyDay(s.clock.Now()))
	assert.Empty(t, planProductionItems(plan))
}

// TestStudyTodayKeepsProductionProgressOfAWordOutsideTheBand proves a word
// that leaves the Production band stops getting cards but keeps its Production
// progress and review log untouched (ADR 0192 §3, §4).
func TestStudyTodayKeepsProductionProgressOfAWordOutsideTheBand(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`, "in band the Mature word gets a Production card")
	form := productionGradeForm(t, page, "got-it")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	before, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	logsBefore := s.productionLog(word.ID)
	require.Len(t, logsBefore, 1)

	s.clock.Set(berlinTime(t, 26, 9))
	for _, tc := range []struct {
		name string
		zipf float64
	}{
		{"above the band", 5.0},
		{"below the band", 3.4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.clearTodayPlanFor("de")
			s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
				"haus": tc.zipf, "buch": 4.2, "maus": 4.2,
			}}))
			page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
			assert.NotContains(t, page, `id="study-production-heading"`, "an out-of-band word gets no Production card")
			after, ok := s.productionProgress(word.ID)
			require.True(t, ok, "the word keeps its Production progress")
			assert.Equal(t, before, after, "the Production progress is untouched")
			assert.Equal(t, logsBefore, s.productionLog(word.ID), "the Production review log is untouched")
		})
	}
}

// productionGradeForm reads the rendered Production grade form for grade from
// the page's HTML, as the browser would submit it.
func productionGradeForm(t *testing.T, page, grade string) url.Values {
	t.Helper()
	forms := regexp.MustCompile(`(?s)<form[^>]*action="/study/production/grades"[^>]*>(.*?)</form>`).FindAllStringSubmatch(page, -1)
	inputs := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"\s*/?>`)
	for _, match := range forms {
		form := url.Values{}
		for _, input := range inputs.FindAllStringSubmatch(match[1], -1) {
			form.Set(input[1], html.UnescapeString(input[2]))
		}
		if form.Get("grade") == grade {
			return form
		}
	}
	t.Fatalf("no Production grade form for %q on the page", grade)
	return nil
}

// TestStudyTodayProductionGradeRequiresAPlannedEntry proves a Production grade
// without its plan entry records nothing: Production is served only through
// Today's daily plan.
func TestStudyTodayProductionGradeRequiresAPlannedEntry(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`)
	form := productionGradeForm(t, page, "got-it")
	form.Del("plan_kind")
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	_, ok := s.productionProgress(word.ID)
	assert.False(t, ok, "a grade outside the plan creates no Production progress")
	assert.Empty(t, s.productionLog(word.ID), "a grade outside the plan writes no Production log")
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 0, plan.AnswerCount)
	assert.True(t, plan.Items[0].CompletedAt.IsZero())
}

// TestStudyProductionGradeRefusesAWordThatLeftTheProductionBand proves a card
// rendered while the word was in band writes nothing once the word leaves it.
func TestStudyProductionGradeRefusesAWordThatLeftTheProductionBand(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	require.Contains(t, page, `id="study-production-heading"`, "the card was rendered while in band")
	stale := productionGradeForm(t, page, "got-it")
	assert.Equal(t, word.ID, stale.Get("progress"), "the rendered form grades the word")
	assert.Equal(t, "0", stale.Get("reps"), "the rendered form carries the production rep count shown")
	planBefore := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	studyBefore := s.progressByID(word.ID)
	reviewBefore := s.reviewLog(word.ID)

	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 5.0, "buch": 4.2, "maus": 4.2,
	}}))
	response := s.post("/study/production/grades", stale)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"), "an ineligible grade returns to Today")

	_, ok := s.productionProgress(word.ID)
	assert.False(t, ok, "no Production progress is created")
	assert.Empty(t, s.productionLog(word.ID), "the production review log is unchanged")
	assert.Equal(t, studyBefore, s.progressByID(word.ID), "Study progress is unchanged")
	assert.Equal(t, reviewBefore, s.reviewLog(word.ID), "the review log is unchanged")
	planAfter := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	assert.Equal(t, 0, planAfter.AnswerCount)
	assert.Equal(t, planBefore.Items[0].CompletedAt, planAfter.Items[0].CompletedAt)
}
