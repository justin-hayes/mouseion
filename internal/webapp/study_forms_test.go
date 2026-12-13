package webapp

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
)

func TestStudyFormsLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, language, headword string
		upos                     domain.UPOS
		entry                    enrichment.LexicalEntry
		want                     string
	}{
		{name: "German noun with article and plural", language: "de", upos: "NOUN", headword: "Krieg", entry: enrichment.LexicalEntry{Gender: "Masc", Article: "der", Plural: "Kriege"}, want: "der Krieg, die Kriege"},
		{name: "German feminine noun's plural article is die", language: "de", upos: "NOUN", headword: "Frau", entry: enrichment.LexicalEntry{Gender: "Fem", Article: "die", Plural: "Frauen"}, want: "die Frau, die Frauen"},
		{name: "German noun with article only", language: "de", upos: "NOUN", headword: "Krieg", entry: enrichment.LexicalEntry{Article: "der"}, want: "der Krieg"},
		{name: "German noun with plural only", language: "de", upos: "NOUN", headword: "Krieg", entry: enrichment.LexicalEntry{Plural: "Kriege"}, want: "Krieg, die Kriege"},
		{name: "German noun with nothing", language: "de", upos: "NOUN", headword: "Krieg", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "German Adjectival noun with a female equivalent", language: "de", upos: "NOUN", headword: "Adlige", entry: enrichment.LexicalEntry{AdjectivalNoun: true, HasFemaleEquivalent: true, Gender: "Masc", Article: "der", Plural: "Adlige"}, want: "der/die Adlige, ein Adliger, die Adligen"},
		{name: "German Adjectival noun without a female equivalent", language: "de", upos: "NOUN", headword: "Beamte", entry: enrichment.LexicalEntry{AdjectivalNoun: true, Gender: "Masc", Article: "der", Plural: "Beamte"}, want: "der Beamte, ein Beamter, die Beamten"},
		{name: "German Adjectival noun without a headword", language: "de", upos: "NOUN", headword: " ", entry: enrichment.LexicalEntry{AdjectivalNoun: true, HasFemaleEquivalent: true}, want: ""},
		{name: "German locale tag", language: "de-DE", upos: "NOUN", headword: "Haus", entry: enrichment.LexicalEntry{Article: "das", Plural: "Häuser"}, want: "das Haus, die Häuser"},
		{name: "German verb principal parts", language: "de", upos: "VERB", headword: "gehen", entry: enrichment.LexicalEntry{PrincipalParts: "geht · ging · gegangen"}, want: "geht, ging, gegangen"},
		{name: "German separable verb principal parts", language: "de", upos: "VERB", headword: "aufstehen", entry: enrichment.LexicalEntry{PrincipalParts: "steht auf · stand auf · aufgestanden"}, want: "steht auf, stand auf, aufgestanden"},
		{name: "German verb without principal parts", language: "de", upos: "VERB", headword: "regnen", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "German adjective", language: "de", upos: "ADJ", headword: "schnell", entry: enrichment.LexicalEntry{Article: "der", Plural: "x", PrincipalParts: "a · b · c"}, want: ""},
		{name: "Italian noun has no plural article", language: "it", upos: "NOUN", headword: "libro", entry: enrichment.LexicalEntry{Gender: "Masc", Article: "il", Plural: "libri"}, want: "il libro, libri"},
		{name: "Italian elided article joins the noun", language: "it", upos: "NOUN", headword: "albero", entry: enrichment.LexicalEntry{Gender: "Masc", Article: "l'", Plural: "alberi"}, want: "l'albero, alberi"},
		{name: "Italian noun with article only", language: "it", upos: "NOUN", headword: "libro", entry: enrichment.LexicalEntry{Article: "il"}, want: "il libro"},
		{name: "Italian noun without article", language: "it", upos: "NOUN", headword: "libro", entry: enrichment.LexicalEntry{Plural: "libri"}, want: "libro, libri"},
		{name: "Italian verb with auxiliary", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{PrincipalParts: "vado · andai · andato · essere"}, want: "vado, andai, andato (essere)"},
		{name: "Italian verb with two auxiliaries", language: "it", upos: "VERB", headword: "passare", entry: enrichment.LexicalEntry{PrincipalParts: "passo · passai · passato · essere/avere"}, want: "passo, passai, passato (essere/avere)"},
		{name: "Italian verb without auxiliary", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{PrincipalParts: "vado · andai · andato"}, want: "vado, andai, andato"},
		{name: "Italian verb without parts", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "Italian verb with too few parts", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{PrincipalParts: "vado · andai"}, want: ""},
		{name: "Italian verb with an empty part", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{PrincipalParts: "vado ·  · andato · essere"}, want: ""},
		{name: "Italian verb with too many parts", language: "it", upos: "VERB", headword: "andare", entry: enrichment.LexicalEntry{PrincipalParts: "a · b · c · d · e"}, want: ""},
		{name: "Greek masculine noun", language: "el", upos: "NOUN", headword: "πόλεμος", entry: enrichment.LexicalEntry{Gender: "Masc", Article: "ο", Plural: "πόλεμοι"}, want: "ο πόλεμος, οι πόλεμοι"},
		{name: "Greek feminine noun", language: "el", upos: "NOUN", headword: "οδός", entry: enrichment.LexicalEntry{Gender: "Fem", Article: "η", Plural: "οδοί"}, want: "η οδός, οι οδοί"},
		{name: "Greek neuter noun", language: "el", upos: "NOUN", headword: "βιβλίο", entry: enrichment.LexicalEntry{Gender: "Neut", Article: "το", Plural: "βιβλία"}, want: "το βιβλίο, τα βιβλία"},
		{name: "Greek noun of unknown gender", language: "el", upos: "NOUN", headword: "βιβλίο", entry: enrichment.LexicalEntry{Article: "το", Plural: "βιβλία"}, want: "το βιβλίο, βιβλία"},
		{name: "Greek noun with plural only", language: "el", upos: "NOUN", headword: "βιβλίο", entry: enrichment.LexicalEntry{Gender: "Neut", Plural: "βιβλία"}, want: "βιβλίο, τα βιβλία"},
		{name: "Greek verb with aorist and passive aorist", language: "el", upos: "VERB", headword: "γράφω", entry: enrichment.LexicalEntry{PrincipalParts: "έγραψα · γράφτηκα"}, want: "έγραψα, γράφτηκα"},
		{name: "Greek suppletive verb shows its aorist", language: "el", upos: "VERB", headword: "βλέπω", entry: enrichment.LexicalEntry{PrincipalParts: "είδα · ειδώθηκα"}, want: "είδα, ειδώθηκα"},
		{name: "Greek deponent verb shows its own aorist", language: "el", upos: "VERB", headword: "έρχομαι", entry: enrichment.LexicalEntry{PrincipalParts: "ήρθα"}, want: "ήρθα"},
		{name: "Greek verb without an aorist", language: "el", upos: "VERB", headword: "τρέμω", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "Greek verb with too many parts", language: "el", upos: "VERB", headword: "γράφω", entry: enrichment.LexicalEntry{PrincipalParts: "a · b · c"}, want: ""},
		{name: "Greek verb with an empty part", language: "el", upos: "VERB", headword: "γράφω", entry: enrichment.LexicalEntry{PrincipalParts: "έγραψα ·  "}, want: ""},
		{name: "French feminine consonant noun", language: "fr", upos: "NOUN", headword: "guerre", entry: enrichment.LexicalEntry{Gender: "Fem", Plural: "guerres"}, want: "la guerre, les guerres"},
		{name: "French masculine consonant noun", language: "fr", upos: "NOUN", headword: "livre", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "livres"}, want: "le livre, les livres"},
		{name: "French vowel noun elides and labels", language: "fr", upos: "NOUN", headword: "eau", entry: enrichment.LexicalEntry{Gender: "Fem", Plural: "eaux"}, want: "l'eau (f.), les eaux"},
		{name: "French accented vowel noun elides", language: "fr", upos: "NOUN", headword: "épée", entry: enrichment.LexicalEntry{Gender: "Fem", Plural: "épées"}, want: "l'épée (f.), les épées"},
		{name: "French ligature vowel noun elides", language: "fr", upos: "NOUN", headword: "œuf", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "œufs"}, want: "l'œuf (m.), les œufs"},
		{name: "French vowel noun without plural", language: "fr", upos: "NOUN", headword: "ami", entry: enrichment.LexicalEntry{Gender: "Masc"}, want: "l'ami (m.)"},
		{name: "French aspirated h takes le or la", language: "fr", upos: "NOUN", headword: "hache", entry: enrichment.LexicalEntry{Gender: "Fem", Plural: "haches", HStatus: "aspirated"}, want: "la hache, les haches"},
		{name: "French unmarked h is bare with a label", language: "fr", upos: "NOUN", headword: "homme", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "hommes"}, want: "homme (m.), les hommes"},
		{name: "French y-initial noun is bare with a label", language: "fr", upos: "NOUN", headword: "yaourt", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "yaourts"}, want: "yaourt (m.), les yaourts"},
		{name: "French invariable consonant noun repeats the headword", language: "fr", upos: "NOUN", headword: "prix", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "invariable"}, want: "le prix, les prix"},
		{name: "French invariable unmarked h noun", language: "fr", upos: "NOUN", headword: "héros", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "invariable"}, want: "héros (m.), les héros"},
		{name: "French noun without gender keeps the plural", language: "fr", upos: "NOUN", headword: "gens", entry: enrichment.LexicalEntry{Plural: "gens"}, want: "gens, les gens"},
		{name: "French noun with neither gender nor plural", language: "fr", upos: "NOUN", headword: "livre", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "French noun with a conflicting gender is bare", language: "fr", upos: "NOUN", headword: "livre", entry: enrichment.LexicalEntry{Gender: "Neut", Plural: "livres"}, want: "livre, les livres"},
		{name: "French acute-i vowel noun elides", language: "fr", upos: "NOUN", headword: "île", entry: enrichment.LexicalEntry{Gender: "Fem", Plural: "îles"}, want: "l'île (f.), les îles"},
		{name: "French verb taking être", language: "fr", upos: "VERB", headword: "venir", entry: enrichment.LexicalEntry{PrincipalParts: "venu · être"}, want: "venu (être)"},
		{name: "French verb taking avoir", language: "fr", upos: "VERB", headword: "prendre", entry: enrichment.LexicalEntry{PrincipalParts: "pris · avoir"}, want: "pris (avoir)"},
		{name: "French verb taking both auxiliaries", language: "fr", upos: "VERB", headword: "passer", entry: enrichment.LexicalEntry{PrincipalParts: "passé · avoir/être"}, want: "passé (avoir/être)"},
		{name: "French verb without forms", language: "fr", upos: "VERB", headword: "aller", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "French verb with only a participle", language: "fr", upos: "VERB", headword: "aller", entry: enrichment.LexicalEntry{PrincipalParts: "allé"}, want: ""},
		{name: "French verb with an empty auxiliary", language: "fr", upos: "VERB", headword: "aller", entry: enrichment.LexicalEntry{PrincipalParts: "allé ·  "}, want: ""},
		{name: "French verb ignores a noun's forms", language: "fr", upos: "VERB", headword: "venir", entry: enrichment.LexicalEntry{Gender: "Masc", Plural: "venus"}, want: ""},
		{name: "Ancient Greek noun", language: "grc", upos: "NOUN", headword: "λόγος", entry: enrichment.LexicalEntry{Gender: "Masc", Article: "ὁ", Plural: "λόγοι"}, want: ""},
		{name: "Ancient Greek noun with genitive and gender", language: "grc", upos: "NOUN", headword: "λόγος", entry: enrichment.LexicalEntry{Genitives: []string{"λόγου"}, Genders: []string{"Masc"}}, want: "λόγος, λόγου, ὁ"},
		{name: "Ancient Greek feminine noun", language: "grc", upos: "NOUN", headword: "χώρα", entry: enrichment.LexicalEntry{Genitives: []string{"χώρας"}, Genders: []string{"Fem"}}, want: "χώρα, χώρας, ἡ"},
		{name: "Ancient Greek neuter noun", language: "grc", upos: "NOUN", headword: "ἔργον", entry: enrichment.LexicalEntry{Genitives: []string{"ἔργου"}, Genders: []string{"Neut"}}, want: "ἔργον, ἔργου, τό"},
		{name: "Ancient Greek noun without gender", language: "grc", upos: "NOUN", headword: "λόγος", entry: enrichment.LexicalEntry{Genitives: []string{"λόγου"}}, want: "λόγος, λόγου"},
		{name: "Ancient Greek noun without genitive", language: "grc", upos: "NOUN", headword: "λόγος", entry: enrichment.LexicalEntry{Genders: []string{"Masc"}}, want: "λόγος, ὁ"},
		{name: "Ancient Greek noun with neither", language: "grc", upos: "NOUN", headword: "λόγος", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "Ancient Greek noun with several genitives", language: "grc", upos: "NOUN", headword: "σκῦλος", entry: enrichment.LexicalEntry{Genitives: []string{"σκύλεος", "σκύλους"}, Genders: []string{"Neut"}}, want: "σκῦλος, σκύλεος / σκύλους, τό"},
		{name: "Ancient Greek common-gender noun", language: "grc", upos: "NOUN", headword: "παῖς", entry: enrichment.LexicalEntry{Genitives: []string{"παιδός"}, Genders: []string{"Masc", "Fem"}}, want: "παῖς, παιδός, ὁ, ἡ"},
		{name: "Ancient Greek plural-only noun takes the plural article", language: "grc", upos: "NOUN", headword: "Ἀθῆναι", entry: enrichment.LexicalEntry{Genitives: []string{"Ἀθηνῶν"}, Genders: []string{"Fem"}, PluralOnly: true}, want: "Ἀθῆναι, Ἀθηνῶν, αἱ"},
		{name: "Ancient Greek plural-only neuter noun", language: "grc", upos: "NOUN", headword: "πυρά", entry: enrichment.LexicalEntry{Genitives: []string{"πυρῶν"}, Genders: []string{"Neut"}, PluralOnly: true}, want: "πυρά, πυρῶν, τά"},
		{name: "Ancient Greek verb ignores the noun and German fields", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{Genitives: []string{"x"}, Genders: []string{"Masc"}, PrincipalParts: "a · b · c"}, want: ""},
		{name: "Ancient Greek verb with every part", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{GreekVerbParts: []string{"λύσω", "ἔλυσα", "λέλυκα", "λέλυμαι", "ἐλύθην"}}, want: "λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην"},
		{name: "Ancient Greek verb with missing parts keeps every slot", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{GreekVerbParts: []string{"λύσω", "ἔλυσα", "", "", "ἐλύθην"}}, want: "λύω · λύσω · ἔλυσα · — · — · ἐλύθην"},
		{name: "Ancient Greek verb with one part", language: "grc", upos: "VERB", headword: "ἀκούω", entry: enrichment.LexicalEntry{GreekVerbParts: []string{"", "", "ἀκήκοα", "", ""}}, want: "ἀκούω · — · — · ἀκήκοα · — · —"},
		{name: "Ancient Greek verb with no part has no line", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{GreekVerbParts: []string{"", " ", "", "", ""}}, want: ""},
		{name: "Ancient Greek verb with no data has no line", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "Ancient Greek verb with a short list pads the rest", language: "grc", upos: "VERB", headword: "λύω", entry: enrichment.LexicalEntry{GreekVerbParts: []string{"λύσω"}}, want: "λύω · λύσω · — · — · — · —"},
		{name: "Ancient Greek three-ending adjective", language: "grc", upos: "ADJ", headword: "ἀγαθός", entry: enrichment.LexicalEntry{Feminines: []string{"ἀγαθή"}, Neuters: []string{"ἀγαθόν"}}, want: "ἀγαθός, ἀγαθή, ἀγαθόν"},
		{name: "Ancient Greek adjective with a short feminine and neuter", language: "grc", upos: "ADJ", headword: "μέγας", entry: enrichment.LexicalEntry{Feminines: []string{"μεγάλη"}, Neuters: []string{"μέγα"}}, want: "μέγας, μεγάλη, μέγα"},
		{name: "Ancient Greek two-ending adjective", language: "grc", upos: "ADJ", headword: "ἄδικος", entry: enrichment.LexicalEntry{Neuters: []string{"ἄδικον"}}, want: "ἄδικος, ἄδικον"},
		{name: "Ancient Greek adjective alternatives are joined", language: "grc", upos: "ADJ", headword: "ἅλιος", entry: enrichment.LexicalEntry{Feminines: []string{"ἁλία", "ἁλίη"}, Neuters: []string{"ἅλιον"}}, want: "ἅλιος, ἁλία / ἁλίη, ἅλιον"},
		{name: "Ancient Greek adjective without a neuter", language: "grc", upos: "ADJ", headword: "καλός", entry: enrichment.LexicalEntry{Feminines: []string{"καλή"}}, want: ""},
		{name: "Ancient Greek adjective without an entry", language: "grc", upos: "ADJ", headword: "καλός", entry: enrichment.LexicalEntry{}, want: ""},
		{name: "Ancient Greek adjective ignores a noun's forms", language: "grc", upos: "ADJ", headword: "καλός", entry: enrichment.LexicalEntry{Genitives: []string{"x"}, Genders: []string{"Masc"}}, want: ""},
		{name: "Modern Greek adjective", language: "el", upos: "ADJ", headword: "καλός", entry: enrichment.LexicalEntry{Feminines: []string{"καλή"}, Neuters: []string{"καλό"}}, want: ""},
		{name: "Latin adjective", language: "la", upos: "ADJ", headword: "bonus", entry: enrichment.LexicalEntry{Feminines: []string{"bona"}, Neuters: []string{"bonum"}}, want: ""},
		{name: "Ancient Greek proper noun", language: "grc", upos: "PROPN", headword: "Σωκράτης", entry: enrichment.LexicalEntry{Genitives: []string{"Σωκράτους"}, Genders: []string{"Masc"}}, want: ""},
		{name: "Latin noun", language: "la", upos: "NOUN", headword: "bellum", entry: enrichment.LexicalEntry{Gender: "Neut", Plural: "bella"}, want: ""},
		{name: "blank fields are missing", language: "de", upos: "NOUN", headword: "Krieg", entry: enrichment.LexicalEntry{Article: "  ", Plural: " "}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, studyFormsLine(tt.language, tt.upos, tt.headword, tt.entry))
		})
	}
}

