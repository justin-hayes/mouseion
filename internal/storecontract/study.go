package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyWord is a word identity with no lexical discriminator.
func studyWord(language, lemma string, upos domain.UPOS) domain.StudyItem {
	return domain.WordItem(language, lemma, upos, "")
}

func studyNoun(lemma string) domain.StudyItem {
	return studyWord(Language, lemma, "NOUN")
}

func studyReadyContent() domain.StudyMaterialReadyContent {
	return domain.StudyMaterialReadyContent{
		BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
		SentenceOrdinal: 4, TokenOrdinal: 2,
		Sentence: "Das Haus steht am Ende der Strasse.", TargetWord: "Haus",
		Gloss: "a building", SentenceTranslation: "The house is at the end of the street.",
		SentenceTranslationTargets: []string{"house"},
	}
}

func studyScenarios() []Scenario {
	return []Scenario{
		{Name: "study candidates are the effective identities of analyzed Books, and the reading bucket orders nothing", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
				{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})
			candidates, err := h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)
			ordered := domain.OrderStudyStream(candidates, domain.StudyReadingSignals{}).Candidates
			require.Len(t, ordered, 2)
			assert.Equal(t, studyNoun("hund"), ordered[0].StudyItem, "frequency across the Books of the language decides; the reading bucket orders nothing")
			assert.EqualValues(t, 3, ordered[1].Occurrences, "occurrences count across analyzed Books")
			assert.Equal(t, studyNoun("haus"), ordered[1].StudyItem)

			none, err := h.Study().ListStudyCandidates(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			assert.Empty(t, none, "another learner's Books are not candidates")
			other, err := h.Study().ListStudyCandidates(owner, "it")
			require.NoError(t, err)
			assert.Empty(t, other, "candidates are scoped to the study language")
		}},
		studyCandidatesAmongScenario(),
		studyStreamScenario(),
		{Name: "study candidates come from the Corpus: a Read Book and a To Read Book both supply them, whatever their bucket", Run: studyCorpusScenario},
		{Name: "study candidates count occurrences across every Book of the language, whatever its bucket", Run: studyPriorityCountsScenario},
		{Name: "study candidates apply confirmed corrections and exclusions and ignore unanalyzed or other-language Books", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h) // two occurrences of "weg"
			h.Seeds().SeedBook(t, owner, BookSeed{MetadataOnly: true})
			h.Seeds().SeedBook(t, owner, BookSeed{Language: "it", Occurrences: []OccurrenceSeed{{Surface: "Casa", Lemma: "casa", UPOS: "NOUN"}}})

			candidates, err := h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)
			require.Len(t, candidates, 1)
			assert.Equal(t, studyNoun("weg"), candidates[0].StudyItem)
			assert.EqualValues(t, 2, candidates[0].Occurrences)

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			candidates, err = h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)
			counts := map[string]int64{}
			for _, candidate := range candidates {
				counts[candidate.CanonicalLemma] = candidate.Occurrences
			}
			assert.Equal(t, map[string]int64{"weg": 1, "pfad": 1}, counts, "a correction moves one occurrence to the corrected identity")

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			candidates, err = h.Study().ListStudyCandidates(owner, Language)
			require.NoError(t, err)
			require.Len(t, candidates, 1, "an exclusion removes the occurrence, and an identity with none")
			assert.Equal(t, "pfad", candidates[0].CanonicalLemma)
		}},
		{Name: "study material is prepared one word at a time and settles once", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			store := h.Study()
			haus, hund := studyNoun("haus"), studyNoun("hund")

			hausID, created, err := store.ReserveStudyMaterial(owner, haus)
			require.NoError(t, err)
			require.True(t, created)
			_, created, err = store.ReserveStudyMaterial(owner, haus)
			require.NoError(t, err)
			assert.False(t, created, "a word has one current record")
			hundID, created, err := store.ReserveStudyMaterial(owner, hund)
			require.NoError(t, err)
			require.True(t, created)
			_, _, err = store.ReserveStudyMaterial(owner, domain.StudyItem{Language: Language})
			require.ErrorIs(t, err, domain.ErrInvalidStudyMaterial)

			counts, err := store.CountStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialCounts{Preparing: 2}, counts)

			content := studyReadyContent()
			requireBlankMaterialRefused(t, store, owner, hausID)
			counts, err = store.CountStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialCounts{Preparing: 2}, counts, "refused material leaves the word pending")
			require.NoError(t, store.RecordStudyMaterialReady(owner, hausID, content))
			ready, err := store.GetStudyMaterial(owner, hausID)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialReady, ready.State)
			assert.Equal(t, haus, ready.StudyItem)
			assert.Equal(t, content.Sentence, ready.Sentence)
			assert.Equal(t, content.Gloss, ready.Gloss)
			assert.Equal(t, content.BookID, ready.BookID)
			assert.Equal(t, content.SentenceTranslationTargets, ready.SentenceTranslationTargets)
			require.ErrorIs(t, store.RecordStudyMaterialReady(owner, hausID, content), domain.ErrNotFound, "settled material is not rewritten")

			require.ErrorIs(t, store.RecordStudyMaterialUnpreparable(owner, hundID, " "), domain.ErrInvalidStudyMaterial)
			require.NoError(t, store.RecordStudyMaterialUnpreparable(owner, hundID, domain.StudyOmissionSentenceQuality))
			skipped, err := store.GetStudyMaterial(owner, hundID)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialUnpreparable, skipped.State)
			assert.Equal(t, domain.StudyOmissionSentenceQuality, skipped.OmissionReason)
			require.ErrorIs(t, store.RecordStudyMaterialUnpreparable(owner, hundID, domain.StudyOmissionMeaning), domain.ErrNotFound)

			counts, err = store.CountStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialCounts{Ready: 1, Unpreparable: 1}, counts)
			listed, err := store.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Len(t, listed, 2)
			_, created, err = store.ReserveStudyMaterial(owner, hund)
			require.NoError(t, err)
			assert.False(t, created, "an unpreparable word is not reserved again")

			_, err = store.GetStudyMaterial(h.Seeds().OtherOwner(), hausID)
			require.ErrorIs(t, err, domain.ErrNotFound, "another learner cannot read the record")
			require.ErrorIs(t, store.RecordStudyMaterialUnpreparable(h.Seeds().OtherOwner(), hausID, "x"), domain.ErrNotFound)
			_, err = store.GetStudyMaterial(owner, uuid.NewString())
			require.ErrorIs(t, err, domain.ErrNotFound)
			counts, err = store.CountStudyMaterial(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialCounts{}, counts)
		}},
		{Name: "taking a batch introduces its ready words and declining introduces none", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			haus, hund, tisch := studyNoun("haus"), studyNoun("hund"), studyNoun("tisch")
			hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			tischID, _, err := store.ReserveStudyMaterial(owner, tisch)
			require.NoError(t, err)
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			batch := []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID}, {StudyItem: tisch, MaterialID: tischID}}

			require.NoError(t, progressStore.DeclineStudyBatch(owner, Language, "2026-11-25", 1))
			progress, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, progress, "declining introduces no word")
			ledger, err := progressStore.StudyBatchLedger(owner, Language, "2026-11-25")
			require.NoError(t, err)
			assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 1, Declined: 1}, ledger)
			require.ErrorIs(t, progressStore.DeclineStudyBatch(owner, Language, "2026-11-25", 1), domain.ErrStudyBatchLimit, "the day's batch was already answered")

			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-26", now, 1, []domain.StudyBatchItem{{StudyItem: tisch, MaterialID: tischID}})
			require.ErrorIs(t, err, domain.ErrNotFound, "a word whose material is not ready is not introduced")
			ledger, err = progressStore.StudyBatchLedger(owner, Language, "2026-11-26")
			require.NoError(t, err)
			assert.Zero(t, ledger.Decided(), "a batch that introduced nothing is not recorded")

			introduced, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-26", now, 1, batch)
			require.NoError(t, err)
			require.Len(t, introduced, 2, "only the words with ready material are introduced")
			for _, word := range introduced {
				assert.Equal(t, "a building", word.LearnedMeaning, "the Gloss shown on introduction is the learned meaning")
				assert.Equal(t, domain.StudyStateNew, word.Memory.State)
				assert.True(t, now.Equal(word.Memory.Due), "an introduced word is due now")
				assert.True(t, now.Equal(word.IntroducedAt))
				assert.Zero(t, word.Memory.Reps)
				assert.False(t, word.Graded())
			}
			progress, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, progress, 2)
			assert.Equal(t, hausID, progress[0].MaterialID)
			ledger, err = progressStore.StudyBatchLedger(owner, Language, "2026-11-26")
			require.NoError(t, err)
			assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-26", Offered: 1, Taken: 1}, ledger)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-26", now, 1, batch)
			require.ErrorIs(t, err, domain.ErrStudyBatchLimit)

			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-27", now, 1, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}})
			require.ErrorIs(t, err, domain.ErrNotFound, "a word already in study is not introduced twice")
			other, err := progressStore.ListStudyProgress(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			assert.Empty(t, other, "progress belongs to its learner")
			italian, err := progressStore.ListStudyProgress(owner, "it")
			require.NoError(t, err)
			assert.Empty(t, italian, "progress belongs to its study language")
		}},
		{Name: "a single word is introduced without taking a batch slot and a carried-over word is taken again", Run: singleWordIntroductionScenario},
		{Name: "a declined batch is taken in place of itself and the day's limit counts distinct batches offered", Run: declinedBatchTakenOnce},
		{Name: "the ledger counts offers, takes up to the day's limit, and never lowers an offer", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			words := make([]domain.StudyBatchItem, 0, 4)
			for _, lemma := range []string{"haus", "hund", "tisch", "buch"} {
				identity := studyNoun(lemma)
				words = append(words, domain.StudyBatchItem{StudyItem: identity, MaterialID: readyStudyWord(t, store, owner, identity)})
			}
			const day = "2026-11-25"
			ledger := func() domain.StudyBatchLedger {
				ledger, err := progressStore.StudyBatchLedger(owner, Language, day)
				require.NoError(t, err)
				return ledger
			}
			require.NoError(t, progressStore.RecordStudyBatchOffer(owner, Language, day, 1))
			require.NoError(t, progressStore.RecordStudyBatchOffer(owner, Language, day, 1))
			assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1}, ledger(), "showing an offer again changes nothing")
			for i := range 3 {
				_, err := progressStore.TakeStudyBatch(owner, Language, day, now, 3, words[i:i+1])
				require.NoError(t, err)
				require.NoError(t, progressStore.RecordStudyBatchOffer(owner, Language, day, i+2))
			}
			assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 4, Taken: 3}, ledger(), "an offer past the answered batches is kept")
			_, err := progressStore.TakeStudyBatch(owner, Language, day, now, 3, words[3:])
			require.ErrorIs(t, err, domain.ErrStudyBatchLimit, "the limit counts the batches taken")
			other, err := progressStore.StudyBatchLedger(h.Seeds().OtherOwner(), Language, day)
			require.NoError(t, err)
			assert.Zero(t, other.Offered, "the ledger belongs to its learner")
		}},
		{Name: "a word carried over from an earlier day is taken again in the next batch", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			dayOne := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			dayTwo := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
			taken, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-25", dayOne, 3, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID}})
			require.NoError(t, err)
			require.Len(t, taken, 2)

			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", dayOne, 3, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID, ProgressID: taken[0].ID}})
			require.ErrorIs(t, err, domain.ErrNotFound, "a word introduced today is not carried over")

			again, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-26", dayTwo, 3, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID, ProgressID: taken[0].ID}})
			require.NoError(t, err)
			require.Len(t, again, 1)
			assert.Equal(t, taken[0].ID, again[0].ID, "the same progress is taken again, not a second row")
			assert.True(t, dayTwo.Equal(again[0].IntroducedAt))
			assert.True(t, dayTwo.Equal(again[0].Memory.Due))
			progress, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Len(t, progress, 2)
			ledger, err := progressStore.StudyBatchLedger(owner, Language, "2026-11-26")
			require.NoError(t, err)
			assert.Equal(t, 1, ledger.Taken)
		}},
		alreadyKnownScenario(),
		{Name: "a graded card is logged with its state before and after and is graded once", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: hund, MaterialID: hundID}, {StudyItem: haus, MaterialID: hausID}})
			require.NoError(t, err)

			_, err = progressStore.NextStudyCard(owner, Language, now.Add(-time.Hour))
			require.ErrorIs(t, err, domain.ErrNotFound, "nothing is due before the words were introduced")
			card, err := progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, haus, card.Progress.StudyItem, "ties break on the word, so the order is deterministic")
			assert.Equal(t, hausID, card.Material.ID)
			assert.Equal(t, "Das Haus steht am Ende der Strasse.", card.Material.Sentence)

			next := domain.NextStudyDayStart(now)
			gotIt := domain.StudyMemory{State: domain.StudyStateReview, Due: next, Stability: 2.3, Difficulty: 6.4, ScheduledDays: 1, Reps: 1, LastReview: now}
			record := domain.StudyGradeRecord{ProgressID: card.Progress.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: gotIt}
			require.NoError(t, progressStore.RecordStudyGrade(owner, record))
			require.ErrorIs(t, progressStore.RecordStudyGrade(owner, record), domain.ErrStudyStale, "a card is graded once")
			require.ErrorIs(t, progressStore.RecordStudyGrade(h.Seeds().OtherOwner(), record), domain.ErrNotFound, "another learner cannot grade it")

			logs, err := progressStore.ListStudyReviewLog(owner, card.Progress.ID)
			require.NoError(t, err)
			require.Len(t, logs, 1, "every grade writes one review-log row")
			assert.Equal(t, domain.StudyGradeGotIt, logs[0].Grade)
			assert.Equal(t, "2026-11-25", logs[0].StudyDay)
			assert.True(t, now.Equal(logs[0].ReviewedAt))
			assert.Equal(t, hausID, logs[0].MaterialID)
			assert.Equal(t, domain.StudyStateNew, logs[0].Before.State, "the state before the grade")
			assert.True(t, now.Equal(logs[0].Before.Due))
			assert.Equal(t, domain.StudyStateReview, logs[0].After.State, "and after it")
			assert.InDelta(t, 2.3, logs[0].After.Stability, 1e-9)
			assert.InDelta(t, 6.4, logs[0].After.Difficulty, 1e-9)
			assert.True(t, next.Equal(logs[0].After.Due))

			progress, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			var stored domain.StudyProgress
			for _, item := range progress {
				if item.ID == card.Progress.ID {
					stored = item
				}
			}
			assert.Equal(t, domain.StudyStateReview, stored.Memory.State)
			assert.Equal(t, int64(1), stored.Memory.Reps)
			assert.True(t, next.Equal(stored.Memory.Due))
			assert.True(t, now.Equal(stored.Memory.LastReview))
			assert.True(t, stored.Graded())

			card, err = progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, hund, card.Progress.StudyItem, "a graded word is no longer due")
			again := domain.StudyMemory{State: domain.StudyStateLearning, Due: now.Add(time.Minute), Stability: 0.2, Difficulty: 6.8, Reps: 1, RemainingSteps: 1, LastReview: now}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: card.Progress.ID, Grade: domain.StudyGradeAgain, ReviewedAt: now, StudyDay: "2026-11-25", After: again}))
			card, err = progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, hund, card.Progress.StudyItem, "the introduction repeat is served at once when nothing is due")
			assert.Equal(t, domain.StudyStateLearning, card.Progress.Memory.State)
			assert.Equal(t, int64(1), card.Progress.Memory.Reps)
			hundProgressID := card.Progress.ID
			card, err = progressStore.NextStudyCard(owner, Language, now.Add(2*time.Minute))
			require.NoError(t, err)
			assert.Equal(t, hund, card.Progress.StudyItem, "and it is still due the same day")

			logs, err = progressStore.ListStudyReviewLog(owner, hundProgressID)
			require.NoError(t, err)
			require.Len(t, logs, 1)
			assert.Equal(t, domain.StudyGradeAgain, logs[0].Grade)

			// But a card already due still comes first.
			recordDueReview(t, progressStore, owner, stored.ID, 1, now)
			card, err = progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, haus, card.Progress.StudyItem, "a due card still comes before the waiting introduction repeat")

			// A review forgotten at now is a finish-line repeat: when nothing
			// else is due, selection serves it at once, before its step ends.
			againReview := domain.StudyMemory{State: domain.StudyStateRelearning, Due: now.Add(12 * time.Minute), Stability: 1, Difficulty: 5, Reps: 3, Lapses: 1, LastReview: now}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: stored.ID, ExpectedReps: 2, Grade: domain.StudyGradeAgain, ReviewedAt: now, StudyDay: "2026-11-25", After: againReview}))
			// The batch's other word is answered too, so nothing is due now.
			laterReview := domain.StudyMemory{State: domain.StudyStateReview, Due: domain.NextStudyDayStart(now).Add(9 * time.Hour), Stability: 3, Difficulty: 5, Reps: 2, LastReview: now}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: hundProgressID, ExpectedReps: 1, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: laterReview}))
			card, err = progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, haus, card.Progress.StudyItem, "the waiting repeat is served at once when nothing is due")
			assert.Equal(t, domain.StudyStateRelearning, card.Progress.Memory.State)

			// But a card already due still comes first.
			recordDueReview(t, progressStore, owner, hundProgressID, 2, now)
			card, err = progressStore.NextStudyCard(owner, Language, now)
			require.NoError(t, err)
			assert.Equal(t, hund, card.Progress.StudyItem, "a due card still comes before the waiting repeat")
		}},
		{Name: "what is due follows the Study day and a repeat across its boundary is due at it", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			// 2026-11-25 04:55 Berlin, five minutes before the Study day ends.
			late := time.Date(2026, 11, 25, 3, 55, 0, 0, time.UTC)
			_, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-24", late, 1, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID}})
			require.NoError(t, err)
			progress, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			byLemma := map[string]domain.StudyProgress{}
			for _, item := range progress {
				byLemma[item.CanonicalLemma] = item
			}
			boundary := domain.NextStudyDayStart(late)
			// Haus was forgotten five minutes before the boundary, so its repeat
			// would fall after it; hund is a review due this afternoon.
			repeat := domain.StudyMemory{State: domain.StudyStateRelearning, Due: late.Add(10 * time.Minute), Stability: 1, Difficulty: 5, Reps: 2, Lapses: 1, LastReview: late}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: byLemma["haus"].ID, Grade: domain.StudyGradeAgain, ReviewedAt: late, StudyDay: "2026-11-24", After: repeat}))
			later := domain.StudyMemory{State: domain.StudyStateReview, Due: boundary.Add(9 * time.Hour), Stability: 3, Difficulty: 5, Reps: 1, LastReview: late.Add(-24 * time.Hour)}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: byLemma["hund"].ID, Grade: domain.StudyGradeGotIt, ReviewedAt: late, StudyDay: "2026-11-24", After: later}))

			card, err := progressStore.NextStudyCard(owner, Language, late.Add(2*time.Minute))
			require.NoError(t, err)
			assert.Equal(t, haus, card.Progress.StudyItem, "a repeat capped at the boundary is still a same-day repeat")
			card, err = progressStore.NextStudyCard(owner, Language, boundary)
			require.NoError(t, err)
			assert.Equal(t, haus, card.Progress.StudyItem, "the repeat is due when the next Study day starts")
			_, err = progressStore.NextStudyCard(owner, Language, boundary.Add(time.Hour))
			require.NoError(t, err)

			// A review due later in a Study day belongs to that day and is due
			// from its start; one due on a later day waits.
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: byLemma["haus"].ID, ExpectedReps: 2, Grade: domain.StudyGradeGotIt, ReviewedAt: boundary, StudyDay: "2026-11-25", After: domain.StudyMemory{State: domain.StudyStateReview, Due: boundary.Add(72 * time.Hour), Stability: 3, Difficulty: 5, Reps: 3, Lapses: 1, LastReview: boundary}}))
			card, err = progressStore.NextStudyCard(owner, Language, boundary.Add(time.Minute))
			require.NoError(t, err)
			assert.Equal(t, hund, card.Progress.StudyItem, "a review due at 14:00 is due from the start of its Study day")
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: byLemma["hund"].ID, ExpectedReps: 1, Grade: domain.StudyGradeGotIt, ReviewedAt: boundary.Add(time.Minute), StudyDay: "2026-11-25", After: domain.StudyMemory{State: domain.StudyStateReview, Due: boundary.Add(72 * time.Hour), Stability: 3, Difficulty: 5, Reps: 2, LastReview: boundary.Add(time.Minute)}}))
			_, err = progressStore.NextStudyCard(owner, Language, boundary.Add(10*time.Hour))
			require.ErrorIs(t, err, domain.ErrNotFound, "a review due on a later Study day waits for it")
		}},
		{Name: "Primer card records retire a first-showing Got it and return a first Again to a later session", Run: primerCardRecordsScenario},
		{Name: "a Primer card's turn is stored, refuses Already known, and an Again repeat starts on the front", Run: primerRevealScenario},
		{Name: "Already known pre-screens a Primer word, leaves Primer and Screening, and its undo restores the card", Run: primerAlreadyKnownScenario},
		{Name: "a resolved Lookup cancels a Primer word's pre-screen and Screening offers it again", Run: primerPreScreenCancelledByLookupScenario},
		{Name: "a Lookup after a Pre-screened word enters study leaves the entered claim untouched", Run: primerPreScreenLookupAfterEntryScenario},
		{Name: "a New-word batch leaves out a word answered Already known after it was chosen", Run: primerPreScreenedBatchRaceScenario},
		{Name: "a Primer session is taken with its span and serves every ready word", Run: primerSessionScenario},
		{Name: "a confirmed Coming-up Checklist page records checked_at, the pre-screen and Discards in one transaction", Run: primerChecklistPageScenario},
		{Name: "a Primer session holds unready words and a waiting card takes its ready material once", Run: primerCardMaterialScenario},
		{Name: "the Primer span is empty without a Started Book whose current analysis has upcoming text", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
				{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			}})

			signals, err := h.Study().StudyPrimerSignals(owner, Language, domain.PrimerSpanDefault)
			require.NoError(t, err)
			assert.Empty(t, signals.Source.BookID, "a To Read Book is no Primer source Book")
			assert.Empty(t, signals.Words)
		}},
	}
}

