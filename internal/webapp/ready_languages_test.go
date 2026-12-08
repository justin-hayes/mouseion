package webapp

import (
	"context"
	"errors"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countingCapabilities counts the provider reads one page performs.
type countingCapabilities struct {
	value analyzer.Capabilities
	err   error
	calls int
}

func (c *countingCapabilities) GetCapabilities(context.Context) (analyzer.Capabilities, error) {
	c.calls++
	return c.value, c.err
}

func TestReadyLanguagesReadsTheProviderOncePerPageRequest(t *testing.T) {
	t.Parallel()
	provider := &countingCapabilities{value: analyzer.Capabilities{Languages: []analyzer.LanguageCapability{
		{Language: "de", SupportedFeatures: []string{analyzer.FeatureDepparse}},
		{Language: "it", SupportedFeatures: []string{analyzer.FeatureNER}},
	}}}
	h := &Handler{services: Services{Capabilities: provider}}
	ctx := context.WithValue(context.Background(), shellViewContextKey{}, &shellView{})

	first := h.readyLanguages(ctx)
	second := h.readyLanguages(ctx)

	t.Run("a page reads the provider once, not once per Book", func(t *testing.T) {
		require.Equal(t, 1, provider.calls)
	})
	t.Run("only a language ready for dependency parsing is ready", func(t *testing.T) {
		require.Equal(t, domain.NewReadyLanguages([]string{"de"}), first)
	})
	t.Run("every read in the page gets the same set", func(t *testing.T) {
		require.Equal(t, first, second)
	})
}

func TestReadyLanguagesIsEmptyWhenTheServiceCannotBeRead(t *testing.T) {
	t.Parallel()
	tests := map[string]Services{
		"no provider":    {},
		"provider error": {Capabilities: &countingCapabilities{err: errors.New("capabilities unavailable")}},
	}
	for name, services := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{services: services}
			assert.Empty(t, h.readyLanguages(context.Background()))
		})
	}
}
