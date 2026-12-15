package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningByIdentity indexes a Screening read by the identity it names.
func screeningByIdentity(candidates []domain.StudyScreeningCandidate) map[domain.StudyItem]domain.StudyScreeningCandidate {
	byIdentity := make(map[domain.StudyItem]domain.StudyScreeningCandidate, len(candidates))
	for _, candidate := range candidates {
		byIdentity[candidate.StudyItem] = candidate
	}
	return byIdentity
}

func studyScreeningScenarios() []Scenario {
	return []Scenario{
		{Name: "study Screening reads the words met in Read text with their occurrences and forms", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})

			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(candidates)
			require.Contains(t, byIdentity, studyNoun("haus"))
			require.Contains(t, byIdentity, studyNoun("hund"))
			assert.EqualValues(t, 3, byIdentity[studyNoun("haus")].Occurrences, "occurrences count across analyzed Books")
			assert.EqualValues(t, 1, byIdentity[studyNoun("hund")].Occurrences)
			assert.True(t, byIdentity[studyNoun("haus")].InReadText)
			assert.ElementsMatch(t, []string{"Haus"}, byIdentity[studyNoun("haus")].Forms)
			assert.ElementsMatch(t, []string{"Hund"}, byIdentity[studyNoun("hund")].Forms)

			none, err := h.StudyScreening().ListStudyScreeningCandidates(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			assert.Empty(t, none, "another learner's Read text is not the learner's")

			other, err := h.StudyScreening().ListStudyScreeningCandidates(owner, "it")
			require.NoError(t, err)
			assert.Empty(t, other, "the read is scoped to the screening language")
		}},
		{Name: "study Screening supplies each lemma's occurrences under every part of speech", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "nicht", Lemma: "nicht", UPOS: "ADV"},
				{Surface: "nicht", Lemma: "nicht", UPOS: "PART"},
				{Surface: "nicht", Lemma: "nicht", UPOS: "PART"},
				{Surface: "nicht", Lemma: "nicht", UPOS: "NOUN"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "nicht", Lemma: "nicht", UPOS: "PART"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})

			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(candidates)
			adv := domain.WordItem(Language, "nicht", "ADV", "")
			require.Contains(t, byIdentity, adv)
			assert.EqualValues(t, 1, byIdentity[adv].Occurrences)
			assert.EqualValues(t, 5, byIdentity[adv].LemmaOccurrences, "the total counts parts of speech Screening never offers, across Books")
			assert.EqualValues(t, 5, byIdentity[studyNoun("nicht")].LemmaOccurrences, "every identity of a lemma shares its total")
			assert.EqualValues(t, 2, byIdentity[studyNoun("haus")].LemmaOccurrences)
		}},
		{Name: "study Screening applies a Lemma correction and an Occurrence exclusion", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h)

			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(candidates)
			require.Contains(t, byIdentity, studyNoun("weg"))
			assert.EqualValues(t, 2, byIdentity[studyNoun("weg")].Occurrences)

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			candidates, err = h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity = screeningByIdentity(candidates)
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].Occurrences, "a correction moves one occurrence to the corrected identity")
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].LemmaOccurrences, "a correction moves the lemma-wide count with it")
			assert.EqualValues(t, 1, byIdentity[studyNoun("weg")].LemmaOccurrences)
			assert.EqualValues(t, 1, byIdentity[studyNoun("weg")].Occurrences)

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			candidates, err = h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity = screeningByIdentity(candidates)
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].Occurrences, "an excluded occurrence is never met in Read text")
			assert.NotContains(t, byIdentity, studyNoun("weg"), "an identity with no occurrence left is absent")
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].LemmaOccurrences, "an excluded occurrence leaves the lemma-wide count")
		}},
		{Name: "study Screening reads nothing without Read text", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{MetadataOnly: true})
			candidates, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, candidates)
		}},
		{Name: "a confirmed Screening page records Mature progress, a placeholder and a screening event", Run: func(t *testing.T, h Harness) {
			owner, screening := h.Seeds().Owner(), h.StudyScreening()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})
			words := []domain.StudyItem{studyNoun("haus"), studyNoun("hund")}
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			answer := domain.StudyScreeningAnswer{Words: words, AnsweredAt: now}

			skipped, err := screening.RecordStudyScreeningPage(owner, Language, answer)
			require.NoError(t, err)
			assert.Empty(t, skipped, "every eligible word confirms")

			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, progress, 2)
			due := domain.NextStudyDayStart(now)
			for _, word := range progress {
				assert.True(t, domain.IsStudyMature(word), "%s enters study Mature", word.CanonicalLemma)
				assert.Equal(t, domain.StudyStateReview, word.Memory.State)
				assert.EqualValues(t, domain.StudyAlreadyKnownDays, word.Memory.ScheduledDays)
				assert.InDelta(t, float64(domain.StudyAlreadyKnownDays), word.Memory.Stability, 1e-9)
				assert.InDelta(t, 5, word.Memory.Difficulty, 1e-9)
				assert.EqualValues(t, 1, word.Memory.Reps)
				assert.True(t, now.Equal(word.Memory.LastReview))
				assert.True(t, due.Equal(word.Memory.Due), "the first review is spread to the next Study day")
				assert.Equal(t, word.CanonicalLemma, word.LearnedMeaning, "the lemma is the placeholder Learned meaning")
				assert.True(t, word.Screened, "the word is marked as screened")
				logs, err := h.StudyProgress().ListStudyReviewLog(owner, word.ID)
				require.NoError(t, err)
				assert.Empty(t, logs, "an Already-known answer writes no review-log row")
			}

			events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
			require.NoError(t, err)
			require.Len(t, events, 2)
			for _, event := range events {
				assert.Equal(t, domain.StudyAlreadyKnownScreening, event.Source)
				assert.True(t, now.Equal(event.AnsweredAt))
			}
			count, err := screening.CountStudyScreenedWords(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, 2, count)

			again, err := screening.RecordStudyScreeningPage(owner, Language, answer)
			require.NoError(t, err)
			assert.ElementsMatch(t, words, again, "an already-answered page skips its words rather than failing")
			stillThere, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stillThere, 2)
			count, err = screening.CountStudyScreenedWords(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, 2, count)

			other, err := screening.RecordStudyScreeningPage(h.Seeds().OtherOwner(), Language, answer)
			require.NoError(t, err)
			assert.ElementsMatch(t, words, other, "another learner's page leaves every word untouched")

			empty, err := screening.RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{})
			require.NoError(t, err)
			assert.Empty(t, empty, "an empty page writes nothing")
		}},
		{Name: "a Not yet answer removes a word from Screening and claims nothing", Run: func(t *testing.T, h Harness) {
			owner, screening := h.Seeds().Owner(), h.StudyScreening()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
				{Surface: "Tisch", Lemma: "tisch", UPOS: "NOUN"},
			}})
			before, err := screening.ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			require.Len(t, before, 3, "every word is eligible before the page")

			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			answer := domain.StudyScreeningAnswer{
				Words:      []domain.StudyItem{studyNoun("haus"), studyNoun("hund")},
				NotYet:     []domain.StudyItem{studyNoun("hund")},
				AnsweredAt: now,
			}
			skipped, err := screening.RecordStudyScreeningPage(owner, Language, answer)
			require.NoError(t, err)
			assert.Empty(t, skipped, "the page confirms its eligible words")

			after, err := screening.ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity := screeningByIdentity(after)
			assert.NotContains(t, byIdentity, studyNoun("hund"), "a word answered Not yet never returns to Screening")
			assert.Contains(t, byIdentity, studyNoun("tisch"), "a word the page did not answer still waits")

			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, progress, 1, "Only Already known writes Study progress")
			assert.Equal(t, "haus", progress[0].CanonicalLemma)

			events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
			require.NoError(t, err)
			require.Len(t, events, 1, "Not yet claims no knowledge")
			assert.Equal(t, "haus", events[0].CanonicalLemma)

			discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, discards, "Not yet is not a Discard")

			// A repeat is harmless: the words are no longer eligible, so they
			// are skipped and nothing is written twice.
			again, err := screening.RecordStudyScreeningPage(owner, Language, answer)
			require.NoError(t, err)
			assert.ElementsMatch(t, answer.Words, again)
			stillOne, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stillOne, 1)
		}},
		{Name: "a confirmed Screening page discards a word in the same write", Run: func(t *testing.T, h Harness) {
			owner, screening := h.Seeds().Owner(), h.StudyScreening()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})
			haus, hund := studyNoun("haus"), studyNoun("hund")
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			answer := domain.StudyScreeningAnswer{
				Words:      []domain.StudyItem{haus, hund},
				Discarded:  []domain.StudyItem{hund},
				AnsweredAt: now,
			}

			skipped, err := screening.RecordStudyScreeningPage(owner, Language, answer)
			require.NoError(t, err)
			assert.Empty(t, skipped, "both words are eligible")

			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, progress, 1, "only the Already-known word enters Study")
			assert.Equal(t, haus, progress[0].StudyItem)

			events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
			require.NoError(t, err)
			require.Len(t, events, 1, "the discarded word claims nothing")
			assert.Equal(t, haus, events[0].StudyItem)

			discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, discards, 1)
			assert.Equal(t, hund, discards[0].StudyItem)
			assert.False(t, discards[0].RemovedProgress(), "the discarded word had no Study progress to remove")
			standing := discards[0].ID

			// A repeat keeps the standing discard and never fails; a discarded
			// word is no longer eligible.
			repeated := domain.StudyScreeningAnswer{
				Words: []domain.StudyItem{hund}, Discarded: []domain.StudyItem{hund},
				AnsweredAt: now.Add(time.Minute),
			}
			stillSkipped, err := screening.RecordStudyScreeningPage(owner, Language, repeated)
			require.NoError(t, err)
			assert.ElementsMatch(t, []domain.StudyItem{hund}, stillSkipped)
			discards, err = h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			require.Len(t, discards, 1)
			assert.Equal(t, standing, discards[0].ID, "a repeat keeps the standing discard")

			// Restore deletes it and the word is eligible again.
			require.NoError(t, h.StudyDiscards().RestoreStudyDiscard(owner, standing, now.Add(time.Hour)))
			discards, err = h.StudyDiscards().ListStudyDiscards(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, discards)
			restoredSkipped, err := screening.RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
				Words: []domain.StudyItem{hund}, AnsweredAt: now.Add(2 * time.Hour),
			})
			require.NoError(t, err)
			assert.Empty(t, restoredSkipped, "a restored word is eligible again")
			progress, err = h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, progress, 2)
		}},
		{Name: "a Screening page is skipped for a language that does not offer it", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			require.NoError(t, h.StudyLanguageSettings().SetStudyLanguageStatus(owner, Language, domain.StudyStatusMaintaining, time.Now()))
			words := []domain.StudyItem{studyNoun("haus")}
			skipped, err := h.StudyScreening().RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
				Words: words, AnsweredAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC),
			})
			require.NoError(t, err)
			assert.Equal(t, words, skipped, "a Maintaining language takes no screened words")
			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, progress)
		}},
		{Name: "a Pre-screened word met in Read text enters study with source priming and shares Screening's spread", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			seedPrimerSource(t, h, owner, map[domain.StudyItem]domain.StudyPrimerSignal{
				haus: {Count: domain.UpcomingMinCount}, hund: {Count: domain.UpcomingMinCount},
			})
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			session, err := h.StudyProgress().StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
				{StudyItem: haus, MaterialID: readyStudyWord(t, h.Study(), owner, haus)},
				{StudyItem: hund, MaterialID: readyStudyWord(t, h.Study(), owner, hund)},
			})
			require.NoError(t, err)
			cards, err := h.StudyProgress().StudyPrimerSessionCards(owner, Language, session.ID)
			require.NoError(t, err)
			require.Len(t, cards, 2)
			skipped, err := h.StudyProgress().RecordStudyPrimerChecklistPage(owner, Language, session.ID, domain.StudyPrimerChecklistAnswer{
				Cards: []string{cards[0].ID, cards[1].ID}, AnsweredAt: now,
			})
			require.NoError(t, err)
			require.Zero(t, skipped)
			// One word is met in each of two Books of the language: any Book
			// carries the claim (ADR 0190 §5).
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})

			preScreened, err := h.StudyScreening().ListStudyPreScreenedWords(owner, Language)
			require.NoError(t, err)
			require.Len(t, preScreened, 2)
			for _, word := range preScreened {
				assert.False(t, word.InStudy)
				assert.False(t, word.HasResolvedLookup)
				assert.NotEmpty(t, word.Occurrences, "each word is met in Read text")
			}

			entered, err := h.StudyScreening().RecordStudyPreScreenedEntrances(owner, Language, []domain.StudyItem{haus, hund}, now)
			require.NoError(t, err)
			require.Len(t, entered, 2)
			for _, entrance := range entered {
				assert.False(t, entrance.MaterialKept, "the Primer material quotes no Read-text sentence")
			}

			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, progress, 2)
			due := domain.NextStudyDayStart(now)
			for _, word := range progress {
				assert.True(t, domain.IsStudyMature(word), "%s enters study Mature", word.CanonicalLemma)
				assert.True(t, due.Equal(word.Memory.Due), "the first review is spread to the next Study day")
				assert.Equal(t, word.CanonicalLemma, word.LearnedMeaning)
				assert.True(t, word.Screened, "a priming claim never counts against the new-word allowance")
			}
			events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
			require.NoError(t, err)
			require.Len(t, events, 2)
			for _, event := range events {
				assert.Equal(t, domain.StudyAlreadyKnownPriming, event.Source)
			}
			count, err := h.StudyScreening().CountStudyScreenedWords(owner, Language)
			require.NoError(t, err)
			assert.Zero(t, count, "a pre-screen is not a Screening answer")

			again, err := h.StudyScreening().RecordStudyPreScreenedEntrances(owner, Language, []domain.StudyItem{haus, hund}, now.Add(time.Minute))
			require.NoError(t, err)
			assert.Empty(t, again, "a word already in study is untouched")
			stillTwo, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, stillTwo, 2)
		}},
	}
}
