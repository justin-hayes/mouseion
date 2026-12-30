//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// detailsPage returns the rendered Study details page for a language.
func (s *studyHarness) detailsPage(language string) string {
	s.t.Helper()
	response := getAs(s.t, s.h, "/"+language+"/study/details", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	return response.Body.String()
}

// The Study details page shows its settings and links for every Study status,
// with no Checklist link or figures for any of them.
func TestStudyDetailsPageShowsSettingsAndLinksForEachStudyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{
		domain.StudyStatusAcquiring,
		domain.StudyStatusMaintaining,
		domain.StudyStatusPaused,
	} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
			s.seedChecklistLinkSources()
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, s.clock.Now()))
			s.exec(`INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at) VALUES ($1, 'word', 'de', 'fort', 'NOUN', $2)`, s.owner.ID, s.clock.Now())

			response := getAs(t, s.h, "/de/study/details", s.cookies)
			require.Equal(t, http.StatusOK, response.Code)
			page := response.Body.String()

			assert.Contains(t, page, `aria-label="German Study status: `+status.Label()+`"`)
			assert.Contains(t, page, `name="status" value="`+string(status)+`" aria-pressed="true" disabled`)
			assert.NotContains(t, page, `name="origin"`, "the details page is the only status form and return")
			assert.Contains(t, page, `id="study-new-words-per-day-heading"`)
			assert.Contains(t, page, `action="/study/new-words-per-day"`)
			assert.Contains(t, page, `aria-label="Reported words in German"`)
			assert.Contains(t, page, `href="/de/study/reports"`)
			assert.Contains(t, page, `href="/de/corpus/held#study-discards-heading"`)
			assert.Contains(t, page, `aria-label="Discarded words in German, 1 item"`)
			assert.Contains(t, page, `href="/de/corpus/held#study-known-marks-heading"`)
			assert.Contains(t, page, `aria-label="Marked known words in German, none"`)
			assert.Contains(t, page, `aria-label="Study evidence for German"`)
			assert.Contains(t, page, `href="/de/study/evidence"`)

			assert.NotContains(t, page, `href="/de/study/checklist"`)
			assert.NotContains(t, page, `class="study-overview__checklist"`)
			assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
			assert.NotContains(t, page, "common words to check")

			row := s.overviewRow("de")
			assert.Contains(t, row, `href="/de/study/details"`)
			assert.NotContains(t, row, `href="/de/study/checklist"`)
			assert.NotContains(t, row, `class="study-overview__checklist"`)
			assert.NotContains(t, row, "common words to check")
			assert.NotContains(t, row, `href="/de/study/evidence"`, "the evidence link lives on the details page")
			assert.NotContains(t, row, `action="/study/status"`, "the status control lives on the details page")
			if status == domain.StudyStatusAcquiring {
				assert.NotContains(t, row, "Study status:")
			} else {
				assert.Contains(t, row, "Study status: "+status.Label())
			}
		})
	}
}

