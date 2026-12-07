//go:build integration

package webapp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signalsSpyStudyStore counts reads of the language-wide reading signals.
type signalsSpyStudyStore struct {
	StudyStore
	signalsReads int
}

func (s *signalsSpyStudyStore) StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error) {
	s.signalsReads++
	return s.StudyStore.StudyReadingSignals(ctx, owner, language)
}

// introducedLemmas are the lemmas the learner has taken, sorted.
func (s *studyHarness) introducedLemmas() []string {
	s.t.Helper()
	var lemmas []string
	for _, word := range s.progress() {
		lemmas = append(lemmas, word.CanonicalLemma)
	}
	slices.Sort(lemmas)
	return lemmas
}

// seedCurrentReadingPosition makes the Book the one Current reading and
// gives it a progress_sync Reading position anchored at the sentence.
func (s *studyHarness) seedCurrentReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	seedProjectionCurrent(t, s.ctx, s.store, s.owner.ID, book.ID)
	s.anchorReadingPosition(t, book, sentence)
}

// anchorReadingPosition gives the Book a progress_sync Reading position
// anchored at the sentence, without making it the Current reading. It replaces
// the Book's Read text with the sentences before the position, as the old rule
// did, so tests that used the position to bound Read text keep their meaning.
func (s *studyHarness) anchorReadingPosition(t *testing.T, book domain.Book, sentence int64) {
	t.Helper()
	var runID, corpusID, unitID string
	var sentenceStart int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text, cs.unit_id, cs.start_offset
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id
   AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1 AND cai.book_id=$2 AND cs.sentence_ordinal=$3`,
		s.owner.ID, book.ID, sentence).Scan(&runID, &corpusID, &unitID, &sentenceStart))
	s.clearBookReadText(t, book)
	if sentence > 0 && sentenceStart > 0 {
		s.seedBookReadSpan(t, book.ID, runID, corpusID, unitID, 0, sentenceStart)
	}
	device, err := s.store.CreateDevice(s.ctx, s.owner.ID, "Palma", "reading-position-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	digest := fmt.Sprintf("readingposition%032x", time.Now().UnixNano())
	var report int64
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.4,now(),$3,$4,'/body/DocFragment[2]/body/p[1]/text()[1].0')
RETURNING id`, s.owner.ID, book.ID, device.ID, digest).Scan(&report))
	_, err = s.store.Pool().Exec(s.ctx, `
INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,unit_offset,sentence_ordinal,precision,resolved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,'exact',now())`, report, s.owner.ID, runID, corpusID, unitID, sentenceStart, sentence)
	require.NoError(t, err)
}

// nextBatch is the New-word batch Today would offer now, in stream order.
func (s *studyHarness) nextBatch(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	progress, err := s.h.unintroducedAboveStudyFrequencyFloor(ctx, s.owner.ID, "de", s.progress())
	require.NoError(t, err)
	request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/de/study", nil)
	batch, err := s.h.nextStudyBatch(request, s.owner.ID, "de", progress, s.clock.Now())
	require.NoError(t, err)
	lemmas := make([]string, len(batch))
	for i, item := range batch {
		lemmas[i] = item.CanonicalLemma
	}
	return lemmas
}

// libraryLemmas are ten common German nouns above the Study frequency floor
// (ADR 0160), all with the same library count, so their stream order is
// alphabetical.
var libraryLemmas = []string{"baum", "berg", "blume", "brot", "dorf", "fisch", "frau", "garten", "herz", "jahr"}

func libraryWords() []testutil.CorpusWord {
	words := make([]testutil.CorpusWord, 0, len(libraryLemmas))
	for _, lemma := range libraryLemmas {
		words = append(words, testutil.CorpusWord{Lemma: lemma, UPOS: "NOUN", Occurrences: 100})
	}
	return words
}

