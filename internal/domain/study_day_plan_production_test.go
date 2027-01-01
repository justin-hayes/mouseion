package domain

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// addProductionPlanWord appends one Mature word with a usable material
// sentence and its frequency to facts, returning the word so a test can attach
// Production progress or mutate its facts. freq is the word's frequency mass;
// zero leaves the lemma out of a frequency table.
func addProductionPlanWord(facts *StudyProductionFacts, lemma string, due, last time.Time, choice StudyProductionChoice, freq float64) StudyProgress {
	w := planProgress(lemma, StudyStateReview, due, last)
	w.Memory.ScheduledDays = MatureDays
	w.MaterialID = "material-" + lemma
	facts.Progress = append(facts.Progress, w)

	material := productionEligibleMaterial()
	material.ID = w.MaterialID
	material.StudyItem = w.StudyItem
	material.BookID, material.AnalysisRunID, material.CorpusID = "book", "run", "corpus"
	material.SentenceOrdinal, material.TokenOrdinal = 10, 1
	material.Sentence = "Das " + lemma + " steht hier."
	material.TargetWord = lemma
	facts.Material = append(facts.Material, material)

	if facts.Positions == nil {
		facts.Positions = map[string]StudyMaterialPosition{}
	}
	facts.Positions[w.MaterialID] = productionMaterialPosition()
	if facts.ReadText == nil {
		facts.ReadText = productionReadText()
	}
	if facts.Retired == nil {
		facts.Retired = map[StudyItem][]StudyOccurrenceRef{}
	}
	if facts.Choices == nil {
		facts.Choices = map[StudyItem]StudyProductionChoice{}
	}
	if choice != "" {
		facts.Choices[w.StudyItem] = choice
	}
	if freq > 0 {
		if facts.Table == nil {
			facts.Table = StudyFrequencyTable{}
		}
		facts.Table[w.CanonicalLemma] = math.Log10(freq)
	}
	return w
}

// productionMaterialFor returns the word's current material in facts.
func productionMaterialFor(facts *StudyProductionFacts, word StudyProgress) *StudyMaterial {
	for i := range facts.Material {
		if facts.Material[i].ID == word.MaterialID {
			return &facts.Material[i]
		}
	}
	return nil
}

// addProductionContext appends one used Review context for the word.
func addProductionContext(facts *StudyProductionFacts, word StudyProgress, contextID string) {
	context := productionUsedContext(contextID)
	context.ProgressID = word.ID
	facts.Contexts = append(facts.Contexts, context)
}

func productionRow(progressID string, state StudyCardState, due, last time.Time) ProductionProgress {
	return ProductionProgress{
		ID: "production-" + progressID, ProgressID: progressID,
		Memory: StudyMemory{State: state, Due: due, LastReview: last, Reps: 1},
	}
}

func inBandMass() float64 { return math.Pow(10, 4.0) }

func TestStudyProductionReviewDueBoundaries(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	priorDay := berlin(11, 24, 5, 0)

	cases := []struct {
		name       string
		production ProductionProgress
		wantOK     bool
		wantDue    time.Time
	}{
		{"overdue review is due at its own due time", productionRow("p", StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0)), true, berlin(11, 23, 9, 0)},
		{"review due later within the day is admitted", productionRow("p", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 20, 9, 0)), true, berlin(11, 25, 20, 0)},
		{"review due at the next day start is not admitted", productionRow("p", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0)), false, time.Time{}},
		{"review answered this Study day is excluded", productionRow("p", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 25, 9, 0)), false, time.Time{}},
		{"review with no last review is admitted", productionRow("p", StudyStateReview, berlin(11, 24, 9, 0), time.Time{}), true, berlin(11, 24, 9, 0)},
		{"new production memory is excluded", productionRow("p", StudyStateNew, berlin(11, 24, 9, 0), time.Time{}), false, time.Time{}},
		{"prior-day relearning clamps to the day boundary", productionRow("p", StudyStateRelearning, berlin(11, 25, 14, 0), berlin(11, 25, 4, 0)), true, dayStart},
		{"prior-day learning clamps to the day boundary", productionRow("p", StudyStateLearning, berlin(11, 25, 14, 0), priorDay.Add(-time.Minute)), true, priorDay},
		{"prior-day relearning due earlier keeps its due time", productionRow("p", StudyStateRelearning, berlin(11, 24, 9, 0), berlin(11, 24, 20, 0)), true, berlin(11, 24, 9, 0)},
		{"same-day relearning repeat is excluded", productionRow("p", StudyStateRelearning, berlin(11, 25, 14, 0), berlin(11, 25, 6, 0)), false, time.Time{}},
		{"a word with no production row is excluded", ProductionProgress{}, false, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			due, ok := StudyProductionReviewDue(tc.production, dayStart)
			require.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				require.True(t, tc.wantDue.Equal(due), "effective due %v, want %v", due, tc.wantDue)
			}
		})
	}
}

