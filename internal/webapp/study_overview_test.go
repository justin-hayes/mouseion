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
	require.NoError(t, StudyOverviewPage(domain.User{ID: "owner", Username: "learner"}, "csrf", hero, rows, "").Render(context.Background(), &page))
	return page.String()
}

func TestStudyOverviewCompletionNotice(t *testing.T) {
	t.Parallel()
	var page bytes.Buffer
	rows := []studyOverviewRow{{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive}}
	require.NoError(t, StudyOverviewPage(domain.User{ID: "owner", Username: "learner"}, "csrf", nil, rows, "German: today's study is complete.").Render(context.Background(), &page))
	body := page.String()
	assert.Contains(t, body, `id="study-completion-notice"`)
	assert.Contains(t, body, "German: today&#39;s study is complete.")
}

func TestStudyOverviewWithoutCompletionRendersNoNotice(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive}})
	assert.NotContains(t, page, `id="study-completion-notice"`)
}

func TestStudyOverviewCardShowsOnlyTheNextSteps(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Due: 4, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
	})

	assert.Contains(t, page, `<dt>Cards</dt>`)
	assert.Contains(t, page, "4 cards left")
	assert.Contains(t, page, `aria-label="Continue German"`)
	assert.Contains(t, page, `href="/de/study"`)
	assert.Contains(t, page, `href="/de/study/details"`, "every served row links to Study details")
	assert.Contains(t, page, `>Details</a>`)
	assert.NotContains(t, page, "Study status:", "an Acquiring language shows no status label")
	assert.NotContains(t, page, `action="/study/status"`, "the status control lives on Study details")
	assert.NotContains(t, page, `name="status"`, "no status switch is rendered on the row")
	assert.NotContains(t, page, "Today plans new words up to New words a day, blended into the reviews.", "status meanings live on Study details")
	assert.NotContains(t, page, "Today offers its reviews and finishes; no new words.")
	assert.NotContains(t, page, "Its reviews still fall due.")
	assert.NotContains(t, page, `<dt>New words left in today's plan</dt>`)
	assert.NotContains(t, page, `study-overview__new-words`)
	assert.NotContains(t, page, "3 words")
	assert.NotContains(t, page, `href="/de/study/reports"`, "Reported words lives on Study details")
	assert.NotContains(t, page, `href="/de/study/evidence"`, "Study evidence lives on Study details")
	assert.NotContains(t, page, `aria-label="Study evidence for German"`)
	assert.NotContains(t, page, `href="/de/corpus/held#study-discards-heading"`, "Discarded words lives on Study details")
	assert.NotRegexp(t, `(?i)\bmode\b`, page)
	assert.NotContains(t, page, `id="study-overview-done"`, "reviews are due")
}

func TestStudyOverviewCardShowsTheStatusLabelOnlyWhenNotAcquiring(t *testing.T) {
	t.Parallel()
	cases := map[domain.StudyStatus]struct {
		want    string
		visible bool
	}{
		domain.StudyStatusAcquiring:   {},
		domain.StudyStatusMaintaining: {want: "Study status: Maintaining", visible: true},
		domain.StudyStatusPaused:      {want: "Study status: Paused", visible: true},
	}
	for status, tc := range cases {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyOverview(t, []studyOverviewRow{{
				Language: "de", Label: "German", Available: true, Due: 2,
				Status: status, Group: domain.StudyOverviewActive,
			}})
			_, rows := overviewRowsFromPage(t, page)
			if tc.visible {
				require.Contains(t, rows["de"], tc.want)
			} else {
				require.NotContains(t, page, "Study status:")
				require.NotContains(t, rows["de"], "Study status:")
			}
		})
	}
}

