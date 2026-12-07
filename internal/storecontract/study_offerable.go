package storecontract

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func studyOfferableScenarios() []Scenario {
	return []Scenario{
		{Name: "the offerable count is the ready words a batch could still take", Run: func(t *testing.T, h Harness) {
			owner, store := h.Seeds().Owner(), h.Study()
			readyStudyWord(t, store, owner, studyNoun("haus"))
			readyStudyWord(t, store, owner, studyNoun("hund"))
			_, created, err := store.ReserveStudyMaterial(owner, studyNoun("katze"))
			require.NoError(t, err)
			require.True(t, created)
			skipped, _, err := store.ReserveStudyMaterial(owner, studyNoun("pfad"))
			require.NoError(t, err)
			require.NoError(t, store.RecordStudyMaterialUnpreparable(owner, skipped, domain.StudyOmissionSentenceQuality))

			counts, err := store.CountOfferableStudyMaterial(owner, Language, false)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyWaitingCounts{Words: 2}, counts, "pending and unpreparable material is not ready")

			t.Run("another learner's material is not counted", func(t *testing.T) {
				other, err := store.CountOfferableStudyMaterial(h.Seeds().OtherOwner(), Language, false)
				require.NoError(t, err)
				require.Zero(t, other.Total())
			})
			t.Run("another language is not counted", func(t *testing.T) {
				elsewhere, err := store.CountOfferableStudyMaterial(owner, "it", false)
				require.NoError(t, err)
				require.Zero(t, elsewhere.Total())
			})
		}},
		{Name: "the offerable count leaves out words in study, held words and Discarded words", Run: func(t *testing.T, h Harness) {
			owner, store := h.Seeds().Owner(), h.Study()
			readyStudyWord(t, store, owner, studyNoun("welt"))
			introducedStudyWord(t, h, owner, studyNoun("haus"))
			held := introducedStudyWord(t, h, owner, studyNoun("hund"))
			discarded := introducedStudyWord(t, h, owner, studyNoun("katze"))

			counts, err := store.CountOfferableStudyMaterial(owner, Language, false)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyWaitingCounts{Words: 1}, counts, "a word taken into a batch is in study, introduced or not")

			_, err = h.StudyReports().CreateStudyReport(owner, reportRecord(held, domain.StudyReportWrongWord, ""))
			require.NoError(t, err)
			_, err = h.StudyDiscards().DiscardStudyItem(owner, discardRecord(discarded))
			require.NoError(t, err)
			counts, err = store.CountOfferableStudyMaterial(owner, Language, false)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyWaitingCounts{Words: 1}, counts, "the held and Discarded words stay out")
		}},
		{Name: "the offerable count includes Idioms only while the idiom switch is on", Run: func(t *testing.T, h Harness) {
			owner, store := h.Seeds().Owner(), h.Study()
			readyStudyWord(t, store, owner, studyNoun("haus"))
			readyStudyWord(t, store, owner, domain.IdiomItem(Language, "mit dem haus"))

			off, err := store.CountOfferableStudyMaterial(owner, Language, false)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyWaitingCounts{Words: 1}, off)
			on, err := store.CountOfferableStudyMaterial(owner, Language, true)
			require.NoError(t, err)
			assert.Equal(t, domain.StudyWaitingCounts{Words: 1, Idioms: 1}, on)
		}},
	}
}
