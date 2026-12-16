package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// StudyReportStore is the Study report surface under test (ADR 0135). A report
// is of the word's current Study material; the store copies the reported
// occurrence, sentence, Gloss and translation from it. An open Wrong-word
// report holds the word (domain.StudyProgress.Held); an open
// Unsuitable-context report retires its occurrence.
//
// CreateStudyReport takes the word's lock as a grade does: a card answered
// since it was shown is domain.ErrStudyStale, and reporting the same material
// twice while a report is open returns that report. EndStudyReport ends a
// report because its occurrence was repaired or is gone; a repaired Wrong-word
// report releases its word, due at the start of the next Study day. DismissStudyReport
// ends a Wrong-word report without a repair and moves the word's due time later
// by the time it was held. UndoStudyReport ends an Unsuitable-context report
// and restores the word's material; it is domain.ErrStudyStale once another
// Study action followed the report. A report that is missing, foreign or ended
// is domain.ErrNotFound.
type StudyReportStore interface {
	CreateStudyReport(owner string, record domain.StudyReportRecord) (domain.StudyReport, error)
	GetStudyReport(owner, id string) (domain.StudyReport, error)
	GetOpenStudyReport(owner, language, progressID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	GetOpenStudyReportOfMaterial(owner, materialID string, kind domain.StudyReportKind) (domain.StudyReport, error)
	ListOpenStudyReports(owner, language string, kind domain.StudyReportKind) ([]domain.StudyReport, error)
	ListOpenWrongWordReportsForBook(owner, bookID string) ([]domain.StudyReport, error)
	StudyReportEndingStore
	StudyReportEvidenceStore
}

// StudyReportEndingStore is how a report ends: repaired, dismissed, undone or
// retired once the learner moved on (ADR 0135).
type StudyReportEndingStore interface {
	EndStudyReport(owner, id string, reason domain.StudyReportEnd, now time.Time) error
	DismissStudyReport(owner, id string, now time.Time) error
	UndoStudyReport(owner, id string, now time.Time) error
	RetireClosedStudyReports(owner, language string, now time.Time) error
}

// StudyReportEvidenceStore is what Study reports leave on the word's evidence
// and what current evidence says of a reported occurrence: the occurrences open
// Unsuitable-context reports retired, read when material and Review contexts
// are chosen, and the state reconciliation ends a report by.
type StudyReportEvidenceStore interface {
	ListRetiredStudyOccurrences(owner, progressID string) ([]domain.StudyOccurrenceRef, error)
	ListRetiredStudyOccurrencesOfWord(owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	// ListRetiredStudyMaterialIDs returns the given materials whose sentence a
	// non-undone Unsuitable-context report retired for the word's identity.
	ListRetiredStudyMaterialIDs(owner string, materialIDs []string) (map[string]bool, error)
	// StudyOccurrenceState says whether a reported occurrence is still in the
	// current analysis of its Book, and whether the learner excluded or
	// corrected it.
	StudyOccurrenceState(owner, language string, source domain.StudyOccurrenceRef) (domain.StudyOccurrenceState, error)
}

var studyReportDay = time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)

func reportRecord(word domain.StudyProgress, kind domain.StudyReportKind, note string) domain.StudyReportRecord {
	return domain.StudyReportRecord{ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, Kind: kind, Note: note, CreatedAt: studyReportDay.Add(time.Hour)}
}

// requireSameMemory checks that a word's scheduling state is as it was.
func requireSameMemory(t *testing.T, want, got domain.StudyMemory) {
	t.Helper()
	assert.True(t, want.Due.Equal(got.Due), "due %v, want %v", got.Due, want.Due)
	assert.True(t, want.LastReview.Equal(got.LastReview), "last review %v, want %v", got.LastReview, want.LastReview)
	want.Due, got.Due, want.LastReview, got.LastReview = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	assert.Equal(t, want, got)
}

// gradedStudyWord introduces a word and grades it once, so it has a review log.
func gradedStudyWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	word := introducedStudyWord(t, h, owner, identity)
	after := domain.StudyMemory{State: domain.StudyStateReview, Due: studyReportDay.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 1, LastReview: studyReportDay}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: word.ID, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after}))
	word.Memory = after
	return word
}

