package enrichment

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cenkalti/backoff/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/checked"
)

type temporaryError struct{ temporary bool }

func (e temporaryError) Error() string   { return "provider failure" }
func (e temporaryError) Temporary() bool { return e.temporary }

type retryProvider struct {
	contextualProvider
	translate func(context.Context, int) error
	calls     []time.Time
}

func (p *retryProvider) Translate(ctx context.Context, _ TranslationRequest) (TranslationResponse, error) {
	p.calls = append(p.calls, time.Now())
	return TranslationResponse{}, p.translate(ctx, len(p.calls))
}

func TestCallTranslationWithRetryReturnsTheProviderError(t *testing.T) {
	t.Parallel()
	retryable := temporaryError{temporary: true}
	permanent := temporaryError{temporary: false}
	plain := errors.New("plain failure")
	tests := []struct {
		name      string
		err       error
		wantCalls int
	}{
		{name: "retryable errors exhaust the attempts", err: retryable, wantCalls: 3},
		{name: "errors without Temporary are retried", err: plain, wantCalls: 3},
		{name: "a non-temporary error stops at once", err: permanent, wantCalls: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			provider := &retryProvider{translate: func(context.Context, int) error { return test.err }}
			service := NewService(Config{MaxAttempts: 3, RetryBaseDelay: time.Nanosecond}, provider)
			var metrics ExternalMetrics

			_, err := service.callTranslationWithRetry(context.Background(), TranslationRequest{}, &metrics)

			require.Equal(t, test.err, err)
			assert.Nil(t, backoff.AsRetryError(err))
			assert.Len(t, provider.calls, test.wantCalls)
			assert.Equal(t, ExternalMetrics{ProviderCalls: 1, Attempts: test.wantCalls, Retries: test.wantCalls - 1, ProviderLatency: metrics.ProviderLatency}, metrics)
		})
	}
}

func TestCallTranslationWithRetryStopsWithTheContextError(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	provider := &retryProvider{translate: func(context.Context, int) error {
		cancel()
		return temporaryError{temporary: true}
	}}
	service := NewService(Config{MaxAttempts: 3, RetryBaseDelay: time.Hour}, provider)

	_, err := service.callTranslationWithRetry(ctx, TranslationRequest{}, &ExternalMetrics{})

	require.Equal(t, context.Canceled, err)
	assert.Len(t, provider.calls, 1)
}

func TestCallTranslationWithRetryDoublesTheDelayWithoutJitter(t *testing.T) {
	t.Parallel()
	const base = 20 * time.Millisecond
	provider := &retryProvider{translate: func(_ context.Context, call int) error {
		if call < 3 {
			return temporaryError{temporary: true}
		}
		return nil
	}}
	service := NewService(Config{MaxAttempts: 3, RetryBaseDelay: base}, provider)

	_, err := service.callTranslationWithRetry(context.Background(), TranslationRequest{}, &ExternalMetrics{})

	require.NoError(t, err)
	require.Len(t, provider.calls, 3)
	assert.GreaterOrEqual(t, provider.calls[1].Sub(provider.calls[0]), base)
	assert.GreaterOrEqual(t, provider.calls[2].Sub(provider.calls[1]), 2*base)
}

func TestCallTranslationWithRetryRejectsANonPositiveAttemptBudget(t *testing.T) {
	t.Parallel()
	provider := &retryProvider{translate: func(context.Context, int) error { return nil }}
	service := &Service{config: Config{MaxAttempts: 0}, translation: provider}

	_, err := service.callTranslationWithRetry(context.Background(), TranslationRequest{}, &ExternalMetrics{})

	require.ErrorIs(t, err, checked.ErrOverflow)
	assert.Empty(t, provider.calls)
}
