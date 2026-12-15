//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analysisinsights"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningWords are the words the Most-common harness seeds: five German nouns
// whose stated frequencies order them, with one in study and one discarded.
func screeningWords() []testutil.CorpusWord {
	return []testutil.CorpusWord{
		{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		{Lemma: "buch", UPOS: "NOUN", Occurrences: 6},
		{Lemma: "tisch", UPOS: "NOUN", Occurrences: 3},
		{Lemma: "wiese", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
	}
}

// screeningFrequenciesForScreening states the frequency table the harness's
// store and page share.
func screeningFrequenciesForScreening() domain.StudyFrequencySource {
	return studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 5.0, "buch": 4.5, "tisch": 4.0, "wiese": 3.8, "baum": 3.0,
	}})
}

// seedScreeningWords seeds the Book and puts Baum in study and Tisch in the
// learner's discards, so both are ineligible. It returns the Book.
func (s *studyHarness) seedScreeningWords() domain.Book {
	s.t.Helper()
	s.useFrequencies(screeningFrequenciesForScreening())
	book := s.seedBook("reading", screeningWords()...)
	s.seedScreeningStudyWord("baum")
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'de', 'tisch', 'NOUN', $2)`, s.owner.ID, s.clock.Now())
	require.NoError(s.t, err)
	return book
}

// seedScreeningStudyWord puts a word in study, due tomorrow so it is not a
// review Today must show.
func (s *studyHarness) seedScreeningStudyWord(lemma string) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', $2, 'NOUN', id, $3, 'seeded', 'review', $4, 5, 5, 1, 1, $3 FROM m`,
		s.owner.ID, lemma, s.clock.Now(), s.clock.Now().AddDate(0, 0, 1))
	require.NoError(s.t, err)
}

// TestStudyChecklistLandingShowsMostCommonWaitingAndComingUpPicker holds the
// landing page: it lists Most common with its waiting figure, starts it with a
// link, and shows the Coming-up source with the source Book and span picker
// inline (ADR 0191 §1-§2).
func TestStudyChecklistLandingShowsMostCommonWaitingAndComingUpPicker(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	response := getAs(t, s.h, "/de/study/checklist", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-most-common-waiting">3 words waiting`)
	assert.Contains(t, page, `id="study-checklist-most-common-checked">0 words checked`)
	assert.Contains(t, page, `id="study-checklist-most-common-start"`)
	assert.Contains(t, page, `href="/de/study/checklist/most-common"`)
	assert.Contains(t, page, `id="study-checklist-coming-up-heading">Coming up`)
	assert.Contains(t, page, `id="study-checklist-coming-up-empty"`, "a language with no source Book says so")
}

// TestStudyChecklistLandingSaysNoWordsAndOffersNoStart holds an offered source
// with no words waiting: the landing page says so and offers no start, and the
// direct page shows the Checklist empty state (ADR 0191 §2).
func TestStudyChecklistLandingSaysNoWordsAndOffersNoStart(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("haus")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1})

	response := getAs(t, s.h, "/de/study/checklist", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-most-common-empty">No common words are waiting to check.`)
	assert.Contains(t, page, `id="study-checklist-most-common-checked">0 words checked`)
	assert.NotContains(t, page, `id="study-checklist-most-common-start"`)
	assert.NotContains(t, page, `href="/de/study/checklist/most-common"`)

	direct := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, direct.Code)
	assert.Contains(t, direct.Body.String(), "No words left to check")
	assert.NotContains(t, direct.Body.String(), `id="study-checklist-words"`)
}