// A served language's overview row links to its Marked known words beside
// Details (ADR 0206 §9, #4328) and leaves Discarded words to Study details.
func TestStudyOverviewServedRowLinksMarkedKnownWordsAndLeavesDiscardedWordsToDetails(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive, Discarded: 2, KnownMarked: 2},
	})
	_, rows := overviewRowsFromPage(t, page)
	assert.NotContains(t, rows["de"], `href="/de/corpus/held#study-discards-heading"`, "Discarded words lives on Study details")
	assert.NotContains(t, rows["de"], "Discarded words")
	assert.Contains(t, rows["de"], `href="/de/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, rows["de"], `aria-label="Marked known words in German, 2"`)
	assert.Contains(t, rows["de"], `Marked known words<span class="metadata">2</span>`)
}

func TestStudyOverviewDiscardedFigure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		count       int
		unavailable bool
		want        string
	}{
		"nothing discarded":       {want: "none"},
		"one item":                {count: 1, want: "1 item"},
		"several items":           {count: 3, want: "3 items"},
		"the count is unreadable": {unavailable: true, want: "unavailable"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyDiscardedLinkFigure(tc.count, tc.unavailable))
		})
	}
}

func TestStudyOverviewKnownMarksFigure(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		count       int
		unavailable bool
		want        string
	}{
		"nothing marked known":    {want: "none"},
		"one word":                {count: 1, want: "1"},
		"several words":           {count: 2, want: "2"},
		"the count is unreadable": {unavailable: true, want: "unavailable"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyKnownMarksLinkFigure(tc.count, tc.unavailable))
		})
	}
}

func TestStudyOverviewKnownMarksLinkLabel(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Marked known words in German, none", studyKnownMarksLinkLabel("German", 0, false))
	assert.Equal(t, "Marked known words in German, 2", studyKnownMarksLinkLabel("German", 2, false))
	assert.Equal(t, "Marked known words in German, unavailable", studyKnownMarksLinkLabel("German", 0, true))
}

// TestStudyOverviewRowShowsNoChecklistLink holds that the overview row shows
// no Checklist link or figures (ADR 0197 §6).
func TestStudyOverviewRowShowsNoChecklistLink(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
		{Language: "la", Label: "Latin", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
	})

	assert.NotContains(t, page, `class="study-overview__checklist"`)
	assert.NotContains(t, page, `href="/de/study/checklist"`)
	assert.NotContains(t, page, `href="/la/study/checklist"`)
	assert.NotContains(t, page, "Checklist for German")
	assert.NotContains(t, page, "common words to check")
	assert.NotContains(t, page, "words checked")
	assert.NotContains(t, page, `href="/de/study/priming"`, "the Priming link is gone")
	assert.NotContains(t, page, `href="/de/study/screening"`, "the Screening link is gone")
}

func TestStudyOverviewPausedLanguageShowsItsStatusAndNoEvidence(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusPaused, Group: domain.StudyOverviewPaused},
	})

	assert.Contains(t, page, "Study status: Paused")
	assert.Contains(t, page, `aria-label="Continue German"`)
	assert.Contains(t, page, `href="/de/study/details"`)
	assert.NotContains(t, page, `href="/de/study/evidence"`, "Paused languages reach Study evidence through Details")
	assert.NotContains(t, page, `aria-label="Study evidence for German"`)
}

func TestStudyOverviewDoneStateNamesTheStudyDayStartFromTheConstant(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Held: true, Status: domain.StudyStatusMaintaining, Group: domain.StudyOverviewActive},
	})

	assert.Contains(t, page, `id="study-overview-done"`)
	assert.Contains(t, page, "You&#39;re done for today")
	assert.Contains(t, page, "No reviews are due. Your next ones start with the next Study day, at 5:00.")
	assert.Contains(t, page, "Back to reading")
}

// A plan that has never held an entry shows Nothing yet, never Done, and an
// all-empty overview is not done (ADR 0193 A4).
func TestStudyOverviewNeverHeldPlanIsNothingYetAndNotDone(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		row       studyOverviewRow
		want      string
		done      bool
		doneClass bool
		notInRow  []string
	}{
		"never held": {
			row:  studyOverviewRow{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
			want: "Nothing yet",
		},
		"held and complete": {
			row:       studyOverviewRow{Language: "de", Label: "German", Available: true, Held: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
			want:      "Done",
			done:      true,
			doneClass: true,
		},
		"held state unavailable": {
			row:      studyOverviewRow{Language: "de", Label: "German", Available: true, HeldUnavailable: true, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
			want:     "Cards unavailable",
			notInRow: []string{"Done", "Nothing yet"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := renderStudyOverview(t, []studyOverviewRow{tc.row})
			_, rows := overviewRowsFromPage(t, page)
			require.Contains(t, rows["de"], tc.want)
			for _, absent := range tc.notInRow {
				require.NotContains(t, rows["de"], absent)
			}
			if tc.done {
				require.Contains(t, page, `id="study-overview-done"`)
				require.Contains(t, page, "You&#39;re done for today")
			} else {
				require.NotContains(t, page, `id="study-overview-done"`)
				require.NotContains(t, page, "You&#39;re done for today")
			}
			if tc.doneClass {
				require.Contains(t, rows["de"], `study-overview__due--done`)
			} else {
				require.NotContains(t, rows["de"], `study-overview__due--done`)
			}
		})
	}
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
	page := renderStudyOverview(t, []studyOverviewRow{{Language: "xx", Label: "Xx", Group: domain.StudyOverviewUnserved}})
	assert.Contains(t, page, "Study not available yet")
	assert.NotContains(t, page, `action="/study/status"`)
	assert.NotContains(t, page, `href="/xx/study/details"`, "an unserved language has no Study details link")
	assert.NotContains(t, page, `aria-label="Continue Xx"`)
	assert.NotContains(t, page, `href="/xx/study"`)
	assert.NotContains(t, page, "Study status:")
	assert.NotContains(t, page, `study-overview__figures`)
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
		{Language: "fr", Label: "French", Available: true, Due: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
		{Language: "it", Label: "Italian", Available: true, Due: 2, Status: domain.StudyStatusAcquiring, Group: domain.StudyOverviewActive},
		{Language: "de", Label: "German", Available: true, Due: 1, Status: domain.StudyStatusPaused, Group: domain.StudyOverviewPaused},
		{Language: "xx", Label: "Xx", Available: false, Group: domain.StudyOverviewUnserved},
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
	t.Run("a Paused row keeps its figures and status label", func(t *testing.T) {
		t.Parallel()
		_, rows := overviewRowsFromPage(t, page)
		require.Contains(t, rows["de"], "1 card left")
		require.Contains(t, rows["de"], "Study status: Paused")
		require.Contains(t, rows["de"], `href="/de/study/details"`)
		require.NotContains(t, rows["de"], `action="/study/status"`)
	})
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
	require.True(t, row.KnownMarksUnavailable)
	require.Zero(t, row.Discarded)
	require.Zero(t, row.KnownMarked)
}

func TestStudyOverviewUnservedLanguageStillLinksToItsDiscardedWords(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "xx", Label: "Xx", Group: domain.StudyOverviewUnserved, Discarded: 2},
	})

	t.Run("to the held page's Discarded section", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/xx/corpus/held#study-discards-heading"`)
	})
	t.Run("with the count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `Discarded words<span class="metadata">2 items</span>`)
	})
}

