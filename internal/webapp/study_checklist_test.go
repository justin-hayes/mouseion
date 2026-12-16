package webapp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checklistEntryFailure is a Study store whose reads for both Checklist link
// figures fail.
type checklistEntryFailure struct{ StudyStore }

func (checklistEntryFailure) ListStudyScreeningCandidates(context.Context, string, string) ([]domain.StudyScreeningCandidate, error) {
	return nil, errors.New("screening unavailable")
}

func (checklistEntryFailure) StudyPrimerSignals(context.Context, string, string, int) (domain.StudyPrimerSignals, error) {
	return domain.StudyPrimerSignals{}, errors.New("signals unavailable")
}

// checklistLinkFixtureStore is a German fixture learner with both Checklist
// sources seeded and a stated frequency table holding both sets of words.
func checklistLinkFixtureStore(t *testing.T) *fixtures.Store {
	t.Helper()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
	values := map[string]float64{"haus": 4.0, "hund": 3.5}
	for _, lemma := range []string{"tisch", "fenster", "garten", "blume", "brot", "fisch", "katze", "licht", "mond", "wald", "wasser", "stadt"} {
		values[lemma] = 3.5
	}
	store.WithStudyFrequencies(screeningFrequencies(values))
	seedScreeningOccurrences(store)
	return store
}

// TestStudyDetailsPageShowsOneChecklistLinkWithEachOfferedSourcesFigures holds
// the Study details page's one Checklist entry: each offered source's figures,
// in place of the separate Screening and Priming links (ADR 0191 §7, ADR 0194
// §2).
func TestStudyDetailsPageShowsOneChecklistLinkWithEachOfferedSourcesFigures(t *testing.T) {
	t.Parallel()
	store := checklistLinkFixtureStore(t)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	page := getAs(t, h, "/de/study/details", cookies).Body.String()

	assert.Equal(t, 1, strings.Count(page, `class="study-overview__checklist"`), "one Checklist link")
	assert.Contains(t, page, `href="/de/study/checklist"`)
	assert.Contains(t, page, `>Checklist<span class="metadata">`)
	assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
	assert.Contains(t, page, "12 coming up")
	assert.Contains(t, page, `<em lang="de">Der lange Weg nach Hause</em>`)
	assert.Contains(t, page, `id="study-checklist-link-most-common">2 common words to check · 0 words checked`)
	for _, absent := range []string{
		`id="study-screening-link"`, `id="study-priming-link"`, `id="study-done-priming"`,
		`href="/de/study/screening"`, `href="/de/study/priming"`,
		"Screen words you already know", "Prime for upcoming reading",
	} {
		assert.NotContains(t, page, absent)
	}
}

// TestStudyPageChecklistLinkShowsOnlyOfferedSources holds the link's gates: each
// offered source's figure appears, zero counts are real figures, and no link
// appears when no source is offered (ADR 0191 §1-§2, §7).
func TestStudyPageChecklistLinkShowsOnlyOfferedSources(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		build              func(t *testing.T) *fixtures.Store
		status             domain.StudyStatus
		expectLink         bool
		expectComingUp     bool
		expectMostCommon   bool
		wantMostCommonText string
	}{
		"Acquiring offers both sources": {
			build: checklistLinkFixtureStore, status: domain.StudyStatusAcquiring,
			expectLink: true, expectComingUp: true, expectMostCommon: true,
			wantMostCommonText: `id="study-checklist-link-most-common">2 common words to check · 0 words checked`,
		},
		"Maintaining offers only Coming up": {
			build: checklistLinkFixtureStore, status: domain.StudyStatusMaintaining,
			expectLink: true, expectComingUp: true,
		},
		"Paused offers neither": {
			build: checklistLinkFixtureStore, status: domain.StudyStatusPaused,
		},
		"Acquiring without frequency evidence offers only Coming up": {
			build: func(t *testing.T) *fixtures.Store {
				t.Helper()
				store := fixtures.NewStore()
				require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
				store.WithStudyFrequencies(screeningFrequencies(nil))
				return store
			},
			status:     domain.StudyStatusAcquiring,
			expectLink: true, expectComingUp: true,
		},
		"Acquiring with frequency evidence and no words offers zero figures": {
			build: func(t *testing.T) *fixtures.Store {
				t.Helper()
				store := fixtures.NewStore()
				require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
				values := map[string]float64{}
				for _, lemma := range []string{"tisch", "fenster", "garten", "blume", "brot", "fisch", "katze", "licht", "mond", "wald", "wasser", "stadt"} {
					values[lemma] = 3.5
				}
				store.WithStudyFrequencies(screeningFrequencies(values))
				return store
			},
			status:         domain.StudyStatusAcquiring,
			expectLink:     true,
			expectComingUp: true, expectMostCommon: true,
			wantMostCommonText: `id="study-checklist-link-most-common">0 common words to check · 0 words checked`,
		},
		"no source Book still shows a zero Coming-up figure": {
			build: func(t *testing.T) *fixtures.Store {
				t.Helper()
				store := fixtures.NewStore()
				store.WithStudyFrequencies(screeningFrequencies(nil))
				return store
			},
			status:     domain.StudyStatusAcquiring,
			expectLink: true, expectComingUp: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := tc.build(t)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
			page := getAs(t, h, "/de/study/details", cookies).Body.String()

			if !tc.expectLink {
				assert.NotContains(t, page, `class="study-overview__checklist"`)
				assert.NotContains(t, page, `href="/de/study/checklist"`)
				return
			}
			require.Contains(t, page, `class="study-overview__checklist"`)
			if tc.expectComingUp {
				assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
			} else {
				assert.NotContains(t, page, `id="study-checklist-link-coming-up"`)
			}
			if tc.expectMostCommon {
				assert.Contains(t, page, `id="study-checklist-link-most-common"`)
				if tc.wantMostCommonText != "" {
					assert.Contains(t, page, tc.wantMostCommonText)
				}
			} else {
				assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
			}
		})
	}
}