func studyReportScenarios() []Scenario {
	return []Scenario{
		{Name: "a Wrong-word report copies the occurrence, holds the word and grades nothing", Run: func(t *testing.T, h Harness) {
			owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			due := word.Memory.Due.Add(24 * time.Hour)

			report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "  kam … umhin  "))
			require.NoError(t, err)
			assert.NotEmpty(t, report.ID)
			assert.Equal(t, word.StudyItem, report.StudyItem)
			assert.Equal(t, word.ID, report.ProgressID)
			assert.Equal(t, word.MaterialID, report.MaterialID)
			assert.Equal(t, domain.StudyReportWrongWord, report.Kind)
			assert.Equal(t, "kam … umhin", report.Note, "the note is trimmed")
			assert.True(t, report.Open())
			assert.Equal(t, "Das Haus steht am Ende der Strasse.", report.Sentence)
			assert.Equal(t, "a building", report.Gloss)
			assert.Equal(t, "The house is at the end of the street.", report.SentenceTranslation)
			material, err := h.Study().GetStudyMaterial(owner, word.MaterialID)
			require.NoError(t, err)
			assert.Equal(t, material.Source(), report.Source, "the occurrence is copied from the material")

			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1)
			assert.True(t, listed[0].Held)
			requireSameMemory(t, word.Memory, listed[0].Memory)
			logs, err := progress.ListStudyReviewLog(owner, word.ID)
			require.NoError(t, err)
			assert.Len(t, logs, 1, "the report writes no review-log row")
			_, err = progress.NextStudyCard(owner, Language, due)
			require.ErrorIs(t, err, domain.ErrNotFound, "a held word is not due")
			assert.False(t, domain.StudyCardIsDue(listed[0], due))
			assert.Zero(t, domain.StudyFinishLine(listed, due).Remaining)
		}},
		{Name: "a Wrong-word report of a word with no graded review leaves it with no Study progress", Run: func(t *testing.T, h Harness) {
			owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
			word := introducedStudyWord(t, h, owner, studyNoun("haus"))
			graded := gradedStudyWord(t, h, owner, studyNoun("baum"))

			report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "wrong"))
			require.NoError(t, err)
			assert.True(t, report.Held())
			assert.Equal(t, word.MaterialID, report.MaterialID)

			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			require.Len(t, listed, 1, "the unreviewed word is no longer in study")
			assert.Equal(t, graded.ID, listed[0].ID)
			stored, err := reports.GetStudyReport(owner, report.ID)
			require.NoError(t, err)
			assert.True(t, stored.Open())
			assert.Equal(t, word.StudyItem, stored.StudyItem, "the report still names the word")
			open, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Equal(t, []domain.StudyItem{word.StudyItem}, domain.StudyHeldIdentities(open))
			material, err := h.Study().GetStudyMaterial(owner, word.MaterialID)
			require.NoError(t, err)
			assert.Equal(t, report.Source, material.Source(), "the material the report names survives")

			again, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "again"))
			require.NoError(t, err)
			assert.Equal(t, report.ID, again.ID, "a repeat after the unreviewed progress left returns the open report")

			require.NoError(t, reports.DismissStudyReport(owner, report.ID, studyReportDay.Add(2*time.Hour)))
			open, err = reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, open, "dismissing the report releases the word to the stream")
		}},
		{Name: "reporting the same material twice while a report is open yields one report", Run: func(t *testing.T, h Harness) {
			owner, reports := h.Seeds().Owner(), h.StudyReports()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			first, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "first"))
			require.NoError(t, err)
			again, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "second"))
			require.NoError(t, err)
			assert.Equal(t, first.ID, again.ID)
			assert.Equal(t, "first", again.Note, "the first note stands")
			listed, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Len(t, listed, 1)

			require.NoError(t, reports.EndStudyReport(owner, first.ID, domain.StudyReportEndCorrected, studyReportDay.Add(2*time.Hour)))
			next, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, "third"))
			require.NoError(t, err)
			assert.NotEqual(t, first.ID, next.ID, "an ended report is not repeated")
		}},
		{Name: "a report is refused for a card answered since, a withdrawn word and a word that is not the learner's", Run: func(t *testing.T, h Harness) {
			owner, reports := h.Seeds().Owner(), h.StudyReports()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			stale := reportRecord(word, domain.StudyReportWrongWord, "")
			stale.ExpectedReps = 0
			_, err := reports.CreateStudyReport(owner, stale)
			require.ErrorIs(t, err, domain.ErrStudyStale, "the card was graded after it was shown")
			_, err = reports.CreateStudyReport(h.Seeds().OtherOwner(), reportRecord(word, domain.StudyReportWrongWord, ""))
			require.ErrorIs(t, err, domain.ErrNotFound)
			_, err = reports.CreateStudyReport(owner, domain.StudyReportRecord{ProgressID: "not-a-uuid", Kind: domain.StudyReportWrongWord})
			require.ErrorIs(t, err, domain.ErrNotFound)
			_, err = reports.CreateStudyReport(owner, domain.StudyReportRecord{ProgressID: word.ID, Kind: "other", ExpectedReps: 1})
			require.Error(t, err)
			long := make([]rune, domain.StudyReportNoteMax+1)
			for i := range long {
				long[i] = 'x'
			}
			_, err = reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, string(long)))
			require.Error(t, err, "a note has a bound")
			badCue := reportRecord(word, domain.StudyReportWrongWord, "")
			badCue.ExpectedProductionReps = new(int64)
			_, err = reports.CreateStudyReport(owner, badCue)
			require.ErrorIs(t, err, domain.ErrStudyStale, "an incomplete Production cue is stale")

			require.NoError(t, h.StudyCorrections().SetStudyWordWithdrawn(owner, word.ID, true, studyReportDay))
			_, err = reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, ""))
			require.ErrorIs(t, err, domain.ErrStudyStale, "a withdrawn word has no card")
		}},
		{Name: "open reports are listed for their learner, language, kind and Book", Run: func(t *testing.T, h Harness) {
			owner, reports := h.Seeds().Owner(), h.StudyReports()
			haus := gradedStudyWord(t, h, owner, studyNoun("haus"))
			hund := gradedStudyWord(t, h, owner, studyNoun("hund"))
			first, err := reports.CreateStudyReport(owner, reportRecord(haus, domain.StudyReportWrongWord, "a"))
			require.NoError(t, err)
			later := reportRecord(hund, domain.StudyReportWrongWord, "b")
			later.CreatedAt = later.CreatedAt.Add(time.Minute)
			second, err := reports.CreateStudyReport(owner, later)
			require.NoError(t, err)

			listed, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			require.Len(t, listed, 2)
			assert.Equal(t, []string{first.ID, second.ID}, []string{listed[0].ID, listed[1].ID}, "oldest first")
			other, err := reports.ListOpenStudyReports(h.Seeds().OtherOwner(), Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, other, "reports belong to their learner")
			elsewhere, err := reports.ListOpenStudyReports(owner, "it", domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, elsewhere, "and their study language")
			unsuitable, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportUnsuitableContext)
			require.NoError(t, err)
			assert.Empty(t, unsuitable)
			byBook, err := reports.ListOpenWrongWordReportsForBook(owner, first.Source.BookID)
			require.NoError(t, err)
			require.Len(t, byBook, 1)
			assert.Equal(t, first.ID, byBook[0].ID)
			foreign, err := reports.ListOpenWrongWordReportsForBook(h.Seeds().OtherOwner(), first.Source.BookID)
			require.NoError(t, err)
			assert.Empty(t, foreign)
			open, err := reports.GetOpenStudyReport(owner, Language, haus.ID, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Equal(t, first.ID, open.ID)
			_, err = reports.GetOpenStudyReport(owner, Language, haus.ID, domain.StudyReportUnsuitableContext)
			require.ErrorIs(t, err, domain.ErrNotFound)
			_, err = reports.GetStudyReport(h.Seeds().OtherOwner(), first.ID)
			require.ErrorIs(t, err, domain.ErrNotFound)
		}},
		{Name: "ending a report releases the word and records why", Run: func(t *testing.T, h Harness) {
			owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, ""))
			require.NoError(t, err)

			require.Error(t, reports.EndStudyReport(owner, report.ID, domain.StudyReportEndDismissed, studyReportDay), "dismissing has its own operation")
			require.ErrorIs(t, reports.EndStudyReport(h.Seeds().OtherOwner(), report.ID, domain.StudyReportEndCorrected, studyReportDay), domain.ErrNotFound)
			ended := studyReportDay.Add(3 * time.Hour)
			require.NoError(t, reports.EndStudyReport(owner, report.ID, domain.StudyReportEndExcluded, ended))
			require.ErrorIs(t, reports.EndStudyReport(owner, report.ID, domain.StudyReportEndCorrected, ended), domain.ErrNotFound, "a report ends once")

			got, err := reports.GetStudyReport(owner, report.ID)
			require.NoError(t, err)
			assert.False(t, got.Open())
			assert.Equal(t, domain.StudyReportEndExcluded, got.EndReason)
			assert.True(t, ended.Equal(got.EndedAt))
			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.False(t, listed[0].Held, "the word is no longer held")
			assert.True(t, domain.NextStudyDayStart(ended).Equal(listed[0].Memory.Due), "a repaired word is due at the start of the next Study day, due %v", listed[0].Memory.Due)
			want := word.Memory
			want.Due = listed[0].Memory.Due
			requireSameMemory(t, want, listed[0].Memory)
			open, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
			require.NoError(t, err)
			assert.Empty(t, open)
		}},
		{Name: "a reported occurrence is present until it is gone, and says whether the learner excluded or corrected it", Run: func(t *testing.T, h Harness) {
			owner, reports := h.Seeds().Owner(), h.StudyReports()
			bookID := seedReviewBook(t, h)
			all, err := h.StudyCorrections().ListStudyOccurrences(owner, studyNoun("weg"))
			require.NoError(t, err)
			require.Len(t, all, 2)

			state, err := reports.StudyOccurrenceState(owner, Language, all[0])
			require.NoError(t, err)
			assert.Equal(t, domain.StudyOccurrenceState{Present: true}, state)
			assert.Equal(t, domain.StudyReportEndAnalysisUpdate, state.EndReason())
			missing := all[0]
			missing.AnalysisRunID, missing.SentenceOrdinal, missing.TokenOrdinal, missing.UnitID, missing.StartOffset, missing.EndOffset = all[0].AnalysisRunID, 98, 97, "", 0, 0
			gone, err := reports.StudyOccurrenceState(owner, Language, missing)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyReportEndOccurrenceGone, gone.EndReason())
			foreign, err := reports.StudyOccurrenceState(h.Seeds().OtherOwner(), Language, all[0])
			require.NoError(t, err)
			assert.False(t, foreign.Present, "occurrences belong to their learner")

			corrected := reviewProposal(h, bookID, "correct", "pfad", reviewOccurrence(t, h, bookID, 0))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
			state, err = reports.StudyOccurrenceState(owner, Language, all[0])
			require.NoError(t, err)
			assert.Equal(t, domain.StudyReportEndCorrected, state.EndReason())
			excluded := reviewProposal(h, bookID, "exclude", "", reviewOccurrence(t, h, bookID, 1))
			require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
			state, err = reports.StudyOccurrenceState(owner, Language, all[1])
			require.NoError(t, err)
			assert.Equal(t, domain.StudyReportEndExcluded, state.EndReason())
		}},
		{Name: "dismissing a Wrong-word report moves the word's due time later by the time it was held", Run: func(t *testing.T, h Harness) {
			owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, ""))
			require.NoError(t, err)
			held := 50 * time.Hour

			require.ErrorIs(t, reports.DismissStudyReport(h.Seeds().OtherOwner(), report.ID, report.CreatedAt.Add(held)), domain.ErrNotFound)
			require.NoError(t, reports.DismissStudyReport(owner, report.ID, report.CreatedAt.Add(held)))
			require.ErrorIs(t, reports.DismissStudyReport(owner, report.ID, report.CreatedAt.Add(held)), domain.ErrNotFound, "a report is dismissed once")
			got, err := reports.GetStudyReport(owner, report.ID)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyReportEndDismissed, got.EndReason)
			listed, err := progress.ListStudyProgress(owner, Language)
			require.NoError(t, err)
			assert.False(t, listed[0].Held)
			assert.True(t, word.Memory.Due.Add(held).Equal(listed[0].Memory.Due), "due moved by %v, got %v", held, listed[0].Memory.Due)
			assert.Equal(t, word.Memory.Reps, listed[0].Memory.Reps, "nothing else changed")
			logs, err := progress.ListStudyReviewLog(owner, word.ID)
			require.NoError(t, err)
			assert.Len(t, logs, 1, "dismissing writes no review-log row")
		}},
		{Name: "an Unsuitable-context report retires its occurrence without holding the word, and Undo restores the material", Run: unsuitableContextScenario},
		{Name: "a source-evidence word's citations travel with its Learned meaning: copied at introduction and re-anchoring, restored by Undo", Run: citedLearnedMeaningScenario},
		{Name: "an Unsuitable-context report re-introduces the word on the next Study day with its schedule untouched", Run: unsuitableReintroductionScenario},
		{Name: "a word whose every context was reported unsuitable is withdrawn with its own reason and returns", Run: unsuitableWithdrawalScenario},
		{Name: "a grade of material an Unsuitable-context report replaced is stale", Run: unsuitableStaleGradeScenario},
		{Name: "a held word cannot be graded, and showing an offer or another learner's action does not block Undo", Run: func(t *testing.T, h Harness) {
			owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			unsuitable, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			require.NoError(t, reports.UndoStudyReport(owner, unsuitable.ID, studyReportDay.Add(2*time.Hour)), "nothing followed the report")

			_, err = reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportWrongWord, ""))
			require.NoError(t, err)
			grade := domain.StudyGradeRecord{ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay.Add(3 * time.Hour), StudyDay: "2026-11-25", After: word.Memory}
			require.ErrorIs(t, progress.RecordStudyGrade(owner, grade), domain.ErrStudyStale, "a held word is not graded")
		}},
		{Name: "Undo is refused once another Study action followed the report", Run: func(t *testing.T, h Harness) {
			owner, reports := h.Seeds().Owner(), h.StudyReports()
			word := gradedStudyWord(t, h, owner, studyNoun("haus"))
			report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			other := gradedStudyWord(t, h, owner, studyNoun("hund"))
			require.ErrorIs(t, reports.UndoStudyReport(owner, report.ID, studyReportDay.Add(2*time.Hour)), domain.ErrStudyStale, "a review was graded since")
			got, err := reports.GetStudyReport(owner, report.ID)
			require.NoError(t, err)
			assert.True(t, got.Open(), "the report stands")

			second, err := reports.CreateStudyReport(owner, reportRecord(other, domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			require.NoError(t, reports.UndoStudyReport(owner, second.ID, studyReportDay.Add(2*time.Hour)), "nothing followed the latest report")
			third, err := reports.CreateStudyReport(owner, reportRecord(other, domain.StudyReportUnsuitableContext, ""))
			require.NoError(t, err)
			_, err = reports.CreateStudyReport(owner, reportRecord(introducedStudyWord(t, h, owner, studyNoun("katze")), domain.StudyReportWrongWord, "another report"))
			require.NoError(t, err)
			require.ErrorIs(t, reports.UndoStudyReport(owner, third.ID, studyReportDay.Add(2*time.Hour)), domain.ErrStudyStale, "another report followed")
			require.ErrorIs(t, reports.UndoStudyReport(h.Seeds().OtherOwner(), third.ID, studyReportDay), domain.ErrNotFound)
			require.ErrorIs(t, reports.UndoStudyReport(owner, second.ID, studyReportDay), domain.ErrNotFound, "an undone report is not undone again")
		}},
		{Name: "Undo is refused after a batch is taken or declined", Run: undoRefusedAfterActionScenario},
		{Name: "a report of replaced material is stale, and a repeat of a report returns it", Run: repeatedReportScenario},
		{Name: "a retired report keeps its sentence retired and can no longer be undone", Run: retiredReportScenario},
		{Name: "a report on an Idiom retires its own sentence apart from a word spelled like it", Run: idiomReportScenario},
		{Name: "a Production report validates its cue and changes the word", Run: productionReportCueScenario},
		{Name: "a Production report on a used Review context retires the context and Undo restores it", Run: productionReviewContextReportScenario},
		{Name: "a retiring report with no progress row retires its sentence by identity after the word is introduced", Run: retiredPrimerReportScenario},
		{Name: "a material-only Primer Wrong-word report holds the word and resolves repeats and conflicts by cue", Run: primerMaterialWrongWordScenario},
		{Name: "a material-only Primer Unsuitable-context report retires the material, Undo restores it and a later Primer action closes undo", Run: primerMaterialUnsuitableScenario},
		{Name: "a material-only Primer report accepts a superseded ready card material and refuses refresh, unready and wrong-kind materials", Run: primerMaterialSupersededScenario},
		{Name: "a Production report on a used Review context removes only Production plan entries and leaves the recognition review active", Run: productionReviewContextReportLeavesRecognitionScenario},
		{Name: "a later Production grade closes report, discard and retire Undo windows", Run: reportUndoRefusedAfterProductionGradeScenario},
		{Name: "Primer card actions close only a Primer report's Undo window", Run: primerActionsCloseOnlyPrimerReportUndoScenario},
	}
}