func TestStudyOverviewUnservedLanguageStillLinksToItsMarkedKnownWords(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "xx", Label: "Xx", Group: domain.StudyOverviewUnserved, KnownMarked: 2},
	})

	t.Run("to the held page's Marked known section", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `href="/xx/corpus/held#study-known-marks-heading"`)
	})
	t.Run("with the count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `aria-label="Marked known words in Xx, 2"`)
		require.Contains(t, page, `Marked known words<span class="metadata">2</span>`)
	})
}

func TestStudyOverviewUnservedLanguageLinksSayWhenTheListCannotBeRead(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "xx", Label: "Xx", Group: domain.StudyOverviewUnserved, DiscardsUnavailable: true, KnownMarksUnavailable: true},
	})

	require.Contains(t, page, `aria-label="Discarded words in Xx, unavailable"`)
	require.Contains(t, page, `Discarded words<span class="metadata">unavailable</span>`)
	require.Contains(t, page, `aria-label="Marked known words in Xx, unavailable"`)
	require.Contains(t, page, `Marked known words<span class="metadata">unavailable</span>`)
}

func TestStudyOverviewAllDone(t *testing.T) {
	t.Parallel()
	done := studyOverviewRow{Available: true, Held: true, Status: domain.StudyStatusAcquiring}
	cases := map[string]struct {
		rows []studyOverviewRow
		want bool
	}{
		"nothing left":                  {[]studyOverviewRow{done}, true},
		"never held":                    {[]studyOverviewRow{{Available: true, Status: domain.StudyStatusAcquiring}}, false},
		"a card is left":                {[]studyOverviewRow{{Available: true, Held: true, Due: 1}}, false},
		"a Paused card is left":         {[]studyOverviewRow{done, {Available: true, Held: true, Due: 2, Status: domain.StudyStatusPaused}}, false},
		"the count is unavailable":      {[]studyOverviewRow{{Available: true, Held: true, DueUnavailable: true}}, false},
		"the held state is unavailable": {[]studyOverviewRow{{Available: true, HeldUnavailable: true}}, false},
		"none served":                   {[]studyOverviewRow{{}}, false},
		"empty":                         {nil, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyOverviewAllDone(tc.rows))
		})
	}
}

