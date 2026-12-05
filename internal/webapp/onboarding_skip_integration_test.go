//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	skippedEreaderTag = `<span class="onboarding-step__tag">Skipped</span>`
	skipForNowLabel   = "Skip for now"
)

func TestOnboardingEreaderSkipPersistsPerLearnerAgainstPostgres(t *testing.T) {
	t.Parallel()
	ctx, store, _, h, _ := classicalAddHarness(t)
	learner := createAccount(t, ctx, store, "skip-learner", "learner-password")
	other := createAccount(t, ctx, store, "skip-other", "other-password")
	cookies, csrf := loginCookies(t, h, learner.Username, "learner-password")
	otherCookies, _ := loginCookies(t, h, other.Username, "other-password")

	before := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, before.Code)
	assert.Contains(t, before.Body.String(), skipForNowLabel)
	assert.NotContains(t, before.Body.String(), skippedEreaderTag)

	forged := perform(t, h, http.MethodPost, "/onboarding/ereader/skip", url.Values{"csrf_token": {"forged"}}, cookies)
	assert.Equal(t, http.StatusForbidden, forged.Code)
	missing := perform(t, h, http.MethodPost, "/onboarding/ereader/skip", url.Values{}, cookies)
	assert.Equal(t, http.StatusForbidden, missing.Code)
	skipped, err := store.OnboardingEreaderStepSkipped(ctx, learner.ID)
	require.NoError(t, err)
	assert.False(t, skipped, "a refused request stores nothing")

	response := perform(t, h, http.MethodPost, "/onboarding/ereader/skip", url.Values{"csrf_token": {csrf}}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Equal(t, "/reading", response.Header().Get("Location"))
	skipped, err = store.OnboardingEreaderStepSkipped(ctx, learner.ID)
	require.NoError(t, err)
	assert.True(t, skipped)

	after := getAs(t, h, "/reading", cookies)
	require.Equal(t, http.StatusOK, after.Code)
	body := after.Body.String()
	assert.Contains(t, body, skippedEreaderTag)
	assert.NotContains(t, body, skipForNowLabel)
	assert.Contains(t, body, `id="onboarding-device" class="onboarding-step onboarding-step--todo" data-step-state="todo">`, "a skipped step is not the current step")

	otherPage := getAs(t, h, "/reading", otherCookies)
	require.Equal(t, http.StatusOK, otherPage.Code)
	assert.Contains(t, otherPage.Body.String(), skipForNowLabel, "another learner's checklist is unchanged")
	assert.NotContains(t, otherPage.Body.String(), skippedEreaderTag)
	otherSkipped, err := store.OnboardingEreaderStepSkipped(ctx, other.ID)
	require.NoError(t, err)
	assert.False(t, otherSkipped)
}