// TestStudyChecklistSourcesFollowStatusPolicyAndFrequency holds availability by
// Study status, card policy and External frequency evidence: Most common needs
// Acquiring with frequency evidence, Coming up needs the modern-language route
// in Acquiring or Maintaining, and a language with no source (Paused, Latin,
// Ancient Greek) sends both Checklist pages back to Study (ADR 0191 §1-§2).
func TestStudyChecklistSourcesFollowStatusPolicyAndFrequency(t *testing.T) {
	t.Parallel()
	capabilities := staticCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", DisplayName: "German", SupportedFeatures: []string{analyzer.FeatureDepparse}, Ready: true},
		{Language: "la", DisplayName: "Latin", Ready: true},
		{Language: "grc", DisplayName: "Ancient Greek", Ready: true},
	}}}
	for name, tc := range map[string]struct {
		language           string
		status             domain.StudyStatus
		seed               func(*studyHarness)
		landingOffered     bool
		mostCommonLocation string
	}{
		"German Maintaining offers only Coming up": {
			language: "de", status: domain.StudyStatusMaintaining,
			seed: func(s *studyHarness) {
				s.useFrequencies(screeningFrequenciesForScreening())
				s.seedBook("reading", screeningWords()...)
			},
			landingOffered: true, mostCommonLocation: "/de/study/checklist",
		},
		"German Paused offers no source": {
			language: "de", status: domain.StudyStatusPaused,
			seed: func(s *studyHarness) {
				s.useFrequencies(screeningFrequenciesForScreening())
				s.seedBook("reading", screeningWords()...)
			},
			mostCommonLocation: "/de/study",
		},
		"Dutch Acquiring with no frequency data offers only Coming up": {
			language: "nl", status: domain.StudyStatusAcquiring,
			seed: func(s *studyHarness) {
				s.seedBookIn("nl", "dutch", testutil.CorpusWord{Lemma: "huis", UPOS: "NOUN", Occurrences: 2})
			},
			landingOffered: true, mostCommonLocation: "/nl/study/checklist",
		},
		"Latin offers no source": {
			language: "la", status: domain.StudyStatusAcquiring,
			seed: func(s *studyHarness) {
				s.seedBookIn("la", "latin", testutil.CorpusWord{Lemma: "dico", UPOS: "VERB", Occurrences: 2})
			},
			mostCommonLocation: "/la/study",
		},
		"Ancient Greek offers no source": {
			language: "grc", status: domain.StudyStatusAcquiring,
			seed: func(s *studyHarness) {
				s.seedBookIn("grc", "greek", testutil.CorpusWord{Lemma: "λόγος", UPOS: "NOUN", Occurrences: 2})
			},
			mostCommonLocation: "/grc/study",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: capabilities})
			tc.seed(s)
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, tc.language, tc.status, s.clock.Now()))

			landing := getAs(t, s.h, "/"+tc.language+"/study/checklist", s.cookies)
			if tc.landingOffered {
				require.Equal(t, http.StatusOK, landing.Code)
				assert.Contains(t, landing.Body.String(), `id="study-checklist-coming-up-heading"`)
				assert.NotContains(t, landing.Body.String(), `id="study-checklist-most-common"`)
			} else {
				require.Equal(t, http.StatusSeeOther, landing.Code)
				assert.Equal(t, "/"+tc.language+"/study", landing.Header().Get("Location"))
			}

			mostCommon := getAs(t, s.h, "/"+tc.language+"/study/checklist/most-common", s.cookies)
			require.Equal(t, http.StatusSeeOther, mostCommon.Code)
			assert.Equal(t, tc.mostCommonLocation, mostCommon.Header().Get("Location"))
		})
	}
}

// TestStudyChecklistMostCommonShowsTheWordsMetInReadText holds the page: words
// met in Read text wait in frequency order, a word in study and a Discarded
// word stay out, and the page shows no sentence or Gloss (ADR 0179 §2-§4,
// ADR 0191 §2-§3).
func TestStudyChecklistMostCommonShowsTheWordsMetInReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	response := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()

	for _, shown := range []string{"Haus", "Buch", "Wiese"} {
		assert.Contains(t, page, shown)
	}
	assert.NotContains(t, page, "Tisch", "a Discarded word stays out")
	assert.NotContains(t, page, "Baum", "a word in study stays out")
	assert.Contains(t, page, `id="study-checklist-count">3 words.`)
	assert.Contains(t, page, `id="study-checklist-words"`)
	assert.Less(t, strings.Index(page, "Haus"), strings.Index(page, "Buch"), "the most common word leads")
	assert.Less(t, strings.Index(page, "Buch"), strings.Index(page, "Wiese"), "frequency orders the page")
	assert.Contains(t, page, "Noun", "the page shows the part of speech")
}

