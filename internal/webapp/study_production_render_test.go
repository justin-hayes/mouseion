package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionCardWord is the Mature word a Production card is built for.
func productionCardWord() domain.StudyProgress {
	return domain.StudyProgress{
		ID: "p-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		Memory: domain.StudyMemory{State: domain.StudyStateReview, Stability: 5, ScheduledDays: domain.MatureDays},
	}
}

// productionMaterialSentence is the word's Study material as a Production card
// may show it: a translated sentence the card blanks and a Gloss.
func productionMaterialSentence() domain.StudyProductionSentence {
	return domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextIntroducing,
		Sentence:    "Das Haus steht hier.", TargetWord: "Haus",
		Gloss:               "a building",
		SentenceTranslation: "The house stands here.", SentenceTranslationTargets: []string{"house"},
	}
}

// productionCardView builds the view the handler builds for one Production
// card: the card face from the sentence the rotation chose, and the Production
// progress the grade names.
func productionCardView(progress domain.StudyProgress, sentence domain.StudyProductionSentence, showAnswer bool) studyPageView {
	candidate := domain.StudyProductionCandidate{
		Progress: progress,
		Production: domain.ProductionProgress{
			ID: "production-1", ProgressID: progress.ID,
			Memory: domain.StudyMemory{State: domain.StudyStateReview, Reps: 2},
		},
	}
	card := newStudyProductionCardView("de", candidate, sentence, showAnswer)
	card.ProductionChoice = &productionChoiceActionView{
		ProgressID: progress.ID, Choice: string(domain.StudyProductionExclude),
		Source: studyProductionChoiceSourceProduction, Headword: "Haus", PartOfSpeech: "noun",
	}
	return studyPageView{Language: "de", Production: card}
}

// renderProductionView renders one Production card directly, so the card's
// markup and its hidden answer are checked without a handler or a database.
func renderProductionView(t *testing.T, view studyPageView) string {
	t.Helper()
	var body bytes.Buffer
	require.NoError(t, StudyProductionCard("csrf", view).Render(t.Context(), &body))
	return body.String()
}

func TestStudyProductionCardBlanksTheWordAboveItsCue(t *testing.T) {
	t.Parallel()
	page := renderProductionView(t, productionCardView(productionCardWord(), productionMaterialSentence(), false))

	t.Run("the sentence is blanked above the emphasised translation", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-production-heading"`)
		require.Contains(t, page, "Production")
		require.Contains(t, page, `<span class="study-card__blank" data-study-replaced><span class="sr-only">Blank</span></span>`, "the word is blanked")
		require.Contains(t, page, `<mark class="study-card__target" data-study-answer hidden>Haus</mark>`, "the word is present but hidden before the answer")
		require.Contains(t, page, `id="study-production-translation"`)
		require.Contains(t, page, "The <mark>house</mark> stands here.", "the translation is the cue, its English target alignment emphasised")
		require.Less(t, strings.Index(page, `id="study-production-sentence"`), strings.Index(page, `id="study-production-translation"`), "the sentence is above the translation")
		require.Less(t, strings.Index(page, `class="study-card__blank"`), strings.Index(page, `id="study-production-translation"`), "the translation is below the blank")
		require.Less(t, strings.Index(page, `id="study-production-translation"`), strings.Index(page, `id="study-production-pos"`), "the part of speech is below the translation")
	})

	t.Run("the answer waits hidden in the card's one face", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div id="study-production-answer" class="study-card__answer-region" data-study-answer tabindex="-1" hidden>`, "the answer is hidden in the card's one face")
		require.NotContains(t, page, `class="study-card__back"`, "the Production card has no back panel")
	})

	t.Run("Show answer loads the page and names the revealed answer's fragment", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `action="/de/study#study-production-answer"`, "the answer page's address moves the focus navigation start point to the answer")
		require.NotContains(t, page, `name="keep-going"`, "the card carries no retired marker")
		require.NotContains(t, page, "autofocus", "the card never steals focus from a full-page response")
	})

	t.Run("the answer side's More menu waits hidden with Don't practise producing, Discard and Report", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<div class="study-session__actions" data-study-answer hidden>`)
		require.Contains(t, page, `class="study-more"`)
		require.Contains(t, page, `id="study-dont-practise-producing"`)
		require.Contains(t, page, `<span>Don't practise producing <strong lang="de">Haus</strong> (noun)</span>`)
		require.Contains(t, page, `<input type="hidden" name="choice" value="exclude">`)
		require.Contains(t, page, `<input type="hidden" name="source" value="production">`)
		require.Contains(t, page, `id="study-discard"`)
		require.Contains(t, page, `<span>Never study <strong lang="de">Haus</strong> (noun)<span class="sr-only"> everywhere</span></span>`)
		require.Contains(t, page, `id="study-report"`)
		require.Contains(t, page, `<summary class="study-quiet">Report Haus (noun)</summary>`)
		require.Less(t, strings.Index(page, `id="study-dont-practise-producing"`), strings.Index(page, `id="study-discard"`), "Don't practise producing comes before Discard")
		require.Less(t, strings.Index(page, `id="study-discard"`), strings.Index(page, `id="study-report"`), "Discard comes before Report")
		assert.NotContains(t, page, `class="study-session__more"`, "no inline secondary actions remain")
		require.NotContains(t, page, `id="study-practise-producing"`, "the Production card only offers Don't practise producing")
		require.NotContains(t, page, "Already known", "a Production card never offers Already known")
	})

	t.Run("the card carries no retired reason line", func(t *testing.T) {
		t.Parallel()
		page := renderProductionView(t, productionCardView(productionCardWord(), productionMaterialSentence(), false))
		require.NotContains(t, page, "data-study-reason", "a Production card carries no Early-review reason")
	})
}

