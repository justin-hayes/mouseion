package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStudyUnofferedIdentitiesMergeHeldAndDiscardedItems(t *testing.T) {
	held := WordItem("de", "haus", "NOUN", "")
	discarded := WordItem("de", "buch", "NOUN", "")
	reports := []StudyReport{
		{StudyItem: held, Kind: StudyReportWrongWord},
		{StudyItem: WordItem("de", "kind", "NOUN", ""), Kind: StudyReportUnsuitableContext},
		{StudyItem: WordItem("de", "hund", "NOUN", ""), Kind: StudyReportWrongWord, EndedAt: time.Now(), EndReason: StudyReportEndDismissed},
	}

	assert.Equal(t, []StudyItem{held, discarded}, StudyUnofferedIdentities(reports, []StudyDiscard{{StudyItem: discarded}}))
	assert.Empty(t, StudyUnofferedIdentities(nil, nil))
	assert.False(t, StudyDiscard{}.RemovedProgress())
	assert.True(t, StudyDiscard{MaterialID: "material"}.RemovedProgress())
}
