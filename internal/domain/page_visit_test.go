package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const pageVisitDigest = "0123456789abcdef0123456789abcdef"

func validVisit() PageVisit {
	return PageVisit{Digest: pageVisitDigest, Page: 3, TotalPages: 10, Start: time.Unix(1790000000, 0), Duration: 42}
}

func TestPageVisitBatchValidate(t *testing.T) {
	document := PageVisitDocument{Digest: pageVisitDigest, Title: "Faust", Authors: "Goethe", Language: "de", Pages: 300}
	tests := []struct {
		name   string
		change func(*PageVisitBatch)
		valid  bool
	}{
		{"a batch", func(*PageVisitBatch) {}, true},
		{"an empty batch", func(b *PageVisitBatch) { *b = PageVisitBatch{} }, true},
		{"the last page", func(b *PageVisitBatch) { b.Visits[0].Page = 10 }, true},
		{"the longest visit", func(b *PageVisitBatch) { b.Visits[0].Duration = MaxPageVisitDuration }, true},
		{"a document without language or pages", func(b *PageVisitBatch) { b.Documents[0].Language, b.Documents[0].Pages = "", 0 }, true},
		{"page zero", func(b *PageVisitBatch) { b.Visits[0].Page = 0 }, false},
		{"a page past the page count", func(b *PageVisitBatch) { b.Visits[0].Page = 11 }, false},
		{"no page count", func(b *PageVisitBatch) { b.Visits[0].TotalPages = 0 }, false},
		{"a zero duration", func(b *PageVisitBatch) { b.Visits[0].Duration = 0 }, false},
		{"a negative duration", func(b *PageVisitBatch) { b.Visits[0].Duration = -1 }, false},
		{"a duration over a day", func(b *PageVisitBatch) { b.Visits[0].Duration = MaxPageVisitDuration + 1 }, false},
		{"no start", func(b *PageVisitBatch) { b.Visits[0].Start = time.Time{} }, false},
		{"a start before the epoch", func(b *PageVisitBatch) { b.Visits[0].Start = time.Unix(-5, 0) }, false},
		{"an unreadable digest", func(b *PageVisitBatch) { b.Visits[0].Digest = "not a digest!" }, false},
		{"a visit of a digest the documents do not name", func(b *PageVisitBatch) { b.Visits[0].Digest = "fedcba9876543210fedcba9876543210" }, false},
		{"an unreadable document digest", func(b *PageVisitBatch) { b.Documents[0].Digest = "" }, false},
		{"a NUL in the title", func(b *PageVisitBatch) { b.Documents[0].Title = "a\x00b" }, false},
		{"a negative page count", func(b *PageVisitBatch) { b.Documents[0].Pages = -1 }, false},
		{"too many visits", func(b *PageVisitBatch) {
			b.Visits = make([]PageVisit, MaxPageVisitsPerBatch+1)
			for i := range b.Visits {
				b.Visits[i] = validVisit()
			}
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			batch := PageVisitBatch{Documents: []PageVisitDocument{document}, Visits: []PageVisit{validVisit()}}
			tt.change(&batch)
			if tt.valid {
				require.NoError(t, batch.Validate())
			} else {
				require.ErrorIs(t, batch.Validate(), ErrInvalidPageVisitBatch)
			}
		})
	}
}

func TestReadingTimeSumsTheDurations(t *testing.T) {
	assert.Zero(t, ReadingTime(nil))
	visits := []PageVisit{{Duration: 30}, {Duration: 90}, {Duration: 3600}}
	assert.Equal(t, 3720*time.Second, ReadingTime(visits))
}

func TestLookupDocumentsKeepOnlyTheDigest(t *testing.T) {
	batch := PageVisitBatch{Documents: []PageVisitDocument{{Digest: pageVisitDigest, Title: "Faust", Authors: "Goethe", Language: "de", Pages: 3}}}
	assert.Equal(t, []PluginDocument{{Digest: pageVisitDigest}}, batch.LookupDocuments())
}
