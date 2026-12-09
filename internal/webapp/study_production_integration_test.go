//go:build integration

package webapp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newProductionHarness is a German harness whose dictionary index holds "haus",
// so a Production card's answer shows a forms line. Its analyzed Book carries
// the words the Production seeds use, with Read text over the whole Book. No
// word is due and no batch is on offer, so Today is Done and Keep going is open.
func newProductionHarness(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), dictionary: germanFormsIndex(t, germanAdjectivalNounsFormat)})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	s.seedBook("production",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "maus", UPOS: "NOUN", Occurrences: 1})
	return s
}

// productionOccurrence is the seeded Production Book's current-analysis
// occurrence of a lemma.
type productionOccurrence struct {
	BookID, RunID, CorpusID       string
	SentenceOrdinal, TokenOrdinal int64
	Sentence, TargetWord          string
}

// productionOccurrenceOf finds the seeded Production Book's current-analysis
// occurrence of lemma, so a material points into Read text as prepared material
// does.
func (s *studyHarness) productionOccurrenceOf(t *testing.T, lemma string) productionOccurrence {
	t.Helper()
	var occurrence productionOccurrence
	err := s.store.Pool().QueryRow(s.ctx, `
SELECT cai.book_id::text, cs.analysis_run_id::text, cs.corpus_id::text,
       cs.sentence_ordinal, ct.token_ordinal, cs.sentence_text, ct.surface
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id AND cs.corpus_id=cai.corpus_id
  JOIN corpus_tokens ct ON ct.owner_id=cs.owner_id AND ct.analysis_run_id=cs.analysis_run_id AND ct.corpus_id=cs.corpus_id AND ct.sentence_ordinal=cs.sentence_ordinal
 WHERE cai.owner_id=$1 AND ct.canonical_lemma=$2
 ORDER BY cai.book_id, cs.sentence_ordinal, ct.token_ordinal
 LIMIT 1`, s.owner.ID, lemma).Scan(
		&occurrence.BookID, &occurrence.RunID, &occurrence.CorpusID,
		&occurrence.SentenceOrdinal, &occurrence.TokenOrdinal, &occurrence.Sentence, &occurrence.TargetWord)
	require.NoError(t, err, "the seeded Production Book holds %q", lemma)
	return occurrence
}

// seedProductionWord puts "haus" in study on a Mature schedule, with ready
// material carrying a translated sentence, not due today. Its recall is below
// Keep going's floor, so a production review would be worth offering once the
// word has Production progress.
func (s *studyHarness) seedProductionWord() domain.StudyProgress {
	s.t.Helper()
	return s.seedProductionWordFor("haus", "a building", "Here stands the house in the sentence.")
}

// seedProductionWordFor is seedProductionWord for one of the seeded Book's
// words, with the Gloss and translation the card shows.
func (s *studyHarness) seedProductionWordFor(lemma, gloss, translation string) domain.StudyProgress {
	s.t.Helper()
	return s.seedProductionWordWithTargets(lemma, gloss, translation, nil)
}

// seedProductionWordWithTargets is seedProductionWordFor whose sentence
// translation carries the given English target alignment.
func (s *studyHarness) seedProductionWordWithTargets(lemma, gloss, translation string, targets []string) domain.StudyProgress {
	s.t.Helper()
	occurrence := s.productionOccurrenceOf(s.t, lemma)
	if targets == nil {
		targets = []string{}
	}
	targetsJSON, err := json.Marshal(targets)
	require.NoError(s.t, err)
	now := s.clock.Now()
	var id string
	err = s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation, sentence_translation_targets)
  VALUES ($1, 'de', $2, 'NOUN', 'ready', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12::jsonb)
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
  state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', $2, 'NOUN', id, $13, $10, 'review', $14, 5, 5, $15, 6, $16 FROM m