// studyPrimerCardByID is the card with the ID, or nil.
func studyPrimerCardByID(cards []domain.StudyPrimerCard, id string) *domain.StudyPrimerCard {
	for i := range cards {
		if cards[i].ID == id {
			return &cards[i]
		}
	}
	return nil
}

// readyStudyWord reserves a word's Study material and marks it ready.
func readyStudyWord(t *testing.T, store StudyStore, owner string, identity domain.StudyItem) string {
	t.Helper()
	id, created, err := store.ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.TargetWord = identity.CanonicalLemma
	if identity.IsIdiom() {
		content.MatchedTokenOrdinals = []int{2}
	}
	require.NoError(t, store.RecordStudyMaterialReady(owner, id, content))
	return id
}

// requireBlankMaterialRefused checks that material missing its sentence, target
// word, Gloss or translation is not recorded as ready.
func requireBlankMaterialRefused(t *testing.T, store StudyStore, owner, id string) {
	t.Helper()
	blank := []struct {
		name     string
		blankOut func(*domain.StudyMaterialReadyContent)
	}{
		{"sentence", func(c *domain.StudyMaterialReadyContent) { c.Sentence = " " }},
		{"target word", func(c *domain.StudyMaterialReadyContent) { c.TargetWord = "" }},
		{"gloss", func(c *domain.StudyMaterialReadyContent) { c.Gloss = "\t" }},
		{"translation", func(c *domain.StudyMaterialReadyContent) { c.SentenceTranslation = "" }},
	}
	for _, tc := range blank {
		content := studyReadyContent()
		tc.blankOut(&content)
		require.ErrorIs(t, store.RecordStudyMaterialReady(owner, id, content), domain.ErrInvalidStudyMaterial, "a blank %s is not ready material", tc.name)
	}
}