// primerReportRecord builds a material-only report record for the material.
func primerReportRecord(materialID string, kind domain.StudyReportKind, note string) domain.StudyReportRecord {
	return domain.StudyReportRecord{
		ProgressID: "", MaterialID: materialID, Kind: kind, Note: note, CreatedAt: studyReportDay.Add(time.Hour),
	}
}

// primerMaterialWrongWordScenario checks a Primer card's material-only
// Wrong-word report: it copies the material, holds the word by identity, writes
// no Study progress, repeats exactly and conflicts on another cue.
func primerMaterialWrongWordScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	identity := studyNoun("haus")
	materialID := readyStudyWord(t, h.Study(), owner, identity)
	material, err := h.Study().GetStudyMaterial(owner, materialID)
	require.NoError(t, err)

	badCue := primerReportRecord(materialID, domain.StudyReportWrongWord, "")
	badCue.ExpectedProductionReps = new(int64)
	badCue.PlanID, badCue.PlanItemID, badCue.PlanKind = uuid.NewString(), uuid.NewString(), domain.StudyDayPlanFirstProduction
	_, err = reports.CreateStudyReport(owner, badCue)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a material-only report carries no Production cue")

	record := primerReportRecord(materialID, domain.StudyReportWrongWord, "  wrong  ")
	report, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.NotEmpty(t, report.ID)
	assert.Empty(t, report.ProgressID, "a Primer report has no Study progress row")
	assert.Equal(t, identity, report.StudyItem)
	assert.Equal(t, materialID, report.MaterialID)
	assert.Equal(t, "wrong", report.Note, "the note is trimmed")
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Sentence, report.Sentence)
	assert.Equal(t, material.TargetWord, report.TargetWord)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.Equal(t, material.SentenceTranslation, report.SentenceTranslation)
	assert.Empty(t, report.PreviousMaterialID, "a Wrong-word report changes no material")
	assert.True(t, report.Held())

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed, "a material-only report writes no Study progress")
	open, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyItem{identity}, domain.StudyHeldIdentities(open))

	again, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "an exact repeat returns the open report")
	assert.Equal(t, "wrong", again.Note)

	// A second material for the same word is another cue: an open Wrong-word
	// report on the identity conflicts without writing, and the original exact
	// repeat still returns the open report.
	require.NoError(t, h.StudyCorrections().SupersedeStudyMaterial(owner, materialID))
	secondID := readyStudyWord(t, h.Study(), owner, identity)
	conflict := primerReportRecord(secondID, domain.StudyReportWrongWord, "second")
	_, err = reports.CreateStudyReport(owner, conflict)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a different cue conflicts with the open Wrong-word report")
	open, err = reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Len(t, open, 1)
	again, err = reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "the exact repeat still returns its report")

	_, err = reports.CreateStudyReport(h.Seeds().OtherOwner(), record)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = reports.CreateStudyReport(owner, primerReportRecord("not-a-uuid", domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = reports.CreateStudyReport(owner, primerReportRecord(uuid.NewString(), domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrNotFound)
	pending, created, err := h.Study().ReserveStudyMaterial(owner, studyNoun("katze"))
	require.NoError(t, err)
	require.True(t, created)
	_, err = reports.CreateStudyReport(owner, primerReportRecord(pending, domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrStudyStale, "a material that is not ready is stale")

	require.NoError(t, reports.DismissStudyReport(owner, report.ID, studyReportDay.Add(2*time.Hour)))
	open, err = reports.ListOpenStudyReports(owner, Language, domain.StudyReportWrongWord)
	require.NoError(t, err)
	assert.Empty(t, open, "Dismiss releases the held word")
	assert.Empty(t, domain.StudyHeldIdentities(open))
}

// primerMaterialUnsuitableScenario checks a Primer card's material-only
// Unsuitable-context report: it retires the material and its sentence, Undo
// makes the reported material current again, and a later Primer card action
// closes the Undo window.
func primerMaterialUnsuitableScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, materials := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study()
	identity := studyNoun("haus")
	materialID := readyStudyWord(t, materials, owner, identity)
	material, err := materials.GetStudyMaterial(owner, materialID)
	require.NoError(t, err)
	session, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay,
		[]domain.StudyBatchItem{{StudyItem: identity, MaterialID: materialID}})
	require.NoError(t, err)
	cards, err := progress.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)

	badContext := primerReportRecord(materialID, domain.StudyReportUnsuitableContext, "")
	badContext.ContextKind, badContext.ReviewContextID = domain.ReviewContextReview, uuid.NewString()
	_, err = reports.CreateStudyReport(owner, badContext)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a material-only report names no Review context")

	record := primerReportRecord(materialID, domain.StudyReportUnsuitableContext, "not this sentence")
	report, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Empty(t, report.ProgressID)
	assert.Equal(t, identity, report.StudyItem)
	assert.Equal(t, materialID, report.MaterialID)
	assert.Equal(t, material.Source(), report.Source)
	assert.Equal(t, material.Gloss, report.Gloss)
	assert.Empty(t, report.PreviousMaterialID)
	assert.False(t, report.Held())

	retired, err := reports.ListRetiredStudyOccurrencesOfWord(owner, identity)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired)
	retiredIDs, err := reports.ListRetiredStudyMaterialIDs(owner, []string{materialID})
	require.NoError(t, err)
	assert.True(t, retiredIDs[materialID], "the card's stored material is retired")
	otherIDs, err := reports.ListRetiredStudyMaterialIDs(owner, nil)
	require.NoError(t, err)
	assert.Empty(t, otherIDs)
	current, err := materials.ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, current, "the reported material is superseded, not current")
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, listed, "a material-only report writes no Study progress")
	assert.Equal(t, materialID, cards[0].MaterialID, "the card keeps its stored material for Undo")

	replacement, created, err := materials.ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	// The replacement is another material row at the same sentence occurrence:
	// the retired material read matches it by the sentence too.
	content := studyReadyContent()
	content.BookID, content.AnalysisRunID, content.CorpusID = material.BookID, material.AnalysisRunID, material.CorpusID
	content.SentenceOrdinal, content.TokenOrdinal = material.SentenceOrdinal, material.TokenOrdinal
	content.Sentence, content.TargetWord = material.Sentence, material.TargetWord
	content.Gloss, content.SentenceTranslation = material.Gloss, material.SentenceTranslation
	require.NoError(t, materials.RecordStudyMaterialReady(owner, replacement, content))
	retiredIDs, err = reports.ListRetiredStudyMaterialIDs(owner, []string{replacement})
	require.NoError(t, err)
	assert.True(t, retiredIDs[replacement], "a material at the retired sentence is retired by identity and occurrence")

	// Undo immediately after the report restores the reported material and
	// supersedes the replacement.
	require.NoError(t, reports.UndoStudyReport(owner, report.ID, studyReportDay.Add(2*time.Hour)))
	ended, err := reports.GetStudyReport(owner, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
	current, err = materials.ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, materialID, current[0].ID, "the reported material is current again")
	retired, err = reports.ListRetiredStudyOccurrencesOfWord(owner, identity)
	require.NoError(t, err)
	assert.Empty(t, retired, "Undo unretires the sentence")
	retiredIDs, err = reports.ListRetiredStudyMaterialIDs(owner, []string{materialID, replacement})
	require.NoError(t, err)
	assert.False(t, retiredIDs[materialID])
	assert.False(t, retiredIDs[replacement])

	// Report the material again; a later Primer answer closes the Undo window.
	record.CreatedAt = studyReportDay.Add(3 * time.Hour)
	second, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	require.NoError(t, progress.AnswerStudyPrimerCard(owner, Language, cards[0].ID, domain.StudyGradeAgain, studyReportDay.Add(4*time.Hour)))
	require.ErrorIs(t, reports.UndoStudyReport(owner, second.ID, studyReportDay.Add(5*time.Hour)), domain.ErrStudyStale,
		"a later Primer answer closes Undo")
	stillOpen, err := reports.GetStudyReport(owner, second.ID)
	require.NoError(t, err)
	assert.True(t, stillOpen.Open(), "the refused Undo leaves the report open")

	// A later Primer reveal closes Undo the same way.
	otherIdentity := studyNoun("hund")
	otherMaterial := readyStudyWord(t, materials, owner, otherIdentity)
	otherSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay.Add(6*time.Hour),
		[]domain.StudyBatchItem{{StudyItem: otherIdentity, MaterialID: otherMaterial}})
	require.NoError(t, err)
	otherCards, err := progress.StudyPrimerSessionCards(owner, Language, otherSession.ID)
	require.NoError(t, err)
	require.Len(t, otherCards, 1)
	otherRecord := primerReportRecord(otherMaterial, domain.StudyReportUnsuitableContext, "")
	otherRecord.CreatedAt = studyReportDay.Add(7 * time.Hour)
	otherReport, err := reports.CreateStudyReport(owner, otherRecord)
	require.NoError(t, err)
	require.NoError(t, progress.RevealStudyPrimerCard(owner, Language, otherCards[0].ID, studyReportDay.Add(8*time.Hour)))
	require.ErrorIs(t, reports.UndoStudyReport(owner, otherReport.ID, studyReportDay.Add(9*time.Hour)), domain.ErrStudyStale,
		"a later Primer reveal closes Undo")

	// A later Primer Discard closes Undo too.
	discardIdentity := studyNoun("katze")
	discardMaterial := readyStudyWord(t, materials, owner, discardIdentity)
	discardSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay.Add(10*time.Hour),
		[]domain.StudyBatchItem{{StudyItem: discardIdentity, MaterialID: discardMaterial}})
	require.NoError(t, err)
	discardCards, err := progress.StudyPrimerSessionCards(owner, Language, discardSession.ID)
	require.NoError(t, err)
	require.Len(t, discardCards, 1)
	discardRecord := primerReportRecord(discardMaterial, domain.StudyReportUnsuitableContext, "")
	discardRecord.CreatedAt = studyReportDay.Add(11 * time.Hour)
	discardReport, err := reports.CreateStudyReport(owner, discardRecord)
	require.NoError(t, err)
	_, err = h.StudyDiscards().DiscardStudyPrimerCard(owner, Language, discardCards[0].ID, studyReportDay.Add(12*time.Hour))
	require.NoError(t, err)
	require.ErrorIs(t, reports.UndoStudyReport(owner, discardReport.ID, studyReportDay.Add(13*time.Hour)), domain.ErrStudyStale,
		"a later Primer Discard closes Undo")

	// A later Checklist confirmation closes Undo too.
	confirmIdentity := studyNoun("vogel")
	confirmMaterial := readyStudyWord(t, materials, owner, confirmIdentity)
	seedPrimerSource(t, h, owner, map[domain.StudyItem]domain.StudyPrimerSignal{
		confirmIdentity: {Count: domain.UpcomingMinCount},
	})
	confirmSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay.Add(14*time.Hour),
		[]domain.StudyBatchItem{{StudyItem: confirmIdentity, MaterialID: confirmMaterial}})
	require.NoError(t, err)
	confirmCards, err := progress.StudyPrimerSessionCards(owner, Language, confirmSession.ID)
	require.NoError(t, err)
	require.Len(t, confirmCards, 1)
	confirmRecord := primerReportRecord(confirmMaterial, domain.StudyReportUnsuitableContext, "")
	confirmRecord.CreatedAt = studyReportDay.Add(15 * time.Hour)
	confirmReport, err := reports.CreateStudyReport(owner, confirmRecord)
	require.NoError(t, err)
	_, err = progress.RecordStudyPrimerChecklistPage(owner, Language, confirmSession.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{confirmCards[0].ID}, NotYet: []string{confirmCards[0].ID}, AnsweredAt: studyReportDay.Add(16 * time.Hour),
	})
	require.NoError(t, err)
	require.ErrorIs(t, reports.UndoStudyReport(owner, confirmReport.ID, studyReportDay.Add(17*time.Hour)), domain.ErrStudyStale,
		"a later Primer Checklist confirmation closes Undo")
}