RETURNING id::text`,
		s.owner.ID, lemma, occurrence.BookID, occurrence.RunID, occurrence.CorpusID,
		occurrence.SentenceOrdinal, occurrence.TokenOrdinal, occurrence.Sentence, occurrence.TargetWord,
		gloss, translation, targetsJSON,
		now.AddDate(0, 0, -60), now.AddDate(0, 0, 30), domain.MatureDays, now.AddDate(0, 0, -30)).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByID(id)
}

// alignReviewContext rewrites a seeded Review context's translation and
// English target alignment, as preparation records them, and returns it.
func (s *studyHarness) alignReviewContext(context domain.ReviewContext, translation string, targets []string) domain.ReviewContext {
	s.t.Helper()
	encoded, err := json.Marshal(targets)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx,
		`UPDATE study_review_context SET sentence_translation=$1, sentence_translation_targets=$2 WHERE owner_id=$3 AND id=$4`,
		translation, encoded, s.owner.ID, context.ID)
	require.NoError(s.t, err)
	for _, stored := range s.reviewContexts() {
		if stored.ID == context.ID {
			return stored
		}
	}
	s.t.Fatalf("no Review context %q", context.ID)
	return domain.ReviewContext{}
}

// productionProgress is the word's stored Production progress.
func (s *studyHarness) productionProgress(progressID string) (domain.ProductionProgress, bool) {
	s.t.Helper()
	rows, err := s.store.ListStudyProduction(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range rows {
		if item.ProgressID == progressID {
			return item, true
		}
	}
	return domain.ProductionProgress{}, false
}

// productionLog is the word's stored production review log.
func (s *studyHarness) productionLog(progressID string) []domain.StudyProductionReviewLog {
	s.t.Helper()
	production, ok := s.productionProgress(progressID)
	if !ok {
		return nil
	}
	logs, err := s.store.ListStudyProductionReviewLog(s.ctx, s.owner.ID, production.ID)
	require.NoError(s.t, err)
	return logs
}

func TestStudyKeepGoingServesAProductionCardForAMatureWord(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedProductionWordWithTargets("haus", "a building", "Here stands the house in the sentence.", []string{"house"})

	page := s.keepGoingPage()
	t.Run("the Mature word gets a Production card with its translation cue", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-production-heading"`, "the Mature word gets a Production card")
		require.Contains(t, page, "Production")
		require.Contains(t, page, `id="study-production-translation"`)
		require.Contains(t, page, "Here stands the <mark>house</mark> in the sentence.", "the translation is the cue, its English target alignment emphasised")
	})
	t.Run("the sentence is blanked above the translation and the part of speech", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<span class="study-card__blank" data-study-replaced><span class="sr-only">Blank</span></span>`, "the word is blanked")
		require.Contains(t, page, `<mark class="study-card__target" data-study-answer hidden>`, "the word is present but hidden before the answer")
		require.Contains(t, page, `id="study-production-pos" class="study-card__pos" data-study-replaced`, "the part of speech follows the sentence and gives way to the headword row on reveal")
		require.Less(t, strings.Index(page, `id="study-production-sentence"`), strings.Index(page, `id="study-production-translation"`), "the sentence is above the translation")
		require.Less(t, strings.Index(page, `class="study-card__blank"`), strings.Index(page, `id="study-production-translation"`), "the translation is below the blank")
		require.Less(t, strings.Index(page, `id="study-production-translation"`), strings.Index(page, `id="study-production-pos"`), "the part of speech is below the translation")
		require.Contains(t, page, `<div id="study-production-answer" class="study-card__answer-region" data-study-answer tabindex="-1" hidden>`, "the answer is hidden in the card's one face")
	})
	t.Run("without the script Show answer names the revealed answer's fragment", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `action="/de/study/keep-going#study-production-answer"`, "the answer page's address moves the focus navigation start point to the answer")
		require.NotContains(t, page, "autofocus", "the card never steals focus from a full-page response")
	})
	t.Run("only the Production card's own controls are offered", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, "Already known", "a Production card never offers Already known")
		require.NotContains(t, page, `class="study-session__more"`, "a Production card offers neither Discard nor a report")
	})
	t.Run("the reason follows the Early review's rules", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, "Due in 30 days", "the reason line follows the Early review's rules")
	})
}

func TestStudyKeepGoingProductionCueLeavesAnInvalidAlignmentUnemphasised(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedProductionWordWithTargets("haus", "a building", "Here stands the <house> in the sentence.", []string{"home"})

	page := s.keepGoingPage()
	assert.Contains(t, page,
		`id="study-production-translation" class="study-card__translation study-card__cue">Here stands the &lt;house&gt; in the sentence.</p>`,
		"an alignment that is not in the translation leaves it unemphasised and escaped")
}

func TestStudyKeepGoingShowAnswerRevealsTheProductionAnswer(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	material, err := s.store.GetStudyMaterial(s.ctx, s.owner.ID, word.MaterialID)
	require.NoError(t, err)

	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Body.String()
	t.Run("the blank fills in place with the word already marked", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>`+material.TargetWord+`</mark>`, "Show answer marks the word in its sentence")
		require.Contains(t, revealed, `<span class="study-card__blank" data-study-replaced hidden>`, "the answer hides the blank it fills")
		require.Equal(t, 1, strings.Count(revealed, `class="study-card__sentence"`), "the revealed card shows the sentence once")
	})
	t.Run("the answer names the citation headword and its forms", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, revealed, `id="study-production-headword"`, "the answer names the citation headword")
		require.Contains(t, revealed, "Haus", "the citation headword is the word")
		require.Contains(t, revealed, `id="study-production-forms"`, "the answer gives the forms line")
		require.Contains(t, revealed, "das Haus, die Häuser")
		require.Less(t, strings.Index(revealed, `id="study-production-headword"`), strings.Index(revealed, `id="study-production-gloss"`), "the Meaning follows the headword row")
	})
	t.Run("the answer gives the Gloss", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, revealed, `id="study-production-gloss"`, "the answer gives the Gloss")
		require.Contains(t, revealed, "a building")
	})
	t.Run("the part-of-speech hint gives way to the headword row", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, revealed, `id="study-production-pos"`, "the part-of-speech hint is replaced by the headword row")
	})
	t.Run("the answer is in the card's one face", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, revealed, `class="study-card__back"`, "the Production card has no back panel")
		require.Contains(t, revealed, `<div id="study-production-answer" class="study-card__answer-region" data-study-answer tabindex="-1">`, "the answer is in the same face")
	})
}