// recordDueReview grades the word's review Got it into a Review due an hour ago,
// so selection serves it as a card already due.
func recordDueReview(t *testing.T, progressStore StudyProgressStore, owner, progressID string, expectedReps int64, now time.Time) {
	t.Helper()
	due := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(-time.Hour), Stability: 3, Difficulty: 5, Reps: expectedReps + 1, LastReview: now.Add(-72 * time.Hour)}
	require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: progressID, ExpectedReps: expectedReps, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: due}))
}

// singleWordIntroductionScenario checks a Keep going introduction: it adds one
// word from its ready material, due now, without taking a batch slot, and a
// carried-over word is taken again rather than introduced a second time.
func singleWordIntroductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund, tisch := studyNoun("haus"), studyNoun("hund"), studyNoun("tisch")
	hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
	tischID, _, err := store.ReserveStudyMaterial(owner, tisch)
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	dayOne := now.AddDate(0, 0, -1)

	introduced, err := progressStore.IntroduceStudyWord(owner, Language, now, domain.StudyBatchItem{StudyItem: haus, MaterialID: hausID})
	require.NoError(t, err)
	assert.Equal(t, haus, introduced.StudyItem)
	assert.Equal(t, "a building", introduced.LearnedMeaning, "the Gloss shown on introduction is the learned meaning")
	assert.True(t, now.Equal(introduced.IntroducedAt))
	assert.True(t, now.Equal(introduced.Memory.Due), "an introduced word is due now")
	assert.Equal(t, domain.StudyStateNew, introduced.Memory.State)
	assert.Zero(t, introduced.Memory.Reps)
	assert.False(t, introduced.Graded())
	ledger, err := progressStore.StudyBatchLedger(owner, Language, "2026-11-25")
	require.NoError(t, err)
	assert.Zero(t, ledger.Decided(), "a Keep going introduction takes no batch slot")

	_, err = progressStore.IntroduceStudyWord(owner, Language, now, domain.StudyBatchItem{StudyItem: haus, MaterialID: hausID})
	require.ErrorIs(t, err, domain.ErrNotFound, "a word already in study is not introduced twice")
	_, err = progressStore.IntroduceStudyWord(owner, Language, now, domain.StudyBatchItem{StudyItem: tisch, MaterialID: tischID})
	require.ErrorIs(t, err, domain.ErrNotFound, "a word whose material is not ready is not introduced")

	// A word taken on an earlier day but never answered is re-taken, not
	// introduced a second time.
	taken, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-24", dayOne, 1, []domain.StudyBatchItem{{StudyItem: hund, MaterialID: hundID}})
	require.NoError(t, err)
	require.Len(t, taken, 1)
	carried, err := progressStore.IntroduceStudyWord(owner, Language, now, domain.StudyBatchItem{StudyItem: hund, MaterialID: hundID, ProgressID: taken[0].ID})
	require.NoError(t, err)
	assert.Equal(t, taken[0].ID, carried.ID, "the same progress is taken again, not a second row")
	assert.True(t, now.Equal(carried.IntroducedAt))
	assert.True(t, now.Equal(carried.Memory.Due))
	progress, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Len(t, progress, 2)
}

