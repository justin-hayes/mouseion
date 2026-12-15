package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyOverview(t *testing.T, rows []studyOverviewRow) string {
	t.Helper()
	return renderStudyOverviewWithHero(t, nil, rows)
}

func renderStudyOverviewWithHero(t *testing.T, hero *studyOverviewHeroView, rows []studyOverviewRow) string {
	t.Helper()
	var page bytes.Buffer
	require.NoError(t, StudyOverviewPage(domain.User{ID: "owner", Username: "learner"}, "csrf", hero, rows, "", "", false).Render(context.Background(), &page))
	return page.String()
}

func TestStudyOverviewCardOffersTheStatusSwitchAsAForm(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Due: 4, BatchesLeft: 3, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
	})

	assert.Contains(t, page, `action="/study/status"`)
	assert.Contains(t, page, `aria-label="German Study status: Acquiring"`)
	assert.Contains(t, page, "Study status for German")
	assert.NotRegexp(t, `(?i)\bmode\b`, page)
	assert.Contains(t, page, `name="status" value="acquiring" aria-pressed="true" disabled`)
	assert.Contains(t, page, `name="status" value="maintaining" aria-pressed="false"`)
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="false"`)
	assert.Contains(t, page, "Today offers New-word batches after the reviews.")
	assert.Contains(t, page, "Today offers its reviews and finishes; no new words.")
	assert.Contains(t, page, "Its reviews still fall due.")
	assert.Contains(t, page, "4 reviews due")
	assert.Contains(t, page, "3 batches left")
	assert.Contains(t, page, `aria-label="Continue German"`)
	assert.Contains(t, page, `href="/de/study/reports"`, "the Reported words link stays")
	assert.Contains(t, page, `href="/de/study/evidence"`, "the Study evidence link is offered")
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
	t.Run("the overview offers no Start all, even with work left", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `id="study-run-start"`)
	})
	assert.Contains(t, page, `aria-describedby="study-language-de-acquiring"`)
	assert.NotContains(t, page, `id="study-overview-done"`, "reviews are due")
}

func TestStudyOverviewCardLinksToTheLanguagesDiscardedWords(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Discarded: 2},
	})

	t.Run("to the Corpus page's Discarded section", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/de/corpus#study-discards-heading"`)
	})
	t.Run("named with the language and count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `aria-label="Discarded words in German, 2 items"`)
	})
	t.Run("showing the count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `Discarded words<span class="metadata">2 items</span>`)
	})
}

func TestStudyOverviewDiscardedWordsSaysNoneWhenNothingIsDiscarded(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
	})

	t.Run("in its accessible name", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `aria-label="Discarded words in German, none"`)
	})
	t.Run("as its visible figure", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `Discarded words<span class="metadata">none</span>`)
	})
}

func TestStudyOverviewDiscardedFigure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		row  studyOverviewRow
		want string
	}{
		"nothing discarded":       {studyOverviewRow{}, "none"},
		"one item":                {studyOverviewRow{Discarded: 1}, "1 item"},
		"several items":           {studyOverviewRow{Discarded: 3}, "3 items"},
		"the count is unreadable": {studyOverviewRow{DiscardsUnavailable: true}, "unavailable"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyOverviewDiscarded(tc.row))
		})
	}
}

func TestStudyOverviewCardLinksToChecklistOnlyWhenOffered(t *testing.T) {
	t.Parallel()
	entry := &studyChecklistEntry{
		ComingUp:   &studyChecklistComingUpFigures{BookTitle: "Der lange Weg nach Hause", Words: 12},
		MostCommon: &studyChecklistMostCommonFigures{Waiting: 2, Checked: 0},
	}
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Checklist: entry},
		{Language: "la", Label: "Latin", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
	})

	assert.Contains(t, page, `href="/de/study/checklist"`)
	assert.Contains(t, page, `aria-label="Checklist for German: 12 coming up in Der lange Weg nach Hause · 2 common words to check · 0 words checked"`)
	assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
	assert.Contains(t, page, "12 coming up")
	assert.Contains(t, page, `<em lang="de">Der lange Weg nach Hause</em>`)
	assert.Contains(t, page, `id="study-checklist-link-most-common">2 common words to check · 0 words checked`)
	assert.NotContains(t, page, `href="/la/study/checklist"`, "a language not offered a Checklist source has no link")
	assert.NotContains(t, page, `href="/de/study/priming"`, "the Priming link is gone")
	assert.NotContains(t, page, `href="/de/study/screening"`, "the Screening link is gone")
}

