package study

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func germanNoun(lemma string) domain.StudyItem { return domain.WordItem("de", lemma, "NOUN", "") }

func candidates(lemmas ...string) []domain.StudyCandidate {
	out := make([]domain.StudyCandidate, 0, len(lemmas))
	for _, lemma := range lemmas {
		out = append(out, domain.StudyCandidate{StudyItem: germanNoun(lemma), Occurrences: 1})
	}
	return out
}

func acquiring() map[string]domain.StudyStatus {
	return map[string]domain.StudyStatus{"de": domain.StudyStatusAcquiring}
}

// materialAt is a word's ready material whose source sentence sits at the given
// Book-absolute offsets of the Book's current analysis. current is what the
// current analysis holds for it.
func materialAt(item domain.StudyItem, id string, start, end int64) (domain.StudyMaterial, persistence.StudyMaterialSentence) {
	source := domain.StudyOccurrenceRef{BookID: "reading", AnalysisRunID: "run-1", CorpusID: "corpus-1", UnitID: "unit", StartOffset: start, EndOffset: end}
	material := domain.StudyMaterial{
		ID: id, StudyItem: item, State: domain.StudyMaterialReady, Sentence: "Das Haus.",
		BookID: source.BookID, AnalysisRunID: source.AnalysisRunID, CorpusID: source.CorpusID,
	}
	sentence := persistence.StudyMaterialSentence{
		Source: source, Current: source, CurrentBookStartOffset: start, CurrentSentence: material.Sentence,
		EffectiveLemma: item.CanonicalLemma, UPOS: item.UPOS,
	}
	return material, sentence
}

// The floor holds before every new-word tier: a word below the Study frequency
// floor is never prepared, while a common word is (ADR 0160).
func TestPlanningNeverPreparesAWordBelowTheFrequencyFloor(t *testing.T) {
	t.Parallel()
	table := domain.StudyFrequencyTable{"affe": 5.0, "haus": 5.0, "kabeljau": 2.7, "zisterne": 2.7, "bockshorn": 2.1}
	words := []string{"kabeljau", "affe", "zisterne", "bockshorn", "haus"}

	t.Run("a word below the floor is left out", func(t *testing.T) {
		t.Parallel()
		store := &planStore{stream: domain.StudyStream{Candidates: candidates(words...)}, statuses: acquiring(), table: table}
		service, _ := newPlanner(t, store)

		plan(t, service)

		assert.ElementsMatch(t, []string{"affe", "haus"}, store.lemmas())
		assert.Equal(t, 2, store.committed(), "each reservation commits with its job")
	})
	t.Run("a language with no frequency table keeps every word", func(t *testing.T) {
		t.Parallel()
		store := &planStore{stream: domain.StudyStream{Candidates: candidates(words...)}, statuses: acquiring()}
		service, _ := newPlanner(t, store)

		plan(t, service)

		assert.ElementsMatch(t, words, store.lemmas())
	})
	t.Run("only an Acquiring language plans new words", func(t *testing.T) {
		t.Parallel()
		store := &planStore{
			stream:   domain.StudyStream{Candidates: candidates(words...)},
			statuses: map[string]domain.StudyStatus{"de": domain.StudyStatusMaintaining}, table: table,
		}
		service, _ := newPlanner(t, store)

		plan(t, service)

		assert.Empty(t, store.lemmas())
	})
}

// A word prepared from a Book's Read text whose sentence now lies outside Read
// text has that material superseded and is prepared again from Read text, like
// an Idiom whose sentence lies outside Read text (ADR 0159 §4, ADR 0196 §3).
func TestPlanningSupersedesMaterialOutsideReadTextAndPreparesAgain(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	material, sentence := materialAt(haus, "m1", 100, 110)
	outside := []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 50}}}}
	newStore := func() *planStore {
		return &planStore{
			stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
			material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
			read: outside,
		}
	}

	t.Run("a word not in study is prepared again from Read text", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		service, client := newPlanner(t, store)

		plan(t, service)

		assert.Equal(t, []string{"m1"}, store.superseded, "the unread material is replaced")
		assert.Equal(t, []string{"haus"}, store.lemmas(), "and prepared again")
		assert.Len(t, client.jobs, 1)
	})
	t.Run("a word in study keeps its material", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		store.progress = []domain.StudyProgress{{StudyItem: haus}}
		service, client := newPlanner(t, store)

		plan(t, service)

		assert.Empty(t, store.superseded, "the no-spoiler rule never supersedes in-study material")
		assert.Empty(t, client.jobs)
	})
	t.Run("material inside Read text is left alone", func(t *testing.T) {
		t.Parallel()
		store := newStore()
		store.read = []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}}}
		service, _ := newPlanner(t, store)

		plan(t, service)

		assert.Empty(t, store.superseded)
	})
}