// formsLexicon answers loadCardForms's lookup with one entry, and records the
// request it was asked.
type formsLexicon struct {
	entry   enrichment.LexicalEntry
	found   bool
	err     error
	request *enrichment.LexicalLookupRequest
}

func (formsLexicon) Name() string    { return "kaikki" }
func (formsLexicon) Version() string { return "fixture-v1" }
func (l formsLexicon) Lookup(_ context.Context, request enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	if l.request != nil {
		*l.request = request
	}
	return l.entry, l.found, l.err
}

func TestLoadCardFormsReadsTheDictionaryIndex(t *testing.T) {
	t.Parallel()
	krieg := domain.StudyProgress{StudyItem: domain.WordItem("de", "krieg", "NOUN", "")}
	entry := enrichment.LexicalEntry{Gender: "Masc", Article: "der", Plural: "Kriege"}
	load := func(lexical enrichment.LexicalProvider, progress domain.StudyProgress) cardFace {
		face := newCardFace("de", progress, "Die Männer fielen im Krieg.", "Krieg", "", nil, true)
		(&Handler{services: Services{Dictionary: lexical}}).loadCardForms(t.Context(), "de", progress, &face)
		return face
	}

	t.Run("a found entry gives the forms line under the card's identity", func(t *testing.T) {
		t.Parallel()
		var request enrichment.LexicalLookupRequest
		face := load(formsLexicon{entry: entry, found: true, request: &request}, krieg)
		require.Equal(t, "der Krieg, die Kriege", face.Forms)
		require.Equal(t, enrichment.LexicalLookupRequest{Language: "de", CanonicalLemma: "krieg", UPOS: "NOUN", TargetWord: "Krieg", RepresentativeSentence: "Die Männer fielen im Krieg."}, request)
	})
	t.Run("a Modern Greek verb shows its aorist", func(t *testing.T) {
		t.Parallel()
		progress := domain.StudyProgress{StudyItem: domain.WordItem("el", "γράφω", "VERB", "")}
		face := newCardFace("el", progress, "Γράφω ένα γράμμα.", "Γράφω", "", nil, true)
		lexical := formsLexicon{entry: enrichment.LexicalEntry{PrincipalParts: "έγραψα · γράφτηκα"}, found: true}
		(&Handler{services: Services{Dictionary: lexical}}).loadCardForms(t.Context(), "el", progress, &face)
		require.Equal(t, "έγραψα, γράφτηκα", face.Forms)
	})
	t.Run("no dictionary index leaves the line off", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, load(nil, krieg).Forms)
	})
	t.Run("no matching entry leaves the line off", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, load(formsLexicon{entry: entry}, krieg).Forms)
	})
	t.Run("a failed lookup leaves the line off", func(t *testing.T) {
		t.Parallel()
		require.Empty(t, load(formsLexicon{entry: entry, found: true, err: errors.New("index gone")}, krieg).Forms)
	})
	t.Run("an Idiom is never looked up", func(t *testing.T) {
		t.Parallel()
		var request enrichment.LexicalLookupRequest
		idiom := domain.StudyProgress{}
		idiom.ItemKind, idiom.Language, idiom.CanonicalLemma = domain.StudyItemIdiom, "de", "ins gras beißen"
		require.Empty(t, load(formsLexicon{entry: entry, found: true, request: &request}, idiom).Forms)
		require.Empty(t, request.CanonicalLemma)
	})
	t.Run("a part of speech without a rule is never looked up", func(t *testing.T) {
		t.Parallel()
		var request enrichment.LexicalLookupRequest
		adjective := domain.StudyProgress{StudyItem: domain.WordItem("de", "schnell", "ADJ", "")}
		require.Empty(t, load(formsLexicon{entry: entry, found: true, request: &request}, adjective).Forms)
		require.Empty(t, request.CanonicalLemma)
	})
}