// TestStudyOverviewChecklistLinkShowsOnlyOfferedSourceFigures holds the
// overview row's figures follow the source gates and the Study page's wording:
// only offered sources render, and a row with no entry has no Checklist link.
func TestStudyOverviewChecklistLinkShowsOnlyOfferedSourceFigures(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		checklist *studyChecklistEntry
		want      []string
		absent    []string
	}{
		"Acquiring offers both": {
			checklist: &studyChecklistEntry{
				ComingUp:   &studyChecklistComingUpFigures{BookTitle: "Der lange Weg nach Hause", Words: 12},
				MostCommon: &studyChecklistMostCommonFigures{Waiting: 42, Checked: 1},
			},
			want: []string{
				"12 coming up", `<em lang="de">Der lange Weg nach Hause</em>`,
				`id="study-checklist-link-most-common">42 common words to check · 1 word checked`,
			},
		},
		"Maintaining offers only Coming up": {
			checklist: &studyChecklistEntry{ComingUp: &studyChecklistComingUpFigures{BookTitle: "Buch", Words: 3}},
			want:      []string{"3 coming up", `<em lang="de">Buch</em>`},
			absent:    []string{`id="study-checklist-link-most-common"`, "common words to check"},
		},
		"Acquiring without frequency evidence offers only Coming up": {
			checklist: &studyChecklistEntry{ComingUp: &studyChecklistComingUpFigures{Words: 0}},
			want:      []string{`id="study-checklist-link-coming-up">0 coming up`},
			absent:    []string{`id="study-checklist-link-most-common"`},
		},
		"Paused offers no source": {absent: []string{`class="study-overview__checklist"`, `href="/de/study/checklist"`}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := renderStudyOverview(t, []studyOverviewRow{{
				Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused,
				Group: domain.StudyPriorityActive, Checklist: tc.checklist,
			}})
			for _, want := range tc.want {
				assert.Contains(t, page, want)
			}
			for _, absent := range tc.absent {
				assert.NotContains(t, page, absent)
			}
		})
	}
}

func TestStudyOverviewPausedLanguageOffersItsStudyEvidence(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyPriorityPaused},
	})

	assert.Contains(t, page, `href="/de/study/evidence"`, "Paused languages still link to Study evidence")
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
}

func TestStudyOverviewDoneStateNamesTheStudyDayStartFromTheConstant(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusMaintaining, Group: domain.StudyPriorityActive},
	})

	assert.Contains(t, page, `id="study-overview-done"`)
	assert.Contains(t, page, "You&#39;re done for today")
	assert.Contains(t, page, "No reviews are due. Your next ones start with the next Study day, at 5:00.")
	assert.Contains(t, page, "Back to reading")
}

func TestStudyOverviewWithoutLanguagesIsTheNothingToStudyState(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, nil)
	assert.Contains(t, page, `id="study-overview-empty"`)
	assert.Contains(t, page, "Nothing to study yet")
	assert.Contains(t, page, "Browse the Catalog")
	assert.NotContains(t, page, `id="study-overview-done"`)
}

func TestStudyOverviewUnservedLanguageHasNoControls(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{{Language: "xx", Label: "Xx", Group: domain.StudyPriorityUnserved}})
	assert.Contains(t, page, "Study not available yet")
	assert.NotContains(t, page, `action="/study/status"`)
	assert.NotContains(t, page, `id="study-overview-done"`, "no served language is not done")
	assert.NotContains(t, page, "batches left", "an unserved language has no New-word figure")
	assert.NotContains(t, page, "None today")
	assert.NotContains(t, page, "review due", "and no due figure")
}

