package domain

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// productionEligibleWord is a word on a Mature schedule.
func productionEligibleWord() StudyProgress {
	return StudyProgress{
		ID: "word", StudyItem: WordItem("de", "haus", "NOUN", ""),
		Memory: StudyMemory{State: StudyStateReview, Stability: 5, Due: time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC), ScheduledDays: MatureDays},
	}
}

// productionInBand is the eligibility of a word well inside the Production
// band.
func productionInBand() StudyProductionEligibility {
	return StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0)}
}

// productionEligibleMaterial is a translated Study material sentence.
func productionEligibleMaterial() StudyMaterial {
	return StudyMaterial{
		ID: "material", Sentence: "Das Haus steht hier.", TargetWord: "Haus",
		SentenceTranslation: "The house stands here.", SentenceTranslationTargets: []string{"house"}, Gloss: "a building",
	}
}

// productionUsedContext is a used Review context sentence in Read text.
func productionUsedContext(id string) ReviewContext {
	return ReviewContext{
		ID: id, ProgressID: "word", Agreement: LearnedMeaningAgrees, Used: true,
		BookID: "book", AnalysisRunID: "run", CorpusID: "corpus",
		SentenceOrdinal: 4, TokenOrdinal: 2,
		Sentence: "Ein Haus steht dort.", TargetWord: "Haus",
		Gloss: "a house", SentenceTranslation: "A house stands there.",
		SentenceTranslationTargets: []string{"house"},
		RankingStep:                2, BookStartOffset: 20,
	}
}

// productionReadText is the Book's Read text, covering every offset the tests use.
func productionReadText() []StudyBookReadText {
	return []StudyBookReadText{{BookID: "book", Ranges: []StudyReadRange{{Start: 0, End: 100}}}}
}

// productionMaterialPosition is where the material's sentence sits in Read text.
func productionMaterialPosition() StudyMaterialPosition {
	return StudyMaterialPosition{BookID: "book", BookStartOffset: 40}
}

// productionTestSentences are a word's material and two used contexts.
func productionTestSentences() []StudyProductionSentence {
	return StudyProductionSentences(
		productionEligibleMaterial(), productionMaterialPosition(),
		[]ReviewContext{productionUsedContext("first"), productionUsedContext("second")}, productionReadText(), nil)
}

// productionSentenceByKind finds one sentence of a set: the material when
// contextID is empty, the named Review context otherwise.
func productionSentenceByKind(t *testing.T, sentences []StudyProductionSentence, contextID string) StudyProductionSentence {
	t.Helper()
	for _, sentence := range sentences {
		if sentence.ReviewContextID == contextID {
			return sentence
		}
	}
	t.Fatalf("no production sentence for context %q", contextID)
	return StudyProductionSentence{}
}

// productionUse is one sentence's last production use.
func productionUse(kind ReviewContextKind, contextID string, at time.Time) StudyProductionSentenceUse {
	return StudyProductionSentenceUse{ContextKind: kind, ReviewContextID: contextID, LastUsedAt: at}
}

var productionUsesDay = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