// Ready material not yet introduced whose current occurrence is a separable
// particle is superseded, and the word is prepared again like a new word
// (ADR 0154 §2, ADR 0180 §1).
func TestPlanningReplacesUnintroducedMaterialOnAParticle(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, sentence := materialAt(fort, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		stream:    domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses:  acquiring(),
		material:  []domain.StudyMaterial{material},
		sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:      []domain.StudyBookReadText{wholeBook("reading")},
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []string{"m1"}, store.superseded, "the particle material is replaced")
	assert.Equal(t, []string{"fort"}, store.lemmas(), "and prepared again like a new word")
	assert.Len(t, client.jobs, 1)
}

// A word in study keeps its material even when its current occurrence is a
// separable particle; its correction check owns it (ADR 0154 §3).
func TestPlanningKeepsMaterialOfAWordInStudyOnAParticle(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, sentence := materialAt(fort, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		stream:    domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses:  acquiring(),
		progress:  []domain.StudyProgress{{StudyItem: fort, MaterialID: "m1"}},
		material:  []domain.StudyMaterial{material},
		sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:      []domain.StudyBookReadText{wholeBook("reading")},
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.superseded, "a word in study is not superseded here")
	assert.Empty(t, client.jobs)
}

// A word the learner starts between the planner's progress snapshot and the
// conditional write keeps its particle material; the correction check owns it
// (spec #4401).
func TestPlanningKeepsMaterialOfAWordIntroducedDuringPlanningOnAParticle(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, sentence := materialAt(fort, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		stream:            domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses:          acquiring(),
		material:          []domain.StudyMaterial{material},
		sentences:         map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:              []domain.StudyBookReadText{wholeBook("reading")},
		introducedAtWrite: []domain.StudyItem{fort},
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.superseded, "material of a word introduced meanwhile is kept")
	assert.Empty(t, store.lemmas(), "the word is not prepared again as a new word")
	assert.Empty(t, client.jobs)
}

// An Idiom's current occurrence being ineligible does not replace its material
// here: occurrence eligibility judges vocabulary identities, not an Idiom's
// matched words.
func TestPlanningKeepsAnIdiomMaterialOnAParticle(t *testing.T) {
	t.Parallel()
	idiom := domain.IdiomItem("de", "mit dem haus")
	material, sentence := materialAt(idiom, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		statuses:  acquiring(),
		material:  []domain.StudyMaterial{material},
		sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:      []domain.StudyBookReadText{wholeBook("reading")},
	}
	service, client := newPlanner(t, store)
	service.WithIdioms(switchOn(&fakeIdiomIndex{}))

	plan(t, service)

	assert.Empty(t, store.superseded, "an Idiom keeps its material")
	assert.Empty(t, client.jobs)
}

// Material whose occurrence the current analysis does not hold keeps today's
// behaviour, even though the zero-value occurrence would fail eligibility.
func TestPlanningKeepsMaterialTheCurrentAnalysisDoesNotHold(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, _ := materialAt(fort, "m1", 0, 10)
	store := &planStore{
		stream:   domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses: acquiring(),
		material: []domain.StudyMaterial{material},
		read:     []domain.StudyBookReadText{wholeBook("reading")},
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.superseded, "material the current analysis does not hold is kept")
	assert.Empty(t, client.jobs)
}