// TestStudyChecklistMostCommonPageWorksWithoutJavaScript holds the page is one
// plain GET with no script behind it: a learner can open it and answer it with
// scripting off, every word starting Already known with its own Not yet and
// Discard controls.
func TestStudyChecklistMostCommonPageWorksWithoutJavaScript(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()

	response := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-words"`)
	assert.Equal(t, 3, strings.Count(page, `class="study-checklist__word"`))
	assert.Contains(t, page, `action="/study/checklist/most-common/confirm"`, "Confirm is one plain form")
	assert.Contains(t, page, `id="study-checklist-confirm"`)
	assert.Contains(t, page, `>Confirm<`)
	assert.Equal(t, 3, strings.Count(page, `type="checkbox" name="not_yet"`),
		"every word has a plain Not yet control")
	assert.NotRegexp(t, `name="not_yet" value="[^"]*" checked`, page, "every word starts Already known")
	assert.Equal(t, 3, strings.Count(page, `type="checkbox" name="discard"`),
		"every word has a plain Discard control")
	assert.NotRegexp(t, `name="discard" value="[^"]*" checked`, page, "no word starts Discarded")
	assert.Contains(t, page, `id="study-checklist-hint"`, "the page states the default")
	assert.NotContains(t, page, "study-card__sentence")
}

// screeningCorpusID is the corpus of the Book the harness seeded.
func (s *studyHarness) screeningCorpusID(book domain.Book) string {
	s.t.Helper()
	var corpusID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx,
		`SELECT corpus_id::text FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`,
		s.owner.ID, book.ID).Scan(&corpusID))
	return corpusID
}

// TestStudyChecklistMostCommonConfirmAnswersThePageAlreadyKnown holds a whole
// page answering Already known: its words become Mature at once, raise the
// Book's Mature coverage, record screening events with the spread's due dates,
// and leave the batch ledger, the new-word allowance and Today's finish line
// untouched (ADR 0179 §1, §6-§7, ADR 0191 §3-§4).
func TestStudyChecklistMostCommonConfirmAnswersThePageAlreadyKnown(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.seedScreeningWords()
	corpusID := s.screeningCorpusID(book)
	before, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)
	todayBefore, ledgerBefore := s.today(), s.ledger()
	allowanceBefore := domain.StudyNewWordCount(s.progress(), s.clock.Now())

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 3, "Haus, Buch and Wiese are eligible")

	response := s.post("/study/checklist/most-common/confirm", url.Values{"language": {"de"}, "word": values})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))

	progress := s.progress()
	require.Len(t, progress, 4, "the three words join Baum in study")
	due := domain.NextStudyDayStart(s.clock.Now())
	screened := 0
	for _, word := range progress {
		if !word.Screened {
			continue
		}
		screened++
		assert.True(t, domain.IsStudyMature(word), "%s is Mature at once", word.CanonicalLemma)
		assert.True(t, due.Equal(word.Memory.Due), "%s is due on the next Study day", word.CanonicalLemma)
		assert.Equal(t, word.CanonicalLemma, word.LearnedMeaning)
		logs := s.reviewLog(word.ID)
		assert.Empty(t, logs, "Already known is never a grade")
	}
	assert.Equal(t, 3, screened)

	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 3)
	for _, event := range events {
		assert.Equal(t, domain.StudyAlreadyKnownScreening, event.Source)
	}

	after, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)
	assert.Equal(t, before.MatureTokenCount+9, after.MatureTokenCount, "Haus, Buch and Wiese count Mature at once")
	assert.Greater(t, after.MatureTokenCount, before.MatureTokenCount)

	assert.Equal(t, todayBefore, s.today(), "the Checklist is not part of Today's finish line")
	assert.Equal(t, ledgerBefore, s.ledger(), "the Checklist writes no batch ledger")
	assert.Equal(t, allowanceBefore, domain.StudyNewWordCount(s.progress(), s.clock.Now()),
		"the Checklist does not count against the new-word allowance")

	landing := getAs(t, s.h, "/de/study/checklist", s.cookies).Body.String()
	assert.Contains(t, landing, `id="study-checklist-most-common-empty"`, "no words wait after the page")
	assert.Contains(t, landing, `id="study-checklist-most-common-checked">3 words checked`)
	assert.Contains(t, getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String(), "No words left to check")
}