func TestStudyOverviewHeroPicksTheFirstLanguageWithCardsLeft(t *testing.T) {
	t.Parallel()
	active := func(language string, cardsLeft int) domain.StudyOverviewLanguage {
		return domain.StudyOverviewLanguage{Language: language, Name: language, Served: true, CardsLeft: cardsLeft}
	}
	paused := func(language string, cardsLeft int) domain.StudyOverviewLanguage {
		l := active(language, cardsLeft)
		l.Status = domain.StudyStatusPaused
		return l
	}
	unserved := func(language string, cardsLeft int) domain.StudyOverviewLanguage {
		return domain.StudyOverviewLanguage{Language: language, Name: language, CardsLeft: cardsLeft}
	}
	cases := map[string]struct {
		plan studyPlan
		want string
	}{
		"the order picks the first": {
			plan: studyPlan{Ordered: []domain.StudyOverviewLanguage{active("it", 3), active("de", 1)}, Due: map[string]int{"de": 1, "it": 3}},
			want: "it",
		},
		"a language with no cards left is passed over": {
			plan: studyPlan{Ordered: []domain.StudyOverviewLanguage{active("de", 0), active("it", 3)}, Due: map[string]int{"de": 0, "it": 3}},
			want: "it",
		},
		"a Paused language is chosen when no non-Paused one has cards left": {
			plan: studyPlan{Ordered: []domain.StudyOverviewLanguage{active("de", 0), paused("fr", 2)}, Due: map[string]int{"de": 0, "fr": 2}},
			want: "fr",
		},
		"an unserved language is never chosen": {
			plan: studyPlan{Ordered: []domain.StudyOverviewLanguage{unserved("xx", 2), active("de", 0)}, Due: map[string]int{"de": 0, "xx": 2}},
			want: "",
		},
		"no language has cards left": {
			plan: studyPlan{Ordered: []domain.StudyOverviewLanguage{active("de", 0)}, Due: map[string]int{"de": 0}},
			want: "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hero := studyOverviewHero(tc.plan)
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
		"the card":     `id="study-hero"`,
		"the language": `data-language="de"`,
		"the count":    `<span class="study-hero__count">2</span>`,
		"the figure":   "cards left",
		"the action":   ">Continue</a>",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, want)
		})
	}
	t.Run("not the done state", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Cards done")
	})
	t.Run("not the New-word action", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Review 2")
	})
}

func TestStudyOverviewHeroContinuesABatchTakenEarlier(t *testing.T) {
	t.Parallel()
	hero := &studyOverviewHeroView{Language: "de", Label: "German"}
	page := renderStudyOverviewWithHero(t, hero, []studyOverviewRow{{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusMaintaining}})

	t.Run("it says reviews are done", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "Cards done")
	})
	t.Run("it continues into Today", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, ">Continue</a>")
	})
	t.Run("it names no batch that is not offered", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Learn new words")
	})
}

func TestStudyOverviewHeroCountsOnlyCardsLeft(t *testing.T) {
	t.Parallel()
	hero := &studyOverviewHeroView{Language: "de", Label: "German"}
	page := renderStudyOverviewWithHero(t, hero, []studyOverviewRow{{Language: "de", Label: "German", Available: true, Status: domain.StudyStatusAcquiring}})

	for name, want := range map[string]string{
		"the done state":      "Cards done",
		"the Continue action": "Continue",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, page, want)
		})
	}
	t.Run("no new-word figure remains", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "study-hero__figure")
		require.NotContains(t, page, "new word")
	})
	t.Run("not a review action", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Review 3")
	})
}

func TestStudyOverviewHeroSingularFigures(t *testing.T) {
	t.Parallel()
	t.Run("one card", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "de", Label: "German", Due: 1}, nil)
		require.Contains(t, page, "card left")
		require.Contains(t, page, "Continue")
	})
}

func TestStudyOverviewHeroShowsTheLanguageReadingOnlyWhenItIsCurrent(t *testing.T) {
	t.Parallel()
	t.Run("names the Current reading", func(t *testing.T) {
		t.Parallel()
		reading := &studyOverviewHeroView{Language: "de", Label: "German", Due: 3, Reading: "Der lange Weg nach Hause"}
		page := renderStudyOverviewWithHero(t, reading, nil)
		require.Contains(t, page, `Reading: <span class="study-hero__book">Der lange Weg nach Hause</span>`)
	})
	t.Run("leaves the line out without a Current reading", func(t *testing.T) {
		t.Parallel()
		page := renderStudyOverviewWithHero(t, &studyOverviewHeroView{Language: "de", Label: "German", Due: 3}, nil)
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

func TestNextSummaryNamesTheNextLanguageWithCardsLeft(t *testing.T) {
	t.Parallel()
	acquiring := func(language string, cardsLeft int) domain.StudyOverviewLanguage {
		return domain.StudyOverviewLanguage{Language: language, Name: language, Served: true, Status: domain.StudyStatusAcquiring, CardsLeft: cardsLeft}
	}
	plan := studyPlan{
		Ordered: []domain.StudyOverviewLanguage{acquiring("it", 0), acquiring("de", 5)},
		Due:     map[string]int{"it": 0, "de": 5},
	}
	t.Run("names the next language and its due count", func(t *testing.T) {
		t.Parallel()
		summary, ok := plan.nextSummary()
		require.True(t, ok)
		require.Equal(t, "de", summary.Language)
		require.Equal(t, "de", summary.Label)
		require.Equal(t, 5, summary.Due)
	})
	t.Run("reports no next language when none has cards left", func(t *testing.T) {
		t.Parallel()
		_, ok := (studyPlan{
			Ordered: []domain.StudyOverviewLanguage{acquiring("it", 0)},
			Due:     map[string]int{"it": 0},
		}).nextSummary()
		require.False(t, ok)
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
}
