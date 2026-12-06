//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var studyOverviewRowPattern = regexp.MustCompile(`(?s)<li class="study-overview__row" id="[^"]*" data-language="([^"]+)">(.*?)</li>`)

var studyHeroPattern = regexp.MustCompile(`(?s)<section id="study-hero"[^>]*data-language="([^"]+)"[^>]*>(.*?)</section>`)

// overviewHero is the focus card the Study overview serves, or false when it
// serves none.
func (s *studyHarness) overviewHero() (language, card string, ok bool) {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	match := studyHeroPattern.FindStringSubmatch(response.Body.String())
	if match == nil {
		return "", "", false
	}
	return match[1], match[2], true
}

// overviewRows is the languages the Study overview lists, in page order.
func (s *studyHarness) overviewRows() (languages []string, rows map[string]string) {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	rows = map[string]string{}
	for _, match := range studyOverviewRowPattern.FindAllStringSubmatch(response.Body.String(), -1) {
		languages = append(languages, match[1])
		rows[match[1]] = match[2]
	}
	return languages, rows
}

func TestStudyOverviewListsEachLanguageByNameWithItsDueReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx")
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	for i := range 3 {
		s.seedWord("de", "de-"+strconv.Itoa(i), "review", berlinTime(t, 26, 8, 0), nil)
	}
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("fr", "maison", "review", berlinTime(t, 27, 8, 0), nil) // tomorrow's
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)

	languages, rows := s.overviewRows()
	// French, German, Italian by language name; the unserved language last.
	assert.Equal(t, []string{"fr", "de", "it", "xx"}, languages)
	assert.Contains(t, rows["de"], "3 reviews due")
	assert.Contains(t, rows["de"], `href="/de/study"`)
	assert.Contains(t, rows["it"], "1 review due")
	assert.Contains(t, rows["it"], `href="/it/study"`)
	assert.Contains(t, rows["fr"], "Done", "a language with nothing due today is Done")
	assert.NotContains(t, rows["fr"], "review due")
	assert.Contains(t, rows["xx"], "Study not available yet")
	assert.NotContains(t, rows["xx"], "review", "an unserved language has no count")
	assert.NotContains(t, rows["xx"], `href="/xx/study"`, "and no link to Today")
}

func TestStudyOverviewHeroIsTheRunsFirstLanguageWithWorkLeft(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-due", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("it", "it-due", "review", berlinTime(t, 26, 8, 0), nil)

	language, card, ok := s.overviewHero()
	require.True(t, ok)
	require.Equal(t, "de", language, "German comes first by name")
	require.Contains(t, card, `<span class="study-hero__count">1</span>`)
	require.Contains(t, card, "review due")
	require.Contains(t, card, "Review 1")

	// The learner's priority order decides, as the run's does.
	require.NoError(t, s.store.SetStudyLanguagePriorities(s.ctx, s.owner.ID, map[string]int{"it": 1, "de": 2}, s.clock.Now()))
	language, _, ok = s.overviewHero()
	require.True(t, ok)
	require.Equal(t, "it", language)

	// A Paused language is never chosen, though its reviews still fall due.
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "it", domain.StudyStatusPaused, s.clock.Now()))
	language, _, ok = s.overviewHero()
	require.True(t, ok)
	require.Equal(t, "de", language)

	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
	_, _, ok = s.overviewHero()
	require.False(t, ok, "no Active language with work left means no card")
}

func TestStudyOverviewHeroNamesTheLanguagesCurrentReading(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	book := s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-due", "review", berlinTime(t, 26, 8, 0), nil)

	language, card, ok := s.overviewHero()
	require.True(t, ok)
	require.Equal(t, "de", language)
	require.NotContains(t, card, "Reading:", "the learner has no Current reading yet")

	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, book.ID)

	_, card, ok = s.overviewHero()
	require.True(t, ok)
	require.Contains(t, card, `Reading: <span class="study-hero__book">Study reading</span>`)
}