func TestStudyKeepGoingProductionGradeWritesOnlyProductionState(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()
	require.Empty(t, s.productionLog(word.ID), "no production grade yet")

	form := s.keepGoingForm(word)
	form.Set("reps", "0")
	form.Set("grade", "got-it")
	response := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going", "the grade returns to Keep going")

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok, "the first grade creates Production progress")
	assert.EqualValues(t, 1, production.Memory.Reps)
	assert.Equal(t, domain.StudyStateReview, production.Memory.State, "Got it graduates the production memory, as an introduction")
	assert.EqualValues(t, 1, production.Memory.ScheduledDays, "an introducing Got it is due the next Study day")
	assert.True(t, domain.NextStudyDayStart(s.clock.Now()).Equal(production.Memory.Due))
	logs := s.productionLog(word.ID)
	require.Len(t, logs, 1)
	assert.Equal(t, domain.StudyGradeGotIt, logs[0].Grade)
	assert.Equal(t, word.MaterialID, logs[0].MaterialID)
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind)

	// Study progress, the review log and maturity are untouched.
	after := s.progressByID(word.ID)
	assert.Equal(t, word.Memory.Reps, after.Memory.Reps, "a production grade never grades the recognition card")
	assert.Equal(t, word.Memory.ScheduledDays, after.Memory.ScheduledDays)
	assert.True(t, domain.IsStudyMature(after), "production never ends maturity")
	assert.Empty(t, s.reviewLog(word.ID), "a production grade never writes the review log")

	// A repeated tap of the same card is ignored.
	again := s.post("/study/production/grades", form)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Len(t, s.productionLog(word.ID), 1, "a repeated tap grades once")
}

func TestStudyKeepGoingProductionAgainRepeatsWithinKeepGoing(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	word := s.seedProductionWord()

	form := s.keepGoingForm(word)
	form.Set("reps", "0")
	form.Set("grade", "again")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)

	production, ok := s.productionProgress(word.ID)
	require.True(t, ok)
	assert.Equal(t, domain.StudyStateLearning, production.Memory.State, "Again keeps the production memory repeating")
	s.clock.Advance(2 * time.Minute)
	assert.False(t, production.Memory.Due.After(s.clock.Now()), "the repeat comes back within the same day")

	page := s.keepGoingPage()
	assert.Contains(t, page, `id="study-production-heading"`, "the repeat is served in Keep going")
	assert.Contains(t, page, `name="reps" value="1"`, "the card carries its production rep count")

	form = s.keepGoingForm(word)
	form.Set("grade", "got-it")
	form.Set("reps", "1")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	assert.Len(t, s.productionLog(word.ID), 2, "the repeat's grade appends its own log row")
	production, ok = s.productionProgress(word.ID)
	require.True(t, ok)
	assert.EqualValues(t, 2, production.Memory.Reps)
}

