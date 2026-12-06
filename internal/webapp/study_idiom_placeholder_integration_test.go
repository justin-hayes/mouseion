//go:build integration

package webapp

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// germanArmIdiom is the German entry whose placeholder the seeded sentence
// leaves out: it stores all five headword words and records "jemanden" as a
// placeholder, so matching ignores it (ADR 0158 §3).
func germanArmIdiom() idiom.Entry {
	return idiom.Entry{
		Language: "de", Headword: "jemanden auf den Arm nehmen", UPOS: "VERB",
		Words:        []string{"jemanden", "auf", "den", "arm", "nehmen"},
		Placeholders: []int{0},
		Senses:       []enrichment.LexicalSense{{EvidenceID: "test-idiom/jemanden auf den Arm nehmen/1", Gloss: "to pull someone's leg"}},
		Source:       "test-dictionary", Version: "1",
	}
}

// germanArmSentence is "Er nimmt das Kind auf den Arm." with the syntax the
// German verb rule reads; the sentence has no placeholder token.
func germanArmSentence() testutil.SeededSentence {
	tokens := []analyzer.Token{
		{Surface: "Er", RawLemma: "er", CanonicalLemma: "er", UPOS: "PRON", Dependency: "nsubj", Head: 1, Morphology: map[string]string{}},
		{Surface: "nimmt", RawLemma: "nehmen", CanonicalLemma: "nehmen", UPOS: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{"VerbForm": "Fin"}},
		{Surface: "das", RawLemma: "der", CanonicalLemma: "der", UPOS: "DET", Dependency: "det", Head: 3, Morphology: map[string]string{}},
		{Surface: "Kind", RawLemma: "kind", CanonicalLemma: "kind", UPOS: "NOUN", Dependency: "obj", Head: 1, Morphology: map[string]string{}},
		{Surface: "auf", RawLemma: "auf", CanonicalLemma: "auf", UPOS: "ADP", Dependency: "case", Head: 6, Morphology: map[string]string{}},
		{Surface: "den", RawLemma: "der", CanonicalLemma: "der", UPOS: "DET", Dependency: "det", Head: 6, Morphology: map[string]string{}},
		{Surface: "Arm", RawLemma: "arm", CanonicalLemma: "arm", UPOS: "NOUN", Dependency: "obl", Head: 1, Morphology: map[string]string{}},
	}
	offset := 0
	for index := range tokens {
		if index > 0 {
			offset++
		}
		start := offset
		offset += utf8.RuneCountInString(tokens[index].Surface)
		tokens[index].Location = analyzer.SourceLocation{
			StartOffset: checkUint64(start),
			EndOffset:   checkUint64(offset),
		}
	}
	text := make([]string, 0, len(tokens))
	for _, token := range tokens {
		text = append(text, token.Surface)
	}
	return testutil.SeededSentence{Text: strings.Join(text, " ") + ".", Tokens: tokens}
}

func checkUint64(value int) uint64 {
	converted, err := checked.Uint64FromInt(value)
	if err != nil {
		panic(err)
	}
	return converted
}

// idiomMaterialFor is the learner's current Study material for an Idiom.
func (s *studyHarness) idiomMaterialFor(headword string) (domain.StudyMaterial, bool) {
	s.t.Helper()
	material, err := s.store.ListCurrentStudyMaterial(s.ctx, s.owner.ID, "de")
	require.NoError(s.t, err)
	for _, item := range material {
		if item.IsIdiom() && item.CanonicalLemma == headword {
			return item, true
		}
	}
	return domain.StudyMaterial{}, false
}

// A German Idiom whose sentence leaves out its placeholder still gets Study
// material: the placeholder is not required of the sentence, and it is not one
// of the matched words (ADR 0158 §3, ticket #3370).
func TestStudyPreparesGermanIdiomMaterialWhenTheSentenceOmitsThePlaceholder(t *testing.T) {
	t.Parallel()
	entry := germanArmIdiom()
	lookup := newFakeIdiomLookup(entry)
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), idioms: germanIdiomAvoidance(t, lookup, true)})
	book := s.seedBookSentence("reading", testutil.CorpusWord{Lemma: "arm", UPOS: "NOUN"}, germanArmSentence())
	s.buildIdiomCounts(book, lookup)
	s.startStudy()
	testutil.Eventually(t, 60*time.Second, "Idiom material to become ready", func() (bool, string) {
		item, ok := s.idiomMaterialFor(entry.Headword)
		return ok && item.State == domain.StudyMaterialReady, "the Idiom material is not ready yet"
	})

	item, ok := s.idiomMaterialFor(entry.Headword)
	require.True(t, ok)
	t.Run("the matched form leaves the placeholder out", func(t *testing.T) {
		require.Equal(t, "nimmt auf den Arm", item.TargetWord)
	})
	t.Run("the sentence is the one that omits the placeholder", func(t *testing.T) {
		require.Equal(t, "Er nimmt das Kind auf den Arm.", item.Sentence)
	})
	t.Run("the placeholder is absent from the matched words", func(t *testing.T) {
		require.Equal(t, []int{1, 4, 5, 6}, item.MatchedTokenOrdinals)
	})
}