func TestPlanStudyDayProductionPlansDueReviewsInDueOrderAndSkipsUnusableOrPaused(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	var facts StudyProductionFacts
	// Seeded mike, zulu, alpha while due order is zulu, alpha, mike and lemma
	// order is alpha, mike, zulu, so the review order comes only from due time.
	mike := addProductionPlanWord(&facts, "mike", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	facts.Production = append(facts.Production, productionRow(mike.ID, StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 20, 9, 0)))
	zulu := addProductionPlanWord(&facts, "zulu", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	facts.Production = append(facts.Production, productionRow(zulu.ID, StudyStateReview, berlin(11, 23, 9, 0), berlin(11, 20, 9, 0)))
	alpha := addProductionPlanWord(&facts, "alpha", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	facts.Production = append(facts.Production, productionRow(alpha.ID, StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0)))
	tomorrow := addProductionPlanWord(&facts, "tomorrow", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	facts.Production = append(facts.Production, productionRow(tomorrow.ID, StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 4, 0)))
	noSentence := addProductionPlanWord(&facts, "nosentence", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
	facts.Production = append(facts.Production, productionRow(noSentence.ID, StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0)))
	productionMaterialFor(&facts, noSentence).SentenceTranslation = " "
	excluded := addProductionPlanWord(&facts, "excluded", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), StudyProductionExclude, inBandMass())
	facts.Production = append(facts.Production, productionRow(excluded.ID, StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 9, 0)))
	addProductionPlanWord(&facts, "first", berlin(11, 25, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())

	acquiring := PlanStudyDayProduction(facts, dayStart, StudyStatusAcquiring)
	t.Run("due Production reviews are planned in due order", func(t *testing.T) {
		t.Parallel()
		require.Len(t, acquiring.ProductionReviews, 3)
		got := make([]string, len(acquiring.ProductionReviews))
		for i, item := range acquiring.ProductionReviews {
			got[i] = item.Item.CanonicalLemma
			require.Equal(t, StudyDayPlanProductionReview, item.Kind)
		}
		require.Equal(t, []string{"zulu", "alpha", "mike"}, got)
	})
	t.Run("only an eligible first attempt is planned", func(t *testing.T) {
		t.Parallel()
		require.Len(t, acquiring.FirstProductions, 1, "a word with no production progress is a first attempt")
		require.Equal(t, "first", acquiring.FirstProductions[0].Item.CanonicalLemma)
		require.Equal(t, StudyDayPlanFirstProduction, acquiring.FirstProductions[0].Kind)
	})
	t.Run("Maintaining plans Production cards too", func(t *testing.T) {
		t.Parallel()
		maintaining := PlanStudyDayProduction(facts, dayStart, StudyStatusMaintaining)
		require.Equal(t, acquiring, maintaining)
	})
	t.Run("Paused plans no Production cards", func(t *testing.T) {
		t.Parallel()
		paused := PlanStudyDayProduction(facts, dayStart, StudyStatusPaused)
		require.Empty(t, paused.ProductionReviews)
		require.Empty(t, paused.FirstProductions)
	})
	t.Run("an unknown status plans no Production cards", func(t *testing.T) {
		t.Parallel()
		unknown := PlanStudyDayProduction(facts, dayStart, StudyStatus("unknown"))
		require.Empty(t, unknown.ProductionReviews)
		require.Empty(t, unknown.FirstProductions)
	})
}

