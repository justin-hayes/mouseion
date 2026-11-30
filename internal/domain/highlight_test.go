package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func validHighlight() Highlight {
	at := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	return Highlight{Digest: "abc123", Key: "2026-11-01 10:00:00", CreatedAt: at, UpdatedAt: at, Pos0: "/body/DocFragment[3]/body/p[1]/text().0", Pos1: "/body/DocFragment[3]/body/p[1]/text().9", Text: "ein Satz"}
}

func TestHighlightBatchValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(*HighlightBatch)
		valid  bool
	}{
		{"a Highlight", func(*HighlightBatch) {}, true},
		{"a bad digest", func(b *HighlightBatch) { b.Upserts[0].Digest = "no/slash" }, false},
		{"no key", func(b *HighlightBatch) { b.Upserts[0].Key = " " }, false},
		{"a long key", func(b *HighlightBatch) { b.Upserts[0].Key = strings.Repeat("k", MaxHighlightKey+1) }, false},
		{"no range", func(b *HighlightBatch) { b.Upserts[0].Pos1 = "" }, false},
		{"no created time", func(b *HighlightBatch) { b.Upserts[0].CreatedAt = time.Time{} }, false},
		{"a long text", func(b *HighlightBatch) { b.Upserts[0].Text = strings.Repeat("t", MaxHighlightText+1) }, false},
		{"a NUL in the note", func(b *HighlightBatch) { b.Upserts[0].Note = "a\x00b" }, false},
		{"a bad document digest", func(b *HighlightBatch) { b.Documents = []PluginDocument{{Digest: "x y"}} }, false},
		{"a bad delete", func(b *HighlightBatch) { b.Deletes = []HighlightDelete{{Digest: "abc", Key: ""}} }, false},
		{"too many changes", func(b *HighlightBatch) {
			b.Upserts = slicesRepeat(validHighlight(), MaxHighlightChanges)
			b.Deletes = []HighlightDelete{{Digest: "abc", Key: "k"}}
		}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			batch := HighlightBatch{Upserts: []Highlight{validHighlight()}}
			test.change(&batch)
			if test.valid {
				assert.NoError(t, batch.Validate())
			} else {
				assert.ErrorIs(t, batch.Validate(), ErrInvalidHighlightBatch)
			}
		})
	}
}

func slicesRepeat(h Highlight, n int) []Highlight {
	out := make([]Highlight, n)
	for i := range out {
		out[i] = h
	}
	return out
}

func TestSortBookHighlightsReadingOrder(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mk := func(key, pos0 string, minutes int) BookHighlight {
		return BookHighlight{Key: key, Pos0: pos0, CreatedAt: at.Add(time.Duration(minutes) * time.Minute)}
	}
	all := []BookHighlight{
		mk("odd", "garbage", 0),
		mk("late-fragment", "/body/DocFragment[10]/body/p[1]/text().0", 0),
		mk("second", "/body/DocFragment[2]/body/p[1]/text().0", 5),
		mk("first", "/body/DocFragment[2]/body/p[9]/text().0", 1),
	}
	page := PageBookHighlights(all, 0, 3)
	var keys []string
	for _, h := range page.Highlights {
		keys = append(keys, h.Key)
	}
	assert.Equal(t, []string{"first", "second", "late-fragment"}, keys)
	assert.True(t, page.More)
	assert.Equal(t, "odd", PageBookHighlights(all, 3, 3).Highlights[0].Key)
}