// TestStudyChecklistLinkDegradesOnFailedFigureReads holds that a failed figure
// read leaves Today standing with no false zero: the failed figure is omitted,
// and another source's figure still shows.
func TestStudyChecklistLinkDegradesOnFailedFigureReads(t *testing.T) {
	t.Parallel()
	t.Run("Most common candidate read fails", func(t *testing.T) {
		t.Parallel()
		store := checklistLinkFixtureStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = screeningReadFailure{StudyStore: services.Store.Study}
		})
		page := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		assert.Contains(t, body, `id="study-checklist-link-coming-up"`, "Coming up still shows")
		assert.NotContains(t, body, `id="study-checklist-link-most-common"`, "no false zero for Most common")
	})
	t.Run("Most common checked count read fails", func(t *testing.T) {
		t.Parallel()
		store := checklistLinkFixtureStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = screeningCountFailure{StudyStore: services.Store.Study}
		})
		page := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.Contains(t, page.Body.String(), `id="study-checklist-link-coming-up"`)
		assert.NotContains(t, page.Body.String(), `id="study-checklist-link-most-common"`)
	})
	t.Run("Coming up signals read fails", func(t *testing.T) {
		t.Parallel()
		store := checklistLinkFixtureStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = checklistSignalsFailure{StudyStore: services.Store.Study}
		})
		page := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		assert.Contains(t, body, `id="study-checklist-link-most-common"`, "Most common still shows")
		assert.NotContains(t, body, `id="study-checklist-link-coming-up"`, "no false zero for Coming up")
	})
	t.Run("every figure fails", func(t *testing.T) {
		t.Parallel()
		store := checklistLinkFixtureStore(t)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = checklistEntryFailure{StudyStore: services.Store.Study}
		})
		page := getAs(t, h, "/de/study/details", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		assert.NotContains(t, page.Body.String(), `class="study-overview__checklist"`, "no figures leaves no link")
	})
}

// TestStudyChecklistLinkForASourceEvidenceLanguageWithFrequencyEvidence holds
// the one-source case where only Most common is offered. The synthetic
// frequency table exercises the Most-common-only loader branch; in production
// Latin has no table, where the integration test covers the absent link
// (ADR 0191 §2, §7).
func TestStudyChecklistLinkForASourceEvidenceLanguageWithFrequencyEvidence(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"dico": 4.0}))
	h := &Handler{services: Services{
		Store:          StoreDependencies{Study: store},
		StudyAvailable: func(string) bool { return true },
		Clock:          time.Now,
	}}
	checklist := h.studyChecklistLink(t.Context(), fixtures.OwnerID, "la", domain.StudyStatusAcquiring)

	require.NotNil(t, checklist)
	require.NotNil(t, checklist.MostCommon)
	assert.Zero(t, checklist.MostCommon.Waiting)
	assert.Zero(t, checklist.MostCommon.Checked)
	assert.Nil(t, checklist.ComingUp, "Coming up is never offered to a source-evidence language")
}

