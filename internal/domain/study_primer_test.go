package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// primerFacts is a selection in which every word passes every rule: the signals
// name the given words with two occurrences each. Each test adds the one fact
// that must change the outcome.
func primerFacts(lemmas ...string) StudyPrimerFacts {
	words := make(map[StudyItem]StudyPrimerSignal, len(lemmas))
	for i, lemma := range lemmas {
		words[studyID(lemma)] = StudyPrimerSignal{Count: UpcomingMinCount, First: i}
	}
	return StudyPrimerFacts{Signals: StudyPrimerSignals{Source: StudyPrimerSource{BookID: "book-current"}, Words: words}}
}

// primerLemmas is the ranked selection's lemmas.
func primerLemmas(words []StudyPrimerWord) []string {
	lemmas := make([]string, len(words))
	for i, word := range words {
		lemmas[i] = word.CanonicalLemma
	}
	return lemmas
}

func TestStudyPrimerSourceBookPrefersTheCurrentReading(t *testing.T) {
	later := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	earlier := later.Add(-time.Hour)
	started := []StudyPrimerBook{
		{BookID: "a", LastRead: &earlier},
		{BookID: "b", LastRead: &later},
	}

	assert.Equal(t, "current", StudyPrimerSourceBook("current", started))
	assert.Equal(t, "b", StudyPrimerSourceBook("", started), "the most recently read Started Book takes the Current reading's place")
}

func TestStudyPrimerSourceBookFallsBackDeterministically(t *testing.T) {
	later := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	started := []StudyPrimerBook{
		{BookID: "b", LastRead: nil},
		{BookID: "a", LastRead: nil},
		{BookID: "d", LastRead: &later},
		{BookID: "c", LastRead: &later},
		{BookID: "z", LastRead: nil},
	}

	assert.Equal(t, "c", StudyPrimerSourceBook("", started),
		"a tie goes to the lower Book ID and a known Last read beats an unknown one")
	assert.Empty(t, StudyPrimerSourceBook("", nil), "a language with no Started Book has no Primer source")
}

func TestStudyPrimerWordsAppliesEveryEligibilityRule(t *testing.T) {
	word := studyID("haus")
	tests := []struct {
		name  string
		apply func(*StudyPrimerFacts)
		want  bool
	}{
		{name: "eligible", apply: func(*StudyPrimerFacts) {}, want: true},
		{name: "below the span count", apply: func(f *StudyPrimerFacts) {
			f.Signals.Words[word] = StudyPrimerSignal{Count: UpcomingMinCount - 1}
		}, want: false},
		{name: "an Idiom", apply: func(f *StudyPrimerFacts) {
			delete(f.Signals.Words, word)
			f.Signals.Words[IdiomItem("de", "ins gras beissen")] = StudyPrimerSignal{Count: UpcomingMinCount}
		}},
		{name: "met", apply: func(f *StudyPrimerFacts) { f.Met = map[StudyItem]bool{word: true} }, want: false},
		{name: "below the frequency floor", apply: func(f *StudyPrimerFacts) { f.TooRare = map[StudyItem]bool{word: true} }, want: false},
		{name: "in study", apply: func(f *StudyPrimerFacts) { f.InStudy = map[StudyItem]bool{word: true} }, want: false},
		{name: "held", apply: func(f *StudyPrimerFacts) { f.Held = map[StudyItem]bool{word: true} }, want: false},
		{name: "Discarded", apply: func(f *StudyPrimerFacts) { f.Discarded = map[StudyItem]bool{word: true} }, want: false},
		{name: "retired", apply: func(f *StudyPrimerFacts) { f.Retired = map[StudyItem]bool{word: true} }, want: false},
		{name: "pre-screened", apply: func(f *StudyPrimerFacts) { f.PreScreened = map[StudyItem]bool{word: true} }, want: false},
		{name: "material unpreparable", apply: func(f *StudyPrimerFacts) {
			f.States = map[StudyItem]StudyMaterialState{word: StudyMaterialUnpreparable}
		}, want: false},
		{name: "material ready", apply: func(f *StudyPrimerFacts) {
			f.States = map[StudyItem]StudyMaterialState{word: StudyMaterialReady}
		}, want: true},
		{name: "material pending", apply: func(f *StudyPrimerFacts) {
			f.States = map[StudyItem]StudyMaterialState{word: StudyMaterialPending}
		}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			facts := primerFacts("haus")
			test.apply(&facts)

			words := StudyPrimerWords(facts)

			assert.Equal(t, test.want, len(words) == 1, "selected words: %v", primerLemmas(words))
			if test.want && len(words) == 1 {
				assert.Equal(t, facts.States[word] == StudyMaterialReady, words[0].Ready)
			}
		})
	}
}