// A failed particle material supersede fails planning so River retries it.
func TestPlanningReportsAFailedParticleMaterialSupersede(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, sentence := materialAt(fort, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		stream:       domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses:     acquiring(),
		material:     []domain.StudyMaterial{material},
		sentences:    map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:         []domain.StudyBookReadText{wholeBook("reading")},
		supersedeErr: errors.New("database down"),
	}
	service, _ := newPlanner(t, store)

	err := service.PlanPreparation(t.Context(), "owner", "de")
	require.Error(t, err, "planning fails so River retries")
}

// A particle material another request replaced meanwhile is dropped, and the
// word is prepared again like any other new word; no error fails the plan.
func TestPlanningDropsAWordWhoseParticleMaterialWasReplacedMeanwhile(t *testing.T) {
	t.Parallel()
	fort := domain.WordItem("de", "fort", "ADV", "")
	material, sentence := materialAt(fort, "m1", 0, 10)
	sentence.Dependency = domain.SeparablePrefixDependency
	store := &planStore{
		stream:       domain.StudyStream{Candidates: []domain.StudyCandidate{{StudyItem: fort, Occurrences: 1}}},
		statuses:     acquiring(),
		material:     []domain.StudyMaterial{material},
		sentences:    map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read:         []domain.StudyBookReadText{wholeBook("reading")},
		supersedeErr: domain.ErrNotFound,
	}
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.superseded)
	assert.Equal(t, []string{"fort"}, store.lemmas(), "the word is prepared again like a new word")
	assert.Len(t, client.jobs, 1)
}

// A waiting word is not queued again while the language's Read text and current
// analyses are unchanged; changed reading evidence queues it once more and the
// retry counts as in progress (spec #3261, issues #3314, #3315).
func TestPlanningDoesNotRetryAWaitingWordWhileTheReadingEvidenceIsUnchanged(t *testing.T) {
	t.Parallel()
	read := []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 10}}}}
	analyses := []domain.StudyAnalysisRef{{BookID: "reading", AnalysisRunID: "run-1", CorpusID: "corpus-1"}}
	waiting := domain.StudyMaterial{
		ID: "m1", StudyItem: germanNoun("zukunft"), State: domain.StudyMaterialPending,
		ReadingEvidenceFingerprint: readingEvidence{readText: readText(read), analyses: analyses}.fingerprint(),
	}
	store := &planStore{
		stream: domain.StudyStream{Candidates: candidates("zukunft")}, statuses: acquiring(),
		material: []domain.StudyMaterial{waiting}, read: read, analyses: analyses,
	}
	service, client := newPlanner(t, store)

	for range 3 {
		plan(t, service)
	}
	require.Empty(t, client.jobs, "later plans queue nothing while the reading is unchanged")
	require.Empty(t, store.clearedEvidence)

	store.read = []domain.StudyBookReadText{{BookID: "reading", Ranges: []domain.StudyReadRange{{Start: 0, End: 20}}}}
	plan(t, service)

	assert.Equal(t, []string{"m1"}, store.inserted, "the moved position queues the word's own record once")
	assert.Equal(t, []string{"m1"}, store.clearedEvidence, "a queued retry counts as in progress, not as waiting")
	assert.Empty(t, store.reservedWords, "no second record is reserved")
	assert.Equal(t, 1, store.committed())
}

// A word omitted for having no dictionary entry is prepared again only after the
// dictionary's pin changes; every other omission stays skipped (#2775).
func TestPlanningRetriesANoDictionaryEntryWordOnlyWhenTheDictionaryPinChanges(t *testing.T) {
	t.Parallel()
	noEntry := domain.StudyMaterial{
		ID: "buch-material", StudyItem: germanNoun("buch"), State: domain.StudyMaterialUnpreparable,
		OmissionReason: domain.StudyOmissionNoDictionaryEntry, OmissionDictionaryPin: "pin-1",
	}
	meaning := domain.StudyMaterial{
		ID: "schule-material", StudyItem: germanNoun("schule"), State: domain.StudyMaterialUnpreparable,
		OmissionReason: domain.StudyOmissionMeaning,
	}
	store := &planStore{
		stream: domain.StudyStream{Candidates: candidates("buch", "schule")}, statuses: acquiring(),
		material: []domain.StudyMaterial{noEntry, meaning},
	}
	pin := "pin-1"
	service, client := newPlanner(t, store)
	service.WithDictionaryPin(func(string) string { return pin })

	plan(t, service)
	assert.Empty(t, store.reopened, "with the pin unchanged the word is not retried")
	assert.Empty(t, client.jobs)

	pin = "pin-2"
	plan(t, service)

	assert.Equal(t, []string{"buch-material"}, store.reopened, "after the pin changes the word is reopened")
	assert.Equal(t, []string{"buch-material"}, store.inserted, "and prepared again on the same record")
	assert.Empty(t, store.reservedWords)
}

