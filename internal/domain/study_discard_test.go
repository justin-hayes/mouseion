package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyUnofferedIdentities(t *testing.T) {
	held := WordItem("de", "haus", "NOUN", "")
	discarded := WordItem("de", "buch", "NOUN", "")
	reports := []StudyReport{
		{StudyItem: held, Kind: StudyReportWrongWord},
		{StudyItem: WordItem("de", "kind", "NOUN", ""), Kind: StudyReportUnsuitableContext},
		{StudyItem: WordItem("de", "hund", "NOUN", ""), Kind: StudyReportWrongWord, EndedAt: time.Now(), EndReason: StudyReportEndDismissed},
	}

	t.Run("merges open Wrong-word holds and discards", func(t *testing.T) {
		require.Equal(t, []StudyItem{held, discarded}, StudyUnofferedIdentities(reports, []StudyDiscard{{StudyItem: discarded}}))
	})
	t.Run("is empty without reports or discards", func(t *testing.T) {
		assert.Empty(t, StudyUnofferedIdentities(nil, nil))
	})
}

func TestStudyDiscardRemovedProgress(t *testing.T) {
	t.Run("a discard without material removed nothing", func(t *testing.T) {
		assert.False(t, StudyDiscard{}.RemovedProgress())
	})
	t.Run("a discard with material removed the progress", func(t *testing.T) {
		assert.True(t, StudyDiscard{MaterialID: "material"}.RemovedProgress())
	})
}
