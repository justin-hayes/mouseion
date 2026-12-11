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

// screeningAlreadyKnown is a page that answers every word the default Already
// known.
func screeningAlreadyKnown(words []domain.StudyItem) []domain.StudyScreeningWordAnswer {
	answers := make([]domain.StudyScreeningWordAnswer, 0, len(words))
	for _, word := range words {
		answers = append(answers, domain.StudyScreeningWordAnswer{StudyItem: word, Answer: domain.StudyScreeningAnswerAlreadyKnown})
	}
	return answers
}

func studyScreeningScenarios() []Scenario {
	return []Scenario{
		{Name: "study Screening reads the words met in Read text with their occurrences and forms", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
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
			assert.EqualValues(t, 1, byIdentity[studyNoun("weg")].Occurrences)

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			candidates, err = h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
			require.NoError(t, err)
			byIdentity = screeningByIdentity(candidates)
			assert.EqualValues(t, 1, byIdentity[studyNoun("pfad")].Occurrences, "an excluded occurrence is never met in Read text")
			assert.NotContains(t, byIdentity, studyNoun("weg"), "an identity with no occurrence left is absent")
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
			answer := domain.StudyScreeningAnswer{Answers: screeningAlreadyKnown(words), AnsweredAt: now}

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
		{Name: "a confirmed Screening page discards a word in the same write", Run: func(t *testing.T, h Harness) {
			owner, screening := h.Seeds().Owner(), h.StudyScreening()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			}})
			haus, hund := studyNoun("haus"), studyNoun("hund")
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			answer := domain.StudyScreeningAnswer{Answers: []domain.StudyScreeningWordAnswer{
				{StudyItem: haus, Answer: domain.StudyScreeningAnswerAlreadyKnown},
				{StudyItem: hund, Answer: domain.StudyScreeningAnswerDiscard},
			}, AnsweredAt: now}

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

			// A duplicate and a repeat keep the standing discard and never
			// fail; a discarded word is no longer eligible.
			repeated := domain.StudyScreeningAnswer{Answers: []domain.StudyScreeningWordAnswer{
				{StudyItem: hund, Answer: domain.StudyScreeningAnswerDiscard},
				{StudyItem: hund, Answer: domain.StudyScreeningAnswerDiscard},
			}, AnsweredAt: now.Add(time.Minute)}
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
				Answers: screeningAlreadyKnown([]domain.StudyItem{hund}), AnsweredAt: now.Add(2 * time.Hour),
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
				Answers: screeningAlreadyKnown(words), AnsweredAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC),
			})
			require.NoError(t, err)
			assert.Equal(t, words, skipped, "a Maintaining language takes no screened words")
			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, progress)
		}},
	}
}
