//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyOrdinaryNewWordRetiredAlreadyKnownAddressRecordsNothing holds ADR
// 0202 §3 and ADR 0196 §4: a word with no Study progress is an ordinary
// new-word candidate, while a historical priming event stands and the retired
// Already known address redirects to the Study page, writing no event and
// leaving the day-plan entry incomplete.
func TestStudyOrdinaryNewWordRetiredAlreadyKnownAddressRecordsNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman()})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	word := domain.WordItem("de", "baum", "NOUN", "")
	s.exec(`
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                                       source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'baum', 'NOUN', '', 'priming', $2, $3)`,
		s.owner.ID, s.clock.Now().UTC(), domain.StudyDay(s.clock.Now()))

	s.prepare("de")
	assert.Empty(t, s.progress(), "the word claims nothing on its own")

	require.NoError(t, s.planner.PlanDayRollover(s.ctx))
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entries := newWordEntries(plan)
	require.Len(t, entries, 1, "the word is planned as an ordinary new word")
	assert.Equal(t, word, entries[0].Item)

	card := s.currentCard()
	require.Equal(t, word, card.StudyItem)
	before := s.progress()
	require.Len(t, before, 1)
	beforePlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	beforeEvents := studyAlreadyKnownEvidence(t, s, word)
	require.Len(t, beforeEvents, 1, "the historical priming event stands")

	location := s.answer("/study/already-known", card, url.Values{})
	assert.Equal(t, "/de/study", location, "the retired address redirects to the language's Study page")
	assert.Equal(t, before, s.progress(), "the retired address leaves Study progress unchanged")
	afterEvents := studyAlreadyKnownEvidence(t, s, word)
	require.Len(t, afterEvents, 1, "the retired address writes no event")
	assert.True(t, beforeEvents[0].At.Equal(afterEvents[0].At))
	afterPlan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	entry := planEntryByID(t, afterPlan, entries[0].ID)
	assert.True(t, entry.Active(), "the day-plan entry stays incomplete")
	assert.True(t, entry.CompletedAt.IsZero())
	assert.Equal(t, beforePlan.AnswerCount, afterPlan.AnswerCount)
	assert.Empty(t, s.reviewLog(card.ID))
}

// studyAlreadyKnownEvidence returns the word's historical Already-known answers
// from the Study evidence read.
func studyAlreadyKnownEvidence(t *testing.T, s *studyHarness, word domain.StudyItem) []domain.StudyEvidenceAlreadyKnown {
	t.Helper()
	facts, err := s.store.StudyEvidence(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	return facts.Histories[word].AlreadyKnown
}

// TestStudyMeetingAWordInReadTextDoesNotEnterIt holds ADR 0196 §4: first
// meeting a word in Read text does not bring it into study or record an
// Already-known event.
func TestStudyMeetingAWordInReadTextDoesNotEnterIt(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman()})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))
	book := s.seedBook("reading", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	s.clearBookReadText(t, book)
	s.prepare("de")

	s.readWholeBook(t, book)
	s.prepare("de")

	assert.Empty(t, s.progress(), "meeting the word in Read text enters no Study progress")
	events := studyAlreadyKnownEvidence(t, s, domain.WordItem("de", "baum", "NOUN", ""))
	assert.Empty(t, events, "meeting the word in Read text records no Already-known event")
}

// TestStudyAWordEnteredFromAPreScreenKeepsItsProgressEventAndReviews holds ADR
// 0196 §4: a word already in study from a pre-screen keeps its progress, its
// Already-known event with source priming and its reviews untouched.
func TestStudyAWordEnteredFromAPreScreenKeepsItsProgressEventAndReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman()})
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	word := domain.WordItem("de", "baum", "NOUN", "")

	due := domain.NextStudyDayStart(s.clock.Now())
	s.seedWord("de", "baum", due)
	s.exec(`
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	progress_id, material_id, source, answered_at, study_day)
SELECT p.owner_id, p.item_kind, p.language, p.canonical_lemma, p.upos, p.lexical_discriminator,
       p.id, p.material_id, 'priming', $2, $3
  FROM study_progress p
 WHERE p.owner_id = $1 AND p.language = 'de' AND p.canonical_lemma = 'baum'`,
		s.owner.ID, s.clock.Now().UTC(), domain.StudyDay(s.clock.Now()))
	s.exec(`
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after)
SELECT p.owner_id, p.id, p.material_id, 'got-it', $2, $3, '{}'::jsonb, '{}'::jsonb
  FROM study_progress p
 WHERE p.owner_id = $1 AND p.language = 'de' AND p.canonical_lemma = 'baum'`,
		s.owner.ID, s.clock.Now().UTC(), domain.StudyDay(s.clock.Now()))

	before, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, before, 1)
	beforeEvents := studyAlreadyKnownEvidence(t, s, word)
	require.Len(t, beforeEvents, 1)
	beforeLogs := s.reviewLog(before[0].ID)
	require.Len(t, beforeLogs, 1)

	s.prepare("de")

	after, err := s.store.ListStudyProgress(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, after, 1)
	assert.Equal(t, before[0].ID, after[0].ID)
	assert.Equal(t, before[0].StudyItem, after[0].StudyItem)
	assert.Equal(t, before[0].Memory, after[0].Memory)
	assert.Equal(t, before[0].IntroducedAt, after[0].IntroducedAt)
	afterEvents := studyAlreadyKnownEvidence(t, s, word)
	require.Len(t, afterEvents, 1)
	assert.True(t, beforeEvents[0].At.Equal(afterEvents[0].At))
	var source string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT source FROM study_already_known_event WHERE owner_id=$1 AND language='de' AND canonical_lemma='baum'`, s.owner.ID).Scan(&source))
	assert.Equal(t, string(domain.StudyAlreadyKnownPriming), source)
	afterLogs := s.reviewLog(after[0].ID)
	require.Len(t, afterLogs, 1)
	assert.Equal(t, beforeLogs[0].ID, afterLogs[0].ID)
	assert.Equal(t, beforeLogs[0].Grade, afterLogs[0].Grade)
	assert.Equal(t, beforeLogs[0].ReviewedAt, afterLogs[0].ReviewedAt)
	assert.Equal(t, word, before[0].StudyItem)
}

// TestStudyPrimingEventWithoutProgressIsNotAPlanningTarget holds ADR 0196 §4:
// a surviving historical priming Already-known event with no Book or Study
// progress is not a Study planning target.
func TestStudyPrimingEventWithoutProgressIsNotAPlanningTarget(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.exec(`
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                                       source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'baum', 'NOUN', '', 'priming', $2, $3)`,
		s.owner.ID, s.clock.Now().UTC(), domain.StudyDay(s.clock.Now()))

	targets, err := s.store.ListStudyPlanningTargets(s.ctx)
	require.NoError(t, err)
	assert.Empty(t, targets)
	assert.NotContains(t, targets, persistence.StudyPlanningTarget{Owner: s.owner.ID, Language: "de"})
}
