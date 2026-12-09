package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLookupResolutionListed(t *testing.T) {
	t.Parallel()
	identity := &LookupIdentity{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN"}
	tests := []struct {
		name       string
		resolution LookupResolution
		want       bool
	}{
		{"not tried yet", LookupResolution{}, true},
		{"tried but unresolved", LookupResolution{Tried: true, Reason: LookupNotFound}, true},
		{"resolved to a word", LookupResolution{Tried: true, Resolved: true, Identity: identity}, true},
		{"resolved to an occurrence with no word", LookupResolution{Tried: true, Resolved: true}, false},
		{"a Multiword with one word kept", LookupResolution{Tried: true, Resolved: true, Words: []LookupWord{{Surface: "zu"}, {Surface: "dem", Identity: identity}}}, true},
		{"a Multiword with no word kept", LookupResolution{Tried: true, Resolved: true, Words: []LookupWord{{Surface: "zu"}, {Surface: "dem"}}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.resolution.Listed())
		})
	}
}