// An Analysis update that leaves the sentence as it was moves a word's material
// onto the new run, whether the word is in study or not, and starts no refresh.
func TestPlanningMovesUnchangedMaterialOntoTheNewAnalysisRun(t *testing.T) {
	t.Parallel()
	haus := germanNoun("haus")
	for name, inStudy := range map[string]bool{"a word in study": true, "a word not yet introduced": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			material, sentence := materialAt(haus, "m1", 0, 10)
			sentence.Current.AnalysisRunID, sentence.Current.CorpusID = "run-2", "corpus-2"
			store := &planStore{
				stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
				material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
				read: []domain.StudyBookReadText{wholeBook("reading")},
			}
			if inStudy {
				store.progress = []domain.StudyProgress{{StudyItem: haus, MaterialID: "m1"}}
			}
			service, client := newPlanner(t, store)

			plan(t, service)

			assert.Equal(t, sentence.Current, store.relocated["m1"], "its source names the occurrence in the new run")
			assert.Empty(t, store.superseded, "the material is kept")
			assert.Empty(t, store.reservedRefreshes)
			assert.Empty(t, client.jobs, "no provider job is queued")
		})
	}
}

// An Analysis update that changes the sentence prepares a word not yet
// introduced again from the changed sentence, as a new word.
func TestPlanningRepreparesAWordNotYetIntroducedWhoseSentenceChanged(t *testing.T) {
	t.Parallel()
	haus, buch := germanNoun("haus"), germanNoun("buch")
	changed, changedSentence := materialAt(haus, "m-haus", 0, 10)
	changedSentence.Current.AnalysisRunID = "run-2"
	changedSentence.CurrentSentence = "Gestern war Anna nicht mit dem haus da."
	same, sameSentence := materialAt(buch, "m-buch", 20, 30)
	store := &planStore{
		stream: domain.StudyStream{Candidates: candidates("haus", "buch")}, statuses: acquiring(),
		material:  []domain.StudyMaterial{changed, same},
		sentences: map[string]persistence.StudyMaterialSentence{"m-haus": changedSentence, "m-buch": sameSentence},
		read:      []domain.StudyBookReadText{wholeBook("reading")},
	}
	service, _ := newPlanner(t, store)

	plan(t, service)

	assert.Equal(t, []string{"m-haus"}, store.superseded, "only the changed sentence's material is replaced")
	assert.Equal(t, []string{"haus"}, store.lemmas(), "and prepared again")
	assert.Empty(t, store.reservedRefreshes, "refreshing a word not yet introduced reserves no refresh")
}

// refreshFixture is a word in study whose ready material's sentence an Analysis
// update changed.
func refreshFixture() (*planStore, domain.StudyOccurrenceRef) {
	haus := germanNoun("haus")
	material, sentence := materialAt(haus, "m1", 0, 10)
	sentence.Current.AnalysisRunID = "run-2"
	sentence.CurrentSentence = "Gestern war Anna nicht mit dem haus da."
	return &planStore{
		stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(),
		progress: []domain.StudyProgress{{StudyItem: haus, MaterialID: "m1"}},
		material: []domain.StudyMaterial{material}, sentences: map[string]persistence.StudyMaterialSentence{"m1": sentence},
		read: []domain.StudyBookReadText{wholeBook("reading")},
	}, sentence.Current
}