// primerMaterialSupersededScenario checks that a Primer card's stored ready
// word material can still be reported after it was superseded (a corrected or
// replaced material), while refresh rows, unready material and wrong-kind
// material are still refused: both report kinds copy the stored material's
// occurrence, sentence, Gloss and translation, hold/retire it, and Undo makes
// the reported material current again.
func primerMaterialSupersededScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, materials, corrections := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study(), h.StudyCorrections()
	identity := studyNoun("haus")
	materialID := readyStudyWord(t, materials, owner, identity)
	material, err := materials.GetStudyMaterial(owner, materialID)
	require.NoError(t, err)
	session, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay,
		[]domain.StudyBatchItem{{StudyItem: identity, MaterialID: materialID}})
	require.NoError(t, err)
	cards, err := progress.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)

	// The card took its material; another material replaces it afterwards.
	require.NoError(t, corrections.SupersedeStudyMaterial(owner, materialID))
	replacement := readyStudyWord(t, materials, owner, identity)
	current, err := materials.ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, replacement, current[0].ID)
	assert.Equal(t, materialID, cards[0].MaterialID, "the card keeps the material it took")

	wrongRecord := primerReportRecord(materialID, domain.StudyReportWrongWord, "wrong")
	wrong, err := reports.CreateStudyReport(owner, wrongRecord)
	require.NoError(t, err, "a Wrong-word report accepts the card's superseded ready material")
	assert.Empty(t, wrong.ProgressID)
	assert.Equal(t, materialID, wrong.MaterialID)
	assert.Equal(t, material.Source(), wrong.Source)
	assert.Equal(t, material.Sentence, wrong.Sentence)
	assert.Equal(t, material.TargetWord, wrong.TargetWord)
	assert.Equal(t, material.Gloss, wrong.Gloss)
	assert.Equal(t, material.SentenceTranslation, wrong.SentenceTranslation)
	assert.True(t, wrong.Held(), "the word is held by identity")
	assert.Equal(t, identity, wrong.StudyItem)
	require.NoError(t, reports.DismissStudyReport(owner, wrong.ID, studyReportDay.Add(time.Hour)))

	unsuitableRecord := primerReportRecord(materialID, domain.StudyReportUnsuitableContext, "bad context")
	unsuitableRecord.CreatedAt = studyReportDay.Add(2 * time.Hour)
	unsuitable, err := reports.CreateStudyReport(owner, unsuitableRecord)
	require.NoError(t, err, "an Unsuitable-context report accepts the card's superseded ready material")
	assert.Equal(t, materialID, unsuitable.MaterialID)
	assert.Equal(t, material.Source(), unsuitable.Source)
	assert.Equal(t, material.Gloss, unsuitable.Gloss)
	assert.Empty(t, unsuitable.PreviousMaterialID)
	retired, err := reports.ListRetiredStudyOccurrencesOfWord(owner, identity)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{unsuitable.Source}, retired)
	retiredIDs, err := reports.ListRetiredStudyMaterialIDs(owner, []string{materialID})
	require.NoError(t, err)
	assert.True(t, retiredIDs[materialID], "the card's material is retired")
	require.NoError(t, reports.UndoStudyReport(owner, unsuitable.ID, studyReportDay.Add(3*time.Hour)))
	current, err = materials.ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, materialID, current[0].ID, "Undo makes the reported material current again")
	retiredIDs, err = reports.ListRetiredStudyMaterialIDs(owner, []string{materialID, replacement})
	require.NoError(t, err)
	assert.False(t, retiredIDs[materialID])
	assert.False(t, retiredIDs[replacement])

	// A refresh row, an unready material and an Idiom material are still not
	// reportable.
	refresh, created, err := corrections.ReserveStudyRefresh(owner, identity, materialID, material.Source())
	require.NoError(t, err)
	require.True(t, created)
	refreshContent := studyReadyContent()
	refreshContent.BookID, refreshContent.AnalysisRunID, refreshContent.CorpusID = material.BookID, material.AnalysisRunID, material.CorpusID
	refreshContent.SentenceOrdinal, refreshContent.TokenOrdinal = material.SentenceOrdinal, material.TokenOrdinal
	require.NoError(t, materials.RecordStudyMaterialReady(owner, refresh, refreshContent))
	_, err = reports.CreateStudyReport(owner, primerReportRecord(refresh, domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrStudyStale, "a refresh row is not reportable")
	pending, _, err := materials.ReserveStudyMaterial(owner, studyNoun("katze"))
	require.NoError(t, err)
	_, err = reports.CreateStudyReport(owner, primerReportRecord(pending, domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrStudyStale, "an unready material is not reportable")
	idiomMaterial := readyStudyWord(t, materials, owner, domain.IdiomItem(Language, "weg"))
	_, err = reports.CreateStudyReport(owner, primerReportRecord(idiomMaterial, domain.StudyReportWrongWord, ""))
	require.ErrorIs(t, err, domain.ErrStudyStale, "an Idiom material is not reportable")
}

// productionReviewContextReportLeavesRecognitionScenario checks that reporting
// a used Review context from a Production card removes only the word's active
// Production plan entries: the recognition review entry stays active, the
// material is unchanged and the word is not re-introduced (ADR 0157 §12).
func productionReviewContextReportLeavesRecognitionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, planStore := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.StudyDayPlan()
	at := studyReportDay.Add(time.Hour)
	seedReviewBook(t, h)
	word := matureProductionPlanWord(t, h, owner, "weg")
	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, word.StudyItem)
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	material, err := h.Study().GetStudyMaterial(owner, word.MaterialID)
	require.NoError(t, err)
	var contextRef domain.StudyOccurrenceRef
	for _, ref := range occurrences {
		if ref.BookID != material.BookID || ref.SentenceOrdinal != material.SentenceOrdinal {
			contextRef = ref
			break
		}
	}
	require.NotEmpty(t, contextRef.BookID, "the review Book holds another occurrence of the word")
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, contextRef)))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	context := contexts[0]

	// Grade the recognition review with the context and make it due again on
	// the report's Study day, so both a recognition review entry and a
	// Production entry are planned for the same word.
	after := word.Memory
	after.Due = studyReportDay.Add(-time.Hour)
	after.Reps++
	after.LastReview = studyReportDay.Add(-48 * time.Hour)
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay.Add(-48 * time.Hour), StudyDay: domain.StudyDay(studyReportDay.Add(-48 * time.Hour)), After: after,
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
	}))
	word.Memory = after

	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	var reviewItem, productionItem domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Item != studyNoun("weg") {
			continue
		}
		if item.Kind == domain.StudyDayPlanReview {
			reviewItem = item
		}
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			productionItem = item
		}
	}
	require.NotEmpty(t, reviewItem.ID, "the plan holds the recognition review entry")
	require.NotEmpty(t, productionItem.ID, "the plan holds the Production entry")

	record := productionReportRecord(word, plan, productionItem, domain.StudyReportUnsuitableContext, 0)
	record.ContextKind, record.ReviewContextID = domain.ReviewContextReview, context.ID
	report, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, context.Source(), report.Source)
	assert.Equal(t, word.MaterialID, report.MaterialID)

	stored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(at))
	require.NoError(t, err)
	productionAfterReport := planEntryByID(t, stored, productionItem.ID)
	assert.False(t, productionAfterReport.Active())
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, productionAfterReport.RemovedReason)
	reviewAfterReport := planEntryByID(t, stored, reviewItem.ID)
	assert.True(t, reviewAfterReport.Active(), "the recognition review entry stays active")
	assert.Equal(t, 1, stored.Remaining(), "the recognition review is still to be served")

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, word.MaterialID, listed[0].MaterialID, "the material is unchanged")
	assert.False(t, listed[0].Reintroducing, "a Review-context report re-introduces nothing")
	current, err := h.Study().ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	found := false
	for _, item := range current {
		if item.ID == word.MaterialID {
			found = true
		}
	}
	assert.True(t, found, "the material is still current")
}

