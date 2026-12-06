package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyCorrectionsStore is the surface that lets Study react to a Lemma
// correction or an Occurrence exclusion (ADR 0134 §6). ListStudyOccurrences
// reads the occurrences that resolve to a word's identity under current
// evidence. SupersedeStudyMaterial replaces a word's current material, and
// CompleteStudyReintroductions moves a word onto its ready replacement. A word
// is withdrawn and returned with SetStudyWordWithdrawn.
type StudyCorrectionsStore interface { //nolint:interfacebloat // one seam over the Study correction and Analysis-update reads and writes
	ListStudyOccurrences(owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	// FindStudyOccurrences returns what the correction check decides from
	// without listing every occurrence: the given source when it still resolves
	// to the identity, otherwise one valid occurrence, otherwise none.
	FindStudyOccurrences(owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error)
	SupersedeStudyMaterial(owner, materialID string) error
	SetStudyWordWithdrawn(owner, progressID string, withdrawn bool, now time.Time) error
	CompleteStudyReintroductions(owner, language string, now time.Time) error
	// StudyOccurrenceLocator completes an occurrence with the unit and token
	// span an Analysis update carries decisions across runs by. A token that no
	// longer exists is domain.ErrNotFound. RelocateStudyMaterial names the
	// occurrence a word's ready, current material now comes from, and
	// SetStudyMaterialEvidence records what a preparation attempt saw on a
	// pending record.
	StudyOccurrenceLocator(owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error)
	// StudyOccurrenceSentence returns the sentence that holds the occurrence's
	// token in the Book's current analysis, found by its locator. A token the
	// current analysis does not hold is domain.ErrNotFound. It is what decides a
	// Study material refresh after an Analysis update (ADR 0154).
	StudyOccurrenceSentence(owner string, ref domain.StudyOccurrenceRef) (domain.StudySentence, error)
	RelocateStudyMaterial(owner, materialID string, ref domain.StudyOccurrenceRef) error
	SetStudyMaterialEvidence(owner, materialID, evidence string) error
	// RecordStudyMaterialNoDictionaryEntry settles a pending record as
	// unpreparable for having no dictionary entry, with the dictionary pin that
	// was asked. ReopenStudyMaterialNoDictionaryEntry makes it pending again
	// only for a different pin; anything else is domain.ErrNotFound.
	RecordStudyMaterialNoDictionaryEntry(owner, materialID, pin string) error
	ReopenStudyMaterialNoDictionaryEntry(owner, materialID, pin string) error
	// ReserveStudyRefresh starts a replacement for a word's current material,
	// pinned to the occurrence it is prepared from, and reports false when one
	// is already in flight. ListStudyRefreshes reads the in-flight replacements,
	// DeleteStudyRefresh discards one, and CompleteStudyRefreshes moves each
	// word onto its ready replacement keeping its schedule (ADR 0154).
	ReserveStudyRefresh(owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error)
	ListStudyRefreshes(owner, language string) ([]domain.StudyRefresh, error)
	DeleteStudyRefresh(owner, id string) error
	CompleteStudyRefreshes(owner, language string, now time.Time) error
}

func studyCorrectionsScenarios() []Scenario {
	return []Scenario{
		{Name: "study occurrences follow corrections and exclusions, and a correction puts nothing into study", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			bookID := seedReviewBook(t, h)
			weg, pfad := studyNoun("weg"), studyNoun("pfad")

			before, err := h.StudyCorrections().ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.Len(t, before, 2)

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			after, err := h.StudyCorrections().ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			assert.Equal(t, before[1:], after, "a correction moves the occurrence out of the word")
			moved, err := h.StudyCorrections().ListStudyOccurrences(owner, pfad)
			require.NoError(t, err)
			assert.Equal(t, before[:1], moved, "and into the identity it points to")

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			none, err := h.StudyCorrections().ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			assert.Empty(t, none, "an exclusion removes the occurrence")

			progress, err := h.StudyProgress().ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, progress, "the identity a correction points to is never put into study")
			other, err := h.StudyCorrections().ListStudyOccurrences(h.Seeds().OtherOwner(), pfad)
			require.NoError(t, err)
			assert.Empty(t, other, "occurrences belong to their learner")
		}},
		{Name: "the correction check finds the source, else one valid occurrence, as the full listing decides", Run: func(t *testing.T, h Harness) {
			owner, corrections := h.Seeds().Owner(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			weg, pfad := studyNoun("weg"), studyNoun("pfad")
			all, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.Len(t, all, 2)
			bare := func(ref domain.StudyOccurrenceRef) domain.StudyOccurrenceRef {
				ref.UnitID, ref.StartOffset, ref.EndOffset = "", 0, 0
				return ref
			}

			for _, source := range all {
				found, err := corrections.FindStudyOccurrences(owner, weg, source)
				require.NoError(t, err)
				assert.Equal(t, []domain.StudyOccurrenceRef{source}, found, "a source that resolves is its own witness")
			}
			found, err := corrections.FindStudyOccurrences(owner, weg, bare(all[1]))
			require.NoError(t, err)
			assert.Equal(t, []domain.StudyOccurrenceRef{all[1]}, found, "an unlocated source is still found in its own run")

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			found, err = corrections.FindStudyOccurrences(owner, weg, all[0])
			require.NoError(t, err)
			assert.Equal(t, all[1:], found, "a corrected-away source yields another valid occurrence")
			found, err = corrections.FindStudyOccurrences(owner, pfad, all[0])
			require.NoError(t, err)
			assert.Equal(t, all[:1], found, "and the identity a correction points to resolves it")

			other := all[0]
			other.SentenceOrdinal, other.TokenOrdinal = 98, 97
			found, err = corrections.FindStudyOccurrences(owner, weg, other)
			require.NoError(t, err)
			assert.Equal(t, all[1:], found, "a source that does not exist yields another valid occurrence")

			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			found, err = corrections.FindStudyOccurrences(owner, weg, all[0])
			require.NoError(t, err)
			assert.Empty(t, found, "no valid occurrence remains")
			found, err = corrections.FindStudyOccurrences(owner, weg, all[1])
			require.NoError(t, err)
			assert.Empty(t, found, "an excluded source does not resolve")
			found, err = corrections.FindStudyOccurrences(h.Seeds().OtherOwner(), pfad, all[0])
			require.NoError(t, err)
			assert.Empty(t, found, "occurrences belong to their learner")
		}},
		{Name: "a re-introduced word moves onto new material and keeps its scheduling state", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.Len(t, occurrences, 2)

			first := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: first}})
			require.NoError(t, err)
			kept := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 2, Lapses: 1, LastReview: now}
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: listed[0].ID, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: kept}))
			word := listed[0]
			assert.False(t, word.Corrected())

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			require.NoError(t, corrections.SupersedeStudyMaterial(owner, first))
			require.ErrorIs(t, corrections.SupersedeStudyMaterial(owner, first), domain.ErrNotFound, "material is replaced once")
			require.ErrorIs(t, corrections.SupersedeStudyMaterial(h.Seeds().OtherOwner(), first), domain.ErrNotFound, "another learner cannot replace it")

			current, err := material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, current, "the replaced material is no longer current")
			old, err := material.GetStudyMaterial(owner, first)
			require.NoError(t, err)
			assert.Equal(t, "a way", old.Gloss, "but it is kept for the review log")
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.True(t, listed[0].Reintroducing, "the word waits for new material")
			assert.False(t, domain.StudyCardIsDue(listed[0], kept.Due.Add(time.Hour)), "and has no card until it is ready")
			require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now.Add(time.Hour)))
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, first, listed[0].MaterialID, "a word is not moved before its new material is ready")

			replacement, created, err := material.ReserveStudyMaterial(owner, weg)
			require.NoError(t, err)
			require.True(t, created, "a word whose material was replaced is reserved again")
			require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now.Add(time.Hour)))
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, first, listed[0].MaterialID, "nor while it is still being prepared")

			content := studyReadyContent()
			content.BookID, content.AnalysisRunID, content.CorpusID = occurrences[1].BookID, occurrences[1].AnalysisRunID, occurrences[1].CorpusID
			content.SentenceOrdinal, content.TokenOrdinal, content.Gloss = occurrences[1].SentenceOrdinal, occurrences[1].TokenOrdinal, "a road"
			require.NoError(t, material.RecordStudyMaterialReady(owner, replacement, content))
			require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now.Add(time.Hour)))

			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			reintroduced := listed[0]
			assert.Equal(t, replacement, reintroduced.MaterialID)
			assert.Equal(t, "a road", reintroduced.LearnedMeaning, "the learned meaning is re-anchored to the new Gloss")
			assert.False(t, reintroduced.Reintroducing)
			assert.True(t, reintroduced.Corrected(), "the card is marked as corrected")
			assert.True(t, now.Add(time.Hour).Equal(reintroduced.CorrectedAt))
			assert.Equal(t, word.ID, reintroduced.ID)
			assert.True(t, kept.Due.Equal(reintroduced.Memory.Due), "the FSRS state is kept")
			assert.Equal(t, kept.State, reintroduced.Memory.State)
			assert.InDelta(t, kept.Stability, reintroduced.Memory.Stability, 1e-9)
			assert.InDelta(t, kept.Difficulty, reintroduced.Memory.Difficulty, 1e-9)
			assert.Equal(t, kept.Reps, reintroduced.Memory.Reps)
			assert.Equal(t, kept.Lapses, reintroduced.Memory.Lapses)
			logs, err := progressStore.ListStudyReviewLog(owner, word.ID)
			require.NoError(t, err)
			require.Len(t, logs, 1, "the review history is kept")
			assert.Equal(t, first, logs[0].MaterialID)

			card, err := progressStore.NextStudyCard(owner, Language, kept.Due)
			require.NoError(t, err)
			assert.Equal(t, replacement, card.Material.ID, "the next review shows the new material")
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: word.ID, ExpectedReps: 2, Grade: domain.StudyGradeGotIt, ReviewedAt: kept.Due, StudyDay: "2026-11-28",
				After: domain.StudyMemory{State: domain.StudyStateReview, Due: kept.Due.Add(240 * time.Hour), Stability: 9, Difficulty: 5, ScheduledDays: 10, Reps: 3, Lapses: 1, LastReview: kept.Due}}))
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.False(t, listed[0].Corrected(), "answering the corrected card clears the mark")
		}},
		{Name: "a word with no valid occurrence is withdrawn with its progress kept, and returns", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)

			require.NoError(t, corrections.SetStudyWordWithdrawn(owner, listed[0].ID, true, now))
			require.NoError(t, corrections.SetStudyWordWithdrawn(owner, listed[0].ID, true, now), "withdrawing twice changes nothing")
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1, "its progress is kept")
			assert.True(t, listed[0].Withdrawn)
			assert.Equal(t, "a way", listed[0].LearnedMeaning)
			_, err = progressStore.NextStudyCard(owner, Language, now.Add(time.Hour))
			require.ErrorIs(t, err, domain.ErrNotFound, "a withdrawn word is not due")
			require.ErrorIs(t, corrections.SetStudyWordWithdrawn(h.Seeds().OtherOwner(), listed[0].ID, false, now), domain.ErrNotFound)

			require.NoError(t, corrections.SetStudyWordWithdrawn(owner, listed[0].ID, false, now))
			card, err := progressStore.NextStudyCard(owner, Language, now.Add(time.Hour))
			require.NoError(t, err)
			assert.Equal(t, weg, card.Progress.StudyItem, "it returns when evidence reappears")
		}},
		{Name: "a word whose replacement material cannot be prepared is withdrawn", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)

			require.NoError(t, corrections.SupersedeStudyMaterial(owner, id))
			replacement, created, err := material.ReserveStudyMaterial(owner, weg)
			require.NoError(t, err)
			require.True(t, created)
			require.NoError(t, material.RecordStudyMaterialUnpreparable(owner, replacement, domain.StudyOmissionSentenceQuality))
			require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, now))
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.True(t, listed[0].Withdrawn, "no usable occurrence is left")
			assert.Empty(t, listed[0].WithdrawnReason, "a correction's withdrawal has no other reason")
			assert.Equal(t, id, listed[0].MaterialID)
			assert.Equal(t, int64(0), listed[0].Memory.Reps)
		}},
		{Name: "an occurrence has a locator, material follows it to a new run, and an attempt records what it saw", Run: func(t *testing.T, h Harness) {
			owner, material, corrections := h.Seeds().Owner(), h.Study(), h.StudyCorrections()
			seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.Len(t, occurrences, 2)
			assert.NotEmpty(t, occurrences[0].UnitID, "an occurrence carries the locator an Analysis update carries decisions by")
			assert.NotEqual(t, occurrences[0].StartOffset, occurrences[1].StartOffset)

			bare := occurrences[0]
			bare.UnitID, bare.StartOffset, bare.EndOffset = "", 0, 0
			located, err := corrections.StudyOccurrenceLocator(owner, bare)
			require.NoError(t, err)
			assert.Equal(t, occurrences[0], located)
			missing := bare
			missing.TokenOrdinal = 99
			_, err = corrections.StudyOccurrenceLocator(owner, missing)
			require.ErrorIs(t, err, domain.ErrNotFound)

			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			require.NoError(t, corrections.RelocateStudyMaterial(owner, id, occurrences[1]))
			moved, err := material.GetStudyMaterial(owner, id)
			require.NoError(t, err)
			assert.Equal(t, occurrences[1].SentenceOrdinal, moved.SentenceOrdinal)
			assert.Equal(t, occurrences[1].TokenOrdinal, moved.TokenOrdinal)
			assert.Equal(t, occurrences[1].AnalysisRunID, moved.AnalysisRunID)
			assert.Equal(t, "a way", moved.Gloss, "the material's content is kept")
			assert.Equal(t, studyReadyContent().Sentence, moved.Sentence)
			require.ErrorIs(t, corrections.RelocateStudyMaterial(h.Seeds().OtherOwner(), id, occurrences[0]), domain.ErrNotFound)

			pending, created, err := material.ReserveStudyMaterial(owner, studyNoun("pfad"))
			require.NoError(t, err)
			require.True(t, created)
			require.ErrorIs(t, corrections.RelocateStudyMaterial(owner, pending, occurrences[0]), domain.ErrNotFound, "only ready material is relocated")
			require.NoError(t, corrections.SetStudyMaterialEvidence(owner, pending, "fingerprint-1"))
			require.NoError(t, material.RecordStudyMaterialUnpreparable(owner, pending, domain.StudyOmissionMeaning))
			skipped, err := material.GetStudyMaterial(owner, pending)
			require.NoError(t, err)
			assert.Equal(t, "fingerprint-1", skipped.EvidenceFingerprint)
			require.ErrorIs(t, corrections.SetStudyMaterialEvidence(owner, pending, "fingerprint-2"), domain.ErrNotFound, "a settled record is not rewritten")
		}},
		{Name: "an occurrence's sentence is found by its locator after an Analysis update changes it", Run: func(t *testing.T, h Harness) {
			owner, corrections := h.Seeds().Owner(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			occurrences, err := corrections.ListStudyOccurrences(owner, studyNoun("weg"))
			require.NoError(t, err)
			require.Len(t, occurrences, 2)
			source := occurrences[0]
			require.NotEmpty(t, source.UnitID, "an occurrence carries the locator an Analysis update carries decisions by")

			held, err := corrections.StudyOccurrenceSentence(owner, source)
			require.NoError(t, err)
			assert.Equal(t, source, held.Occurrence, "the token is in its own run")
			assert.Equal(t, "Weg", held.Text)

			// An Analysis update keeps the token's locator and makes its
			// sentence whole.
			const whole = "Die Zeitgenossen des Wegs sind heute da."
			h.Seeds().SeedStudySentenceChange(t, owner, bookID, source.SentenceOrdinal, whole)
			moved, err := corrections.StudyOccurrenceSentence(owner, source)
			require.NoError(t, err)
			assert.Equal(t, whole, moved.Text)
			assert.NotEqual(t, source.AnalysisRunID, moved.Occurrence.AnalysisRunID, "the sentence is the one in the new run")
			assert.Equal(t, source.UnitID, moved.Occurrence.UnitID, "the locator still names the same token")
			assert.Equal(t, source.StartOffset, moved.Occurrence.StartOffset)
			assert.Equal(t, source.EndOffset, moved.Occurrence.EndOffset)

			missing := source
			missing.StartOffset, missing.EndOffset = 999, 1000
			_, err = corrections.StudyOccurrenceSentence(owner, missing)
			require.ErrorIs(t, err, domain.ErrNotFound, "a token the current analysis does not hold is not found")
			_, err = corrections.StudyOccurrenceSentence(h.Seeds().OtherOwner(), source)
			require.ErrorIs(t, err, domain.ErrNotFound, "occurrences belong to their learner")
		}},
		{Name: "a refresh replaces a word's material after an Analysis update and keeps its schedule", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.Len(t, occurrences, 2)
			held, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)

			id, created, err := material.ReserveStudyMaterial(owner, weg)
			require.NoError(t, err)
			require.True(t, created)
			content := studyReadyContent()
			content.BookID, content.AnalysisRunID, content.CorpusID = occurrences[0].BookID, occurrences[0].AnalysisRunID, occurrences[0].CorpusID
			content.SentenceOrdinal, content.TokenOrdinal, content.Sentence, content.Gloss = occurrences[0].SentenceOrdinal, occurrences[0].TokenOrdinal, held.Text, "a way"
			require.NoError(t, material.RecordStudyMaterialReady(owner, id, content))

			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)
			kept := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 2, Lapses: 1, LastReview: now}
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: listed[0].ID, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: kept}))
			word := listed[0]
			require.True(t, word.CorrectedAt.IsZero())

			// An Analysis update changes the sentence holding the same token.
			const whole = "Die Zeitgenossen des Wegs sind heute da."
			h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, whole)
			moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)
			require.Equal(t, whole, moved.Text)

			refresh, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			require.True(t, created, "a refresh is reserved from the pinned occurrence")
			again, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			assert.False(t, created, "at most one refresh per material")
			assert.Empty(t, again)

			refreshes, err := corrections.ListStudyRefreshes(owner, Language)
			require.NoError(t, err)
			require.Len(t, refreshes, 1)
			assert.Equal(t, refresh, refreshes[0].ID)
			assert.Equal(t, id, refreshes[0].MaterialID)
			assert.Equal(t, domain.StudyMaterialPending, refreshes[0].State)

			// Until the refresh is ready the earlier material stays in use and is
			// the only current material counted.
			current, err := material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			require.Len(t, current, 1)
			assert.Equal(t, id, current[0].ID)
			counts, err := material.CountStudyMaterial(owner, Language)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialCounts{Ready: 1}, counts, "a refresh is not a word being prepared")

			refreshContent := studyReadyContent()
			refreshContent.BookID, refreshContent.AnalysisRunID, refreshContent.CorpusID = moved.Occurrence.BookID, moved.Occurrence.AnalysisRunID, moved.Occurrence.CorpusID
			refreshContent.SentenceOrdinal, refreshContent.TokenOrdinal, refreshContent.Sentence = moved.Occurrence.SentenceOrdinal, moved.Occurrence.TokenOrdinal, whole
			refreshContent.Gloss = "the whole way"
			refreshContent.Cited = domain.StudyCitations{SenseIDs: []string{"s1"}, EntryIDs: []string{"e1"}, DictionaryPin: "pin-1"}
			require.NoError(t, material.RecordStudyMaterialReady(owner, refresh, refreshContent))
			require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now.Add(time.Hour)))

			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			refreshed := listed[0]
			assert.Equal(t, refresh, refreshed.MaterialID, "the word moves onto the refresh")
			assert.Equal(t, "the whole way", refreshed.LearnedMeaning, "the new Gloss is the Learned meaning")
			assert.Equal(t, refreshContent.Cited, refreshed.LearnedCitations, "with its cited senses, entries and pin")
			assert.False(t, refreshed.Reintroducing)
			assert.True(t, now.Add(time.Hour).Equal(refreshed.MeaningRefreshedAt), "a changed Gloss notes when the meaning changed, got %v", refreshed.MeaningRefreshedAt)
			assert.True(t, refreshed.MeaningChanged(), "the note shows on the next card")
			assert.False(t, refreshed.Corrected(), "a refresh is not a correction")
			assert.True(t, refreshed.CorrectedAt.IsZero(), "the correction time is untouched")
			assert.Equal(t, word.IntroducedAt, refreshed.IntroducedAt)
			assert.True(t, kept.Due.Equal(refreshed.Memory.Due), "the FSRS state is kept")
			assert.Equal(t, kept.State, refreshed.Memory.State)
			assert.InDelta(t, kept.Stability, refreshed.Memory.Stability, 1e-9)
			assert.InDelta(t, kept.Difficulty, refreshed.Memory.Difficulty, 1e-9)
			assert.Equal(t, kept.Reps, refreshed.Memory.Reps)
			assert.Equal(t, kept.Lapses, refreshed.Memory.Lapses)

			current, err = material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			require.Len(t, current, 1)
			assert.Equal(t, refresh, current[0].ID, "the refresh is the word's one current material")
			assert.Empty(t, current[0].RefreshOfID, "a completed refresh is ordinary material again")
			refreshes, err = corrections.ListStudyRefreshes(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, refreshes, "nothing is left in flight")

			// Another Analysis update refreshes the sentence again, but the Gloss
			// stays the Learned meaning: no meaning note is due.
			const wholeAgain = "Die Zeitgenossen des Wegs sind heute wieder da."
			h.Seeds().SeedStudySentenceChange(t, owner, bookID, moved.Occurrence.SentenceOrdinal, wholeAgain)
			movedAgain, err := corrections.StudyOccurrenceSentence(owner, moved.Occurrence)
			require.NoError(t, err)
			second, created, err := corrections.ReserveStudyRefresh(owner, weg, refresh, movedAgain.Occurrence)
			require.NoError(t, err)
			require.True(t, created)
			secondContent := studyReadyContent()
			secondContent.BookID, secondContent.AnalysisRunID, secondContent.CorpusID = movedAgain.Occurrence.BookID, movedAgain.Occurrence.AnalysisRunID, movedAgain.Occurrence.CorpusID
			secondContent.SentenceOrdinal, secondContent.TokenOrdinal, secondContent.Sentence = movedAgain.Occurrence.SentenceOrdinal, movedAgain.Occurrence.TokenOrdinal, wholeAgain
			secondContent.Gloss = "the whole way"
			require.NoError(t, material.RecordStudyMaterialReady(owner, second, secondContent))
			require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now.Add(2*time.Hour)))
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, second, listed[0].MaterialID)
			assert.True(t, now.Add(time.Hour).Equal(listed[0].MeaningRefreshedAt), "an unchanged meaning leaves the note time alone, got %v", listed[0].MeaningRefreshedAt)

			// An Unsuitable-context report saves the meaning-refresh time and Undo
			// restores it with the word's other progress fields.
			report, err := h.StudyReports().CreateStudyReport(owner, reportRecord(listed[0], domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			assert.True(t, listed[0].MeaningRefreshedAt.Equal(report.PreviousMeaningRefreshedAt), "the report saves the meaning-refresh time")
			require.NoError(t, h.StudyReports().UndoStudyReport(owner, report.ID, now.Add(3*time.Hour)))
			restored, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, restored, 1)
			assert.True(t, listed[0].MeaningRefreshedAt.Equal(restored[0].MeaningRefreshedAt), "Undo restores the meaning-refresh time")
			assert.Equal(t, second, restored[0].MaterialID, "and the material it had")
		}},
		{Name: "a failed refresh leaves the earlier material current and can be discarded", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)

			h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, "Die Zeitgenossen des Wegs sind heute da.")
			moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)
			refresh, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			require.True(t, created)
			require.NoError(t, corrections.SetStudyMaterialEvidence(owner, refresh, "fingerprint-1"))
			require.NoError(t, material.RecordStudyMaterialUnpreparable(owner, refresh, domain.StudyOmissionMeaning))
			require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now.Add(time.Hour)))

			current, err := material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			require.Len(t, current, 1)
			assert.Equal(t, id, current[0].ID, "a failed refresh leaves the earlier card current")
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, id, listed[0].MaterialID)
			assert.False(t, listed[0].Reintroducing, "a failed refresh never holds the word")

			refreshes, err := corrections.ListStudyRefreshes(owner, Language)
			require.NoError(t, err)
			require.Len(t, refreshes, 1)
			assert.Equal(t, domain.StudyMaterialUnpreparable, refreshes[0].State)
			assert.Equal(t, "fingerprint-1", refreshes[0].EvidenceFingerprint)
			require.NoError(t, corrections.DeleteStudyRefresh(owner, refresh))
			refreshes, err = corrections.ListStudyRefreshes(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, refreshes, "a failed refresh is discarded so different evidence may start another")
			_, created, err = corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			assert.True(t, created)
		}},
		{Name: "an Unsuitable-context report discards a refresh already preparing its sentence", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections, reports := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections(), h.StudyReports()
			bookID := seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			word := listed[0]

			h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, "Die Zeitgenossen des Wegs sind heute da.")
			moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)
			_, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			require.True(t, created)

			_, err = reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			refreshes, err := corrections.ListStudyRefreshes(owner, Language)
			require.NoError(t, err)
			assert.Empty(t, refreshes, "the reported sentence is discarded, refresh included")

			require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now.Add(time.Hour)))
			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.Equal(t, id, listed[0].MaterialID)
			assert.True(t, listed[0].Reintroducing, "the word waits for material from another context")
		}},
		{Name: "a held word starts no refresh until its hold ends", Run: func(t *testing.T, h Harness) {
			// Planning decides a refresh from an earlier read of Study progress,
			// so the reservation itself refuses a word held since (issue #3390).
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			weg := studyNoun("weg")
			occurrences, err := corrections.ListStudyOccurrences(owner, weg)
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			id := studyCorrectionMaterial(t, material, owner, weg, occurrences[0])
			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: weg, MaterialID: id}})
			require.NoError(t, err)
			currentWord := func() domain.StudyProgress {
				t.Helper()
				listed, err := progressStore.ListStudyProgress(owner, Language)
				require.NoError(t, err)
				require.Len(t, listed, 1)
				return listed[0]
			}
			after := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 1, LastReview: now}
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: currentWord().ID, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: after}))
			h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, "Die Zeitgenossen des Wegs sind heute da.")
			moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)
			requireNoRefresh := func(because string) {
				t.Helper()
				refresh, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
				require.NoError(t, err)
				assert.False(t, created, because)
				assert.Empty(t, refresh)
				refreshes, err := corrections.ListStudyRefreshes(owner, Language)
				require.NoError(t, err)
				assert.Empty(t, refreshes, because)
			}

			report, err := h.StudyReports().CreateStudyReport(owner, reportRecord(currentWord(), domain.StudyReportWrongWord, ""))
			require.NoError(t, err)
			requireNoRefresh("an open Wrong-word report holds the word")
			require.NoError(t, h.StudyReports().DismissStudyReport(owner, report.ID, now.Add(time.Hour)))

			discard, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(currentWord()))
			require.NoError(t, err)
			requireNoRefresh("a discard holds the word")
			require.NoError(t, h.StudyDiscards().RestoreStudyDiscard(owner, discard.ID, now.Add(2*time.Hour)))

			refresh, created, err := corrections.ReserveStudyRefresh(owner, weg, id, moved.Occurrence)
			require.NoError(t, err)
			assert.True(t, created, "once the hold ends the word is refreshed as usual")
			assert.NotEmpty(t, refresh)
		}},
		{Name: "a refresh replaces an Idiom's material from the same matched tokens and keeps its schedule", Run: func(t *testing.T, h Harness) {
			owner, material, progressStore, corrections := h.Seeds().Owner(), h.Study(), h.StudyProgress(), h.StudyCorrections()
			bookID := seedReviewBook(t, h)
			// Any current occurrence can pin the Idiom's refresh: the store does
			// not re-match its words, the preparation job does.
			occurrences, err := corrections.ListStudyOccurrences(owner, studyNoun("weg"))
			require.NoError(t, err)
			require.NotEmpty(t, occurrences)
			held, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)

			idiom := domain.IdiomItem(Language, "mit dem haus")
			id, created, err := material.ReserveStudyMaterial(owner, idiom)
			require.NoError(t, err)
			require.True(t, created)
			content := studyReadyContent()
			content.BookID, content.AnalysisRunID, content.CorpusID = occurrences[0].BookID, occurrences[0].AnalysisRunID, occurrences[0].CorpusID
			content.SentenceOrdinal, content.TokenOrdinal, content.Sentence = occurrences[0].SentenceOrdinal, occurrences[0].TokenOrdinal, held.Text
			content.TargetWord, content.Gloss = "mit dem haus", "at home"
			content.MatchedTokenOrdinals = []int{3, 4, 5}
			require.NoError(t, material.RecordStudyMaterialReady(owner, id, content))

			now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
			_, err = progressStore.TakeStudyBatch(owner, Language, "2026-11-25", now, 1, []domain.StudyBatchItem{{StudyItem: idiom, MaterialID: id}})
			require.NoError(t, err)
			kept := domain.StudyMemory{State: domain.StudyStateReview, Due: now.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 2, Lapses: 1, LastReview: now}
			listed, err := progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			require.NoError(t, progressStore.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: listed[0].ID, Grade: domain.StudyGradeGotIt, ReviewedAt: now, StudyDay: "2026-11-25", After: kept}))
			introduced := listed[0]
			require.True(t, introduced.IsIdiom())
			require.True(t, introduced.CorrectedAt.IsZero())

			const whole = "Gestern war Anna nicht mit dem haus da."
			h.Seeds().SeedStudySentenceChange(t, owner, bookID, occurrences[0].SentenceOrdinal, whole)
			moved, err := corrections.StudyOccurrenceSentence(owner, occurrences[0])
			require.NoError(t, err)
			require.Equal(t, whole, moved.Text)

			refresh, created, err := corrections.ReserveStudyRefresh(owner, idiom, id, moved.Occurrence)
			require.NoError(t, err)
			require.True(t, created)
			_, created, err = corrections.ReserveStudyRefresh(owner, idiom, id, moved.Occurrence)
			require.NoError(t, err)
			assert.False(t, created, "at most one refresh per material")

			// The earlier Idiom card stays in use until the refresh is ready.
			current, err := material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			require.Len(t, current, 1)
			assert.Equal(t, id, current[0].ID)

			refreshContent := studyReadyContent()
			refreshContent.BookID, refreshContent.AnalysisRunID, refreshContent.CorpusID = moved.Occurrence.BookID, moved.Occurrence.AnalysisRunID, moved.Occurrence.CorpusID
			refreshContent.SentenceOrdinal, refreshContent.TokenOrdinal, refreshContent.Sentence = moved.Occurrence.SentenceOrdinal, moved.Occurrence.TokenOrdinal, whole
			refreshContent.TargetWord, refreshContent.Gloss = "mit dem haus", "at home, now whole"
			refreshContent.MatchedTokenOrdinals = []int{3, 4, 5}
			refreshContent.Cited = domain.StudyCitations{SenseIDs: []string{"s1"}, EntryIDs: []string{"e1"}, DictionaryPin: "pin-1"}
			require.NoError(t, material.RecordStudyMaterialReady(owner, refresh, refreshContent))
			require.NoError(t, corrections.CompleteStudyRefreshes(owner, Language, now.Add(time.Hour)))

			listed, err = progressStore.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			refreshed := listed[0]
			assert.Equal(t, refresh, refreshed.MaterialID, "the Idiom moves onto its refresh")
			assert.Equal(t, refreshContent.Gloss, refreshed.LearnedMeaning, "the new Gloss is the Learned meaning")
			assert.Equal(t, refreshContent.Cited, refreshed.LearnedCitations, "with its cited senses, entries and pin")
			assert.True(t, now.Add(time.Hour).Equal(refreshed.MeaningRefreshedAt), "a changed Gloss notes when the meaning changed, got %v", refreshed.MeaningRefreshedAt)
			assert.True(t, refreshed.MeaningChanged(), "the note shows on the next card")
			assert.False(t, refreshed.Reintroducing)
			assert.False(t, refreshed.Corrected(), "a refresh is not a correction")
			assert.True(t, refreshed.CorrectedAt.IsZero())
			assert.Equal(t, introduced.IntroducedAt, refreshed.IntroducedAt)
			assert.True(t, kept.Due.Equal(refreshed.Memory.Due), "the FSRS state is kept")
			assert.InDelta(t, kept.Stability, refreshed.Memory.Stability, 1e-9)

			current, err = material.ListCurrentStudyMaterial(owner, Language)
			require.NoError(t, err)
			require.Len(t, current, 1)
			assert.Equal(t, refresh, current[0].ID, "the refresh is the Idiom's one current material")
			assert.True(t, current[0].IsIdiom())
			assert.Equal(t, []int{3, 4, 5}, current[0].MatchedTokenOrdinals, "the same matched words name the new sentence")
			assert.Empty(t, current[0].RefreshOfID, "a completed refresh is ordinary material again")
		}},
		{Name: "a no-dictionary-entry omission records its pin and is reopened only by a different pin", Run: func(t *testing.T, h Harness) {
			owner := h.Seeds().Owner()
			material, corrections := h.Study(), h.StudyCorrections()
			weg := studyNoun("weg")
			id, created, err := material.ReserveStudyMaterial(owner, weg)
			require.NoError(t, err)
			require.True(t, created)
			require.ErrorIs(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, id, "pin-2"), domain.ErrNotFound, "a pending record is not reopened")
			require.NoError(t, corrections.SetStudyMaterialEvidence(owner, id, "fingerprint-1"))
			require.NoError(t, corrections.RecordStudyMaterialNoDictionaryEntry(owner, id, "pin-1"))
			require.ErrorIs(t, corrections.RecordStudyMaterialNoDictionaryEntry(owner, id, "pin-1"), domain.ErrNotFound, "a settled record is not rewritten")
			skipped, err := material.GetStudyMaterial(owner, id)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyMaterialUnpreparable, skipped.State)
			assert.Equal(t, domain.StudyOmissionNoDictionaryEntry, skipped.OmissionReason)
			assert.Equal(t, "pin-1", skipped.OmissionDictionaryPin)

			require.ErrorIs(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, id, "pin-1"), domain.ErrNotFound, "the same pin is not retried")
			require.ErrorIs(t, corrections.ReopenStudyMaterialNoDictionaryEntry(h.Seeds().OtherOwner(), id, "pin-2"), domain.ErrNotFound)
			require.NoError(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, id, "pin-2"))
			reopened, err := material.GetStudyMaterial(owner, id)
			require.NoError(t, err)
			assert.Equal(t, id, reopened.ID, "the same record is prepared again")
			assert.Equal(t, domain.StudyMaterialPending, reopened.State)
			assert.Empty(t, reopened.OmissionReason)
			assert.Empty(t, reopened.OmissionDictionaryPin)
			assert.Empty(t, reopened.EvidenceFingerprint)

			other, created, err := material.ReserveStudyMaterial(owner, studyNoun("pfad"))
			require.NoError(t, err)
			require.True(t, created)
			require.NoError(t, material.RecordStudyMaterialUnpreparable(owner, other, domain.StudyOmissionMeaning))
			require.ErrorIs(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, other, "pin-2"), domain.ErrNotFound, "a meaning omission is never reopened")
			require.ErrorIs(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, "missing", "pin-2"), domain.ErrNotFound)
			require.ErrorIs(t, corrections.RecordStudyMaterialNoDictionaryEntry(owner, "missing", "pin-2"), domain.ErrNotFound)
		}},
	}
}

// studyCorrectionMaterial prepares a word's material from one occurrence.
func studyCorrectionMaterial(t *testing.T, store StudyStore, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) string {
	t.Helper()
	id, created, err := store.ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = source.BookID, source.AnalysisRunID, source.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal, content.Gloss = source.SentenceOrdinal, source.TokenOrdinal, "a way"
	require.NoError(t, store.RecordStudyMaterialReady(owner, id, content))
	return id
}