// The page lists the Active languages first, the Paused ones in one collapsed
// group, and the unserved last. A Paused row keeps its figures and status
// control; only its group is folded away.
func TestStudyOverviewGroupsPausedLanguagesBeforeUnserved(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Due: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
		{Language: "it", Label: "Italian", Available: true, Due: 2, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
		{Language: "de", Label: "German", Available: true, Due: 1, Status: domain.StudyStatusPaused, Group: domain.StudyPriorityPaused},
		{Language: "xx", Label: "Xx", Available: false, Group: domain.StudyPriorityUnserved},
	})

	t.Run("the Paused group is one collapsed summary", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "<summary>1 paused</summary>")
		require.NotContains(t, page, "<details open")
	})
	t.Run("the order is Active, then Paused, then unserved", func(t *testing.T) {
		t.Parallel()
		french, italian := strings.Index(page, `data-language="fr"`), strings.Index(page, `data-language="it"`)
		pausedGroup, unserved := strings.Index(page, `data-group="paused"`), strings.Index(page, `data-language="xx"`)
		require.True(t, french >= 0 && italian > french, "the Active rows come first")
		require.Greater(t, pausedGroup, italian, "the Paused group follows them")
		require.Greater(t, unserved, pausedGroup, "the unserved rows come last")
		_, group, found := strings.Cut(page, `data-group="paused"`)
		require.True(t, found)
		inside, _, found := strings.Cut(group, "</details>")
		require.True(t, found, "the Paused group closes")
		require.Contains(t, inside, `data-language="de"`, "the Paused row is inside the group")
	})
	t.Run("a Paused row keeps its figures and control", func(t *testing.T) {
		t.Parallel()
		_, rows := overviewRowsFromPage(t, page)
		require.Contains(t, rows["de"], "1 review due")
		require.Contains(t, rows["de"], `action="/study/status"`)
		require.Contains(t, rows["de"], `aria-label="German Study status: Paused"`)
	})
}

// The New words figure names the batches left, never "1 batches", and no
// status other than Acquiring offers any.
func TestStudyOverviewBatchesFigure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		left   int
		status domain.StudyStatus
		want   string
	}{
		"the full cap":             {3, domain.StudyStatusAcquiring, "3 batches left"},
		"one batch":                {1, domain.StudyStatusAcquiring, "1 batch left"},
		"none today":               {0, domain.StudyStatusAcquiring, "None today"},
		"Maintaining offers none":  {3, domain.StudyStatusMaintaining, "No new words (Maintaining)"},
		"Paused offers none":       {3, domain.StudyStatusPaused, "No new words (Paused)"},
		"a cap under a paused one": {0, domain.StudyStatusPaused, "No new words (Paused)"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyOverviewBatches(tc.left, tc.status))
		})
	}
}

// overviewRowsFromPage splits a rendered overview into its language rows, named
// by language, as the page lists them.
func overviewRowsFromPage(t *testing.T, page string) (languages []string, rows map[string]string) {
	t.Helper()
	rows = map[string]string{}
	for _, match := range studyOverviewPageRowPattern.FindAllStringSubmatch(page, -1) {
		languages = append(languages, match[1])
		rows[match[1]] = match[2]
	}
	return languages, rows
}

var studyOverviewPageRowPattern = regexp.MustCompile(`(?s)<li class="study-overview__row" id="[^"]*" data-language="([^"]+)">(.*?)</li>`)

// discardListFailure is the overview's Discarded list read failing.
type discardListFailure struct{}

func (discardListFailure) ListStudyDiscards(context.Context, string, string) ([]domain.StudyDiscard, error) {
	return nil, errors.New("discarded list unavailable")
}

func TestStudyOverviewDiscardedCountIsUnavailableWhenTheListCannotBeRead(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	row := studyOverviewRow{Language: "de"}

	h.studyOverviewDiscarded(t.Context(), discardListFailure{}, fixtures.OwnerID, &row)

	require.True(t, row.DiscardsUnavailable)
	require.Zero(t, row.Discarded)
}

func TestStudyOverviewUnservedLanguageStillLinksToItsDiscardedWords(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "xx", Label: "Xx", Group: domain.StudyPriorityUnserved, Discarded: 2},
	})

	t.Run("to the Corpus page's Discarded section", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/xx/corpus#study-discards-heading"`)
	})
	t.Run("with the count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `Discarded words<span class="metadata">2 items</span>`)
	})
}

func TestStudyOverviewAllDone(t *testing.T) {
	t.Parallel()
	done := studyOverviewRow{Available: true, Status: domain.StudyStatusAcquiring}
	cases := map[string]struct {
		rows []studyOverviewRow
		want bool
	}{
		"nothing due and no batches":  {[]studyOverviewRow{done}, true},
		"a review is due":             {[]studyOverviewRow{{Available: true, Due: 1}}, false},
		"a Paused review is due":      {[]studyOverviewRow{done, {Available: true, Due: 2, Status: domain.StudyStatusPaused}}, false},
		"the count is unavailable":    {[]studyOverviewRow{{Available: true, DueUnavailable: true}}, false},
		"an Acquiring batch is left":  {[]studyOverviewRow{{Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring}}, false},
		"Maintaining ignores batches": {[]studyOverviewRow{{Available: true, BatchesLeft: 1, Status: domain.StudyStatusMaintaining}}, true},
		"none served":                 {[]studyOverviewRow{{}}, false},
		"empty":                       {nil, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyOverviewAllDone(tc.rows))
		})
	}
}