// declinedBatchTakenOnce checks that taking a batch the learner declined
// consumes no other batch, so the day's limit counts distinct batches offered.
func declinedBatchTakenOnce(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	words := make([]domain.StudyBatchItem, 0, 4)
	for _, lemma := range []string{"haus", "hund", "tisch", "buch"} {
		identity := studyNoun(lemma)
		words = append(words, domain.StudyBatchItem{StudyItem: identity, MaterialID: readyStudyWord(t, store, owner, identity)})
	}
	const day = "2026-11-25"
	ledger := func() domain.StudyBatchLedger {
		ledger, err := progressStore.StudyBatchLedger(owner, Language, day)
		require.NoError(t, err)
		return ledger
	}
	require.NoError(t, progressStore.RecordStudyBatchOffer(owner, Language, day, 1))
	require.NoError(t, progressStore.DeclineStudyBatch(owner, Language, day, 3))
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 1, Declined: 1}, ledger())
	for i := range 3 {
		_, err := progressStore.TakeStudyBatch(owner, Language, day, now, 3, words[i:i+1])
		require.NoError(t, err, "take %d: the declined batch consumes no other", i+1)
	}
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: day, Offered: 3, Taken: 3}, ledger(), "three distinct batches were offered")
	_, err := progressStore.TakeStudyBatch(owner, Language, day, now, 3, words[3:])
	require.ErrorIs(t, err, domain.ErrStudyBatchLimit)

	const brakeDay = "2026-11-26"
	require.NoError(t, progressStore.DeclineStudyBatch(owner, Language, brakeDay, 1))
	_, err = progressStore.TakeStudyBatch(owner, Language, brakeDay, now.Add(24*time.Hour), 1, words[3:])
	require.NoError(t, err, "under the backlog brake the one batch, declined, can still be taken")
	_, err = progressStore.TakeStudyBatch(owner, Language, brakeDay, now.Add(24*time.Hour), 1, words[3:])
	require.ErrorIs(t, err, domain.ErrStudyBatchLimit)
}

