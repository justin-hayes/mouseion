package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func boostOrderLemmas(ordered []StudyCandidate) []string {
	lemmas := make([]string, len(ordered))
	for i, candidate := range ordered {
		lemmas[i] = candidate.CanonicalLemma
	}
	return lemmas
}

func boostOrderInput() []StudyCandidate {
	var candidates []StudyCandidate
	for lemma, count := range map[string]int64{"a": 50, "b": 40, "c": 30, "d": 20, "e": 10, "f": 5, "g": 1} {
		candidates = append(candidates, StudyCandidate{StudyItem: studyID(lemma), ToReadOccurrences: count})
	}
	return candidates
}

func ids(lemmas ...string) []StudyItem {
	items := make([]StudyItem, len(lemmas))
	for i, lemma := range lemmas {
		items[i] = studyID(lemma)
	}
	return items
}

func TestOrderStudyStreamBoosts(t *testing.T) {
	tests := []struct {
		name   string
		boosts [][]StudyItem
		want   []string
	}{
		{"no Boosts keeps the existing order", nil, []string{"a", "b", "c", "d", "e", "f", "g"}},
		{"one Boost comes first in rank order", [][]StudyItem{ids("g", "f")}, []string{"g", "f", "a", "b", "c", "d", "e"}},
		{"Boosts interleave round-robin, the first listed (most recent) first", [][]StudyItem{ids("g", "e", "d"), ids("f", "c")}, []string{"g", "f", "e", "c", "d", "a", "b"}},
		{"an item on several Boosts appears once, at its earliest position", [][]StudyItem{ids("g", "f"), ids("g", "e")}, []string{"g", "e", "f", "a", "b", "c", "d"}},
		{"an exhausted Boost drops out of the turns", [][]StudyItem{ids("g"), ids("f", "e", "d")}, []string{"g", "f", "e", "d", "a", "b", "c"}},
		{"an item that is not a candidate is passed over and takes no turn", [][]StudyItem{ids("zzz", "g"), ids("f")}, []string{"g", "f", "a", "b", "c", "d", "e"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, boostOrderLemmas(OrderStudyStream(boostOrderInput(), false, test.boosts)))
		})
	}
}

func TestOrderStudyStreamBoostsSitBeforeTheCurrentReading(t *testing.T) {
	candidates := append(boostOrderInput(), StudyCandidate{StudyItem: studyID("cr"), InCurrentReading: true, CurrentReadingOccurrences: 9})
	ordered := OrderStudyStream(candidates, true, [][]StudyItem{ids("g")})
	assert.Equal(t, []string{"g", "cr", "a"}, boostOrderLemmas(ordered)[:3])
}

func TestStudyStreamBoostedItems(t *testing.T) {
	stream := StudyStream{Boosts: [][]StudyItem{ids("a", "b"), ids("c")}}
	assert.Equal(t, ids("a", "b", "c"), stream.BoostedItems())
}
