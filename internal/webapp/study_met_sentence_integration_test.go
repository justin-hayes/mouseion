//go:build integration

package webapp

import (
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedBookSentence gives the learner an analyzed German Book whose analysis
// holds word once, in sentence.
func (s *studyHarness) seedBookSentence(key string, word testutil.CorpusWord, sentence testutil.SeededSentence) domain.Book {
	s.t.Helper()
	book, source, corpus := seedAnalyzedBookIn(s.t, s.ctx, s.store, "de", s.owner.ID, key, "Study "+key,
		[]domain.LemmaOccurrence{{Language: "de", CanonicalLemma: word.Lemma, UPOS: word.UPOS, OccurrenceCount: 1}})
	var runID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID))
	testutil.SeedCorpusSentence(s.t, s.ctx, s.store.Pool(), s.owner.ID, corpus.ID, "de", runID, domain.EPUBUnitID(0, key), 0, 0, sentence)
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	// Rolled back when an assertion aborts before the commit; a no-op after it.
	testutil.Cleanup(s.t, "transaction", func() error { return txcleanup.Rollback(s.ctx, tx) })
	require.NoError(s.t, persistence.BuildVocabularyBrowseCountsTx(s.ctx, tx, s.owner.ID, book.ID, source.ID, runID, corpus.ID, "de"))
	require.NoError(s.t, tx.Commit(s.ctx))
	return book
}

// orderedStudyLemmas is the language's stream order after the reading facts are
// read the way planning reads them.
func (s *studyHarness) orderedStudyLemmas() []string {
	s.t.Helper()
	stream, err := s.store.GetStudyStream(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	ordered := stream.Ordered(nil)
	lemmas := make([]string, 0, len(ordered))
	for _, candidate := range ordered {
		lemmas = append(lemmas, candidate.CanonicalLemma)
	}
	return lemmas
}

// A gate-passing sentence the learner met while reading is introduced ahead of
// a better-scoring sentence they have not met (#3270).
func TestMetSentenceIsChosenOverABetterScoringUnmetOne(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	met := testutil.GatePassingSentence("de", word)
	unmet := testutil.GatePassingSentence("de", word)
	weakenSentence(&met) // still accepted, but it ranks below the unmet sentence
	metBook := s.seedBookSentence("met", word, met)
	betterBook := s.seedBookSentence("better", word, unmet)

	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studymetsentence", metBook, s.clock.Now().Add(-time.Hour))

	assert.Equal(t, strings.TrimSpace(met.Text), s.preparedSentence())
	assert.Equal(t, metBook.ID, s.currentMaterialByLemma("haus").BookID, "the met Book wins, not the better-scoring %s", betterBook.ID)
}

// Among met sentences, the one whose latest Encounter is later wins (#3270).
func TestLatestMetSentenceIsChosenAmongMetSentences(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	earlier := s.seedBookSentence("earlier", word, testutil.GatePassingSentence("de", word))
	later := s.seedBookSentence("later", word, testutil.GatePassingSentence("de", word))

	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studymetearlier", earlier, s.clock.Now().Add(-2*time.Hour))
	s.placeBookReadSpan(device, "studymetlater", later, s.clock.Now().Add(-time.Hour))

	s.preparedSentence()
	assert.Equal(t, later.ID, s.currentMaterialByLemma("haus").BookID, "the later Encounter wins though %s comes first", earlier.ID)
}

// A met sentence that fails the quality gate is not chosen (#3270).
func TestMetSentenceFailingTheGateIsNotChosen(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	word := testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"}
	fragment := testutil.CorpusSentence("de", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Fragment: true})
	gateBook := s.seedBookSentence("gate", word, fragment)
	passBook := s.seedBookSentence("pass", word, testutil.GatePassingSentence("de", word))

	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studymetgate", gateBook, s.clock.Now().Add(-time.Hour))
	stats, err := s.store.IdentityEncounters(s.ctx, s.owner.ID, []domain.LookupIdentity{
		{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"},
	})
	require.NoError(t, err)
	require.Len(t, stats[domain.LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}].OccurrenceLast, 1,
		"the rejected sentence really was met")

	s.preparedSentence()
	assert.Equal(t, passBook.ID, s.currentMaterialByLemma("haus").BookID, "a met sentence the gate rejects is no candidate")
}

// Seeding Read spans, and so Encounters, does not reorder new words (#3270).
func TestSeededEncountersDoNotReorderNewWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 3},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	// The rarest word is the only one met, so an Encounter-driven order would
	// have to move it.
	rare := s.seedBook("rare", testutil.CorpusWord{Lemma: "hund", UPOS: "NOUN", Occurrences: 1})
	before := s.orderedStudyLemmas()
	require.Equal(t, []string{"haus", "buch", "hund"}, before)

	device := s.encounterDevice()
	s.placeBookReadSpan(device, "studyencounterorder", rare, s.clock.Now().Add(-time.Hour))
	assert.Equal(t, before, s.orderedStudyLemmas(), "Encounters never order new words")
}
