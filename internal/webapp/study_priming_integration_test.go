//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyOrdinaryNewWordAcceptsAlreadyKnown holds ADR 0196 §4: a word with no
// Study progress is an ordinary new-word candidate, and its introduction card
// accepts Already known as an ordinary introduction.
func TestStudyOrdinaryNewWordAcceptsAlreadyKnown(t *testing.T) {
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
	assert.Equal(t, "/study?finished=today&language=de", s.answer("/study/already-known", card, url.Values{}),
		"the introduction card accepts Already known")

	progress := s.progress()
	require.Len(t, progress, 1)
	assert.Equal(t, word, progress[0].StudyItem)
	assert.True(t, domain.IsStudyMature(progress[0]))
	assert.False(t, progress[0].Screened, "the ordinary introduction is not a screened answer")
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 2, "the historical priming event stays beside the new introduction event")
	sources := make([]domain.StudyAlreadyKnownSource, 0, len(events))
	for _, event := range events {
		sources = append(sources, event.Source)
	}
	assert.ElementsMatch(t, []domain.StudyAlreadyKnownSource{domain.StudyAlreadyKnownPriming, domain.StudyAlreadyKnownIntroduction}, sources)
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
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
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
	beforeEvents, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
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
	assert.True(t, after[0].Screened, "an entered pre-screen keeps its screened marker")
	afterEvents, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, afterEvents, 1)
	assert.Equal(t, beforeEvents[0].ID, afterEvents[0].ID)
	assert.Equal(t, domain.StudyAlreadyKnownPriming, afterEvents[0].Source)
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

// TestStudyMostCommonOffersAWordWithoutStudyProgress holds ADR 0196 §4: a word
// not in study with no Screening Not-yet answer is an ordinary candidate in
// Most common's listing and its confirmation records a Screening event.
func TestStudyMostCommonOffersAWordWithoutStudyProgress(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))
	s.seedBook("reading", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 1})
	word := domain.WordItem("de", "baum", "NOUN", "")
	s.exec(`
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
                                       source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'baum', 'NOUN', '', 'priming', $2, $3)`,
		s.owner.ID, s.clock.Now().UTC(), domain.StudyDay(s.clock.Now()))

	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	values := screeningFormWords(t, page.Body.String())
	require.Equal(t, []string{screeningWordValue(word)}, values, "Most common offers the word")

	response := s.post("/study/checklist/most-common/confirm", url.Values{"language": {"de"}, "word": values})
	require.Equal(t, http.StatusSeeOther, response.Code)
	progress := s.progress()
	require.Len(t, progress, 1)
	assert.True(t, domain.IsStudyMature(progress[0]))
	assert.True(t, progress[0].Screened)
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 2, "the historical priming event stays beside the new Screening event")
	sources := make([]domain.StudyAlreadyKnownSource, 0, len(events))
	for _, event := range events {
		sources = append(sources, event.Source)
	}
	assert.ElementsMatch(t, []domain.StudyAlreadyKnownSource{domain.StudyAlreadyKnownPriming, domain.StudyAlreadyKnownScreening}, sources)
}