// The Current reading's upcoming words lead the batch before the library's far
// more frequent words, and the introduction card says why (spec #3261).
func TestTheCurrentReadingOrdersNewWordsAndExplainsTheIntroduction(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor(append([]string{"alt", "anfang", "beginn", "einmal", "affe"}, libraryLemmas...)...),
	}))
	reading := s.seedBook("reading",
		// Read past: their frequency would lead today's order.
		testutil.CorpusWord{Lemma: "alt", UPOS: "NOUN", Occurrences: 10},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "beginn", UPOS: "NOUN", Occurrences: 2},
		testutil.CorpusWord{Lemma: "einmal", UPOS: "NOUN", Occurrences: 1},
	)
	// The current reading's upcoming words cannot be introduced from its unread
	// part (spec #3261), so the Library gives them a sentence already read.
	s.seedBook("library", append(libraryWords(),
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "beginn", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "einmal", UPOS: "NOUN", Occurrences: 1})...)
	s.seedCurrentReadingPosition(t, reading, 10) // after the ten read "alt" sentences

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, append([]string{"anfang", "beginn"}, libraryLemmas[:8]...), s.nextBatch(t),
		"the upcoming words lead by count, then frequency decides; one upcoming once does not")

	s.page()
	s.take()
	// The card's reason places its one word; it never reads the language-wide
	// signals, which fetch whole pages of upcoming text.
	spy := &signalsSpyStudyStore{StudyStore: s.h.services.Store.Study}
	s.h.services.Store.Study = spy
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	s.h.services.Store.Study = spy.StudyStore
	assert.Zero(t, spy.signalsReads, "an introduction card reads no language-wide reading signals")
	assert.Contains(t, page, "Coming up 3× in", "the introduction card says why the word was offered")
	assert.Contains(t, page, "Study reading", "the reason names the Current reading's Book")
	assert.Contains(t, page, `<em lang="de">Study reading</em>`, "the title carries the Book's language")
	assert.Contains(t, page, "Show answer", "the reason is on the question side")
	assert.Contains(t, page, "(gloss)", "the answer is rendered hidden before Show answer")
	assert.Contains(t, page, `<div class="study-card__back" data-study-answer hidden>`)

	revealed := getAs(t, s.h, "/de/study?answer=1", s.cookies).Body.String()
	assert.Contains(t, revealed, "Coming up 3× in", "the reason stays in the card header when the answer is shown")
}

func TestTheCurrentReadingLeadsWithALookedUpUpcomingWordAndExplainsWhy(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{
		"de": aboveFloor(append([]string{"alt", "anfang", "affe"}, libraryLemmas...)...),
	}))
	reading := s.seedBook("reading",
		// Read past: their frequency would lead today's order.
		testutil.CorpusWord{Lemma: "alt", UPOS: "NOUN", Occurrences: 10},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},
	)
	// The current reading's upcoming words cannot be introduced from its unread
	// part (spec #3261), so the Library gives them a sentence already read.
	s.seedBook("library", append(libraryWords(),
		testutil.CorpusWord{Lemma: "affe", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "anfang", UPOS: "NOUN", Occurrences: 1})...)
	s.seedCurrentReadingPosition(t, reading, 10) // after the ten read "alt" sentences
	s.seedWordLookups(t, reading, "affe", 1)

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	require.NoError(t, s.client.Start(s.ctx))
	testutil.StopOnCleanup(t, "study River client", s.client.Stop)
	testutil.Eventually(t, 60*time.Second, "material to settle", func() (bool, string) { return s.settled() })
	s.clock.Set(berlinTime(t, 25, 9, 0))

	assert.Equal(t, append([]string{"affe", "anfang"}, libraryLemmas[:8]...), s.nextBatch(t),
		"one upcoming occurrence plus one Lookup leads a word upcoming three times")

	s.page()
	s.take()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, "Coming up 1× in", "the reason gives the Current reading count")
	assert.Contains(t, page, "Study reading", "the reason names the Current reading's Book")
	assert.Contains(t, page, `<em lang="de">Study reading</em>`, "the title carries the Book's language")
	assert.Contains(t, page, "· you looked this up 1×", "the reason gives the language-wide Lookup count")
	assert.Contains(t, page, "Show answer", "the reason is on the question side")
}

func TestAFrequencyOrderIntroductionShowsNoReason(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.clock.Set(berlinTime(t, 25, 9, 0))

	s.page()
	s.take()
	page := getAs(t, s.h, "/de/study", s.cookies).Body.String()
	assert.Contains(t, page, "New word")
	assert.NotContains(t, page, "data-study-reason", "a frequency-order word has no reading reason")
}
