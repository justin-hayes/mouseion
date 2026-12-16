package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func studyID(lemma string) StudyItem {
	return StudyItem{Language: "de", CanonicalLemma: lemma, UPOS: "NOUN"}
}

func TestOrderStudyStream(t *testing.T) {
	tests := []struct {
		name  string
		input []StudyCandidate
		want  []string
	}{
		{name: "empty", input: nil, want: []string{}},
		{
			name: "frequency across Books in Reading decides, whatever the Current reading is",
			input: []StudyCandidate{
				{StudyItem: studyID("alpha"), Occurrences: 90},
				{StudyItem: studyID("beta"), Occurrences: 100},
				{StudyItem: studyID("gamma"), Occurrences: 8},
				{StudyItem: studyID("delta"), Occurrences: 120},
			},
			want: []string{"delta/NOUN/", "beta/NOUN/", "alpha/NOUN/", "gamma/NOUN/"},
		},
		{
			name: "ties break by lemma, part of speech then discriminator",
			input: []StudyCandidate{
				{Language: "de", CanonicalLemma: "b", UPOS: "NOUN", Occurrences: 5},
				{Language: "de", CanonicalLemma: "a", UPOS: "VERB", Occurrences: 5},
				{Language: "de", CanonicalLemma: "a", UPOS: "ADJ", Occurrences: 5},
				{Language: "de", CanonicalLemma: "a", UPOS: "ADJ", LexicalDiscriminator: "x:2", Occurrences: 5},
			},
			want: []string{"a/ADJ/", "a/ADJ/x:2", "a/VERB/", "b/NOUN/"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := append([]StudyCandidate(nil), test.input...)
			ordered := OrderStudyStream(input, StudyReadingSignals{}).Candidates
			got := make([]string, 0, len(ordered))
			for _, candidate := range ordered {
				got = append(got, candidate.CanonicalLemma+"/"+string(candidate.UPOS)+"/"+candidate.LexicalDiscriminator)
			}
			assert.Equal(t, test.want, got)
			assert.Equal(t, test.input, input, "the input slice is not reordered")
		})
	}
}

func TestStudyPreparationTargets(t *testing.T) {
	ordered := make([]StudyCandidate, 0, 2*StudyPreparationWindow)
	for i := range 2 * StudyPreparationWindow {
		ordered = append(ordered, StudyCandidate{StudyItem: studyID(string(rune('a'+i%26)) + string(rune('a'+i/26)))})
	}
	t.Run("takes the first window of the stream", func(t *testing.T) {
		targets := StudyPreparationTargets(ordered, nil, StudyPreparationPlaces{})
		assert.Len(t, targets, StudyPreparationWindow)
		assert.Equal(t, ordered[0].StudyItem, targets[0].StudyItem)
		assert.Equal(t, ordered[29].StudyItem, targets[29].StudyItem)
	})
	t.Run("skips unpreparable words and reaches further", func(t *testing.T) {
		states := map[StudyItem]StudyMaterialState{
			ordered[0].StudyItem: StudyMaterialUnpreparable,
			ordered[1].StudyItem: StudyMaterialUnpreparable,
		}
		targets := StudyPreparationTargets(ordered, states, StudyPreparationPlaces{})
		assert.Len(t, targets, StudyPreparationWindow)
		assert.Equal(t, ordered[2].StudyItem, targets[0].StudyItem)
		assert.Equal(t, ordered[31].StudyItem, targets[29].StudyItem)
	})
	t.Run("a waiting word takes no place and the window reaches the next", func(t *testing.T) {
		waiting := make(map[StudyItem]bool, StudyPreparationWindow)
		for i := range StudyPreparationWindow {
			waiting[ordered[i].StudyItem] = true
		}
		targets := StudyPreparationTargets(ordered, nil, StudyPreparationPlaces{Waiting: waiting})
		require.Len(t, targets, StudyPreparationWindow)
		assert.Equal(t, ordered[StudyPreparationWindow].StudyItem, targets[0].StudyItem,
			"the window starts after the waiting head")
		assert.Equal(t, ordered[2*StudyPreparationWindow-1].StudyItem, targets[len(targets)-1].StudyItem,
			"a whole waiting head still leaves a full window of other words")
	})
	t.Run("a ready word is not held out of the window by its place", func(t *testing.T) {
		states := map[StudyItem]StudyMaterialState{ordered[0].StudyItem: StudyMaterialReady}
		targets := StudyPreparationTargets(ordered, states, StudyPreparationPlaces{})
		require.Len(t, targets, StudyPreparationWindow)
		assert.Equal(t, ordered[0].StudyItem, targets[0].StudyItem)
	})
	t.Run("an unpreparable waiting word follows both rules", func(t *testing.T) {
		states := map[StudyItem]StudyMaterialState{ordered[0].StudyItem: StudyMaterialUnpreparable}
		waiting := map[StudyItem]bool{ordered[0].StudyItem: true, ordered[1].StudyItem: true}
		targets := StudyPreparationTargets(ordered, states, StudyPreparationPlaces{Waiting: waiting})
		require.Len(t, targets, StudyPreparationWindow)
		assert.Equal(t, ordered[2].StudyItem, targets[0].StudyItem)
	})
	t.Run("a short stream yields what it has", func(t *testing.T) {
		assert.Len(t, StudyPreparationTargets(ordered[:4], nil, StudyPreparationPlaces{}), 4)
	})
}