func TestStudyOverviewHeroPicksTheFirstLanguageWithWorkLeft(t *testing.T) {
	t.Parallel()
	active := func(language string) domain.StudyPriorityLanguage {
		return domain.StudyPriorityLanguage{Language: language, Name: language, Served: true}
	}
	paused := func(language string) domain.StudyPriorityLanguage {
		return domain.StudyPriorityLanguage{Language: language, Name: language, Served: true, Status: domain.StudyStatusPaused}
	}
	unserved := func(language string) domain.StudyPriorityLanguage {
		return domain.StudyPriorityLanguage{Language: language, Name: language}
	}
	rows := []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Due: 1, BatchesLeft: 2, Status: domain.StudyStatusAcquiring},
		{Language: "it", Label: "Italian", Available: true, Due: 3, BatchesLeft: 0, Status: domain.StudyStatusAcquiring},
		{Language: "fr", Label: "French", Available: true, Due: 2, Status: domain.StudyStatusPaused},
		{Language: "xx", Label: "Xx", Group: domain.StudyPriorityUnserved},
	}
	cases := map[string]struct {
		plan studyPlan
		want string
	}{
		"priority order picks the first": {
			plan: studyPlan{Ordered: []domain.StudyPriorityLanguage{active("it"), active("de")}, Due: map[string]int{"de": 1, "it": 3}, WorkLeft: map[string]bool{"de": true, "it": true}},
			want: "it",
		},
		"a language with no work is passed over": {
			plan: studyPlan{Ordered: []domain.StudyPriorityLanguage{active("de"), active("it")}, Due: map[string]int{"de": 1, "it": 3}, WorkLeft: map[string]bool{"de": false, "it": true}},
			want: "it",
		},
		"a Paused language is never chosen": {
			plan: studyPlan{Ordered: []domain.StudyPriorityLanguage{paused("fr"), active("de")}, Due: map[string]int{"de": 1, "fr": 2}, WorkLeft: map[string]bool{"de": true, "fr": true}},
			want: "de",
		},
		"an unserved language is never chosen": {
			plan: studyPlan{Ordered: []domain.StudyPriorityLanguage{unserved("xx"), active("de")}, Due: map[string]int{"de": 1}, WorkLeft: map[string]bool{"de": true, "xx": true}},
			want: "de",
		},
		"no language with work left": {
			plan: studyPlan{Ordered: []domain.StudyPriorityLanguage{active("de")}, Due: map[string]int{"de": 0}, WorkLeft: map[string]bool{"de": false}},
			want: "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hero := studyOverviewHero(rows, tc.plan)
			if tc.want == "" {
				require.Nil(t, hero)
				return
			}
			require.NotNil(t, hero)
			assert.Equal(t, tc.want, hero.Language)
			assert.Equal(t, tc.plan.Due[tc.want], hero.Due)
		})
	}
}

func TestStudyOverviewHeroShowsTheReviewState(t *testing.T) {
	t.Parallel()
	hero := &studyOverviewHeroView{Language: "de", Label: "German", Due: 2}
	page := renderStudyOverviewWithHero(t, hero, []studyOverviewRow{{Language: "de", Label: "German", Available: true, Due: 2, Status: domain.StudyStatusAcquiring}})

	for name, want := range map[string]string{
		"the card":        `id="study-hero"`,
		"the language":    `data-language="de"`,
		"the count":       `<span class="study-hero__count">2</span>`,
		"the figure":      "reviews due",
		"the review link": "Review 2",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, want)
		})
	}
	t.Run("not the done state", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Reviews done")
	})
	t.Run("not the New-word action", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Learn new words")
	})
}

func TestStudyOverviewHeroContinuesABatchTakenEarlier(t *testing.T) {
	t.Parallel()
	hero := &studyOverviewHeroView{Language: "de", Label: "German"}
	page := renderStudyOverviewWithHero(t, hero, []studyOverviewRow{{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusMaintaining}})

	t.Run("it says reviews are done", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "Reviews done")
	})
	t.Run("it continues into Today", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, ">Continue</a>")
	})
	t.Run("it names no batch that is not offered", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "new-word batches left")
		require.NotContains(t, page, "Learn new words")
	})
}