// TestLoadCardFormsShowsAFrenchVerbsForms holds the French verb rule end to
// end: the card is looked up and shows the past participle and auxiliary.
func TestLoadCardFormsShowsAFrenchVerbsForms(t *testing.T) {
	t.Parallel()
	progress := domain.StudyProgress{StudyItem: domain.WordItem("fr", "venir", "VERB", "")}
	var request enrichment.LexicalLookupRequest
	lexicon := formsLexicon{
		entry:   enrichment.LexicalEntry{PrincipalParts: "venu · être"},
		found:   true,
		request: &request,
	}
	face := newCardFace("fr", progress, "Il est venu hier.", "venu", "", nil, true)
	(&Handler{services: Services{Dictionary: lexicon}}).loadCardForms(t.Context(), "fr", progress, &face)
	require.Equal(t, "venu (être)", face.Forms)
	require.Equal(t, enrichment.LexicalLookupRequest{Language: "fr", CanonicalLemma: "venir", UPOS: "VERB", TargetWord: "venu", RepresentativeSentence: "Il est venu hier."}, request)
}

func TestStudyCardShowsTheFormsLineOnTheAnswerSide(t *testing.T) {
	t.Parallel()
	const line = `<dd class="study-card__pos">Noun<span aria-hidden="true"> · </span><span class="study-card__forms" data-study-forms lang="de">der Krieg, die Kriege</span></dd>`

	t.Run("after the part of speech once the answer shows", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.Forms = "der Krieg, die Kriege"
		require.Contains(t, renderStudyPage(t, view), line)
	})
	t.Run("inside the hidden answer before it is revealed", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.Card.Forms, view.Card.ShowAnswer = "der Krieg, die Kriege", false
		page := renderStudyPage(t, view)
		back := strings.Index(page, `<div class="study-card__back" data-study-answer hidden>`)
		require.GreaterOrEqual(t, back, 0, "the answer side is hidden")
		require.Greater(t, strings.Index(page, line), back, "the line sits in the hidden answer side")
		require.Less(t, strings.Index(page, `class="study-card__front"`), back)
		require.NotContains(t, page[:back], "data-study-forms", "the question side shows no forms")
	})
	t.Run("a card without forms keeps the plain part of speech", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		require.Contains(t, page, `<dd class="study-card__pos">Noun</dd>`)
		require.NotContains(t, page, "data-study-forms")
	})
}