func TestStudyProductionSentencesKeepsTranslatedSentencesInReadText(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	material.MatchedTokenOrdinals = []int{1, 2}
	used := productionUsedContext("used")
	used.MatchedTokenOrdinals = []int{3, 4}
	unused := productionUsedContext("unused")
	unused.Used = false
	untranslated := productionUsedContext("untranslated")
	untranslated.SentenceTranslation = " "
	outside := productionUsedContext("outside")
	outside.BookStartOffset = 240

	sentences := StudyProductionSentences(material, productionMaterialPosition(),
		[]ReviewContext{outside, untranslated, unused, used}, productionReadText(), nil)
	require.Len(t, sentences, 2, "the material and the one used, translated, in-Read-text context")

	note := sentences[0]
	assert.Equal(t, ReviewContextIntroducing, note.ContextKind)
	assert.Equal(t, material.Sentence, note.Sentence)
	assert.Equal(t, material.TargetWord, note.TargetWord)
	assert.Equal(t, material.SentenceTranslation, note.SentenceTranslation)
	t.Run("the material's alignment travels with its translation", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, material.SentenceTranslationTargets, note.SentenceTranslationTargets)
	})
	assert.Equal(t, material.Gloss, note.Gloss)
	assert.Equal(t, material.MatchedTokenOrdinals, note.MatchedTokenOrdinals, "a separable verb's marks travel with the sentence")

	context := sentences[1]
	assert.Equal(t, ReviewContextReview, context.ContextKind)
	assert.Equal(t, used.ID, context.ReviewContextID)
	assert.Equal(t, used.Sentence, context.Sentence)
	assert.Equal(t, used.TargetWord, context.TargetWord)
	assert.Equal(t, used.SentenceTranslation, context.SentenceTranslation)
	t.Run("the context's alignment travels with its translation", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, used.SentenceTranslationTargets, context.SentenceTranslationTargets)
	})
	assert.Equal(t, used.Gloss, context.Gloss)
	assert.Equal(t, used.BookID, context.BookID)
	assert.Equal(t, used.CorpusID, context.CorpusID)
	assert.Equal(t, used.SentenceOrdinal, context.SentenceOrdinal)
	assert.Equal(t, used.TokenOrdinal, context.TokenOrdinal)
	assert.Equal(t, used.MatchedTokenOrdinals, context.MatchedTokenOrdinals)
}

func TestStudyProductionSentencesKeepsAMaterialWithNoTranslationOut(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	material.SentenceTranslation = " "
	context := productionUsedContext("used")

	sentences := StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{context}, productionReadText(), nil)
	require.Len(t, sentences, 1)
	assert.Equal(t, ReviewContextReview, sentences[0].ContextKind)
	assert.Equal(t, context.ID, sentences[0].ReviewContextID)
}

func TestStudyProductionSentencesKeepsAMaterialOutsideReadTextOut(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	position := StudyMaterialPosition{BookID: "book", BookStartOffset: 240}

	sentences := StudyProductionSentences(material, position, nil, productionReadText(), nil)
	assert.Empty(t, sentences, "a sentence outside Read text never cues a Production card")

	// A position the current analysis no longer holds is unknown, so the
	// sentence cannot be shown to lie in Read text and is not usable.
	sentences = StudyProductionSentences(material, StudyMaterialPosition{}, nil, productionReadText(), nil)
	assert.Empty(t, sentences, "an unknown position is not Read text")
}

func TestStudyProductionSentencesOrdersTheMaterialThenContextsDeterministically(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	rankTwo := productionUsedContext("rank-two")
	rankTwo.RankingStep = 2
	rankOne := productionUsedContext("rank-one")
	rankOne.RankingStep = 1

	sentences := StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{rankTwo, rankOne}, productionReadText(), nil)
	require.Len(t, sentences, 3)
	assert.Equal(t, ReviewContextIntroducing, sentences[0].ContextKind, "the Study material comes first")
	assert.Equal(t, rankOne.ID, sentences[1].ReviewContextID, "the lowest ranking step comes first")
	assert.Equal(t, rankTwo.ID, sentences[2].ReviewContextID)

	// Equal ranking steps fall to the occurrence, then the id; the input order
	// never decides.
	first := productionUsedContext("bbb")
	first.RankingStep = 1
	first.SentenceOrdinal, first.TokenOrdinal = 3, 1
	second := productionUsedContext("aaa")
	second.RankingStep = 1
	second.SentenceOrdinal, second.TokenOrdinal = 3, 2
	sentences = StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{second, first}, productionReadText(), nil)
	require.Len(t, sentences, 3)
	assert.Equal(t, first.ID, sentences[1].ReviewContextID, "the earlier occurrence wins, whatever the input order")
	assert.Equal(t, second.ID, sentences[2].ReviewContextID)

	sameOccurrence := productionUsedContext("aaa")
	sameOccurrence.RankingStep = 1
	sameOccurrence.SentenceOrdinal, sameOccurrence.TokenOrdinal = 3, 1
	sentences = StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{first, sameOccurrence}, productionReadText(), nil)
	require.Len(t, sentences, 3)
	assert.Equal(t, sameOccurrence.ID, sentences[1].ReviewContextID, "the lower id breaks a complete tie")
}