func TestStudyProductionCueEmphasisesOnlyItsAlignedTarget(t *testing.T) {
	t.Parallel()
	t.Run("an aligned target is emphasised", func(t *testing.T) {
		t.Parallel()
		sentence := productionMaterialSentence()
		page := renderProductionView(t, productionCardView(productionCardWord(), sentence, false))
		require.Contains(t, page, `<p id="study-production-translation" class="study-card__translation study-card__cue">The <mark>house</mark> stands here.</p>`)
	})
	t.Run("an alignment that is not in the translation is left unemphasised and escaped", func(t *testing.T) {
		t.Parallel()
		sentence := productionMaterialSentence()
		sentence.SentenceTranslation, sentence.SentenceTranslationTargets = "Here stands the <house> in the sentence.", []string{"home"}
		page := renderProductionView(t, productionCardView(productionCardWord(), sentence, false))
		require.Contains(t, page,
			`id="study-production-translation" class="study-card__translation study-card__cue">Here stands the &lt;house&gt; in the sentence.</p>`,
			"an alignment that is not in the translation leaves it unemphasised and escaped")
	})
}

func TestStudyProductionShowAnswerFillsTheBlankAndNamesTheAnswer(t *testing.T) {
	t.Parallel()
	view := productionCardView(productionCardWord(), productionMaterialSentence(), true)
	view.Production.Forms = "das Haus, die Häuser"
	page := renderProductionView(t, view)

	t.Run("the blank fills in place with the word already marked", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<mark class="study-card__target" data-study-answer>Haus</mark>`, "Show answer marks the word in its sentence")
		require.Contains(t, page, `<span class="study-card__blank" data-study-replaced hidden>`, "the answer hides the blank it fills")
		require.Equal(t, 1, strings.Count(page, `class="study-card__sentence"`), "the revealed card shows the sentence once")
	})
	t.Run("the answer names the citation headword, its part of speech and its forms", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-production-headword"`, "the answer names the citation headword")
		require.Contains(t, page, "Haus", "the citation headword is the word")
		require.Contains(t, page, `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span id="study-production-forms" class="study-card__forms" data-study-forms lang="de">das Haus, die Häuser</span></dd>`,
			"the answer gives the forms line after the part of speech")
	})
	t.Run("the answer gives the Gloss below the headword row", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `id="study-production-gloss"`, "the answer gives the Gloss")
		require.Contains(t, page, "a building")
		require.Less(t, strings.Index(page, `id="study-production-headword"`), strings.Index(page, `id="study-production-gloss"`), "the Meaning follows the headword row")
	})
	t.Run("the part-of-speech hint gives way to the headword row", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `id="study-production-pos"`, "the part-of-speech hint is replaced by the headword row")
	})
	t.Run("the answer is in the card's one face", func(t *testing.T) {
		t.Parallel()
		require.NotContains(t, page, `class="study-card__back"`, "the Production card has no back panel")
		require.Contains(t, page, `<div id="study-production-answer" class="study-card__answer-region" data-study-answer tabindex="-1">`, "the answer is in the same face")
	})
}