// The Study details page derives the Marked known words count from the
// language's held rows, beside the Discarded words link, points to the Corpus
// page's Marked known section, and counts marked words apart from Discarded
// items (ADR 0206 §9).
func TestStudyDetailsPageShowsTheMarkedKnownCount(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	books, err := s.store.ListMyBooks(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.NotEmpty(t, books)
	for _, word := range []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "buch", "NOUN", ""),
	} {
		action, fields := s.bookKnownMarkForm(books[0].ID, word, "/study/known-marks")
		response := s.post(action, fields)
		require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	}

	page := s.detailsPage("de")
	assert.Contains(t, page, `href="/de/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, page, `aria-label="Marked known words in German, 2"`)
	assert.Contains(t, page, `aria-label="Discarded words in German, none"`, "marked words are not counted as Discarded")

	corpus := getAs(t, s.h, "/de/corpus/held", s.cookies)
	require.Equal(t, http.StatusOK, corpus.Code)
	assert.Contains(t, corpus.Body.String(), `id="study-known-marks-heading">Marked known words</h2>`, "the link reaches the held page's Marked known section")
}

// A listed language Study does not serve has no Study details page, and its
// overview row has no Details link.
func TestStudyDetailsIsNotFoundForALanguageStudyDoesNotServe(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "it")
	s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
	response := getAs(t, s.h, "/it/study/details", s.cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)
	assert.NotContains(t, s.overviewRow("it"), `href="/it/study/details"`)
}

// Changing Study status and New words a day from Study details returns there
// with a confirmation, and the persisted choices are reflected.
func TestStudyDetailsChangingSettingsReturnsWithMessage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", studyWordPair()...)

	before := getAs(t, s.h, "/de/study/details", s.cookies)
	require.Equal(t, http.StatusOK, before.Code)
	assert.Contains(t, before.Body.String(), `aria-label="German Study status: Acquiring"`)
	assert.Contains(t, before.Body.String(), `<option value="10" selected>10</option>`)

	response := s.post("/study/status", url.Values{"language": {"de"}, "status": {"paused"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
	assert.Equal(t, domain.StudyStatusPaused, s.studyStatuses()["de"])
	page := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `aria-label="German Study status: Paused"`)

	response = s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day-next-day", response.Header().Get("Location"))
	saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
	page = getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, page, "German: New words a day is now 20. The extra words start with your next Study day.")
	assert.Contains(t, page, `<option value="20" selected>20</option>`)

	// The overview row has no status form, so every status post returns here.
	response = s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status-next-day", response.Header().Get("Location"))
	page = getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, page, "German is now Acquiring. New cards start with your next Study day.")
}

// Opening Study details never shows Checklist figures, even when Today has
// planned new words and the language has External frequency evidence.
func TestStudyDetailsShowsNoChecklistFiguresForAnExistingPlansNewWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
	s.seedChecklistLinkSources()
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(t, err)
	require.NotEmpty(t, plan.Items, "Today planned its new words")

	response := getAs(t, s.h, "/de/study/details", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.NotContains(t, page, `href="/de/study/checklist"`)
	assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
	assert.NotContains(t, page, "common words to check")
}

// Opening Study details with both Checklist sources seeded and no plan makes
// and records nothing: no plan, report, discard, progress, material or job
// changes, and the Last study language stays as it was (ADR 0195 §2).
func TestStudyDetailsOpeningIsReadOnly(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
	s.seedChecklistLinkSources()
	reportBook := s.seedBook("detail-report", testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 1})
	s.seedScreeningHeldReport(reportBook, "fenster")
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor("haus", "buch", "wiese", "blume", "stern", "wartet", "warten", "zisterne"),
	}))
	s.seedBook("detail-leave", testutil.CorpusWord{Lemma: "dorf", UPOS: "NOUN", Occurrences: 1})
	s.reserveMaterial("warten", domain.StudyMaterialPending)
	s.reserveMaterial("zisterne", domain.StudyMaterialUnpreparable)
	waitingID, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, domain.WordItem("de", "wartet", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	now := s.clock.Now()
	for _, lemma := range []string{"dorf", "baum", "feld"} {
		s.seedStudyProgressWord(t, lemma, "review", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	}
	s.exec(`UPDATE study_progress SET withdrawn_at=$2 WHERE owner_id=$1 AND canonical_lemma IN ('dorf', 'baum')`, s.owner.ID, now)
	s.exec(`UPDATE study_progress SET withdrawn_at=$2, withdrawn_reason='no_suitable_context' WHERE owner_id=$1 AND canonical_lemma='feld'`, s.owner.ID, now)
	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	analyses, err := s.store.StudyCurrentAnalyses(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.NoError(t, s.store.SetStudyMaterialReadingEvidence(s.ctx, s.owner.ID, waitingID, domain.StudyReadingEvidenceFingerprint(readText, analyses)))
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "it"))

	snapshot := func() []int {
		var counts []int
		for _, table := range []string{"study_report", "study_discard", "study_progress", "study_material", "river_job", "study_day_plan"} {
			var n int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, "SELECT count(*) FROM "+table).Scan(&n))
			counts = append(counts, n)
		}
		return counts
	}
	var reportEnds string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEnds))
	storedBefore, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.Equal(t, "it", storedBefore)
	before := snapshot()
	require.Zero(t, before[5], "no daily plan exists before opening Study details")

	for range 2 {
		response := getAs(t, s.h, "/de/study/details", s.cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		assert.NotContains(t, page, `href="/de/study/checklist"`)
		assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
		assert.NotContains(t, page, "common words to check")
		assert.Contains(t, page, `id="study-preparation-heading"`)
		assert.Contains(t, page, `id="study-waiting-sentence"`)
		assert.Contains(t, page, `<li>Dorf</li>`)
		assert.Contains(t, page, `id="study-no-suitable-context"`)
		assert.Contains(t, page, `<li>Feld</li>`)
		assert.Contains(t, page, `id="study-withdrawn"`)
		assert.Contains(t, page, `<li>Baum</li>`)
		assert.Contains(t, page, `id="study-waiting-read"`)
		assert.Contains(t, page, "1 new word is waiting for a sentence you've read.")
	}

	assert.Equal(t, before, snapshot(), "opening Study details prepares nothing and records nothing")
	var reportEndsAfter string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEndsAfter))
	assert.Equal(t, reportEnds, reportEndsAfter, "reports are not retired")
	storedAfter, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, storedBefore, storedAfter, "the Last study language is unchanged")
}

// The details page shows what Study is preparing: ready, being prepared and
// skipped words, and leaves the preparation section out when none exists
// (ADR 0195 §2).
func TestStudyDetailsShowsPreparationCounts(t *testing.T) {
	t.Parallel()
	t.Run("seeded preparation states", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
			"de": aboveFloor("haus", "warten", "zisterne"),
		}))
		s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		s.page()
		s.prepare("de")
		s.reserveMaterial("warten", domain.StudyMaterialPending)
		s.reserveMaterial("zisterne", domain.StudyMaterialUnpreparable)

		page := s.detailsPage("de")
		assert.Contains(t, page, `id="study-preparation-heading">New words</h2>`)
		assert.Contains(t, page, `id="study-ready">1 new word is ready.`)
		assert.Contains(t, page, `id="study-preparing">1 more word is being prepared.`)
		assert.Contains(t, page, `id="study-skipped">1 word was skipped because it has no usable sentence or meaning.`)
		for _, marker := range []string{
			`id="study-waiting-sentence"`, `id="study-no-suitable-context"`, `id="study-withdrawn"`,
			`id="study-waiting-read"`, `id="study-source-notices-heading"`,
		} {
			assert.NotContains(t, page, marker)
		}
	})
	t.Run("absent when empty", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		page := s.detailsPage("de")
		for _, marker := range []string{
			`id="study-preparation-heading"`, `id="study-ready"`, `id="study-empty"`,
			`id="study-waiting-sentence"`, `id="study-no-suitable-context"`, `id="study-withdrawn"`,
			`id="study-waiting-read"`, `id="study-source-notices-heading"`,
		} {
			assert.NotContains(t, page, marker)
		}
	})
}

// The details page shows the words waiting for a usable sentence after a
// correction, the words with no suitable context left, and the words withdrawn
// by a correction, each absent when its list is empty (ADR 0195 §2).
func TestStudyDetailsShowsWordsThatLeftToday(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	now := s.clock.Now()
	s.seedBook("reading", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.seedStudyProgressWord(t, "buch", "review", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.seedStudyProgressWord(t, "baum", "learning", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.seedStudyProgressWord(t, "weg", "review", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.exec(`UPDATE study_progress SET withdrawn_at=$2 WHERE owner_id=$1 AND canonical_lemma IN ('buch', 'baum')`, s.owner.ID, now)
	s.exec(`UPDATE study_progress SET withdrawn_at=$2, withdrawn_reason='no_suitable_context' WHERE owner_id=$1 AND canonical_lemma='weg'`, s.owner.ID, now)

	page := s.detailsPage("de")
	assert.Contains(t, page, `id="study-waiting-sentence-heading">Waiting for a usable sentence</h2>`)
	assert.Contains(t, page, `id="study-waiting-sentence" lang="de"`)
	assert.Contains(t, page, `<li>Buch</li>`)
	assert.Contains(t, page, `id="study-no-suitable-context-heading">No suitable context left</h2>`)
	assert.Contains(t, page, `id="study-no-suitable-context" lang="de"`)
	assert.Contains(t, page, `<li>Weg</li>`)
	assert.Contains(t, page, `id="study-withdrawn-heading">Withdrawn by a correction</h2>`)
	assert.Contains(t, page, `id="study-withdrawn" lang="de"`)
	assert.Contains(t, page, `<li>Baum</li>`)
	for _, marker := range []string{
		`id="study-preparation-heading"`, `id="study-waiting-read"`, `id="study-source-notices-heading"`,
	} {
		assert.NotContains(t, page, marker)
	}
}

// The details page shows reviews waiting for their first sentence, using the
// same count and copy as the idle Today page (ADR 0195 §2).
func TestStudyDetailsShowsReviewsWaitingForTheirFirstSentence(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	s.seedBook("screening", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.seedScreenedAnswer("haus", s.clock.Now())
	s.clock.Set(berlinTime(t, 26, 8))

	page := s.detailsPage("de")
	assert.Contains(t, page, `id="study-details-first-material"`)
	assert.Contains(t, page, "1 review is waiting for its sentence to be prepared.")
}

// The details page shows how many new words wait for a sentence in Read text,
// in the Study evidence page's words, and leaves the line out at zero (ADR 0195
// §2).
func TestStudyDetailsShowsWordsWaitingForAReadSentence(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("haus", "wartet")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	id, created, err := s.store.ReserveStudyMaterial(s.ctx, s.owner.ID, domain.WordItem("de", "wartet", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	readText, err := s.store.StudyReadText(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	analyses, err := s.store.StudyCurrentAnalyses(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.NoError(t, s.store.SetStudyMaterialReadingEvidence(s.ctx, s.owner.ID, id, domain.StudyReadingEvidenceFingerprint(readText, analyses)))

	page := s.detailsPage("de")
	assert.Contains(t, page, `id="study-waiting-read"`)
	assert.Contains(t, page, "1 new word is waiting for a sentence you've read.")
	for _, marker := range []string{
		`id="study-waiting-sentence"`, `id="study-no-suitable-context"`, `id="study-withdrawn"`,
		`id="study-source-notices-heading"`,
	} {
		assert.NotContains(t, page, marker)
	}
}

// The details page credits the imported sources, and a language with no source
// policy has no Sources section (ADR 0195 §2).
func TestStudyDetailsShowsSourceNotices(t *testing.T) {
	t.Parallel()
	t.Run("Ancient Greek", func(t *testing.T) {
		t.Parallel()
		g := newGreekStudyHarness(t)
		g.seedBookIn("grc", "reading", testutil.CorpusWord{Lemma: "λόγος", UPOS: "NOUN", Occurrences: 1})
		page := g.detailsPage("grc")
		assert.Contains(t, page, `id="study-source-notices-heading">Sources</h2>`)
		assert.Contains(t, page, cardpolicy.GreekSourceNotice)
		assert.Contains(t, page, "PerseusDL/lexica@"+greekStudyDictionary)
	})
	t.Run("German has no source notice", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.seedBook("reading", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
		assert.NotContains(t, s.detailsPage("de"), `id="study-source-notices-heading"`)
	})
}