// TestStudyKeepGoingRotatesProductionCardsAmongStudySentences shows a Mature
// word with a Study material sentence and a used Review context alternating
// between them across Production cards, each card showing its own sentence,
// translation and Gloss, and each log row naming the sentence used (ADR 0166
// decision 3, ticket #3508).
func TestStudyKeepGoingRotatesProductionCardsAmongStudySentences(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	word := s.matureHausBelowRecallFloor()
	context := s.alignReviewContext(s.seedReviewContext(word), "A house stands there.", []string{"house"})
	require.NoError(t, s.client.Stop(s.ctx))

	// Use the Review context in a recognition review, as a Mature review does.
	// The latest recognition review now shows the context's sentence.
	form := s.keepGoingForm(word)
	form.Set("grade", "got-it")
	form.Set("context_kind", string(domain.ReviewContextReview))
	form.Set("context_id", context.ID)
	require.Equal(t, http.StatusSeeOther, s.post("/study/grades", form).Code)
	require.True(t, s.reviewedContext(context.ID).Used, "the context is used")
	studyAfterRecognition := s.progressByID(word.ID)
	recognitionLogs := s.reviewLog(word.ID)
	material := s.material(word.MaterialID)

	// Both sentences are unused for production, so the first card avoids the
	// sentence the recognition review just showed: the material.
	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-production-heading"`, "the Mature word gets a Production card")
	assert.Contains(t, page, "<mark>"+word.CanonicalLemma+"</mark>", "the material's translation cue emphasises its English target alignment")
	assert.NotContains(t, page, context.SentenceTranslation, "not the Review context's translation")
	assert.Contains(t, page, `name="context_kind" value="introducing"`, "the card names the material it shows")
	assert.NotContains(t, page, `name="context_id"`, "an introducing card names no context")
	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Body.String()
	assert.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>`+material.TargetWord+`</mark>`, "the answer marks the material's sentence")
	assert.Contains(t, revealed, material.Gloss, "the answer gives the material's Gloss")
	assert.NotContains(t, revealed, context.Gloss, "not the Review context's Gloss")

	// Grade the material card Again: the production repeat brings the word back
	// at once, and the sentence used least recently for production is now the
	// context.
	form = s.keepGoingForm(word)
	form.Set("reps", "0")
	form.Set("grade", "again")
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)
	s.clock.Advance(2 * time.Minute)
	assert.Equal(t, studyAfterRecognition.Memory.Reps, s.progressByID(word.ID).Memory.Reps, "a production grade never grades recognition")

	page = s.keepGoingPage()
	assert.Contains(t, page, `id="study-production-heading"`, "the production repeat is served in Keep going")
	assert.Contains(t, page, "A <mark>house</mark> stands there.", "the card shows the Review context's translation, its English target alignment emphasised")
	assert.NotContains(t, page, material.SentenceTranslation, "not the material's translation")
	assert.Contains(t, page, `name="context_kind" value="review-context"`, "the card names the context it shows")
	assert.Contains(t, page, `name="context_id" value="`+context.ID+`"`)
	revealed = getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Body.String()
	assert.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>`+context.TargetWord+`</mark>`, "the answer marks the context's sentence")
	assert.Contains(t, revealed, context.Gloss, "the answer gives the context's own Gloss")

	// Its grade records the Review context the card showed.
	form = s.keepGoingForm(word)
	form.Set("reps", "1")
	form.Set("grade", "got-it")
	form.Set("context_kind", string(domain.ReviewContextReview))
	form.Set("context_id", context.ID)
	require.Equal(t, http.StatusSeeOther, s.post("/study/production/grades", form).Code)

	logs := s.productionLog(word.ID)
	require.Len(t, logs, 2, "each production card appends its own log row")
	assert.Equal(t, domain.ReviewContextIntroducing, logs[0].ContextKind, "the first card used the material")
	assert.Equal(t, word.MaterialID, logs[0].MaterialID)
	assert.Empty(t, logs[0].ReviewContextID)
	assert.Equal(t, domain.ReviewContextReview, logs[1].ContextKind, "the second card used the context")
	assert.Equal(t, word.MaterialID, logs[1].MaterialID, "the material is always recorded")
	assert.Equal(t, context.ID, logs[1].ReviewContextID)

	// Production wrote neither recognition state nor the review log.
	assert.Equal(t, studyAfterRecognition.Memory.Reps, s.progressByID(word.ID).Memory.Reps)
	assert.Len(t, s.reviewLog(word.ID), len(recognitionLogs), "production appends no review-log row")
}