// TestStudyChecklistComingUpLinkReadFailures covers the link loader's own
// progress and signal read errors.
func TestStudyChecklistComingUpLinkReadFailures(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"progress": func(store StudyStore) StudyStore { return screeningProgressFailure{StudyStore: store} },
		"signals":  func(store StudyStore) StudyStore { return checklistSignalsFailure{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := wrap(fixtures.NewStore())
			h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
			_, err := h.loadStudyChecklistComingUpLinkWithReservations(t.Context(), fixtures.OwnerID, "de", h.activePlannedNewWords)
			require.Error(t, err)
		})
	}
}

func TestStudyChecklistLandingShowsMostCommonCountsAndComingUpLink(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5})

	response := getAs(t, h, "/de/study/checklist", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-most-common"`)
	assert.Contains(t, page, `id="study-checklist-most-common-heading">Most common`)
	assert.Contains(t, page, `id="study-checklist-most-common-waiting">2 words waiting`)
	assert.Contains(t, page, `id="study-checklist-most-common-checked">0 words checked`)
	assert.Contains(t, page, `id="study-checklist-most-common-start"`)
	assert.Contains(t, page, `href="/de/study/checklist/most-common"`)
	assert.Contains(t, page, `id="study-checklist-coming-up-heading">Coming up`)
	assert.Contains(t, page, `id="study-checklist-coming-up-empty"`, "no source Book says so")
	assert.NotContains(t, page, `id="study-checklist-coming-up-start"`, "no source Book offers no start")
}

func TestStudyChecklistLandingShowsHowManyMostCommonWordsAreChecked(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)
	page := getAs(t, h, "/de/study/checklist/most-common", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 3)

	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values[:2],
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))

	landing := getAs(t, h, "/de/study/checklist", cookies)
	require.Equal(t, http.StatusOK, landing.Code)
	body := landing.Body.String()
	assert.Contains(t, body, `id="study-checklist-most-common-waiting">1 word waiting`)
	assert.Contains(t, body, `id="study-checklist-most-common-checked">2 words checked`)

	next := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
	assert.Contains(t, next, `id="study-checklist-words"`)
	assert.Contains(t, next, `>der Tisch<`, "the word that did not confirm stays on the next page")

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2)
}

func TestStudyChecklistLandingMostCommonWithNoWordsSaysSoAndOffersNoStart(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"tisch": 5.0})

	response := getAs(t, h, "/de/study/checklist", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-most-common-empty">No common words are waiting to check.`)
	assert.Contains(t, page, `id="study-checklist-most-common-checked">0 words checked`)
	assert.NotContains(t, page, `id="study-checklist-most-common-start"`)
	assert.NotContains(t, page, `href="/de/study/checklist/most-common"`)

	direct := getAs(t, h, "/de/study/checklist/most-common", cookies)
	require.Equal(t, http.StatusOK, direct.Code)
	assert.Contains(t, direct.Body.String(), "No words left to check")
	assert.NotContains(t, direct.Body.String(), `id="study-checklist-words"`)
}

func TestStudyChecklistLandingGoesBackToStudyWhenNoSourceIsOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status      domain.StudyStatus
		frequencies map[string]float64
		unavailable bool
	}{
		"Paused":            {status: domain.StudyStatusPaused, frequencies: map[string]float64{"haus": 4.0}},
		"Study unavailable": {status: domain.StudyStatusAcquiring, frequencies: map[string]float64{"haus": 4.0}, unavailable: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(tc.frequencies))
			seedScreeningOccurrences(store)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
				if tc.unavailable {
					services.StudyAvailable = func(string) bool { return false }
				}
			})

			response := getAs(t, h, "/de/study/checklist", cookies)

			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))
		})
	}
}

func TestStudyChecklistUnprefixedAddressesRedirectToTheLastLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(string) bool { return true }
	})
	for path, want := range map[string]string{
		"/study/checklist":             "/de/study/checklist",
		"/study/checklist/most-common": "/de/study/checklist/most-common",
	} {
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, want, response.Header().Get("Location"))
	}
}