// TestStudyChecklistMostCommonConfirmSpreadsFirstReviewsAcrossPages holds the
// store's first-review load: a full day's 40 words push the next page to the
// following Study day, and a word that has had its first review frees its place
// (ADR 0179 §7).
func TestStudyChecklistMostCommonConfirmSpreadsFirstReviewsAcrossPages(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	lemmas := make([]string, 0, domain.ScreeningFirstReviewsPerDay+2)
	words := make([]testutil.CorpusWord, 0, cap(lemmas))
	for i := range cap(lemmas) {
		lemma := fmt.Sprintf("wort%02d", i)
		lemmas = append(lemmas, lemma)
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(lemmas...)}))
	s.seedBook("reading", words...)
	identities := make([]domain.StudyItem, 0, len(lemmas))
	for _, lemma := range lemmas {
		identities = append(identities, domain.WordItem("de", lemma, "NOUN", ""))
	}
	confirm := func(from, to int) {
		t.Helper()
		skipped, err := s.store.RecordStudyScreeningPage(s.ctx, s.owner.ID, "de", domain.StudyScreeningAnswer{
			Words: identities[from:to], AnsweredAt: s.clock.Now(),
		})
		require.NoError(t, err)
		require.Empty(t, skipped)
	}
	dueOf := func(lemma string) time.Time {
		t.Helper()
		for _, word := range s.progress() {
			if word.CanonicalLemma == lemma {
				return word.Memory.Due
			}
		}
		require.FailNow(t, "no progress for "+lemma)
		return time.Time{}
	}

	confirm(0, domain.ScreeningFirstReviewsPerDay)
	confirm(domain.ScreeningFirstReviewsPerDay, domain.ScreeningFirstReviewsPerDay+1)
	next := domain.NextStudyDayStart(s.clock.Now())
	following := domain.NextStudyDayStart(next)
	assert.True(t, next.Equal(dueOf(lemmas[0])), "a full day spreads its words on the next Study day")
	assert.True(t, following.Equal(dueOf(lemmas[domain.ScreeningFirstReviewsPerDay])),
		"the word after a full day moves to the following one")

	// Its first review frees one of the next day's places.
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
SELECT $1, p.id, p.material_id, 'got-it', $2, $3, '{}'::jsonb, '{}'::jsonb
  FROM study_progress p
 WHERE p.owner_id = $1 AND p.language = 'de' AND p.canonical_lemma = $4`,
		s.owner.ID, s.clock.Now(), domain.StudyDay(s.clock.Now()), lemmas[0])
	require.NoError(t, err)
	confirm(domain.ScreeningFirstReviewsPerDay+1, domain.ScreeningFirstReviewsPerDay+2)
	assert.True(t, next.Equal(dueOf(lemmas[domain.ScreeningFirstReviewsPerDay+1])),
		"a reviewed word frees the next day's place")
}

// TestStudyChecklistMostCommonNotYetNeverReturnsAndIsIntroducedOrdinarily holds
// ADR 0179 §9: a Not yet answer writes no Study progress and changes no
// coverage, the word never returns to the Most-common source, and it is
// introduced in the ordinary way when a New-word batch reaches it.
func TestStudyChecklistMostCommonNotYetNeverReturnsAndIsIntroducedOrdinarily(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("haus", "buch")}))
	book := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	corpusID := s.screeningCorpusID(book)
	before, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	require.Len(t, screeningFormWords(t, page), 2)
	assert.Contains(t, strings.ToLower(page), "buch", "the page shows the word before the answer")
	buch := screeningWordValue(domain.WordItem("de", "buch", "NOUN", ""))
	response := s.post("/study/checklist/most-common/confirm", url.Values{"language": {"de"}, "word": {buch}, "not_yet": {buch}})
	require.Equal(t, http.StatusSeeOther, response.Code)

	assert.Empty(t, s.progress(), "Not yet claims nothing: no Study progress")
	next := strings.ToLower(getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String())
	assert.NotContains(t, next, "buch", "a word answered Not yet never returns to the Most-common source")
	assert.Contains(t, next, "haus", "the rest of the page still waits")
	after, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)
	assert.Equal(t, before.MatureTokenCount, after.MatureTokenCount, "Not yet changes no coverage")

	// The word is still an ordinary New-word candidate, introduced with its Gloss.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	s.prepare("de")
	s.take()
	progress := s.progress()
	require.Len(t, progress, 2, "the batch introduces both words")
	var introduced domain.StudyProgress
	for _, word := range progress {
		if word.CanonicalLemma == "buch" {
			introduced = word
		}
	}
	require.Equal(t, "buch", introduced.CanonicalLemma, "the word answered Not yet is still a New-word candidate")
	assert.Equal(t, "the buch (gloss)", introduced.LearnedMeaning)
	assert.False(t, introduced.Screened, "the ordinary introduction is not a screened answer")
}

// TestStudyChecklistMostCommonConfirmSkipsAWordNoLongerEligible holds a stale
// page: a word that entered study after the page was shown is left untouched
// and reported, and the rest of the page still confirms (ADR 0179 §5).
func TestStudyChecklistMostCommonConfirmSkipsAWordNoLongerEligible(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedScreeningWords()
	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	values := screeningFormWords(t, page)

	// Haus enters study after the page was computed.
	s.seedScreeningStudyWord("haus")

	response := s.post("/study/checklist/most-common/confirm", url.Values{"language": {"de"}, "word": values})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common?skipped=1", response.Header().Get("Location"))

	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 2, "the rest of the page still confirms")
	for _, event := range events {
		assert.Equal(t, domain.StudyAlreadyKnownScreening, event.Source)
		assert.NotEqual(t, "haus", event.CanonicalLemma, "the stale word is left untouched")
	}

	next := getAs(t, s.h, "/de/study/checklist/most-common?skipped=1", s.cookies).Body.String()
	assert.Contains(t, next, `id="study-checklist-skipped"`)
	assert.Contains(t, next, "1 word was no longer available and was left untouched.")
}

// TestStudyChecklistMostCommonLeavingBeforeConfirmingRecordsNothing holds that
// opening a Checklist page and leaving records nothing: no Study progress,
// events or Discards (ADR 0191 §3).
func TestStudyChecklistMostCommonLeavingBeforeConfirmingRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	s.seedBook("reading", screeningWords()...)

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.Len(t, screeningFormWords(t, page.Body.String()), 5)

	assert.Empty(t, s.progress(), "leaving before Confirm writes no Study progress")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
}

// confirmChecklistMostCommonPage submits the words the German Most-common
// Checklist page shows.
func (s *studyHarness) confirmChecklistMostCommonPage() {
	s.t.Helper()
	page := getAs(s.t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(s.t, http.StatusOK, page.Code)
	values := screeningFormWords(s.t, page.Body.String())
	require.NotEmpty(s.t, values)
	response := s.post("/study/checklist/most-common/confirm", url.Values{"language": {"de"}, "word": values})
	require.Equal(s.t, http.StatusSeeOther, response.Code)
}

// TestScreenedWordsFirstReviewIsPreparedFromReadTextWithoutACorrection is the
// screened word's essential path (ADR 0179 §8): confirming writes no provider
// call; when its first review comes due the word waits for its first material,
// not a correction; the material prepared from Read text then serves the
// review without the Corrected mark.
func TestScreenedWordsFirstReviewIsPreparedFromReadTextWithoutACorrection(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	book := s.seedBook("screening", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.confirmChecklistMostCommonPage()

	screenedLemma := s.word("haus").CanonicalLemma
	assert.Zero(t, providerCallsFor(s, screenedLemma), "confirming a page calls no provider")
	assert.NotContains(t, s.materialByLemma(), "haus", "confirming prepares no material")

	// The first review is due on the next Study day. Until its material is
	// prepared the review waits for its sentence, not for a correction.
	s.clock.Set(berlinTime(t, 26, 8))
	page := s.page()
	assert.Contains(t, page, `id="study-preparing"`, "a screened word waits for its first material")
	assert.NotContains(t, page, `id="study-reintroducing"`, "a screened word is not a correction")
	waiting := s.word("haus")
	assert.True(t, waiting.Reintroducing, "its placeholder is superseded")
	assert.True(t, waiting.AwaitingFirstMaterial)
	assert.False(t, waiting.Corrected())

	s.prepare("de")
	assert.Equal(t, 1, providerCallsFor(s, screenedLemma), "one provider call prepares the first material")
	// The word was awaiting its first material when the day's plan was made;
	// let the next page plan it as due, as this test predates daily plans.
	s.clearTodayPlan("de")

	page = s.page()
	haus := s.word("haus")
	material := s.material(haus.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, book.ID, material.BookID, "the material comes from the Book the learner read")
	assert.NotEmpty(t, readRangesFor(s, book.ID), "its sentence lies in Read text")
	assert.False(t, haus.AwaitingFirstMaterial)
	assert.False(t, haus.Corrected(), "the first material is not a correction")
	assert.NotContains(t, page, `id="study-corrected"`, "the card shows no Corrected note")

	card := s.currentCard()
	require.Equal(t, haus.ID, card.ID)
	sentenceBeforeTarget, _, found := strings.Cut(material.Sentence, material.TargetWord)
	require.True(t, found, "the sentence contains its target word")
	assert.Contains(t, page, sentenceBeforeTarget, "the review shows the sentence prepared from Read text")
	assert.Contains(t, page, material.TargetWord)
	assert.Contains(t, page, material.Gloss)
}

// TestScreenedWordAgainLapsesAndGotItKeepsMaturity holds the screened word's
// first review is an ordinary Mature review (ADR 0179 §8): Got it keeps it
// Mature, and Again is an ordinary lapse that ends maturity.
func TestScreenedWordAgainLapsesAndGotItKeepsMaturity(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	s.seedBook("screening",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.confirmChecklistMostCommonPage()

	s.clock.Set(berlinTime(t, 26, 8))
	s.prepare("de")
	s.page()
	haus, buch := s.word("haus"), s.word("buch")
	require.True(t, domain.IsStudyMature(haus))
	require.True(t, domain.IsStudyMature(buch))

	s.grade(haus, "got-it")
	kept := s.word("haus")
	assert.True(t, domain.IsStudyMature(kept), "Got it keeps the screened word Mature")
	assert.Zero(t, kept.Memory.Lapses)
	assert.Equal(t, domain.StudyStateReview, kept.Memory.State)

	s.grade(buch, "again")
	lapsed := s.word("buch")
	assert.False(t, domain.IsStudyMature(lapsed), "Again is an ordinary lapse")
	assert.EqualValues(t, 1, lapsed.Memory.Lapses)
	assert.Equal(t, domain.StudyStateRelearning, lapsed.Memory.State)
}

// TestScreenedWordWithoutAPassingSentenceIsWithdrawnUntilEvidenceReturns holds
// a screened word follows the backfilled word's path when Read text holds no
// sentence that passes the gate: it is withdrawn with its progress kept, the
// Study page names it, and new evidence returns it to its first material
// (ADR 0179 §8).
func TestScreenedWordWithoutAPassingSentenceIsWithdrawnUntilEvidenceReturns(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("buch")}))
	s.seedBook("screening", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1, Fragment: true})
	s.confirmChecklistMostCommonPage()

	s.clock.Set(berlinTime(t, 26, 8))
	s.prepare("de")
	page := s.page()

	withdrawn := s.word("buch")
	assert.True(t, withdrawn.Withdrawn)
	assert.False(t, withdrawn.Corrected(), "waiting for a sentence is not a correction")
	assert.Equal(t, "buch", withdrawn.LearnedMeaning, "its placeholder progress is kept")
	current := s.materialByLemma()["buch"]
	assert.Equal(t, domain.StudyMaterialUnpreparable, current.State)
	assert.Equal(t, domain.StudyOmissionSentenceQuality, current.OmissionReason)
	assert.Contains(t, page, `id="study-waiting-sentence"`)
	assert.Contains(t, page, "Buch")

	// A new Book gives the word a sentence that passes the gate, so the
	// background check returns it and it is prepared as its first material.
	// Opening Study does not check it (ADR 0134 §6). Seeding the Book publishes
	// no Analysis update, so the check that update queues is queued here.
	s.seedBook("screening-evidence", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.page()
	require.True(t, s.word("buch").Withdrawn, "opening Study does not check a withdrawn word")
	require.NoError(t, s.planner.EnqueueWithdrawnReview(s.ctx, s.owner.ID, "de"))
	require.Equal(t, 1, s.reviewWithdrawn())
	require.False(t, s.word("buch").Withdrawn, "new evidence returns the word")
	s.prepare("de")
	s.clearTodayPlan("de")
	page = s.page()

	returned := s.word("buch")
	material := s.material(returned.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.False(t, returned.Corrected(), "the returned word's first material is not a correction")
	assert.NotContains(t, page, `id="study-corrected"`)
	sentenceBeforeTarget, _, found := strings.Cut(material.Sentence, material.TargetWord)
	require.True(t, found, "the sentence contains its target word")
	assert.Contains(t, page, sentenceBeforeTarget)
}

// TestStudyChecklistMostCommonDiscardLeavesTheWordOutAndRestoreBringsItBack
// holds a Discard on a Checklist page: the word claims no knowledge, leaves the
// Book's analyzable-token total, never appears on a later page, and returns to
// the page and coverage after Restore (ADR 0146 §6, ADR 0179 §10).
func TestStudyChecklistMostCommonDiscardLeavesTheWordOutAndRestoreBringsItBack(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {"wiese": 4.0}}))
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "wiese", UPOS: "NOUN", Occurrences: 2})
	corpusID := s.screeningCorpusID(book)
	before, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 1)

	response := s.post("/study/checklist/most-common/confirm", url.Values{
		"language": {"de"}, "word": values, "discard": values,
	})
	require.Equal(t, http.StatusSeeOther, response.Code)

	assert.Empty(t, s.progress(), "a discarded word never enters Study")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.WordItem("de", "wiese", "NOUN", ""), discards[0].StudyItem)

	after, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)
	assert.Equal(t, before.MatureTokenCount, after.MatureTokenCount, "Discard claims no knowledge")
	assert.Equal(t, before.AnalyzableTokenCount-2, after.AnalyzableTokenCount,
		"the word's occurrences leave the analyzable-token total")

	later := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	assert.Contains(t, later, "No words left to check")
	assert.NotContains(t, later, "Wiese", "the word never appears on a later page")

	restore := s.post("/study/discards/"+discards[0].ID+"/restore", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, restore.Code)
	discards, err = s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)

	restored, err := analysisinsights.NewService(s.store).Coverage(s.ctx, s.owner.ID, corpusID)
	require.NoError(t, err)
	assert.Equal(t, before.AnalyzableTokenCount, restored.AnalyzableTokenCount, "Restore returns the coverage")
	assert.Equal(t, before.MatureTokenCount, restored.MatureTokenCount)

	again := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	assert.Contains(t, again, "Wiese", "a restored word is eligible again")
	assert.Equal(t, 1, strings.Count(again, `class="study-checklist__word"`))
}

// TestStudyChecklistMostCommonDiscardWinsOverNotYet holds a word answered both
// ways: the stronger answer records the Discard and nothing else, rather than
// failing the page (ADR 0179 §5, §9-§10).
func TestStudyChecklistMostCommonDiscardWinsOverNotYet(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("wiese")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "wiese", UPOS: "NOUN", Occurrences: 1})

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	values := screeningFormWords(t, page)
	require.Len(t, values, 1)

	response := s.post("/study/checklist/most-common/confirm", url.Values{
		"language": {"de"}, "word": values, "not_yet": values, "discard": values,
	})
	require.Equal(t, http.StatusSeeOther, response.Code)

	assert.Empty(t, s.progress(), "Discard claims no knowledge")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	discards, err := s.store.ListStudyDiscards(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, domain.WordItem("de", "wiese", "NOUN", ""), discards[0].StudyItem)
	var answers int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_screening_not_yet WHERE owner_id=$1`, s.owner.ID).Scan(&answers))
	assert.Zero(t, answers, "Discard wins over Not yet")
}

