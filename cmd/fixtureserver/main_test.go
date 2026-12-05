package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/deploysecret"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedFluencyWordNamesItsSourceBook(t *testing.T) {
	for _, test := range []struct {
		name   string
		env    string
		source string
	}{
		{name: "a sourced context names the fixture Book", source: fixtures.BookID},
		{name: "the source-less spec seeds no Book", env: "1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("MOUSEION_FIXTURE_STUDY_UNSOURCED", test.env)
			store := fixtures.NewStore()
			seedFluencyWord(store)
			contexts, err := store.ListStudyFluencyContexts(t.Context(), fixtures.OwnerID, "de")
			require.NoError(t, err)
			require.Len(t, contexts, 2)
			for _, context := range contexts {
				assert.Equal(t, test.source, context.BookID)
			}
		})
	}
}

func TestSeedReadingPositionBook(t *testing.T) {
	store := fixtures.NewStore()
	seedReadingPositionBook(store)

	detail, err := store.GetBookDetail(t.Context(), fixtures.OwnerID, "fixture-route-tie-a")
	require.NoError(t, err)
	t.Run("the Book has a progress-sync position from Palma", func(t *testing.T) {
		require.NotNil(t, detail.ReadingPosition)
		require.InDelta(t, 0.35, detail.ReadingPosition.Fraction, 1e-9)
		require.Equal(t, domain.PositionSourceProgressSync, detail.ReadingPosition.Source)
		require.Equal(t, "Palma", detail.ReadingPosition.DeviceName)
	})
	t.Run("the Book has the Document link the position came through", func(t *testing.T) {
		require.Len(t, detail.DocumentLinks, 1)
		require.Equal(t, readingPositionDocument, detail.DocumentLinks[0].Digest)
	})
}

func TestSeedDocumentTabsIfRequested(t *testing.T) {
	t.Run("seeds the two ambiguous documents the tab spec acts on", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "1")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		ambiguous, err := store.ListAmbiguousDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Len(t, ambiguous, 2)
		candidates := make([]int, len(ambiguous))
		for i, document := range ambiguous {
			candidates[i] = len(document.Candidates)
		}
		require.Equal(t, []int{2, 2}, candidates, "both Route tie Books carry each digest")
	})

	t.Run("lists no Unlinked documents", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "1")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		unlinked, err := store.ListUnlinkedDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, unlinked, "ambiguous documents do not list as Unlinked")
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DOCUMENT_TABS", "")
		store := fixtures.NewStore()

		seedDocumentTabsIfRequested(store)

		ambiguous, err := store.ListAmbiguousDocuments(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, ambiguous)
	})
}

func TestFixtureSecretPrefersTheEnvironmentAndOtherwisePassesValidation(t *testing.T) {
	t.Setenv("MOUSEION_SECRET", "")
	require.NoError(t, deploysecret.ValidateSecret(fixtureSecret()))
	t.Setenv("MOUSEION_SECRET", "deployment-secret-0123456789abcdefgh")
	assert.Equal(t, "deployment-secret-0123456789abcdefgh", fixtureSecret())
}

func TestSeedDueReviewsIfRequested(t *testing.T) {
	now := time.Now()
	t.Run("seeds the number of reviews the browser spec asks for", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "3")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Equal(t, 3, due)
	})
	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_STUDY_DUE", "")
		store := fixtures.NewStore()
		seedDueReviewsIfRequested(store)
		due, err := store.CountStudyReviewsDue(context.Background(), fixtures.OwnerID, "de", now)
		require.NoError(t, err)
		assert.Zero(t, due)
	})
}

