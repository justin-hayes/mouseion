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
		[]ReviewContext{productionUsedContext("first"), productionUsedContext("second")}, productionReadText())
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
		[]ReviewContext{outside, untranslated, unused, used}, productionReadText())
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

	sentences := StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{context}, productionReadText())
	require.Len(t, sentences, 1)
	assert.Equal(t, ReviewContextReview, sentences[0].ContextKind)
	assert.Equal(t, context.ID, sentences[0].ReviewContextID)
}

func TestStudyProductionSentencesKeepsAMaterialOutsideReadTextOut(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	position := StudyMaterialPosition{BookID: "book", BookStartOffset: 240}

	sentences := StudyProductionSentences(material, position, nil, productionReadText())
	assert.Empty(t, sentences, "a sentence outside Read text never cues a Production card")

	// A position the current analysis no longer holds is unknown, so the
	// sentence cannot be shown to lie in Read text and is not usable.
	sentences = StudyProductionSentences(material, StudyMaterialPosition{}, nil, productionReadText())
	assert.Empty(t, sentences, "an unknown position is not Read text")
}

func TestStudyProductionSentencesOrdersTheMaterialThenContextsDeterministically(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	rankTwo := productionUsedContext("rank-two")
	rankTwo.RankingStep = 2
	rankOne := productionUsedContext("rank-one")
	rankOne.RankingStep = 1

	sentences := StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{rankTwo, rankOne}, productionReadText())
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
	sentences = StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{second, first}, productionReadText())
	require.Len(t, sentences, 3)
	assert.Equal(t, first.ID, sentences[1].ReviewContextID, "the earlier occurrence wins, whatever the input order")
	assert.Equal(t, second.ID, sentences[2].ReviewContextID)

	sameOccurrence := productionUsedContext("aaa")
	sameOccurrence.RankingStep = 1
	sameOccurrence.SentenceOrdinal, sameOccurrence.TokenOrdinal = 3, 1
	sentences = StudyProductionSentences(material, productionMaterialPosition(), []ReviewContext{first, sameOccurrence}, productionReadText())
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

// firstProductionAt is Production progress created at the given time: a first
// production attempt made then.
func firstProductionAt(created time.Time) ProductionProgress {
	return ProductionProgress{ID: "production", CreatedAt: created}
}

func TestStudyKeepGoingFirstProductionsAllowedCountsTheStudyDaysAttempts(t *testing.T) {
	t.Parallel()
	now := berlin(11, 26, 9, 0)
	start, boundary := StudyDayStart(now), NextStudyDayStart(now)
	firstAttempts := func(n int, created time.Time) []ProductionProgress {
		rows := make([]ProductionProgress, 0, n)
		for range n {
			rows = append(rows, firstProductionAt(created))
		}
		return rows
	}

	cases := []struct {
		name       string
		production []ProductionProgress
		allowed    bool
	}{
		{"a day with no first attempt allows one", nil, true},
		{"the day's last first attempt is offered", firstAttempts(KeepGoingFirstProductionsPerDay-1, now), true},
		{"the day's next first attempt is not offered", firstAttempts(KeepGoingFirstProductionsPerDay, now), false},
		{"an attempt before 05:00 belongs to the day before", firstAttempts(KeepGoingFirstProductionsPerDay, start.Add(-time.Second)), true},
		{"an attempt at the boundary belongs to the next day", firstAttempts(KeepGoingFirstProductionsPerDay, boundary), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.allowed, StudyKeepGoingFirstProductionsAllowed(tc.production, now))
		})
	}
}

// Both daylight-saving changes move the clock by an hour, so the Study day is
// 23 or 25 hours long, and the count follows the boundary at 05:00 local.
func TestStudyKeepGoingFirstProductionsAllowedUsesTheStudyDayBoundaryAcrossDaylightSavingChanges(t *testing.T) {
	cases := []struct {
		name string
		late time.Time
	}{
		{"spring forward", berlin(3, 28, 22, 0)},
		{"autumn back", berlin(10, 24, 22, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := StudyDayStart(tc.late)
			boundary := NextStudyDayStart(tc.late)
			rows := []ProductionProgress{
				firstProductionAt(start),
				firstProductionAt(tc.late),
				firstProductionAt(boundary.Add(-3 * time.Hour)),
				firstProductionAt(boundary.Add(-time.Second)),
				firstProductionAt(start.Add(-time.Second)),
				firstProductionAt(boundary),
			}
			assert.Equal(t, 4, StudyFirstProductionCount(rows, tc.late), "the day is as long as the clock change makes it")
			assert.Zero(t, StudyFirstProductionCount(rows[1:4], boundary), "the day before's attempts are not in the new day")
			assert.Equal(t, 1, StudyFirstProductionCount(rows, boundary), "only the attempt at the boundary is in the new day")
		})
	}
}

func TestKeepGoingProductionCandidatesRequireAUsableSentence(t *testing.T) {
	t.Parallel()
	material := productionEligibleMaterial()
	material.SentenceTranslation = " "
	context := productionUsedContext("used")

	sentences := StudyProductionSentences(material, StudyMaterialPosition{}, []ReviewContext{context}, productionReadText())
	require.Len(t, sentences, 1)
	assert.Equal(t, ReviewContextReview, sentences[0].ContextKind)
	candidate := StudyProductionCandidate{
		Progress: productionEligibleWord(), Eligibility: productionInBand(), Sentences: sentences,
	}
	assert.Len(t, keepGoingProductionCandidates([]StudyProductionCandidate{candidate}), 1,
		"a used Review context alone makes the word eligible")

	candidate.Sentences = nil
	assert.Empty(t, keepGoingProductionCandidates([]StudyProductionCandidate{candidate}),
		"a word with no usable sentence gets no Production card")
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

	sentences := StudyProductionSentences(material, StudyMaterialPosition{}, []ReviewContext{second, first}, productionReadText())
	chosen, ok := StudyProductionSentenceChoice(sentences, uses, nil)
	require.True(t, ok)
	assert.Equal(t, "first", chosen.ReviewContextID, "the lower ranking step wins the tie")

	reordered := StudyProductionSentences(material, StudyMaterialPosition{}, []ReviewContext{first, second}, productionReadText())
	chosen, ok = StudyProductionSentenceChoice(reordered, uses, nil)
	require.True(t, ok)
	assert.Equal(t, "first", chosen.ReviewContextID, "the choice does not depend on read order")
}

func TestStudyProductionSentenceChoiceWithoutAUsableSentence(t *testing.T) {
	t.Parallel()
	_, ok := StudyProductionSentenceChoice(nil, nil, nil)
	assert.False(t, ok)
}
