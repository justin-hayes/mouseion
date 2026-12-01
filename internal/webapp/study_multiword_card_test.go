package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestMarkTargetBoldsAMultiwordTokensWrittenForm pins that a card whose target
// is the written form of a Multiword token marks it once, whole.
func TestMarkTargetBoldsAMultiwordTokensWrittenForm(t *testing.T) {
	before, marked, after, found := markTarget("Mario non vuole dirglielo domani.", "dirglielo")
	assert.True(t, found)
	assert.Equal(t, "Mario non vuole ", before)
	assert.Equal(t, "dirglielo", marked)
	assert.Equal(t, " domani.", after)
}