// primerSessionScenario checks a Primer session at the store seam: it is
// recorded taken with the span the learner chose, serves its cards in rank
// order, keeps the answers given before leaving, and its cards count for
// retirement (ADR 0190 §3, §7, §10).
func primerSessionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund := studyNoun("haus"), studyNoun("hund")
	tisch := studyNoun("tisch")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	words := []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: readyStudyWord(t, store, owner, haus)},
		{StudyItem: hund, MaterialID: readyStudyWord(t, store, owner, hund)},
		{StudyItem: tisch, MaterialID: readyStudyWord(t, store, owner, tisch)},
	}

	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, words)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyPrimerBatchTaken, session.Outcome)
	assert.Equal(t, domain.PrimerSpanDefault, session.Span)
	assert.True(t, session.Session())
	assert.True(t, now.Equal(session.OfferedAt))
	assert.True(t, now.Equal(session.AnsweredAt), "starting is the decision to take the session")

	read, err := progressStore.StudyPrimerSession(owner, Language, session.ID)
	require.NoError(t, err)
	assert.Equal(t, session, read)
	_, err = progressStore.StudyPrimerSession(h.Seeds().OtherOwner(), Language, session.ID)
	require.ErrorIs(t, err, domain.ErrNotFound, "a session belongs to its learner")
	_, err = progressStore.StudyPrimerSession(owner, "it", session.ID)
	require.ErrorIs(t, err, domain.ErrNotFound, "a session belongs to its language")
	_, err = progressStore.StudyPrimerSession(owner, Language, uuid.NewString())
	require.ErrorIs(t, err, domain.ErrNotFound)

	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 3, "every ready word, in rank order")
	assert.Equal(t, []int{0, 1, 2}, []int{cards[0].Position, cards[1].Position, cards[2].Position})
	assert.Equal(t, []domain.StudyItem{haus, hund, tisch}, []domain.StudyItem{cards[0].StudyItem, cards[1].StudyItem, cards[2].StudyItem})

	// Answering keeps the first answer, and leaving early records nothing more.
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, cards[0].ID, domain.StudyGradeGotIt, now))
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, cards[1].ID, domain.StudyGradeAgain, now))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyPrimerAnswerGotIt, cards[0].FirstAnswer)
	assert.False(t, cards[0].GotItAt.IsZero())
	assert.Equal(t, domain.StudyPrimerAnswerAgain, cards[1].FirstAnswer)
	assert.Empty(t, cards[2].FirstAnswer, "a card left unanswered records nothing")

	// A session with no ready word is still recorded.
	empty, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanLong, now, nil)
	require.NoError(t, err)
	assert.True(t, empty.Session())
	emptyCards, err := progressStore.StudyPrimerSessionCards(owner, Language, empty.ID)
	require.NoError(t, err)
	assert.Empty(t, emptyCards)

	// The session's cards still count for retirement, so a fresh session drops
	// the word answered Got it at its first showing.
	records, err := progressStore.ListStudyPrimerCardRecords(owner, Language)
	require.NoError(t, err)
	retired := domain.StudyPrimerCardFactsOf(records).Retired
	assert.True(t, retired[haus], "a session's first-showing Got it retires its word")
	assert.False(t, retired[hund], "an Again keeps the word for a later session")
}

// primerCardRecordsScenario holds the card history Primer selection reads: each
// card's word, the Study day of its session and its first answer, so a
// first-showing Got it retires a word while a first Again or an unanswered card
// returns it to a later session (ADR 0178 §5, ADR 0190 §7).
func primerCardRecordsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund := studyNoun("haus"), studyNoun("hund")
	hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
	const day = "2026-11-25"
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID},
	})
	require.NoError(t, err)
	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, cards[0].ID, domain.StudyGradeGotIt, now))
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, cards[1].ID, domain.StudyGradeAgain, now))

	// Another learner's card and another language's card stay out of the read.
	otherHausID := readyStudyWord(t, store, h.Seeds().OtherOwner(), haus)
	_, err = progressStore.StartStudyPrimerSession(h.Seeds().OtherOwner(), Language, domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: haus, MaterialID: otherHausID}})
	require.NoError(t, err)
	casa := domain.WordItem("it", "casa", "NOUN", "")
	casaID := readyStudyWord(t, store, owner, casa)
	_, err = progressStore.StartStudyPrimerSession(owner, "it", domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: casa, MaterialID: casaID}})
	require.NoError(t, err)

	records, err := progressStore.ListStudyPrimerCardRecords(owner, Language)
	require.NoError(t, err)
	assert.ElementsMatch(t, []domain.StudyPrimerCardRecord{
		{StudyItem: haus, StudyDay: day, FirstAnswer: domain.StudyPrimerAnswerGotIt},
		{StudyItem: hund, StudyDay: day, FirstAnswer: domain.StudyPrimerAnswerAgain},
	}, records, "each card carries its session's Study day and its first answer; other learners and languages are out")

	facts := domain.StudyPrimerCardFactsOf(records)
	assert.Equal(t, map[domain.StudyItem]bool{haus: true}, facts.Retired, "only the first-showing Got it retires its word")
}

// primerRevealScenario holds the durable turn (ADR 0190 §5, §7, §10): the store
// records when a card's front was turned, refuses Already known afterwards, and
// clears the turn on an Again answer so the repeat starts on the front and can
// be turned again.
func primerRevealScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus := studyNoun("haus")
	material := readyStudyWord(t, store, owner, haus)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: haus, MaterialID: material}})
	require.NoError(t, err)
	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	cardID := cards[0].ID

	require.NoError(t, progressStore.RevealStudyPrimerCard(owner, Language, cardID, now))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	stored := studyPrimerCardByID(cards, cardID)
	require.NotNil(t, stored)
	assert.True(t, stored.RevealedAt.Equal(now), "the turn is stored")
	assert.Empty(t, stored.FirstAnswer)
	require.ErrorIs(t, progressStore.PreScreenStudyPrimerCard(owner, Language, cardID, now), domain.ErrStudyStale,
		"a turned card refuses Already known")

	// Again starts the repeat on the front: the turn is cleared, and the repeat
	// can be turned again. Already known stays refused because the repeat has a
	// first answer.
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, cardID, domain.StudyGradeAgain, now))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	stored = studyPrimerCardByID(cards, cardID)
	require.NotNil(t, stored)
	assert.True(t, stored.RevealedAt.IsZero(), "an Again answer clears the turn for the repeat")
	require.NoError(t, progressStore.RevealStudyPrimerCard(owner, Language, cardID, now.Add(time.Minute)))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	stored = studyPrimerCardByID(cards, cardID)
	require.NotNil(t, stored)
	assert.True(t, stored.RevealedAt.Equal(now.Add(time.Minute)), "the repeat is turned")
	require.ErrorIs(t, progressStore.PreScreenStudyPrimerCard(owner, Language, cardID, now), domain.ErrStudyStale)
}