// screeningAnalysis is the Book's current run, corpus and source, which a
// correction and a count rebuild name.
func (s *studyHarness) screeningAnalysis(book domain.Book) (runID, corpusID, sourceID string) {
	s.t.Helper()
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text, corpus_id::text, source_material_id::text
  FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID, &corpusID, &sourceID))
	return runID, corpusID, sourceID
}

// rebuildScreeningCounts rebuilds the Book's Browse-count projection after a
// correction, as the Lemma review job does.
func (s *studyHarness) rebuildScreeningCounts(book domain.Book) {
	s.t.Helper()
	runID, corpusID, sourceID := s.screeningAnalysis(book)
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	testutil.Cleanup(s.t, "transaction", func() error { return txcleanup.Rollback(s.ctx, tx) })
	require.NoError(s.t, persistence.BuildVocabularyBrowseCountsTx(s.ctx, tx, s.owner.ID, book.ID, sourceID, runID, corpusID, "de"))
	require.NoError(s.t, tx.Commit(s.ctx))
}

// seedScreeningHeldReport holds one word with an open Wrong-word report and no
// Study progress, as a report made before the word's first review does.
func (s *studyHarness) seedScreeningHeldReport(book domain.Book, lemma string) {
	s.t.Helper()
	var materialID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality') RETURNING id::text`,
		s.owner.ID, lemma).Scan(&materialID))
	runID, corpusID, _ := s.screeningAnalysis(book)
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_report (owner_id, language, canonical_lemma, upos, lexical_discriminator, material_id, kind, note,
                          book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
                          sentence, target_word, gloss, sentence_translation, created_at)