func TestPlanningStartsARefreshForAWordInStudyWhoseSentenceChanged(t *testing.T) {
	t.Parallel()
	store, current := refreshFixture()
	service, _ := newPlanner(t, store)

	plan(t, service)

	require.Len(t, store.reservedRefreshes, 1)
	assert.Equal(t, reservedRefresh{identity: germanNoun("haus"), refreshOf: "m1", ref: current}, store.reservedRefreshes[0])
	assert.Equal(t, []string{"refresh-haus"}, store.inserted, "the refresh's job is queued with it")
	assert.Equal(t, 1, store.committed())
	assert.Empty(t, store.superseded, "the earlier material stays current until the replacement is ready")
}

// An occurrence the current evidence no longer resolves to the word starts no
// refresh: the correction flow owns it, and a replacement in flight is dropped.
func TestPlanningStartsNoRefreshForAnExcludedOccurrence(t *testing.T) {
	t.Parallel()
	store, _ := refreshFixture()
	sentence := store.sentences["m1"]
	sentence.Excluded = true
	store.sentences["m1"] = sentence
	service, client := newPlanner(t, store)

	plan(t, service)

	assert.Empty(t, store.reservedRefreshes, "an excluded occurrence starts no refresh")
	assert.Empty(t, client.jobs)
	assert.Empty(t, store.discardedRefresh, "no refresh was in flight")

	store.refreshes = []domain.StudyRefresh{{ID: "r1", MaterialID: "m1", State: domain.StudyMaterialPending}}
	plan(t, service)
	assert.Equal(t, []string{"r1"}, store.discardedRefresh, "a replacement already in flight is discarded")
}

// A sentence the learner retired as an unsuitable context starts no refresh and
// discards one already in flight; the earlier material stays.
func TestPlanningStartsNoRefreshForARetiredSentence(t *testing.T) {
	t.Parallel()
	store, current := refreshFixture()
	store.retired = []domain.StudyOccurrenceRef{current}
	service, client := newPlanner(t, store)

	plan(t, service)
	assert.Empty(t, store.reservedRefreshes)
	assert.Empty(t, client.jobs)
	assert.Empty(t, store.discardedRefresh)

	store.refreshes = []domain.StudyRefresh{{ID: "r1", MaterialID: "m1", State: domain.StudyMaterialPending}}
	plan(t, service)
	assert.Equal(t, []string{"r1"}, store.discardedRefresh, "the in-flight replacement can never be used")
	assert.Empty(t, store.reservedRefreshes)
}

// A refresh already in flight is decided by its state and the evidence it was
// made against: an outdated one is replaced, a failed one is only tried again
// on new evidence or a new dictionary, and the earlier card stays throughout.
func TestPlanningDecidesAnInFlightRefreshByItsStateAndEvidence(t *testing.T) {
	t.Parallel()
	_, current := refreshFixture()
	same := domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{current})
	stale := domain.StudyEvidenceFingerprint([]domain.StudyOccurrenceRef{{BookID: "reading", AnalysisRunID: "run-1", CorpusID: "corpus-1", SentenceOrdinal: 4}})
	failed := func(fingerprint, reason, pin string) domain.StudyRefresh {
		return domain.StudyRefresh{ID: "r1", MaterialID: "m1", State: domain.StudyMaterialUnpreparable, EvidenceFingerprint: fingerprint, OmissionReason: reason, OmissionDictionaryPin: pin}
	}
	tests := []struct {
		name                string
		refresh             domain.StudyRefresh
		pin                 string
		wantRefreshReserved bool
		wantDiscarded       []string
		wantInserted        []string
	}{
		{
			name:    "a failed refresh is not retried on the same evidence",
			refresh: failed(same, domain.StudyOmissionMeaning, ""),
		},
		{
			name:                "a failed refresh is replaced when the evidence changed",
			refresh:             failed(stale, domain.StudyOmissionMeaning, ""),
			wantRefreshReserved: true, wantDiscarded: []string{"r1"}, wantInserted: []string{"refresh-haus"},
		},
		{
			name:                "a refresh that found no dictionary entry is retried when the pin changes",
			refresh:             failed(same, domain.StudyOmissionNoDictionaryEntry, "pin-1"),
			pin:                 "pin-2",
			wantRefreshReserved: true, wantDiscarded: []string{"r1"}, wantInserted: []string{"refresh-haus"},
		},
		{
			name:    "a failed no-dictionary-entry refresh waits while the pin is unchanged",
			refresh: failed(same, domain.StudyOmissionNoDictionaryEntry, "pin-1"),
			pin:     "pin-1",
		},
		{
			name:         "a pending refresh is queued again on its own record",
			refresh:      domain.StudyRefresh{ID: "r1", MaterialID: "m1", State: domain.StudyMaterialPending, EvidenceFingerprint: stale},
			wantInserted: []string{"r1"},
		},
		{
			name:    "a ready refresh is left for the next completion",
			refresh: domain.StudyRefresh{ID: "r1", MaterialID: "m1", State: domain.StudyMaterialReady, EvidenceFingerprint: stale},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store, _ := refreshFixture()
			store.refreshes = []domain.StudyRefresh{test.refresh}
			service, _ := newPlanner(t, store)
			service.WithDictionaryPin(func(string) string { return test.pin })

			plan(t, service)

			assert.Equal(t, test.wantRefreshReserved, len(store.reservedRefreshes) == 1)
			assert.Equal(t, test.wantDiscarded, store.discardedRefresh)
			assert.Equal(t, test.wantInserted, store.inserted)
			assert.Empty(t, store.superseded, "the earlier card stays current")
		})
	}
}