func TestStudyProductionEligibleNeedsAMatureEligibleWordInTheProductionBand(t *testing.T) {
	t.Parallel()
	assert.InDelta(t, 3.5, ProductionBandLow, 0, "the band's low edge is provisional and named")
	assert.InDelta(t, 5.0, ProductionBandHigh, 0, "the band's high edge is provisional and named")
	assert.True(t, StudyProductionEligible(productionEligibleWord(), productionInBand()))

	t.Run("the band edges", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			name     string
			mass     float64
			eligible bool
		}{
			{"just below the low edge", math.Pow(10, ProductionBandLow) - 1, false},
			{"at the low edge", math.Pow(10, ProductionBandLow), true},
			{"just below the high edge", math.Pow(10, ProductionBandHigh) - 1, true},
			{"at the high edge", math.Pow(10, ProductionBandHigh), false},
			{"missing frequency", 0, false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				eligibility := StudyProductionEligibility{FrequencyMass: tc.mass}
				assert.Equal(t, tc.eligible, StudyProductionEligible(productionEligibleWord(), eligibility))
			})
		}
	})

	cases := []struct {
		name   string
		mutate func(*StudyProgress)
	}{
		{"not Mature", func(p *StudyProgress) { p.Memory.ScheduledDays = MatureDays - 1 }},
		{"lapsed", func(p *StudyProgress) { p.Memory.State = StudyStateRelearning }},
		{"held", func(p *StudyProgress) { p.Held = true }},
		{"discarded", func(p *StudyProgress) { p.Held = true }},
		{"withdrawn", func(p *StudyProgress) { p.Withdrawn = true }},
		{"reintroducing", func(p *StudyProgress) { p.Reintroducing = true }},
		{"an Idiom", func(p *StudyProgress) { p.StudyItem = IdiomItem("de", "auf jeden fall") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			word := productionEligibleWord()
			tc.mutate(&word)
			assert.False(t, StudyProductionEligible(word, productionInBand()))
		})
	}
}

func TestStudyProductionEligibleKeepsAnUncomplicatedMarkedKnownHoldOpen(t *testing.T) {
	t.Parallel()
	recognitionOnly := productionEligibleWord()
	recognitionOnly.Held = true
	recognitionOnly.RecognitionOnlyHold = true
	immature := recognitionOnly
	immature.Memory.ScheduledDays = MatureDays - 1
	blocked := productionEligibleWord()
	blocked.Held = true
	cases := []struct {
		name        string
		word        StudyProgress
		eligibility StudyProductionEligibility
		eligible    bool
	}{
		{"recognition-only Marked known hold stays eligible by band", recognitionOnly, productionInBand(), true},
		{"recognition-only Marked known hold stays eligible with an include choice", recognitionOnly, StudyProductionEligibility{Choice: StudyProductionInclude}, true},
		{"exclude choice still stops a recognition-only Marked known hold", recognitionOnly, StudyProductionEligibility{Choice: StudyProductionExclude}, false},
		{"recognition-only hold never makes an immature word Production-eligible", immature, StudyProductionEligibility{Choice: StudyProductionInclude}, false},
		{"Discard or open Wrong-word hold stays ineligible by band", blocked, productionInBand(), false},
		{"Discard or open Wrong-word hold stays ineligible with an include choice", blocked, StudyProductionEligibility{Choice: StudyProductionInclude}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.eligible, StudyProductionEligible(tc.word, tc.eligibility))
		})
	}
}