VALUES ($1, 'de', $2, 'NOUN', '', $3, 'wrong_word', '', $4, $5, $6, 0, 0,
        'Das Haus steht.', 'Haus', 'house', 'The house stands.', $7)`,
		s.owner.ID, lemma, materialID, book.ID, runID, corpusID, s.clock.Now())
	require.NoError(s.t, err)
}

// correctScreeningOccurrence confirms a correction of one surface occurrence,
// as the Lemma review screen does.
func (s *studyHarness) correctScreeningOccurrence(book domain.Book, surface, lemma string) {
	s.t.Helper()
	runID, _, _ := s.screeningAnalysis(book)
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
   canonical_lemma, normalization_profile, normalization_version, excluded)
SELECT t.owner_id, $2, t.corpus_id, t.analysis_run_id, s.unit_id, t.start_offset, t.end_offset,
       $4, 'german', '1', false
  FROM corpus_tokens t
  JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id
   AND s.corpus_id=t.corpus_id AND s.sentence_ordinal=t.sentence_ordinal
 WHERE t.owner_id=$1 AND t.analysis_run_id=$3 AND t.surface=$5
 ORDER BY t.start_offset LIMIT 1`,
		s.owner.ID, book.ID, runID, lemma, surface)
	require.NoError(s.t, err)
}