// reportUndoRefusedAfterProductionGradeScenario checks that a later Production
// grade in the language closes a recognition report's Undo, a Primer report's
// Undo, RetireClosedStudyReports and a discard's Undo.
func reportUndoRefusedAfterProductionGradeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, productions := h.Seeds().Owner(), h.StudyReports(), h.StudyProduction()
	recognitionWord := gradedStudyWord(t, h, owner, studyNoun("hund"))
	discardWord := introducedStudyWord(t, h, owner, studyNoun("vogel"))
	primerMaterial := readyStudyWord(t, h.Study(), owner, studyNoun("katze"))
	firstProduction := matureReviewContextWord(t, h, owner, studyNoun("weg"))
	secondProduction := matureReviewContextWord(t, h, owner, studyNoun("buch"))
	thirdProduction := matureReviewContextWord(t, h, owner, studyNoun("tag"))

	recognitionReport, err := reports.CreateStudyReport(owner, reportRecord(recognitionWord, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	grade := func(word domain.StudyProgress, at time.Time) {
		t.Helper()
		require.NoError(t, productions.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
			ProgressID: word.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
			ReviewedAt: at, StudyDay: domain.StudyDay(at), After: productionAfter(at, 1),
		}))
	}
	later := studyReportDay.Add(2 * time.Hour)
	grade(firstProduction, later)
	require.ErrorIs(t, reports.UndoStudyReport(owner, recognitionReport.ID, later.Add(time.Minute)), domain.ErrStudyStale,
		"a later Production grade closes a recognition report's Undo")
	stillOpen, err := reports.GetStudyReport(owner, recognitionReport.ID)
	require.NoError(t, err)
	assert.True(t, stillOpen.Open(), "the refused Undo leaves the report open")
	require.NoError(t, reports.RetireClosedStudyReports(owner, Language, later.Add(2*time.Minute)))
	retired, err := reports.GetStudyReport(owner, recognitionReport.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, retired.EndReason, "a later Production grade closes the report's offer")

	primerRecord := primerReportRecord(primerMaterial, domain.StudyReportUnsuitableContext, "")
	primerRecord.CreatedAt = studyReportDay.Add(4 * time.Hour)
	primerReport, err := reports.CreateStudyReport(owner, primerRecord)
	require.NoError(t, err)
	gradeAt := studyReportDay.Add(5 * time.Hour)
	grade(secondProduction, gradeAt)
	require.ErrorIs(t, reports.UndoStudyReport(owner, primerReport.ID, gradeAt.Add(time.Minute)), domain.ErrStudyStale,
		"a later Production grade closes a Primer report's Undo")

	discard := discardRecord(discardWord)
	discard.DiscardedAt = studyReportDay.Add(6 * time.Hour)
	createdDiscard, err := h.StudyDiscards().DiscardStudyItem(owner, discard)
	require.NoError(t, err)
	thirdAt := studyReportDay.Add(7 * time.Hour)
	grade(thirdProduction, thirdAt)
	require.ErrorIs(t, h.StudyDiscards().UndoStudyDiscard(owner, createdDiscard.ID, thirdAt.Add(time.Minute)), domain.ErrStudyStale,
		"a later Production grade closes a discard's Undo")
}

// primerActionsCloseOnlyPrimerReportUndoScenario checks that revealing or
// answering a Primer card or confirming a Coming-up Checklist page leaves an
// outstanding recognition report, discard and Production-choice Undo offered;
// a Primer report's own Undo still closes on the same actions (tested in
// primerMaterialUnsuitableScenario).
func primerActionsCloseOnlyPrimerReportUndoScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, discards, choices := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.StudyDiscards(), h.StudyProductionChoices()
	recognitionWord := gradedStudyWord(t, h, owner, studyNoun("haus"))
	discardWord := introducedStudyWord(t, h, owner, studyNoun("katze"))
	choiceWord := introducedStudyWord(t, h, owner, studyNoun("baum"))
	hund, vogel, wiesel := studyNoun("hund"), studyNoun("vogel"), studyNoun("wiesel")
	hundMaterial := readyStudyWord(t, h.Study(), owner, hund)
	vogelMaterial := readyStudyWord(t, h.Study(), owner, vogel)
	wieselMaterial := readyStudyWord(t, h.Study(), owner, wiesel)
	seedPrimerSource(t, h, owner, map[domain.StudyItem]domain.StudyPrimerSignal{wiesel: {Count: domain.UpcomingMinCount}})

	// A later Primer reveal does not close a recognition report's Undo.
	recognitionReport, err := reports.CreateStudyReport(owner, reportRecord(recognitionWord, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	revealSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay,
		[]domain.StudyBatchItem{{StudyItem: hund, MaterialID: hundMaterial}})
	require.NoError(t, err)
	revealCards, err := progress.StudyPrimerSessionCards(owner, Language, revealSession.ID)
	require.NoError(t, err)
	require.Len(t, revealCards, 1)
	require.NoError(t, progress.RevealStudyPrimerCard(owner, Language, revealCards[0].ID, studyReportDay.Add(2*time.Hour)))
	require.NoError(t, reports.UndoStudyReport(owner, recognitionReport.ID, studyReportDay.Add(3*time.Hour)),
		"a later Primer reveal leaves a recognition report's Undo open")

	// A later Primer answer does not close a discard's Undo.
	discard := discardRecord(discardWord)
	discard.DiscardedAt = studyReportDay.Add(4 * time.Hour)
	createdDiscard, err := discards.DiscardStudyItem(owner, discard)
	require.NoError(t, err)
	answerSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay,
		[]domain.StudyBatchItem{{StudyItem: vogel, MaterialID: vogelMaterial}})
	require.NoError(t, err)
	answerCards, err := progress.StudyPrimerSessionCards(owner, Language, answerSession.ID)
	require.NoError(t, err)
	require.Len(t, answerCards, 1)
	require.NoError(t, progress.AnswerStudyPrimerCard(owner, Language, answerCards[0].ID, domain.StudyGradeGotIt, studyReportDay.Add(5*time.Hour)))
	require.NoError(t, discards.UndoStudyDiscard(owner, createdDiscard.ID, studyReportDay.Add(6*time.Hour)),
		"a later Primer answer leaves a discard's Undo open")

	// A later Checklist confirmation does not close a Production choice's Undo.
	choiceChange, err := choices.SetStudyProductionChoice(owner, Language, choiceWord.ID, domain.StudyProductionExclude, studyReportDay.Add(7*time.Hour))
	require.NoError(t, err)
	require.True(t, choiceChange.Changed)
	receipt := productionChoiceReceipt(choiceChange)
	checklistSession, err := progress.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, studyReportDay,
		[]domain.StudyBatchItem{{StudyItem: wiesel, MaterialID: wieselMaterial}})
	require.NoError(t, err)
	checklistCards, err := progress.StudyPrimerSessionCards(owner, Language, checklistSession.ID)
	require.NoError(t, err)
	require.Len(t, checklistCards, 1)
	_, err = progress.RecordStudyPrimerChecklistPage(owner, Language, checklistSession.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{checklistCards[0].ID}, NotYet: []string{checklistCards[0].ID}, AnsweredAt: studyReportDay.Add(8 * time.Hour),
	})
	require.NoError(t, err)
	require.NoError(t, choices.UndoStudyProductionChoice(owner, Language, receipt, studyReportDay.Add(9*time.Hour)),
		"a later Primer Checklist confirmation leaves a Production choice's Undo open")
}