func TestSeedStudyEvidence(t *testing.T) {
	store := fixtures.NewStore()
	seedStudyEvidence(store)
	facts, err := store.StudyEvidence(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.True(t, facts.HasData())

	tallies := facts.Tallies()
	t.Run("one word of each state keeps the four rows meaningful", func(t *testing.T) {
		assert.Equal(t, domain.StudyEvidenceTally{Encounters: 4, Lookups: 2}, tallies[domain.StudyEvidenceRowNotInStudy])
		assert.Equal(t, domain.StudyEvidenceTally{Encounters: 3, Lookups: 1}, tallies[domain.StudyEvidenceRowInStudy])
	})
	t.Run("the Mature word is split by whether its form was shown", func(t *testing.T) {
		assert.Equal(t, domain.StudyEvidenceTally{Encounters: 4}, tallies[domain.StudyEvidenceRowMatureShown])
		assert.Equal(t, domain.StudyEvidenceTally{Encounters: 1}, tallies[domain.StudyEvidenceRowMatureNotShown])
	})
}

func TestSeedStudyCandidate(t *testing.T) {
	store := fixtures.NewStore()
	seedStudyCandidate(store, "it", "casa", 0)

	candidates, err := store.ListStudyCandidates(t.Context(), fixtures.OwnerID, "it")
	require.NoError(t, err)
	require.Equal(t, []domain.StudyCandidate{{
		StudyItem:   domain.WordItem("it", "casa", "NOUN", ""),
		Occurrences: 10,
	}}, candidates)
}

func TestSeedDeviceCompletion(t *testing.T) {
	t.Run("seeds a Device completion for a To Read Book", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "1")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		require.Equal(t, 1, book.CompletionCount)
		assert.Equal(t, domain.ReadingCompletionDevice, book.LatestCompletionSource)
		assert.Equal(t, "Palma", book.LatestCompletionDeviceName)
		assert.Equal(t, domain.MyBookBucketRead, book.WorkflowBucket())
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_COMPLETION", "")
		store := fixtures.NewStore()

		seedDeviceCompletion(store)

		book, err := store.GetBookDetail(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
		require.NoError(t, err)
		assert.Zero(t, book.CompletionCount)
	})
}

func TestSeedBookReadSpans(t *testing.T) {
	store := fixtures.NewStore()

	seedBookReadSpans(store)

	spans, err := store.BookReadSpans(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
	require.NoError(t, err)
	require.Equal(t, []domain.ReadSpanUnplacedCount{
		{Reason: domain.ReadSpanAnotherFile, Count: 8},
		{Reason: domain.ReadSpanTooCoarse, Count: 4},
	}, spans.Unplaced, "the pending span is not counted")
}

func TestSeedBookReadingShare(t *testing.T) {
	store := fixtures.NewStore()

	seedBookReadingShare(store)

	share, err := store.BookReadingShare(context.Background(), fixtures.OwnerID, fixtures.LemmaFlagBookID)
	require.NoError(t, err)
	require.Len(t, share.Units, 3)

	t.Run("the Book total is the seeded share", func(t *testing.T) {
		require.Equal(t, 58, share.Total)
	})
	t.Run("the units are titled and shared in reading order", func(t *testing.T) {
		require.Equal(t, []string{"Kapitel Eins", "Kapitel Zwei", "Kapitel Drei"}, []string{
			share.Units[0].Title, share.Units[1].Title, share.Units[2].Title,
		})
		require.Equal(t, []int{100, 75, 0}, []int{share.Units[0].Share, share.Units[1].Share, share.Units[2].Share})
	})
	t.Run("a read unit has a last read time and a skipped unit has none", func(t *testing.T) {
		require.False(t, share.Units[0].LastRead.IsZero())
		require.True(t, share.Units[2].LastRead.IsZero())
	})
}

func TestSeedBookEncounters(t *testing.T) {
	store := fixtures.NewStore()

	seedBookEncounters(store)

	page, err := store.ListVocabularyBrowsePage(t.Context(), fixtures.OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: fixtures.BookID, Page: 1})
	require.NoError(t, err)
	met := map[string]int64{}
	for _, row := range page.Rows {
		met[row.CanonicalLemma] = row.EncounterCount
	}
	assert.Equal(t, map[string]int64{"gehen": 0, "haus": 2, "lesen": 5}, met)

	stats, err := store.IdentityEncounters(t.Context(), fixtures.OwnerID, []domain.LookupIdentity{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}})
	require.NoError(t, err)
	stat, ok := stats[domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}]
	require.True(t, ok)
	assert.Equal(t, int64(3), stat.Count)
	assert.Equal(t, 2, stat.BookCount, "the Concordance summary crosses Books")
	assert.NotZero(t, stat.Last, "the Study card can say when the word was last met")

	// The Concordance lemma result carries the summary and the occurrence marker.
	concordance, err := store.ListVocabularyConcordance(t.Context(), fixtures.OwnerID, "de", domain.ConcordanceLookup{Language: "de", Term: "Haus", Page: 1})
	require.NoError(t, err)
	require.Len(t, concordance.EncounterSummaries, 1)
	assert.Equal(t, int64(3), concordance.EncounterSummaries[0].Count)
	assert.Equal(t, int64(2), concordance.EncounterSummaries[0].Lookups)
	var haus domain.ConcordanceResultOccurrence
	for _, occurrence := range concordance.Occurrences {
		if occurrence.EffectiveLemma == "haus" {
			haus = occurrence
			break
		}
	}
	assert.False(t, haus.LastMet.IsZero(), "the met occurrence shows when it was last met")
}