// TestStudyProductionCardMoreMenuOrdersProductionChoiceThenDiscard checks the
// revealed Production card's More menu: its actions in the rule's order, the
// Discard form carrying the word's Study reps, material, production source and
// plan entry, no Mark as known action, and no Discard on a held word.
func TestStudyProductionCardMoreMenuOrdersProductionChoiceThenDiscard(t *testing.T) {
	t.Parallel()

	t.Run("the menu orders Don't practise producing, Discard and Report after the answer", func(t *testing.T) {
		t.Parallel()
		progress := productionCardWord()
		progress.MaterialID = "material-1"
		progress.Memory.Reps = 6
		view := productionCardView(progress, productionMaterialSentence(), true)
		view.Production.PlanKind = string(domain.StudyDayPlanFirstProduction)
		view.Production.ReportToken = "cue-token"
		page := renderProductionView(t, view)
		requirePageOrder(t, page,
			`<div class="study-session__actions" data-study-answer>`,
			`class="study-grades"`,
			`<details class="study-more" id="study-more" data-study-more>`,
			`<summary class="study-more__summary" data-study-key="m">More <kbd class="study-key">M</kbd></summary>`,
			`id="study-dont-practise-producing"`,
			`id="study-discard"`,
			`<details class="study-report" id="study-report">`,
		)
		require.Contains(t, page, `action="/study/discards"`)
		require.Contains(t, page, `<input type="hidden" name="progress" value="p-1">`)
		require.Contains(t, page, `<input type="hidden" name="reps" value="6">`, "the Discard form carries the word's Study rep count")
		discardForms := studyDayFormsByAction(t, page)["/study/discards"]
		require.Len(t, discardForms, 1)
		require.Contains(t, discardForms[0], `<input type="hidden" name="production_reps" value="2">`, "the Discard form carries the production rep count shown")
		require.Contains(t, page, `<input type="hidden" name="material" value="material-1">`)
		require.Contains(t, page, `<input type="hidden" name="source" value="production">`)
		require.Contains(t, page, `<input type="hidden" name="plan_kind" value="first-production">`)
		require.Contains(t, page, `<span>Never study <strong lang="de">Haus</strong> (noun)<span class="sr-only"> everywhere</span></span>`)
		assert.NotContains(t, page, `id="study-mark-known"`)
		assert.NotContains(t, page, `action="/study/known-marks/card"`)
		assert.NotContains(t, page, `<span>Mark <strong lang="de">Haus</strong> (noun) as known for recognition everywhere</span>`)
		require.Contains(t, page, `<details class="study-report" id="study-report">`)
		require.Contains(t, page, `<summary class="study-quiet">Report Haus (noun)</summary>`)
		require.Contains(t, page, `action="/study/reports"`)
		require.Contains(t, page, `<input type="hidden" name="reps" value="6">`, "the Report form carries the word's Study rep count")
		require.Contains(t, page, `<input type="hidden" name="production_reps" value="2">`, "and the production rep count shown")
		require.Contains(t, page, `<input type="hidden" name="context_kind" value="introducing">`)
		require.Contains(t, page, `<input type="hidden" name="cue_token" value="cue-token">`)
		require.Contains(t, page, `value="wrong_word"`)
		require.Contains(t, page, `value="unsuitable_context"`)
		require.Contains(t, page, "The highlighted word isn&#39;t Haus")
		require.Contains(t, page, "the word comes back on the next Study day from another one")
		require.Contains(t, page, `maxlength="500"`)
		assert.NotContains(t, page, "Already known")
	})

	t.Run("a held word's menu withholds Discard and Mark as known", func(t *testing.T) {
		t.Parallel()
		progress := productionCardWord()
		progress.Held = true
		page := renderProductionView(t, productionCardView(progress, productionMaterialSentence(), true))
		require.Contains(t, page, `id="study-more"`)
		require.Contains(t, page, `id="study-dont-practise-producing"`)
		assert.NotContains(t, page, `id="study-discard"`)
		assert.NotContains(t, page, `id="study-mark-known"`)
	})
}