// idiomReportScenario checks that a report on either an Idiom or a word spelled
// like it retires its own sentence, and leaves the other's material and schedule
// alone: the kind is part of the identity (ADR 0137 §1).
func idiomReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	idiom := gradedStudyWord(t, h, owner, domain.IdiomItem(Language, "haus"))
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))

	// A report on the word retires its sentence; the Idiom is untouched.
	wordReport, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 2)
	byID := studyProgressByID(listed)
	moved, ok := byID[word.ID]
	require.True(t, ok, "the word is in study")
	assert.True(t, moved.Reintroducing, "the word is re-introduced from another sentence")
	requireSameMemory(t, word.Memory, moved.Memory)
	untouchedIdiom, ok := byID[idiom.ID]
	require.True(t, ok, "the Idiom is in study")
	assert.Equal(t, idiom.MaterialID, untouchedIdiom.MaterialID, "the Idiom keeps its material")
	assert.False(t, untouchedIdiom.Reintroducing)
	assert.False(t, untouchedIdiom.Held)
	requireSameMemory(t, idiom.Memory, untouchedIdiom.Memory)
	retired, err := reports.ListRetiredStudyOccurrencesOfWord(owner, word.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{wordReport.Source}, retired, "the word's sentence is retired")
	retired, err = reports.ListRetiredStudyOccurrencesOfWord(owner, idiom.StudyItem)
	require.NoError(t, err)
	assert.Empty(t, retired, "the Idiom's sentence is not retired")

	// The reverse: a report on the Idiom retires its sentence, not the word's.
	idiomReport, err := reports.CreateStudyReport(owner, reportRecord(idiom, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	assert.True(t, idiomReport.IsIdiom())
	assert.Equal(t, idiom.StudyItem, idiomReport.StudyItem)
	listed, err = progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	reported, ok := studyProgressByID(listed)[idiom.ID]
	require.True(t, ok, "the Idiom is in study")
	assert.False(t, reported.Held, "an Unsuitable-context report does not hold the Idiom")
	assert.True(t, reported.Reintroducing, "the Idiom is re-introduced from another sentence")
	requireSameMemory(t, idiom.Memory, reported.Memory)
	retired, err = reports.ListRetiredStudyOccurrencesOfWord(owner, idiom.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{idiomReport.Source}, retired, "the Idiom's sentence is retired")
	retired, err = reports.ListRetiredStudyOccurrencesOfWord(owner, word.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{wordReport.Source}, retired, "the word's report is untouched")
}

// studyProgressByID indexes Study progress by its ID.
func studyProgressByID(progress []domain.StudyProgress) map[string]domain.StudyProgress {
	byID := make(map[string]domain.StudyProgress, len(progress))
	for _, item := range progress {
		byID[item.ID] = item
	}
	return byID
}

func unsuitableContextScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, material, corrections := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study(), h.StudyCorrections()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, "part of an Idiom"))
	require.NoError(t, err)
	assert.Equal(t, word.MaterialID, report.PreviousMaterialID)
	assert.Equal(t, "a building", report.PreviousLearnedMeaning)
	assert.True(t, report.PreviousCorrectedAt.IsZero())

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.False(t, listed[0].Held, "an Unsuitable-context report does not hold the word")
	retired, err := reports.ListRetiredStudyOccurrences(owner, word.ID)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{report.Source}, retired)
	none, err := reports.ListRetiredStudyOccurrences(h.Seeds().OtherOwner(), word.ID)
	require.NoError(t, err)
	assert.Empty(t, none)
	wrong, err := reports.ListOpenWrongWordReportsForBook(owner, report.Source.BookID)
	require.NoError(t, err)
	assert.Empty(t, wrong, "only Wrong-word reports are listed for Lemma review")
	require.ErrorIs(t, reports.DismissStudyReport(owner, report.ID, studyReportDay), domain.ErrNotFound, "dismiss is for Wrong-word reports")

	// The word is re-introduced from another context, then the report is undone.
	assert.True(t, listed[0].Reintroducing, "the reported material is replaced")
	require.ErrorIs(t, corrections.SupersedeStudyMaterial(owner, word.MaterialID), domain.ErrNotFound, "the report already superseded it")
	replacement, created, err := material.ReserveStudyMaterial(owner, word.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, material.RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, studyReportDay.Add(2*time.Hour)))
	moved, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Equal(t, replacement, moved[0].MaterialID)

	require.NoError(t, reports.UndoStudyReport(owner, report.ID, studyReportDay.Add(3*time.Hour)))
	got, err := reports.GetStudyReport(owner, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndUndone, got.EndReason)
	restored, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, restored, 1)
	assert.Equal(t, word.MaterialID, restored[0].MaterialID, "the word returns to the material it had")
	assert.Equal(t, "a building", restored[0].LearnedMeaning)
	assert.True(t, restored[0].CorrectedAt.IsZero())
	assert.False(t, restored[0].Reintroducing)
	requireSameMemory(t, word.Memory, restored[0].Memory)
	current, err := material.ListCurrentStudyMaterial(owner, Language)
	require.NoError(t, err)
	require.Len(t, current, 1)
	assert.Equal(t, word.MaterialID, current[0].ID, "and its material is current again, the replacement is not")
	retired, err = reports.ListRetiredStudyOccurrences(owner, word.ID)
	require.NoError(t, err)
	assert.Empty(t, retired, "the occurrence is no longer retired")
}

func unsuitableReintroductionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, material, corrections := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study(), h.StudyCorrections()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	reviewDay := word.Memory.Due.Add(-time.Hour)
	reportedAt := reviewDay.Add(time.Minute)
	record := reportRecord(word, domain.StudyReportUnsuitableContext, "")
	record.CreatedAt = reportedAt
	report, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, "a building", report.Gloss, "the rejected context's Gloss is kept as evidence")
	assert.Equal(t, "The house is at the end of the street.", report.SentenceTranslation)
	again, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "reporting twice yields one report")

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Reintroducing, "the word waits for new material")
	assert.True(t, reportedAt.Equal(listed[0].ContextReportedAt), "got %v", listed[0].ContextReportedAt)
	assert.False(t, listed[0].Held)
	requireSameMemory(t, word.Memory, listed[0].Memory)
	logs, err := progress.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1, "the reported review is ungraded")
	old, err := material.GetStudyMaterial(owner, word.MaterialID)
	require.NoError(t, err)
	assert.Equal(t, "a building", old.Gloss, "the rejected material stays stored")

	replacement, created, err := material.ReserveStudyMaterial(owner, word.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	content := studyReadyContent()
	content.Gloss = "a home"
	require.NoError(t, material.RecordStudyMaterialReady(owner, replacement, content))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, reportedAt.Add(time.Hour)))
	moved, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, moved, 1)
	assert.Equal(t, replacement, moved[0].MaterialID)
	assert.Equal(t, "a home", moved[0].LearnedMeaning, "the Learned meaning is re-anchored")
	requireSameMemory(t, word.Memory, moved[0].Memory)
	assert.False(t, domain.StudyCardIsDue(moved[0], reportedAt.Add(2*time.Hour)), "not shown again on the Study day it was reported")
	assert.True(t, domain.StudyCardIsDue(moved[0], domain.NextStudyDayStart(reportedAt)), "due at the start of the next Study day")
}

func unsuitableWithdrawalScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, material, corrections := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study(), h.StudyCorrections()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	_, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	replacement, created, err := material.ReserveStudyMaterial(owner, word.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, material.RecordStudyMaterialUnpreparable(owner, replacement, domain.StudyOmissionSentenceQuality))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, studyReportDay.Add(2*time.Hour)))

	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.True(t, listed[0].Withdrawn, "no context is left")
	assert.Equal(t, domain.StudyWithdrawnNoSuitableContext, listed[0].WithdrawnReason, "with a reason a correction's withdrawal does not have")
	requireSameMemory(t, word.Memory, listed[0].Memory)
	assert.Equal(t, int64(1), listed[0].Memory.Reps, "its progress is kept")

	require.NoError(t, corrections.SetStudyWordWithdrawn(owner, word.ID, false, studyReportDay.Add(3*time.Hour)))
	returned, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.False(t, returned[0].Withdrawn, "it returns when evidence changes")
	assert.Empty(t, returned[0].WithdrawnReason)
}

func unsuitableStaleGradeScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	_, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	grade := domain.StudyGradeRecord{ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay.Add(3 * time.Hour), StudyDay: "2026-11-25", After: word.Memory}
	require.ErrorIs(t, progress.RecordStudyGrade(owner, grade), domain.ErrStudyStale, "a grade in flight on the replaced material is stale")
	logs, err := progress.ListStudyReviewLog(owner, word.ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1, "and writes no review-log row")
}

// undoRefusedAfterActionScenario checks that another Study action after a
// report closes its Undo window (ADR 0135 §3).
func undoRefusedAfterActionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()
	later := studyReportDay.Add(2 * time.Hour)
	refused := func(name string, word domain.StudyProgress, act func()) {
		t.Helper()
		report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
		require.NoError(t, err, name)
		act()
		require.ErrorIs(t, reports.UndoStudyReport(owner, report.ID, later), domain.ErrStudyStale, name)
		got, err := reports.GetStudyReport(owner, report.ID)
		require.NoError(t, err, name)
		assert.True(t, got.Open(), "%s: the report stands", name)
	}

	other := gradedStudyWord(t, h, owner, studyNoun("baum"))
	refused("a review graded", gradedStudyWord(t, h, owner, studyNoun("haus")), func() {
		after := other.Memory
		after.Reps++
		require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
			ProgressID: other.ID, ExpectedReps: other.Memory.Reps, Grade: domain.StudyGradeGotIt,
			ReviewedAt: later, StudyDay: "2026-11-25", After: after,
		}))
	})
	refused("a discard", gradedStudyWord(t, h, owner, studyNoun("hund")), func() {
		discarded := introducedStudyWord(t, h, owner, studyNoun("katze"))
		record := discardRecord(discarded)
		record.DiscardedAt = later
		_, err := h.StudyDiscards().DiscardStudyItem(owner, record)
		require.NoError(t, err)
	})
}

// repeatedReportScenario checks the report guards that run under the word's
// lock: the material the learner was shown, and a repeated report.
func repeatedReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress()

	// A card whose material was replaced since it was shown is stale.
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	shown := reportRecord(word, domain.StudyReportWrongWord, "")
	shown.MaterialID = "00000000-0000-4000-8000-0000000000aa"
	_, err := reports.CreateStudyReport(owner, shown)
	require.ErrorIs(t, err, domain.ErrStudyStale)
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.False(t, listed[0].Held, "a stale report holds nothing")

	// A repeat of an Unsuitable-context report returns it, though the word has
	// moved to other material since.
	unsuitable, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, word.StudyItem)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialReady(owner, replacement, studyReadyContent()))
	require.NoError(t, h.StudyCorrections().CompleteStudyReintroductions(owner, Language, studyReportDay.Add(2*time.Hour)))
	again, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	assert.Equal(t, unsuitable.ID, again.ID)
	found, err := reports.GetOpenStudyReportOfMaterial(owner, word.MaterialID, domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Equal(t, unsuitable.ID, found.ID)

	// A repeat of a Wrong-word report of a never-graded word, which has no Study
	// progress left, returns the report instead of reporting the word missing.
	fresh := introducedStudyWord(t, h, owner, studyNoun("baum"))
	wrong, err := reports.CreateStudyReport(owner, reportRecord(fresh, domain.StudyReportWrongWord, ""))
	require.NoError(t, err)
	repeat, err := reports.CreateStudyReport(owner, reportRecord(fresh, domain.StudyReportWrongWord, ""))
	require.NoError(t, err)
	assert.Equal(t, wrong.ID, repeat.ID)
	_, err = reports.GetOpenStudyReportOfMaterial(h.Seeds().OtherOwner(), fresh.MaterialID, domain.StudyReportWrongWord)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = reports.GetOpenStudyReportOfMaterial(owner, fresh.MaterialID, domain.StudyReportUnsuitableContext)
	require.ErrorIs(t, err, domain.ErrNotFound, "the kind is part of the key")
}