func TestStudyOverviewHeroShowsTheNewWordState(t *testing.T) {
	t.Parallel()
	hero := &studyOverviewHeroView{Language: "de", Label: "German", BatchesLeft: 3}
	page := renderStudyOverviewWithHero(t, hero, []studyOverviewRow{{Language: "de", Label: "German", Available: true, BatchesLeft: 3, Status: domain.StudyStatusAcquiring}})

	for name, want := range map[string]string{
		"the done state":      "Reviews done",
		"the count":           `<span class="study-hero__count">3</span>`,
		"the batch count":     "new-word batches left",
		"the New-word action": "Learn new words",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, want)
		})
	}
	t.Run("not a review action", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Review 3")
	})
}

func TestStudyOverviewHeroSingularFigures(t *testing.T) {
	t.Parallel()
	t.Run("one review", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "de", Label: "German", Due: 1}, nil)
		require.Contains(t, page, "review due")
		require.Contains(t, page, "Review 1")
	})
	t.Run("one batch", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "de", Label: "German", BatchesLeft: 1}, nil)
		require.Contains(t, page, "new-word batch left")
	})
}

func TestStudyOverviewHeroShowsTheLanguageReadingOnlyWhenItIsCurrent(t *testing.T) {
	t.Parallel()
	t.Run("names the Current reading", func(t *testing.T) {
		t.Parallel()
		reading := &studyOverviewHeroView{Language: "de", Label: "German", BatchesLeft: 3, Reading: "Der lange Weg nach Hause"}
		page := renderStudyOverviewWithHero(t, reading, nil)
		require.Contains(t, page, `Reading: <span class="study-hero__book">Der lange Weg nach Hause</span>`)
	})
	t.Run("leaves the line out without a Current reading", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "de", Label: "German", BatchesLeft: 3}, nil)
		require.NotContains(t, page, "Reading:")
	})
}

func TestStudyOverviewHeroLinksToTheLanguagesToday(t *testing.T) {
	t.Parallel()
	page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "it", Label: "Italian", Due: 2}, nil)
	require.Contains(t, page, `class="button study-hero__action" href="/it/study"`)
}

func TestStudyOverviewBadge(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "De", studyOverviewBadge("de"))
	assert.Equal(t, "Gr", studyOverviewBadge("grc"))
	assert.Empty(t, studyOverviewBadge(""))
}

func TestNextSummaryReadsTheBatchesOfTheNextLanguageOnly(t *testing.T) {
	t.Parallel()
	acquiring := func(language string) domain.StudyPriorityLanguage {
		return domain.StudyPriorityLanguage{Language: language, Name: language, Served: true, Status: domain.StudyStatusAcquiring}
	}
	plan := studyPlan{
		Ordered:  []domain.StudyPriorityLanguage{acquiring("it"), acquiring("de")},
		Due:      map[string]int{"it": 0, "de": 5},
		WorkLeft: map[string]bool{"it": false, "de": true},
	}
	t.Run("reads only the next language's batches", func(t *testing.T) {
		var read []string
		summary, ok, err := plan.nextSummary(func(language string) (int, error) {
			read = append(read, language)
			return 2, nil
		})
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, "de", summary.Language)
		require.Equal(t, 5, summary.Due)
		require.Equal(t, 2, summary.BatchesLeft)
		require.Equal(t, []string{"de"}, read)
	})

	t.Run("returns the batches read's error", func(t *testing.T) {
		_, _, err := plan.nextSummary(func(string) (int, error) { return 0, errors.New("boom") })
		require.Error(t, err)
	})
}

func TestStudyOverviewHeroOpensThePlainToday(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := readingFixtureSessionWith(t, func(services *Services) {
		services.Clock = time.Now
	})
	store.SeedDueStudyReviews(fixtures.OwnerID, 2, time.Now())
	response := getAs(t, h, "/study", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()

	require.Contains(t, page, `id="study-hero"`)
	hero := regexp.MustCompile(`id="study-hero" class="study-hero" data-language="([^"]+)"`).FindStringSubmatch(page)
	require.NotNil(t, hero, "the focus card names the language it leads with")
	t.Run("the card opens the ordinary Today", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `class="button study-hero__action" href="/`+hero[1]+`/study"`)
	})
	t.Run("with no run parameter", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "run=1")
	})
}