func TestStudyTakesPreparationPlace(t *testing.T) {
	t.Parallel()
	word := studyID("wort")
	pending := studyID("in-arbeit")
	waiting := studyID("wartet")
	ready := studyID("fertig")
	unpreparable := studyID("unbrauchbar")
	states := map[StudyItem]StudyMaterialState{
		pending:      StudyMaterialPending,
		waiting:      StudyMaterialPending,
		ready:        StudyMaterialReady,
		unpreparable: StudyMaterialUnpreparable,
	}
	places := StudyPreparationPlaces{
		Waiting: map[StudyItem]bool{waiting: true},
	}
	tests := []struct {
		name      string
		item      StudyItem
		wantPlace bool
	}{
		{"a word with no material takes a place", word, true},
		{"a pending word takes a place", pending, true},
		{"a ready word takes a place", ready, true},
		{"a word waiting on unchanged reading evidence takes none", waiting, false},
		{"an unpreparable word takes none", unpreparable, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.wantPlace, StudyTakesPreparationPlace(test.item, states, places))
		})
	}
}

func TestStudyWaitingOnReadingFollowsTheReadingEvidence(t *testing.T) {
	waiting := WordItem("de", "wartet", "NOUN", "")
	tests := []struct {
		name     string
		material StudyMaterial
		evidence string
		want     bool
	}{
		{
			name:     "unchanged evidence leaves the word waiting",
			material: StudyMaterial{StudyItem: waiting, State: StudyMaterialPending, ReadingEvidenceFingerprint: "evidence-1"},
			evidence: "evidence-1",
			want:     true,
		},
		{
			name:     "changed evidence makes the word count again",
			material: StudyMaterial{StudyItem: waiting, State: StudyMaterialPending, ReadingEvidenceFingerprint: "evidence-1"},
			evidence: "evidence-2",
			want:     false,
		},
		{
			name:     "ready material never waits",
			material: StudyMaterial{StudyItem: waiting, State: StudyMaterialReady, ReadingEvidenceFingerprint: "evidence-1"},
			evidence: "evidence-1",
			want:     false,
		},
		{
			name:     "material never tried against reading evidence does not wait",
			material: StudyMaterial{StudyItem: waiting, State: StudyMaterialPending},
			evidence: "evidence-1",
			want:     false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, StudyWaitingOnReading([]StudyMaterial{test.material}, test.evidence)[waiting])
		})
	}
}

