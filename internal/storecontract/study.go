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
		alreadyKnownScenario(),
		{Name: "a graded card is logged with its state before and after and is graded once", Run: func(t *testing.T, h Harness) {
			owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
			haus, hund := studyNoun("haus"), studyNoun("hund")
			hausID, hundID := readyStudyWord(t, store, owner, haus), readyStudyWord(t, store, owner, hund)
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			seedIntroducedStudyWord(t, h, owner, hund, hundID, now)
			seedIntroducedStudyWord(t, h, owner, haus, hausID, now)

			_, err := progressStore.NextStudyCard(owner, Language, now.Add(-time.Hour))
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
			seedIntroducedStudyWord(t, h, owner, haus, hausID, late)
			seedIntroducedStudyWord(t, h, owner, hund, hundID, late)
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
		{Name: "a historical Primer card first answered Already known pre-screens the word, and Screening skips it", Run: primerPreScreenScenario},
		{Name: "a resolved Lookup does not cancel a Pre-screened word and Screening still skips it", Run: primerPreScreenSurvivesLookupScenario},
		{Name: "a Lookup after a Pre-screened word enters study leaves the entered claim untouched", Run: primerPreScreenLookupAfterEntryScenario},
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
		seedIntroducedStudyWord(t, h, owner, haus, hausID, now)
		seedIntroducedStudyWord(t, h, owner, hund, hundID, now)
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

// introducedStudyWord puts a word with ready material into Study, new and due
// now, and returns its progress.
func introducedStudyWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	materialID := readyStudyWord(t, h.Study(), owner, identity)
	return seedIntroducedStudyWord(t, h, owner, identity, materialID, time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC))
}

// primerPreScreenScenario holds the Pre-screened word rule (ADR 0190 §5, §10;
// ADR 0191 §3-§4; ADR 0194 §4): a Primer card first answered Already known
// claims no Study progress or Already-known event, is held out of Screening and
// skipped by its confirmation, and is listed as Pre-screened.
func primerPreScreenScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	haus, hund := studyNoun("haus"), studyNoun("hund")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	seedStudyPreScreen(t, h, owner, haus, now)

	// Both words are met in Read text, so Screening would offer both but for
	// the pre-screen.
	h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
	}})

	preScreened, err := h.StudyScreening().ListStudyPreScreenedWords(owner, Language)
	require.NoError(t, err)
	require.Len(t, preScreened, 1)
	assert.Equal(t, haus, preScreened[0].StudyItem)
	assert.False(t, preScreened[0].InStudy)

	progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "priming and pre-screening write no Study progress")
	events, err := h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "a pre-screen records no Already-known event")

	after, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	byIdentity := screeningByIdentity(after)
	assert.NotContains(t, byIdentity, haus, "a Pre-screened word never appears on Screening")
	assert.Contains(t, byIdentity, hund, "an ordinary met word is still a Screening candidate")
	skippedItems, err := h.StudyScreening().RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
		Words: []domain.StudyItem{haus}, AnsweredAt: now,
	})
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{haus}, skippedItems, "Screening's confirmation skips a Pre-screened word")
}

// primerPreScreenSurvivesLookupScenario holds ADR 0194 §4: a resolved Lookup
// does not cancel the pre-screen, so the Pre-screened word stays out of
// Screening's listing and its confirmation and claims nothing yet.
func primerPreScreenSurvivesLookupScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	lookupBook := seedBook(t, h, BookSeed{Text: &BookTextSeed{
		DocumentDigest: kosyncDigest,
		Units:          []UnitSeed{{SpineIndex: 0}},
	}})
	haus := studyNoun("haus")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	seedStudyPreScreen(t, h, owner, haus, now)
	// The word is met in Read text too, so Screening would offer it but for
	// the pre-screen.
	seedBook(t, h, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
	}})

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

	// The learner looks the word up, and the Lookup resolves. The pre-screen
	// survives: the word is still Pre-screened, is still held out of Screening,
	// and claims nothing yet.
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
	assert.False(t, preScreened[0].InStudy)
	assert.NotEmpty(t, preScreened[0].Occurrences, "the seeded Book meets the word in Read text")
	assert.True(t, domain.StudyPreScreenedEnters(preScreened[0]), "a resolved Lookup does not cancel the pre-screen")
	progress, err = h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "the surviving pre-screen still claims no Study progress")
	events, err = h.StudyProgress().ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "the surviving pre-screen records no Already-known event")
	candidates, err := h.Study().ListStudyCandidates(owner, Language)
	require.NoError(t, err)
	require.Len(t, candidates, 1)
	assert.Equal(t, haus, candidates[0].StudyItem, "the word stays a Corpus candidate")
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	require.Len(t, stream.Candidates, 1)
	assert.Equal(t, haus, stream.Candidates[0].StudyItem, "a Lookup never changes the new-word stream order")
	offered, err := h.StudyScreening().ListStudyScreeningCandidates(owner, Language)
	require.NoError(t, err)
	assert.NotContains(t, screeningByIdentity(offered), haus, "a resolved Lookup does not return the word to Screening")

	screeningSkipped, err := h.StudyScreening().RecordStudyScreeningPage(owner, Language, domain.StudyScreeningAnswer{
		Words: []domain.StudyItem{haus}, AnsweredAt: now.Add(time.Minute),
	})
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{haus}, screeningSkipped, "Screening's confirmation still skips a Pre-screened word")
}

// primerPreScreenLookupAfterEntryScenario holds the settled rule that a Lookup
// after entry changes nothing: the word already has Study progress, so it is
// not Pre-screened, and the entered claim and its one Already-known event stay
// (ADR 0190 §5, ADR 0194 §4).
func primerPreScreenLookupAfterEntryScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	lookupBook := seedBook(t, h, BookSeed{Text: &BookTextSeed{
		DocumentDigest: kosyncDigest,
		Units:          []UnitSeed{{SpineIndex: 0}},
	}})
	haus := studyNoun("haus")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	seedStudyPreScreen(t, h, owner, haus, now)
	// The word is met in Read text, so its pre-screen enters once met.
	seedBook(t, h, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
	}})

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