func TestStudyChecklistLandingShowsComingUpOnlyWhenMostCommonIsNotOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status      domain.StudyStatus
		frequencies map[string]float64
	}{
		"Maintaining language": {status: domain.StudyStatusMaintaining, frequencies: map[string]float64{"haus": 4.0}},
		"no frequency data":    {status: domain.StudyStatusAcquiring},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(tc.frequencies))
			seedScreeningOccurrences(store)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

			response := getAs(t, h, "/de/study/checklist", cookies)

			require.Equal(t, http.StatusOK, response.Code)
			page := response.Body.String()
			assert.Contains(t, page, `id="study-checklist-coming-up-heading">Coming up`)
			assert.NotContains(t, page, `id="study-checklist-most-common"`)
		})
	}
}

func TestStudyChecklistMostCommonGoesToTheLandingOrStudyWhenNotOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status      domain.StudyStatus
		frequencies map[string]float64
		unavailable bool
		want        string
	}{
		"Maintaining offers only Coming up": {
			status: domain.StudyStatusMaintaining, frequencies: map[string]float64{"haus": 4.0},
			want: "/de/study/checklist",
		},
		"Acquiring without frequency data offers only Coming up": {
			status: domain.StudyStatusAcquiring,
			want:   "/de/study/checklist",
		},
		"Paused offers no source": {
			status: domain.StudyStatusPaused, frequencies: map[string]float64{"haus": 4.0},
			want: "/de/study",
		},
		"Study unavailable offers no source": {
			status: domain.StudyStatusAcquiring, frequencies: map[string]float64{"haus": 4.0}, unavailable: true,
			want: "/de/study",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(tc.frequencies))
			seedScreeningOccurrences(store)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
				if tc.unavailable {
					services.StudyAvailable = func(string) bool { return false }
				}
			})

			response := getAs(t, h, "/de/study/checklist/most-common", cookies)

			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, tc.want, response.Header().Get("Location"))
		})
	}
}

func TestStudyChecklistMostCommonPageShowsTheWordsWaitingInFrequencyOrder(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5, "tisch": 3.0})

	response := getAs(t, h, "/de/study/checklist/most-common", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	require.Contains(t, page, `id="study-checklist-words"`)
	assert.Contains(t, page, `id="study-checklist-heading">Most common`)
	assert.Contains(t, page, `id="study-checklist-count">2 words.`)
	assert.Contains(t, page, `id="study-checklist-note"`)
	assert.Contains(t, page, `id="study-checklist-confirm"`)
	assert.Contains(t, page, `action="/study/checklist/most-common/confirm"`)
	// The German noun carries its article; the word with no dictionary entry
	// stays as written. Both show their part of speech.
	assert.Contains(t, page, `>das Haus<`)
	assert.Contains(t, page, `>Hund<`)
	assert.Regexp(t, `study-checklist__headword" lang="de">das Haus</span>\s*<span class="study-checklist__pos">Noun</span>`, page)
	assert.Less(t, strings.Index(page, "das Haus"), strings.Index(page, "Hund"),
		"the most common word leads")

	for _, absent := range []string{"study-card__sentence", "study-card__gloss", "study-card__translation", "Meaning"} {
		assert.NotContains(t, page, absent, "a Checklist word carries no %q", absent)
	}
}