// retiredReportScenario checks that ending an Unsuitable-context report as
// retired, once the learner moves on, keeps its sentence retired (ADR 0135 §3).
func retiredReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports := h.Seeds().Owner(), h.StudyReports()
	word := gradedStudyWord(t, h, owner, studyNoun("haus"))
	other := gradedStudyWord(t, h, owner, studyNoun("hund"))
	earlier, err := reports.CreateStudyReport(owner, reportRecord(other, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	latest, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	now := studyReportDay.Add(3 * time.Hour)

	// Another report followed the earlier one, which closed its Undo window; the
	// latest report is still undoable.
	require.NoError(t, reports.RetireClosedStudyReports(owner, Language, now))
	got, err := reports.GetStudyReport(owner, earlier.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, got.EndReason)
	assert.True(t, got.Retires())
	got, err = reports.GetStudyReport(owner, latest.ID)
	require.NoError(t, err)
	assert.True(t, got.Open(), "a report nothing followed stays open")
	require.ErrorIs(t, reports.UndoStudyReport(owner, earlier.ID, now), domain.ErrNotFound, "a retired report is not undone")
	retired, err := reports.ListRetiredStudyOccurrences(owner, other.ID)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{earlier.Source}, retired, "its sentence stays retired")
	byWord, err := reports.ListRetiredStudyOccurrencesOfWord(owner, other.StudyItem)
	require.NoError(t, err)
	assert.Equal(t, retired, byWord)

	// Moving on from the latest report retires it the same way.
	require.NoError(t, reports.EndStudyReport(owner, latest.ID, domain.StudyReportEndRetired, now))
	retired, err = reports.ListRetiredStudyOccurrences(owner, word.ID)
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyOccurrenceRef{latest.Source}, retired)
}

func citedStudyContent(gloss, pin string, senses ...string) domain.StudyMaterialReadyContent {
	content := studyReadyContent()
	content.Gloss = gloss
	entries := make([]string, len(senses))
	for i := range entries {
		entries[i] = "n1"
	}
	content.Cited = domain.StudyCitations{SenseIDs: senses, EntryIDs: entries, DictionaryPin: pin}
	content.Passage = domain.StudyPassage{Text: "He went home.", Citation: "1.2", TranslationPin: "sha256:abc"}
	return content
}

func citedLearnedMeaningScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, material, corrections := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study(), h.StudyCorrections()
	identity := studyNoun("haus")
	incomplete := citedStudyContent("a building", "", "s1")
	pending, _, err := material.ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.ErrorIs(t, material.RecordStudyMaterialReady(owner, pending, incomplete), domain.ErrInvalidStudyMaterial, "a cited sense needs the dictionary pin")
	torn := citedStudyContent("a building", "lsj-1", "s1")
	torn.Passage.TranslationPin = ""
	require.ErrorIs(t, material.RecordStudyMaterialReady(owner, pending, torn), domain.ErrInvalidStudyMaterial, "a passage is all or nothing")

	require.NoError(t, material.RecordStudyMaterialReady(owner, pending, citedStudyContent("a building", "lsj-1", "s1", "s2")))
	stored, err := material.GetStudyMaterial(owner, pending)
	require.NoError(t, err)
	assert.Equal(t, []string{"s1", "s2"}, stored.Cited.SenseIDs)
	assert.Equal(t, []string{"n1", "n1"}, stored.Cited.EntryIDs)
	assert.Equal(t, "lsj-1", stored.Cited.DictionaryPin)
	assert.Equal(t, domain.StudyPassage{Text: "He went home.", Citation: "1.2", TranslationPin: "sha256:abc"}, stored.Passage)

	word := seedIntroducedStudyWord(t, h, owner, identity, pending, studyReportDay)
	assert.Equal(t, "lsj-1", word.LearnedCitations.DictionaryPin, "the pin is copied at introduction")
	assert.Equal(t, []string{"s1", "s2"}, word.LearnedCitations.SenseIDs)
	after := domain.StudyMemory{State: domain.StudyStateReview, Due: studyReportDay.Add(72 * time.Hour), Stability: 4.2, Difficulty: 5.1, ScheduledDays: 3, Reps: 1, LastReview: studyReportDay}
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{ProgressID: word.ID, Grade: domain.StudyGradeGotIt, ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after}))
	word.Memory = after

	report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	assert.Equal(t, word.LearnedCitations, report.PreviousLearnedCitations, "the report keeps what Undo restores")

	replacement, _, err := material.ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.NoError(t, material.RecordStudyMaterialReady(owner, replacement, citedStudyContent("a home", "lsj-2", "s9")))
	require.NoError(t, corrections.CompleteStudyReintroductions(owner, Language, studyReportDay.Add(2*time.Hour)))
	moved, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, moved, 1)
	assert.Equal(t, "lsj-2", moved[0].LearnedCitations.DictionaryPin, "the citations are re-anchored with the Gloss")
	assert.Equal(t, []string{"s9"}, moved[0].LearnedCitations.SenseIDs)

	require.NoError(t, reports.UndoStudyReport(owner, report.ID, studyReportDay.Add(3*time.Hour)))
	restored, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.Len(t, restored, 1)
	assert.Equal(t, "a building", restored[0].LearnedMeaning)
	assert.Equal(t, word.LearnedCitations, restored[0].LearnedCitations, "Undo restores the citations exactly")
}

// productionReportPlanItem finds the plan's active Production entry for lemma.
func productionReportPlanItem(t *testing.T, plan domain.StudyDayPlan, lemma string) domain.StudyDayPlanItem {
	t.Helper()
	for _, item := range plan.Items {
		if (item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction) && item.Item.CanonicalLemma == lemma {
			return item
		}
	}
	t.Fatalf("no Production plan entry for %q in plan %s items %+v", lemma, plan.ID, plan.Items)
	return domain.StudyDayPlanItem{}
}

// productionReportRecord builds a Production card report record for the word,
// its plan entry and Production rep count shown.
func productionReportRecord(word domain.StudyProgress, plan domain.StudyDayPlan, item domain.StudyDayPlanItem, kind domain.StudyReportKind, productionReps int64) domain.StudyReportRecord {
	record := reportRecord(word, kind, "")
	record.ExpectedProductionReps = new(productionReps)
	record.PlanID, record.PlanItemID, record.PlanKind = plan.ID, item.ID, item.Kind
	return record
}