// TestStudyPrimerWordsCarriesWordsAcrossSessions holds ADR 0178 §5's
// card-derived input: a first-showing Got it retires a word from priming
// wherever its card is from; a first Again or an unanswered card does not, so a
// later session offers the word again while it still qualifies (ADR 0190 §7).
func TestStudyPrimerWordsCarriesWordsAcrossSessions(t *testing.T) {
	t.Parallel()
	word := studyID("haus")
	const day = "2026-11-25"
	tests := []struct {
		name  string
		cards []StudyPrimerCardRecord
		apply func(*StudyPrimerFacts)
		want  bool
	}{
		{
			name:  "a first-showing Got it retires the word",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day, FirstAnswer: StudyPrimerAnswerGotIt}},
		},
		{
			name:  "a first-showing Again returns the word to a later session",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day, FirstAnswer: StudyPrimerAnswerAgain}},
			want:  true,
		},
		{
			name:  "an unanswered card returns the word to a later session",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day}},
			want:  true,
		},
		{
			name:  "a returned word is dropped once met",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day, FirstAnswer: StudyPrimerAnswerAgain}},
			apply: func(f *StudyPrimerFacts) { f.Met = map[StudyItem]bool{word: true} },
		},
		{
			name:  "a returned word is dropped once in study",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day, FirstAnswer: StudyPrimerAnswerAgain}},
			apply: func(f *StudyPrimerFacts) { f.InStudy = map[StudyItem]bool{word: true} },
		},
		{
			name:  "a returned word is dropped once it stops qualifying",
			cards: []StudyPrimerCardRecord{{StudyItem: word, StudyDay: day, FirstAnswer: StudyPrimerAnswerAgain}},
			apply: func(f *StudyPrimerFacts) {
				f.States = map[StudyItem]StudyMaterialState{word: StudyMaterialUnpreparable}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cards := StudyPrimerCardFactsOf(test.cards)
			facts := primerFacts("haus")
			facts.Retired = cards.Retired
			if test.apply != nil {
				test.apply(&facts)
			}

			words := StudyPrimerWords(facts)

			assert.Equal(t, test.want, len(words) == 1, "selected words: %v", primerLemmas(words))
		})
	}
}

func TestStudyPreScreenedIsAnAlreadyKnownAnswerWithNoProgress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		facts StudyPreScreenedFacts
		want  bool
	}{
		{"an already-known answer alone pre-screens", StudyPreScreenedFacts{AlreadyKnownAnswer: true}, true},
		{"no answer is not pre-screened", StudyPreScreenedFacts{}, false},
		{"Study progress defeats the pre-screen", StudyPreScreenedFacts{AlreadyKnownAnswer: true, InStudy: true}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPreScreened(test.facts))
		})
	}
}

// TestStudyPrimerWordsPreScreenAnAlreadyKnownAnswer holds the Pre-screened-word
// definition: a card first answered Already known leaves the word out of
// Priming, does not retire it, and stops pre-screening it once the word has
// Study progress (ADR 0190 §5, §10; ADR 0194 §4).
func TestStudyPrimerWordsPreScreenAnAlreadyKnownAnswer(t *testing.T) {
	t.Parallel()
	word := studyID("haus")
	evidence := func() StudyPrimerEvidence {
		return StudyPrimerEvidence{
			Signals: primerFacts("haus").Signals,
			Cards:   []StudyPrimerCardRecord{{StudyItem: word, StudyDay: "2026-11-25", FirstAnswer: StudyPrimerAnswerAlreadyKnown}},
		}
	}
	tests := []struct {
		name string
		edit func(*StudyPrimerEvidence)
		want bool
	}{
		{name: "an already-known first answer pre-screens the word", want: true},
		{name: "Study progress stops the pre-screen", edit: func(e *StudyPrimerEvidence) {
			e.Progress = []StudyProgress{{StudyItem: word}}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			facts := evidence()
			if test.edit != nil {
				test.edit(&facts)
			}
			selection := StudyPrimerFactsOf(facts)
			assert.Equal(t, test.want, selection.PreScreened[word])
			assert.False(t, selection.Retired[word], "Already known never retires a word")
			assert.Empty(t, StudyPrimerWords(selection), "a pre-screened word is never a Primer word")
		})
	}
}