func TestStudyProductionChoiceOverridesTheBandAfterTheStateGuard(t *testing.T) {
	t.Parallel()
	assert.Equal(t, StudyProductionInclude, StudyProductionChoice("include"))
	assert.Equal(t, StudyProductionExclude, StudyProductionChoice("exclude"))

	for name, want := range map[string]struct {
		choice StudyProductionChoice
		ok     bool
	}{
		"include": {StudyProductionInclude, true},
		"exclude": {StudyProductionExclude, true},
		"":        {"", false},
		"maybe":   {"", false},
	} {
		choice, ok := ParseStudyProductionChoice(name)
		assert.Equal(t, want.ok, ok)
		assert.Equal(t, want.choice, choice)
	}

	t.Run("include overrides the band whatever the frequency", func(t *testing.T) {
		t.Parallel()
		for name, mass := range map[string]float64{
			"below the band": math.Pow(10, ProductionBandLow) / 2,
			"above the band": math.Pow(10, ProductionBandHigh) * 2,
			"no frequency":   0,
		} {
			assert.True(t, StudyProductionEligible(productionEligibleWord(), StudyProductionEligibility{FrequencyMass: mass, Choice: StudyProductionInclude}), name)
		}
	})
	t.Run("include works for a language without frequency data", func(t *testing.T) {
		t.Parallel()
		latin := productionEligibleWord()
		latin.StudyItem = WordItem("la", "dico", "VERB", "")
		assert.True(t, StudyProductionEligible(latin, StudyProductionEligibility{Choice: StudyProductionInclude}))
	})
	t.Run("exclude overrides the band and an earlier include", func(t *testing.T) {
		t.Parallel()
		for name, mass := range map[string]float64{
			"in the band":    math.Pow(10, 4.0),
			"below the band": math.Pow(10, ProductionBandLow) / 2,
			"above the band": math.Pow(10, ProductionBandHigh) * 2,
			"no frequency":   0,
		} {
			assert.False(t, StudyProductionEligible(productionEligibleWord(), StudyProductionEligibility{FrequencyMass: mass, Choice: StudyProductionExclude}), name)
		}
	})
	t.Run("exclude keeps the state conditions ineligible", func(t *testing.T) {
		t.Parallel()
		for name, mutate := range map[string]func(*StudyProgress){
			"not Mature":    func(p *StudyProgress) { p.Memory.ScheduledDays = MatureDays - 1 },
			"lapsed":        func(p *StudyProgress) { p.Memory.State = StudyStateRelearning },
			"held":          func(p *StudyProgress) { p.Held = true },
			"withdrawn":     func(p *StudyProgress) { p.Withdrawn = true },
			"reintroducing": func(p *StudyProgress) { p.Reintroducing = true },
			"an Idiom":      func(p *StudyProgress) { p.StudyItem = IdiomItem("de", "auf jeden fall") },
		} {
			word := productionEligibleWord()
			mutate(&word)
			assert.False(t, StudyProductionEligible(word, StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0), Choice: StudyProductionExclude}), name)
		}
	})
	t.Run("an invalid choice never practises production", func(t *testing.T) {
		t.Parallel()
		assert.False(t, StudyProductionEligible(productionEligibleWord(), StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0), Choice: StudyProductionChoice("maybe")}))
	})
	t.Run("include still needs the state conditions", func(t *testing.T) {
		t.Parallel()
		include := StudyProductionEligibility{Choice: StudyProductionInclude}
		immature := productionEligibleWord()
		immature.Memory.ScheduledDays = MatureDays - 1
		assert.False(t, StudyProductionEligible(immature, include), "an included word starts once Mature")
		for _, mutate := range []func(*StudyProgress){
			func(p *StudyProgress) { p.Memory.State = StudyStateRelearning },
			func(p *StudyProgress) { p.Held = true },
			func(p *StudyProgress) { p.Withdrawn = true },
			func(p *StudyProgress) { p.Reintroducing = true },
			func(p *StudyProgress) { p.StudyItem = IdiomItem("de", "auf jeden fall") },
		} {
			word := productionEligibleWord()
			mutate(&word)
			assert.False(t, StudyProductionEligible(word, include))
		}
	})
	t.Run("exclude overrides the band and an earlier include", func(t *testing.T) {
		t.Parallel()
		exclude := StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0), Choice: StudyProductionExclude}
		assert.False(t, StudyProductionEligible(productionEligibleWord(), exclude))
	})
	t.Run("an unknown choice never practises production", func(t *testing.T) {
		t.Parallel()
		assert.False(t, StudyProductionEligible(productionEligibleWord(), StudyProductionEligibility{FrequencyMass: math.Pow(10, 4.0), Choice: "maybe"}))
	})
	t.Run("no choice keeps the band rule", func(t *testing.T) {
		t.Parallel()
		assert.True(t, StudyProductionEligible(productionEligibleWord(), productionInBand()))
		assert.False(t, StudyProductionEligible(productionEligibleWord(), StudyProductionEligibility{}))
	})
}

