package fixtures

// Contract status: illustrative. A few canned dictionary entries for the
// browser harness; the real index is internal/dictionary.

import (
	"context"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// Dictionary is the fixture server's dictionary index: the entries of the
// words its Study batch offers, as the derived Wiktionary index stores them, so
// a browser test can see a Study card's forms line.
type Dictionary struct{}

var _ enrichment.LexicalProvider = Dictionary{}

// dictionaryEntries are keyed by language, canonical lemma and part of speech.
var dictionaryEntries = map[[3]string]enrichment.LexicalEntry{
	{"de", "haus", "NOUN"}: {
		Senses: []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "house", Gender: "Neut", Article: "das", Plural: "Häuser"}},
		Gender: "Neut", Article: "das", Plural: "Häuser",
	},
	{"de", "tisch", "NOUN"}: {
		Senses: []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "table", Gender: "Masc", Article: "der", Plural: "Tische"}},
		Gender: "Masc", Article: "der", Plural: "Tische",
	},
	{"de", "fenster", "NOUN"}: {
		Senses: []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "window", Gender: "Neut", Article: "das", Plural: "Fenster"}},
		Gender: "Neut", Article: "das", Plural: "Fenster",
	},
	// An Ancient Greek noun carries its head-template genitive and gender (ADR 0168).
	{"grc", "λόγος", "NOUN"}: {
		Senses:    []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "word"}},
		Genitives: []string{"λόγου"}, Genders: []string{"Masc"},
	},
	// An Ancient Greek adjective carries its head-template feminine and neuter (ADR 0171).
	{"grc", "ἀγαθός", "ADJ"}: {
		Senses:    []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "good"}},
		Feminines: []string{"ἀγαθή"}, Neuters: []string{"ἀγαθόν"},
	},
	// An Ancient Greek verb carries its principal parts after the present (ADR 0170).
	{"grc", "λύω", "VERB"}: {
		Senses:         []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "to loose"}},
		GreekVerbParts: []string{"λύσω", "ἔλυσα", "λέλυκα", "λέλυμαι", "ἐλύθην"},
	},
	{"it", "andare", "VERB"}: {
		Senses:         []enrichment.LexicalSense{{Source: "wiktionary", Kind: "meaning", Gloss: "to go"}},
		PrincipalParts: "vado · andai · andato · essere",
	},
}

func (Dictionary) Name() string    { return "kaikki" }
func (Dictionary) Version() string { return "fixture-v1" }

// Lookup returns the entry for the request's identity; any other word is not
// in the index.
func (Dictionary) Lookup(_ context.Context, request enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	key := [3]string{canonicalization.NormalizeLanguage(request.Language), strings.ToLower(strings.TrimSpace(request.CanonicalLemma)), strings.ToUpper(strings.TrimSpace(string(request.UPOS)))}
	entry, ok := dictionaryEntries[key]
	if !ok {
		return enrichment.LexicalEntry{}, false, nil
	}
	entry.Senses = enrichment.CloneLexicalSenses(entry.Senses)
	return entry, true, nil
}