func TestStudyWaitingWordsCountsOnlyWordsStudyWouldPrepare(t *testing.T) {
	const evidence = "evidence-1"
	waiting := func(lemma string) StudyMaterial {
		return StudyMaterial{StudyItem: WordItem("de", lemma, "NOUN", ""), State: StudyMaterialPending, ReadingEvidenceFingerprint: evidence}
	}
	idiom := StudyMaterial{StudyItem: IdiomItem("de", "mit dem haus"), State: StudyMaterialPending, ReadingEvidenceFingerprint: evidence}
	progress := []StudyProgress{{StudyItem: WordItem("de", "gelernt", "NOUN", "")}}
	unoffered := []StudyItem{WordItem("de", "verworfen", "NOUN", "")}
	// The frequency table is written here; the rule's inputs never read wordfreq.
	frequency := frequencyTable(map[string]float64{"haeufig": 4.0, "selten": 1.0})
	tooRare := func(item StudyItem) bool { return StudyFrequencyBelowFloor(item, nil, frequency) }

	t.Run("waiting words that Study would still prepare count", func(t *testing.T) {
		material := []StudyMaterial{
			waiting("wartet"),
			waiting("auch"),
			{StudyItem: WordItem("de", "bereit", "NOUN", ""), State: StudyMaterialReady, ReadingEvidenceFingerprint: evidence},
			{StudyItem: WordItem("de", "andere", "NOUN", ""), State: StudyMaterialPending, ReadingEvidenceFingerprint: "older evidence"},
			{StudyItem: WordItem("de", "nie", "NOUN", ""), State: StudyMaterialPending},
		}
		require.Equal(t, 2, StudyWaitingWords(material, evidence, nil, nil, nil))
	})
	t.Run("a waiting word below the floor is not counted", func(t *testing.T) {
		require.Equal(t, 0, StudyWaitingWords([]StudyMaterial{waiting("selten")}, evidence, nil, nil, tooRare))
	})
	t.Run("a waiting word above the floor is counted", func(t *testing.T) {
		require.Equal(t, 1, StudyWaitingWords([]StudyMaterial{waiting("haeufig")}, evidence, nil, nil, tooRare))
	})
	t.Run("a waiting word in a language without a table is counted", func(t *testing.T) {
		latin := StudyMaterial{StudyItem: WordItem("la", "amo", "VERB", ""), State: StudyMaterialPending, ReadingEvidenceFingerprint: evidence}
		require.Equal(t, 1, StudyWaitingWords([]StudyMaterial{latin}, evidence, nil, nil, nil))
	})
	t.Run("an Idiom is not a word", func(t *testing.T) {
		require.Equal(t, 0, StudyWaitingWords([]StudyMaterial{idiom}, evidence, nil, nil, tooRare))
	})
	t.Run("a word already in study is not waiting", func(t *testing.T) {
		require.Equal(t, 0, StudyWaitingWords([]StudyMaterial{waiting("gelernt")}, evidence, progress, nil, nil))
	})
	t.Run("a discarded or held word is not waiting", func(t *testing.T) {
		require.Equal(t, 0, StudyWaitingWords([]StudyMaterial{waiting("verworfen")}, evidence, nil, unoffered, nil))
	})
}

func TestStudyMaterialReadyContentCitationsAreCompleteOnlyWhenWhole(t *testing.T) {
	tests := []struct {
		name     string
		cited    StudyCitations
		complete bool
	}{
		{"modern material cites nothing", StudyCitations{}, true},
		{"senses across entries", StudyCitations{SenseIDs: []string{"n1.1", "n2.1"}, EntryIDs: []string{"n1", "n2"}, DictionaryPin: "pin"}, true},
		{"a sense two entries share is cited once per entry", StudyCitations{SenseIDs: []string{"s1", "s1"}, EntryIDs: []string{"n1", "n2"}, DictionaryPin: "pin"}, true},
		{"a cited sense needs the pin", StudyCitations{SenseIDs: []string{"n1.1"}, EntryIDs: []string{"n1"}}, false},
		{"a pin needs a cited sense", StudyCitations{DictionaryPin: "pin"}, false},
		{"entries need senses", StudyCitations{EntryIDs: []string{"n1"}, DictionaryPin: "pin"}, false},
		{"cited senses name their entries", StudyCitations{SenseIDs: []string{"n1.1"}, DictionaryPin: "pin"}, false},
		{"each sense names exactly one entry", StudyCitations{SenseIDs: []string{"n1.1", "n1.2"}, EntryIDs: []string{"n1"}, DictionaryPin: "pin"}, false},
		{"an entry is never blank", StudyCitations{SenseIDs: []string{"n1.1"}, EntryIDs: []string{""}, DictionaryPin: "pin"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := StudyMaterialReadyContent{Sentence: "s", TargetWord: "t", Gloss: "g", SentenceTranslation: "x", Cited: tc.cited}
			require.Equal(t, tc.complete, content.Complete())
		})
	}
}

