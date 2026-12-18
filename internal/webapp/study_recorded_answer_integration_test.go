//go:build integration

package webapp

import (
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningFrequenciesForScreening states the frequency table the recorded
// answer tests share.
func screeningFrequenciesForScreening() domain.StudyFrequencySource {
	return studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("haus", "buch")})
}

// screeningAnalysis is the Book's current run, corpus and source, which a held
// report names.
func (s *studyHarness) screeningAnalysis(book domain.Book) (runID, corpusID, sourceID string) {
	s.t.Helper()
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text, corpus_id::text, source_material_id::text
  FROM current_analysis_identity WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID, &corpusID, &sourceID))
	return runID, corpusID, sourceID
}

// seedScreeningHeldReport holds one word with an open Wrong-word report and no
// Study progress, as a report made before the word's first review does.
func (s *studyHarness) seedScreeningHeldReport(book domain.Book, lemma string) {
	s.t.Helper()
	var materialID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
VALUES ($1, 'de', $2, 'NOUN', 'unpreparable', 'sentence-quality') RETURNING id::text`,
		s.owner.ID, lemma).Scan(&materialID))
	runID, corpusID, _ := s.screeningAnalysis(book)
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_report (owner_id, language, canonical_lemma, upos, lexical_discriminator, material_id, kind, note,
                          book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
                          sentence, target_word, gloss, sentence_translation, created_at)
VALUES ($1, 'de', $2, 'NOUN', '', $3, 'wrong_word', '', $4, $5, $6, 0, 0,
        'Das Haus steht.', 'Haus', 'house', 'The house stands.', $7)`,
		s.owner.ID, lemma, materialID, book.ID, runID, corpusID, s.clock.Now())
	require.NoError(s.t, err)
}

// seedScreenedAnswer stores a word as answered Already known on a retired
// Checklist page: its superseded screening placeholder, Mature progress due on
// the spread day, and its Already-known event with source screening (ADR 0197
// §3).
func (s *studyHarness) seedScreenedAnswer(lemma string, answeredAt time.Time) {
	s.t.Helper()
	due := domain.NextStudyDayStart(answeredAt)
	memory := domain.StudyMemory{
		State: domain.StudyStateReview, Due: due,
		Stability: float64(domain.MatureDays), Difficulty: 5,
		ScheduledDays: domain.MatureDays, Reps: 1, LastReview: answeredAt.UTC(),
	}
	var materialID, progressID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, omission_reason, superseded_at)
