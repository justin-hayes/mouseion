package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestBookStatusBatchRefusesInvalidReports(t *testing.T) {
	at := time.Unix(1790000100, 0)
	const digest = "0123456789abcdef0123456789abcdef"
	base := BookStatusBatch{
		Documents: []BookStatusDocument{{Digest: digest, Title: "Faust", Authors: "Goethe"}},
		Statuses: []BookStatusReport{{
			Digest: digest, Status: BookStatusComplete, StatusDate: "2026-09-20", ObservedAt: at.Add(-time.Hour),
		}},
	}
	cases := map[string]func(*BookStatusBatch){
		"bad status":        func(b *BookStatusBatch) { b.Statuses[0].Status = "finished" },
		"bad date":          func(b *BookStatusBatch) { b.Statuses[0].StatusDate = "2026-9-20" },
		"unlisted digest":   func(b *BookStatusBatch) { b.Statuses[0].Digest = "fedcba9876543210fedcba9876543210" },
		"future observed":   func(b *BookStatusBatch) { b.Statuses[0].ObservedAt = at.Add(BookStatusObservedTolerance + time.Second) },
		"zero observed":     func(b *BookStatusBatch) { b.Statuses[0].ObservedAt = time.Time{} },
		"long title":        func(b *BookStatusBatch) { b.Documents[0].Title = strings.Repeat("t", MaxBookStatusDocumentTitle+1) },
		"long authors":      func(b *BookStatusBatch) { b.Documents[0].Authors = strings.Repeat("a", MaxBookStatusDocumentAuthor+1) },
		"too many statuses": func(b *BookStatusBatch) { b.Statuses = make([]BookStatusReport, MaxBookStatusesPerBatch+1) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			batch := base
			batch.Documents = append([]BookStatusDocument(nil), base.Documents...)
			batch.Statuses = append([]BookStatusReport(nil), base.Statuses...)
			mutate(&batch)

			if err := batch.Validate(at); !errors.Is(err, ErrInvalidBookStatusBatch) {
				t.Fatalf("Validate() = %v, want %v", err, ErrInvalidBookStatusBatch)
			}
		})
	}
}

func TestBookStatusBatchAcceptsAWellFormedBatch(t *testing.T) {
	at := time.Unix(1790000100, 0)
	const digest = "0123456789abcdef0123456789abcdef"
	batch := BookStatusBatch{
		Documents: []BookStatusDocument{{Digest: digest, Title: "Faust", Authors: "Goethe"}},
		Statuses: []BookStatusReport{{
			Digest: digest, Status: BookStatusReading, StatusDate: "2026-09-20",
			ObservedAt: at.Add(BookStatusObservedTolerance), Backfill: true,
		}},
	}

	if err := batch.Validate(at); err != nil {
		t.Fatalf("Validate() = %v, want nil", err)
	}
}