func TestSeedReadSpanDevices(t *testing.T) {
	t.Run("seeds an outdated and a current reading Device", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "1")
		store := fixtures.NewStore()
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(store, devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Len(t, list, 2)
		ids, err := store.DevicesWithoutReadSpans(context.Background(), fixtures.OwnerID, time.Now().Add(-7*24*time.Hour))
		require.NoError(t, err)
		for _, device := range list {
			if device.Username == "fixture-kobo-old-plugin" {
				require.Contains(t, ids, device.ID)
			}
		}
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_READ_SPANS", "")
		devices := fixtures.NewDeviceStore()

		seedReadSpanDevices(fixtures.NewStore(), devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}

func TestFixtureScenarioRoutes(t *testing.T) {
	store := fixtures.NewStore()
	mux := http.NewServeMux()
	handleFixtureScenarios(mux, store)
	post := func(path, body string) int {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		return response.Code
	}
	t.Run("finishing the running analysis publishes it once", func(t *testing.T) {
		require.Equal(t, http.StatusNoContent, post("/fixture/finish-preparation", "book_id=fixture-running"))
		require.Equal(t, http.StatusNotFound, post("/fixture/finish-preparation", "book_id=fixture-running"))
	})
	t.Run("a malformed form is refused", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, post("/fixture/finish-preparation", "%zz"))
		require.Equal(t, http.StatusBadRequest, post("/fixture/vocabulary-browse-scenario", "%zz"))
	})
	t.Run("a browse scenario is selected or refused", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, post("/fixture/vocabulary-browse-scenario", "scenario=no-such-scenario"))
		require.Equal(t, http.StatusNoContent, post("/fixture/vocabulary-browse-scenario", "scenario="))
	})
}

func TestSeedSeenDevices(t *testing.T) {
	t.Run("seeds a winter and a summer Device with fixed last-seen times", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_SEEN", "1")
		devices := fixtures.NewDeviceStore()

		seedSeenDevices(devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		seen := map[string]time.Time{}
		for _, device := range list {
			require.NotNil(t, device.LastSeenAt)
			seen[device.Username] = *device.LastSeenAt
		}
		require.Equal(t, map[string]time.Time{
			"fixture-seen-winter": time.Date(2026, time.January, 15, 18, 30, 0, 0, time.UTC),
			"fixture-seen-summer": time.Date(2026, time.July, 15, 18, 30, 0, 0, time.UTC),
		}, seen)
	})

	t.Run("seeds nothing otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_DEVICE_SEEN", "")
		devices := fixtures.NewDeviceStore()

		seedSeenDevices(devices)

		list, err := devices.ListDevices(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		require.Empty(t, list)
	})
}

func TestRemoveAllBooksIfRequested(t *testing.T) {
	listed := func(store *fixtures.Store) int {
		books, err := store.ListMyBooksWithEvidence(context.Background(), fixtures.OwnerID)
		require.NoError(t, err)
		return len(books)
	}
	t.Run("leaves the learner with no Book when the browser spec asks", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "1")
		store := fixtures.NewStore()
		require.NotZero(t, listed(store))

		removeAllBooksIfRequested(store)

		assert.Zero(t, listed(store))
	})
	t.Run("leaves one To Read Book when asked", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "to-read")
		store := fixtures.NewStore()

		removeAllBooksIfRequested(store)

		assert.Equal(t, 1, listed(store))
	})
	t.Run("keeps the Books otherwise", func(t *testing.T) {
		t.Setenv("MOUSEION_FIXTURE_EMPTY_LEARNER", "")
		store := fixtures.NewStore()
		before := listed(store)

		removeAllBooksIfRequested(store)

		assert.Equal(t, before, listed(store))
	})
}