// separableProductionSentence is a German sentence whose separable verb's
// particle stands on the next authorial line: "Mario steht jeden Morgen / sehr
// gern um sechs Uhr auf".
const separableProductionSentence = "Mario steht jeden Morgen\nsehr gern um sechs Uhr auf."

// separableProductionTokens marks the finite verb (1) and its particle (9).
func separableProductionTokens() []analyzer.Token {
	token := func(surface, lemma, upos, dependency string, head uint32, start, end uint64) analyzer.Token {
		return analyzer.Token{
			Surface: surface, RawLemma: lemma, CanonicalLemma: lemma, UPOS: upos,
			Dependency: dependency, Head: head, Morphology: map[string]string{},
			Location: analyzer.SourceLocation{StartOffset: start, EndOffset: end},
		}
	}
	verb := token("steht", "aufstehen", "VERB", "root", 1, 6, 11)
	verb.Morphology = map[string]string{"VerbForm": "Fin"}
	return []analyzer.Token{
		token("Mario", "Mario", "PROPN", "nsubj", 1, 0, 5),
		verb,
		token("jeden", "jeden", "DET", "det", 3, 12, 17),
		token("Morgen", "Morgen", "NOUN", "obl", 1, 18, 24),
		token("sehr", "sehr", "ADV", "advmod", 5, 25, 29),
		token("gern", "gern", "ADV", "advmod", 1, 30, 34),
		token("um", "um", "ADP", "case", 8, 35, 37),
		token("sechs", "sechs", "NUM", "nummod", 8, 38, 43),
		token("Uhr", "Uhr", "NOUN", "obl", 1, 44, 47),
		token("auf", "auf", "ADP", domain.SeparablePrefixDependency, 1, 48, 51),
		token(".", ".", "PUNCT", "punct", 1, 51, 52),
	}
}