// productionReportCueScenario checks that a Production card's report validates
// its Production rep count and daily plan entry under the word's lock, finds
// the exact reported cue repeat, and changes the word as a recognition card's
// report would without touching Production progress.
func productionReportCueScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, productions := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.StudyProduction()
	at := studyReportDay.Add(time.Hour)
	planStore, choiceStore := h.StudyDayPlan(), h.StudyProductionChoices()
	haus := matureProductionPlanWord(t, h, owner, "haus")
	buch := matureProductionPlanWord(t, h, owner, "buch")
	for _, word := range []domain.StudyProgress{haus, buch} {
		_, err := choiceStore.SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
		require.NoError(t, err)
	}
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	hausItem := productionReportPlanItem(t, plan, "haus")
	buchItem := productionReportPlanItem(t, plan, "buch")

	// A report whose Production rep count, plan entry or plan kind does not
	// match the card is stale and writes nothing.
	bad := productionReportRecord(haus, plan, hausItem, domain.StudyReportUnsuitableContext, 1)
	_, err = reports.CreateStudyReport(owner, bad)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a wrong Production rep count is stale")
	bad = productionReportRecord(haus, plan, hausItem, domain.StudyReportUnsuitableContext, 0)
	bad.PlanKind = domain.StudyDayPlanProductionReview
	_, err = reports.CreateStudyReport(owner, bad)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a wrong Production plan kind is stale")
	bad = productionReportRecord(haus, plan, hausItem, domain.StudyReportUnsuitableContext, 0)
	bad.PlanID = "00000000-0000-4000-8000-0000000000aa"
	_, err = reports.CreateStudyReport(owner, bad)
	require.ErrorIs(t, err, domain.ErrStudyStale, "another plan is stale")
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	for _, word := range listed {
		if word.CanonicalLemma == "haus" {
			assert.False(t, word.Reintroducing, "no stale report re-introduced the word")
		}
	}
	open, err := reports.ListOpenStudyReports(owner, Language, domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Empty(t, open, "no stale report was written")

	// An Unsuitable-context report on the Study material re-introduces the word
	// and leaves the plan entry with reason reintroduced.
	good := productionReportRecord(haus, plan, hausItem, domain.StudyReportUnsuitableContext, 0)
	report, err := reports.CreateStudyReport(owner, good)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportUnsuitableContext, report.Kind)
	assert.Equal(t, haus.MaterialID, report.MaterialID)
	again, err := reports.CreateStudyReport(owner, good)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "an exact double tap returns the same report")
	conflict := good
	conflict.ContextKind, conflict.ReviewContextID = domain.ReviewContextReview, "00000000-0000-4000-8000-0000000000bb"
	_, err = reports.CreateStudyReport(owner, conflict)
	require.ErrorIs(t, err, domain.ErrStudyStale, "an open report on the same material with another cue is a conflict")
	open, err = reports.ListOpenStudyReports(owner, Language, domain.StudyReportUnsuitableContext)
	require.NoError(t, err)
	assert.Len(t, open, 1, "the conflict wrote no report")
	stored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(at))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, planEntryByID(t, stored, hausItem.ID).RemovedReason)
	assert.True(t, planEntryByID(t, stored, hausItem.ID).CompletedAt.IsZero(), "a report fakes no grade")
	require.NoError(t, reports.UndoStudyReport(owner, report.ID, at.Add(2*time.Minute)))
	restored, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	for _, word := range restored {
		if word.CanonicalLemma == "haus" {
			assert.False(t, word.Reintroducing)
			assert.Equal(t, haus.MaterialID, word.MaterialID)
		}
	}

	// A Production grade leaves its plan entry active with the new rep count,
	// so a report form naming the old count is stale while the new one reports.
	firstAt := at.Add(3 * time.Minute)
	require.NoError(t, productions.RecordStudyProductionGrade(owner, domain.StudyProductionGradeRecord{
		ProgressID: buch.ID, ExpectedReps: 0, MaterialID: buch.MaterialID, Grade: domain.StudyGradeAgain,
		ReviewedAt: firstAt, StudyDay: domain.StudyDay(firstAt), After: productionAfter(firstAt, 1),
		PlanID: plan.ID, PlanItemID: buchItem.ID, PlanItemKind: buchItem.Kind,
	}))
	stale := productionReportRecord(buch, plan, buchItem, domain.StudyReportWrongWord, 0)
	_, err = reports.CreateStudyReport(owner, stale)
	require.ErrorIs(t, err, domain.ErrStudyStale, "a newer Production Again makes the form stale")
	current := productionReportRecord(buch, plan, buchItem, domain.StudyReportWrongWord, 1)
	report, err = reports.CreateStudyReport(owner, current)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportWrongWord, report.Kind)
	listed, err = progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	held := false
	for _, word := range listed {
		if word.CanonicalLemma == "buch" {
			held = word.Held
		}
	}
	assert.True(t, held, "a Wrong-word report holds the word")
	stored, err = planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(at))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedHeld, planEntryByID(t, stored, buchItem.ID).RemovedReason)
	production, err := productions.ListStudyProduction(owner, Language)
	require.NoError(t, err)
	require.Len(t, production, 1)
	assert.EqualValues(t, 1, production[0].Memory.Reps, "Production progress is kept")
	logs, err := productions.ListStudyProductionReviewLog(owner, production[0].ID)
	require.NoError(t, err)
	assert.Len(t, logs, 1, "the Production log is unchanged by the report")
	again, err = reports.CreateStudyReport(owner, current)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "an exact double tap returns the same report after the word is held")
}

// productionReviewContextReportScenario checks that a Production report on a
// used Review context requires the context to be the word's, used and
// agreeing, retires its sentence, leaves the material alone and makes the
// sentence usable again on Undo.
func productionReviewContextReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, histories := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study()
	planStore := h.StudyDayPlan()
	at := studyReportDay.Add(time.Hour)
	word := matureProductionPlanWord(t, h, owner, "weg")
	seedReviewBook(t, h)
	occurrences, err := h.StudyCorrections().ListStudyOccurrences(owner, studyNoun("weg"))
	require.NoError(t, err)
	require.NotEmpty(t, occurrences)
	material, err := histories.GetStudyMaterial(owner, word.MaterialID)
	require.NoError(t, err)
	var contextRef domain.StudyOccurrenceRef
	for _, ref := range occurrences {
		if ref.BookID != material.BookID || ref.SentenceOrdinal != material.SentenceOrdinal {
			contextRef = ref
			break
		}
	}
	require.NotEmpty(t, contextRef.BookID, "the review Book holds another occurrence of the word")
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, word, contextRef)))
	contexts := storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	context := contexts[0]

	_, err = h.StudyProductionChoices().SetStudyProductionChoice(owner, Language, word.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	item := productionReportPlanItem(t, plan, "weg")

	// An unused context cannot be reported from a Production card.
	record := productionReportRecord(word, plan, item, domain.StudyReportUnsuitableContext, 0)
	record.ContextKind, record.ReviewContextID = domain.ReviewContextReview, context.ID
	_, err = reports.CreateStudyReport(owner, record)
	require.ErrorIs(t, err, domain.ErrStudyStale, "an unused Review context cannot be reported from Production")

	// A graded review uses the context, and now the report retires it and
	// leaves the word's Study material alone.
	after := word.Memory
	after.Reps++
	after.LastReview = studyReportDay
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: word.ID, ExpectedReps: word.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
		ContextKind: domain.ReviewContextReview, ReviewContextID: context.ID,
	}))
	record.ExpectedReps = after.Reps
	report, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, context.Source(), report.Source, "the report copies the Review context's occurrence")
	assert.Equal(t, word.MaterialID, report.MaterialID, "the material is still named")
	stored, err := planStore.GetStudyDayPlan(owner, Language, domain.StudyDay(at))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDayPlanRemovedReintroduced, planEntryByID(t, stored, item.ID).RemovedReason)
	listed, err := progress.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	for _, word := range listed {
		if word.CanonicalLemma == "weg" {
			assert.False(t, word.Held)
			assert.False(t, word.Reintroducing, "a Review-context report leaves the material alone")
			assert.Equal(t, report.MaterialID, word.MaterialID)
		}
	}
	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	assert.True(t, contexts[0].Retired, "the reported context is retired")
	assert.False(t, contexts[0].Ready())
	again, err := reports.CreateStudyReport(owner, record)
	require.NoError(t, err)
	assert.Equal(t, report.ID, again.ID, "an exact double tap returns the same report")
	require.NoError(t, reports.UndoStudyReport(owner, report.ID, at.Add(2*time.Minute)))
	contexts = storedReviewContexts(t, h, owner, word)
	require.Len(t, contexts, 1)
	assert.False(t, contexts[0].Retired, "Undo makes the context usable again")
}

// retiredPrimerReportScenario checks that an Unsuitable-context report whose
// progress row is gone (as a Primer card's material-only report leaves it) still
// retires its sentence by the word's vocabulary identity: once the word is back
// in study, the occurrence is retired as its Review context and excluded from
// its Production sentences.
func retiredPrimerReportScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, reports, progress, materials := h.Seeds().Owner(), h.StudyReports(), h.StudyProgress(), h.Study()
	planStore, choices := h.StudyDayPlan(), h.StudyProductionChoices()
	discards := h.StudyDiscards()
	seedReviewBook(t, h)
	occurrences := reviewContextRefs(t, h, owner)
	ref := occurrences[0]
	identity := studyNoun("weg")
	readyMaterial := func() string {
		sentence, err := h.StudyCorrections().StudyOccurrenceSentence(owner, ref)
		require.NoError(t, err)
		materialID, created, err := materials.ReserveStudyMaterial(owner, identity)
		require.NoError(t, err)
		require.True(t, created)
		content := studyReadyContent()
		content.BookID, content.AnalysisRunID, content.CorpusID = ref.BookID, ref.AnalysisRunID, ref.CorpusID
		content.SentenceOrdinal, content.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
		content.Sentence, content.TargetWord = sentence.Text, "Weg"
		require.NoError(t, materials.RecordStudyMaterialReady(owner, materialID, content))
		return materialID
	}
	word := seedIntroducedStudyWord(t, h, owner, identity, readyMaterial(), studyReportDay)

	// The report is made while the word has progress; discarding the never-graded
	// word removes its progress, and the report row keeps only its identity (its
	// progress_id becomes NULL, as a Primer card's material-only report has).
	report, err := reports.CreateStudyReport(owner, reportRecord(word, domain.StudyReportUnsuitableContext, ""))
	require.NoError(t, err)
	assert.Equal(t, ref.BookID, report.Source.BookID)
	discard, err := discards.DiscardStudyItem(owner, domain.StudyDiscardRecord{
		ProgressID: word.ID, MaterialID: word.MaterialID, ExpectedReps: word.Memory.Reps, DiscardedAt: studyReportDay.Add(2 * time.Hour),
	})
	require.NoError(t, err)
	storedReport, err := reports.GetStudyReport(owner, report.ID)
	require.NoError(t, err)
	assert.Empty(t, storedReport.ProgressID, "the report keeps only the word's identity")
	assert.Equal(t, word.StudyItem, storedReport.StudyItem)
	require.NoError(t, discards.UndoStudyDiscard(owner, discard.ID, studyReportDay.Add(3*time.Hour)))

	// The word is introduced again from fresh material. A new Review context at
	// the reported sentence is retired by identity, though the report has no
	// progress row, and the material's retired sentence gives Production no
	// usable cue.
	restored := seedIntroducedStudyWord(t, h, owner, identity, readyMaterial(), studyReportDay.Add(4*time.Hour))
	require.NoError(t, progress.RecordStudyReviewContext(owner, reviewContextRecord(t, h, owner, restored, ref)))
	contexts := storedReviewContexts(t, h, owner, restored)
	require.Len(t, contexts, 1)
	assert.True(t, contexts[0].Retired, "the report retires the sentence by identity without a progress row")

	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: studyReportDay.Add(30 * 24 * time.Hour),
		Stability: 30, Difficulty: 5.1, ScheduledDays: 30, Reps: 1, LastReview: studyReportDay,
	}
	require.NoError(t, progress.RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: restored.ID, ExpectedReps: restored.Memory.Reps, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
	}))
	at := studyReportDay.Add(5 * time.Hour)
	_, err = choices.SetStudyProductionChoice(owner, Language, restored.ID, domain.StudyProductionInclude, at)
	require.NoError(t, err)
	plan, err := planStore.EnsureStudyDayPlan(owner, Language, at)
	require.NoError(t, err)
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanProductionReview || item.Kind == domain.StudyDayPlanFirstProduction {
			t.Fatalf("a retired sentence gave Production an entry: %+v", item)
		}
	}
}