func TestStudyProductionCardShowsTheReviewContextSentence(t *testing.T) {
	t.Parallel()
	sentence := domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextReview, ReviewContextID: "context-1",
		Sentence: "Ein Haus steht dort.", TargetWord: "Haus",
		Gloss:               "a house there",
		SentenceTranslation: "A house stands there.", SentenceTranslationTargets: []string{"house"},
	}
	page := renderProductionView(t, productionCardView(productionCardWord(), sentence, false))

	t.Run("the card shows the context's own translation and Gloss", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `<p id="study-production-translation" class="study-card__translation study-card__cue">A <mark>house</mark> stands there.</p>`)
		require.Contains(t, page, "a house there")
	})
	t.Run("the card and its grades name the Review context they show", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `name="context_kind" value="review-context"`)
		require.Contains(t, page, `name="context_id" value="context-1"`)
	})
	t.Run("the report form carries the Review context and its consequence", func(t *testing.T) {
		t.Parallel()
		view := productionCardView(productionCardWord(), sentence, true)
		view.Production.ReportToken = "cue-token"
		shown := renderProductionView(t, view)
		require.Contains(t, shown, `<input type="hidden" name="context_kind" value="review-context">`)
		require.Contains(t, shown, `<input type="hidden" name="context_id" value="context-1">`)
		require.Contains(t, shown, "its next Mature review uses another one")
		require.NotContains(t, shown, "the word comes back on the next Study day from another one")
	})
	t.Run("its grade names the production rep count", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, page, `name="reps" value="2"`, "the grade carries the production rep count shown")
		require.NotContains(t, page, `name="keep-going"`, "the grade carries no retired marker")
	})
}

// productionSentenceStore answers the corpus read a Production card's separable
// marking makes: it is the sentence seam, so an unexpected read fails to
// compile.
type productionSentenceStore struct {
	sentences map[int64]analyzer.Sentence
}

func (s *productionSentenceStore) ListCorpusSentences(context.Context, string, string, []int64) (map[int64]analyzer.Sentence, error) {
	return s.sentences, nil
}

// separableProductionSentence is a German sentence whose separable verb's
// particle stands on the next authorial line: "Mario steht jeden Morgen / sehr
// gern um sechs Uhr auf".
const separableProductionSentence = "Mario steht jeden Morgen\nsehr gern um sechs Uhr auf."

// separableProductionTokens marks the finite verb (1) and its particle (9).
func separableProductionTokens() []analyzer.Token {
	token := func(surface, lemma string, upos domain.UPOS, dependency string, head uint32, start, end uint64) analyzer.Token {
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

func TestStudyProductionCardBlanksASeparableVerbsVerbAndParticle(t *testing.T) {
	t.Parallel()
	progress := productionCardWord()
	progress.StudyItem = domain.WordItem("de", "aufstehen", "VERB", "")
	sentence := domain.StudyProductionSentence{
		ContextKind: domain.ReviewContextIntroducing, CorpusID: "corpus", SentenceOrdinal: 7,
		Sentence: separableProductionSentence, TargetWord: "steht",
		Gloss:                "to get up",
		SentenceTranslation:  "Mario gets up at six every morning.",
		MatchedTokenOrdinals: []int{1, 9},
	}
	store := &productionSentenceStore{sentences: map[int64]analyzer.Sentence{
		sentence.SentenceOrdinal: {Tokens: separableProductionTokens()},
	}}
	h := &Handler{}
	candidate := domain.StudyProductionCandidate{
		Progress: progress, Production: domain.ProductionProgress{ID: "production-1", ProgressID: progress.ID},
	}
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil)

	view := studyPageView{Language: "de"}
	require.NoError(t, h.presentStudyProductionCard(request, store, "owner", &view, candidate, sentence, false))
	front := renderProductionView(t, view)
	_, beforeAnswer, found := strings.Cut(front, `id="study-production-sentence"`)
	require.True(t, found, "the Production card has a sentence")
	beforeAnswer, _, found = strings.Cut(beforeAnswer, "</p>")
	require.True(t, found, "the sentence is a paragraph")
	assert.Equal(t, 2, strings.Count(beforeAnswer, `class="study-card__blank"`), "the verb and its particle are both blanked")
	assert.Equal(t, 2, strings.Count(beforeAnswer, "study-card__source-line"), "the authorial line break is kept")
	assert.Contains(t, beforeAnswer, `<mark class="study-card__target" data-study-answer hidden>steht</mark>`, "the verb is present but hidden")
	assert.Contains(t, beforeAnswer, `<mark class="study-card__target" data-study-answer hidden>auf</mark>`, "the particle is present but hidden")

	view = studyPageView{Language: "de"}
	require.NoError(t, h.presentStudyProductionCard(request, store, "owner", &view, candidate, sentence, true))
	revealed := renderProductionView(t, view)
	assert.Equal(t, 2, strings.Count(revealed, `<mark class="study-card__target" data-study-answer>`), "the answer marks the verb and its particle")
	assert.Equal(t, 2, strings.Count(revealed, `<span class="study-card__blank" data-study-replaced hidden>`), "the answer hides both blanks")
	assert.Contains(t, revealed, `<mark class="study-card__target" data-study-answer>auf</mark>`)
}