// primerAlreadyKnownScenario holds Already known on a Primer card (ADR 0190 §5,
// §10; ticket #4032): it is a first answer only, refused once a card is answered
// or turned, pre-screens the word so it leaves Primer and Screening, claims no
// Study progress, and its undo clears it and restores the card.
func primerAlreadyKnownScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund := studyNoun("haus"), studyNoun("hund")
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
	}})
	hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID},
	})
	require.NoError(t, err)
	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	hausCard, hundCard := cards[0].ID, cards[1].ID

	// Both words are Screening candidates before the answer, so the exclusion
	// below is the pre-screen and nothing else.
	before, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	byIdentity := screeningByIdentity(before)
	require.Contains(t, byIdentity, haus)
	require.Contains(t, byIdentity, hund)

	require.NoError(t, progressStore.PreScreenStudyPrimerCard(owner, Language, hausCard, now))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	stored := studyPrimerCardByID(cards, hausCard)
	require.NotNil(t, stored)
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, stored.FirstAnswer)
	assert.True(t, now.Equal(stored.FirstAnsweredAt))
	assert.True(t, stored.GotItAt.IsZero(), "Already known completes the card without GotItAt")
	assert.True(t, stored.Complete())
	_, err = h.StudyDiscards().DiscardStudyPrimerCard(owner, Language, hausCard, now)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a pre-screened card takes no Discard")

	undoable, ok, err := progressStore.StudyPrimerCardUndoable(owner, Language, hausCard)
	require.NoError(t, err)
	require.True(t, ok, "the fresh answer offers its undo")
	assert.Equal(t, hausCard, undoable.ID)
	_, ok, err = progressStore.StudyPrimerCardUndoable(h.Seeds().OtherOwner(), Language, hausCard)
	require.NoError(t, err)
	assert.False(t, ok, "another learner's card offers no undo")

	// An answered card is refused: Already known is a first answer only, and a
	// pre-screened card is never graded until its undo.
	require.ErrorIs(t, progressStore.PreScreenStudyPrimerCard(owner, Language, hausCard, now), domain.ErrStudyStale)
	require.ErrorIs(t, progressStore.AnswerStudyPrimerCard(owner, Language, hausCard, domain.StudyGradeGotIt, now), domain.ErrStudyStale)
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, hundCard, domain.StudyGradeAgain, now))
	require.ErrorIs(t, progressStore.PreScreenStudyPrimerCard(owner, Language, hundCard, now), domain.ErrStudyStale,
		"a card already answered refuses Already known")
	require.ErrorIs(t, progressStore.PreScreenStudyPrimerCard(h.Seeds().OtherOwner(), Language, hundCard, now), domain.ErrNotFound)

	// The word is Pre-screened: it is not retired, it claims no Study progress,
	// it leaves Primer selection, and it leaves Screening's listing and its
	// confirmation.
	records, err := progressStore.ListStudyPrimerCardRecords(owner, Language)
	require.NoError(t, err)
	preScreened := domain.StudyPrimerCardFactsOf(records)
	assert.True(t, preScreened.AlreadyKnown[haus])
	assert.False(t, preScreened.Retired[haus], "Already known never retires a word")
	facts := domain.StudyPrimerFactsOf(domain.StudyPrimerEvidence{Signals: domain.StudyPrimerSignals{
		Source: domain.StudyPrimerSource{BookID: "book"},
		Words: map[domain.StudyItem]domain.StudyPrimerSignal{
			haus: {Count: domain.UpcomingMinCount, First: 0},
			hund: {Count: domain.UpcomingMinCount, First: 1},
		},
	}, Cards: records})
	assert.True(t, facts.PreScreened[haus])
	selected := domain.StudyPrimerWords(facts)
	for _, word := range selected {
		assert.NotEqual(t, haus, word.StudyItem, "a Pre-screened word is no Primer word")
	}
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "priming and pre-screening write no Study progress")

	after, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	byIdentity = screeningByIdentity(after)
	assert.NotContains(t, byIdentity, haus, "a Pre-screened word never appears on Screening")
	assert.Contains(t, byIdentity, hund, "a word only answered Again is still a Screening candidate")
	skipped, err := h.StudyScreening().RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
		Words: []domain.StudyItem{haus}, AnsweredAt: now,
	})
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{haus}, skipped, "Screening's confirmation skips a Pre-screened word")

	// Undo clears the answer and the card is offered and answerable again.
	require.NoError(t, progressStore.ClearStudyPrimerCardFirstAnswer(owner, Language, hausCard, now.Add(time.Minute)))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	stored = studyPrimerCardByID(cards, hausCard)
	require.NotNil(t, stored)
	assert.Empty(t, stored.FirstAnswer)
	assert.True(t, stored.FirstAnsweredAt.IsZero())
	assert.False(t, stored.Complete())
	_, ok, err = progressStore.StudyPrimerCardUndoable(owner, Language, hausCard)
	require.NoError(t, err)
	assert.False(t, ok, "an undone card offers no second undo")
	require.ErrorIs(t, progressStore.ClearStudyPrimerCardFirstAnswer(owner, Language, hausCard, now), domain.ErrStudyStale)
	restored, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	assert.Contains(t, screeningByIdentity(restored), haus, "undoing the pre-screen returns the word to Screening")
	require.NoError(t, progressStore.AnswerStudyPrimerCard(owner, Language, hausCard, domain.StudyGradeGotIt, now.Add(2*time.Minute)))
}

// primerPreScreenCancelledByLookupScenario holds the cancelling Lookup of the
// Pre-screened-word definition: a Pre-screened word the learner first meets by
// looking it up is an ordinary met word again, so Screening's listing and
// confirmation offer it (ADR 0190 §5, §10).
func primerPreScreenCancelledByLookupScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	seedBook(t, h, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
	}})
	lookupBook := seedBook(t, h, BookSeed{Text: &BookTextSeed{
		DocumentDigest: kosyncDigest,
		Units:          []UnitSeed{{SpineIndex: 0}},
	}})
	haus := studyNoun("haus")
	hausID := readyStudyWord(t, h.Study(), owner, haus)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := h.StudyProgress().StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}})
	require.NoError(t, err)
	cards, err := h.StudyProgress().StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	require.NoError(t, h.StudyProgress().PreScreenStudyPrimerCard(owner, Language, cards[0].ID, now))

	// The pre-screen alone leaves the word out of Screening and claims no
	// Study progress or Already-known event.
	excluded, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	assert.NotContains(t, screeningByIdentity(excluded), haus)
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "a pre-screen claims no Study progress")
	events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "a pre-screen records no Already-known event")

	// The learner's first meeting with it is a resolved Lookup, so the
	// pre-screen lapses: it is no longer Pre-screened, claims nothing, and is an
	// ordinary met word again for Screening and the new-word stream.
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
	recordLookups(t, h, owner, device, lookupOf("item-0", "item-0", "Text of", "", positionEpoch))
	require.NoError(t, h.Lookups().ResolveBookLookups(owner, lookupBook))
	h.Seeds().SeedLookupDecision(t, owner, lookupBook, kosyncDigest, "item-0", positionEpoch, domain.LookupResolution{
		Tried: true, Resolved: true,
		Identity: &domain.LookupIdentity{Language: Language, CanonicalLemma: "haus", UPOS: "NOUN"},
	})
	preScreened, err := h.StudyScreening().ListStudyPreScreenedWords(owner, Language)
	require.NoError(t, err)
	require.Len(t, preScreened, 1)
	assert.True(t, preScreened[0].HasResolvedLookup, "the resolved Lookup is read")
	assert.False(t, domain.StudyPreScreenedEnters(preScreened[0]), "a looked-up word is no longer Pre-screened")
	progress, err = h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "the lapsed pre-screen still claims no Study progress")
	events, err = h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "the lapsed pre-screen records no Already-known event")
	candidates, err := h.Study().ListStudyCandidates(owner, Language)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Equal(t, haus, candidates[0].StudyItem, "the looked-up word is an ordinary new-word candidate")
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	require.Len(t, stream.Candidates, 1)
	assert.Equal(t, haus, stream.Candidates[0].StudyItem, "the lapsed pre-screen never leaves the new-word stream order")
	offered, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	assert.Contains(t, screeningByIdentity(offered), haus, "a cancelling Lookup returns the word to Screening")

	skipped, err := h.StudyScreening().RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
		Words: []domain.StudyItem{haus}, AnsweredAt: now.Add(time.Minute),
	})
	require.NoError(t, err)
	assert.Empty(t, skipped, "Screening's confirmation accepts the looked-up word")
}

