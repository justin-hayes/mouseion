package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestReadSpanBatchRefusesAnXPointerThatIsNotCrengine(t *testing.T) {
	at := time.Unix(1790000100, 0)
	batch := func(xpointer string) ReadSpanBatch {
		return ReadSpanBatch{
			Documents: []ReadSpanDocument{{Digest: "0123456789abcdef0123456789abcdef", Title: "Faust", Authors: "Goethe"}},
			Spans: []ReadSpan{{
				Digest:        "0123456789abcdef0123456789abcdef",
				StartXPointer: xpointer,
				EndXPointer:   "/body/DocFragment[1]/body/p[1]/text().10",
				Start:         at.Add(-time.Minute),
				Duration:      30,
			}},
		}
	}
	cases := map[string]string{
		"empty":            "",
		"no fragment step": "/body/p[1]/text().0",
		"unbalanced":       "/body/DocFragment[1/body/p[1]/text().0",
		"too long":         strings.Repeat("/body/DocFragment[1]", MaxReadSpanXPointer),
	}
	for name, xpointer := range cases {
		t.Run(name, func(t *testing.T) {
			if err := batch(xpointer).Validate(at); !errors.Is(err, ErrInvalidReadSpanBatch) {
				t.Fatalf("Validate() = %v, want %v", err, ErrInvalidReadSpanBatch)
			}
		})
	}
}
