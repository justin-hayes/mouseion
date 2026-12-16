package webapp

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var screeningTestNow = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func newScreeningTestHandler(dictionary enrichment.LexicalProvider) *Handler {
	return &Handler{services: Services{
		Store:      StoreDependencies{MyBooks: newWordReasonLibrary},
		Dictionary: dictionary, Clock: func() time.Time { return screeningTestNow },
		StudyAvailable: func(string) bool { return true }, SessionLifetime: time.Hour,
	}}
}

// screeningFrequencies is a small table the tests state, so the order and the
// floor never depend on the real wordfreq data.
func screeningFrequencies(values map[string]float64) domain.StudyFrequencySource {
	table := domain.StudyFrequencyTable(values)
	return func(string) domain.StudyFrequencyTable { return table }
}

// screeningFixtureSession is a learner whose German Book holds occurrences of
// Haus and Hund, with a stated frequency table.
func screeningFixtureSession(t *testing.T, values map[string]float64) (http.Handler, []*http.Cookie) {
	t.Helper()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(values))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
	})
	return h, cookies
}

// seedScreeningOccurrences gives the fixture Book two occurrences of Haus and
// one of Hund, so the learner has met them in Read text.
func seedScreeningOccurrences(store *fixtures.Store) {
	for i, word := range []string{"haus", "haus", "hund"} {
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(40 + 10*i), EndOffset: int64(44 + 10*i),
			SentenceOrdinal: int64(2 + i), TokenOrdinal: 1, Surface: word, RawLemma: word,
			CanonicalLemma: word, UPOS: "NOUN", SentenceText: "Hier steht " + word + " im Satz.",
		})
	}
}

// screeningConfirmSession is a signed-in learner with German Most-common words
// and a stated frequency table, whose clock the test controls.
func screeningConfirmSession(t *testing.T) (http.Handler, []*http.Cookie, string, *fixtures.Store, *testutil.ManualClock) {
	t.Helper()
	return studyFixtureSessionWith(t, func(services *Services) {
		store, ok := services.Store.Study.(*fixtures.Store)
		require.True(t, ok)
		store.WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5, "tisch": 3.0}))
		seedScreeningOccurrences(store)
		store.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: fixtures.OwnerID, BookID: fixtures.BookID, CorpusID: "fixture-corpus", AnalysisRunID: fixtures.ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: 80, EndOffset: 85,
			SentenceOrdinal: 6, TokenOrdinal: 1, Surface: "tisch", RawLemma: "tisch",
			CanonicalLemma: "tisch", UPOS: "NOUN", SentenceText: "Hier steht tisch im Satz.",
		})
		services.Dictionary = fixtures.Dictionary{}
	})
}

var screeningFormWord = regexp.MustCompile(`name="word" value="([^"]+)"`)

// screeningFormWords reads the identities a rendered Screening-style page posts.
func screeningFormWords(t *testing.T, page string) []string {
	t.Helper()
	matches := screeningFormWord.FindAllStringSubmatch(page, -1)
	require.NotEmpty(t, matches, "the page posts its words")
	values := make([]string, 0, len(matches))
	for _, match := range matches {
		values = append(values, match[1])
	}
	return values
}

var screeningFormDiscard = regexp.MustCompile(`name="discard" value="([^"]+)"`)

// screeningFormDiscards reads the identities a rendered Screening-style page's
// Discard answers name.
func screeningFormDiscards(t *testing.T, page string) []string {
	t.Helper()
	matches := screeningFormDiscard.FindAllStringSubmatch(page, -1)
	values := make([]string, 0, len(matches))
	for _, match := range matches {
		values = append(values, match[1])
	}
	return values
}

// screeningReadFailure is a Study store whose Screening read fails.
type screeningReadFailure struct{ StudyStore }

func (screeningReadFailure) ListStudyScreeningCandidates(context.Context, string, string) ([]domain.StudyScreeningCandidate, error) {
	return nil, errors.New("screening unavailable")
}

// screeningProgressFailure is a Study store whose progress read fails.
type screeningProgressFailure struct{ StudyStore }

func (screeningProgressFailure) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return nil, errors.New("progress unavailable")
}

// screeningReportsFailure is a Study store whose open-report read fails.
type screeningReportsFailure struct{ StudyStore }

func (screeningReportsFailure) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, errors.New("reports unavailable")
}

// screeningStatusFailure is a Study store whose status read fails.
type screeningStatusFailure struct{ StudyStore }

func (screeningStatusFailure) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return nil, errors.New("statuses unavailable")
}

// screeningStoreWith is a fixture store with occurrences and one failing read.
func screeningStoreWith(t *testing.T, wrap func(StudyStore) StudyStore) (http.Handler, []*http.Cookie) {
	t.Helper()
	store := fixtures.NewStore().WithStudyFrequencies(screeningFrequencies(map[string]float64{"haus": 4.0, "hund": 3.5}))
	seedScreeningOccurrences(store)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = wrap(services.Store.Study)
	})
	return h, cookies
}

// failingDictionary is a dictionary index whose lookup fails.
type failingDictionary struct{}

func (failingDictionary) Name() string    { return "failing" }
func (failingDictionary) Version() string { return "1" }
func (failingDictionary) Lookup(context.Context, enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	return enrichment.LexicalEntry{}, false, errors.New("dictionary unavailable")
}

// screeningHeldStore holds Hund with an open Wrong-word report.
type screeningHeldStore struct{ StudyStore }

func (screeningHeldStore) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return []domain.StudyReport{{
		StudyItem: domain.WordItem("de", "hund", "NOUN", ""), Kind: domain.StudyReportWrongWord,
	}}, nil
}

// screeningWithdrawnStore reports Hund's only progress as withdrawn.
type screeningWithdrawnStore struct{ StudyStore }

func (screeningWithdrawnStore) ListStudyProgress(context.Context, string, string) ([]domain.StudyProgress, error) {
	return []domain.StudyProgress{{
		StudyItem: domain.WordItem("de", "hund", "NOUN", ""), Withdrawn: true,
	}}, nil
}

// screeningCountFailure is a Study store whose checked-word count fails.
type screeningCountFailure struct{ StudyStore }

func (screeningCountFailure) CountStudyScreenedWords(context.Context, string, string) (int, error) {
	return 0, errors.New("count unavailable")
}

// screeningWriteFailure is a Study store whose page confirmation fails.
type screeningWriteFailure struct{ StudyStore }

func (screeningWriteFailure) RecordStudyScreeningPage(context.Context, string, string, domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	return nil, errors.New("screening unavailable")
}

// TestStudyScreeningWordViewCountsAWordWithoutAPartOfSpeech holds a word with
// no part of speech shows no capitalised noun form.
func TestStudyScreeningWordViewCountsAWordWithoutAPartOfSpeech(t *testing.T) {
	t.Parallel()
	screening := newScreeningTestHandler(nil)

	word := screening.studyScreeningWordView(t.Context(), "de", domain.WordItem("de", "haus", "", ""))
	assert.Equal(t, "haus", word.Headword, "a word with no part of speech has no capitalised noun form")
	assert.Empty(t, word.PartOfSpeech, "a word with no part of speech shows none")
}