// studyCandidatesAmongScenario holds ListStudyCandidatesAmong to the full
// candidate list for the identities it is asked about.
func studyCandidatesAmongScenario() Scenario {
	return Scenario{Name: "study candidates among identities agree with the full candidate list for those identities", Run: func(t *testing.T, h Harness) {
		owner := h.Seeds().Owner()
		h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
			{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		}})
		h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
			{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			{Surface: "Katze", Lemma: "katze", UPOS: "NOUN"},
		}})

		all, err := h.Study().ListStudyCandidates(owner, Language)
		require.NoError(t, err)
		want := map[domain.StudyItem]domain.StudyCandidate{}
		for _, candidate := range all {
			want[candidate.StudyItem] = candidate
		}
		among, err := h.Study().ListStudyCandidatesAmong(owner, Language, []domain.StudyItem{studyNoun("haus"), studyNoun("katze"), studyNoun("nope"), {Language: Language, CanonicalLemma: "hund", UPOS: "VERB"}})
		require.NoError(t, err)
		require.ElementsMatch(t, []domain.StudyCandidate{want[studyNoun("haus")], want[studyNoun("katze")]}, among,
			"only the asked identities that are candidates: a word that is not one, or with another part of speech, is absent")
		t.Run("no identities asked for", func(t *testing.T) {
			none, err := h.Study().ListStudyCandidatesAmong(owner, Language, nil)
			require.NoError(t, err)
			require.Empty(t, none)
		})
		t.Run("another learner", func(t *testing.T) {
			other, err := h.Study().ListStudyCandidatesAmong(h.Seeds().OtherOwner(), Language, []domain.StudyItem{studyNoun("haus")})
			require.NoError(t, err)
			require.Empty(t, other, "another learner's Books are not candidates")
		})
	}}
}

// studyStreamScenario holds GetStudyStream and GetStudyStreamAmong to the
// candidate reads they are made of: the stream a reader orders is the same
// candidates, whichever store serves it.
func studyStreamScenario() Scenario {
	return Scenario{Name: "the study stream carries the candidates every reader orders", Run: func(t *testing.T, h Harness) {
		owner := h.Seeds().Owner()
		h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
			{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		}})
		h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
			{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
			{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
			{Surface: "Katze", Lemma: "katze", UPOS: "NOUN"},
		}})

		all, err := h.Study().ListStudyCandidates(owner, Language)
		require.NoError(t, err)
		stream, err := h.Study().GetStudyStream(owner, Language)
		require.NoError(t, err)
		require.ElementsMatch(t, all, stream.Candidates)
		require.Equal(t, domain.OrderStudyStream(all, stream.Signals).Candidates, stream.Ordered(nil),
			"the stream orders its candidates by its own reading signals")

		wanted := []domain.StudyItem{studyNoun("haus"), studyNoun("katze"), studyNoun("nope")}
		among, err := h.Study().ListStudyCandidatesAmong(owner, Language, wanted)
		require.NoError(t, err)
		amongStream, err := h.Study().GetStudyStreamAmong(owner, Language, wanted)
		require.NoError(t, err)
		require.ElementsMatch(t, among, amongStream.Candidates)

		idiom := domain.StudyCandidate{Occurrences: 99}
		idiom.ItemKind, idiom.Language, idiom.CanonicalLemma = domain.StudyItemIdiom, Language, "ins gras beissen"
		ordered := stream.Ordered([]domain.StudyCandidate{idiom})
		require.Len(t, ordered, len(all)+1, "the Idioms are ranked among the candidates")
		require.Contains(t, ordered, idiom)

		t.Run("another learner", func(t *testing.T) {
			other, err := h.Study().GetStudyStream(h.Seeds().OtherOwner(), Language)
			require.NoError(t, err)
			require.Empty(t, other.Candidates)
		})
	}}
}

// alreadyKnownScenario is the Already-known answer: an event beside the review
// log, never a grade.
func alreadyKnownScenario() Scenario {
	return Scenario{Name: "an Already-known answer is an event, never a grade, and the word enters study Mature", Run: func(t *testing.T, h Harness) {
		owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
		haus, hund := studyNoun("haus"), studyNoun("hund")
		hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
		now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
		_, err := progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}, {StudyItem: hund, MaterialID: hundID}})
		require.NoError(t, err)
		card, err := progressStore.NextStudyCard(owner, Language, now)
		require.NoError(t, err)
		require.Equal(t, haus, card.Progress.StudyItem)

		known := domain.StudyAlreadyKnownMemory(card.Progress.Memory, now)
		record := domain.StudyAlreadyKnownRecord{ProgressID: card.Progress.ID, ExpectedReps: 0, AnsweredAt: now, StudyDay: "2026-11-25", After: known}
		require.NoError(t, progressStore.RecordStudyAlreadyKnown(owner, record))
		require.ErrorIs(t, progressStore.RecordStudyAlreadyKnown(owner, record), domain.ErrStudyStale, "an introduction is answered once")
		require.ErrorIs(t, progressStore.RecordStudyAlreadyKnown(h.Seeds().OtherOwner(), record), domain.ErrNotFound, "another learner cannot answer it")

		logs, err := progressStore.ListStudyReviewLog(owner, card.Progress.ID)
		require.NoError(t, err)
		assert.Empty(t, logs, "an Already-known answer is never a grade")
		events, err := progressStore.ListStudyAlreadyKnownEvents(owner, Language)
		require.NoError(t, err)
		require.Len(t, events, 1)
		assert.Equal(t, haus, events[0].StudyItem, "the event is keyed like Study progress")
		assert.Equal(t, card.Progress.ID, events[0].ProgressID)
		assert.Equal(t, hausID, events[0].MaterialID)
		assert.Equal(t, domain.StudyAlreadyKnownIntroduction, events[0].Source)
		assert.Equal(t, "2026-11-25", events[0].StudyDay)
		assert.True(t, now.Equal(events[0].AnsweredAt))

		progress, err := progressStore.ListStudyProgress(owner, Language)
		require.NoError(t, err)
		var stored domain.StudyProgress
		for _, item := range progress {
			if item.ID == card.Progress.ID {
				stored = item
			}
		}
		assert.Equal(t, domain.StudyStateReview, stored.Memory.State)
		assert.GreaterOrEqual(t, stored.Memory.ScheduledDays, int64(domain.MatureDays))
		assert.True(t, known.Due.Equal(stored.Memory.Due))
		assert.True(t, domain.IsStudyMature(stored))
		assert.False(t, domain.StudyAlreadyKnownOffered(stored))

		card, err = progressStore.NextStudyCard(owner, Language, now)
		require.NoError(t, err)
		assert.Equal(t, hund, card.Progress.StudyItem, "the answered word is no longer due: its place in the batch is complete")

		gradedRecord := domain.StudyGradeRecord{ProgressID: stored.ID, ExpectedReps: stored.Memory.Reps, Grade: domain.StudyGradeGotIt, ReviewedAt: known.Due, StudyDay: "2026-12-16", After: known}
		require.NoError(t, progressStore.RecordStudyGrade(owner, gradedRecord), "later reviews are graded as ordinary")
		require.ErrorIs(t, progressStore.RecordStudyAlreadyKnown(owner, domain.StudyAlreadyKnownRecord{ProgressID: stored.ID, ExpectedReps: stored.Memory.Reps + 1, AnsweredAt: known.Due, StudyDay: "2026-12-16", After: known}), domain.ErrStudyStale, "Already known is never offered on a later review")
	}}
}