func TestPlanStudyDayProductionOrdersFirstAttempts(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)

	t.Run("include choices come first, then highest frequency, then the Study key", func(t *testing.T) {
		t.Parallel()
		var facts StudyProductionFacts
		addProductionPlanWord(&facts, "zeta", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass()*2)
		addProductionPlanWord(&facts, "alpha", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
		addProductionPlanWord(&facts, "beta", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
		addProductionPlanWord(&facts, "included", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, 0)
		addProductionPlanWord(&facts, "excluded", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionExclude, inBandMass()*10)
		plan := PlanStudyDayProduction(facts, dayStart, StudyStatusAcquiring)
		require.Len(t, plan.FirstProductions, 4)
		got := make([]string, len(plan.FirstProductions))
		for i, item := range plan.FirstProductions {
			got[i] = item.Item.CanonicalLemma
		}
		require.Equal(t, []string{"included", "zeta", "alpha", "beta"}, got)
	})

	t.Run("a language without frequency data admits include-choice words only, tied by the Study key", func(t *testing.T) {
		t.Parallel()
		var noData StudyProductionFacts
		addProductionPlanWord(&noData, "zeta", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", 0)
		addProductionPlanWord(&noData, "beta", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, 0)
		addProductionPlanWord(&noData, "alpha", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, 0)
		plan := PlanStudyDayProduction(noData, dayStart, StudyStatusAcquiring)
		require.Len(t, plan.FirstProductions, 2)
		require.Equal(t, []string{"alpha", "beta"}, []string{plan.FirstProductions[0].Item.CanonicalLemma, plan.FirstProductions[1].Item.CanonicalLemma})
	})

	t.Run("the cap is five distinct first-production entries", func(t *testing.T) {
		t.Parallel()
		var many StudyProductionFacts
		for _, lemma := range []string{"a", "b", "c", "d", "e", "f", "g"} {
			addProductionPlanWord(&many, lemma, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
		}
		plan := PlanStudyDayProduction(many, dayStart, StudyStatusAcquiring)
		require.Len(t, plan.FirstProductions, FirstProductionsPerDay)
		require.Equal(t, 5, FirstProductionsPerDay)
	})
}

func TestPlanStudyDayProductionOrdersIncludeWordsByFrequency(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	var facts StudyProductionFacts
	addProductionPlanWord(&facts, "least", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass())
	addProductionPlanWord(&facts, "most", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass()*5)
	addProductionPlanWord(&facts, "middle", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass()*3)
	addProductionPlanWord(&facts, "fourth", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass()*2)
	addProductionPlanWord(&facts, "fifth", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass()*1.5)
	addProductionPlanWord(&facts, "lowest", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), StudyProductionInclude, inBandMass()*0.5)

	plan := PlanStudyDayProduction(facts, dayStart, StudyStatusAcquiring)
	got := make([]string, len(plan.FirstProductions))
	for i, item := range plan.FirstProductions {
		got[i] = item.Item.CanonicalLemma
	}
	require.Equal(t, []string{"most", "middle", "fourth", "fifth", "least"}, got,
		"include words come in descending frequency order, and the five-entry cap follows that order")
}

func TestPlanStudyDayProductionUsesCorpusFormsByStudyItem(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	var facts StudyProductionFacts
	withForms := addProductionPlanWord(&facts, "haus", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", 0)
	addProductionPlanWord(&facts, "buch", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", 0)
	facts.Table = frequencyTable(map[string]float64{
		"haus": 3.0, "häuser": 3.5,
		"buch": 3.0,
	})
	facts.Forms = map[StudyItem][]string{
		withForms.StudyItem: {"Häuser"},
	}

	plan := PlanStudyDayProduction(facts, dayStart, StudyStatusAcquiring)
	require.Len(t, plan.FirstProductions, 1,
		"the lemma alone is below the band; its Study item's Corpus forms bring it into the band")
	require.Equal(t, "haus", plan.FirstProductions[0].Item.CanonicalLemma)
}

func TestPlanStudyDayProductionUsesOnlyUsableBlankableSentences(t *testing.T) {
	t.Parallel()
	dayStart := berlin(11, 25, 5, 0)
	cases := []struct {
		name         string
		mutate       func(facts *StudyProductionFacts, word StudyProgress)
		wantPlanned  bool
		wantPractise bool
	}{
		{
			name:         "a usable material sentence is planned",
			mutate:       func(*StudyProductionFacts, StudyProgress) {},
			wantPlanned:  true,
			wantPractise: true,
		},
		{
			name: "missing material",
			mutate: func(facts *StudyProductionFacts, _ StudyProgress) {
				facts.Material = nil
			},
		},
		{
			name: "material outside Read text",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				facts.Positions[word.MaterialID] = StudyMaterialPosition{BookID: "book", BookStartOffset: 240}
			},
		},
		{
			name: "material lacks a translation",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				productionMaterialFor(facts, word).SentenceTranslation = " "
			},
		},
		{
			name: "material sentence does not hold the target word whole",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				productionMaterialFor(facts, word).Sentence = "Das Hausboot steht hier."
			},
		},
		{
			name: "only sentence is retired",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				facts.Retired[word.StudyItem] = []StudyOccurrenceRef{productionMaterialFor(facts, word).Source()}
			},
		},
		{
			name: "only blankable sentence is an untranslated used Review context",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				productionMaterialFor(facts, word).Sentence = "Das Hausboot steht hier."
				addProductionContext(facts, word, "untranslated")
				facts.Contexts[len(facts.Contexts)-1].SentenceTranslation = " "
			},
		},
		{
			name: "only other sentence is a retired used Review context",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				productionMaterialFor(facts, word).SentenceTranslation = " "
				addProductionContext(facts, word, "retired")
				facts.Contexts[len(facts.Contexts)-1].Retired = true
			},
		},
		{
			name: "usable Review context with no usable material sentence",
			mutate: func(facts *StudyProductionFacts, word StudyProgress) {
				productionMaterialFor(facts, word).SentenceTranslation = " "
				addProductionContext(facts, word, "used")
			},
			wantPlanned:  true,
			wantPractise: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var facts StudyProductionFacts
			word := addProductionPlanWord(&facts, "haus", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
			tc.mutate(&facts, word)
			plan := PlanStudyDayProduction(facts, dayStart, StudyStatusAcquiring)
			planCase, practiseCase := "the daily plan omits the first attempt", "the word does not practise Production"
			if tc.wantPlanned {
				planCase = "the daily plan keeps the first attempt"
			}
			if tc.wantPractise {
				practiseCase = "the word practises Production"
			}
			t.Run(planCase, func(t *testing.T) {
				if tc.wantPlanned {
					require.Len(t, plan.FirstProductions, 1)
					require.Equal(t, "haus", plan.FirstProductions[0].Item.CanonicalLemma)
				} else {
					require.Empty(t, plan.FirstProductions)
				}
			})
			t.Run(practiseCase, func(t *testing.T) {
				require.Equal(t, tc.wantPractise, facts.PractisesWithUsableSentence(word))
			})
		})
	}
}