func TestStudyOverviewPutsPausedLanguagesInACollapsedGroupBeforeUnserved(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx")
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("de", "de-1", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("fr", "maison", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	require.NoError(t, s.h.services.Store.Study.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusPaused, s.clock.Now()))
	require.NoError(t, s.h.services.Store.Study.SetStudyLanguageStatus(s.ctx, s.owner.ID, "fr", domain.StudyStatusMaintaining, s.clock.Now()))

	languages, rows := s.overviewRows()
	assert.Equal(t, []string{"fr", "it", "de", "xx"}, languages, "name order, then the Paused group, then unserved")
	assert.Contains(t, rows["de"], "1 review due", "a Paused row keeps its count")
	assert.Contains(t, rows["de"], `action="/study/status"`, "and its status control")

	page := getAs(t, s.h, "/study", s.cookies).Body.String()
	assert.Contains(t, page, "<summary>1 paused</summary>")
	assert.NotContains(t, page, "<details open")
	_, group, found := strings.Cut(page, `data-group="paused"`)
	require.True(t, found)
	assert.Less(t, strings.Index(group, `data-language="de"`), strings.Index(group, "</details>"), "the Paused row is inside the group")
	assert.Greater(t, strings.Index(page, `data-language="it"`), strings.Index(page, `data-language="fr"`))
	assert.Less(t, strings.Index(page, `data-language="it"`), strings.Index(page, `data-group="paused"`))
	assert.Greater(t, strings.Index(page, `data-language="xx"`), strings.Index(page, "</details>"))
}

func TestStudyOverviewCountsByTodaysRuleAtTheBoundary(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue() // 26 November 09:00 Berlin; the Study day ends 27 November 05:00.
	words := s.progress()
	require.Len(t, words, 2)
	nextDay := berlinTime(t, 27, 5, 0)
	earlier := berlinTime(t, 25, 22, 0)
	answered := berlinTime(t, 26, 7, 0)
	s.seedWord("de", "edge-in", "review", nextDay.Add(-time.Second), nil)
	s.seedWord("de", "edge-out", "review", nextDay, nil)
	s.seedWord("de", "answered-today", "review", berlinTime(t, 26, 8, 0), &answered)
	s.seedWord("de", "answered-before", "review", berlinTime(t, 26, 8, 0), &earlier)
	s.seedWord("de", "again-late", "relearning", berlinTime(t, 30, 12, 0), &earlier)
	s.seedWord("de", "fresh", "new", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("de", "stepping", "learning", berlinTime(t, 26, 8, 0), &earlier)
	withdrawn := s.seedWord("de", "withdrawn", "review", berlinTime(t, 26, 8, 0), nil)
	s.exec(`UPDATE study_progress SET withdrawn_at = now() WHERE id = $1`, withdrawn)
	superseded := s.seedWord("de", "superseded", "review", berlinTime(t, 26, 8, 0), nil)
	s.exec(`UPDATE study_material SET superseded_at = now() WHERE id = (SELECT material_id FROM study_progress WHERE id = $1)`, superseded)

	// The two prepared reviews, edge-in, answered-before and again-late are due.
	_, rows := s.overviewRows()
	assert.Contains(t, rows["de"], "5 reviews due")
	assert.Equal(t, 5, s.today().Remaining, "that is Today's rule")

	// The Study day turns over at 05:00: the overview and Today agree either side.
	s.clock.Set(berlinTime(t, 27, 4, 59))
	_, rows = s.overviewRows()
	assert.Contains(t, rows["de"], strconv.Itoa(s.today().Remaining)+" reviews due", "at 04:59 it is still the 26th's Study day")
	s.clock.Set(berlinTime(t, 27, 5, 0))
	_, rows = s.overviewRows()
	assert.Contains(t, rows["de"], strconv.Itoa(s.today().Remaining)+" reviews due", "at 05:00 the 27th's Study day begins")
	s.clock.Set(berlinTime(t, 26, 9, 0))

	// A held word and a word whose context was reported today leave the count.
	require.Equal(t, http.StatusSeeOther, s.report(words[0], "wrong_word", "held").Code)
	_, rows = s.overviewRows()
	assert.Contains(t, rows["de"], "4 reviews due", "a held word is not counted")
	require.Equal(t, http.StatusSeeOther, s.report(s.progressByID(words[1].ID), "unsuitable_context", "").Code)
	_, rows = s.overviewRows()
	assert.Contains(t, rows["de"], "3 reviews due", "a context reported today is not counted")
	assert.Equal(t, 3, s.today().Remaining)
	chip, ok := dueChip(t, getAs(t, s.h, "/study", s.cookies).Body.String())
	require.True(t, ok)
	assert.Equal(t, 3, chip, "the overview and the chip read one rule")
}

func TestStudyOverviewLinksToTheLanguagesDiscardedWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))

	t.Run("before a discard it says none", func(t *testing.T) {
		row := s.overviewDeRow()
		t.Run("the link goes to the Corpus page's Discarded section", func(t *testing.T) {
			require.Contains(t, row, `href="/de/corpus#study-discards-heading"`)
		})
		t.Run("the accessible name includes the language and none", func(t *testing.T) {
			require.Contains(t, row, `aria-label="Discarded words in German, none"`)
		})
		t.Run("the figure says none", func(t *testing.T) {
			require.Contains(t, row, `Discarded words<span class="metadata">none</span>`)
		})
	})

	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	card := s.currentCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)

	t.Run("after a discard it counts the item", func(t *testing.T) {
		row := s.overviewDeRow()
		t.Run("the accessible name includes the count", func(t *testing.T) {
			require.Contains(t, row, `aria-label="Discarded words in German, 1 item"`)
		})
		t.Run("the figure counts the item", func(t *testing.T) {
			require.Contains(t, row, `Discarded words<span class="metadata">1 item</span>`)
		})
	})
}