// seedSeparableProductionWord puts a separable verb in study on a Mature
// schedule, with ready material carrying the stored verb and particle positions
// and a translated sentence split over two authorial lines.
func (s *studyHarness) seedSeparableProductionWord() domain.StudyProgress {
	s.t.Helper()
	var bookID, runID, corpusID, unitID string
	var ordinal, offset int64
	err := s.store.Pool().QueryRow(s.ctx, `
SELECT cai.book_id::text, cai.analysis_run_id::text, cai.corpus_id::text, min(cs.unit_id),
       COALESCE(max(cs.sentence_ordinal), -1) + 1, COALESCE(max(cs.end_offset), -1) + 2
  FROM current_analysis_identity cai
  JOIN corpus_sentences cs ON cs.owner_id=cai.owner_id AND cs.analysis_run_id=cai.analysis_run_id AND cs.corpus_id=cai.corpus_id
 WHERE cai.owner_id=$1
 GROUP BY cai.book_id, cai.analysis_run_id, cai.corpus_id
 LIMIT 1`, s.owner.ID).Scan(&bookID, &runID, &corpusID, &unitID, &ordinal, &offset)
	require.NoError(s.t, err)
	testutil.SeedCorpusSentence(s.t, s.ctx, s.store.Pool(), s.owner.ID, corpusID, "de", runID, unitID, ordinal, offset,
		testutil.SeededSentence{Text: separableProductionSentence, Tokens: separableProductionTokens()})
	// The new sentence sits after the Book's first Read span, so extend the
	// Book's Read text over it.
	s.seedWholeBookReadText(s.t, bookID, runID, corpusID, unitID)

	now := s.clock.Now()
	var id string
	err = s.store.Pool().QueryRow(s.ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state,
    book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
    sentence, target_word, gloss, sentence_translation, matched_token_ordinals)
  VALUES ($1, 'de', 'aufstehen', 'VERB', 'ready', $2, $3, $4, $5, 1,
    $6, 'steht', 'to get up', 'Mario gets up at six every morning.', ARRAY[1, 9])
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning,
  state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', 'aufstehen', 'VERB', id, $7, 'to get up', 'review', $8, 5, 5, $9, 6, $10 FROM m
RETURNING id::text`,
		s.owner.ID, bookID, runID, corpusID, ordinal, separableProductionSentence,
		now.AddDate(0, 0, -60), now.AddDate(0, 0, 30), domain.MatureDays, now.AddDate(0, 0, -30)).Scan(&id)
	require.NoError(s.t, err)
	return s.progressByID(id)
}

func TestStudyKeepGoingProductionBlanksASeparableVerbsVerbAndParticle(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	s.seedSeparableProductionWord()

	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-production-heading"`, "the separable word gets a Production card")
	_, front, found := strings.Cut(page, `id="study-production-sentence"`)
	require.True(t, found, "the Production card has a sentence")
	front, _, found = strings.Cut(front, "</p>")
	require.True(t, found, "the sentence is a paragraph")
	assert.Equal(t, 2, strings.Count(front, `class="study-card__blank"`), "the verb and its particle are both blanked")
	assert.Equal(t, 2, strings.Count(front, "study-card__source-line"), "the authorial line break is kept")
	assert.Contains(t, front, `<mark class="study-card__target" data-study-answer hidden>steht</mark>`, "the verb is present but hidden")
	assert.Contains(t, front, `<mark class="study-card__target" data-study-answer hidden>auf</mark>`, "the particle is present but hidden")

	revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Body.String()
	assert.Equal(t, 2, strings.Count(revealed, `<mark class="study-card__target" data-study-answer>`), "the answer marks the verb and its particle")
	assert.Equal(t, 2, strings.Count(revealed, `<span class="study-card__blank" data-study-replaced hidden>`), "the answer hides both blanks")
	assert.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>steht</mark>`)
	assert.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>auf</mark>`)
}

func TestStudyKeepGoingProductionShowAnswerNamesTheCardItReveals(t *testing.T) {
	t.Parallel()
	s := newProductionHarness(t)
	first := s.seedProductionWord()
	second := s.seedProductionWordFor("buch", "a book", "Here stands the book on the shelf.")
	const (
		firstTranslation  = "Here stands the house in the sentence."
		secondTranslation = "Here stands the book on the shelf."
	)

	page := s.keepGoingPage()
	require.Contains(t, page, `id="study-production-heading"`, "a Production card is served")
	hidden, hiddenTranslation := first, firstTranslation
	shownTranslation := secondTranslation
	if !strings.Contains(page, secondTranslation) {
		hidden, hiddenTranslation = second, secondTranslation
		shownTranslation = firstTranslation
	}
	require.Contains(t, page, shownTranslation, "the selector shows one of the two cards")
	require.NotContains(t, page, hiddenTranslation)

	t.Run("the answer is the card the form named", func(t *testing.T) {
		revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1&production=1&card="+hidden.ID+"&context_kind=introducing", s.cookies).Body.String()
		assert.Contains(t, revealed, hiddenTranslation, "the named card's answer is shown")
		assert.NotContains(t, revealed, shownTranslation, "not the card the selector would now choose")
		assert.Contains(t, revealed, `id="study-production-heading"`)
	})
	t.Run("a card no longer eligible falls back to the selector", func(t *testing.T) {
		s.exec(`UPDATE study_progress SET withdrawn_at=now() WHERE owner_id=$1 AND id=$2`, s.owner.ID, hidden.ID)
		revealed := getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1&production=1&card="+hidden.ID+"&context_kind=introducing", s.cookies).Body.String()
		assert.NotContains(t, revealed, hiddenTranslation, "an ineligible card is not revealed")
		assert.Contains(t, revealed, shownTranslation, "the selector's card is served instead")
	})
}