VALUES($1, 'de', $2, 'NOUN', 'unpreparable', 'screening', $3)
RETURNING id::text`, s.owner.ID, lemma, answeredAt.UTC()).Scan(&materialID))
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_progress(owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, lapses, last_review)
VALUES($1, 'de', $2, 'NOUN', $3, $4, $2, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id::text`,
		s.owner.ID, lemma, materialID, answeredAt.UTC(), string(memory.State), memory.Due.UTC(),
		memory.Stability, memory.Difficulty, memory.ScheduledDays, memory.Reps, memory.Lapses, memory.LastReview.UTC()).Scan(&progressID))
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, source, answered_at, study_day)
VALUES ($1, 'word', 'de', $2, 'NOUN', '', $3, $4, 'screening', $5, $6)`,
		s.owner.ID, lemma, progressID, materialID, answeredAt.UTC(), domain.StudyDay(answeredAt))
	require.NoError(s.t, err)
}

// TestScreenedWordsFirstReviewIsPreparedFromReadTextWithoutACorrection is the
// screened word's essential path (ADR 0179 §8, ADR 0197 §3): a recorded
// Already-known answer waits for its first material, not a correction, until
// the material prepared from Read text serves the review without the Corrected
// mark.
func TestScreenedWordsFirstReviewIsPreparedFromReadTextWithoutACorrection(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	book := s.seedBook("screening", testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1})
	s.seedScreenedAnswer("haus", s.clock.Now())

	screenedLemma := "haus"
	assert.Zero(t, providerCallsFor(s, screenedLemma), "recording a Checklist answer calls no provider")
	assert.NotContains(t, s.materialByLemma(), "haus", "a recorded answer prepares no material")

	// The first review is due on the next Study day. Until its material is
	// prepared the review waits for its sentence, not for a correction.
	s.clock.Set(berlinTime(t, 26, 8))
	page := s.page()
	assert.Contains(t, page, `id="study-preparing"`, "a screened word waits for its first material")
	assert.NotContains(t, page, `id="study-reintroducing"`, "a screened word is not a correction")
	waiting := s.word("haus")
	assert.True(t, waiting.Reintroducing, "its placeholder is superseded")
	assert.True(t, waiting.AwaitingFirstMaterial)
	assert.False(t, waiting.Corrected())

	s.prepare("de")
	assert.Equal(t, 1, providerCallsFor(s, screenedLemma), "one provider call prepares the first material")
	// The word was awaiting its first material when the day's plan was made;
	// let the next page plan it as due, as this test predates daily plans.
	s.clearTodayPlan()

	page = s.page()
	haus := s.word("haus")
	material := s.material(haus.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.Equal(t, book.ID, material.BookID, "the material comes from the Book the learner read")
	assert.NotEmpty(t, readRangesFor(s, book.ID), "its sentence lies in Read text")
	assert.False(t, haus.AwaitingFirstMaterial)
	assert.False(t, haus.Corrected(), "the first material is not a correction")
	assert.NotContains(t, page, `id="study-corrected"`, "the card shows no Corrected note")

	card := s.currentCard()
	require.Equal(t, haus.ID, card.ID)
	sentenceBeforeTarget, _, found := strings.Cut(material.Sentence, material.TargetWord)
	require.True(t, found, "the sentence contains its target word")
	assert.Contains(t, page, sentenceBeforeTarget, "the review shows the sentence prepared from Read text")
	assert.Contains(t, page, material.TargetWord)
	assert.Contains(t, page, material.Gloss)
}

// TestScreenedWordAgainLapsesAndGotItKeepsMaturity holds the screened word's
// first review is an ordinary Mature review (ADR 0179 §8, ADR 0197 §3): Got it
// keeps it Mature, and Again is an ordinary lapse that ends maturity.
func TestScreenedWordAgainLapsesAndGotItKeepsMaturity(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(screeningFrequenciesForScreening())
	s.seedBook("screening",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.seedScreenedAnswer("haus", s.clock.Now())
	s.seedScreenedAnswer("buch", s.clock.Now())

	s.clock.Set(berlinTime(t, 26, 8))
	s.prepare("de")
	s.page()
	haus, buch := s.word("haus"), s.word("buch")
	require.True(t, domain.IsStudyMature(haus))
	require.True(t, domain.IsStudyMature(buch))

	s.grade(haus, "got-it")
	kept := s.word("haus")
	assert.True(t, domain.IsStudyMature(kept), "Got it keeps the screened word Mature")
	assert.Zero(t, kept.Memory.Lapses)
	assert.Equal(t, domain.StudyStateReview, kept.Memory.State)

	s.grade(buch, "again")
	lapsed := s.word("buch")
	assert.False(t, domain.IsStudyMature(lapsed), "Again is an ordinary lapse")
	assert.EqualValues(t, 1, lapsed.Memory.Lapses)
	assert.Equal(t, domain.StudyStateRelearning, lapsed.Memory.State)
}

// TestScreenedWordWithoutAPassingSentenceIsWithdrawnUntilEvidenceReturns holds
// a screened word follows the backfilled word's path when Read text holds no
// sentence that passes the gate: it is withdrawn with its progress kept, the
// Study page names it, and new evidence returns it to its first material
// (ADR 0179 §8, ADR 0197 §3).
func TestScreenedWordWithoutAPassingSentenceIsWithdrawnUntilEvidenceReturns(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("buch")}))
	s.seedBook("screening", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1, Fragment: true})
	s.seedScreenedAnswer("buch", s.clock.Now())

	s.clock.Set(berlinTime(t, 26, 8))
	s.prepare("de")
	s.page()
	page := getAs(t, s.h, "/de/study/details", s.cookies).Body.String()

	withdrawn := s.word("buch")
	assert.True(t, withdrawn.Withdrawn)
	assert.False(t, withdrawn.Corrected(), "waiting for a sentence is not a correction")
	assert.Equal(t, "buch", withdrawn.LearnedMeaning, "its placeholder progress is kept")
	current := s.materialByLemma()["buch"]
	assert.Equal(t, domain.StudyMaterialUnpreparable, current.State)
	assert.Equal(t, domain.StudyOmissionSentenceQuality, current.OmissionReason)
	assert.Contains(t, page, `id="study-waiting-sentence"`)
	assert.Contains(t, page, "Buch")

	// A new Book gives the word a sentence that passes the gate, so the
	// background check returns it and it is prepared as its first material.
	// Opening Study does not check it (ADR 0134 §6). Seeding the Book publishes
	// no Analysis update, so the check that update queues is queued here.
	s.seedBook("screening-evidence", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.page()
	require.True(t, s.word("buch").Withdrawn, "opening Study does not check a withdrawn word")
	require.NoError(t, s.planner.EnqueueWithdrawnReview(s.ctx, s.owner.ID, "de"))
	require.Equal(t, 1, s.reviewWithdrawn())
	require.False(t, s.word("buch").Withdrawn, "new evidence returns the word")
	s.prepare("de")
	s.clearTodayPlan()
	page = s.page()

	returned := s.word("buch")
	material := s.material(returned.MaterialID)
	require.Equal(t, domain.StudyMaterialReady, material.State)
	assert.False(t, returned.Corrected(), "the returned word's first material is not a correction")
	assert.NotContains(t, page, `id="study-corrected"`)
	sentenceBeforeTarget, _, found := strings.Cut(material.Sentence, material.TargetWord)
	require.True(t, found, "the sentence contains its target word")
	assert.Contains(t, page, sentenceBeforeTarget)
}
