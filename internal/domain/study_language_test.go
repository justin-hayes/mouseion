package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSameStudyLanguage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a, b string
		want bool
	}{
		{name: "the same language matches", a: "de", b: "de", want: true},
		{name: "a normalized language matches", a: "DE", b: "de", want: true},
		{name: "a locale's base language matches", a: "de-DE", b: "de", want: true},
		{name: "a different language does not match", a: "fr", b: "de"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, SameStudyLanguage(tc.a, tc.b))
		})
	}
}