func TestStudyChecklistMostCommonPageRendersTheNotYetAndDiscardControls(t *testing.T) {
	t.Parallel()
	h, cookies := screeningFixtureSession(t, map[string]float64{"haus": 4.0, "hund": 3.5})

	response := getAs(t, h, "/de/study/checklist/most-common", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-hint"`, "the page says Already known is the default")
	assert.Equal(t, 2, strings.Count(page, `class="study-checklist__answer-input" type="checkbox" name="not_yet"`),
		"every word has its own answer control")
	assert.NotRegexp(t, `name="not_yet" value="[^"]*" checked`, page, "every word starts Already known")
	assert.Equal(t, 2, strings.Count(page, `>Not yet<`), "each control names the answer it gives")
	assert.Equal(t, 2, strings.Count(page, `class="study-checklist__discard-input" type="checkbox" name="discard"`),
		"every word offers its own Discard answer")
	assert.NotRegexp(t, `name="discard" value="[^"]*" checked`, page, "no word starts Discarded")
	assert.ElementsMatch(t, screeningFormWords(t, page), screeningFormDiscards(t, page),
		"a Discard answer names its own word")
	assert.Equal(t, 2, strings.Count(page, `>Discard<span class="sr-only">`), "each Discard control names the word")
}

func TestStudyChecklistMostCommonPageIsTheEmptyStateWithoutEligibleWords(t *testing.T) {
	t.Parallel()
	// The table has data but none of the words the learner has met: both are
	// below the floor, so the page has nothing to check.
	h, cookies := screeningFixtureSession(t, map[string]float64{"tisch": 5.0})

	response := getAs(t, h, "/de/study/checklist/most-common", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, "No words left to check")
	assert.NotContains(t, page, `id="study-checklist-words"`)
}

func TestStudyChecklistMostCommonPageShowsAtMostOnePage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	values := make(map[string]float64, domain.ScreeningPageSize+1)
	for i := 0; i <= domain.ScreeningPageSize; i++ {
		lemma := fmt.Sprintf("wort%02d", i)
		values[lemma] = 4.0 + float64(i)/1000
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(i * 10), EndOffset: int64(i*10 + 5),
			SentenceOrdinal: int64(i + 1), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + ".",
		})
	}
	store.WithStudyFrequencies(screeningFrequencies(values))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/de/study/checklist/most-common", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Equal(t, domain.ScreeningPageSize, strings.Count(page, `class="study-checklist__word"`))
	assert.Contains(t, page, `id="study-checklist-count">Showing 40 of 41 words.`)
}

func TestStudyChecklistMostCommonPageShowsTheBareHeadwordWhenTheDictionaryFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = failingDictionary{}
	})

	response := getAs(t, h, "/de/study/checklist/most-common", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `lang="de">Haus<`, "a failed lookup leaves the bare headword")
	assert.NotContains(t, page, `>das Haus<`)
}

func TestStudyChecklistMostCommonPageLeavesOutAWordHeldOrWithdrawn(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"held by a Wrong-word report": func(store StudyStore) StudyStore { return screeningHeldStore{StudyStore: store} },
		"withdrawn from study":        func(store StudyStore) StudyStore { return screeningWithdrawnStore{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies := screeningStoreWith(t, wrap)
			page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
			assert.Contains(t, page, `>das Haus<`)
			assert.NotContains(t, page, `>Hund<`)
			assert.Contains(t, page, `id="study-checklist-count">1 word.`)
		})
	}
}

func TestStudyChecklistMostCommonPageLeavesOutAWordBelowTheFloorOrNeverMet(t *testing.T) {
	t.Parallel()
	t.Run("below the floor", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0}))
		seedScreeningOccurrences(store)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
		assert.Contains(t, page, `>Haus<`, "the word above the floor stays")
		assert.NotContains(t, page, `>Hund<`, "a word with no frequency evidence is below the floor")
	})
	t.Run("never met in Read text", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: 10, EndOffset: 14,
			SentenceOrdinal: 2, TokenOrdinal: 1, Surface: "haus", RawLemma: "haus",
			CanonicalLemma: "haus", UPOS: "NOUN", SentenceText: "Hier steht haus.",
		})
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
		assert.Contains(t, page, `>Haus<`)
		assert.NotContains(t, page, `>Hund<`, "a word with no occurrence is not met in Read text")
	})
}