func TestPractisesWithUsableSentence(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(facts *StudyProductionFacts, word *StudyProgress)
		want   bool
	}{
		{
			name:   "an eligible word with a usable sentence",
			mutate: func(*StudyProductionFacts, *StudyProgress) {},
			want:   true,
		},
		{
			name: "not Mature",
			mutate: func(_ *StudyProductionFacts, word *StudyProgress) {
				word.Memory.ScheduledDays = MatureDays - 1
			},
		},
		{
			name: "held",
			mutate: func(_ *StudyProductionFacts, word *StudyProgress) {
				word.Held = true
			},
		},
		{
			name: "recognition-only marked known hold",
			mutate: func(_ *StudyProductionFacts, word *StudyProgress) {
				word.Held = true
				word.RecognitionOnlyHold = true
			},
			want: true,
		},
		{
			name: "withdrawn",
			mutate: func(_ *StudyProductionFacts, word *StudyProgress) {
				word.Withdrawn = true
			},
		},
		{
			name: "re-introducing",
			mutate: func(_ *StudyProductionFacts, word *StudyProgress) {
				word.Reintroducing = true
			},
		},
		{
			name: "excluded",
			mutate: func(facts *StudyProductionFacts, word *StudyProgress) {
				facts.Choices[word.StudyItem] = StudyProductionExclude
			},
		},
		{
			name: "include choice outside the band",
			mutate: func(facts *StudyProductionFacts, word *StudyProgress) {
				facts.Choices[word.StudyItem] = StudyProductionInclude
				facts.Table[word.CanonicalLemma] = 2.0
			},
			want: true,
		},
		{
			name: "no choice outside the band",
			mutate: func(facts *StudyProductionFacts, word *StudyProgress) {
				facts.Table[word.CanonicalLemma] = 2.0
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var facts StudyProductionFacts
			word := addProductionPlanWord(&facts, "haus", berlin(11, 26, 9, 0), berlin(11, 20, 9, 0), "", inBandMass())
			tc.mutate(&facts, &word)
			require.Equal(t, tc.want, facts.PractisesWithUsableSentence(word))
		})
	}
}