// TestStudyChecklistMostCommonEligibilityAtTheWebAppSeam holds the page's
// whole eligibility rule at the app seam: a held word, a word below the floor
// and a word never met in Read text stay out, and a confirmed Lemma correction
// moves the word the page offers (ADR 0179 §3).
func TestStudyChecklistMostCommonEligibilityAtTheWebAppSeam(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": {
		"haus": 5.0, "seite": 4.0, "buch": 4.0, "wiese": 3.8, "fenster": 4.0, "tisch": 2.9,
	}}))
	readBook := s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "wiese", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "tisch", UPOS: "NOUN", Occurrences: 1},
	)
	unreadBook := s.seedBook("never-read", testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, unreadBook)
	s.seedScreeningHeldReport(readBook, "haus")
	s.correctScreeningOccurrence(readBook, "buch", "seite")
	s.rebuildScreeningCounts(readBook)

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()

	assert.Contains(t, page, ">Wiese<", "the word in Read text and above the floor waits")
	assert.Contains(t, page, ">Seite<", "a corrected word is offered under its corrected lemma")
	assert.NotContains(t, page, "Haus", "a word held by an open Wrong-word report stays out")
	assert.NotContains(t, page, "Tisch", "a word below the floor stays out")
	assert.NotContains(t, page, "Fenster", "a word never met in Read text stays out")
	assert.NotContains(t, page, ">Buch<", "the corrected word no longer appears under its old lemma")
}