func TestStudyChecklistTextHelpers(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "1 word.", checklistWordsText(1, 1))
	assert.Equal(t, "2 words.", checklistWordsText(2, 2))
	assert.Equal(t, "Showing 40 of 41 words.", checklistWordsText(40, 41))
	assert.Equal(t, "1 word waiting", checklistWaitingText(1))
	assert.Equal(t, "2 words waiting", checklistWaitingText(2))
	assert.Equal(t, "1 word checked", checklistCheckedText(1))
	assert.Equal(t, "0 words checked", checklistCheckedText(0))
	assert.Equal(t, "2 words checked", checklistCheckedText(2))
	assert.Equal(t, "1 word was no longer available and was left untouched.", checklistSkippedText(1))
	assert.Equal(t, "2 words were no longer available and were left untouched.", checklistSkippedText(2))
	assert.Equal(t, "0 coming up", checklistComingUpLinkText(0))
	assert.Equal(t, "1 coming up", checklistComingUpLinkText(1))
	assert.Equal(t, "12 coming up", checklistComingUpLinkText(12))
	assert.Equal(t, "1,240 coming up", checklistComingUpLinkText(1240))
	assert.Equal(t, "1 common word to check", checklistCommonWordsToCheckText(1))
	assert.Equal(t, "0 common words to check", checklistCommonWordsToCheckText(0))
	assert.Equal(t, "2 common words to check", checklistCommonWordsToCheckText(2))
	assert.Equal(t, "1,240 common words to check", checklistCommonWordsToCheckText(1240))
	assert.Equal(t, "2 common words to check · 0 words checked", checklistMostCommonLinkText(2, 0))
	assert.Equal(t, "1 common word to check · 1 word checked", checklistMostCommonLinkText(1, 1))
	assert.Equal(t, "1,240 common words to check · 1,001 words checked", checklistMostCommonLinkText(1240, 1001))

	primer := newPrimerTestHandler(nil)
	word := primer.studyScreeningWordView(t.Context(), "de", domain.WordItem("de", "haus", "", ""))
	assert.Equal(t, "haus", word.Headword, "a word with no part of speech has no capitalised noun form")
	assert.Empty(t, word.PartOfSpeech, "a word with no part of speech shows none")
	checklistWord := checklistWordView(word)
	assert.Equal(t, screeningWordValue(word.Identity), checklistWord.Key)
	assert.Equal(t, "haus", checklistWord.Headword)
}

func TestStudyChecklistPagesFailWhenTheirReadsFail(t *testing.T) {
	t.Parallel()
	t.Run("candidate read", func(t *testing.T) {
		t.Parallel()
		base := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
		seedScreeningOccurrences(base)
		h, cookies, _, _ := fixtureSessionWithStore(t, base, func(services *Services) {
			services.Store.Study = screeningReadFailure{StudyStore: services.Store.Study}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist", cookies).Code)
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/most-common", cookies).Code)
	})
	t.Run("checked count read", func(t *testing.T) {
		t.Parallel()
		h, cookies := screeningStoreWith(t, func(store StudyStore) StudyStore { return screeningCountFailure{StudyStore: store} })
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist", cookies).Code)
		assert.Equal(t, http.StatusOK, getAs(t, h, "/de/study/checklist/most-common", cookies).Code,
			"the most-common page does not read the checked count")
	})
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"progress": func(store StudyStore) StudyStore { return screeningProgressFailure{StudyStore: store} },
		"reports":  func(store StudyStore) StudyStore { return screeningReportsFailure{StudyStore: store} },
		"statuses": func(store StudyStore) StudyStore { return screeningStatusFailure{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies := screeningStoreWith(t, wrap)
			assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/most-common", cookies).Code)
			assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist", cookies).Code)
		})
	}
}

func TestStudyChecklistPageRendersItsSharedSessionAndEmptyNote(t *testing.T) {
	t.Parallel()
	var page strings.Builder
	view := studyChecklistPageView{
		Language: "de", Title: "Checklist", Description: "Checklist page",
		Heading: "Coming up", Action: "/study/checklist/coming-up/confirm", Session: "session-1",
		Total: 1, EmptyTitle: "No words left to check", EmptyBody: "Read more.",
		Words: []studyChecklistWordView{{
			Key: "card-1", Headword: "das Haus", PartOfSpeech: "Noun",
			DiscardHeadword: "Haus", DiscardPartOfSpeech: "noun",
		}},
	}
	require.NoError(t, StudyChecklistPage(domain.User{ID: "owner", Username: "learner"}, "csrf", view).Render(t.Context(), &page))
	html := page.String()
	assert.Contains(t, html, `name="session" value="session-1"`)
	assert.Contains(t, html, `action="/study/checklist/coming-up/confirm"`)
	assert.NotContains(t, html, `id="study-checklist-note"`)
	assert.Contains(t, html, `value="card-1"`)
}

func TestStudyChecklistMostCommonConfirmRejectsAWordThePageCouldNotWrite(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := screeningConfirmSession(t)

	haus := screeningWordValue(domain.WordItem("de", "haus", "NOUN", ""))
	notJSON := base64.RawURLEncoding.EncodeToString([]byte("x"))
	missingFields := base64.RawURLEncoding.EncodeToString([]byte("{}"))
	tooMany := make([]string, 0, domain.ScreeningPageSize+1)
	for i := 0; i <= domain.ScreeningPageSize; i++ {
		tooMany = append(tooMany, screeningWordValue(domain.WordItem("de", fmt.Sprintf("wort%02d", i), "NOUN", "")))
	}
	for name, tc := range map[string]struct {
		values url.Values
		want   int
	}{
		"no word":          {values: url.Values{"csrf_token": {csrf}, "language": {"de"}}, want: http.StatusBadRequest},
		"not base64":       {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {"!"}}, want: http.StatusBadRequest},
		"not a word form":  {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {notJSON}}, want: http.StatusBadRequest},
		"missing fields":   {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {missingFields}}, want: http.StatusBadRequest},
		"repeated word":    {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus, haus}}, want: http.StatusBadRequest},
		"more than a page": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": tooMany}, want: http.StatusBadRequest},
		"Not yet for a word not on the page": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
			"not_yet": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))},
		}, want: http.StatusBadRequest},
		"repeated Not yet": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "word": {haus, screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))},
			"not_yet": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", "")), screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))},
		}, want: http.StatusBadRequest},
		"malformed Not yet": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus}, "not_yet": {"!"}}, want: http.StatusBadRequest},
		"Discard for a word not on the page": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
			"discard": {screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))},
		}, want: http.StatusBadRequest},
		"malformed Discard": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {haus}, "discard": {"!"}}, want: http.StatusBadRequest},
		"missing CSRF":      {values: url.Values{"language": {"de"}, "word": {haus}}, want: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", tc.values, cookies)
			assert.Equal(t, tc.want, response.Code)
		})
	}
}