// The refresh path does not touch a withdrawn or held word, or one whose
// material is not ready: the correction check decides those.
func TestPlanningLeavesAWordTheCorrectionCheckOwnsAlone(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*planStore){
		"a withdrawn word": func(s *planStore) { s.progress[0].Withdrawn = true },
		"a held word":      func(s *planStore) { s.progress[0].Held = true },
		"material that is not ready": func(s *planStore) {
			s.material[0].State = domain.StudyMaterialPending
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, _ := refreshFixture()
			change(store)
			service, _ := newPlanner(t, store)

			plan(t, service)

			assert.Empty(t, store.reservedRefreshes)
		})
	}
}

// restoreStore is the Idiom review seam as KeepIdiomReviewable reads it: the
// restore of an Idiom's last material.
type restoreStore struct {
	idiomReviewStore
	err      error
	restored []domain.StudyProgress
}

func (s *restoreStore) RestoreStudyMaterial(_ context.Context, _ string, word domain.StudyProgress) error {
	s.restored = append(s.restored, word)
	return s.err
}

// KeepIdiomReviewable returns an Idiom waiting for replacement material to its
// last material while the language's idiom switch is off, and changes nothing
// otherwise (spec #2748).
func TestKeepIdiomReviewable(t *testing.T) {
	t.Parallel()
	idiom := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "mit dem haus"), Reintroducing: true}
	tests := []struct {
		name         string
		word         domain.StudyProgress
		switchOn     bool
		restoreErr   error
		wantKept     bool
		wantRestored bool
		wantErr      error
	}{
		{name: "an Idiom waiting for new material is restored", word: idiom, wantKept: true, wantRestored: true},
		{name: "a restore that finds nothing is not an error", word: idiom, restoreErr: domain.ErrNotFound, wantKept: true, wantRestored: true},
		{name: "a restore failure is returned", word: idiom, restoreErr: errors.New("database down"), wantKept: true, wantRestored: true, wantErr: errors.New("database down")},
		{name: "a word is left alone", word: domain.StudyProgress{StudyItem: germanNoun("haus"), Reintroducing: true}},
		{name: "a held Idiom is left alone", word: withHeld(idiom)},
		{name: "an Idiom not waiting is left alone", word: domain.StudyProgress{StudyItem: idiom.StudyItem}},
		{name: "a withdrawn Idiom is left alone", word: withdrawn(idiom)},
		{name: "with the switch on the Idiom keeps waiting for its replacement", word: idiom, switchOn: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			store := &restoreStore{err: test.restoreErr}
			service := &Service{idiomReview: store}
			if test.switchOn {
				service.WithIdioms(switchOn(&fakeIdiomIndex{}))
			}

			kept, err := service.KeepIdiomReviewable(t.Context(), "owner", test.word)

			if test.wantErr != nil {
				require.EqualError(t, err, test.wantErr.Error())
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, test.wantKept, kept)
			if test.wantRestored {
				assert.Equal(t, []domain.StudyProgress{test.word}, store.restored)
			} else {
				assert.Empty(t, store.restored)
			}
		})
	}
}

