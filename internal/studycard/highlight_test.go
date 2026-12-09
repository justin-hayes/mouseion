package studycard

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHighlightEnglishTargetSupportsSafeUniqueMultiwordMatches(t *testing.T) {
	tests := []struct{ name, translation, target, want string }{
		{"single", "The house is large.", "house", "The <mark>house</mark> is large."},
		{"multiword", "She visited the old house yesterday.", "old house", "She visited the <mark>old house</mark> yesterday."},
		{"entire multiword sentence", "The animal was already roasting when we arrived at the barbecue hut.", "The animal was already roasting when we arrived at the barbecue hut", "The animal was already roasting when we arrived at the barbecue hut."},
		{"rejected sentence is escaped", "The <script>hut</script> is bright.", "The <script>hut</script> is bright", "The &lt;script&gt;hut&lt;/script&gt; is bright."},
		{"single-word sentence", "Home.", "Home", "<mark>Home</mark>."},
		{"missing", "The building is large.", "house", "The building is large."},
		{"ambiguous", "The house is beside another house.", "house", "The house is beside another house."},
		{"boundary", "The houses are large.", "house", "The houses are large."},
		{"markup", "The <script>alert(1)</script> house.", "house", "The &lt;script&gt;alert(1)&lt;/script&gt; <mark>house</mark>."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, HighlightEnglishTarget(test.translation, test.target))
		})
	}
}

func TestHighlightEnglishTargetsRendersOnlyValidatedExcerpts(t *testing.T) {
	t.Parallel()
	translation := "And then the motorcycle knocks Piero over."
	tests := []struct {
		name        string
		translation string
		targets     []string
		legacy      string
		want        string
	}{
		{"multiple excerpts are each emphasised", translation, []string{"knocks", "over"}, "", "And then the motorcycle <mark>knocks</mark> Piero <mark>over</mark>."},
		{"a unique capitalised excerpt is emphasised", "House stands next to another house.", []string{"House"}, "", "<mark>House</mark> stands next to another house."},
		{"multiple exact occurrences are ambiguous", "House stands next to another House.", []string{"House"}, "", escapeField("House stands next to another House.")},
		{"an invalid alignment is discarded as a whole", translation, []string{"Piero", "knocks"}, "", escapeField(translation)},
		{"a multiword excerpt is emphasised whole", "And then the motorcycle knocks over Piero.", []string{"knocks over"}, "", "And then the motorcycle <mark>knocks over</mark> Piero."},
		{"a one-word sentence is emphasised", "Go!", []string{"Go"}, "", "<mark>Go</mark>!"},
		{"a legacy cached phrase remains readable", "The house stands.", nil, "house", "The <mark>house</mark> stands."},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.want, HighlightEnglishTargets(test.translation, test.targets, test.legacy))
		})
	}
}
