package webapp

import (
	"bytes"
	"context"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var allPillTones = []PillTone{PillBlue, PillGreen, PillNeutral, PillAmber, PillRed, PillGrey}

func TestStatusPillRendersOneWordAndADecorativeDot(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, StatusPill("On hold", PillNeutral).Render(context.Background(), &output))
	assert.Equal(t, `<span class="status-pill status-pill--neutral"><span class="status-pill__dot" aria-hidden="true"></span>On hold</span>`, output.String())
}

func TestStatusPillClassFallsBackToNeutral(t *testing.T) {
	t.Parallel()
	for _, tone := range allPillTones {
		assert.Equal(t, "status-pill status-pill--"+string(tone), statusPillClass(tone))
	}
	assert.Equal(t, "status-pill status-pill--neutral", statusPillClass("unknown"))
}

func TestReadingStatusPillToneIsTheFineGroupLook(t *testing.T) {
	t.Parallel()
	for bucket, want := range map[domain.MyBookBucket]PillTone{
		domain.MyBookBucketStarted: PillBlue,
		domain.MyBookBucketOnHold:  PillNeutral,
		domain.MyBookBucketToRead:  PillNeutral,
		domain.MyBookBucketRead:    PillGreen,
		domain.MyBookBucketNone:    PillNeutral,
	} {
		assert.Equal(t, want, readingStatusPillTone(bucket), "bucket %q", bucket)
	}
}

// TestBuildingBlockTextMeetsContrastInBothThemes reads the authored
// stylesheets, so every pill tone and comprehension figure is held to 4.5:1 in
// the light and the dark palette, including tones no fixture page renders.
func TestBuildingBlockTextMeetsContrastInBothThemes(t *testing.T) {
	t.Parallel()
	tokens, err := os.ReadFile("styles/tokens.css")
	require.NoError(t, err)
	blocks, err := os.ReadFile("styles/building-blocks.css")
	require.NoError(t, err)
	light, dark := themeTokens(t, string(tokens))

	pairs := map[string][2]string{}
	for _, tone := range allPillTones {
		rule := cssRule(t, string(blocks), ".status-pill--"+string(tone))
		pairs["pill "+string(tone)] = [2]string{cssVar(t, rule, "color"), cssVar(t, rule, "background")}
	}
	for _, figure := range []string{"mature", "study"} {
		rule := cssRule(t, string(blocks), ".comprehension-figures__figure--"+figure)
		pairs["figure "+figure] = [2]string{cssVar(t, rule, "color"), "surface"}
	}
	pairs["danger text button"] = [2]string{cssVar(t, cssRule(t, string(blocks), "button.button--danger-text"), "color"), "surface"}
	pairs["caption"] = [2]string{cssVar(t, cssRule(t, string(blocks), ".comprehension-figures__caption"), "color"), "surface"}

	for name, pair := range pairs {
		for theme, palette := range map[string]map[string]string{"light": light, "dark": dark} {
			ratio := contrastRatio(t, palette[pair[0]], palette[pair[1]])
			assert.GreaterOrEqual(t, ratio, 4.5, "%s in the %s theme: --%s on --%s is %.2f:1", name, theme, pair[0], pair[1], ratio)
		}
	}
}

// themeTokens reads the light palette from :root and the dark palette from the
// explicit data-theme="dark" block, which the media query repeats.
func themeTokens(t *testing.T, css string) (light, dark map[string]string) {
	t.Helper()
	read := func(block string) map[string]string {
		values := map[string]string{}
		for _, match := range regexp.MustCompile(`--([a-z0-9-]+):\s*(#[0-9A-Fa-f]{6})`).FindAllStringSubmatch(block, -1) {
			values[match[1]] = match[2]
		}
		return values
	}
	light = read(cssRule(t, css, ":root"))
	dark = read(cssRule(t, css, `:root[data-theme="dark"]`))
	for name, value := range light {
		if _, ok := dark[name]; !ok {
			dark[name] = value
		}
	}
	return light, dark
}

// cssRule is the body of the first top-level rule whose selector is exactly
// selector.
func cssRule(t *testing.T, css, selector string) string {
	t.Helper()
	start := strings.Index(css, "\n"+selector+" {")
	if strings.HasPrefix(css, selector+" {") {
		start = -1
	} else {
		require.GreaterOrEqual(t, start, 0, "no rule for %s", selector)
	}
	body := css[start+len(selector)+3:]
	end := strings.Index(body, "}")
	require.Positive(t, end)
	return body[:end]
}

func cssVar(t *testing.T, rule, property string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^\s*` + property + `:\s*var\(--([a-z0-9-]+)\)`).FindStringSubmatch(rule)
	require.Len(t, match, 2, "%s is not a token in %s", property, rule)
	return match[1]
}

func contrastRatio(t *testing.T, foreground, background string) float64 {
	t.Helper()
	luminance := func(hex string) float64 {
		require.Len(t, hex, 7, "colour %q", hex)
		var channels [3]float64
		for i := range channels {
			value, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
			require.NoError(t, err)
			c := float64(value) / 255
			if c <= 0.04045 {
				channels[i] = c / 12.92
			} else {
				channels[i] = math.Pow((c+0.055)/1.055, 2.4)
			}
		}
		return 0.2126*channels[0] + 0.7152*channels[1] + 0.0722*channels[2]
	}
	a, b := luminance(foreground), luminance(background)
	return (math.Max(a, b) + 0.05) / (math.Min(a, b) + 0.05)
}
