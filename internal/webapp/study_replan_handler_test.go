package webapp

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyForecastTextHandlesZeroOneAndMany(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "About 0 reviews tomorrow", studyForecastText(0))
	assert.Equal(t, "About 1 review tomorrow", studyForecastText(1))
	assert.Equal(t, "About 2 reviews tomorrow", studyForecastText(2))
}
