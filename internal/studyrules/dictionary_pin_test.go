package studyrules

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/assert"
)

type pinnedGreekLexicon struct{ pin string }

func (*pinnedGreekLexicon) Name() string    { return "stub" }
func (*pinnedGreekLexicon) Version() string { return "stub-v1" }
func (*pinnedGreekLexicon) Lookup(context.Context, enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	return enrichment.LexicalEntry{}, false, nil
}

func (l *pinnedGreekLexicon) AncientGreekLSJPin() string { return l.pin }

type pinnedLatinLexicon struct{}

func (*pinnedLatinLexicon) Name() string    { return "stub" }
func (*pinnedLatinLexicon) Version() string { return "stub-v1" }
func (*pinnedLatinLexicon) Lookup(context.Context, enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	return enrichment.LexicalEntry{}, false, nil
}

func (*pinnedLatinLexicon) LatinLSPin() string { return " ls-pin-1 " }

func TestDictionaryPinIsTheLoadedIndexsPinForThePoliciesDictionary(t *testing.T) {
	lexicon := &pinnedGreekLexicon{pin: " lsj-pin-1 "}
	assert.Equal(t, "lsj-pin-1", DictionaryPin(lexicon, cardpolicy.For("grc")))
	assert.Empty(t, DictionaryPin(lexicon, cardpolicy.For("la")), "an index that does not say has no pin")
	assert.Empty(t, DictionaryPin(lexicon, cardpolicy.For("de")), "a modern language has no dictionary")
	assert.Empty(t, DictionaryPin(nil, cardpolicy.For("grc")))
}

func TestDictionaryPinOfLatinIsTheLewisAndShortPin(t *testing.T) {
	assert.Equal(t, "ls-pin-1", DictionaryPin(&pinnedLatinLexicon{}, cardpolicy.For("la")))
	assert.Empty(t, DictionaryPin(&pinnedLatinLexicon{}, cardpolicy.For("grc")), "Greek reads LSJ's pin, which this index does not give")
}