func TestStudyCitationsResolveSensesPerEntry(t *testing.T) {
	cited := StudyCitations{SenseIDs: []string{"s1", "s2", "s1"}, EntryIDs: []string{"n1", "n1", "n3"}, DictionaryPin: "pin"}
	require.True(t, cited.Has("n1", "s1"))
	require.True(t, cited.Has("n3", "s1"))
	require.False(t, cited.Has("n2", "s1"), "a homograph that shares the sense ID is not cited")
	require.Equal(t, []string{"n1", "n3"}, cited.EntrySet())
}

func TestStudyMaterialRetriesANoDictionaryEntryOmissionOnlyAgainstAnotherDictionary(t *testing.T) {
	omitted := StudyMaterial{State: StudyMaterialUnpreparable, OmissionReason: StudyOmissionNoDictionaryEntry, OmissionDictionaryPin: "pin-1"}
	cases := map[string]struct {
		material StudyMaterial
		pin      string
		want     bool
	}{
		"a changed pin retries":                 {omitted, "pin-2", true},
		"the same pin does not":                 {omitted, "pin-1", false},
		"a padded pin is the same pin":          {omitted, " pin-1 ", false},
		"no loaded dictionary never retries":    {omitted, "", false},
		"an omission before pins were recorded": {StudyMaterial{State: StudyMaterialUnpreparable, OmissionReason: StudyOmissionNoDictionaryEntry}, "pin-1", true},
		"a meaning omission is not retried":     {StudyMaterial{State: StudyMaterialUnpreparable, OmissionReason: StudyOmissionMeaning}, "pin-2", false},
		"a sentence-quality omission is not":    {StudyMaterial{State: StudyMaterialUnpreparable, OmissionReason: StudyOmissionSentenceQuality}, "pin-2", false},
		"ready material is not an omission":     {StudyMaterial{State: StudyMaterialReady}, "pin-2", false},
		"pending material is not an omission":   {StudyMaterial{State: StudyMaterialPending}, "pin-2", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) { assert.Equal(t, c.want, c.material.RetriesAgainstDictionary(c.pin)) })
	}
}

func TestOrderStudyStreamRanksWordsAndIdiomsTogether(t *testing.T) {
	idiom := func(headword string, count int64) StudyCandidate {
		return StudyCandidate{StudyItem: IdiomItem("de", headword), Occurrences: count}
	}
	word := func(lemma string, count int64) StudyCandidate {
		return StudyCandidate{StudyItem: studyID(lemma), Occurrences: count}
	}
	candidates := []StudyCandidate{
		idiom("zz tie", 5),
		word("zz tie", 5),
		idiom("a tie", 5),
		word("high", 50),
		idiom("many", 80),
	}
	ordered := OrderStudyStream(candidates, StudyReadingSignals{}).Candidates
	got := make([]string, 0, len(ordered))
	for _, candidate := range ordered {
		got = append(got, candidate.ItemKind.String()+":"+candidate.CanonicalLemma)
	}
	assert.Equal(t, []string{
		"idiom:many", "word:high", // by count, whatever the kind
		"word:zz tie", "idiom:a tie", "idiom:zz tie", // a tie: kinds in a stable order, then keys
	}, got)
}

func TestIdiomStudyCandidatesCarryTheirCorpusCount(t *testing.T) {
	candidates := IdiomStudyCandidates("de", []IdiomCandidateCount{
		{Headword: "mit dem haus", Candidates: 4, Books: 2},
		{Headword: "gone", Candidates: 0},
	})
	require.Len(t, candidates, 1, "a headword with no candidates is not one")
	assert.Equal(t, StudyCandidate{StudyItem: IdiomItem("de", "mit dem haus"), Occurrences: 4}, candidates[0])
}

func TestStudyPreparationTargetsCountIdiomsInTheWindow(t *testing.T) {
	var ordered []StudyCandidate
	for i := range StudyPreparationWindow + 5 {
		ordered = append(ordered, StudyCandidate{StudyItem: IdiomItem("de", "headword "+string(rune('a'+i%26))+string(rune('a'+i/26)))})
	}
	skipped := ordered[0].StudyItem
	targets := StudyPreparationTargets(ordered, map[StudyItem]StudyMaterialState{skipped: StudyMaterialUnpreparable}, StudyPreparationPlaces{})
	require.Len(t, targets, StudyPreparationWindow)
	assert.NotEqual(t, skipped, targets[0].StudyItem, "an unpreparable Idiom is skipped and the next is prepared")
	assert.Equal(t, ordered[1].StudyItem, targets[0].StudyItem)
}