func TestStudyProductionFormsNeeded(t *testing.T) {
	t.Parallel()
	mature := func(lemma string) StudyProgress {
		w := planProgress(lemma, StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0))
		w.Memory.ScheduledDays = MatureDays
		return w
	}
	held := mature("held")
	held.Held = true
	marked := mature("marked")
	marked.Held = true
	marked.RecognitionOnlyHold = true
	withdrawn := mature("withdrawn")
	withdrawn.Withdrawn = true
	reintroducing := mature("reintroducing")
	reintroducing.Reintroducing = true
	idiom := mature("idiom")
	idiom.ItemKind = StudyItemIdiom
	immature := reviewWord("immature", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 20, 9, 0))
	immature.Language = "de"
	immature.Memory.ScheduledDays = MatureDays - 1
	first := mature("zebra")
	second := mature("apfel")
	third := mature("mond")

	// The function takes no choices, so a word with a Production choice cannot
	// be left out: every eligible word is returned in progress order.
	cases := []struct {
		name     string
		progress []StudyProgress
		want     []StudyItem
	}{
		{
			name:     "every eligible word in progress order",
			progress: []StudyProgress{first, second, marked, third},
			want:     []StudyItem{first.StudyItem, second.StudyItem, marked.StudyItem, third.StudyItem},
		},
		{
			name:     "no progress",
			progress: nil,
			want:     nil,
		},
		{
			name:     "not Mature",
			progress: []StudyProgress{immature},
			want:     nil,
		},
		{
			name:     "held",
			progress: []StudyProgress{held},
			want:     nil,
		},
		{
			name:     "recognition-only marked known hold stays eligible",
			progress: []StudyProgress{marked},
			want:     []StudyItem{marked.StudyItem},
		},
		{
			name:     "withdrawn",
			progress: []StudyProgress{withdrawn},
			want:     nil,
		},
		{
			name:     "re-introducing",
			progress: []StudyProgress{reintroducing},
			want:     nil,
		},
		{
			name:     "an Idiom",
			progress: []StudyProgress{idiom},
			want:     nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyProductionFormsNeeded(tc.progress))
		})
	}
}

func TestStudyPlansProduction(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status StudyStatus
		want   bool
	}{
		{"Acquiring", StudyStatusAcquiring, true},
		{"Maintaining", StudyStatusMaintaining, true},
		{"Paused", StudyStatusPaused, false},
		{"no status", "", false},
		{"an unknown status", StudyStatus("unknown"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyPlansProduction(tc.status))
		})
	}
}

