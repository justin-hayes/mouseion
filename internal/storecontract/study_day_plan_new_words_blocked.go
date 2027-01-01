package storecontract

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// usableIntroducedNewWord seeds an analyzed Book with one occurrence of
// identity, its ready Study material, and the word's new Study progress on that
// material, so only a block can keep the word out of a new-word plan.
func usableIntroducedNewWord(t *testing.T, h Harness, owner string, identity domain.StudyItem) domain.StudyProgress {
	t.Helper()
	ref := newWordCandidateRef(t, h, owner, identity)
	materialID, created, err := h.Study().ReserveStudyMaterial(owner, identity)
	require.NoError(t, err)
	require.True(t, created)
	settleNewWordCandidate(t, h, owner, identity, materialID, ref)
	return seedIntroducedStudyWord(t, h, owner, identity, materialID, studyReportDay)
}

// studyDayPlanBlockedNewWordsScenario holds that a daily plan never offers a
// held, Discarded, withdrawn, re-introducing or in-study word as new. Each
// blocked word is above the frequency floor and has ready usable material, so
// only its block keeps it out, and a free word with ready material is planned.
func studyDayPlanBlockedNewWordsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	now := studyReportDay.Add(2 * time.Hour)
	held, discarded, withdrawn := studyNoun("haus"), studyNoun("buch"), studyNoun("tisch")
	reintroducing, inStudy, free := studyNoun("kind"), studyNoun("wasser"), studyNoun("zeit")

	heldWord := usableIntroducedNewWord(t, h, owner, held)
	report, err := h.StudyReports().CreateStudyReport(owner, reportRecord(heldWord, domain.StudyReportWrongWord, "held"))
	require.NoError(t, err)
	require.True(t, report.Held())

	discardedWord := usableIntroducedNewWord(t, h, owner, discarded)
	_, err = h.StudyDiscards().DiscardStudyItem(owner, discardRecord(discardedWord))
	require.NoError(t, err)

	withdrawnWord := usableIntroducedNewWord(t, h, owner, withdrawn)
	require.NoError(t, h.StudyCorrections().SetStudyWordWithdrawn(owner, withdrawnWord.ID, true, studyReportDay))

	reintroducingWord := usableIntroducedNewWord(t, h, owner, reintroducing)
	require.NoError(t, h.StudyCorrections().SupersedeStudyMaterial(owner, reintroducingWord.MaterialID))
	// Reserve and settle replacement material so the word is ready and usable;
	// without CompleteStudyReintroductions its progress still re-introduces it.
	reintroducingRefs, err := h.StudyCorrections().ListStudyOccurrences(owner, reintroducing)
	require.NoError(t, err)
	require.NotEmpty(t, reintroducingRefs)
	replacement, created, err := h.Study().ReserveStudyMaterial(owner, reintroducing)
	require.NoError(t, err)
	require.True(t, created)
	settleNewWordCandidate(t, h, owner, reintroducing, replacement, reintroducingRefs[0])

	inStudyWord := usableIntroducedNewWord(t, h, owner, inStudy)
	after := domain.StudyMemory{
		State: domain.StudyStateReview, Due: now.AddDate(0, 0, 30),
		Stability: 30, Difficulty: 5, ScheduledDays: 30, Reps: 1, LastReview: studyReportDay,
	}
	require.NoError(t, h.StudyProgress().RecordStudyGrade(owner, domain.StudyGradeRecord{
		ProgressID: inStudyWord.ID, ExpectedReps: 0, Grade: domain.StudyGradeGotIt,
		ReviewedAt: studyReportDay, StudyDay: "2026-11-25", After: after,
	}))

	readyNewWordCandidate(t, h, owner, free)

	plan, err := h.StudyDayPlan().EnsureStudyDayPlan(owner, Language, now)
	require.NoError(t, err)
	newWords := planNewWordEntries(plan)
	require.Len(t, newWords, 1, "only the free word is planned as new")
	assert.Equal(t, free, newWords[0].Item, "the free word is planned")
	planned := map[string]bool{}
	for _, entry := range newWords {
		planned[entry.Item.CanonicalLemma] = true
	}
	for _, blocked := range []domain.StudyItem{held, discarded, withdrawn, reintroducing, inStudy} {
		assert.False(t, planned[blocked.CanonicalLemma], "%s is not offered as new", blocked.CanonicalLemma)
	}
}