func TestStudyChecklistMostCommonConfirmLeavesStaleWordsUntouchedAndSaysSo(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
	values := screeningFormWords(t, page)
	stale := screeningWordValue(domain.WordItem("de", "wiese", "NOUN", ""))
	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": append(values[:1], stale),
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "skipped=1")

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "the stale word is left untouched")
	assert.NotEqual(t, "wiese", progress[0].CanonicalLemma)

	next := getAs(t, h, "/de/study/checklist/most-common?skipped=1", cookies).Body.String()
	assert.Contains(t, next, `id="study-checklist-skipped"`)
	assert.Contains(t, next, "1 word was no longer available and was left untouched.")
}

func TestStudyChecklistMostCommonConfirmAnswersAWordNotYet(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/checklist/most-common", cookies)
	require.Equal(t, http.StatusOK, page.Code)
	hund := screeningWordValue(domain.WordItem("de", "hund", "NOUN", ""))

	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": {hund}, "not_yet": {hund},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "Not yet claims nothing: no Study progress")
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "Not yet is not an Already-known answer")

	next := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
	assert.NotContains(t, next, `>Hund<`, "a word answered Not yet never returns to the Checklist source")
	assert.Contains(t, next, `>das Haus<`, "the rest of the page still waits")
	assert.Contains(t, next, `>der Tisch<`)
}

func TestStudyChecklistMostCommonConfirmDiscardsAWordAndAnswersTheRestAlreadyKnown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, clock := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
	values, discards := screeningFormWords(t, page), screeningFormDiscards(t, page)
	require.Len(t, values, 3)
	require.Len(t, discards, 3)

	// Hund is the second word in the stated order; its Discard answer is the
	// second value.
	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values, "discard": {discards[1]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?finished=checklist&language=de", response.Header().Get("Location"),
		"the last page lands on the overview with the completion message")
	overview := getAs(t, h, response.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	assert.Contains(t, overview.Body.String(), `id="study-completion-notice"`)
	assert.Contains(t, overview.Body.String(), "German: checklist complete.")

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 2, "two words answer Already known")
	for _, word := range progress {
		assert.NotEqual(t, "hund", word.CanonicalLemma, "the discarded word claims no progress")
		assert.True(t, word.Screened)
		assert.True(t, domain.IsStudyMature(word))
		assert.True(t, domain.NextStudyDayStart(clock.Now()).Equal(word.Memory.Due))
	}
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, events, 2)

	discarded, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discarded, 1)
	assert.Equal(t, domain.WordItem("de", "hund", "NOUN", ""), discarded[0].StudyItem)
	assert.False(t, discarded[0].RemovedProgress(), "a Checklist word has no Study progress to remove")

	// The discarded word leaves the source with the two it was confirmed with.
	opened := getAs(t, h, "/de/study/checklist/most-common", cookies)
	require.Equal(t, http.StatusOK, opened.Code, "opening the empty page is not itself a completion")
	assert.Contains(t, opened.Body.String(), "No words left to check")
}