func TestStudyProductionSentenceChoicePutsTheOldestProductionUseFirst(t *testing.T) {
	t.Parallel()
	sentences := productionTestSentences()
	material, first, second := productionSentenceByKind(t, sentences, ""), productionSentenceByKind(t, sentences, "first"), productionSentenceByKind(t, sentences, "second")

	t.Run("a never-used sentence comes first", func(t *testing.T) {
		t.Parallel()
		chosen, ok := StudyProductionSentenceChoice(sentences, []StudyProductionSentenceUse{
			productionUse(ReviewContextIntroducing, "", productionUsesDay),
			productionUse(ReviewContextReview, "first", productionUsesDay.Add(-time.Hour)),
		}, nil)
		require.True(t, ok)
		assert.Equal(t, second.ReviewContextID, chosen.ReviewContextID, "the never-used context is oldest of all")
	})
	t.Run("the earliest use comes first", func(t *testing.T) {
		t.Parallel()
		chosen, ok := StudyProductionSentenceChoice(sentences, []StudyProductionSentenceUse{
			productionUse(ReviewContextIntroducing, "", productionUsesDay),
			productionUse(ReviewContextReview, "first", productionUsesDay.Add(-2*time.Hour)),
			productionUse(ReviewContextReview, "second", productionUsesDay.Add(-time.Hour)),
		}, nil)
		require.True(t, ok)
		assert.Equal(t, first.ReviewContextID, chosen.ReviewContextID)
	})
	t.Run("each sentence's own use moves it back", func(t *testing.T) {
		t.Parallel()
		chosen, ok := StudyProductionSentenceChoice(sentences, []StudyProductionSentenceUse{
			productionUse(ReviewContextIntroducing, "", productionUsesDay.Add(-3*time.Hour)),
			productionUse(ReviewContextReview, "first", productionUsesDay),
			productionUse(ReviewContextReview, "second", productionUsesDay.Add(-time.Hour)),
		}, nil)
		require.True(t, ok)
		assert.Equal(t, ReviewContextIntroducing, chosen.ContextKind, "the material was used least recently")
		assert.Equal(t, material.Sentence, chosen.Sentence)
	})
}

func TestStudyProductionSentenceChoiceAvoidsTheLatestRecognitionReview(t *testing.T) {
	t.Parallel()
	sentences := productionTestSentences()
	latestIntroducing := &StudyReviewLog{ContextKind: ReviewContextIntroducing}
	latestFirst := &StudyReviewLog{ContextKind: ReviewContextReview, ReviewContextID: "first"}

	t.Run("an unused material gives way to an unused context", func(t *testing.T) {
		t.Parallel()
		chosen, ok := StudyProductionSentenceChoice(sentences, nil, latestIntroducing)
		require.True(t, ok)
		assert.Equal(t, ReviewContextReview, chosen.ContextKind, "both are unused; the card avoids the sentence the last recognition review showed")
		assert.Equal(t, "first", chosen.ReviewContextID, "the deterministic order picks the first context")
	})
	t.Run("an unused context gives way to an unused material", func(t *testing.T) {
		t.Parallel()
		chosen, ok := StudyProductionSentenceChoice(sentences, nil, latestFirst)
		require.True(t, ok)
		assert.Equal(t, ReviewContextIntroducing, chosen.ContextKind)
	})
	t.Run("the only usable sentence is shown even after a recognition review", func(t *testing.T) {
		t.Parallel()
		only := sentences[:1]
		chosen, ok := StudyProductionSentenceChoice(only, nil, latestIntroducing)
		require.True(t, ok)
		assert.Equal(t, ReviewContextIntroducing, chosen.ContextKind)
	})
	t.Run("the oldest production use outranks avoiding the latest review", func(t *testing.T) {
		t.Parallel()
		// The learner produced the material more recently than the context, so
		// the context is next even though the latest recognition review showed it.
		chosen, ok := StudyProductionSentenceChoice(sentences, []StudyProductionSentenceUse{
			productionUse(ReviewContextIntroducing, "", productionUsesDay),
			productionUse(ReviewContextReview, "first", productionUsesDay.Add(-2*time.Hour)),
			productionUse(ReviewContextReview, "second", productionUsesDay.Add(-time.Hour)),
		}, latestFirst)
		require.True(t, ok)
		assert.Equal(t, "first", chosen.ReviewContextID)
	})
}