func TestSpreadStudyDayPlanItemsRoundRobinsKinds(t *testing.T) {
	t.Parallel()
	makeItem := func(kind StudyDayPlanItemKind, lemma string) StudyDayPlanItem {
		return StudyDayPlanItem{Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
	}
	newWords := []StudyDayPlanItem{makeItem(StudyDayPlanNewWord, "n0"), makeItem(StudyDayPlanNewWord, "n1")}
	productionReviews := []StudyDayPlanItem{makeItem(StudyDayPlanProductionReview, "p0")}
	firstProductions := []StudyDayPlanItem{makeItem(StudyDayPlanFirstProduction, "f0"), makeItem(StudyDayPlanFirstProduction, "f1")}
	spread := SpreadStudyDayPlanItems(nil, newWords, productionReviews, firstProductions)
	want := []string{"n0", "p0", "f0", "n1", "f1"}
	got := make([]string, len(spread))
	for i, item := range spread {
		got[i] = item.Item.CanonicalLemma
		assert.Equal(t, int64(i)<<32, item.Position, "initial positions are sparse")
	}
	assert.Equal(t, want, got, "new-word, production-review, first-production round-robin")
}

func TestSpreadStudyDayPlanItemsPlacesEntriesAfterReviewsByFormula(t *testing.T) {
	t.Parallel()
	makeItem := func(kind StudyDayPlanItemKind, lemma string) StudyDayPlanItem {
		return StudyDayPlanItem{Kind: kind, Item: WordItem("de", lemma, "NOUN", "")}
	}
	reviews := []StudyDayPlanItem{
		makeItem(StudyDayPlanReview, "r0"), makeItem(StudyDayPlanReview, "r1"), makeItem(StudyDayPlanReview, "r2"),
		makeItem(StudyDayPlanReview, "r3"), makeItem(StudyDayPlanReview, "r4"),
	}
	productionReviews := []StudyDayPlanItem{makeItem(StudyDayPlanProductionReview, "e0")}
	firstProductions := []StudyDayPlanItem{makeItem(StudyDayPlanFirstProduction, "e1")}
	spread := SpreadStudyDayPlanItems(reviews, nil, productionReviews, firstProductions)
	want := []string{"r0", "r1", "e0", "r2", "r3", "e1", "r4"}
	got := make([]string, len(spread))
	for i, item := range spread {
		got[i] = item.Item.CanonicalLemma
		assert.Equal(t, int64(i)<<32, item.Position, "initial positions are sparse")
	}
	assert.Equal(t, want, got, "ceil((j+1)*R/(K+1)) reviews precede entry j")

	// Coinciding gaps keep the combined order.
	spread = SpreadStudyDayPlanItems(reviews[:1], nil, nil, []StudyDayPlanItem{
		makeItem(StudyDayPlanFirstProduction, "f0"), makeItem(StudyDayPlanFirstProduction, "f1"),
	})
	coinciding := make([]string, 0, len(spread))
	for _, item := range spread {
		coinciding = append(coinciding, item.Item.CanonicalLemma)
	}
	assert.Equal(t, []string{"r0", "f0", "f1"}, coinciding)

	// No reviews emits the entries in order; no entries emits the reviews.
	entriesOnly := SpreadStudyDayPlanItems(nil, nil, productionReviews, firstProductions)
	assert.Equal(t, []string{"e0", "e1"}, []string{entriesOnly[0].Item.CanonicalLemma, entriesOnly[1].Item.CanonicalLemma})
	assert.Equal(t, int64(0), entriesOnly[0].Position)
	assert.Equal(t, int64(1)<<32, entriesOnly[1].Position)
	reviewsOnly := SpreadStudyDayPlanItems(reviews, nil, nil, nil)
	assert.Len(t, reviewsOnly, len(reviews))
	assert.Equal(t, "r0", reviewsOnly[0].Item.CanonicalLemma)
	assert.Equal(t, int64(0), reviewsOnly[0].Position)
	assert.Equal(t, int64(1)<<32, reviewsOnly[1].Position)
}

func TestNextStudyDayPlanItemKeepsRecognitionAndProductionEntriesApart(t *testing.T) {
	t.Parallel()
	now := berlin(11, 25, 9, 0)
	haus := planProgress("haus", StudyStateReview, berlin(11, 24, 9, 0), berlin(11, 20, 9, 0))
	haus.Memory.ScheduledDays = MatureDays
	buch := planProgress("buch", StudyStateReview, berlin(11, 24, 10, 0), berlin(11, 20, 9, 0))
	buch.Memory.ScheduledDays = MatureDays
	hausProductionItem := StudyDayPlanItem{Kind: StudyDayPlanProductionReview, Item: WordItem("de", "haus", "NOUN", "")}
	hausReviewItem := planItem("haus")
	plan := StudyDayPlan{Language: "de", Items: []StudyDayPlanItem{
		hausReviewItem, hausProductionItem, planItem("buch"),
	}}
	plan.Items[0].Position, plan.Items[1].Position, plan.Items[2].Position = 0, 1, 2
	plan.AnswerCount = 5

	first, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, first.Kind)
	assert.Equal(t, "haus", first.Item.CanonicalLemma)

	// Complete the recognition entry: the same word's Production entry is next,
	// not the later recognition review.
	plan.Items[0].CompletedAt = now
	second, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, second.Kind)
	assert.Equal(t, "haus", second.Item.CanonicalLemma)

	// A production entry answered Again returns after the gap, unless it is
	// the only card left.
	plan.Items[0].CompletedAt = time.Time{}
	after := 6
	plan.Items[1].ReturnsAfter = &after
	plan.AnswerCount = 5
	blocked, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, blocked.Kind, "another card is served while the gap stands")

	plan.Items[2].CompletedAt = now
	only, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, only.Kind, "the due recognition entry still comes first")
	plan.Items[0].CompletedAt = now
	only, ok = NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, only.Kind, "with no other card left the Again card returns at once")

	plan.AnswerCount = 6
	plan.Items[0].CompletedAt = time.Time{}
	returned, ok := NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanProductionReview, returned.Kind, "an eligible return comes before fresh entries")
	plan.Items[1].CompletedAt = now
	returned, ok = NextStudyDayPlanItem(plan, []StudyProgress{haus, buch}, now)
	require.True(t, ok)
	assert.Equal(t, StudyDayPlanReview, returned.Kind, "then the fresh recognition entry is served")
}