func TestStudyChecklistMostCommonConfirmSkipsAStaleDiscard(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String()
	values, discards := screeningFormWords(t, page), screeningFormDiscards(t, page)
	require.Len(t, discards, 3)
	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": values, "discard": {discards[1]}}
	first := readingTestRequest(t, h, "/study/checklist/most-common/confirm", form, cookies)
	require.Equal(t, http.StatusSeeOther, first.Code)

	// The same answered page posted again skips every word, including the
	// discard that already stands, rather than failing, and the page still
	// leaves nothing waiting.
	again := readingTestRequest(t, h, "/study/checklist/most-common/confirm", form, cookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Equal(t, "/study?finished=checklist&language=de", again.Header().Get("Location"))
	discarded, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discarded, 1, "a repeat keeps the standing discard")
}

func TestStudyChecklistMostCommonConfirmTreatsAnAbsentAnswerAsAlreadyKnown(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store, _ := screeningConfirmSession(t)

	page := getAs(t, h, "/de/study/checklist/most-common", cookies)
	values := screeningFormWords(t, page.Body.String())
	require.NotEmpty(t, values)
	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values[:1],
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)

	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "a word with no answer posted is Already known")
	assert.True(t, progress[0].Screened)
}

func TestStudyChecklistMostCommonConfirmWhenNoLongerOfferedRecordsNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status domain.StudyStatus
		want   string
	}{
		"Maintaining goes to the landing": {status: domain.StudyStatusMaintaining, want: "/de/study/checklist"},
		"Paused goes to Study":            {status: domain.StudyStatusPaused, want: "/de/study"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies, csrf, store, _ := screeningConfirmSession(t)
			values := screeningFormWords(t, getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String())
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))

			response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
				"csrf_token": {csrf}, "language": {"de"}, "word": values,
			}, cookies)

			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, tc.want, response.Header().Get("Location"))
			progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, progress)
			events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			assert.Empty(t, events)
		})
	}
}

func TestStudyChecklistMostCommonConfirmFailsWhenTheWriteFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = screeningWriteFailure{StudyStore: services.Store.Study}
	})
	values := screeningFormWords(t, getAs(t, h, "/de/study/checklist/most-common", cookies).Body.String())

	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values,
	}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

func TestStudyChecklistMostCommonConfirmFailsWhenTheStatusReadFails(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store.WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0}))
		seedScreeningOccurrences(store)
		services.Store.Study = screeningStatusFailure{StudyStore: services.Store.Study}
	})
	haus := screeningWordValue(domain.WordItem("de", "haus", "NOUN", ""))

	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": {haus},
	}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// screeningCandidateReadFailure delegates Study reads until fail is set, then
// fails the remaining-candidate read the Most-common confirmation makes.
type screeningCandidateReadFailure struct {
	StudyStore
	fail bool
}

func (s *screeningCandidateReadFailure) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	if s.fail {
		return nil, errors.New("screening candidates unavailable")
	}
	return s.StudyStore.ListStudyScreeningCandidates(ctx, owner, language)
}

// TestStudyChecklistMostCommonConfirmFailsWhenRemainingCandidatesCannotBeRead
// holds that a failed post-write candidate read fails the confirmation rather
// than claiming the session ended on the overview.
func TestStudyChecklistMostCommonConfirmFailsWhenRemainingCandidatesCannotBeRead(t *testing.T) {
	t.Parallel()
	failure := &screeningCandidateReadFailure{}
	var base *fixtures.Store
	h, cookies, csrf, _, _ := studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		base = store
		store.WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
		seedScreeningOccurrences(store)
		failure.StudyStore = store
		services.Store.Study = failure
		services.Dictionary = fixtures.Dictionary{}
	})
	page := getAs(t, h, "/de/study/checklist/most-common", cookies)
	values := screeningFormWords(t, page.Body.String())
	require.Len(t, values, 2)
	failure.fail = true

	response := readingTestRequest(t, h, "/study/checklist/most-common/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "word": values,
	}, cookies)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
	progress, err := base.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, progress, 2, "the confirmed page was recorded before the read failed")
}