func withHeld(word domain.StudyProgress) domain.StudyProgress {
	word.Held = true
	return word
}

func withdrawn(word domain.StudyProgress) domain.StudyProgress {
	word.Withdrawn = true
	return word
}

// A reservation another planner process won leaves the word to that process's
// job, and a failed reservation fails the planning pass.
func TestPlanningHandlesMaterialReservationOutcomes(t *testing.T) {
	t.Parallel()
	table := domain.StudyFrequencyTable{"haus": 5.0}
	serviceFor := func(t *testing.T, store *planStore) *Service {
		t.Helper()
		service, _ := newPlanner(t, store)
		return service
	}

	t.Run("a reservation another caller holds enqueues nothing", func(t *testing.T) {
		t.Parallel()
		store := &planStore{
			stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(), table: table,
			notReserved: true,
		}

		plan(t, serviceFor(t, store))

		assert.Empty(t, store.inserted)
	})
	t.Run("a reservation failure fails the pass", func(t *testing.T) {
		t.Parallel()
		reserveErr := errors.New("reserve failed")
		store := &planStore{
			stream: domain.StudyStream{Candidates: candidates("haus")}, statuses: acquiring(), table: table,
			reserveErr: reserveErr,
		}

		require.ErrorIs(t, serviceFor(t, store).PlanPreparation(t.Context(), "owner", "de"), reserveErr)
	})
}

// resolveStudyMaterialTx decides whether a word still needs its preparation
// job, so each branch that stops or continues it is checked directly.
func TestResolveStudyMaterialTx(t *testing.T) {
	t.Parallel()
	identity := germanNoun("haus")
	writeErr := errors.New("write failed")

	t.Run("a new word reserves a record and enqueues", func(t *testing.T) {
		t.Parallel()
		store := &planStore{}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "", false)

		require.NoError(t, err)
		assert.True(t, enqueue)
		assert.Equal(t, "new-haus", id)
	})
	t.Run("a reservation another caller already holds enqueues nothing", func(t *testing.T) {
		t.Parallel()
		store := &planStore{notReserved: true}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "", false)

		require.NoError(t, err)
		assert.False(t, enqueue)
		assert.Empty(t, id)
	})
	t.Run("a reservation failure is returned", func(t *testing.T) {
		t.Parallel()
		store := &planStore{reserveErr: writeErr}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "", false)

		require.ErrorIs(t, err, writeErr)
		assert.False(t, enqueue)
		assert.Empty(t, id)
	})
	t.Run("an existing record keeps its id", func(t *testing.T) {
		t.Parallel()
		store := &planStore{}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "m1", false)

		require.NoError(t, err)
		assert.True(t, enqueue)
		assert.Equal(t, "m1", id)
		assert.Empty(t, store.clearedEvidence)
	})
	t.Run("a retried preparation clears its old reading evidence", func(t *testing.T) {
		t.Parallel()
		store := &planStore{}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "m1", true)

		require.NoError(t, err)
		assert.True(t, enqueue)
		assert.Equal(t, "m1", id)
		assert.Equal(t, []string{"m1"}, store.clearedEvidence)
	})
	t.Run("a record with no reading evidence is still enqueued", func(t *testing.T) {
		t.Parallel()
		store := &planStore{clearErr: domain.ErrNotFound}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "m1", true)

		require.NoError(t, err)
		assert.True(t, enqueue)
		assert.Equal(t, "m1", id)
	})
	t.Run("a clear failure is returned", func(t *testing.T) {
		t.Parallel()
		store := &planStore{clearErr: writeErr}

		id, enqueue, err := (&Service{material: store}).resolveStudyMaterialTx(t.Context(), &recordingTx{}, "owner", identity, "m1", true)

		require.ErrorIs(t, err, writeErr)
		assert.False(t, enqueue)
		assert.Empty(t, id)
	})
}