// TestStudyChecklistMostCommonBacklogBrakeAnswersFirstReviews holds the brake
// through the pages: a confirmed Checklist page's 100 first reviews lower
// Today's offer to one batch, and taking it leaves no further batch to offer
// (ADR 0179 §7).
func TestStudyChecklistMostCommonBacklogBrakeAnswersFirstReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	screenLemmas := make([]string, 0, domain.StudyBrakeOneBatchForecast)
	screenWords := make([]testutil.CorpusWord, 0, cap(screenLemmas))
	for i := range cap(screenLemmas) {
		lemma := fmt.Sprintf("screening%03d", i)
		screenLemmas = append(screenLemmas, lemma)
		screenWords = append(screenWords, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	newLemmas := make([]string, 0, domain.StudyBatchSize)
	newWords := make([]testutil.CorpusWord, 0, cap(newLemmas))
	for i := range cap(newLemmas) {
		lemma := fmt.Sprintf("new%03d", i)
		newLemmas = append(newLemmas, lemma)
		newWords = append(newWords, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 1})
	}
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(append(screenLemmas, newLemmas...)...)}))
	s.seedBook("screening", screenWords...)

	for range 3 {
		s.confirmChecklistMostCommonPage()
	}
	finalPage := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Body.String()
	assert.Contains(t, finalPage, "No words left to check", "the pages are confirmed")
	assert.NotContains(t, finalPage, `id="study-checklist-words"`)
	require.Len(t, s.progress(), len(screenLemmas), "every screened word enters Study")

	// The words the brake leaves for tomorrow are ordinary new words, met in
	// Read text so their material can be prepared.
	s.seedBook("new-words", newWords...)
	s.page()
	s.prepare("de")
	page := s.page()
	assert.Contains(t, page, "Learn these words", "the brake still allows one batch")
	s.take()
	s.gradeAll()

	page = s.page()
	assert.NotContains(t, page, "Learn these words",
		"the one batch the brake allowed is taken, so Today offers no second")
}