// studyCorpusScenario holds the Corpus (ADR 0136 §2, ADR 0167): every analysed
// Book of the language supplies the Study stream, whatever its reading-state
// bucket.
func studyCorpusScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	read := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}}})
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"}}})
	require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, read, previouslyReadCompletedAt(t)))

	lemmas := func() []string {
		candidates, err := h.Study().ListStudyCandidates(owner, Language)
		require.NoError(t, err)
		var found []string
		for _, candidate := range candidates {
			found = append(found, candidate.CanonicalLemma)
		}
		return found
	}
	require.ElementsMatch(t, []string{"haus", "hund"}, lemmas(), "a Read Book and a To Read Book supply Study candidates")
}

// studyPriorityCountsScenario holds both adapters to the counts that order new
// words (ADR 0136 §2): the sum over every Book of the language, whatever its
// reading-state bucket.
func studyPriorityCountsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	occurrences := func(lemma string, count int) []OccurrenceSeed {
		seeds := make([]OccurrenceSeed, count)
		for i := range seeds {
			seeds[i] = OccurrenceSeed{Surface: lemma, Lemma: lemma, UPOS: "NOUN"}
		}
		return seeds
	}
	join := func(groups ...[]OccurrenceSeed) []OccurrenceSeed {
		var all []OccurrenceSeed
		for _, group := range groups {
			all = append(all, group...)
		}
		return all
	}
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: join(occurrences("haus", 2), occurrences("hund", 1))})
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: join(occurrences("hund", 3), occurrences("katze", 1))})
	read := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: join(occurrences("katze", 10), occurrences("haus", 5))})
	require.NoError(t, h.BookState().MarkBookPreviouslyRead(owner, read, previouslyReadCompletedAt(t)))

	candidates, err := h.Study().ListStudyCandidates(owner, Language)
	require.NoError(t, err)
	got := map[string]int64{}
	for _, candidate := range candidates {
		got[candidate.CanonicalLemma] = candidate.Occurrences
	}
	assert.Equal(t, map[string]int64{
		"haus":  7,
		"hund":  4,
		"katze": 11,
	}, got, "every Book of the language counts, whatever its bucket")

	among, err := h.Study().ListStudyCandidatesAmong(owner, Language, []domain.StudyItem{studyNoun("haus"), studyNoun("katze")})
	require.NoError(t, err)
	amongCounts := make(map[string]int64, len(among))
	for _, candidate := range among {
		amongCounts[candidate.CanonicalLemma] = candidate.Occurrences
	}
	assert.Equal(t, map[string]int64{"haus": 7, "katze": 11}, amongCounts, "Among returns the same counts as the full list")

	ordered := domain.OrderStudyStream(candidates, domain.StudyReadingSignals{}).Candidates
	require.Len(t, ordered, 3)
	assert.Equal(t, []string{"katze", "haus", "hund"}, []string{ordered[0].CanonicalLemma, ordered[1].CanonicalLemma, ordered[2].CanonicalLemma},
		"the frequency over every Book of the language decides, including a Read Book's occurrences")
}

// introducedStudyWord introduces a word and returns its progress.
func introducedStudyWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	materialID := readyStudyWord(t, h.Study(), owner, identity)
	introduced, err := h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC), 3, []domain.StudyBatchItem{{StudyItem: identity, MaterialID: materialID}})
	require.NoError(t, err)
	require.Len(t, introduced, 1)
	return introduced[0]
}

// primerPreScreenedBatchRaceScenario holds the batch-write recheck: a word the
// learner answers Already known on a Primer card after the batch was chosen is
// Pre-screened by the time the batch is taken, so the write never introduces it
// as new (ADR 0190 §5).
func primerPreScreenedBatchRaceScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	haus, hund := studyNoun("haus"), studyNoun("hund")
	hausMaterial := readyStudyWord(t, h.Study(), owner, haus)
	hundMaterial := readyStudyWord(t, h.Study(), owner, hund)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := h.StudyProgress().StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausMaterial}})
	require.NoError(t, err)
	cards, err := h.StudyProgress().StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	require.NoError(t, h.StudyProgress().PreScreenStudyPrimerCard(owner, Language, cards[0].ID, now))

	introduced, err := h.StudyProgress().TakeStudyBatch(owner, Language, "2026-11-25", now, 2,
		[]domain.StudyBatchItem{
			{StudyItem: haus, MaterialID: hausMaterial},
			{StudyItem: hund, MaterialID: hundMaterial},
		})
	require.NoError(t, err)
	require.Len(t, introduced, 1, "the Pre-screened word is skipped")
	assert.Equal(t, hund, introduced[0].StudyItem)
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.Equal(t, hund, progress[0].StudyItem)
}

// primerPreScreenLookupAfterEntryScenario holds the settled rule that a Lookup
// after entry changes nothing: the word already has Study progress, so it is
// not Pre-screened, and the entered claim and its one Already-known event stay
// (ADR 0190 §5; spec #4025 "Lookup cancels", settled).
func primerPreScreenLookupAfterEntryScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	seedBook(t, h, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
	}})
	lookupBook := seedBook(t, h, BookSeed{Text: &BookTextSeed{
		DocumentDigest: kosyncDigest,
		Units:          []UnitSeed{{SpineIndex: 0}},
	}})
	haus := studyNoun("haus")
	hausID := readyStudyWord(t, h.Study(), owner, haus)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := h.StudyProgress().StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausID}})
	require.NoError(t, err)
	cards, err := h.StudyProgress().StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	require.NoError(t, h.StudyProgress().PreScreenStudyPrimerCard(owner, Language, cards[0].ID, now))

	entered, err := h.StudyScreening().RecordStudyPreScreenedEntrances(owner, Language, []domain.StudyItem{haus}, now)
	require.NoError(t, err)
	require.Len(t, entered, 1, "the met Pre-screened word enters study")
	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progress, 1)
	enteredProgress := progress[0]
	events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	require.Len(t, events, 1)
	require.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)

	// A Lookup resolves after the claim was entered. The word has Study
	// progress, so it is not Pre-screened and the claim is never lapsed.
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	pushDigest(t, h, owner, device, kosyncDigest, 0.5, domain.KosyncMetadata{}, positionEpoch)
	recordLookups(t, h, owner, device, lookupOf("item-0", "item-0", "Text of", "", positionEpoch))
	require.NoError(t, h.Lookups().ResolveBookLookups(owner, lookupBook))
	h.Seeds().SeedLookupDecision(t, owner, lookupBook, kosyncDigest, "item-0", positionEpoch, domain.LookupResolution{
		Tried: true, Resolved: true,
		Identity: &domain.LookupIdentity{Language: Language, CanonicalLemma: "haus", UPOS: "NOUN"},
	})
	preScreened, err := h.StudyScreening().ListStudyPreScreenedWords(owner, Language)
	require.NoError(t, err)
	require.Len(t, preScreened, 1)
	assert.True(t, preScreened[0].InStudy, "the entered word is in study")
	assert.True(t, preScreened[0].HasResolvedLookup, "the later Lookup is read")
	assert.False(t, domain.StudyPreScreenedEnters(preScreened[0]), "an entered word is not Pre-screened")

	// Re-running the entry changes nothing: no second claim and no second event.
	again, err := h.StudyScreening().RecordStudyPreScreenedEntrances(owner, Language, []domain.StudyItem{haus}, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, again, "the entered claim is left alone")
	progress, err = h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.Equal(t, enteredProgress.ID, progress[0].ID, "the entered progress is untouched")
	assert.True(t, enteredProgress.Memory.Due.Equal(progress[0].Memory.Due), "the first review keeps its due time")
	events, err = h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Len(t, events, 1, "the later Lookup writes no second Already-known event")
	assert.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)
}