func TestStudyProductionSentenceChoiceBreaksTiesByTheSentenceOrder(t *testing.T) {
	t.Parallel()
	// Two contexts used at the same time, and the material unusable, so only
	// the deterministic sentence order can decide.
	material := productionEligibleMaterial()
	material.SentenceTranslation = " "
	second := productionUsedContext("second")
	second.RankingStep = 4
	first := productionUsedContext("first")
	first.RankingStep = 3
	uses := []StudyProductionSentenceUse{
		productionUse(ReviewContextReview, "second", productionUsesDay),
		productionUse(ReviewContextReview, "first", productionUsesDay),
	}

	sentences := StudyProductionSentences(material, StudyMaterialPosition{}, []ReviewContext{second, first}, productionReadText(), nil)
	chosen, ok := StudyProductionSentenceChoice(sentences, uses, nil)
	require.True(t, ok)
	assert.Equal(t, "first", chosen.ReviewContextID, "the lower ranking step wins the tie")

	reordered := StudyProductionSentences(material, StudyMaterialPosition{}, []ReviewContext{first, second}, productionReadText(), nil)
	chosen, ok = StudyProductionSentenceChoice(reordered, uses, nil)
	require.True(t, ok)
	assert.Equal(t, "first", chosen.ReviewContextID, "the choice does not depend on read order")
}

func TestStudyProductionSentenceChoiceWithoutAUsableSentence(t *testing.T) {
	t.Parallel()
	_, ok := StudyProductionSentenceChoice(nil, nil, nil)
	assert.False(t, ok)
}

// A sentence an Unsuitable-context report retired is never chosen as a
// Production cue, whether it is a used Review context or the word's material.
func TestStudyProductionSentencesExcludesRetiredContextsAndMaterials(t *testing.T) {
	t.Parallel()
	retiredContext := productionUsedContext("retired")
	retiredContext.Retired = true
	usedContext := productionUsedContext("used")
	material := productionEligibleMaterial()
	material.BookID, material.AnalysisRunID, material.CorpusID = "book", "run", "corpus"
	material.SentenceOrdinal, material.TokenOrdinal = 10, 1

	t.Run("a retired Review context is never a Production sentence", func(t *testing.T) {
		t.Parallel()
		sentences := StudyProductionSentences(material, productionMaterialPosition(),
			[]ReviewContext{retiredContext, usedContext}, productionReadText(), nil)
		require.Len(t, sentences, 2, "the material and the one not-retired context")
		assert.Equal(t, material.Sentence, sentences[0].Sentence)
		assert.Equal(t, usedContext.ID, sentences[1].ReviewContextID)

		chosen, ok := StudyProductionSentenceChoice(sentences, nil, nil)
		require.True(t, ok)
		assert.NotEqual(t, retiredContext.ID, chosen.ReviewContextID, "a retired context is never chosen")
	})
	t.Run("a material whose sentence is retired is never a Production sentence", func(t *testing.T) {
		t.Parallel()
		retired := []StudyOccurrenceRef{{
			BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
			SentenceOrdinal: material.SentenceOrdinal, TokenOrdinal: 99,
		}}
		sentences := StudyProductionSentences(material, productionMaterialPosition(),
			[]ReviewContext{usedContext}, productionReadText(), retired)
		require.Len(t, sentences, 1, "the material's retired sentence is excluded")
		assert.Equal(t, ReviewContextReview, sentences[0].ContextKind)
		assert.Equal(t, usedContext.ID, sentences[0].ReviewContextID)
	})
	t.Run("a retirement of another sentence leaves the material usable", func(t *testing.T) {
		t.Parallel()
		retired := []StudyOccurrenceRef{{
			BookID: material.BookID, AnalysisRunID: material.AnalysisRunID, CorpusID: material.CorpusID,
			SentenceOrdinal: material.SentenceOrdinal + 1, TokenOrdinal: 1,
		}}
		sentences := StudyProductionSentences(material, productionMaterialPosition(), nil, productionReadText(), retired)
		require.Len(t, sentences, 1)
		assert.Equal(t, ReviewContextIntroducing, sentences[0].ContextKind)
	})
}

