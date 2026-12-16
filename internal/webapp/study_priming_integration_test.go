//go:build integration

package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primingBook is the Book the pre-screen test reads: three German nouns, each
// met twice in its upcoming text.
func primingBook() []testutil.CorpusWord {
	return []testutil.CorpusWord{
		{Lemma: "baum", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "blume", UPOS: "NOUN", Occurrences: 2},
		{Lemma: "stern", UPOS: "NOUN", Occurrences: 2},
	}
}

// seedPrimingBook gives the harness a Started Book that is the Current reading
// with its words still unread, and prepares their Primer material.
func (s *studyHarness) seedPrimingBook(t *testing.T) domain.Book {
	t.Helper()
	book := s.seedUnreadyPrimingBook(t, "priming", primingBook()...)
	s.prepare("de")
	return book
}

// seedUnreadyPrimingBook gives the harness a Started Book that is the Current
// reading with its words still unread and no Primer material prepared yet.
func (s *studyHarness) seedUnreadyPrimingBook(t *testing.T, key string, words ...testutil.CorpusWord) domain.Book {
	t.Helper()
	book := s.seedBook(key, words...)
	s.clearBookReadText(t, book)
	s.markStarted(t, book)
	s.seedCurrentReadingPosition(t, book, 0)
	return book
}

// seedHistoricalPreScreen inserts a historical Primer batch and card first
// answered Already known directly, without the retired session APIs.
func (s *studyHarness) seedHistoricalPreScreen(t *testing.T, item domain.StudyItem) {
	t.Helper()
	now := s.clock.Now().UTC()
	var batchID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at)
VALUES ($1, $2, $3::date, 'taken', $4, $4)
RETURNING id::text`, s.owner.ID, item.Language, domain.StudyDay(now), now).Scan(&batchID))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, "position",
                               first_answer, first_answered_at, checked_at)
VALUES ($1, $2, $3, $4, $5, $6, 0, 'already-known', $7, $7)`,
		s.owner.ID, batchID, item.Language, item.CanonicalLemma, string(item.UPOS), item.LexicalDiscriminator, now)
	require.NoError(t, err)
}

// TestStudyPreScreenedWordEntersStudyOnReadText holds the retired Coming-up
// Already-known answer's surviving behavior (ADR 0190 §5, ADR 0191 §4,
// ADR 0196 §4): a historical Primer card first answered Already known claims no
// Study progress or event until the learner meets the word in Read text, then
// enters study Mature with source priming.
func TestStudyPreScreenedWordEntersStudyOnReadText(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), primer: true})
	book := s.seedPrimingBook(t)
	word := domain.WordItem("de", "baum", "NOUN", "")
	s.seedHistoricalPreScreen(t, word)

	assert.Empty(t, s.progress(), "the pre-screen claims no Study progress yet")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)

	// Meeting the word in Read text enters it into study as Already known with
	// source priming.
	s.readWholeBook(t, book)
	s.prepare("de")
	progress := s.progress()
	var entered *domain.StudyProgress
	for i := range progress {
		if progress[i].StudyItem == word {
			entered = &progress[i]
		}
	}
	require.NotNil(t, entered, "the pre-screened word enters study once met in Read text")
	assert.True(t, domain.IsStudyMature(*entered))
	assert.Equal(t, word.CanonicalLemma, entered.LearnedMeaning)
	events, err = s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, word, events[0].StudyItem)
	assert.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)
}