func TestStudyShowsWiktionaryWhenTheCardShowsForms(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	withForms := studySessionCardView()
	withForms.Card.Forms = "der Krieg, die Kriege"
	for _, tc := range []struct {
		name string
		view studyPageView
		want bool
	}{
		{"a word card without forms credits no Wiktionary", studySessionCardView(), false},
		{"a card with forms credits Wiktionary", withForms, true},
		{"no card and no Idiom credits none", studyPageView{Language: "de"}, false},
		{"the Idiom condition is unchanged", studyPageView{Language: "de", IdiomsInStudy: true}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, h.studyShowsWiktionary(tc.view))
		})
	}
}

// TestLoadCardFormsFollowsTheSentencesSense holds that a homograph's forms
// follow the sense the card's sentence favours in the real dictionary index:
// "Die See ist tief und salzig." is the sea, not the lake.
func TestLoadCardFormsFollowsTheSentencesSense(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL); CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos)); INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'); INSERT INTO entries VALUES ('de', 'see', 'NOUN', '[{"Gloss":"lake","Gender":"Masc","Article":"der","Plural":"Seen"},{"Gloss":"sea","Topics":["tief","salzig"],"Gender":"Fem","Article":"die","Plural":"Meere"}]', 'Masc', 'der', 'Seen', '', '')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	index, err := dictionary.OpenIndex(t.Context(), path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, index.Close()) })

	progress := domain.StudyProgress{StudyItem: domain.WordItem("de", "see", "NOUN", "")}
	face := newCardFace("de", progress, "Die See ist tief und salzig.", "See", "", nil, true)
	(&Handler{services: Services{Dictionary: index}}).loadCardForms(t.Context(), "de", progress, &face)
	require.Equal(t, "die See, die Meere", face.Forms)
}
