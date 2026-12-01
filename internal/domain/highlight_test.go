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

func TestPageBookHighlights(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mk := func(key string, minutes int) BookHighlight {
		return BookHighlight{Key: key, CreatedAt: at.Add(time.Duration(minutes) * time.Minute)}
	}
	all := []BookHighlight{mk("c", 2), mk("a", 0), mk("b", 1)}
	page := PageBookHighlights(all, 0, 2)
	var keys []string
	for _, h := range page.Highlights {
		keys = append(keys, h.Key)
	}
	assert.Equal(t, []string{"a", "b"}, keys)
	assert.True(t, page.More)
	assert.Equal(t, "c", PageBookHighlights(all, 2, 2).Highlights[0].Key)
}

func TestHighlightStudyWordsSkipPunctuationAtTheEdges(t *testing.T) {
	words := []HighlightWord{{Ordinal: 2, Surface: "\"", Punctuation: true}, {Ordinal: 3, Surface: "Haus"}, {Ordinal: 4, Surface: "sieht"}, {Ordinal: 5, Surface: ".", Punctuation: true}}
	first, last, ok := HighlightStudyWords(words)
	if !ok || first.Ordinal != 3 || last.Ordinal != 4 {
		t.Fatalf("words = %+v %+v %v, want 3 through 4", first, last, ok)
	}
	first, last, ok = HighlightStudyWords(words[:1])
	if !ok || first.Ordinal != 2 || last.Ordinal != 2 {
		t.Fatalf("punctuation alone = %+v %+v %v, want the one word", first, last, ok)
	}
	if _, _, ok := HighlightStudyWords(nil); ok {
		t.Fatal("no words reported a target")
	}
}

func TestCollapseMultiwordHighlightWordsCoversAMultiwordTokenOnce(t *testing.T) {
	words := []HighlightWord{{Ordinal: 1, Surface: "geht"}, {Ordinal: 2, Surface: "zu"}, {Ordinal: 3, Surface: "dem"}, {Ordinal: 4, Surface: "Haus"}}
	multiword := []MultiwordRange{{}, {First: 2, Last: 3, WrittenForm: "zum"}, {First: 2, Last: 3, WrittenForm: "zum"}, {}}

	collapsed := CollapseMultiwordHighlightWords(words, multiword)

	assert.Equal(t, []HighlightWord{{Ordinal: 1, Surface: "geht"}, {Ordinal: 2, Last: 3, Surface: "zum"}, {Ordinal: 4, Surface: "Haus"}}, collapsed)
	assert.Equal(t, int64(3), collapsed[1].End())
	assert.Equal(t, int64(4), collapsed[2].End(), "an ordinary word ends at itself")
}
