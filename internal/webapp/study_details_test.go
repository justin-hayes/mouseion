package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderStudyDetailsPage(t *testing.T, view studyDetailsView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyDetailsPage(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	return body.String()
}

// The Study details page holds the language's settings and links: the Study
// status control, New words a day, Reported words, Discarded words and Study
// evidence.
func TestStudyDetailsPageRendersSettingsAndLinks(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		Status: domain.StudyStatusPaused, NewWordsPerDay: 20,
		Discarded: 3, KnownMarked: 2,
		Notice: "German is now Paused.",
	})

	assert.Contains(t, page, `href="/de/study"`, "back link to the language's Study page")
	assert.Contains(t, page, `id="study-details-notice"`)
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `action="/study/status"`)
	assert.Contains(t, page, `aria-label="German Study status: Paused"`)
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="true" disabled`)
	assert.Contains(t, page, "Today offers its reviews and finishes; no new words.")
	assert.Contains(t, page, `id="study-new-words-per-day-heading"`)
	assert.Contains(t, page, `action="/study/new-words-per-day"`)
	assert.Contains(t, page, `<option value="20" selected>20</option>`)
	assert.Contains(t, page, `href="/de/study/reports"`)
	assert.Contains(t, page, `aria-label="Reported words in German"`)
	assert.NotContains(t, page, `href="/de/study/checklist"`)
	assert.NotContains(t, page, `class="study-overview__checklist"`)
	assert.NotContains(t, page, "common words to check")
	assert.Contains(t, page, `href="/de/corpus/held#study-discards-heading"`)
	assert.Contains(t, page, `aria-label="Discarded words in German, 3 items"`)
	assert.Contains(t, page, `Discarded words<span class="metadata">3 items</span>`)
	assert.Contains(t, page, `href="/de/corpus/held#study-known-marks-heading"`)
	assert.Contains(t, page, `aria-label="Marked known words in German, 2"`)
	assert.Contains(t, page, `Marked known words<span class="metadata">2</span>`)
	assert.Contains(t, page, `href="/de/study/evidence"`)
	assert.Contains(t, page, `aria-label="Study evidence for German"`)
}

func TestStudyDetailsPageOmitsTheChecklistLinkForEveryLanguage(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyDetailsPage(t, studyDetailsView{
				Language: "la", LanguageLabel: "Latin", Status: status,
				NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
			})
			assert.NotContains(t, page, `href="/la/study/checklist"`)
			assert.NotContains(t, page, `class="study-overview__checklist"`)
			assert.NotContains(t, page, "common words to check")
			assert.Contains(t, page, `aria-label="Discarded words in Latin, none"`)
			assert.Contains(t, page, `aria-label="Marked known words in Latin, none"`)
		})
	}
}

// The details page shows what Study is preparing and what has left it: the
// preparation counts, the words waiting for a usable sentence or a read
// sentence, the withdrawn words and the Sources notices (ADR 0195 §2).
func TestStudyDetailsPageRendersPreparationLeaveAndSourceSections(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		Status: domain.StudyStatusAcquiring, NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
		Counts:             domain.StudyMaterialCounts{Ready: 2, Preparing: 1, Unpreparable: 1},
		IdiomCounts:        domain.StudyMaterialCounts{Ready: 1},
		WaitingForSentence: []string{"Haus"},
		NoSuitableContext:  []string{"Weg"},
		Withdrawn:          []string{"Baum"},
		WaitingWords:       2,
		SourceNotices:      []string{dictionary.AttributionNotice},
	})

	assert.Contains(t, page, `id="study-preparation-heading">New words and idioms</h2>`)
	assert.Contains(t, page, `id="study-ready">1 new word and 1 idiom are ready.`)
	assert.Contains(t, page, `id="study-preparing">1 more word is being prepared.`)
	assert.Contains(t, page, `id="study-skipped">1 word was skipped because it has no usable sentence or meaning.`)
	assert.Contains(t, page, `id="study-waiting-sentence" lang="de"`)
	assert.Contains(t, page, `id="study-waiting-sentence-heading">Waiting for a usable sentence</h2>`)
	assert.Contains(t, page, `<li>Haus</li>`)
	assert.Contains(t, page, `id="study-no-suitable-context" lang="de"`)
	assert.Contains(t, page, `id="study-no-suitable-context-heading">No suitable context left</h2>`)
	assert.Contains(t, page, `<li>Weg</li>`)
	assert.Contains(t, page, `id="study-withdrawn" lang="de"`)
	assert.Contains(t, page, `id="study-withdrawn-heading">Withdrawn by a correction</h2>`)
	assert.Contains(t, page, `<li>Baum</li>`)
	assert.Contains(t, page, `id="study-waiting-read"`)
	assert.Contains(t, page, "2 new words are waiting for a sentence you've read.")
	assert.Contains(t, page, `id="study-source-notices-heading">Sources</h2>`)
	assert.Contains(t, page, dictionary.AttributionNotice)
}

func TestStudyDetailsPageNamesOneWordWaitingForAReadSentence(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		WaitingWords: 1,
	})
	assert.Contains(t, page, "1 new word is waiting for a sentence you've read.")
}

// The details page shows reviews waiting for their first sentence after the
// preparation section, absent at zero (ADR 0195 §2).
func TestStudyDetailsPageShowsReviewsWaitingForTheirFirstSentence(t *testing.T) {
	t.Parallel()
	t.Run("one review", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German", FirstMaterial: 1,
		})
		require.Contains(t, page, `id="study-details-first-material" class="study-status">1 review is waiting for its sentence to be prepared.`)
	})
	t.Run("several reviews", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German", FirstMaterial: 9,
		})
		require.Contains(t, page, `id="study-details-first-material" class="study-status">9 reviews are waiting for their sentences to be prepared.`)
	})
	t.Run("none", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German",
		})
		require.NotContains(t, page, `id="study-details-first-material"`)
	})
}

// The details page shows how many words open reports hold, under Reported
// words and absent at zero (ADR 0135 §2).
func TestStudyDetailsPageShowsHeldWordsUnderReportedWords(t *testing.T) {
	t.Parallel()
	t.Run("one held word", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German", Held: 1,
		})
		require.Contains(t, studyDetailsReportedWordsItemAfterLink(t, page), `<p id="study-details-held" class="study-status">1 word is held because you reported it. It gets no reviews until its occurrence is repaired.</p>`)
	})
	t.Run("several held words", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German", Held: 2,
		})
		require.Contains(t, studyDetailsReportedWordsItemAfterLink(t, page), `<p id="study-details-held" class="study-status">2 words are held because you reported them. They get no reviews until their occurrences are repaired.</p>`)
	})
	t.Run("no held words", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German", Held: 0,
		})
		require.NotContains(t, studyDetailsReportedWordsItemAfterLink(t, page), `study-details-held`)
	})
}

// studyDetailsReportedWordsItemAfterLink returns the Reported words list
// item's markup after its link, so a count can be required inside that item.
func studyDetailsReportedWordsItemAfterLink(t *testing.T, page string) string {
	t.Helper()
	link := `<a class="study-overview__reported" href="/de/study/reports" aria-label="Reported words in German">Reported words</a>`
	start := strings.Index(page, link)
	require.GreaterOrEqual(t, start, 0, "the details page links to Reported words")
	itemStart := strings.LastIndex(page[:start], "<li>")
	require.GreaterOrEqual(t, itemStart, 0, "the Reported words link sits in a list item")
	itemEnd := strings.Index(page[start:], "</li>")
	require.GreaterOrEqual(t, itemEnd, 0, "the Reported words list item is closed")
	return page[start+len(link) : start+itemEnd]
}

// Study details shows how many reviews wait for a new sentence after a
// correction, in the same words Today uses, and omits the line at zero.
func TestStudyDetailsPageShowsReviewsWaitingAfterACorrection(t *testing.T) {
	t.Parallel()
	t.Run("one review uses the singular line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German",
			Reintroducing: 1,
		})
		require.Contains(t, page, `id="study-details-reintroducing" class="study-status">`)
		require.Contains(t, page, "1 review is waiting for a new sentence after a correction.")
	})
	t.Run("two reviews use the plural line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German",
			Reintroducing: 2,
		})
		require.Contains(t, page, `id="study-details-reintroducing" class="study-status">`)
		require.Contains(t, page, "2 reviews are waiting for a new sentence after a correction.")
	})
	t.Run("no reviews shows no line", func(t *testing.T) {
		t.Parallel()
		page := renderStudyDetailsPage(t, studyDetailsView{
			Language: "de", LanguageLabel: "German",
		})
		require.NotContains(t, page, `id="study-details-reintroducing"`)
	})
}

// Each section of what Study is preparing and what has left it is absent when
// it has nothing to show (ADR 0195 §2), and Today no longer carries them.
func TestStudyDetailsPageOmitsEmptyPreparationLeaveAndSourceSections(t *testing.T) {
	t.Parallel()
	page := renderStudyDetailsPage(t, studyDetailsView{
		Language: "de", LanguageLabel: "German",
		NewWordsPerDay: domain.DefaultStudyNewWordsPerDay,
	})
	for _, marker := range []string{
		`id="study-preparation-heading"`, `id="study-ready"`, `id="study-preparing"`,
		`id="study-skipped"`, `id="study-empty"`, `id="study-waiting-sentence"`,
		`id="study-no-suitable-context"`, `id="study-withdrawn"`,
		`id="study-waiting-read"`, `id="study-source-notices-heading"`,
	} {
		assert.NotContains(t, page, marker)
	}

	today := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true})
	assert.NotContains(t, today, `id="study-preparation-heading"`, "Today no longer shows the preparation counts")
	assert.NotContains(t, today, `id="study-empty"`)
}

// The confirmation is derived from saved state for allowlisted saved values
// only; the query's text is never reflected.
func TestStudyDetailsNoticeComesOnlyFromAllowlistedSavedState(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		query url.Values
		want  string
	}{
		"a saved status names the persisted status": {
			query: url.Values{"saved": {"status"}},
			want:  "German is now Paused.",
		},
		"a saved status-next-day says new cards start with the next Study day": {
			query: url.Values{"saved": {"status-next-day"}},
			want:  "German is now Paused. New cards start with your next Study day.",
		},
		"a saved new-words setting names the persisted value": {
			query: url.Values{"saved": {"new-words-per-day"}},
			want:  "German: New words a day is now 20.",
		},
		"a saved raised new-words setting says the extra words start next Study day": {
			query: url.Values{"saved": {"new-words-per-day-next-day"}},
			want:  "German: New words a day is now 20. The extra words start with your next Study day.",
		},
		"another saved value gets no notice": {
			query: url.Values{"saved": {"<script>alert(1)</script>"}},
		},
		"no saved value gets no notice": {query: url.Values{"message": {"anything"}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := studyDetailsNotice(tc.query, "German", domain.StudyStatusPaused, 20)
			assert.Equal(t, tc.want, got)
		})
	}
}

// The Study status form on the details page returns there with a message from
// the persisted status; the overview row has no status control.
func TestStudyStatusFormReturnsToDetails(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := studyFixtureSession(t)
	response := readingTestRequest(t, h, "/study/status", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "status": {"paused"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
	statuses, err := store.StudyLanguageStatuses(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyStatusPaused, statuses["de"])
	page := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `name="status" value="paused" aria-pressed="true" disabled`)

	response = readingTestRequest(t, h, "/study/status", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "status": {"acquiring"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status-next-day", response.Header().Get("Location"))
	page = getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
	assert.Contains(t, page, "German is now Acquiring. New cards start with your next Study day.")
}

// Opening Study details prepares nothing, records nothing, and keeps the Last
// study language.
func TestStudyDetailsIsReadOnlyOverTheFixtureStore(t *testing.T) {
	t.Parallel()
	h, cookies, _, store, clock := studyFixtureSession(t)
	now := clock.Now()
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "it"))
	store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 2, now)

	for range 2 {
		response := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.Contains(t, response.Body.String(), "Study details")
	}
	stored, err := store.GetStoredActiveStudyLanguage(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, "it", stored, "opening Study details does not record the Last study language")
	_, err = store.GetStudyDayPlan(t.Context(), fixtures.OwnerID, "de", domain.StudyDay(now))
	assert.ErrorIs(t, err, domain.ErrNotFound, "opening Study details makes no daily plan")
}

// A language Study does not serve has no Study details page.
func TestStudyDetailsOverTheFixtureStoreIsNotFoundForAnUnservedLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language != "de" }
	})
	response := getAs(t, h, "/de/study/details", cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)
}

// A failed read of any of the details page's section data is reported.
func TestStudyDetailsReportsFailedSectionReads(t *testing.T) {
	t.Parallel()
	t.Run("progress", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, listProgressErr: errors.New("progress unavailable")}
		})
	})
	t.Run("material counts", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, materialErr: errors.New("material unavailable")}
		})
	})
	t.Run("withdrawn word occurrences", func(t *testing.T) {
		t.Parallel()
		now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
		h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
			base := services.Store.Study
			store, ok := base.(*fixtures.Store)
			require.True(t, ok)
			store.SeedDueStudyReviewsIn(fixtures.OwnerID, "de", 1, now)
			progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			require.Len(t, progress, 1)
			require.NoError(t, store.SetStudyWordWithdrawn(t.Context(), fixtures.OwnerID, progress[0].ID, true, now))
			services.Store.Study = detailsReadFailure{StudyStore: base, occurrencesErr: errors.New("occurrences unavailable")}
		})
		response := getAs(t, h, "/de/study/details", cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
	t.Run("study evidence", func(t *testing.T) {
		t.Parallel()
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{StudyStore: base, evidenceErr: errors.New("evidence unavailable")}
		})
	})
	t.Run("open reports", func(t *testing.T) {
		t.Parallel()
		calls := new(int)
		assertStudyDetailsReadFails(t, func(base StudyStore) StudyStore {
			return detailsReadFailure{
				StudyStore: base, openReportsErr: errors.New("open reports unavailable"),
				openReportsCalls: calls, openReportsErrOnCall: 2,
			}
		})
	})
}

func assertStudyDetailsReadFails(t *testing.T, wrap func(StudyStore) StudyStore) {
	t.Helper()
	h, cookies, _, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		services.Store.Study = wrap(services.Store.Study)
	})
	response := getAs(t, h, "/de/study/details", cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

type detailsReadFailure struct {
	StudyStore
	listProgressErr, materialErr, occurrencesErr, evidenceErr, openReportsErr error
	openReportsCalls                                                          *int
	openReportsErrOnCall                                                      int
}

func (s detailsReadFailure) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	if s.listProgressErr != nil {
		return nil, s.listProgressErr
	}
	return s.StudyStore.ListStudyProgress(ctx, owner, language)
}

func (s detailsReadFailure) ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error) {
	if s.materialErr != nil {
		return nil, s.materialErr
	}
	return s.StudyStore.ListCurrentStudyMaterial(ctx, owner, language)
}

func (s detailsReadFailure) FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	if s.occurrencesErr != nil {
		return nil, s.occurrencesErr
	}
	return s.StudyStore.FindStudyOccurrences(ctx, owner, identity, source)
}

func (s detailsReadFailure) StudyEvidence(ctx context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	if s.evidenceErr != nil {
		return domain.StudyEvidenceFacts{}, s.evidenceErr
	}
	return s.StudyStore.StudyEvidence(ctx, owner, language)
}

func (s detailsReadFailure) ListOpenStudyReports(ctx context.Context, owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error) {
	if s.openReportsErr != nil {
		call := 1
		if s.openReportsCalls != nil {
			*s.openReportsCalls += 1
			call = *s.openReportsCalls
		}
		if s.openReportsErrOnCall == 0 || call == s.openReportsErrOnCall {
			return nil, s.openReportsErr
		}
	}
	return s.StudyStore.ListOpenStudyReports(ctx, owner, language, kind)
}

// The session header links to the language's Study details page beside End
// session.
func TestStudySessionHeaderLinksToDetailsBesideEndSession(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studySessionCardView())
	assert.Contains(t, page, `class="study-session-header__start"`)
	assert.Contains(t, page, `href="/de/study/details"`)
	assert.Contains(t, page, `>Details</a>`)
	assert.Contains(t, page, `href="/study"`)
	assert.Contains(t, page, `>End session</span>`)
}