func TestStudyPrimerWordsRanksByCountThenSoonestThenTierThree(t *testing.T) {
	// All four words pass every rule. "rare" would lead tier 3 on its own
	// count, but the span count and then the first occurrence decide first.
	words := map[StudyItem]StudyPrimerSignal{
		studyID("often"):      {Count: 4, First: 40},
		studyID("soon"):       {Count: 3, First: 2},
		studyID("late"):       {Count: 3, First: 30},
		studyID("rare"):       {Count: 2, First: 1},
		studyID("a-tie-rare"): {Count: 2, First: 1},
	}
	facts := StudyPrimerFacts{
		Signals: StudyPrimerSignals{Source: StudyPrimerSource{BookID: "book-current"}, Words: words},
		Occurrences: map[StudyItem]int64{
			studyID("often"):      1,
			studyID("soon"):       1,
			studyID("late"):       1,
			studyID("rare"):       5,
			studyID("a-tie-rare"): 5,
		},
	}

	ranked := StudyPrimerWords(facts)

	assert.Equal(t,
		[]string{"often", "soon", "late", "a-tie-rare", "rare"},
		primerLemmas(ranked),
		"count first, then the soonest first occurrence, then the occurrence count, then the key")
}

func TestStudyPrimerWordsRanksEqualEverythingByKey(t *testing.T) {
	facts := primerFacts("zebra", "affe", "hund")
	for item, signal := range facts.Signals.Words {
		signal.First = 0
		facts.Signals.Words[item] = signal
	}

	ranked := StudyPrimerWords(facts)

	assert.Equal(t, []string{"affe", "hund", "zebra"}, primerLemmas(ranked),
		"equal counts and positions fall back to ADR 0156's key order")
}

func TestStudyPrimerWordsRanksEqualCountAndPositionByOccurrences(t *testing.T) {
	facts := primerFacts("often", "rare")
	for _, lemma := range []string{"often", "rare"} {
		signal := facts.Signals.Words[studyID(lemma)]
		signal.First = 0
		facts.Signals.Words[studyID(lemma)] = signal
	}
	facts.Occurrences = map[StudyItem]int64{studyID("often"): 1, studyID("rare"): 9}

	ranked := StudyPrimerWords(facts)

	assert.Equal(t, []string{"rare", "often"}, primerLemmas(ranked),
		"the tier-3 occurrence count breaks an equal span count and position")
}

func TestStudyPrimerWordsIsEmptyWithoutASourceBook(t *testing.T) {
	assert.Empty(t, StudyPrimerWords(StudyPrimerFacts{}))
}

// A word's failed Primer attempt is remembered against the source it was tried
// against, so the lane neither enqueues nor scans it again until the reading
// moves, and the material stays pending rather than unpreparable (ADR 0178 §6).
func TestStudyPrimerTriedWithoutSentence(t *testing.T) {
	t.Parallel()
	source := StudyPrimerSource{BookID: "book-primer", StartOffset: 100}
	tried := StudyMaterial{
		State:                      StudyMaterialPending,
		ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(source),
	}
	tests := []struct {
		name     string
		material StudyMaterial
		source   StudyPrimerSource
		want     bool
	}{
		{"the same source is skipped", tried, source, true},
		{"the reading moving within the Book tries it again", tried, StudyPrimerSource{BookID: "book-primer", StartOffset: 150}, false},
		{"another source Book tries it again", tried, StudyPrimerSource{BookID: "book-other", StartOffset: 100}, false},
		{"ready material is no attempt", StudyMaterial{State: StudyMaterialReady, ReadingEvidenceFingerprint: StudyPrimerSourceFingerprint(source)}, source, false},
		{"material with no recorded attempt is no attempt", StudyMaterial{State: StudyMaterialPending}, source, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPrimerTriedWithoutSentence(test.material, test.source))
		})
	}
}