func TestStudyOverviewListsALanguageWithProgressAndNoBooks(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9, 0))
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)

	languages, rows := s.overviewRows()
	assert.Contains(t, languages, "it", "a language with progress and no Books is listed")
	assert.Contains(t, rows["it"], "1 review due")
}

func TestStudyOverviewIsReadOnly(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	require.Equal(t, http.StatusSeeOther, s.report(s.progress()[0], "wrong_word", "held").Code)

	snapshot := func() []int {
		var counts []int
		for _, table := range []string{"study_batch_ledger", "study_report", "study_discard", "study_progress", "study_material", "river_job"} {
			var n int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, "SELECT count(*) FROM "+table).Scan(&n))
			counts = append(counts, n)
		}
		return counts
	}
	var reportEnds, ledgers string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEnds))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(l::text, ','), '') FROM study_batch_ledger l`).Scan(&ledgers))
	before := snapshot()
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "it"))
	storedBefore, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)

	for range 2 {
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
	}

	assert.Equal(t, before, snapshot(), "opening the overview prepares nothing and records nothing")
	var reportEndsAfter, ledgersAfter string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEndsAfter))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(l::text, ','), '') FROM study_batch_ledger l`).Scan(&ledgersAfter))
	assert.Equal(t, reportEnds, reportEndsAfter, "reports are not retired")
	assert.Equal(t, ledgers, ledgersAfter, "no batch offer is recorded")
	storedAfter, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", storedBefore)
	assert.Equal(t, storedBefore, storedAfter, "the Last study language is unchanged")
}

func TestStudyOverviewLeavesTodayOnThePrefixedRoute(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()

	overview := getAs(t, s.h, "/study", s.cookies)
	require.Equal(t, http.StatusOK, overview.Code, "/study no longer redirects")
	assert.Contains(t, overview.Body.String(), `id="study-overview"`)
	assert.Contains(t, overview.Body.String(), `data-navigation-context="study"`)

	today := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, today.Code)
	assert.NotContains(t, today.Body.String(), `id="study-overview"`)
}
