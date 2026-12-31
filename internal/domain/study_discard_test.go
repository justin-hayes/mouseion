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

func TestStudyCardOffersDiscard(t *testing.T) {
	t.Parallel()
	t.Run("an unheld word offers Discard", func(t *testing.T) {
		t.Parallel()
		assert.True(t, StudyCardOffersDiscard(StudyProgress{}))
	})
	t.Run("a word held by a report or discard offers none", func(t *testing.T) {
		t.Parallel()
		assert.False(t, StudyCardOffersDiscard(StudyProgress{Held: true}))
	})
	t.Run("a word held only by a Marked known claim offers Discard", func(t *testing.T) {
		t.Parallel()
		assert.True(t, StudyCardOffersDiscard(StudyProgress{Held: true, RecognitionOnlyHold: true}))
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

func TestStudyDiscardsOnly(t *testing.T) {
	discarded := StudyDiscard{ID: "d-1", Disposition: StudyDiscardDiscarded}
	markedKnown := StudyDiscard{ID: "m-1", Disposition: StudyDiscardMarkedKnown}
	legacy := StudyDiscard{ID: "legacy"}

	t.Run("keeps discarded rows and drops marked known rows", func(t *testing.T) {
		require.Equal(t, []StudyDiscard{discarded, legacy}, StudyDiscardsOnly([]StudyDiscard{discarded, markedKnown, legacy}))
	})
	t.Run("is empty without discards", func(t *testing.T) {
		assert.Empty(t, StudyDiscardsOnly(nil))
		assert.Empty(t, StudyDiscardsOnly([]StudyDiscard{markedKnown}))
	})
}

func TestStudyKnownMarksOnly(t *testing.T) {
	discarded := StudyDiscard{ID: "d-1", Disposition: StudyDiscardDiscarded}
	markedKnown := StudyDiscard{ID: "m-1", Disposition: StudyDiscardMarkedKnown}
	legacy := StudyDiscard{ID: "legacy"}

	t.Run("keeps marked known rows and drops discarded rows", func(t *testing.T) {
		require.Equal(t, []StudyDiscard{markedKnown}, StudyKnownMarksOnly([]StudyDiscard{discarded, markedKnown, legacy}))
	})
	t.Run("is empty without marked known rows", func(t *testing.T) {
		assert.Empty(t, StudyKnownMarksOnly(nil))
		assert.Empty(t, StudyKnownMarksOnly([]StudyDiscard{discarded, legacy}))
	})
}