// A Study report record's Production cue names its Production rep count and
// either its plan entry and kind together, or no plan entry after the Study
// day shown changed.
func TestStudyReportRecordValidProductionCue(t *testing.T) {
	t.Parallel()
	reps := int64(0)
	createdAt := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		record StudyReportRecord
		want   bool
	}{
		{"a recognition report carries no cue", StudyReportRecord{}, true},
		{"a recognition report refuses a plan field", StudyReportRecord{PlanID: "plan"}, false},
		{"a recognition report refuses a Study day shown", StudyReportRecord{StudyDayShown: "2026-11-24"}, false},
		{"a Production cue names its plan and kind", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item", PlanKind: StudyDayPlanFirstProduction,
		}, true},
		{"a Production cue refuses a missing plan ID", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanItemID: "item", PlanKind: StudyDayPlanFirstProduction,
		}, false},
		{"a Production cue refuses a missing plan kind", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item",
		}, false},
		{"a Production cue refuses a missing plan kind after the Study day changed", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item", StudyDayShown: "2026-11-24", CreatedAt: createdAt,
		}, false},
		{"a Production cue refuses some plan fields empty after the Study day changed", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanID: "plan", StudyDayShown: "2026-11-24", CreatedAt: createdAt,
		}, false},
		{"a Production cue refuses a plan item alone after the Study day changed", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanItemID: "item", StudyDayShown: "2026-11-24", CreatedAt: createdAt,
		}, false},
		{"a Production cue refuses a recognition plan kind", StudyReportRecord{
			ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item", PlanKind: StudyDayPlanReview,
		}, false},
		{"a Production cue with no plan entry is valid when the Study day shown is before the report", StudyReportRecord{
			ExpectedProductionReps: &reps, StudyDayShown: "2026-11-24", CreatedAt: createdAt,
		}, true},
		{"a Production cue with no plan entry is invalid on the same Study day", StudyReportRecord{
			ExpectedProductionReps: &reps, StudyDayShown: "2026-11-25", CreatedAt: createdAt,
		}, false},
		{"a Production cue with no plan entry is invalid with no Study day shown", StudyReportRecord{
			ExpectedProductionReps: &reps, CreatedAt: createdAt,
		}, false},
		{"a Production cue with no plan entry is invalid with a malformed Study day shown", StudyReportRecord{
			ExpectedProductionReps: &reps, StudyDayShown: "2026-11-xx", CreatedAt: createdAt,
		}, false},
		{"a Production cue with no plan entry is invalid with a future Study day shown", StudyReportRecord{
			ExpectedProductionReps: &reps, StudyDayShown: "2026-11-26", CreatedAt: createdAt,
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.record.ValidProductionCue())
		})
	}
	negative := int64(-1)
	record := StudyReportRecord{ExpectedProductionReps: &negative, PlanID: "plan", PlanItemID: "item", PlanKind: StudyDayPlanProductionReview}
	assert.False(t, record.HasProductionCue() && record.ValidProductionCue(), "a negative Production rep count is refused")
	empty := StudyReportRecord{ExpectedProductionReps: &negative, StudyDayShown: "2026-11-24", CreatedAt: createdAt}
	assert.False(t, empty.ValidProductionCue(), "a negative Production rep count is refused with no plan entry too")
}
